// SPDX-License-Identifier: MIT

package account

import (
	"context"
	"errors"
	"regexp"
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
	cfg      config.RecipeConfig
}

const (
	// EMAIL key
	EMAIL = "name"
	// ID key
	ID = "id"
	// AccountDBNameCfg is the config key for the account database name
	AccountDBNameCfg = "account.db.name"
	// AccountDBCollectionCfg is the config key for the account collection name
	AccountDBCollectionCfg = "account.db.collection"
	// OIDCIssuerField is the persisted OIDC issuer field name.
	OIDCIssuerField = "oidcIssuer"
	// OIDCSubjectField is the persisted OIDC subject field name.
	OIDCSubjectField = "oidcSubject"
)

// Ensure MongoAccountRepository implements AccountRepository
var _ AccountRepository = (*MongoAccountRepository)(nil)

// NewMongoAccountRepository is created and configured
func NewMongoAccountRepository(database db.DB, cfg config.RecipeConfig) AccountRepository {
	// Set module-specific defaults
	cfg.SetDefault(AccountDBNameCfg, "accounts")
	cfg.SetDefault(AccountDBCollectionCfg, "accounts")

	repo := &MongoAccountRepository{
		DbClient: database.(*db.MongoClient),
		cfg:      cfg,
	}

	err := repo.createIndexes()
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

// NewAccountWithIdentity stores an account identified by a verified OIDC issuer and subject.
func (r *MongoAccountRepository) NewAccountWithIdentity(name, issuer, subject string, t models.Type) (*models.Account, error) {
	if issuer == "" || subject == "" {
		return nil, errors.New("OIDC issuer and subject are required")
	}
	collection := r.getAccountsCollection()
	acc := models.NewOIDCAccount(name, "", "", issuer, subject, t)
	ctx, cancel := r.ctx()
	defer cancel()
	if _, err := collection.InsertOne(ctx, acc); err != nil {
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

// FindAccountByEmail finds an account by email address (case-insensitive)
func (r *MongoAccountRepository) FindAccountByEmail(email string) (*models.Account, error) {
	collection := r.getAccountsCollection()
	var result models.Account

	ctx, cancel := r.ctx()
	defer cancel()
	// Case-insensitive search for email - use regexp.QuoteMeta to prevent regex injection
	err := collection.FindOne(ctx, bson.M{
		EMAIL: bson.M{
			"$regex":   "^" + regexp.QuoteMeta(email) + "$",
			"$options": "i",
		},
	}).Decode(&result)
	if err != nil {
		return nil, err
	}

	return &result, nil
}

// FindAccountByIdentity returns the account matching an OIDC issuer and subject pair.
func (r *MongoAccountRepository) FindAccountByIdentity(issuer, subject string) (*models.Account, error) {
	collection := r.getAccountsCollection()
	var result models.Account
	ctx, cancel := r.ctx()
	defer cancel()
	err := collection.FindOne(ctx, bson.M{
		OIDCIssuerField:  issuer,
		OIDCSubjectField: subject,
	}).Decode(&result)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// GetAccountByID returns the account with the specified ID.
func (r *MongoAccountRepository) GetAccountByID(id models.AccID) (*models.Account, error) {
	collection := r.getAccountsCollection()
	var result models.Account
	ctx, cancel := r.ctx()
	defer cancel()
	err := collection.FindOne(ctx, bson.M{ID: id}).Decode(&result)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// UpdateAccount updates an existing account's fields in the database.
func (r *MongoAccountRepository) UpdateAccount(account *models.Account) error {
	collection := r.getAccountsCollection()
	ctx, cancel := r.ctx()
	defer cancel()

	// Use ReplaceOne to update the entire document
	_, err := collection.ReplaceOne(ctx, bson.M{ID: account.ID}, account)
	return err
}

func (r *MongoAccountRepository) getAccountsCollection() *mongo.Collection {
	dbName := r.cfg.GetString(AccountDBNameCfg)
	collName := r.cfg.GetString(AccountDBCollectionCfg)
	return r.DbClient.Client.Database(dbName).Collection(collName)
}

func (*MongoAccountRepository) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

func (r *MongoAccountRepository) createIndexes() error {
	c := r.getAccountsCollection()
	indexes := []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: EMAIL, Value: 1}},
			Options: options.Index().SetName("account_name"),
		},
		{
			Keys: bson.D{
				{Key: OIDCIssuerField, Value: 1},
				{Key: OIDCSubjectField, Value: 1},
			},
			Options: options.Index().
				SetName("unique_oidc_identity").
				SetUnique(true).
				SetPartialFilterExpression(bson.M{
					OIDCIssuerField:  bson.M{"$type": "string"},
					OIDCSubjectField: bson.M{"$type": "string"},
				}),
		},
	}

	ctx, cancel := r.ctx()
	defer cancel()
	_, err := c.Indexes().CreateMany(ctx, indexes)
	return err
}
