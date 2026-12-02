// SPDX-License-Identifier: MIT

// Command migrateowners assigns an owner to all recipes that do not have one yet.
//
// Recipes without an owner (e.g., created before the ownership feature) are
// assigned to a system account ("system@recipes-manager"), which is created in
// the accounts collection if it does not exist yet.
//
// Usage:
//
//	go run ./cmd/migrateowners
package main

import (
	"context"
	"time"

	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// SystemAccountName is the email of the system account that becomes the owner
// of legacy recipes without an owner.
const SystemAccountName = "system@recipes-manager"

func main() {
	if err := run(); err != nil {
		log.WithError(err).Fatal("Migration of recipe owners failed")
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

	repo := account.NewMongoAccountRepository(database)

	systemAccount, err := repo.FindAccount(SystemAccountName)
	if err != nil {
		log.WithField("account", SystemAccountName).Info("System account not found, creating it")
		systemAccount, err = repo.NewAccount(SystemAccountName, models.KEYCLOAK)
		if err != nil {
			return err
		}
	}

	mongoClient, ok := database.(*db.MongoClient)
	if !ok {
		return errUnexpectedDBType(database)
	}
	collection := mongoClient.Client.Database(recipes.DATABASE).Collection(recipes.RECIPES)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	filter := bson.M{"$or": []bson.M{
		{"owner": bson.M{"$exists": false}},
		{"owner": nil},
	}}
	update := bson.M{"$set": bson.M{"owner": systemAccount.ID}}

	result, err := collection.UpdateMany(ctx, filter, update)
	if err != nil {
		return err
	}

	log.WithField("matched", result.MatchedCount).
		WithField("modified", result.ModifiedCount).
		WithField("systemAccount", SystemAccountName).
		Info("Recipe owner migration finished")

	return nil
}

func errUnexpectedDBType(database db.DB) error {
	return &unexpectedDBTypeError{dbType: database}
}

type unexpectedDBTypeError struct {
	dbType db.DB
}

func (e *unexpectedDBTypeError) Error() string {
	return "unexpected database client type: expected *db.MongoClient"
}
