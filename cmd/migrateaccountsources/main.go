// SPDX-License-Identifier: MIT

// Command migrateaccountsources migrates existing global sources to the new
// account-specific sources model.
//
// This migration:
// 1. Converts existing global sources (from sources package) to Source models in MongoDB
// 2. Creates AccountSource entries for the system account to maintain backward compatibility
//
// Usage:
//
//	go run ./cmd/migrateaccountsources
package main

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// SystemAccountName is the email of the system account that owns migrated global sources
const SystemAccountName = "system@recipes-manager"

// DriveSourceID is the well-known ID for Google Drive source
const DriveSourceID = "9647df42-737e-412d-bfb6-0c95c71f8218"

func main() {
	if err := run(); err != nil {
		log.WithError(err).Fatal("Migration of account sources failed")
	}
}

func run() error {
	addr := config.Config.GetString(db.RecipeDBHostCfg)
	database, err := db.NewDatabaseClient(addr)
	if err != nil {
		return err
	}
	defer func() {
		if err := database.Close(); err != nil {
			log.WithError(err).Error("Could not close database")
		}
	}()

	mongoClient, ok := database.(*db.MongoClient)
	if !ok {
		return &unexpectedDBTypeError{database}
	}

	// Get repositories
	accountRepo := account.NewMongoAccountRepository(database)

	// Ensure system account exists
	systemAccount, err := ensureSystemAccount(accountRepo)
	if err != nil {
		return err
	}

	// Get database and collection names from config
	dbName := config.Config.GetString("accountSourceDB.name")
	if dbName == "" {
		dbName = "recipes"
	}
	collName := config.Config.GetString("accountSourceDB.collection")
	if collName == "" {
		collName = "account_sources"
	}

	// Check if migration is needed
	sourcesCollection := mongoClient.Client.Database(dbName).Collection(collName)
	count, err := sourcesCollection.CountDocuments(context.Background(), bson.M{})
	if err != nil {
		return err
	}

	if count > 0 {
		log.WithField("count", count).Info("Account sources collection already has data, skipping migration")
		return nil
	}

	// Create the Source document (global source configuration)
	sourceDoc := models.Source{
		ID:        DriveSourceID,
		Type:      models.GoogleDriveSource,
		Name:      "Google Drive",
		IsGlobal:  true,
		CreatedAt: time.Now(),
	}

	// Insert the global source
	sourcesDB := mongoClient.Client.Database(dbName)
	globalSourcesCollection := sourcesDB.Collection("sources")

	_, err = globalSourcesCollection.InsertOne(context.Background(), sourceDoc)
	if err != nil {
		log.WithError(err).Warn("Could not insert global source (may already exist)")
		// Continue anyway - might already exist
	}

	// Create AccountSource entry for system account
	accountSource := &models.AccountSource{
		ID:           newAccID(),
		AccountID:    systemAccount.ID,
		SourceID:     DriveSourceID,
		Type:         models.GoogleDriveSource,
		Name:         "System Google Drive",
		Config:       map[string]string{}, // Empty - tokens will be added during OAuth
		ConnectedAt:  time.Now(),
		LastSyncedAt: time.Now(),
		SyncStatus:   models.SyncStatusUnknown,
		Enabled:      true,
	}

	// Insert the account source
	_, err = sourcesCollection.InsertOne(context.Background(), accountSource)
	if err != nil {
		return err
	}

	log.WithField("account", SystemAccountName).
		WithField("source", DriveSourceID).
		WithField("count", 1).
		Info("Account sources migration finished")

	return nil
}

func ensureSystemAccount(repo account.AccountRepository) (*models.Account, error) {
	systemAccount, err := repo.FindAccount(SystemAccountName)
	if err != nil {
		log.WithField("account", SystemAccountName).Info("System account not found, creating it")
		systemAccount, err = repo.NewAccount(SystemAccountName, models.KEYCLOAK)
		if err != nil {
			return nil, err
		}
	}
	return systemAccount, nil
}

// newAccID creates a new AccID using uuid
func newAccID() models.AccID {
	return models.AccID(uuid.New())
}

type unexpectedDBTypeError struct {
	dbType db.DB
}

func (e *unexpectedDBTypeError) Error() string {
	return "unexpected database client type: expected *db.MongoClient"
}
