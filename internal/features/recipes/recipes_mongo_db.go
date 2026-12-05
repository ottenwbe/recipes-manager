/*
 * MIT License - see LICENSE file for details
 */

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

// MongoRecipeDB implements the models.Recipe interface to read and write Recipes to and from a Mongo DB
type MongoRecipeDB struct {
	mongoClient *db.MongoClient
}

// MongoClient returns the underlying db.MongoClient
func (m *MongoRecipeDB) MongoClient() *db.MongoClient {
	return m.mongoClient
}

// Clear drops all collections
func (m *MongoRecipeDB) Clear() {
	c := m.getRecipesCollection()
	co, cancel := createContext()
	if err := c.Drop(co); err != nil {
		log.WithError(err).Error("Could not drop recipes from MongoDB")
	}
	cancel()
	r := m.getPictureCollection()
	co, cancel = createContext()
	defer cancel()
	if err := r.Drop(co); err != nil {
		log.WithError(err).Error("Could not drop pictures from MongoDB")
	}
}

// List all recipes from the db
func (m *MongoRecipeDB) List() (recipes []*models.Recipe) {

	collection := m.getRecipesCollection()

	recipes = make([]*models.Recipe, 0)
	c, cancel := createContext()
	defer cancel()
	cursor, err := collection.Find(c, bson.M{})
	if err != nil {
		log.WithError(err).Info("Error while finding recipe in MongoDB")
		return
	}
	defer func() { _ = cursor.Close(c) }()
	err = cursor.All(c, &recipes)
	if err != nil {
		log.WithError(err).Info("Error while finding recipe in MongoDB")
		return
	}
	return
}

// ListByOwner returns all recipes owned by the given account
func (m *MongoRecipeDB) ListByOwner(owner models.AccID) (recipes []*models.Recipe) {

	collection := m.getRecipesCollection()

	recipes = make([]*models.Recipe, 0)
	c, cancel := createContext()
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

// ListAccessible returns all recipes accessible to the given user:
// - All PUBLIC recipes from all users
// - All PRIVATE recipes owned by the user
func (m *MongoRecipeDB) ListAccessible(owner models.AccID) (recipes []*models.Recipe) {
	collection := m.getRecipesCollection()

	recipes = make([]*models.Recipe, 0)
	c, cancel := createContext()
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

// ListPublic returns all PUBLIC recipes (regardless of owner)
func (m *MongoRecipeDB) ListPublic() (recipes []*models.Recipe) {
	collection := m.getRecipesCollection()

	recipes = make([]*models.Recipe, 0)
	c, cancel := createContext()
	defer cancel()

	// "Public" means not private (also covers missing/legacy visibility values)
	query := bson.M{"visibility": bson.M{"$ne": models.VisibilityPrivate}}

	cursor, err := collection.Find(c, query)
	if err != nil {
		log.WithError(err).Info("Error while finding public recipes in MongoDB")
		return
	}
	defer func() { _ = cursor.Close(c) }()
	err = cursor.All(c, &recipes)
	if err != nil {
		log.WithError(err).Info("Error while finding public recipes in MongoDB")
		return
	}
	return
}

// Num counts the number of recipes in the db
func (m *MongoRecipeDB) Num() int64 {

	collection := m.getRecipesCollection()

	c, cancel := createContext()
	defer cancel()
	num, err := collection.CountDocuments(c, bson.M{})
	if err != nil {
		log.WithError(err).Info("Error while counting recipes in MongoDB")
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

// IDs lists all ids of all recipes
func (m *MongoRecipeDB) IDs(searchQuery *models.RecipeSearchFilter) models.RecipeList {

	collection := m.getRecipesCollection()

	recipes := make([]*models.Recipe, 0)
	result := make([]string, 0)

	dbSearch := RecipeToBsonM(searchQuery)

	findOptions := options.Find()
	findOptions.SetProjection(bson.M{"id": 1}) // only get id field

	bsonS, _ := json.Marshal(dbSearch)
	log.WithField("json", string(bsonS)).Debug("Query for IDs")

	c, cancel := createContext()
	defer cancel()
	cursor, err := collection.Find(c, dbSearch, findOptions)
	if err != nil {
		log.WithError(err).Info("Error while finding recipe")
	}
	defer func() {
		closeErr := cursor.Close(c)
		if closeErr != nil {
			log.WithError(closeErr).Info("Error while closing cursor")
		}
	}()
	err = cursor.All(c, &recipes)
	if err != nil {
		log.WithError(err).Info("Error while finding recipe")
	}

	log.Debugf("Found %v recipes", len(recipes))

	for _, recipe := range recipes {
		result = append(result, recipe.ID.String())
	}

	return models.RecipeList{Recipes: result}
}

// IDsAccessible returns recipe IDs accessible to the given user (public + user's private recipes)
func (m *MongoRecipeDB) IDsAccessible(searchQuery *models.RecipeSearchFilter, owner models.AccID) models.RecipeList {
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

	c, cancel := createContext()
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

// Get a recipe by ID
func (m *MongoRecipeDB) Get(id models.RecipeID) *models.Recipe {

	collection := m.getRecipesCollection()

	recipe := models.NewInvalidRecipe()
	c, cancel := createContext()
	defer cancel()
	result := collection.FindOne(c, bson.M{"id": id})

	err := result.Decode(recipe)
	if err != nil {
		log.WithError(err).Info("Error while finding recipe")
	}

	return recipe
}

// Pictures returns all pictures for a given recipe
func (m *MongoRecipeDB) Pictures(id models.RecipeID) map[string]*models.RecipePicture {

	collection := m.getPictureCollection()

	recipePictures := make([]*models.RecipePicture, 0)
	result := make(map[string]*models.RecipePicture, 0)

	c, cancel := createContext()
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
func (m *MongoRecipeDB) Remove(id models.RecipeID) error {
	c := m.getRecipesCollection()

	ctx, cancel := createContext()
	defer cancel()
	_, err := c.DeleteOne(ctx, bson.M{"id": id})

	return err
}

// Picture returns a specific picture with a specific name for a specific recipe
func (m *MongoRecipeDB) Picture(id models.RecipeID, name string) *models.RecipePicture {

	collection := m.getPictureCollection()

	recipePicture := models.NewInvalidRecipePicture()
	c, cancel := createContext()
	defer cancel()
	dbResult := collection.FindOne(c, bson.M{"id": id, "name": name})

	err := dbResult.Decode(recipePicture)
	if err != nil {
		log.WithError(err).Error("Error while finding recipe picture")
	}

	return recipePicture
}

// AddPicture to the database
func (m *MongoRecipeDB) AddPicture(pic *models.RecipePicture) error {

	collection := m.getPictureCollection()

	recipe := m.Get(pic.ID)
	if recipe.ID == models.InvalidRecipeID() {
		return errors.New("could not find recipe")
	}

	recipe.PictureLink = UniqueSlice(append(recipe.PictureLink, pic.Name))

	err := m.Update(recipe.ID, recipe)
	if err != nil {
		log.WithError(err).Error("Could not insert picture")
		return err
	}

	c, cancel := createContext()
	defer cancel()
	_, err = collection.InsertOne(c, *pic)
	if err != nil {
		log.WithError(err).Error("Could not insert picture")
		return err
	}

	return nil
}

// Random picture will be returned
func (m *MongoRecipeDB) Random() *models.Recipe {

	collection := m.getRecipesCollection()

	c, cancel := createContext()
	defer cancel()
	cursor, err := collection.Aggregate(c, []bson.M{{"$sample": bson.M{"size": 1}}})
	if err != nil {
		log.WithError(err).Info("Error while finding recipe in MongoDB")
		return models.NewInvalidRecipe()
	}
	defer func() { _ = cursor.Close(c) }()

	recipes := make([]*models.Recipe, 0)
	err = cursor.All(c, &recipes)
	if err != nil || len(recipes) == 0 {
		log.WithError(err).Info("Error while converting recipe from MongoDB")
		return models.NewInvalidRecipe()
	}

	return recipes[0]
}

// RandomAccessible returns a random recipe accessible to the given user (public + user's private recipes)
func (m *MongoRecipeDB) RandomAccessible(owner models.AccID) *models.Recipe {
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

	c, cancel := createContext()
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
func (m *MongoRecipeDB) Update(id models.RecipeID, recipe *models.Recipe) error {

	collection := m.getRecipesCollection()

	c, cancel := createContext()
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
func (m *MongoRecipeDB) UpdateByOwner(id models.RecipeID, owner models.AccID, recipe *models.Recipe) error {

	collection := m.getRecipesCollection()

	c, cancel := createContext()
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
func (m *MongoRecipeDB) RemoveByOwner(id models.RecipeID, owner models.AccID) error {

	collection := m.getRecipesCollection()

	c, cancel := createContext()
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

// DeleteRecipesByOwner deletes all recipes owned by the given account.
// This is used for cascading deletion when an account is deleted.
func (m *MongoRecipeDB) DeleteRecipesByOwner(owner models.AccID) error {
	collection := m.getRecipesCollection()

	c, cancel := createContext()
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
func (m *MongoRecipeDB) Insert(recipe *models.Recipe) error {

	collection := m.getRecipesCollection()

	c, cancel := createContext()
	defer cancel()
	_, err := collection.InsertOne(c, *recipe)
	if err != nil {
		log.WithError(err).Error("Could not insert recipe")
		return err
	}

	return nil
}

// Ping MongoDB
func (m *MongoRecipeDB) Ping() error {
	return m.mongoClient.Ping()
}

// RemoveByName a recipe by name
func (m *MongoRecipeDB) RemoveByName(name string) error {
	c := m.getRecipesCollection()

	ctx, cancel := createContext()
	defer cancel()
	_, err := c.DeleteOne(ctx, bson.M{"name": name})

	return err
}

// GetByName a recipe from the database
func (m *MongoRecipeDB) GetByName(name string) (*models.Recipe, error) {

	collection := m.getRecipesCollection()

	recipe := *models.NewInvalidRecipe()
	c, cancel := createContext()
	defer cancel()
	cur := collection.FindOne(c, bson.M{"name": name})
	err := cur.Decode(&recipe)

	return &recipe, err
}

// Close the connection to the database
func (m *MongoRecipeDB) Close() error {
	return m.StopDB()
}

// StartDB initializes the database connection
func (m *MongoRecipeDB) StartDB(addr string) error {
	if m.mongoClient == nil {
		m.mongoClient = &db.MongoClient{}
	}
	return m.mongoClient.StartDB(addr)
}

// StopDB closes the connection to the db
func (m *MongoRecipeDB) StopDB() (err error) {
	return m.mongoClient.StopDB()
}

func (m *MongoRecipeDB) ensureIndexes() error {
	c := m.getRecipesCollection()

	err := m.createTextIndex(c)
	if err != nil {
		return err
	}

	err = m.createDefaultRecipeIndex(c)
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
	ctx, cancel := createContext()
	defer cancel()
	_, err = cPic.Indexes().CreateOne(ctx, index)
	return err
}

func (*MongoRecipeDB) createDefaultRecipeIndex(c *mongo.Collection) error {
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

	ctx, cancel := createContext()
	defer cancel()
	_, err := c.Indexes().CreateMany(ctx, []mongo.IndexModel{indexID, indexName, indexOwner})
	if err != nil {
		log.WithError(err).Info("idx error")
	}
	return err
}

func (*MongoRecipeDB) createTextIndex(c *mongo.Collection) error {
	textIndex := mongo.IndexModel{
		Keys: bson.D{
			{Key: "name", Value: 1},
			{Key: "description", Value: 1},
			{Key: "ingredients.name", Value: 1},
		},
		Options: options.Index().SetUnique(false),
	}

	ctx, cancel := createContext()
	defer cancel()
	_, err := c.Indexes().CreateOne(ctx, textIndex)

	return err
}

func (m *MongoRecipeDB) getRecipesCollection() *mongo.Collection {
	return m.mongoClient.Client.Database(DATABASE).Collection(RECIPES)
}

func (m *MongoRecipeDB) getPictureCollection() *mongo.Collection {
	return m.mongoClient.Client.Database(DATABASE).Collection(PICTURES)
}

func createContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}
