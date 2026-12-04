// SPDX-License-Identifier: MIT

package auth

import (
	"context"
	"fmt"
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
	// KeycloakExternalAddressCfg key for configuration: browser-facing issuer
	// URL of the identity provider (e.g. a host-side port-forward). Optional;
	// when set, the browser-facing authorization endpoint is derived from it.
	KeycloakExternalAddressCfg = "keycloak.externalAddress"
	// AllowUnauthenticatedWritesCfg explicitly enables recipe writes without authentication.
	AllowUnauthenticatedWritesCfg = "security.allowUnauthenticatedWrites"
)

func init() {
	config.Config.SetDefault(KeycloakEnabledCfg, false)
	config.Config.SetDefault(AllowUnauthenticatedWritesCfg, false)
	config.Config.SetDefault(KeycloakAddressCfg, "http://localhost:8081/auth/realms/recipes")
	config.Config.SetDefault(KeyCloakHostCfg, "localhost")
	config.Config.SetDefault(KeycloakExternalAddressCfg, "")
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

	// The authorization endpoint is browser-facing: prefer the configured
	// external address (e.g. http://127.0.0.1:32173 via a local port-forward) so
	// the browser is redirected to a URL it can resolve. The token endpoint
	// stays with the discovery-based (in-cluster) endpoint, because the backend
	// itself exchanges the code there.
	if externalAddress := config.Config.GetString(KeycloakExternalAddressCfg); externalAddress != "" {
		keyCloakConfig.Endpoint.AuthURL = strings.TrimRight(externalAddress, "/") + "/protocol/openid-connect/auth"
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

// NewIDTokenVerifier builds an OIDC verifier for the given provider and client.
// When keycloak.externalAddress is configured, the strict issuer check is
// relaxed (SkipIssuerCheck) because tokens obtained through the browser-facing
// external URL carry that issuer; callers must then run CheckIssuer.
func NewIDTokenVerifier(provider *oidc.Provider, clientID string) *oidc.IDTokenVerifier {
	cfg := &oidc.Config{ClientID: clientID}
	if config.Config.GetString(KeycloakExternalAddressCfg) != "" {
		cfg.SkipIssuerCheck = true
	}
	return provider.Verifier(cfg)
}

// CheckIssuer verifies the iss claim against the allowed issuers: the discovery
// issuer (keycloak.address) and, when configured, keycloak.externalAddress. It
// must be called after Verify when NewIDTokenVerifier skipped the issuer check.
func CheckIssuer(provider *oidc.Provider, idToken *oidc.IDToken) error {
	external := config.Config.GetString(KeycloakExternalAddressCfg)
	if external == "" {
		return nil
	}
	var claims struct {
		Issuer string `json:"iss"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return err
	}
	// provider.Issuer() is not exported in go-oidc; NewProvider enforces that the
	// discovery issuer equals keycloak.address, so compare against that.
	address := config.Config.GetString(KeycloakAddressCfg)
	if claims.Issuer != address && claims.Issuer != external {
		return fmt.Errorf("oidc: id token issued by a different provider, expected %q or %q got %q", address, external, claims.Issuer)
	}
	return nil
}
