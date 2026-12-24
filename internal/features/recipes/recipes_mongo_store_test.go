// SPDX-License-Identifier: MIT

package recipes

import (
	"context"
	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"

	"github.com/ottenwbe/recipes-manager/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// nilOwner is the zero-value account ID. Recipes inserted directly in tests
// (via models.NewRecipe) and recipes created through the API in dev mode
// (AllowUnauthenticatedWrites) are owned by it.
var nilOwner = models.AccID(uuid.Nil)

var _ = Describe("recipes db", func() {

	Context("helper", func() {
		It("can transform models.Recipe Query to BSON", func() {
			expectedResult := bson.M{}
			result := RecipeToBsonM(&models.RecipeSearchFilter{})

			Expect(expectedResult).To(Equal(result))
		})

		It("can transform models.Recipe Query with 1 search parameter to BSON", func() {
			expectedResult := bson.M{"name": bson.M{"$regex": "hi"}}
			result := RecipeToBsonM(&models.RecipeSearchFilter{Name: "hi"})

			Expect(expectedResult).To(Equal(result))
		})

		It("can transform models.Recipe Query with 2 search parameter to BSON", func() {
			expectedResult := bson.M{"$or": []bson.M{
				{"name": bson.M{"$regex": "hi"}},
				{"description": bson.M{"$regex": "there"}}}}
			result := RecipeToBsonM(&models.RecipeSearchFilter{Name: "hi", Description: "there"})

			Expect(expectedResult).To(Equal(result))
		})

		It("escapes regex special characters in user input (no regex injection)", func() {
			result := RecipeToBsonM(&models.RecipeSearchFilter{Name: "a.b*c($"})

			Expect(result).To(Equal(bson.M{"name": bson.M{"$regex": `a\.b\*c\(\$`}}))
		})

		It("escapes regex special characters in ingredient search", func() {
			result := RecipeToBsonM(&models.RecipeSearchFilter{Ingredient: []string{"salt (fine)"}})

			Expect(result).To(Equal(bson.M{"ingredients": bson.M{"$elemMatch": bson.M{"name": bson.M{"$regex": `(salt \(fine\))`}}}}))
		})
	})

	Context("connection", func() {
		var (
			err      error
			coreDB   db.DB
			recipeDB RecipeStore
		)

		BeforeEach(func() {
			addr := config.Config.GetString(db.RecipeDBHostCfg)
			coreDB, err = db.NewDatabaseClient(addr)
			Expect(err).ToNot(HaveOccurred())
			recipeDB, err = NewRecipeStore(context.Background(), coreDB)
			Expect(err).ToNot(HaveOccurred())
		})

		AfterEach(func() {
			// clean db for testing
			c, cancel := createContext()
			recipeDB.(*MongoRecipeStore).MongoClient().Client.Database("recipes-manager").Collection("pics").Drop(c)
			cancel()
			c, cancel = createContext()
			recipeDB.(*MongoRecipeStore).MongoClient().Client.Database("recipes-manager").Collection("recipes").Drop(c)
			cancel()
			err = coreDB.Close()
			Expect(err).ToNot(HaveOccurred())
		})

		It("can be established", func() {
			Expect(err).To(BeNil())
		})

		It("can ping the db", func() {
			err = recipeDB.Ping()
			Expect(err).To(BeNil())
		})

	})

	Context("picture collection", func() {
		var (
			err         error
			coreDB      db.DB
			recipeDB    RecipeStore
			testRecipe1 *models.Recipe
			testRecipe2 *models.Recipe
		)

		prepareTestRecipes := func() {
			testRecipe1 = models.NewRecipe(models.NewRecipeID())
			err := recipeDB.Insert(context.Background(), testRecipe1)
			Expect(err).ToNot(HaveOccurred())
			testRecipe2 = models.NewRecipe(models.NewRecipeID())
			err = recipeDB.Insert(context.Background(), testRecipe2)
			Expect(err).ToNot(HaveOccurred())
		}

		BeforeEach(func() {
			addr := config.Config.GetString(db.RecipeDBHostCfg)
			coreDB, err = db.NewDatabaseClient(addr)
			Expect(err).ToNot(HaveOccurred())
			recipeDB, err = NewRecipeStore(context.Background(), coreDB)
			Expect(err).ToNot(HaveOccurred())
			prepareTestRecipes()
		})

		AfterEach(func() {
			// clean db for testing
			c, cancel := createContext()
			recipeDB.(*MongoRecipeStore).MongoClient().Client.Database("recipes-manager").Collection("pics").Drop(c)
			cancel()
			c, cancel = createContext()
			recipeDB.(*MongoRecipeStore).MongoClient().Client.Database("recipes-manager").Collection("recipes").Drop(c)
			cancel()
			err = coreDB.Close()
			Expect(err).ToNot(HaveOccurred())
		})

		It("can insert a Picture and then read it", func() {
			expectedResult := &models.RecipePicture{
				ID:      testRecipe1.ID,
				Name:    "testRecipePic",
				Picture: "thisisabas64picture",
			}
			err = recipeDB.AddPicture(context.Background(), expectedResult, nilOwner)
			Expect(err).To(BeNil())
			pic := recipeDB.Picture(context.Background(), expectedResult.ID, expectedResult.Name, nilOwner)
			Expect(pic).NotTo(BeNil())
			Expect(pic).To(Equal(expectedResult))
		})

		It("updates the recipe's picturelink", func() {
			expectedResult := &models.RecipePicture{
				ID:      testRecipe1.ID,
				Name:    "testRecipePic",
				Picture: "thisisabas64picture",
			}
			err = recipeDB.AddPicture(context.Background(), expectedResult, nilOwner)
			Expect(err).To(BeNil())
			recipe := recipeDB.Get(context.Background(), testRecipe1.ID, nilOwner)
			Expect(recipe.PictureLink).To(ContainElement(expectedResult.Name))
		})

		It("can insert multiple pictures and then read them", func() {
			add := &models.RecipePicture{
				ID:      testRecipe1.ID,
				Name:    "testRecipePic",
				Picture: "thisisabas64picture",
			}
			err = recipeDB.AddPicture(context.Background(), add, nilOwner)
			expectedResult := &models.RecipePicture{
				ID:      testRecipe1.ID,
				Name:    "testRecipePic2",
				Picture: "thisisabas64picture2",
			}
			err = recipeDB.AddPicture(context.Background(), expectedResult, nilOwner)
			Expect(err).To(BeNil())
			pic := recipeDB.Picture(context.Background(), expectedResult.ID, expectedResult.Name, nilOwner)
			Expect(pic).To(Equal(expectedResult))
			Expect(pic).NotTo(Equal(add))
		})

		It("can find a picture based on id and name although the name is given multiple times", func() {
			expectedResult1 := &models.RecipePicture{
				ID:      testRecipe1.ID,
				Name:    "testRecipePic",
				Picture: "thisisabas64picture",
			}
			err = recipeDB.AddPicture(context.Background(), expectedResult1, nilOwner)
			expectedResult2 := &models.RecipePicture{
				ID:      testRecipe2.ID,
				Name:    "testRecipePic",
				Picture: "thisisabas64picture",
			}
			err = recipeDB.AddPicture(context.Background(), expectedResult2, nilOwner)
			Expect(err).To(BeNil())
			pics := recipeDB.Pictures(context.Background(), expectedResult1.ID, nilOwner)
			Expect(pics).To(HaveLen(1))
		})

	})

	Context("recipes collection", func() {

		var (
			err      error
			coreDB   db.DB
			recipeDB RecipeStore
			mongoDB  *MongoRecipeStore
		)

		BeforeEach(func() {
			addr := config.Config.GetString(db.RecipeDBHostCfg)
			coreDB, err = db.NewDatabaseClient(addr)
			Expect(err).ToNot(HaveOccurred())
			recipeDB, err = NewRecipeStore(context.Background(), coreDB)
			Expect(err).ToNot(HaveOccurred())
			mongoDB = recipeDB.(*MongoRecipeStore)
		})

		AfterEach(func() {
			// clean db for testing
			c, cancel := createContext()
			recipeDB.(*MongoRecipeStore).MongoClient().Client.Database("recipes-manager").Collection("pics").Drop(c)
			cancel()
			c, cancel = createContext()
			recipeDB.(*MongoRecipeStore).MongoClient().Client.Database("recipes-manager").Collection("recipes").Drop(c)
			cancel()

			err = coreDB.Close()
			Expect(err).ToNot(HaveOccurred())
		})

		It("can insert a models.Recipe and then read it", func() {
			expectedResult := &models.Recipe{
				ID:          models.NewRecipeID(),
				Name:        "testRecipe",
				Ingredients: []models.Ingredients{},
				Description: "describes the test recipe",
				PictureLink: []string{},
				Servings:    1,
			}
			err = recipeDB.Insert(context.Background(), expectedResult)
			Expect(err).To(BeNil())
			recipe, err := mongoDB.GetByName(context.Background(), expectedResult.Name)
			defer mongoDB.RemoveByName(context.Background(), expectedResult.Name)
			Expect(err).To(BeNil())
			Expect(recipe).To(Equal(expectedResult))
		})

		It("can remove a models.Recipe by id", func() {
			testInput := &models.Recipe{
				ID:          models.NewRecipeID(),
				Name:        "removeIDTestRecipe",
				Ingredients: []models.Ingredients{},
				Description: "describes the remove test recipe",
				PictureLink: []string{},
				Servings:    1,
			}
			err = recipeDB.Insert(context.Background(), testInput)
			Expect(err).To(BeNil())
			err := recipeDB.RemoveByOwner(context.Background(), testInput.ID, nilOwner)
			Expect(err).To(BeNil())

			// Try to find it after it has been removed ...
			recipe, err := mongoDB.GetByName(context.Background(), testInput.Name)
			Expect(err).ToNot(BeNil())
			Expect(recipe).ToNot(Equal(testInput))
		})

		It("can remove a models.Recipe by name", func() {
			testInput := &models.Recipe{
				ID:          models.NewRecipeID(),
				Name:        "removeTestRecipe",
				Ingredients: []models.Ingredients{},
				Description: "describes the remove test recipe",
				PictureLink: []string{},
				Servings:    1,
			}
			err = recipeDB.Insert(context.Background(), testInput)
			Expect(err).To(BeNil())
			err := mongoDB.RemoveByName(context.Background(), testInput.Name)
			Expect(err).To(BeNil())

			// Try to find it after it has been removed ...
			recipe, err := mongoDB.GetByName(context.Background(), testInput.Name)
			Expect(err).ToNot(BeNil())
			Expect(recipe).ToNot(Equal(testInput))
		})

		It("can list all Recipes and filter them by name and description", func() {
			expectedResult := &models.Recipe{
				ID:          models.NewRecipeID(),
				Name:        "testRecipe",
				Ingredients: []models.Ingredients{},
				Description: "describes the test recipe",
				PictureLink: []string{},
				Servings:    1,
			}
			recipeDB.Insert(context.Background(), expectedResult)
			defer mongoDB.RemoveByName(context.Background(), expectedResult.Name)
			expectedResult2 := &models.Recipe{
				ID:          models.NewRecipeID(),
				Name:        "something",
				Ingredients: []models.Ingredients{},
				Description: "to find",
				PictureLink: []string{},
				Servings:    1,
			}
			recipeDB.Insert(context.Background(), expectedResult2)
			defer mongoDB.RemoveByName(context.Background(), expectedResult2.Name)

			recipes := recipeDB.IDs(context.Background(), &models.RecipeSearchFilter{Name: "something", Description: "describes"}, nilOwner)

			Expect(err).To(BeNil())
			Expect(recipes.Recipes).To(ContainElement(expectedResult.ID.String()))
			Expect(recipes.Recipes).To(ContainElement(expectedResult2.ID.String()))
		})

		It("can list all Recipes and filter them by description", func() {
			expectedResult := &models.Recipe{
				ID:          models.NewRecipeID(),
				Name:        "testRecipe",
				Ingredients: []models.Ingredients{},
				Description: "describes the test recipe",
				PictureLink: []string{},
				Servings:    1,
			}
			recipeDB.Insert(context.Background(), expectedResult)
			defer mongoDB.RemoveByName(context.Background(), expectedResult.Name)
			unExpectedResult := &models.Recipe{
				ID:          models.NewRecipeID(),
				Name:        "noValidTestRecipe",
				Ingredients: []models.Ingredients{},
				Description: "none",
				PictureLink: []string{},
				Servings:    1,
			}
			recipeDB.Insert(context.Background(), unExpectedResult)
			defer mongoDB.RemoveByName(context.Background(), unExpectedResult.Name)

			recipes := recipeDB.IDs(context.Background(), &models.RecipeSearchFilter{Description: "describes"}, nilOwner)

			Expect(err).To(BeNil())
			Expect(recipes.Recipes).To(ContainElement(expectedResult.ID.String()))
		})

		It("can list all Recipes and filter them by name", func() {
			expectedResult := &models.Recipe{
				ID:          models.NewRecipeID(),
				Name:        "testRecipe",
				Ingredients: []models.Ingredients{},
				Description: "describes the test recipe",
				PictureLink: []string{},
				Servings:    1,
			}
			recipeDB.Insert(context.Background(), expectedResult)
			defer mongoDB.RemoveByName(context.Background(), expectedResult.Name)

			recipes := recipeDB.IDs(context.Background(), &models.RecipeSearchFilter{Name: "test"}, nilOwner)

			Expect(err).To(BeNil())
			Expect(recipes.Recipes).To(ContainElement(expectedResult.ID.String()))
		})

		It("can list all Recipes", func() {
			expectedResult := &models.Recipe{
				ID:          models.NewRecipeID(),
				Name:        "testRecipe",
				Ingredients: []models.Ingredients{},
				Description: "describes the test recipe",
				PictureLink: []string{},
				Servings:    1,
			}
			recipeDB.Insert(context.Background(), expectedResult)
			defer mongoDB.RemoveByName(context.Background(), expectedResult.Name)

			recipes := recipeDB.List(context.Background(), nilOwner)

			Expect(err).To(BeNil())
			Expect(recipes).To(ContainElement(expectedResult))
		})

		It("can count up all elements", func() {
			expectedResult := &models.Recipe{
				ID:          models.NewRecipeID(),
				Name:        "testRecipe",
				Ingredients: []models.Ingredients{},
				Description: "describes the test recipe",
				PictureLink: []string{},
				Servings:    1,
			}
			recipeDB.Insert(context.Background(), expectedResult)
			defer mongoDB.RemoveByName(context.Background(), expectedResult.Name)

			n := recipeDB.Num(context.Background(), nilOwner)

			Expect(n).To(BeNumerically("==", 1))
		})

		It("can get a models.Recipe at random", func() {
			expectedResult := &models.Recipe{
				ID:          models.NewRecipeID(),
				Name:        "testRecipe",
				Ingredients: []models.Ingredients{},
				Description: "describes the test recipe",
				PictureLink: []string{},
				Servings:    1,
			}
			recipeDB.Insert(context.Background(), expectedResult)
			defer mongoDB.RemoveByName(context.Background(), expectedResult.Name)

			r := recipeDB.Random(context.Background(), nilOwner)

			Expect(err).To(BeNil())
			Expect(r).To(Equal(expectedResult))
		})

		It("can aggregate the names of all elements", func() {
			expectedResult := &models.Recipe{
				ID:          models.NewRecipeID(),
				Name:        "testRecipe",
				Ingredients: []models.Ingredients{},
				Description: "describes the test recipe",
				PictureLink: []string{},
				Servings:    1,
			}
			recipeDB.Insert(context.Background(), expectedResult)
			defer mongoDB.RemoveByName(context.Background(), expectedResult.Name)

			names := recipeDB.IDs(context.Background(), &models.RecipeSearchFilter{}, nilOwner)

			Expect(names.Recipes).To(ContainElement(expectedResult.ID.String()))
		})

		It("NumByOwner counts only the owner's recipes", func() {
			owner := models.AccID(uuid.New())
			r := models.NewRecipe(models.NewRecipeID())
			r.Name = "num-by-owner"
			r.Owner = owner
			Expect(recipeDB.Insert(context.Background(), r)).To(Succeed())
			defer mongoDB.RemoveByName(context.Background(), r.Name)

			Expect(recipeDB.NumByOwner(context.Background(), owner)).To(Equal(int64(1)))
			Expect(recipeDB.NumByOwner(context.Background(), models.AccID(uuid.New()))).To(Equal(int64(0)))
		})

		It("GetByName and RemoveByName work on the unscoped legacy helpers", func() {
			r := models.NewRecipe(models.NewRecipeID())
			r.Name = "by-name"
			Expect(recipeDB.Insert(context.Background(), r)).To(Succeed())

			got, err := mongoDB.GetByName(context.Background(), "by-name")
			Expect(err).ToNot(HaveOccurred())
			Expect(got.ID).To(Equal(r.ID))

			Expect(mongoDB.RemoveByName(context.Background(), "by-name")).To(Succeed())
			_, err = mongoDB.GetByName(context.Background(), "by-name")
			Expect(err).To(HaveOccurred())
		})

		It("legacy unscoped Remove deletes by id", func() {
			r := models.NewRecipe(models.NewRecipeID())
			r.Name = "legacy-remove"
			Expect(recipeDB.Insert(context.Background(), r)).To(Succeed())

			Expect(mongoDB.Remove(context.Background(), r.ID)).To(Succeed())
			Expect(recipeDB.Get(context.Background(), r.ID, nilOwner).ID).To(Equal(models.InvalidRecipeID()))
		})

	})
})
