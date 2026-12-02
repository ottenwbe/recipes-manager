// SPDX-License-Identifier: MIT

package account

import (
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"
	log "github.com/sirupsen/logrus"
)

// NewAuthMiddleware creates a gin authentication middleware that authenticates
// api calls via keycloak. The actual token verification is delegated to a
// generic OAuth 2.0 / OpenID Connect middleware. If keycloak authentication is
// disabled in the configuration, the middleware allows the request through.
//
// The accountRepo parameter is used to look up accounts after successful authentication.
func NewAuthMiddleware(accountRepo AccountRepository) gin.HandlerFunc {
	if !config.Config.GetBool(auth.KeycloakEnabledCfg) {
		return func(c *server.APICallContext) {
			c.Next()
		}
	}
	provider, keyCloakConfig, err := auth.NewKeycloakProviderAndConfig()
	if err != nil {
		log.WithError(err).Fatalf("Failed to prepare Keycloak API: %v", err)
	}
	return auth.NewOAuthMiddleware(
		provider,
		keyCloakConfig,
		[]string{"/api/v1/auth", "/api/v1/oauth", "/api/v1/version", "/api/v1/health"},
		func(c *gin.Context, claims map[string]interface{}) error {
			email, ok := claims["email"].(string)
			if !ok || len(email) == 0 {
				return errors.New("email claim missing in id token")
			}
			acc, err := accountRepo.FindAccount(email)
			if err != nil {
				return errors.New("account not found")
			}
			c.Set("account", acc)
			return nil
		})
}
