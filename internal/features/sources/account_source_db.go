// SPDX-License-Identifier: MIT

package sources

import (
	"context"
	"errors"

	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// AccountSourceDBCfg is the config key for the account sources database name
const AccountSourceDBCfg = "accountSourceDB.name"

// AccountSourceCollectionCfg is the config key for the account sources collection name
const AccountSourceCollectionCfg = "accountSourceDB.collection"

func init() {
	config.Config.SetDefault(AccountSourceDBCfg, "recipes")
	config.Config.SetDefault(AccountSourceCollectionCfg, "account_sources")
}

// MongoAccountSourceRepository implements AccountSourceRepository using MongoDB
type MongoAccountSourceRepository struct {
	collection *mongo.Collection
}

// NewMongoAccountSourceRepository creates a new MongoAccountSourceRepository
func NewMongoAccountSourceRepository(database db.DB) *MongoAccountSourceRepository {
	mongoClient, ok := database.(*db.MongoClient)
	if !ok {
		log.Fatal("provided database is not a mongo client")
		return nil
	}

	dbName := config.Config.GetString(AccountSourceDBCfg)
	collName := config.Config.GetString(AccountSourceCollectionCfg)
	collection := mongoClient.Client.Database(dbName).Collection(collName)

	repo := &MongoAccountSourceRepository{
		collection: collection,
	}

	// Ensure indexes are created
	if err := repo.EnsureIndexes(); err != nil {
		log.WithError(err).Error("Failed to create indexes for account_sources collection")
	}

	return repo
}

// EnsureIndexes creates the necessary indexes for the account_sources collection
func (r *MongoAccountSourceRepository) EnsureIndexes() error {
	return r.CreateIndexes()
}

// GetAccountSources returns all sources for an account
func (r *MongoAccountSourceRepository) GetAccountSources(accountID models.AccID) ([]*models.AccountSource, error) {
	ctx := context.Background()

	filter := bson.M{"accountId": accountID}
	cursor, err := r.collection.Find(ctx, filter)
	if err != nil {
		return nil, err
	}

	var results []*models.AccountSource
	if err := cursor.All(ctx, &results); err != nil {
		return nil, err
	}

	return results, nil
}

// GetAccountSource returns a specific account source
func (r *MongoAccountSourceRepository) GetAccountSource(accountID models.AccID, sourceID string) (*models.AccountSource, error) {
	ctx := context.Background()

	filter := bson.M{
		"accountId": accountID,
		"sourceId":  sourceID,
	}

	var result models.AccountSource
	err := r.collection.FindOne(ctx, filter).Decode(&result)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}

	return &result, nil
}

// CreateAccountSource creates a new account-source mapping
func (r *MongoAccountSourceRepository) CreateAccountSource(accountSource *models.AccountSource) error {
	ctx := context.Background()

	_, err := r.collection.InsertOne(ctx, accountSource)
	return err
}

// UpdateAccountSource updates an account source
func (r *MongoAccountSourceRepository) UpdateAccountSource(accountSource *models.AccountSource) error {
	ctx := context.Background()

	filter := bson.M{"id": accountSource.ID}
	update := bson.M{"$set": accountSource}

	_, err := r.collection.UpdateOne(ctx, filter, update)
	return err
}

// DeleteAccountSource removes an account-source mapping
func (r *MongoAccountSourceRepository) DeleteAccountSource(accountID models.AccID, sourceID string) error {
	ctx := context.Background()

	filter := bson.M{
		"accountId": accountID,
		"sourceId":  sourceID,
	}

	_, err := r.collection.DeleteOne(ctx, filter)
	return err
}

// GetAccountSourceByID returns an account source by its ID
func (r *MongoAccountSourceRepository) GetAccountSourceByID(id models.AccID) (*models.AccountSource, error) {
	ctx := context.Background()

	filter := bson.M{"id": id}

	var result models.AccountSource
	err := r.collection.FindOne(ctx, filter).Decode(&result)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}

	return &result, nil
}

// CreateIndexes creates the necessary indexes for the account_sources collection
func (r *MongoAccountSourceRepository) CreateIndexes() error {
	ctx := context.Background()

	indexes := []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "accountId", Value: 1}},
			Options: options.Index().SetUnique(false),
		},
		{
			Keys: bson.D{
				{Key: "accountId", Value: 1},
				{Key: "sourceId", Value: 1},
			},
			Options: options.Index().SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "type", Value: 1}},
			Options: options.Index().SetUnique(false),
		},
	}

	_, err := r.collection.Indexes().CreateMany(ctx, indexes)
	return err
}
