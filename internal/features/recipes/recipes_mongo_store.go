// SPDX-License-Identifier: MIT

package recipes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/db"

	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	// DATABASE name
	DATABASE = "recipes-manager"
	// RECIPES index
	RECIPES = "recipes"
	// PICTURES index
	PICTURES = "pics"
)

// MongoRecipeStore implements the models.Recipe interface to read and write Recipes to and from a Mongo DB
type MongoRecipeStore struct {
	mongoClient *db.MongoClient
}

// MongoClient returns the underlying db.MongoClient
func (m *MongoRecipeStore) MongoClient() *db.MongoClient {
	return m.mongoClient
}

// Clear drops all collections
func (m *MongoRecipeStore) Clear(ctx context.Context) {
	c := m.getRecipesCollection()
	co, cancel := context.WithTimeout(ctx, 10*time.Second)
	if err := c.Drop(co); err != nil {
		log.WithError(err).Error("Could not drop recipes from MongoDB")
	}
	cancel()
	r := m.getPictureCollection()
	co, cancel = context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := r.Drop(co); err != nil {
		log.WithError(err).Error("Could not drop pictures from MongoDB")
	}
}

// ListByOwner returns all recipes owned by the given account
func (m *MongoRecipeStore) ListByOwner(ctx context.Context, owner models.AccID) (recipes []*models.Recipe) {

	collection := m.getRecipesCollection()

	recipes = make([]*models.Recipe, 0)
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cursor, err := collection.Find(c, bson.M{"owner": owner})
	if err != nil {
		log.WithError(err).Info("Error while finding recipes by owner in MongoDB")
		return
	}
	defer func() { _ = cursor.Close(c) }()
	err = cursor.All(c, &recipes)
	if err != nil {
		log.WithError(err).Info("Error while finding recipes by owner in MongoDB")
		return
	}
	return
}

// List returns all recipes accessible to the given account:
// - All PUBLIC recipes from all users
// - All PRIVATE recipes owned by the account
func (m *MongoRecipeStore) List(ctx context.Context, owner models.AccID) (recipes []*models.Recipe) {
	collection := m.getRecipesCollection()

	recipes = make([]*models.Recipe, 0)
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// Query: accessible = NOT private OR owned by the user.
	// "Not private" (public or missing/legacy visibility) keeps pre-visibility
	// documents visible, matching the default public semantics.
	query := bson.M{
		"$or": []bson.M{
			{"visibility": bson.M{"$ne": models.VisibilityPrivate}},
			{"owner": owner},
		},
	}

	cursor, err := collection.Find(c, query)
	if err != nil {
		log.WithError(err).Info("Error while finding accessible recipes in MongoDB")
		return
	}
	defer func() { _ = cursor.Close(c) }()
	err = cursor.All(c, &recipes)
	if err != nil {
		log.WithError(err).Info("Error while finding accessible recipes in MongoDB")
		return
	}
	return
}

// Num returns the number of recipes accessible to the given account
func (m *MongoRecipeStore) Num(ctx context.Context, owner models.AccID) int64 {

	collection := m.getRecipesCollection()

	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// accessible = NOT private OR owned by the account
	query := bson.M{
		"$or": []bson.M{
			{"visibility": bson.M{"$ne": models.VisibilityPrivate}},
			{"owner": owner},
		},
	}
	num, err := collection.CountDocuments(c, query)
	if err != nil {
		log.WithError(err).Info("Error while counting accessible recipes in MongoDB")
	}

	return num
}

// NumByOwner returns the number of recipes owned by the given account
func (m *MongoRecipeStore) NumByOwner(ctx context.Context, owner models.AccID) int64 {

	collection := m.getRecipesCollection()

	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	num, err := collection.CountDocuments(c, bson.M{"owner": owner})
	if err != nil {
		log.WithError(err).Info("Error while counting recipes by owner in MongoDB")
	}

	return num
}

// RecipeToBsonM converts a models.RecipeSearchFilter to a search query (bson.M)
func RecipeToBsonM(searchQuery *models.RecipeSearchFilter) bson.M {
	query := bson.M{}

	var queryPart = make([]bson.M, 0)

	if searchQuery.Name != "" {
		// QuoteMeta: user input must never be used as a raw regex (ReDoS)
		queryPart = append(queryPart, bson.M{"name": bson.M{"$regex": regexp.QuoteMeta(searchQuery.Name)}})
	}
	if searchQuery.Description != "" {
		queryPart = append(queryPart, bson.M{"description": bson.M{"$regex": regexp.QuoteMeta(searchQuery.Description)}})
	}
	if len(searchQuery.Ingredient) > 0 {
		escaped := make([]string, 0, len(searchQuery.Ingredient))
		for _, ingredient := range searchQuery.Ingredient {
			escaped = append(escaped, regexp.QuoteMeta(ingredient))
		}
		rgx := fmt.Sprintf("(%v)", strings.Join(escaped, "|"))
		queryPart = append(queryPart, bson.M{"ingredients": bson.M{"$elemMatch": bson.M{"name": bson.M{"$regex": rgx}}}})
	}

	if len(queryPart) > 1 {
		query["$or"] = queryPart
	} else if len(queryPart) == 1 {
		query = queryPart[0]
	}

	// The owner filter is combined with AND, not OR, so it must not join queryPart
	if searchQuery.Owner != models.AccID(uuid.Nil) {
		ownerQuery := bson.M{"owner": searchQuery.Owner}
		if len(query) == 0 {
			query = ownerQuery
		} else {
			query = bson.M{"$and": []bson.M{query, ownerQuery}}
		}
	}

	return query
}

// IDs returns the IDs of all recipes accessible to the given account
// (public + the account's private recipes) that match the filter query
func (m *MongoRecipeStore) IDs(ctx context.Context, searchQuery *models.RecipeSearchFilter, owner models.AccID) models.RecipeList {
	collection := m.getRecipesCollection()

	recipes := make([]*models.Recipe, 0)
	result := make([]string, 0)

	// Build base search query
	baseQuery := RecipeToBsonM(searchQuery)

	// Add visibility filter: accessible = NOT private OR owned by the user
	// ("not private" also covers missing/legacy visibility values)
	visibilityQuery := bson.M{
		"$or": []bson.M{
			{"visibility": bson.M{"$ne": models.VisibilityPrivate}},
			{"owner": owner},
		},
	}

	// Combine base query with visibility query
	finalQuery := bson.M{"$and": []bson.M{baseQuery, visibilityQuery}}

	findOptions := options.Find()
	findOptions.SetProjection(bson.M{"id": 1}) // only get id field

	bsonS, _ := json.Marshal(finalQuery)
	log.WithField("json", string(bsonS)).Debug("Query for Accessible IDs")

	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cursor, err := collection.Find(c, finalQuery, findOptions)
	if err != nil {
		log.WithError(err).Info("Error while finding accessible recipes")
	}
	defer func() {
		closeErr := cursor.Close(c)
		if closeErr != nil {
			log.WithError(closeErr).Info("Error while closing cursor")
		}
	}()
	err = cursor.All(c, &recipes)
	if err != nil {
		log.WithError(err).Info("Error while finding accessible recipes")
	}

	log.Debugf("Found %v accessible recipes", len(recipes))

	for _, recipe := range recipes {
		result = append(result, recipe.ID.String())
	}

	return models.RecipeList{Recipes: result}
}

// Get returns the recipe with the given ID if it is accessible to the given
// account (owned or public), an invalid recipe otherwise
func (m *MongoRecipeStore) Get(ctx context.Context, id models.RecipeID, owner models.AccID) *models.Recipe {

	collection := m.getRecipesCollection()

	recipe := models.NewInvalidRecipe()
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// accessible = NOT private OR owned by the account; "not private" also
	// covers missing/legacy visibility values
	result := collection.FindOne(c, bson.M{
		"id": id,
		"$or": []bson.M{
			{"visibility": bson.M{"$ne": models.VisibilityPrivate}},
			{"owner": owner},
		},
	})

	err := result.Decode(recipe)
	if err != nil {
		log.WithError(err).Info("Error while finding recipe")
	}

	return recipe
}

// GetByOwner returns the recipe with the given ID if it is owned by the given
// account, an invalid recipe otherwise
func (m *MongoRecipeStore) GetByOwner(ctx context.Context, id models.RecipeID, owner models.AccID) *models.Recipe {

	collection := m.getRecipesCollection()

	recipe := models.NewInvalidRecipe()
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result := collection.FindOne(c, bson.M{"id": id, "owner": owner})

	err := result.Decode(recipe)
	if err != nil {
		log.WithError(err).Info("Error while finding recipe by owner")
	}

	return recipe
}

// Pictures returns all pictures of the recipe if the recipe is accessible to
// the given account, an empty map otherwise
func (m *MongoRecipeStore) Pictures(ctx context.Context, id models.RecipeID, owner models.AccID) map[string]*models.RecipePicture {
	recipe := m.Get(ctx, id, owner)
	if recipe.ID == models.InvalidRecipeID() {
		return make(map[string]*models.RecipePicture, 0)
	}
	return m.picturesOf(ctx, id)
}

// picturesOf returns all pictures for a given recipe (unscoped; the caller
// must have established access to the recipe)
func (m *MongoRecipeStore) picturesOf(ctx context.Context, id models.RecipeID) map[string]*models.RecipePicture {

	collection := m.getPictureCollection()

	recipePictures := make([]*models.RecipePicture, 0)
	result := make(map[string]*models.RecipePicture, 0)

	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cursor, err := collection.Find(c, bson.M{"id": id})
	if err != nil {
		log.WithError(err).Info("Error while finding recipe pictures")
		return result
	}
	defer func() { _ = cursor.Close(c) }()

	err = cursor.All(c, &recipePictures)
	if err != nil {
		log.WithError(err).Info("Error while finding recipe pictures")
		return result
	}

	for _, recipePicture := range recipePictures {
		result[recipePicture.Name] = recipePicture
	}

	return result
}

// Remove removes a recipe by id
func (m *MongoRecipeStore) Remove(ctx context.Context, id models.RecipeID) error {
	c := m.getRecipesCollection()

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := c.DeleteOne(ctx, bson.M{"id": id})

	return err
}

// Picture returns the picture with the given name of the recipe if the recipe
// is accessible to the given account, an invalid picture otherwise
func (m *MongoRecipeStore) Picture(ctx context.Context, id models.RecipeID, name string, owner models.AccID) *models.RecipePicture {
	recipe := m.Get(ctx, id, owner)
	if recipe.ID == models.InvalidRecipeID() {
		return models.NewInvalidRecipePicture()
	}
	return m.pictureOf(ctx, id, name)
}

// pictureOf returns a specific picture with a specific name for a specific
// recipe (unscoped; the caller must have established access to the recipe)
func (m *MongoRecipeStore) pictureOf(ctx context.Context, id models.RecipeID, name string) *models.RecipePicture {

	collection := m.getPictureCollection()

	recipePicture := models.NewInvalidRecipePicture()
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	dbResult := collection.FindOne(c, bson.M{"id": id, "name": name})

	err := dbResult.Decode(recipePicture)
	if err != nil {
		log.WithError(err).Error("Error while finding recipe picture")
	}

	return recipePicture
}

// AddPicture stores a picture for its recipe, but only if that recipe is
// owned by the given account; returns ErrNotFoundOrNotOwned otherwise
func (m *MongoRecipeStore) AddPicture(ctx context.Context, pic *models.RecipePicture, owner models.AccID) error {

	collection := m.getPictureCollection()

	recipe := m.GetByOwner(ctx, pic.ID, owner)
	if recipe.ID == models.InvalidRecipeID() {
		return ErrNotFoundOrNotOwned
	}

	recipe.PictureLink = UniqueSlice(append(recipe.PictureLink, pic.Name))

	err := m.Update(ctx, recipe.ID, recipe)
	if err != nil {
		log.WithError(err).Error("Could not insert picture")
		return err
	}

	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err = collection.InsertOne(c, *pic)
	if err != nil {
		log.WithError(err).Error("Could not insert picture")
		return err
	}

	return nil
}

// Random returns a random recipe accessible to the given account
// (public + the account's private recipes), or an invalid recipe if there
// are none
func (m *MongoRecipeStore) Random(ctx context.Context, owner models.AccID) *models.Recipe {
	collection := m.getRecipesCollection()

	// Query: accessible = NOT private OR owned by the user.
	// "Not private" (public or missing/legacy visibility) keeps pre-visibility
	// documents visible, matching the default public semantics.
	query := bson.M{
		"$or": []bson.M{
			{"visibility": bson.M{"$ne": models.VisibilityPrivate}},
			{"owner": owner},
		},
	}

	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// Use aggregation pipeline to filter then sample
	pipeline := []bson.M{
		{"$match": query},
		{"$sample": bson.M{"size": 1}},
	}

	cursor, err := collection.Aggregate(c, pipeline)
	if err != nil {
		log.WithError(err).Info("Error while finding accessible recipe in MongoDB")
		return models.NewInvalidRecipe()
	}
	defer func() { _ = cursor.Close(c) }()

	recipes := make([]*models.Recipe, 0)
	err = cursor.All(c, &recipes)
	if err != nil || len(recipes) == 0 {
		log.WithError(err).Info("Error while converting accessible recipe from MongoDB")
		return models.NewInvalidRecipe()
	}

	return recipes[0]
}

// Update a recipe with a given recipe id
func (m *MongoRecipeStore) Update(ctx context.Context, id models.RecipeID, recipe *models.Recipe) error {

	collection := m.getRecipesCollection()

	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := collection.ReplaceOne(c, bson.M{"id": id}, recipe)
	if err != nil {
		log.WithError(err).Error("Could not update recipe")
		return err
	}

	return nil
}

// UpdateByOwner atomically replaces a recipe only if it is owned by the given
// account. Returns ErrNotFoundOrNotOwned if no recipe matches id AND owner,
// so the ownership check cannot be bypassed by a race between check and update.
func (m *MongoRecipeStore) UpdateByOwner(ctx context.Context, id models.RecipeID, owner models.AccID, recipe *models.Recipe) error {

	collection := m.getRecipesCollection()

	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result, err := collection.ReplaceOne(c, bson.M{"id": id, "owner": owner}, recipe)
	if err != nil {
		log.WithError(err).Error("Could not update recipe")
		return err
	}
	if result.MatchedCount == 0 {
		return ErrNotFoundOrNotOwned
	}

	return nil
}

// RemoveByOwner atomically deletes a recipe only if it is owned by the given
// account. Returns ErrNotFoundOrNotOwned if no recipe matches id AND owner.
func (m *MongoRecipeStore) RemoveByOwner(ctx context.Context, id models.RecipeID, owner models.AccID) error {

	collection := m.getRecipesCollection()

	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result := collection.FindOneAndDelete(c, bson.M{"id": id, "owner": owner})
	if err := result.Err(); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return ErrNotFoundOrNotOwned
		}
		return err
	}

	return nil
}

// RemoveAllByOwner deletes all recipes owned by the given account.
// This is used for cascading deletion when an account is deleted.
func (m *MongoRecipeStore) RemoveAllByOwner(ctx context.Context, owner models.AccID) error {
	collection := m.getRecipesCollection()

	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// Delete all recipes owned by this account
	result, err := collection.DeleteMany(c, bson.M{"owner": owner})
	if err != nil {
		log.WithError(err).Errorf("Could not delete recipes for owner %s", owner)
		return err
	}

	log.Infof("Deleted %d recipes for owner %s", result.DeletedCount, owner)
	return nil
}

// Insert a recipe into the database
func (m *MongoRecipeStore) Insert(ctx context.Context, recipe *models.Recipe) error {

	collection := m.getRecipesCollection()

	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := collection.InsertOne(c, *recipe)
	if err != nil {
		log.WithError(err).Error("Could not insert recipe")
		return err
	}

	return nil
}

// Ping MongoDB
func (m *MongoRecipeStore) Ping() error {
	return m.mongoClient.Ping()
}

// RemoveByName a recipe by name
func (m *MongoRecipeStore) RemoveByName(ctx context.Context, name string) error {
	c := m.getRecipesCollection()

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := c.DeleteOne(ctx, bson.M{"name": name})

	return err
}

// GetByName a recipe from the database
func (m *MongoRecipeStore) GetByName(ctx context.Context, name string) (*models.Recipe, error) {

	collection := m.getRecipesCollection()

	recipe := *models.NewInvalidRecipe()
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cur := collection.FindOne(c, bson.M{"name": name})
	err := cur.Decode(&recipe)

	return &recipe, err
}

// Close the connection to the database
func (m *MongoRecipeStore) Close() error {
	return m.StopDB()
}

// StartDB initializes the database connection
func (m *MongoRecipeStore) StartDB(addr string) error {
	if m.mongoClient == nil {
		m.mongoClient = &db.MongoClient{}
	}
	return m.mongoClient.StartDB(addr)
}

// StopDB closes the connection to the db
func (m *MongoRecipeStore) StopDB() (err error) {
	return m.mongoClient.StopDB()
}

func (m *MongoRecipeStore) ensureIndexes(ctx context.Context) error {
	c := m.getRecipesCollection()

	err := m.createTextIndex(ctx, c)
	if err != nil {
		return err
	}

	err = m.createDefaultRecipeIndex(ctx, c)
	if err != nil {
		return err
	}

	cPic := m.getPictureCollection()
	index := mongo.IndexModel{
		Keys: bson.M{
			"name": 1, // index in ascending order
		},
		Options: options.Index().SetUnique(false).SetSparse(true),
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err = cPic.Indexes().CreateOne(ctx, index)
	return err
}

func (*MongoRecipeStore) createDefaultRecipeIndex(ctx context.Context, c *mongo.Collection) error {
	indexName := mongo.IndexModel{
		Keys: bson.M{ // index in ascending order
			"name": 1,
		},
		Options: options.Index().SetUnique(false).SetSparse(true),
	}

	indexID := mongo.IndexModel{
		Keys: bson.M{ // index in ascending order
			"id": 1,
		},
		Options: options.Index().SetUnique(true).SetSparse(true),
	}

	indexOwner := mongo.IndexModel{
		Keys: bson.M{ // index in ascending order
			"owner": 1,
		},
		Options: options.Index().SetUnique(false).SetSparse(true),
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := c.Indexes().CreateMany(ctx, []mongo.IndexModel{indexID, indexName, indexOwner})
	if err != nil {
		log.WithError(err).Info("idx error")
	}
	return err
}

func (*MongoRecipeStore) createTextIndex(ctx context.Context, c *mongo.Collection) error {
	textIndex := mongo.IndexModel{
		Keys: bson.D{
			{Key: "name", Value: 1},
			{Key: "description", Value: 1},
			{Key: "ingredients.name", Value: 1},
		},
		Options: options.Index().SetUnique(false),
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := c.Indexes().CreateOne(ctx, textIndex)

	return err
}

func (m *MongoRecipeStore) getRecipesCollection() *mongo.Collection {
	return m.mongoClient.Client.Database(DATABASE).Collection(RECIPES)
}

func (m *MongoRecipeStore) getPictureCollection() *mongo.Collection {
	return m.mongoClient.Client.Database(DATABASE).Collection(PICTURES)
}

// createContext is used by tests that need a standalone operation context.
func createContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}
