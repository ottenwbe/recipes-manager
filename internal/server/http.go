// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/gin-gonic/contrib/ginrus"
	"github.com/gin-gonic/gin"
	log "github.com/sirupsen/logrus"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	"github.com/ottenwbe/recipes-manager/internal/config"

	// based on swagger documentation
	_ "github.com/ottenwbe/recipes-manager/docs"
)

const (
	baseAPIPath = "api"

	// AddressCfg key for configuration
	AddressCfg = "html.address"
	// CorsOriginCfg key for configuration
	CorsOriginCfg = "html.cors.origin"

	// MaxRequestBodyBytes limits the size of a request body (1 MB) to prevent
	// memory-exhaustion via oversized payloads on endpoints that bind JSON
	MaxRequestBodyBytes = 1 << 20
)

func init() {
	config.Config.SetDefault(AddressCfg, ":8080")
	config.Config.SetDefault(CorsOriginCfg, "*")
}

// Routes is managing a set of API endpoints.
// Routes implementation(s) call handler function to perform typical CRUD operations (GET, 	POST, PATCH, ...).
type Routes interface {
	// Route is created to a specific set of endpoints
	Route(string) Routes
	// GET endpoint is added to the routes set and registers a corresponding handler
	GET(string, func(c *APICallContext))
	// Path returns the base path
	Path() string
	// PATCH endpoint is added to the routes set and registers a corresponding handler
	PATCH(string, func(c *APICallContext))
	// POST endpoint is added to the routes set and registers a corresponding handler
	POST(string, func(c *APICallContext))
	// PUT endpoint is added to the routes set and registers a corresponding handler
	PUT(string, func(c *APICallContext))
	// DELETE endpoint is added to the routes set and registers a corresponding handler
	DELETE(string, func(c *APICallContext))
}

// Handler is a facade for a HTTP handler and can be implemented by a concrete handler like gin.
type Handler interface {
	API(version int16) Routes
	http.Handler
}

// APICallContext is a facade for any concrete Context, e.g. gins
type APICallContext = gin.Context

// H is a facade for the response map
type H = gin.H

// NewHandler creates a handler for API calls with a pre-configured ADDRESS
// An optional authentication middleware can be registered to protect the API
// endpoints (e.g., the Keycloak authentication middleware of the account feature).
func NewHandler(corsOrigin string, authMiddleware ...gin.HandlerFunc) Handler {
	handler := &ginHandler{
		handler:      gin.New(),
		routerGroups: make(map[string]Routes),
		corsOrigin:   corsOrigin,
	}
	// SECURITY: Set trusted proxies to prevent IP spoofing in X-Forwarded-For headers
	// By default, Gin trusts all proxies. This should be configured based on deployment.
	// For now, we set it to nil (no trusted proxies) which means only direct connections
	// are trusted. In production, this should be set to the actual proxy IPs.
	handler.handler.SetTrustedProxies(nil)
	if len(authMiddleware) > 0 {
		// Use all provided middleware functions, not just the first one
		handler.handler.Use(authMiddleware...)
	}
	handler.configure()
	return handler
}

type ginHandler struct {
	handler      *gin.Engine
	routerGroups map[string]Routes
	corsOrigin   string
}

func (g *ginHandler) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	g.handler.ServeHTTP(writer, request)
}

func (g *ginHandler) addSubGroup(groupName string, subGroupName string) Routes {
	rg, ok := g.routerGroups[groupName]
	if !ok {
		// we create the missing group if it cannot be found
		rg = g.route(groupName)
		g.routerGroups[groupName] = rg
	}
	return rg.Route(subGroupName)
}

func v(version int16) string {
	return fmt.Sprintf("v%v", version)
}

// API registers the endpoint /api/v<version> and returns a group of endpoints under /api/v<version>
func (g *ginHandler) API(version int16) Routes {
	rg, ok := g.routerGroups[v(version)]
	if !ok {
		rg = g.addSubGroup(baseAPIPath, v(version))
		g.routerGroups[v(version)] = rg
	}
	return rg
}

func (g *ginHandler) route(route string) Routes {
	return &ginRoutes{g.handler.Group(route)}
}

// configure the default middleware with a logger and recovery (crash-free) middleware
func (g *ginHandler) configure() {

	url := ginSwagger.URL("/swagger/doc.json") // The url pointing to API definition
	g.handler.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler, url))

	g.handler.Use(ginrus.Ginrus(log.StandardLogger(), time.RFC3339, true))
	g.handler.Use(g.securityHeadersMiddleware())
	g.handler.Use(g.corsMiddleware())
	g.handler.Use(NewRateLimitMiddleware())
	// Return 500 if there was a panic.
	g.handler.Use(gin.Recovery())
}

type ginRoutes struct {
	rg *gin.RouterGroup
}

func (g *ginRoutes) Route(path string) Routes {
	return &ginRoutes{g.rg.Group(path)}
}

// GET endpoint for a specific path and a corresponding handler
func (g *ginRoutes) GET(path string, handler func(c *APICallContext)) {
	g.rg.GET(path, handler)
}

// PUT endpoint for a specific path and a corresponding handler
func (g *ginRoutes) PUT(path string, handler func(c *APICallContext)) {
	g.rg.PUT(path, handler)
}

// DELETE endpoint for a specific path and a corresponding handler
func (g *ginRoutes) DELETE(path string, handler func(c *APICallContext)) {
	g.rg.DELETE(path, handler)
}

// PATCH endpoint for a specific path and a corresponding handler
func (g *ginRoutes) PATCH(path string, handler func(c *APICallContext)) {
	g.rg.PATCH(path, handler)
}

// POST endpoint for a specific path and a corresponding handler
func (g *ginRoutes) POST(path string, handler func(c *APICallContext)) {
	g.rg.POST(path, handler)
}

// Path of the given route
func (g *ginRoutes) Path() string {
	return g.rg.BasePath()
}

// securityHeadersMiddleware adds security-related HTTP headers
func (g *ginHandler) securityHeadersMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Prevent MIME type sniffing
		c.Header("X-Content-Type-Options", "nosniff")

		// Prevent clickjacking
		c.Header("X-Frame-Options", "DENY")

		// Enable XSS filter
		c.Header("X-XSS-Protection", "1; mode=block")

		// Referrer policy
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")

		// Permissions policy (formerly Feature-Policy)
		c.Header("Permissions-Policy", "geolocation=(), microphone=(), camera=()")

		// Cache control for sensitive pages
		c.Header("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
		c.Header("Pragma", "no-cache")

		c.Next()
	}
}

// Server interface which extends the http.Server
type Server struct {
	Address       string
	server        *http.Server
	stopWaitGroup *sync.WaitGroup
	closeOnce     sync.Once
	serverError   error
}

// NewServerWithAddress creates a new server that listens on the configured
// ADDRESS (html.address) and serves the given handler
func NewServerWithAddress(handler http.Handler) *Server {
	return &Server{
		Address: config.Config.GetString(AddressCfg),
		server: &http.Server{
			Addr:           config.Config.GetString(AddressCfg),
			Handler:        limitRequestBody(handler),
			ReadTimeout:    5 * time.Second,
			WriteTimeout:   10 * time.Second,
			IdleTimeout:    30 * time.Second,
			MaxHeaderBytes: 1 << 20, // 1 MB
		},
		stopWaitGroup: &sync.WaitGroup{}}
}

// limitRequestBody wraps the handler so that request bodies are capped at
// MaxRequestBodyBytes; larger bodies make body reads fail (handlers respond
// with 4xx) instead of exhausting memory.
func limitRequestBody(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBodyBytes)
		handler.ServeHTTP(w, r)
	})
}

// Run the server for the API
func (s *Server) Run() *sync.WaitGroup {
	s.listenAndServe()
	s.ensureGracefulShutdown()
	return s.stopWaitGroup
}

// Close the server
func (s *Server) Close() error {
	var err error
	s.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err = s.server.Shutdown(ctx)
	})
	return err
}

func (s *Server) listenAndServe() {
	s.stopWaitGroup.Go(
		func() {
			if err := s.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Errorf("Server's not running: %s\n", err)
				s.serverError = err
			}
		})
}

// ServerError returns any error that occurred during server startup (ListenAndServe)
func (s *Server) ServerError() error {
	return s.serverError
}

func (s *Server) ensureGracefulShutdown() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-c
		log.Info("Shutting down Application")
		_ = s.Close()
	}()
}
