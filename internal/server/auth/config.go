// SPDX-License-Identifier: MIT

package auth

import (
	"context"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"golang.org/x/oauth2"
)

// Cookie configuration constants
const (
	// AuthTokenCookieName is the default cookie name that carries the bearer token
	AuthTokenCookieName = "token"

	// AuthRefreshTokenCookieName is the default cookie name that carries the refresh token
	AuthRefreshTokenCookieName = "refreshToken"

	// AuthRefreshTokenCookieMaxAge is the maximum age (in seconds) of the refresh token cookie
	AuthRefreshTokenCookieMaxAge = 30 * 24 * 60 * 60 // 30 days
)

// Keycloak configuration constants
const (
	// KeycloakAddressCfg key for configuration
	KeycloakAddressCfg = "keycloak.address"
	// KeycloakClientSecretCfg key for configuration
	KeycloakClientSecretCfg = "keycloak.clientSecret"
	// KeyCloakClientIDCfg key for configuration
	KeyCloakClientIDCfg = "keycloak.clientID"
	// KeyCloakHostCfg key for configuration
	KeyCloakHostCfg = "keycloak.host"
	// KeycloakEnabledCfg key for configuration
	KeycloakEnabledCfg = "keycloak.enabled"
	// AllowUnauthenticatedWritesCfg explicitly enables recipe writes without authentication.
	AllowUnauthenticatedWritesCfg = "security.allowUnauthenticatedWrites"
)

func init() {
	config.Config.SetDefault(KeycloakEnabledCfg, false)
	config.Config.SetDefault(AllowUnauthenticatedWritesCfg, false)
	config.Config.SetDefault(KeycloakAddressCfg, "http://localhost:8081/auth/realms/recipes")
	config.Config.SetDefault(KeyCloakHostCfg, "localhost")
}

// NewKeycloakProviderAndConfig creates a new OIDC provider and OAuth2 config for Keycloak
func NewKeycloakProviderAndConfig() (*oidc.Provider, *oauth2.Config, error) {
	keycloakAddress := config.Config.GetString(KeycloakAddressCfg)
	keyCloakClientID := config.Config.GetString(KeyCloakClientIDCfg)
	keyCloakClientSecret := config.Config.GetString(KeycloakClientSecretCfg)
	keyCloakHost := EnsureHTTPScheme(config.Config.GetString(KeyCloakHostCfg))

	provider, err := oidc.NewProvider(context.Background(), keycloakAddress)
	if err != nil {
		return nil, nil, err
	}

	keyCloakConfig := &oauth2.Config{
		ClientID:     keyCloakClientID,
		ClientSecret: keyCloakClientSecret,
		RedirectURL:  keyCloakHost + "/api/v1/oauth",
		Endpoint:     provider.Endpoint(),
		Scopes:       []string{oidc.ScopeOpenID, "email", oidc.ScopeOfflineAccess},
	}
	return provider, keyCloakConfig, nil
}

// Ensure redirect URL has a scheme
func EnsureHTTPScheme(host string) string {
	if len(host) > 0 && !strings.HasPrefix(host, "http") {
		return "http://" + host
	}
	return host
}
