// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"fmt"
	log "github.com/sirupsen/logrus"

	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
	"github.com/ottenwbe/recipes-manager/internal/features/sources"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"
	"github.com/ottenwbe/recipes-manager/internal/version"
)

// @title Swagger API documentation for recipes-manager
// @version 1.0
// @description This is the API documentation for recipes-manager.

// @license.name MIT
// @license.url https://github.com/ottenwbe/recipes-manager/blob/master/LICENSE

// @BasePath /api/v1
func main() {
	log.Infof("Initializing cooking application version=%v API=%v", version.AppVersion().App, version.AppVersion().API)

	if err := run(); err != nil {
		log.WithError(err).Fatal("Recipes Manager backend application could not be started")
	}
}

func run() error {

	warnOnInsecureConfig()

	// configure the cooking app
	database, err := newDatabase()
	if err != nil {
		return err
	}
	defer closeDatabase(database)

	recipesDB, err := newRecipeDatabase(database)
	if err != nil {
		return err
	}

	srcRepository := newSources()

	handler, err := newHandler(database, recipesDB, srcRepository)
	if err != nil {
		return err
	}

	srv := newServer(handler)
	defer closeServer(srv)

	// start the application
	waitForStop := srv.Run()

	waitForStop.Wait()
	log.Info("Stopping cooking application")

	// Check if the server encountered an error during ListenAndServe
	// The server error is stored in the Server struct and can be checked here
	if srv.ServerError() != nil {
		return fmt.Errorf("server failed: %w", srv.ServerError())
	}

	return nil
}

// warnOnInsecureConfig logs prominent warnings when the service runs with a
// configuration that weakens security (e.g., authentication disabled or
// wildcard CORS while cookie-based auth is in use).
func warnOnInsecureConfig() {
	if !config.Config.GetBool(auth.KeycloakEnabledCfg) {
		if config.Config.GetBool(auth.AllowUnauthenticatedWritesCfg) {
			log.Warn("SECURITY WARNING: authentication is disabled and unauthenticated recipe writes are explicitly enabled")
		} else {
			log.Warn("Keycloak authentication is disabled; recipe write operations will reject unauthenticated requests")
		}
	}
	if config.Config.GetString(server.CorsOriginCfg) == "*" {
		log.Warn("SECURITY WARNING: CORS origin is wildcard '*' — cross-origin requests are allowed " +
			"from any origin (without credentials). Configure html.cors.origin to the UI origin.")
	}
}

func newDatabase() (db.DB, error) {
	addr := config.Config.GetString(db.RecipeDBHostCfg)
	database, err := db.NewDatabaseClient(addr)
	if err != nil {
		return nil, err
	}
	return database, nil
}

func newRecipeDatabase(database db.DB) (recipes.RecipeStore, error) {
	recipesDB, err := recipes.NewRecipeStore(context.Background(), database)
	if err != nil {
		return nil, err
	}
	return recipesDB, nil
}

func closeDatabase(database db.DB) {
	if database != nil {
		err := database.Close()
		logOnError(err, "Could not close database")
	}
}

func closeServer(server *server.Server) {
	if server != nil {
		err := server.Close()
		logOnError(err, "Error closing server")
	}
}

// newHandler composes the API handler, including the authentication and all
// the feature api registrations, from the configured dependencies
func newHandler(database db.DB, recipesDB recipes.RecipeStore, srcRepository sources.Sources) (server.Handler, error) {
	// Create account repository
	accountRepo := account.NewMongoAccountRepository(database, config.Config)

	// Create account source repository
	accountSourceRepo := sources.NewMongoAccountSourceRepository(database)

	// Create DriveClient for account-specific operations (only when Drive is enabled)
	var driveClient *sources.DriveClient
	if sources.IsDriveEnabled() {
		if err := sources.ValidateTokenEncryptionKey(); err != nil {
			return nil, err
		}
		driveClient = sources.OpenNewGoogleDriveConnection()
	} else {
		log.Info("Google Drive integration disabled (drive.enabled=false)")
	}

	// Create LocalClient for account-specific operations (only when Local is enabled)
	var localClient *sources.LocalClient
	if sources.IsLocalEnabled() {
		localClient = sources.NewLocalClient()
		log.Info("Local source integration enabled")
	} else {
		log.Info("Local source integration disabled (local.enabled=false)")
	}

	// Create services
	accountSourceService := sources.NewAccountSourceService(accountSourceRepo, driveClient, localClient, srcRepository)
	syncService := sources.NewSyncService(accountSourceRepo, srcRepository, recipesDB)

	corsOrigin := config.Config.GetString(server.CorsOriginCfg)
	handler := server.NewHandler(corsOrigin, account.NewAuthMiddleware(config.Config, accountRepo))

	if err := recipes.AddRecipesAPIToHandler(handler, recipesDB, accountRepo, config.Config); err != nil {
		return nil, err
	}
	sources.AddAccountSourcesAPIToHandler(handler, accountSourceService, syncService, recipesDB)
	server.AddServerAPIToHandler(handler, func() error { return recipesDB.Ping() })
	account.AddAuthAPIsToHandler(handler, accountRepo, recipesDB, accountSourceService, config.Config)

	return handler, nil
}

func newServer(handler server.Handler) *server.Server {
	return server.NewServerWithAddress(handler)
}

func newSources() sources.Sources {
	return sources.NewSources()
}

func logOnError(err error, message string) {
	if err != nil {
		log.WithError(err).Error(message)
	}
}
