// SPDX-License-Identifier: MIT

package account

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
	"golang.org/x/oauth2"
)

// AuthStatusResponse is the response of the authentication status endpoint

// AuthStatusResponse is the response of the authentication status endpoint
type AuthStatusResponse struct {
	KeycloakEnabled bool `json:"keycloakEnabled"`
	Authenticated   bool `json:"authenticated"`
}

// AuthKeyCloakAPI for authorization
type AuthKeyCloakAPI struct {
	handler        server.Handler
	db             *MongoAccountService
	provider       *oidc.Provider
	keyCloakConfig *oauth2.Config
}

// AddAuthAPIsToHandler constructs an API for recipes
func AddAuthAPIsToHandler(handler server.Handler, database db.DB) {

	keycloakEnabled := config.Config.GetBool(auth.KeycloakEnabledCfg)

	authKeyCloakApi := &AuthKeyCloakAPI{
		handler: handler,
		db:      NewMongoAccountService(database),
	}

	if keycloakEnabled {
		if handler == nil {
			log.WithField("Component", "Auth Keycloak API").Fatal("No handler defined")
			return
		}

		provider, keyCloakConfig, err := newKeycloakProviderAndConfig()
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
		if keycloakEnabled && a.provider != nil && a.keyCloakConfig != nil {
			token, err := auth.GetTokenFromCookie(c, a.provider, a.keyCloakConfig)
			if err == nil {
				if idTokenClaim, err := auth.GetClaims(a.provider, a.keyCloakConfig, token); err == nil {
					if idTokenClaim.Email != "" {
						if _, err := a.db.FindAccount(idTokenClaim.Email); err == nil {
							authenticated = true
						}
					}
				}
			}
		}
		c.JSON(http.StatusOK, AuthStatusResponse{
			KeycloakEnabled: keycloakEnabled,
			Authenticated:   authenticated,
		})
	}
}

func newKeycloakProviderAndConfig() (*oidc.Provider, *oauth2.Config, error) {
	return auth.NewKeycloakProviderAndConfig()
}

// NewAuthMiddleware creates a gin authentication middleware that authenticates
// api calls via keycloak. The actual token verification is delegated to a
// generic OAuth 2.0 / OpenID Connect middleware. If keycloak authentication is
// disabled in the configuration, the middleware allows the request through.
func NewAuthMiddleware(database db.DB) gin.HandlerFunc {
	if !config.Config.GetBool(auth.KeycloakEnabledCfg) {
		return func(c *server.APICallContext) {
			c.Next()
		}
	}
	provider, keyCloakConfig, err := newKeycloakProviderAndConfig()
	if err != nil {
		log.WithError(err).Fatalf("Failed to prepare Keycloak API: %v", err)
	}
	authService := NewMongoAccountService(database)
	return auth.NewOAuthMiddleware(
		provider,
		keyCloakConfig,
		[]string{"/api/v1/auth", "/api/v1/oauth", "/api/v1/version", "/api/v1/health"},
		func(c *gin.Context, claims map[string]interface{}) error {
			email, ok := claims["email"].(string)
			if !ok || len(email) == 0 {
				return errors.New("email claim missing in id token")
			}
			acc, err := authService.FindAccount(email)
			if err != nil {
				return errors.New("account not found")
			}
			c.Set("account", acc)
			return nil
		})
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
		sessionState := c.Query("session_state")
		code := c.Query("code")

		log.WithField("state", state).
			WithField("session", sessionState).
			Info("code")

		if currentState := auth.States.FindAndDelete(state); currentState != nil {

			token, err := getTokenFromKeyCloak(keyCloakConfig, code)
			if err != nil {
				c.Redirect(http.StatusUnauthorized, "/401")
				return
			}

			auth.WriteTokenToCookie(c.Writer, keyCloakConfig, provider, token)

			idTokenClaim, err := auth.GetClaims(provider, keyCloakConfig, token)
			if err != nil {
				log.Error("Signup error", err)
				c.Redirect(http.StatusUnauthorized, "/401")
				return
			}

			a.tryStoreAccountIfSignup(idTokenClaim, currentState)

			if _, err := a.db.FindAccount(idTokenClaim.Email); err == nil {
				c.Redirect(http.StatusFound, "/")
			} else {
				c.Redirect(http.StatusNotFound, "/401")
			}
		} else {
			log.Debug("State not found")
			c.Redirect(http.StatusNotFound, "/401")
		}
	}
}

func (a *AuthKeyCloakAPI) tryStoreAccountIfSignup(idTokenClaim *auth.IDTokenClaim, currentState *auth.State) {

	log.Infof("Signup request %v", currentState.Signup)

	if currentState.Signup {
		_, err := a.db.NewAccount(idTokenClaim.Email, models.KEYCLOAK)
		if err != nil {
			log.Error("Account was already saved", err)
		}
	}
}

func getTokenFromKeyCloak(keyCloakConfig *oauth2.Config, code string) (*auth.Token, error) {
	token, err := keyCloakConfig.Exchange(context.Background(), code)
	if err != nil {
		log.Error(err)
		return nil, err
	}

	s, err := json.Marshal(token) // #nosec
	if err != nil {
		log.Error("Could Not Unmarshal Token", err)
	}
	log.Debugf("Token received %s", s)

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

		if token, err := auth.GetTokenFromCookie(c, provider, keyCloakConfig); err != nil {
			c.String(http.StatusNotFound, "you have to login first")
		} else {
			idTokenClaim, err := auth.GetClaims(provider, keyCloakConfig, token)
			if err != nil {
				log.Error("Token Claims Not Found", err)
				c.String(http.StatusNotFound, "try and login or signup again")
			} else {
				if _, err := a.db.FindAccount(idTokenClaim.Email); err == nil {
					log.Debug("Token Reused")
					c.JSON(http.StatusOK, token)
				} else {
					log.Error("Token Could Not Be Reused", err)
					c.String(http.StatusNotFound, "you have to signup first")
				}
			}
		}
	}
}

// getKeyCloakLogin documentation
// @Summary Login by creating a token
// @Description Login by creating a token
// @Tags Auth
// @Produce json
// @Success 200 {integer} number
// @Router /auth/keycloak/login [get]
func (*AuthKeyCloakAPI) getKeyCloakLogin(keyCloakConfig *oauth2.Config) func(c *server.APICallContext) {
	return func(c *server.APICallContext) {

		signup := c.Query("signup")
		url := c.Query("returnTo")

		state := auth.States.CreateState(url, signup == "true")

		authCodeURL := keyCloakConfig.AuthCodeURL(state.StateString)
		log.Debugf("Open %s\n", authCodeURL)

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
