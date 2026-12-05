// SPDX-License-Identifier: MIT

package account

import (
	"github.com/gin-gonic/gin"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
)

const (
	// SecurityRequireAuthForReadCfg is the config key for requiring authentication for read operations
	SecurityRequireAuthForReadCfg = "security.requireAuthenticationForRead"
)

func init() {
	// Default: require authentication for read operations (Phase 1)
	config.Config.SetDefault(SecurityRequireAuthForReadCfg, true)
}

// exemptPathPrefixes are the path prefixes that do not require authentication
// for any HTTP method, e.g., "/api/v1/auth" for login endpoints or
// "/health" for infra endpoints.
var exemptPathPrefixes = []string{
	"/api/v1/auth", "/api/v1/oauth",
	"/version", "/health",
}

// exemptGETPathPrefixes are path prefixes that allow unauthenticated read-only
// (GET) access, e.g., viewing recipes. Writes on the same paths still require
// authentication.
// For Phase 1, this is controlled by SecurityRequireAuthForReadCfg configuration.
// When requireAuthenticationForRead is true, /api/v1/recipes is NOT in this list.
func getExemptGETPathPrefixes() []string {
	requireAuthForRead := config.Config.GetBool(SecurityRequireAuthForReadCfg)
	if requireAuthForRead {
		// Phase 1: Require authentication for all recipe read operations
		return []string{}
	}
	// Backward compatibility: Allow unauthenticated read access
	return []string{"/api/v1/recipes"}
}

// NewAuthMiddleware creates a gin authentication middleware that authenticates
// api calls via keycloak. The actual token verification is delegated to a
// generic OAuth 2.0 / OpenID Connect middleware. If keycloak authentication is
// disabled in the configuration, the middleware allows the request through.
//
// The accountRepo parameter is used to look up accounts after successful authentication.
func NewAuthMiddleware(accountRepo AccountRepository) gin.HandlerFunc {
	return newAuthMiddleware(OnAuthenticatedCallback(accountRepo))
}

// NewAuthMiddlewareWithType creates a middleware that also validates account type.
// This is useful when you need to restrict access to users with a specific account type.
func NewAuthMiddlewareWithType(accountRepo AccountRepository, accountType models.Type) gin.HandlerFunc {
	return newAuthMiddleware(OnAuthenticatedWithTypeCallback(accountRepo, accountType))
}

// newAuthMiddleware builds the keycloak authentication middleware around the
// given onAuthenticated callback. If keycloak authentication is disabled in
// the configuration, the middleware allows the request through.
func newAuthMiddleware(onAuthenticated func(c *gin.Context, claims map[string]interface{}) error) gin.HandlerFunc {
	if !config.Config.GetBool(auth.KeycloakEnabledCfg) {
		return func(c *server.APICallContext) {
			c.Next()
		}
	}
	provider, keyCloakConfig, err := auth.NewKeycloakProviderAndConfig()
	if err != nil {
		log.WithError(err).Fatalf("Failed to prepare Keycloak API: %v", err)
	}
	onAuthenticatedWithIssuer := func(c *gin.Context, claims map[string]interface{}) error {
		if issuer, ok := claims["iss"].(string); !ok || issuer == "" {
			claims["iss"] = config.Config.GetString(auth.KeycloakAddressCfg)
		}
		return onAuthenticated(c, claims)
	}
	return auth.NewOAuthMiddleware(
		provider,
		keyCloakConfig,
		exemptPathPrefixes,
		getExemptGETPathPrefixes(),
		onAuthenticatedWithIssuer,
	)
}
