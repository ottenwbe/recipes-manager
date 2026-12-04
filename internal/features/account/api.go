// SPDX-License-Identifier: MIT

package account

import (
	"context"
	"errors"
	"net/http"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
	"golang.org/x/oauth2"
)

// AuthStatusResponse is the response of the authentication status endpoint
type AuthStatusResponse struct {
	KeycloakEnabled bool `json:"keycloakEnabled"`
	Authenticated   bool `json:"authenticated"`
	// AccountID is the account ID of the authenticated user (only set when authenticated)
	AccountID *models.AccID `json:"accountId,omitempty"`
}

// AuthKeyCloakAPI for authorization
type AuthKeyCloakAPI struct {
	handler        server.Handler
	repo           AccountRepository
	provider       *oidc.Provider
	keyCloakConfig *oauth2.Config
}

// AddAuthAPIsToHandler constructs an API for recipes
func AddAuthAPIsToHandler(handler server.Handler, repo AccountRepository) {

	keycloakEnabled := config.Config.GetBool(auth.KeycloakEnabledCfg)

	authKeyCloakApi := &AuthKeyCloakAPI{
		handler: handler,
		repo:    repo,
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
		v1.GET("/auth/keycloak/logout", a.handleLogout())
		v1.GET("/oauth", a.handleOAUTHResponse(a.keyCloakConfig, a.provider))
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

			// Create account if it doesn't exist (first-time login)
			if _, err := a.repo.FindAccountByIdentity(idTokenClaim.Issuer, idTokenClaim.Subject); err != nil {
				log.Infof("Creating new account for %s from OIDC provider %s", idTokenClaim.Subject, idTokenClaim.Issuer)
				_, err = a.repo.NewAccountWithIdentity(idTokenClaim.Email, idTokenClaim.Issuer, idTokenClaim.Subject, models.KEYCLOAK)
				if err != nil {
					log.Errorf("Failed to create account: %v", err)
					c.Redirect(http.StatusFound, "/401")
					return
				}
			}

			// Redirect back to the original URL or to home page
			redirectUrl := currentState.URL
			if redirectUrl == "" {
				redirectUrl = "/"
			}
			c.Redirect(http.StatusFound, redirectUrl)
		} else {
			log.Debug("State not found")
			c.Redirect(http.StatusFound, "/401")
		}
	}
}

func (a *AuthKeyCloakAPI) tryStoreAccountIfSignup(idTokenClaim *auth.IDTokenClaim, currentState *auth.State) {

	log.Infof("Signup request %v", currentState.Signup)

	if currentState.Signup {
		_, err := a.repo.NewAccountWithIdentity(idTokenClaim.Email, idTokenClaim.Issuer, idTokenClaim.Subject, models.KEYCLOAK)
		if err != nil {
			log.Error("Account was already saved", err)
		}
	}
}

func getTokenFromKeyCloak(keyCloakConfig *oauth2.Config, code string, verifier string) (*auth.Token, error) {
	token, err := keyCloakConfig.Exchange(context.Background(), code, oauth2.VerifierOption(verifier))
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
// @Description Get the token for a user
// @Tags Auth
// @Produce json
// @Success 200 {integer} number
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

		if _, err := a.repo.FindAccountByIdentity(idTokenClaim.Issuer, idTokenClaim.Subject); err != nil {
			log.WithError(err).Error("Token Could Not Be Reused")
			c.String(http.StatusNotFound, "you have to signup first")
			return
		}

		log.Debug("Token Reused")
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
func (*AuthKeyCloakAPI) getKeyCloakLogin(keyCloakConfig *oauth2.Config) func(c *server.APICallContext) {
	return func(c *server.APICallContext) {

		signup := c.Query("signup")
		url := c.Query("returnTo")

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

// handleLogout documentation
// @Summary Logout by deleting the token
// @Description Logout by deleting the token.
// @Tags Auth
// @Produce json
// @Success 200 {integer} number
// @Router /auth/keycloak/logout [get]
func (*AuthKeyCloakAPI) handleLogout() func(c *server.APICallContext) {
	return func(c *server.APICallContext) {
		auth.DeleteTokenCookie(c.Writer)
		c.JSON(http.StatusOK, nil)
	}
}
