// SPDX-License-Identifier: MIT

package account

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
	"golang.org/x/oauth2"
)

// Security Constants
const (
	MaxFileSize = 10 * 1024 * 1024 // 10MB
	// MaxIngredientLength caps a single ingredient name.
	MaxIngredientLength = 100
	// AllowedRedirectHostsCfg configures the redirect allowlist.
	AllowedRedirectHostsCfg = "account.allowed_redirect_hosts"
)

// The recipe payload limits (MaxRecipeNameLength, MaxRecipeDescLength,
// MaxSearchQueryLength, MaxPictureNameLength) are owned by the recipes
// feature (internal/features/recipes) and must not be duplicated here.

// isSafeRedirect validates that a redirect URL is safe (no open redirect)
// Only allows relative URLs or URLs to allowed hosts.
//
// This is the account API's host:port allowlist (account.allowed_redirect_hosts).
// The sources OAuth flow uses a separate, full-URL allowlist in
// internal/server/auth (ValidateReturnURL / oauth.returnURLAllowlist); the two
// mechanisms serve different flows and differ in semantics (relative URLs are
// allowed here, rejected there).
func isSafeRedirect(rawURL string, allowedHosts []string) bool {
	if rawURL == "" {
		return true
	}

	// SECURITY: Reject protocol-relative URLs (e.g., //evil.example)
	// These can be used for open redirects and must be explicitly rejected
	if strings.HasPrefix(rawURL, "//") {
		log.Warn("Blocked protocol-relative redirect URL")
		return false
	}

	// Check if it's a relative URL
	if strings.HasPrefix(rawURL, "/") {
		return true
	}

	// Parse and validate absolute URL
	parsed, err := url.Parse(rawURL)
	if err != nil {
		log.WithError(err).Warn("Invalid redirect URL format")
		return false
	}

	// Check scheme
	if parsed.Scheme != "http" && parsed.Scheme != "https" && parsed.Scheme != "" {
		log.Warn("Unsafe redirect URL scheme")
		return false
	}

	// Check host
	if parsed.Host != "" {
		for _, allowedHost := range allowedHosts {
			if parsed.Host == allowedHost {
				return true
			}
		}
		log.Warn("Blocked redirect URL with unsafe host")
		return false
	}

	return true
}

// AuthStatusResponse is the response of the authentication status endpoint
type AuthStatusResponse struct {
	KeycloakEnabled bool `json:"keycloakEnabled"`
	Authenticated   bool `json:"authenticated"`
	// AccountID is the account ID of the authenticated user (only set when authenticated)
	AccountID *models.AccID `json:"accountId,omitempty"`
}

// RecipeRepository interface for cascading account deletion
type RecipeDeleter interface {
	RemoveAllByOwner(ownerID models.AccID) error
}

// SourceDeleter deletes all source connections of an account (local source
// folders, provider tokens and records) as part of the account deletion
// cascade (GDPR Art. 17). Implemented by sources.AccountSourceService.
type SourceDeleter interface {
	DeleteAllAccountSources(accountID models.AccID) error
}

// AuthKeyCloakAPI for authorization
type AuthKeyCloakAPI struct {
	handler              server.Handler
	repo                 AccountRepository
	recipeDeleter        RecipeDeleter
	sourceDeleter        SourceDeleter
	cfg                  config.RecipeConfig
	provider             *oidc.Provider
	keyCloakConfig       *oauth2.Config
	allowedRedirectHosts []string
}

// AddAuthAPIsToHandler constructs an API for recipes
func AddAuthAPIsToHandler(handler server.Handler, repo AccountRepository, recipeDeleter RecipeDeleter, sourceDeleter SourceDeleter, cfg config.RecipeConfig) {
	// Set module-specific defaults
	cfg.SetDefault(AllowedRedirectHostsCfg, []string{
		"localhost:3000",
		"localhost:8080",
		"recipes-manager.local",
	})

	keycloakEnabled := cfg.GetBool(auth.KeycloakEnabledCfg)

	// Load allowed redirect hosts from config
	allowedHosts := cfg.GetStringSlice(AllowedRedirectHostsCfg)
	if len(allowedHosts) == 0 {
		log.WithField("config_key", AllowedRedirectHostsCfg).Warn("No allowed redirect hosts configured - all absolute URL redirects will be rejected")
	}

	authKeyCloakApi := &AuthKeyCloakAPI{
		handler:              handler,
		repo:                 repo,
		recipeDeleter:        recipeDeleter,
		sourceDeleter:        sourceDeleter,
		cfg:                  cfg,
		allowedRedirectHosts: allowedHosts,
	}

	if keycloakEnabled {
		if handler == nil {
			log.WithField("Component", "Auth Keycloak API").Fatal("No handler defined")
			return
		}

		provider, keyCloakConfig, err := auth.NewKeycloakProviderAndConfig()
		if err != nil {
			log.WithField("Component", "Auth Keycloak API").Fatalf("Failed to prepare API: %v", err)
		}
		authKeyCloakApi.provider = provider
		authKeyCloakApi.keyCloakConfig = keyCloakConfig
	}

	if err := authKeyCloakApi.prepareAPI(); err != nil {
		log.WithField("Component", "Auth Keycloak API").Fatalf("Failed to prepare API: %v", err)
	}

	if !keycloakEnabled {
		log.WithField("Component", "Auth Keycloak API").Info("Keycloak API disabled")
	}
}

func (a *AuthKeyCloakAPI) prepareAPI() error {
	v1 := a.handler.API(1)

	v1.GET("/auth/status", a.getAuthStatus())
	if a.provider != nil {
		v1.GET("/auth/keycloak/token", a.getKeyCloakToken(a.keyCloakConfig, a.provider))
		v1.GET("/auth/keycloak/login", a.getKeyCloakLogin(a.keyCloakConfig))
		v1.GET("/auth/keycloak/register", a.getKeyCloakRegister(a.keyCloakConfig))
		v1.GET("/auth/keycloak/logout", a.handleLogout())
		v1.GET("/oauth", a.handleOAUTHResponse(a.keyCloakConfig, a.provider))
		// Account deletion endpoint (requires authentication)
		v1.DELETE("/accounts/me", a.handleDeleteAccount())
	}
	return nil
}

// getAuthStatus documentation
// @Summary Get the authentication status
// @Description Returns the authentication status, i.e. whether the Keycloak authentication is enabled and whether the current request is authenticated
// @Tags Auth
// @Produce json
// @Success 200 {object} AuthStatusResponse
// @Router /auth/status [get]
func (a *AuthKeyCloakAPI) getAuthStatus() func(c *server.APICallContext) {
	return func(c *server.APICallContext) {
		keycloakEnabled := config.Config.GetBool(auth.KeycloakEnabledCfg)
		authenticated := false
		var accountID *models.AccID
		if keycloakEnabled && a.provider != nil && a.keyCloakConfig != nil {
			token, err := auth.GetTokenFromCookie(c, a.provider, a.keyCloakConfig)
			if err == nil {
				if idTokenClaim, err := auth.GetClaims(a.provider, a.keyCloakConfig, token); err == nil {
					if idTokenClaim.Email != "" && idTokenClaim.EmailVerified && idTokenClaim.Issuer != "" && idTokenClaim.Subject != "" {
						if acc, err := a.repo.FindAccountByIdentity(idTokenClaim.Issuer, idTokenClaim.Subject); err == nil {
							authenticated = true
							accountID = &acc.ID
						}
					}
				}
			}
		}
		c.JSON(http.StatusOK, AuthStatusResponse{
			KeycloakEnabled: keycloakEnabled,
			Authenticated:   authenticated,
			AccountID:       accountID,
		})
	}
}

// handleOAUTHResponse documentation
// @Summary OAuth endpoint
// @Description OAuth endpoint
// @Tags Auth
// @Produce json
// @Success 200 {integer} number
// @Router /oauth [get]
func (a *AuthKeyCloakAPI) handleOAUTHResponse(keyCloakConfig *oauth2.Config, provider *oidc.Provider) func(c *server.APICallContext) {
	return func(c *server.APICallContext) {
		log.Info("Return Auth response")

		state := c.Query("state")
		code := c.Query("code")

		if !auth.HasOAuthStateCookie(c.Request, state) {
			c.Redirect(http.StatusFound, "/401")
			return
		}
		auth.ClearOAuthStateCookie(c.Writer, state)

		if currentState := auth.States.FindAndDelete(state); currentState != nil {

			token, err := getTokenFromKeyCloak(keyCloakConfig, code, currentState.PKCEVerifier)
			if err != nil {
				c.Redirect(http.StatusFound, "/401")
				return
			}

			idTokenClaim, err := auth.GetClaims(provider, keyCloakConfig, token)
			if err != nil {
				log.Error("Signup error", err)
				c.Redirect(http.StatusFound, "/401")
				return
			}
			if idTokenClaim.Email == "" || !idTokenClaim.EmailVerified || idTokenClaim.Issuer == "" || idTokenClaim.Subject == "" {
				c.Redirect(http.StatusFound, "/401")
				return
			}

			auth.WriteTokenToCookie(c.Writer, keyCloakConfig, provider, token)

			// Get or create account based on login/signup flow
			acc, err := a.getOrCreateAccount(idTokenClaim, currentState.Signup)
			if err != nil {
				// SECURITY: Use generic error message to prevent account enumeration
				// Don't reveal whether account exists or the specific error
				log.WithError(err).Warnf("Authentication failed for email %s", idTokenClaim.Email)
				c.Redirect(http.StatusFound, "/401?error=authentication_failed")
				return
			}

			// Ensure we have the latest account with updated OIDC identity
			if err := a.ensureOIDCIdentity(idTokenClaim); err != nil {
				log.WithError(err).Warn("Failed to ensure OIDC identity is up to date")
				// Continue anyway, user can still log in
			}

			_ = acc // Account is now ready for use

			// Redirect back to the original URL or to home page
			// SECURITY: Validate redirect URL to prevent open redirect
			redirectUrl := currentState.URL
			if redirectUrl == "" || !isSafeRedirect(redirectUrl, a.allowedRedirectHosts) {
				log.Warn("Invalid or unsafe redirect URL in OAuth callback")
				redirectUrl = "/"
			}
			c.Redirect(http.StatusFound, redirectUrl)
		} else {
			log.Debug("State not found")
			c.Redirect(http.StatusFound, "/401")
		}
	}
}

// accountExists checks if an account exists for the given OIDC claims.
// It first checks by OIDC identity, then falls back to email.
func (a *AuthKeyCloakAPI) accountExists(idTokenClaim *auth.IDTokenClaim) (bool, error) {
	// Check by OIDC identity first
	if _, err := a.repo.FindAccountByIdentity(idTokenClaim.Issuer, idTokenClaim.Subject); err == nil {
		return true, nil
	}

	// Check by email
	if _, err := a.repo.FindAccountByEmail(idTokenClaim.Email); err == nil {
		return true, nil
	}

	return false, nil
}

// getOrCreateAccount gets an existing account or creates a new one based on the signup flag.
// For login flow: returns existing account or error if not found
// For signup flow: returns existing account or creates new one
//
// SECURITY: If an account exists by email but with a different OIDC identity (issuer/subject),
// this is treated as a POTENTIAL ACCOUNT TAKEOVER ATTEMPT and is rejected.
// This prevents an attacker from creating an account with a victim's email on a different
// Keycloak instance, then having the victim's authentication silently update the OIDC identity.
func (a *AuthKeyCloakAPI) getOrCreateAccount(idTokenClaim *auth.IDTokenClaim, isSignup bool) (*models.Account, error) {
	// First, try to find by OIDC identity
	acc, err := a.repo.FindAccountByIdentity(idTokenClaim.Issuer, idTokenClaim.Subject)
	if err == nil {
		return acc, nil
	}

	// Not found by OIDC identity, try by email
	acc, err = a.repo.FindAccountByEmail(idTokenClaim.Email)
	if err == nil {
		// SECURITY CRITICAL: Account exists by email but with DIFFERENT OIDC identity
		// This could be:
		// 1. Legitimate: Keycloak was redeployed, same user, new subject ID
		// 2. Attack: Attacker created account with victim's email on different Keycloak
		//
		// We treat this as a security event and REJECT the authentication attempt.
		// This prevents account takeover via OIDC identity manipulation.
		//
		// The legitimate user must contact support to resolve the OIDC identity mismatch.
		log.WithFields(log.Fields{
			"email":        idTokenClaim.Email,
			"expected_iss": acc.OIDCIssuer,
			"expected_sub": acc.OIDCSubject,
			"got_iss":      idTokenClaim.Issuer,
			"got_sub":      idTokenClaim.Subject,
			"event":        "oidc_identity_mismatch",
		}).Warn("OIDC identity mismatch detected - potential account takeover attempt")

		return nil, fmt.Errorf("OIDC identity mismatch - account exists with different identity")
	}

	// Account doesn't exist at all
	if !isSignup {
		return nil, fmt.Errorf("account not found")
	}

	// Create new account for signup
	log.Infof("Creating new account for %s (signup flow)", idTokenClaim.Email)
	acc, err = a.repo.NewAccountWithIdentity(idTokenClaim.Email, idTokenClaim.Issuer, idTokenClaim.Subject, models.KEYCLOAK)
	if err != nil {
		return nil, fmt.Errorf("failed to create account: %w", err)
	}

	return acc, nil
}

// ensureOIDCIdentity ensures the account's OIDC identity matches the current token claims.
// If the account exists by email but with a different OIDC identity, this is treated as a
// SECURITY EVENT and an error is returned.
//
// This is a security-critical function that prevents account takeover via OIDC identity manipulation.
func (a *AuthKeyCloakAPI) ensureOIDCIdentity(idTokenClaim *auth.IDTokenClaim) error {
	// Check if account exists with this OIDC identity
	if _, err := a.repo.FindAccountByIdentity(idTokenClaim.Issuer, idTokenClaim.Subject); err == nil {
		// Account already has the correct OIDC identity
		return nil
	}

	// Account doesn't have this OIDC identity, check by email
	existingAccount, err := a.repo.FindAccountByEmail(idTokenClaim.Email)
	if err != nil {
		// No account with this email, nothing to check
		return nil
	}

	// SECURITY: Email exists but with different OIDC identity
	// This is a POTENTIAL ACCOUNT TAKEOVER ATTEMPT
	if existingAccount.OIDCIssuer != idTokenClaim.Issuer || existingAccount.OIDCSubject != idTokenClaim.Subject {
		log.WithFields(log.Fields{
			"email":        idTokenClaim.Email,
			"expected_iss": existingAccount.OIDCIssuer,
			"expected_sub": existingAccount.OIDCSubject,
			"got_iss":      idTokenClaim.Issuer,
			"got_sub":      idTokenClaim.Subject,
			"event":        "oidc_identity_mismatch",
		}).Warn("OIDC identity mismatch detected - potential account takeover attempt")

		return fmt.Errorf("OIDC identity mismatch")
	}

	return nil
}

func getTokenFromKeyCloak(keyCloakConfig *oauth2.Config, code string, verifier string) (*auth.Token, error) {
	// SECURITY: Add timeout to prevent hanging on unresponsive Keycloak
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	token, err := keyCloakConfig.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		log.Error(err)
		return nil, err
	}

	// Never log the token itself: it contains the access and refresh tokens
	log.Debug("Token received from Keycloak")

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		err := errors.New("id_token is missing in token response")
		log.WithField("Token", "getTokenFromKeyCloak").WithError(err).Error("Could not get id_token from token")
		return nil, err
	}

	storedToken := auth.NewToken(rawIDToken)
	storedToken.RefreshToken = token.RefreshToken
	return storedToken, nil
}

// getKeyCloakToken documentation
// @Summary Get the token
// @Description Get the token for a user. Returns the token if valid and account exists.
// @Tags Auth
// @Produce json
// @Success 200 {object} auth.Token
// @Failure 404 {string} string "Error message"
// @Router /auth/keycloak/token [get]
func (a *AuthKeyCloakAPI) getKeyCloakToken(keyCloakConfig *oauth2.Config, provider *oidc.Provider) func(c *server.APICallContext) {
	return func(c *server.APICallContext) {
		token, err := auth.GetTokenFromCookie(c, provider, keyCloakConfig)
		if err != nil {
			c.String(http.StatusNotFound, "you have to login first")
			return
		}

		idTokenClaim, err := auth.GetClaims(provider, keyCloakConfig, token)
		if err != nil || !idTokenClaim.EmailVerified || idTokenClaim.Issuer == "" || idTokenClaim.Subject == "" {
			c.String(http.StatusNotFound, "try and login or signup again")
			return
		}

		// Check if account exists - if not, token cannot be reused
		accountExists, err := a.accountExists(idTokenClaim)
		if err != nil {
			log.WithError(err).Error("Failed to check account existence for token reuse")
			c.String(http.StatusInternalServerError, "internal error")
			return
		}

		if !accountExists {
			log.WithField("email", idTokenClaim.Email).Warn("Token reuse attempted but account does not exist")
			c.String(http.StatusNotFound, "you have to signup first")
			return
		}

		// Ensure OIDC identity is up to date
		if err := a.ensureOIDCIdentity(idTokenClaim); err != nil {
			log.WithError(err).Warn("Failed to ensure OIDC identity is up to date during token reuse")
			// Continue anyway, token is still valid
		}

		log.Debug("Token reused successfully")
		c.JSON(http.StatusOK, token)
	}
}

// getKeyCloakLogin documentation
// @Summary Login via Keycloak
// @Description Redirects to the Keycloak authorization code flow; set signup=true to register a new account
// @Tags Auth
// @Produce json
// @Success 200 {integer} number
// @Router /auth/keycloak/login [get]
func (a *AuthKeyCloakAPI) getKeyCloakLogin(keyCloakConfig *oauth2.Config) func(c *server.APICallContext) {
	return func(c *server.APICallContext) {

		signup := c.Query("signup")
		url := c.Query("returnTo")

		// SECURITY: Validate redirect URL to prevent open redirect
		if url != "" && !isSafeRedirect(url, a.allowedRedirectHosts) {
			log.Warn("Blocked unsafe redirect URL in login")
			url = ""
		}

		verifier := oauth2.GenerateVerifier()
		state := auth.States.CreateState(url, signup == "true")
		if state == nil {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		state.PKCEVerifier = verifier
		if !auth.SetOAuthStateCookie(c.Writer, state.StateString) {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}

		authCodeURL := keyCloakConfig.AuthCodeURL(state.StateString, oauth2.S256ChallengeOption(verifier))
		log.Debug("Starting Keycloak authorization flow")

		c.Redirect(http.StatusFound, authCodeURL)
	}
}

// getKeyCloakRegister documentation
// @Summary Register via Keycloak
// @Description Redirects to the Keycloak registration flow. This is a convenience endpoint that calls /auth/keycloak/login with signup=true.
// @Tags Auth
// @Produce json
// @Success 200 {integer} number
// @Router /auth/keycloak/register [get]
func (a *AuthKeyCloakAPI) getKeyCloakRegister(keyCloakConfig *oauth2.Config) func(c *server.APICallContext) {
	return func(c *server.APICallContext) {
		url := c.Query("returnTo")

		// SECURITY: Validate redirect URL to prevent open redirect
		if url != "" && !isSafeRedirect(url, a.allowedRedirectHosts) {
			log.Warn("Blocked unsafe redirect URL in register")
			url = ""
		}

		verifier := oauth2.GenerateVerifier()
		// Always set signup=true for registration
		state := auth.States.CreateState(url, true)
		if state == nil {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		state.PKCEVerifier = verifier
		if !auth.SetOAuthStateCookie(c.Writer, state.StateString) {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}

		authCodeURL := keyCloakConfig.AuthCodeURL(state.StateString, oauth2.S256ChallengeOption(verifier))
		log.Debug("Starting Keycloak registration flow")

		c.Redirect(http.StatusFound, authCodeURL)
	}
}

// handleLogout documentation
// @Summary Logout by deleting the token
// @Description Logout by deleting the token. Returns empty response.
// @Tags Auth
// @Produce json
// @Success 200 {string} string "empty"
// @Router /auth/keycloak/logout [get]
func (*AuthKeyCloakAPI) handleLogout() func(c *server.APICallContext) {
	return func(c *server.APICallContext) {
		auth.DeleteTokenCookie(c.Writer)
		c.JSON(http.StatusOK, "")
	}
}

// handleDeleteAccount documentation
// @Summary Delete the authenticated user's account
// @Description Deletes the authenticated user's account, all their recipes and all their source connections (local source folders on the server, provider token revocation and source records). This is a permanent action that cannot be undone.
// @Tags Account
// @Produce json
// @Success 200 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{} "Unauthorized - authentication required"
// @Failure 403 {object} map[string]interface{} "Forbidden - not the account owner"
// @Router /accounts/me [delete]
func (a *AuthKeyCloakAPI) handleDeleteAccount() func(c *server.APICallContext) {
	return func(c *server.APICallContext) {
		log.Info("Starting account deletion")

		// Check if Keycloak is enabled and user is authenticated
		keycloakEnabled := config.Config.GetBool(auth.KeycloakEnabledCfg)
		if !keycloakEnabled {
			c.JSON(http.StatusUnauthorized, server.H{"error": "authentication is disabled"})
			return
		}

		// Get the authenticated account
		token, err := auth.GetTokenFromCookie(c, a.provider, a.keyCloakConfig)
		if err != nil {
			c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
			return
		}

		idTokenClaim, err := auth.GetClaims(a.provider, a.keyCloakConfig, token)
		if err != nil || !idTokenClaim.EmailVerified || idTokenClaim.Issuer == "" || idTokenClaim.Subject == "" {
			c.JSON(http.StatusUnauthorized, server.H{"error": "invalid or unverified token"})
			return
		}

		// Find the account by OIDC identity (primary lookup)
		acc, err := a.repo.FindAccountByIdentity(idTokenClaim.Issuer, idTokenClaim.Subject)
		if err != nil {
			// Fall back to email lookup
			acc, err = a.repo.FindAccountByEmail(idTokenClaim.Email)
			if err != nil {
				c.JSON(http.StatusUnauthorized, server.H{"error": "account not found"})
				return
			}
			// SECURITY: Check for OIDC identity mismatch
			if acc.OIDCIssuer != idTokenClaim.Issuer || acc.OIDCSubject != idTokenClaim.Subject {
				c.JSON(http.StatusUnauthorized, server.H{"error": "OIDC identity mismatch"})
				return
			}
		}

		// Delete all recipes owned by this account
		if a.recipeDeleter != nil {
			if err := a.recipeDeleter.RemoveAllByOwner(acc.ID); err != nil {
				log.WithError(err).Errorf("Failed to delete recipes for account %s", acc.ID)
				// Continue with account deletion even if recipe deletion fails
			}
			log.Infof("Deleted all recipes for account %s", acc.ID)
		}

		// Delete all source connections (local source folders, provider
		// tokens and records) — GDPR Art. 17 cascade
		if a.sourceDeleter != nil {
			if err := a.sourceDeleter.DeleteAllAccountSources(acc.ID); err != nil {
				log.WithError(err).Errorf("Failed to delete account sources for account %s", acc.ID)
				// Continue with account deletion even if source cleanup fails
			} else {
				log.Infof("Deleted all account sources for account %s", acc.ID)
			}
		}

		// Delete the account
		if err := a.repo.DeleteAccountByID(acc.ID); err != nil {
			log.WithError(err).Errorf("Failed to delete account %s", acc.ID)
			c.JSON(http.StatusInternalServerError, server.H{"error": "failed to delete account"})
			return
		}

		// Logout the user (delete token cookies)
		auth.DeleteTokenCookie(c.Writer)

		log.Infof("Successfully deleted account %s", acc.ID)
		c.JSON(http.StatusOK, server.H{
			"message":        "account and all associated recipes deleted successfully",
			"keycloakIssuer": idTokenClaim.Issuer,
		})
	}
}
