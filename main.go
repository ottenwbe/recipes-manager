// SPDX-License-Identifier: MIT

package main

import (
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

	return nil
}

// warnOnInsecureConfig logs prominent warnings when the service runs with a
// configuration that weakens security (e.g., authentication disabled or
// wildcard CORS while cookie-based auth is in use).
func warnOnInsecureConfig() {
	if !config.Config.GetBool(auth.KeycloakEnabledCfg) {
		log.Warn("SECURITY WARNING: keycloak authentication is DISABLED — all write operations " +
			"(create/update/delete recipes) are unauthenticated and recipe ownership is not enforced. " +
			"Do not run like this in production!")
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

func newRecipeDatabase(database db.DB) (recipes.RecipeDB, error) {
	recipesDB, err := recipes.NewRecipeDB(database)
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
func newHandler(database db.DB, recipesDB recipes.RecipeDB, srcRepository sources.Sources) (server.Handler, error) {
	// Create account repository
	accountRepo := account.NewMongoAccountRepository(database)

	// Create account source repository
	accountSourceRepo := sources.NewMongoAccountSourceRepository(database)

	// Create DriveClient for account-specific operations
	driveClient := sources.OpenNewGoogleDriveConnection()

	// Create services
	accountSourceService := sources.NewAccountSourceService(accountSourceRepo, driveClient)
	syncService := sources.NewSyncService(accountSourceRepo, srcRepository, recipesDB)

	corsOrigin := config.Config.GetString(server.CorsOriginCfg)
	handler := server.NewHandler(corsOrigin, account.NewAuthMiddleware(accountRepo))

	if err := recipes.AddRecipesAPIToHandler(handler, recipesDB); err != nil {
		return nil, err
	}
	sources.AddSourcesAPIToHandler(handler, srcRepository, recipesDB)
	sources.AddAccountSourcesAPIToHandler(handler, accountSourceService, syncService, srcRepository, recipesDB)
	server.AddServerAPIToHandler(handler, func() error { return recipesDB.Ping() })
	account.AddAuthAPIsToHandler(handler, accountRepo)

	return handler, nil
}

func newServer(handler server.Handler) *server.Server {
	return server.NewServerWithAddress(handler)
}

func newSources() sources.Sources {
	srcRepository := sources.NewSources()

	if sources.IsDriveEnabled() {
		source := sources.OpenNewGoogleDriveConnection()
		cfg, err := source.OAuthLoginConfig()
		if err != nil {
			log.WithError(err).Warn("Could not create OAuth Config")
		} else {
			err = srcRepository.Add(
				sources.NewSourceDescription(source.ID(), source.Name(), source.Version(), cfg),
				source,
			)
			warnOnError(err, "Could not add source")
		}
	}

	return srcRepository
}

func logOnError(err error, message string) {
	if err != nil {
		log.WithError(err).Error(message)
	}
}

func warnOnError(err error, message string) {
	if err != nil {
		log.WithError(err).Warn(message)
	}
}
