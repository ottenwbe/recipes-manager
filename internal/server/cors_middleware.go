// SPDX-License-Identifier: MIT

package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// corsMiddleware adds the configured CORS headers to the response and answers
// CORS preflight (OPTIONS) requests.
//
// Security: a wildcard origin ("*") is answered with "*" and WITHOUT
// Access-Control-Allow-Credentials — the CORS specification forbids combining
// a wildcard with credentials, and echoing an arbitrary request origin together
// with Allow-Credentials would allow any website to make credentialed
// (cookie-authenticated) cross-origin requests. If a specific origin is
// configured, only that origin is allowed and credentials are enabled.
func (g *ginHandler) corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		allowOrigin := g.corsOrigin

		allowed := true
		credentials := false
		if allowOrigin == "*" {
			// Wildcard: no credentials, never echo the request origin
			if origin != "" {
				allowed = true
			}
		} else {
			// Specific origin configured: allow exactly it (with credentials)
			credentials = true
			if origin != "" && origin != allowOrigin {
				allowed = false
			}
		}

		if !allowed {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}

		c.Writer.Header().Set("Access-Control-Allow-Origin", allowOrigin)
		if credentials {
			c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, PATCH, POST, PUT, DELETE")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}
