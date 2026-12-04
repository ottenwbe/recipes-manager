// SPDX-License-Identifier: MIT

package auth

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"
)

// AuthContextKey is the gin context key under which a successfully verified
// authentication context is stored for downstream handlers.
const AuthContextKey = "auth"

// NewOAuthMiddleware creates a gin authentication middleware based on an
// OpenID Connect provider. The middleware is generic and can be used for any
// OAuth 2.0 / OpenID Connect protected endpoint (e.g., Keycloak or other identity providers).
//
// Tokens are read from the cookie with the given name or from the
// "Authorization: Bearer <token>" header. If token verification fails, a refresh
// token is used to obtain a new token (with rotation) before failing.
//
// exemptPathPrefixes contains the path prefixes that do not require authentication
// for any HTTP method, e.g., "/api/v1/auth" for login endpoints or "/api/v1/health"
// for infra endpoints.
//
// exemptGETPathPrefixes contains path prefixes that do not require authentication
// for read-only GET requests only. This allows public read access (e.g., listing
// recipes) while writes on the same paths still require a valid token.
//
// onAuthenticated is called after successful verification. It receives the
// verified claims and may reject the request (by returning an error), in which
// case the middleware responds with 401 Unauthorized.
func NewOAuthMiddleware(
	provider *oidc.Provider,
	config *oauth2.Config,
	exemptPathPrefixes []string,
	exemptGETPathPrefixes []string,
	onAuthenticated func(c *gin.Context, claims map[string]interface{}) error,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		if isPathExempt(c.Request.URL.Path, c.Request.Method, exemptPathPrefixes, exemptGETPathPrefixes) {
			c.Next()
			return
		}

		token := extractBearerToken(c)
		if len(token) == 0 {
			token = getCookie(c, AuthTokenCookieName)
		}
		if len(token) == 0 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing token"})
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		verifier := NewIDTokenVerifier(provider, config.ClientID)
		idToken, err := verifier.Verify(ctx, token)
		if err == nil {
			err = CheckIssuer(provider, idToken)
		}
		if err != nil {
			refreshToken := getCookie(c, AuthRefreshTokenCookieName)
			if len(refreshToken) == 0 {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
				return
			}
			tokenSource := config.TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken})
			newToken, refreshErr := tokenSource.Token()
			if refreshErr != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
				return
			}
			if len(newToken.RefreshToken) > 0 {
				refreshCookie := &http.Cookie{
					Name:     AuthRefreshTokenCookieName,
					Value:    newToken.RefreshToken,
					MaxAge:   int(AuthRefreshTokenCookieMaxAge),
					Path:     "/",
					Secure:   true,
					HttpOnly: true,
					SameSite: http.SameSiteLaxMode,
				}
				http.SetCookie(c.Writer, refreshCookie)
			}

			// Set the new access token in a cookie so subsequent requests use it
			accessCookie := &http.Cookie{
				Name:     AuthTokenCookieName,
				Value:    newToken.AccessToken,
				MaxAge:   12 * 60 * 60, // 12 hours
				Path:     "/",
				Secure:   true,
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
			}
			http.SetCookie(c.Writer, accessCookie)

			userInfo, userErr := provider.UserInfo(ctx, tokenSource)
			if userErr != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
				return
			}
			claims := map[string]interface{}{}
			if err := userInfo.Claims(&claims); err != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "could not determine id token"})
				return
			}
			if err := onAuthenticated(c, claims); err != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
				return
			}
			c.Set(AuthContextKey, claims)
			c.Next()
			return
		}

		claims := map[string]interface{}{}
		if err := idToken.Claims(&claims); err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "could not determine id token"})
			return
		}
		if err := onAuthenticated(c, claims); err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			return
		}
		c.Set(AuthContextKey, claims)
		c.Next()
	}
}

// isPathExempt reports whether the request path is exempt from authentication.
// Paths matching exemptPathPrefixes are exempt for all methods; paths matching
// exemptGETPathPrefixes are exempt for GET requests only.
//
// Note: /api/v1/recipes/me requires authentication even though it starts with
// /api/v1/recipes, so we explicitly exclude it from the GET exemptions.
func isPathExempt(path string, method string, exemptPathPrefixes []string, exemptGETPathPrefixes []string) bool {
	// Specific paths that should never be exempt, even if they match a prefix
	if path == "/api/v1/recipes/me" {
		return false
	}

	for _, prefix := range exemptPathPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	if method == http.MethodGet {
		for _, prefix := range exemptGETPathPrefixes {
			if strings.HasPrefix(path, prefix) {
				// Double-check: if the path is exactly /api/v1/recipes/me, don't exempt
				if path == "/api/v1/recipes/me" {
					return false
				}
				return true
			}
		}
	}
	return false
}

// extractBearerToken reads the bearer token from the authorization header
func extractBearerToken(c *gin.Context) string {
	authorization := c.GetHeader("Authorization")
	if len(authorization) > len("Bearer ") && authorization[:len("Bearer ")] == "Bearer " {
		return strings.TrimSpace(authorization[len("Bearer "):])
	}
	return ""
}

// getCookie reads a cookie value by name
func getCookie(c *gin.Context, name string) string {
	value, err := c.Cookie(name)
	if err != nil {
		return ""
	}
	return value
}
