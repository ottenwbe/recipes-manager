// SPDX-License-Identifier: MIT

package server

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

// AuthTokenCookieName is the default cookie name that carries the bearer token
const AuthTokenCookieName = "token"

// AuthRefreshTokenCookieName is the default cookie name that carries the refresh token
const AuthRefreshTokenCookieName = "refreshToken"

// AuthRefreshTokenCookieMaxAge is the maximum age (in seconds) of the refresh token cookie
const AuthRefreshTokenCookieMaxAge = 30 * 24 * 60 * 60 // 30 days

// NewOAuthAuthMiddleware creates a gin authentication middleware based on an
// OpenID Connect provider. The middleware is generic and can be used for any
// OAuth 2.0 / OpenID Connect protected endpoint (e.g., Keycloak or other identity providers).
//
// Tokens are read from the cookie with the given name or from the
// "Authorization: Bearer <token>" header. If token verification fails, a refresh
// token is used to obtain a new token (with rotation) before failing.
//
// exemptPathPrefixes contains the path prefixes that do not require authentication,
// e.g., "/api/v1/auth" for login endpoints or "/api/v1/health" for infra endpoints.
//
// onAuthenticated is called after successful verification. It receives the
// verified claims and may reject the request (by returning an error), in which
// case the middleware responds with 401 Unauthorized.
func NewOAuthAuthMiddleware(provider *oidc.Provider, config *oauth2.Config, tokenCookieName string, refreshTokenCookieName string, exemptPathPrefixes []string, onAuthenticated func(c *gin.Context, claims map[string]interface{}) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		requestPath := c.Request.URL.Path
		for _, prefix := range exemptPathPrefixes {
			if strings.HasPrefix(requestPath, prefix) {
				c.Next()
				return
			}
		}

		token := extractBearerToken(c)
		if len(token) == 0 {
			token = getCookie(c, tokenCookieName)
		}
		if len(token) == 0 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, H{"error": "missing token"})
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		verifier := provider.Verifier(&oidc.Config{ClientID: config.ClientID})
		idToken, err := verifier.Verify(ctx, token)
		if err != nil {
			refreshToken := getCookie(c, refreshTokenCookieName)
			if len(refreshToken) == 0 {
				c.AbortWithStatusJSON(http.StatusUnauthorized, H{"error": "unauthorized"})
				return
			}
			tokenSource := config.TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken})
			newToken, refreshErr := tokenSource.Token()
			if refreshErr != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, H{"error": "unauthorized"})
				return
			}
			if len(newToken.RefreshToken) > 0 {
				refreshCookie := &http.Cookie{
					Name:     refreshTokenCookieName,
					Value:    newToken.RefreshToken,
					MaxAge:   int(AuthRefreshTokenCookieMaxAge),
					Path:     "/",
					Secure:   true,
					HttpOnly: true,
					SameSite: http.SameSiteLaxMode,
				}
				http.SetCookie(c.Writer, refreshCookie)
			}
			userInfo, userErr := provider.UserInfo(ctx, tokenSource)
			if userErr != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, H{"error": "unauthorized"})
				return
			}
			claims := map[string]interface{}{}
			if err := userInfo.Claims(&claims); err != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, H{"error": "could not determine id token"})
				return
			}
			if err := onAuthenticated(c, claims); err != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, H{"error": err.Error()})
				return
			}
			c.Set(AuthContextKey, claims)
			c.Next()
			return
		}

		claims := map[string]interface{}{}
		if err := idToken.Claims(&claims); err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, H{"error": "could not determine id token"})
			return
		}
		if err := onAuthenticated(c, claims); err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, H{"error": err.Error()})
			return
		}
		c.Set(AuthContextKey, claims)
		c.Next()
	}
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
