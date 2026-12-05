// SPDX-License-Identifier: MIT

package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/ottenwbe/recipes-manager/internal/version"
	log "github.com/sirupsen/logrus"
)

// AddServerAPIToHandler constructs the base API for the server, i.e., version and health
func AddServerAPIToHandler(handler Handler, healthCheck func() error) {
	// Register infrastructure endpoints at root level for compatibility with
	// Kubernetes liveness/readiness probes and load balancer health checks
	if gh, ok := handler.(*ginHandler); ok {
		gh.handler.GET("/version", func(c *gin.Context) { prepareVersionRoutes(c) })
		gh.handler.GET("/health", func(c *gin.Context) { prepareHealthRoute(c, healthCheck) })
	} else {
		// If handler is not ginHandler, this is a programming error that should not be silently ignored
		log.Panic("AddServerAPIToHandler requires a ginHandler implementation")
	}
}

// Version example
// @Summary Get the current version
// @Description Get the current version
// @Produce  json
// @Success 200 {object} version.Version
// @Router /version [get]
func prepareVersionRoutes(c *APICallContext) {
	c.JSON(http.StatusOK, version.AppVersion())
}

// Health example
// @Summary Health check endpoint
// @Description Returns the health status of the service
// @Produce json
// @Success 200 {object} map[string]string
// @Success 503 {object} map[string]string
// @Router /health [get]
func prepareHealthRoute(c *APICallContext, healthCheck func() error) {
	if err := healthCheck(); err != nil {
		c.JSON(http.StatusServiceUnavailable, H{"status": "unhealthy", "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, H{"status": "ok"})
}
