// SPDX-License-Identifier: MIT

package recipes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"

	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/models"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// apiBaseURL returns the base URL of the test server based on the configured
// server address (html.address), so tests do not depend on a hardcoded port.
func apiBaseURL() string {
	addr := config.Config.GetString(server.AddressCfg)
	if strings.HasPrefix(addr, ":") {
		return "http://localhost" + addr
	}
	return "http://" + addr
}

var (
	appServer *server.Server
	database  db.DB
	recipes   RecipeStore
)

var _ = BeforeSuite(func() {
	handler := server.NewHandler("*")
	var err error
	addr := config.Config.GetString(db.RecipeDBHostCfg)
	database, err = db.NewDatabaseClient(addr)
	Expect(err).ToNot(HaveOccurred())
	recipes, err = NewRecipeStore(context.Background(), database)
	Expect(err).ToNot(HaveOccurred())
	err = AddRecipesAPIToHandler(handler, recipes, nil, config.Config)
	Expect(err).ToNot(HaveOccurred())
	appServer = server.NewServerWithAddress(handler)
	appServer.Run()
	time.Sleep(500 * time.Millisecond)
})

var _ = AfterSuite(func() {
	config.Config.SetDefault(auth.AllowUnauthenticatedWritesCfg, false)
	// Only close appServer if it was successfully created
	if appServer != nil {
		err := appServer.Close()
		if err != nil {
			Fail(err.Error())
		}
	}
	// Only close database if it was successfully created
	if database != nil {
		err := database.Close()
		if err != nil {
			Fail(err.Error())
		}
	}
})

var _ = Describe("recipesAPI", func() {
	BeforeEach(func() {
		config.Config.SetDefault(auth.AllowUnauthenticatedWritesCfg, true)
	})

	Context("Creating the API V1", func() {
		It("should get created", func() {
			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes")
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(200))
		})
	})

	Context("List Recipes", func() {
		It("returns 400 when owner is not a uuid", func() {
			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes?owner=not-a-uuid")
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(400))
		})

		It("returns 400 when a search parameter is too long", func() {
			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes?name=" + strings.Repeat("a", MaxSearchQueryLength+1))
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(400))
		})

		It("returns 400 when an ingredient search parameter is too long", func() {
			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes?ingredient=" + strings.Repeat("a", MaxSearchQueryLength+1))
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(400))
		})

		It("should be able to filter by name", func() {

			createRandomRecipes(5, recipes)
			expectedID := createAndPersistDefaultRecipe(recipes)
			defer func() { // delete recently created recipe
				recipes.RemoveByOwner(context.Background(), expectedID, nilOwner)
			}()

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes?name=retrieve")

			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(200))

			var recipeIDs models.RecipeList
			_ = json.NewDecoder(resp.Body).Decode(&recipeIDs)
			Expect(len(recipeIDs.Recipes)).To(Equal(1))
			Expect(expectedID.String()).To(Equal(recipeIDs.Recipes[0]))
		})

		It("should be able to filter by description", func() {

			createRandomRecipes(5, recipes)
			expectedID := createAndPersistDefaultRecipe(recipes)
			defer func() { // delete recently created recipe
				recipes.RemoveByOwner(context.Background(), expectedID, nilOwner)
			}()

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes?description=details")

			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(200))

			var recipeIDs models.RecipeList
			_ = json.NewDecoder(resp.Body).Decode(&recipeIDs)
			Expect(len(recipeIDs.Recipes)).To(Equal(1))
			Expect(expectedID.String()).To(Equal(recipeIDs.Recipes[0]))
		})

		It("should be able to filter by name and description", func() {

			createRandomRecipes(5, recipes) //add noise
			expectedID1 := createAndPersistNewRecipe("search", "none", models.Ingredients{Name: "hi"}, recipes)
			defer func() { // delete recently created recipe
				recipes.RemoveByOwner(context.Background(), expectedID1, nilOwner)
			}()
			expectedID2 := createAndPersistNewRecipe("none", "find", models.Ingredients{Name: "hi"}, recipes)
			defer func() { // delete recently created recipe
				recipes.RemoveByOwner(context.Background(), expectedID2, nilOwner)
			}()

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes?description=find&name=search")

			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(200))

			var recipeIDs models.RecipeList
			_ = json.NewDecoder(resp.Body).Decode(&recipeIDs)
			Expect(len(recipeIDs.Recipes)).To(Equal(2))
			Expect(recipeIDs.Recipes).To(ContainElement(expectedID1.String()))
			Expect(recipeIDs.Recipes).To(ContainElement(expectedID2.String()))
		})

		It("should not return elements that do not match the search query", func() {

			createRandomRecipes(5, recipes) //add noise
			expectedID := createAndPersistNewRecipe("search", "test", models.Ingredients{Name: "hi"}, recipes)
			defer func() { // delete recently created recipe
				recipes.RemoveByOwner(context.Background(), expectedID, nilOwner)
			}()

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes?description=find")

			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(200))

			var recipeIDs []string
			_ = json.NewDecoder(resp.Body).Decode(&recipeIDs)
			Expect(len(recipeIDs)).To(Equal(0))
		})
	})

	Context("Get Recipes", func() {
		It("can retrieve an recipe by id", func() {
			expectedRecipe, _ := createRandomRecipes(1, recipes) //recipes

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes/" + expectedRecipe[0].ID.String())
			Expect(err).ToNot(HaveOccurred())

			Expect(resp.StatusCode).To(Equal(200))

			var recipe models.Recipe
			_ = json.NewDecoder(resp.Body).Decode(&recipe)
			Expect(recipe).To(Equal(*expectedRecipe[0]))
		})

		It("can retrieve an recipe by id and scale the recipe", func() {
			id := createAndPersistDefaultRecipe(recipes)

			resp, err := http.Get(fmt.Sprintf(apiBaseURL()+"/api/v1/recipes/%v?servings=2", id.String()))
			Expect(err).ToNot(HaveOccurred())

			Expect(resp.StatusCode).To(Equal(200))

			var recipe models.Recipe
			_ = json.NewDecoder(resp.Body).Decode(&recipe)
			Expect(len(recipe.Ingredients)).ToNot(Equal(0))
			Expect(recipe.Ingredients[0].Amount).To(Equal(200.0))
		})

		It("returns 400 when servings is not a number", func() {
			id := createAndPersistDefaultRecipe(recipes)

			resp, err := http.Get(fmt.Sprintf(apiBaseURL()+"/api/v1/recipes/%v?servings=abc", id.String()))
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(400))
		})
	})

	Context("Get Recipes Pictures", func() {
		It("returns a 404 when no recipe exists", func() {
			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes/" + models.InvalidRecipeID().String() + "/pictures")
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(404))
		})

		It("returns 400 when the picture name is too long", func() {
			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes/" + models.InvalidRecipeID().String() + "/pictures/" + strings.Repeat("a", models.MaxPictureNameLength+1))
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(400))
		})

		It("returns a single picture by name", func() {
			id := createAndPersistDefaultRecipe(recipes)
			defer func() { recipes.RemoveByOwner(context.Background(), id, nilOwner) }()
			Expect(recipes.AddPicture(context.Background(), &models.RecipePicture{ID: id, Name: "pic1", Picture: "base64"}, nilOwner)).To(Succeed())

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes/" + id.String() + "/pictures/pic1")
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(200))

			var pic models.RecipePicture
			_ = json.NewDecoder(resp.Body).Decode(&pic)
			Expect(pic.Name).To(Equal("pic1"))
		})

		It("returns 404 for a missing picture of an existing recipe", func() {
			id := createAndPersistDefaultRecipe(recipes)
			defer func() { recipes.RemoveByOwner(context.Background(), id, nilOwner) }()

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes/" + id.String() + "/pictures/nope")
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(404))
		})

		It("returns all pictures of a persisted recipe", func() {
			id := createAndPersistDefaultRecipe(recipes)
			defer func() { // delete recently created recipe
				recipes.RemoveByOwner(context.Background(), id, nilOwner)
			}()

			err := recipes.AddPicture(context.Background(), &models.RecipePicture{
				ID:      id,
				Name:    "testRecipePic1",
				Picture: "thisisabas64picture",
			}, nilOwner)
			Expect(err).ToNot(HaveOccurred())
			err = recipes.AddPicture(context.Background(), &models.RecipePicture{
				ID:      id,
				Name:    "testRecipePic2",
				Picture: "thisisabas64picture2",
			}, nilOwner)
			Expect(err).ToNot(HaveOccurred())

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes/" + id.String() + "/pictures")
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(200))

			var pictures map[string]models.RecipePicture
			_ = json.NewDecoder(resp.Body).Decode(&pictures)
			Expect(len(pictures)).To(Equal(2))
			Expect(pictures).To(HaveKey("testRecipePic1"))
			Expect(pictures).To(HaveKey("testRecipePic2"))
			Expect(pictures["testRecipePic1"].Picture).To(Equal("thisisabas64picture"))
		})
	})

	Context("Randomly getting recipes", func() {
		It("returns a 404 when no recipe exists ", func() {
			recipes.Clear(context.Background())

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes-random")
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(404))
		})

		It("returns a valid random recipe", func() {
			recipes.Clear(context.Background())
			_, expectedRecipesIDs := createRandomRecipes(10, recipes) //recipes

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes-random")
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(200))

			var recipe models.Recipe
			_ = json.NewDecoder(resp.Body).Decode(&recipe)

			Expect(err).ToNot(HaveOccurred())
			Expect(recipe.ID).To(BeElementOf(expectedRecipesIDs))
		})

		It("can retrieve a random recipe and scale the recipe", func() {
			recipes.Clear(context.Background())

			_ = createAndPersistDefaultRecipe(recipes)

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes-random?servings=2")
			Expect(err).ToNot(HaveOccurred())

			Expect(resp.StatusCode).To(Equal(200))

			var recipe models.Recipe
			_ = json.NewDecoder(resp.Body).Decode(&recipe)
			Expect(len(recipe.Ingredients)).ToNot(Equal(0))
			Expect(recipe.Ingredients[0].Amount).To(Equal(200.0))
		})

		It("returns 400 when servings is out of int8 range", func() {
			recipes.Clear(context.Background())
			_ = createAndPersistDefaultRecipe(recipes)

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes-random?servings=999")
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(400))
		})
	})

	Context("Counting Recipes", func() {
		It("returns 0 when no recipes are persisted", func() {
			recipes.Clear(context.Background())

			_, _ = createRandomRecipes(10, recipes)

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes-count")
			Expect(err).ToNot(HaveOccurred())

			result, err := io.ReadAll(resp.Body)
			Expect(err).ToNot(HaveOccurred())

			Expect(resp.StatusCode).To(Equal(200))
			Expect(string(result)).To(Equal("10"))
		})

		It("returns the amount of persisted recipes", func() {
			recipes.Clear(context.Background())

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes-count")
			Expect(err).ToNot(HaveOccurred())

			result, err := io.ReadAll(resp.Body)
			Expect(err).ToNot(HaveOccurred())

			Expect(resp.StatusCode).To(Equal(200))
			Expect(string(result)).To(Equal("0"))
		})

		It("requires authentication", func() {
			// the endpoint counts the recipes accessible to the account, so
			// it is only available to authenticated callers
			config.Config.SetDefault(auth.AllowUnauthenticatedWritesCfg, false)

			resp, err := http.Get(apiBaseURL() + "/api/v1/recipes-count")
			Expect(err).ToNot(HaveOccurred())

			Expect(resp.StatusCode).To(Equal(401))
		})
	})

	Context("Posting Recipes", func() {
		It("is not possible with malformed documents", func() {
			recipes.Clear(context.Background())

			resp, err := http.Post(apiBaseURL()+"/api/v1/recipes", "application/json", bytes.NewBuffer(nil))
			Expect(err).ToNot(HaveOccurred())

			Expect(resp.StatusCode).To(Equal(400))
		})

		It("persists a new recipe", func() {
			recipes.Clear(context.Background())

			const POSTTEST = "PostTest"
			const POSTDESCRIPTION = "Test \n 123"

			recipe := models.Recipe{Servings: 2, Name: POSTTEST, Description: POSTDESCRIPTION}
			recipeJSON, _ := json.Marshal(recipe)

			resp, err := http.Post(apiBaseURL()+"/api/v1/recipes", "application/json", bytes.NewBuffer(recipeJSON))
			Expect(err).ToNot(HaveOccurred())

			ids := recipes.IDs(context.Background(), &models.RecipeSearchFilter{Name: POSTTEST}, nilOwner)
			Expect(len(ids.Recipes)).To(Equal(1))
			retrievedRecipe := recipes.Get(context.Background(), models.NewRecipeIDFromString(ids.Recipes[0]), nilOwner)
			Expect(retrievedRecipe.ID).ToNot(Equal(models.InvalidRecipeID()))

			Expect(resp.StatusCode).To(Equal(201))
			Expect(retrievedRecipe.Servings).To(Equal(recipe.Servings))
			Expect(retrievedRecipe.Description).To(Equal(recipe.Description))
		})

		It("returns 400 for an empty recipe name", func() {
			recipes.Clear(context.Background())

			recipe := models.Recipe{Servings: 2, Description: "no name"}
			recipeJSON, _ := json.Marshal(recipe)

			resp, err := http.Post(apiBaseURL()+"/api/v1/recipes", "application/json", bytes.NewBuffer(recipeJSON))
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(400))
		})

		It("returns 400 for an invalid visibility value", func() {
			recipes.Clear(context.Background())

			recipe := models.Recipe{Servings: 2, Name: "vis", Description: "desc", Visibility: "bogus"}
			recipeJSON, _ := json.Marshal(recipe)

			resp, err := http.Post(apiBaseURL()+"/api/v1/recipes", "application/json", bytes.NewBuffer(recipeJSON))
			Expect(err).ToNot(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(400))
		})
	})

	Context("DELETE Recipes", func() {

		It("removes a persisted recipe", func() {
			id := createAndPersistDefaultRecipe(recipes)
			client := &http.Client{}
			request, _ := http.NewRequest(http.MethodDelete, apiBaseURL()+"/api/v1/recipes/"+id.String(), bytes.NewBuffer(nil))
			response, err := client.Do(request)
			Expect(err).ToNot(HaveOccurred())
			Expect(response.StatusCode).To(Equal(http.StatusNoContent))
		})
	})

	Context("PUT Recipes", func() {

		It("persists a change to a recipe", func() {
			recipes.Clear(context.Background())

			const POSTTEST = "PostTest"
			const POSTDESCRIPTION = "Test \n 123"

			recipe := models.Recipe{Servings: 2, Name: POSTTEST, Description: POSTDESCRIPTION}
			recipeJSON, _ := json.Marshal(recipe)

			_, err := http.Post(apiBaseURL()+"/api/v1/recipes", "application/json", bytes.NewBuffer(recipeJSON))
			Expect(err).ToNot(HaveOccurred())

			// update recipe
			recipe.Servings = 3
			recipe.Description = "updated"

			// post updated recipe
			client := &http.Client{}
			recipeJSON, _ = json.Marshal(recipe)
			retrievedRecipe, _ := getByName(recipes, POSTTEST)
			request, _ := http.NewRequest(http.MethodPut, apiBaseURL()+"/api/v1/recipes/"+retrievedRecipe.ID.String(), bytes.NewBuffer(recipeJSON))
			request.Header.Set("Content-Type", "application/json")
			resp, err := client.Do(request)
			Expect(err).ToNot(HaveOccurred())

			retrievedRecipe, err = getByName(recipes, POSTTEST)
			Expect(err).ToNot(HaveOccurred())

			Expect(resp.StatusCode).To(Equal(204))
			Expect(retrievedRecipe.Servings).To(Equal(recipe.Servings))
			Expect(retrievedRecipe.Description).To(Equal(recipe.Description))
		})
	})

})

func createAndPersistNewRecipe(name string, description string, ingredient models.Ingredients, recipes RecipeStore) models.RecipeID {
	id := models.NewRecipeID()

	expectedRecipe := models.NewRecipe(id)
	expectedRecipe.Name = name
	expectedRecipe.Ingredients = make([]models.Ingredients, 0)
	expectedRecipe.Servings = 1
	expectedRecipe.Description = description
	expectedRecipe.Ingredients = append(expectedRecipe.Ingredients, ingredient)
	recipes.Insert(context.Background(), expectedRecipe)

	return id
}

func createAndPersistDefaultRecipe(recipes RecipeStore) models.RecipeID {
	ingredient := models.Ingredients{Amount: 100,
		Unit: "g",
		Name: "Test"}
	return createAndPersistNewRecipe("retrieve recipe", "details", ingredient, recipes)
}

func createRandomRecipes(num int, recipes RecipeStore) ([]*models.Recipe, []models.RecipeID) {

	randomRecipes := make([]*models.Recipe, num)
	randomIds := make([]models.RecipeID, num)

	for id := 0; id < num; id++ {
		randomIds[id] = models.NewRecipeID()
		randomRecipes[id] = models.NewRecipe(randomIds[id])
	}

	for _, id := range randomRecipes {
		if err := recipes.Insert(context.Background(), id); err != nil {
			Fail(err.Error())
		}
	}

	return randomRecipes, randomIds
}
