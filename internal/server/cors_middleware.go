// SPDX-License-Identifier: MIT

package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// corsMiddleware adds the configured CORS headers to the response and answers
// CORS preflight (OPTIONS) requests.
// The CORS specification does not allow combining a wildcard origin with
// credentials. If a wildcard is configured, echo back the request origin
// instead so that credentialed cross-origin requests remain valid.
func (g *ginHandler) corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		allowOrigin := g.corsOrigin

		if allowOrigin == "*" {
			allowOrigin = origin
			if allowOrigin == "" {
				allowOrigin = "*"
			}
		}

		allowed := true
		if allowOrigin != "*" && origin != "" && origin != allowOrigin {
			allowed = false
		}

		if !allowed {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}

		c.Writer.Header().Set("Access-Control-Allow-Origin", allowOrigin)
		if allowOrigin != "*" {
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
