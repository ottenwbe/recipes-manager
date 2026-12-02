// SPDX-License-Identifier: MIT

package account

import (
	"context"
	"time"

	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"
	"github.com/ottenwbe/recipes-manager/models"
	"github.com/sirupsen/logrus"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// MongoAccountRepository stores and manipulates stored accounts in a DB.
// It implements the AccountRepository interface.
type MongoAccountRepository struct {
	DbClient *db.MongoClient
}

const (
	// EMAIL key
	EMAIL = "name"
	// ID key
	ID = "id"
	// AccountDBNameCfg is the config key for the account database name
	AccountDBNameCfg = "accountDB.name"
	// AccountDBCollectionCfg is the config key for the account collection name
	AccountDBCollectionCfg = "accountDB.collection"
)

// Ensure MongoAccountRepository implements AccountRepository
var _ AccountRepository = (*MongoAccountRepository)(nil)

func init() {
	config.Config.SetDefault(AccountDBNameCfg, "accounts")
	config.Config.SetDefault(AccountDBCollectionCfg, "accounts")
}

// NewMongoAccountRepository is created and configured
func NewMongoAccountRepository(database db.DB) AccountRepository {

	repo := &MongoAccountRepository{
		DbClient: database.(*db.MongoClient),
	}

	err := repo.createTextIndex()
	if err != nil {
		logrus.Error("Error creating Index", err)
	}

	return repo
}

// DeleteAccountByID deletes an account indefinitely
func (r *MongoAccountRepository) DeleteAccountByID(id models.AccID) error {
	collection := r.getAccountsCollection()
	ctx, cancel := r.ctx()
	defer cancel()
	_, err := collection.DeleteOne(ctx, bson.M{ID: id})
	if err != nil {
		return err
	}
	return nil
}

// DeleteAccountByName deletes an account indefinitely
func (r *MongoAccountRepository) DeleteAccountByName(name string) error {
	collection := r.getAccountsCollection()
	ctx, cancel := r.ctx()
	defer cancel()
	_, err := collection.DeleteOne(ctx, bson.M{EMAIL: name})
	if err != nil {
		return err
	}
	return nil
}

// NewAccount stores the account information in a db
func (r *MongoAccountRepository) NewAccount(name string, t models.Type) (*models.Account, error) {
	collection := r.getAccountsCollection()

	acc := models.NewAccount(name, t)

	ctx, cancel := r.ctx()
	defer cancel()
	_, err := collection.InsertOne(ctx, acc)
	if err != nil {
		return nil, err
	}
	return acc, nil
}

// FindAccount by Name
func (r *MongoAccountRepository) FindAccount(name string) (*models.Account, error) {
	collection := r.getAccountsCollection()
	var result models.Account

	ctx, cancel := r.ctx()
	defer cancel()
	err := collection.FindOne(ctx, bson.M{EMAIL: name}).Decode(&result)
	if err != nil {
		return nil, err
	}

	return &result, nil
}

func (r *MongoAccountRepository) getAccountsCollection() *mongo.Collection {
	dbName := config.Config.GetString(AccountDBNameCfg)
	collName := config.Config.GetString(AccountDBCollectionCfg)
	return r.DbClient.Client.Database(dbName).Collection(collName)
}

func (*MongoAccountRepository) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

func (r *MongoAccountRepository) createTextIndex() error {

	c := r.getAccountsCollection()

	textIndex := mongo.IndexModel{
		Keys:    bson.D{{Key: EMAIL, Value: 1}},
		Options: options.Index().SetUnique(true),
	}

	ctx, cancel := r.ctx()
	defer cancel()
	_, err := c.Indexes().CreateOne(ctx, textIndex)

	return err
}
