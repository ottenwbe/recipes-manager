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
	SecurityRequireAuthForReadCfg = "account.security_require_auth_for_read"
)

// exemptPathPrefixes are the path prefixes that do not require authentication
// for any HTTP method, e.g., "/api/v1/auth" for login endpoints or
// "/health" for infra endpoints.
var exemptPathPrefixes = []string{
	"/api/v1/auth", "/api/v1/oauth",
	"/version", "/health",
}

// AuthMiddleware holds the configuration for authentication middleware
type AuthMiddleware struct {
	cfg         config.RecipeConfig
	accountRepo AccountRepository
}

// exemptGETPathPrefixes are path prefixes that allow unauthenticated read-only
// (GET) access, e.g., viewing recipes. Writes on the same paths still require
// authentication.
// For Phase 1, this is controlled by SecurityRequireAuthForReadCfg configuration.
// When requireAuthenticationForRead is true, /api/v1/recipes is NOT in this list.
func (m *AuthMiddleware) getExemptGETPathPrefixes() []string {
	requireAuthForRead := m.cfg.GetBool(SecurityRequireAuthForReadCfg)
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
func NewAuthMiddleware(cfg config.RecipeConfig, accountRepo AccountRepository) gin.HandlerFunc {
	// Set module-specific defaults
	cfg.SetDefault(SecurityRequireAuthForReadCfg, true)

	middleware := &AuthMiddleware{
		cfg:         cfg,
		accountRepo: accountRepo,
	}
	return middleware.newAuthMiddleware(OnAuthenticatedCallback(accountRepo))
}

// NewAuthMiddlewareWithType creates a middleware that also validates account type.
// This is useful when you need to restrict access to users with a specific account type.
func NewAuthMiddlewareWithType(cfg config.RecipeConfig, accountRepo AccountRepository, accountType models.Type) gin.HandlerFunc {
	// Set module-specific defaults
	cfg.SetDefault(SecurityRequireAuthForReadCfg, true)

	middleware := &AuthMiddleware{
		cfg:         cfg,
		accountRepo: accountRepo,
	}
	return middleware.newAuthMiddlewareWithType(accountRepo, accountType)
}

// newAuthMiddleware builds the keycloak authentication middleware around the
// given onAuthenticated callback. If keycloak authentication is disabled in
// the configuration, the middleware allows the request through.
func (m *AuthMiddleware) newAuthMiddleware(onAuthenticated func(c *gin.Context, claims map[string]interface{}) error) gin.HandlerFunc {
	if !m.cfg.GetBool(auth.KeycloakEnabledCfg) {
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
			claims["iss"] = m.cfg.GetString(auth.KeycloakAddressCfg)
		}
		return onAuthenticated(c, claims)
	}
	return auth.NewOAuthMiddleware(
		provider,
		keyCloakConfig,
		exemptPathPrefixes,
		m.getExemptGETPathPrefixes(),
		onAuthenticatedWithIssuer,
	)
}

// newAuthMiddlewareWithType builds the keycloak authentication middleware with type validation
func (m *AuthMiddleware) newAuthMiddlewareWithType(accountRepo AccountRepository, accountType models.Type) gin.HandlerFunc {
	return m.newAuthMiddleware(OnAuthenticatedWithTypeCallback(accountRepo, accountType))
}
