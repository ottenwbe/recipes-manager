// SPDX-License-Identifier: MIT

package recipes

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"
	"github.com/ottenwbe/recipes-manager/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// withAccount returns a middleware that simulates an authenticated account
// in the gin context, like the keycloak auth middleware does.
func withAccount(acc *models.Account) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set(account.AccountContextKey, acc)
		c.Next()
	}
}

func doRequest(handler http.Handler, method, path string, body []byte) *httptest.ResponseRecorder {
	var req *http.Request
	if body != nil {
		req = httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

var _ = Describe("recipe ownership", func() {

	Context("RecipeToBsonM with owner filter", func() {
		It("combines the owner filter with AND", func() {
			owner := models.AccID(uuid.MustParse("11111111-1111-1111-1111-111111111111"))
			result := RecipeToBsonM(&models.RecipeSearchFilter{Name: "hi", Owner: owner})

			expected := bson.M{"$and": []bson.M{
				{"name": bson.M{"$regex": "hi"}},
				{"owner": owner},
			}}
			Expect(result).To(Equal(expected))
		})

		It("uses only the owner filter when no other filter is set", func() {
			owner := models.AccID(uuid.MustParse("22222222-2222-2222-2222-222222222222"))
			result := RecipeToBsonM(&models.RecipeSearchFilter{Owner: owner})

			Expect(result).To(Equal(bson.M{"owner": owner}))
		})

		It("ignores the zero owner", func() {
			result := RecipeToBsonM(&models.RecipeSearchFilter{Name: "hi"})

			Expect(result).To(Equal(bson.M{"name": bson.M{"$regex": "hi"}}))
		})
	})

	Context("db", func() {
		var (
			coreDB   db.DB
			recipeDB RecipeStore
			ownerA   models.AccID
			ownerB   models.AccID
			recipeA  *models.Recipe
			recipeB  *models.Recipe
		)

		BeforeEach(func() {
			addr := config.Config.GetString(db.RecipeDBHostCfg)
			var err error
			coreDB, err = db.NewDatabaseClient(addr)
			Expect(err).ToNot(HaveOccurred())
			recipeDB, err = NewRecipeStore(context.Background(), coreDB)
			Expect(err).ToNot(HaveOccurred())

			ownerA = models.AccID(uuid.New())
			ownerB = models.AccID(uuid.New())
			recipeA = models.NewRecipe(models.NewRecipeID())
			recipeA.Name = "ownership-db-a"
			recipeA.Owner = ownerA
			recipeB = models.NewRecipe(models.NewRecipeID())
			recipeB.Name = "ownership-db-b"
			recipeB.Owner = ownerB
			Expect(recipeDB.Insert(context.Background(), recipeA)).To(Succeed())
			Expect(recipeDB.Insert(context.Background(), recipeB)).To(Succeed())
		})

		AfterEach(func() {
			_ = recipeDB.RemoveByOwner(context.Background(), recipeA.ID, ownerA)
			_ = recipeDB.RemoveByOwner(context.Background(), recipeB.ID, ownerB)
			_ = coreDB.Close()
		})

		It("ListByOwner returns only the recipes of the given owner", func() {
			owned := recipeDB.ListByOwner(context.Background(), ownerA)

			Expect(owned).To(HaveLen(1))
			Expect(owned[0].ID).To(Equal(recipeA.ID))
			Expect(owned[0].Owner).To(Equal(ownerA))
		})

		It("IDs filters by owner", func() {
			result := recipeDB.IDs(context.Background(), &models.RecipeSearchFilter{Owner: ownerB}, ownerB)

			Expect(result.Recipes).To(ConsistOf(recipeB.ID.String()))
		})

		It("UpdateByOwner rejects a different owner atomically and leaves the recipe unchanged", func() {
			update := models.NewRecipe(recipeA.ID)
			update.Name = "hijacked"
			update.Owner = recipeA.Owner

			err := recipeDB.UpdateByOwner(context.Background(), recipeA.ID, ownerB, update)

			Expect(err).To(MatchError(ErrNotFoundOrNotOwned))
			Expect(recipeDB.Get(context.Background(), recipeA.ID, ownerA).Name).To(Equal("ownership-db-a"))
		})

		It("UpdateByOwner updates the recipe for the owner", func() {
			update := models.NewRecipe(recipeA.ID)
			update.Name = "renamed-by-owner"
			update.Owner = ownerA

			Expect(recipeDB.UpdateByOwner(context.Background(), recipeA.ID, ownerA, update)).To(Succeed())
			Expect(recipeDB.Get(context.Background(), recipeA.ID, ownerA).Name).To(Equal("renamed-by-owner"))
		})

		It("RemoveByOwner rejects a different owner atomically and keeps the recipe", func() {
			err := recipeDB.RemoveByOwner(context.Background(), recipeA.ID, ownerB)

			Expect(err).To(MatchError(ErrNotFoundOrNotOwned))
			Expect(recipeDB.Get(context.Background(), recipeA.ID, ownerA).ID).ToNot(Equal(models.InvalidRecipeID()))
		})

		It("RemoveByOwner deletes the recipe for the owner", func() {
			Expect(recipeDB.RemoveByOwner(context.Background(), recipeB.ID, ownerB)).To(Succeed())
			Expect(recipeDB.Get(context.Background(), recipeB.ID, ownerB).ID).To(Equal(models.InvalidRecipeID()))
			// cleanup for AfterEach is a no-op now for recipeB
			recipeB.ID = models.NewRecipeID()
		})
	})

	Context("api", func() {
		var (
			coreDB   db.DB
			recipeDB RecipeStore
			ownerA   *models.Account
			ownerB   *models.Account
		)

		BeforeEach(func() {
			gin.SetMode(gin.TestMode)
			config.Config.SetDefault(auth.KeycloakEnabledCfg, true)
			config.Config.SetDefault(auth.AllowUnauthenticatedWritesCfg, false)

			addr := config.Config.GetString(db.RecipeDBHostCfg)
			var err error
			coreDB, err = db.NewDatabaseClient(addr)
			Expect(err).ToNot(HaveOccurred())
			recipeDB, err = NewRecipeStore(context.Background(), coreDB)
			Expect(err).ToNot(HaveOccurred())

			ownerA = models.NewAccount("owner-a@example.com", models.KEYCLOAK)
			ownerB = models.NewAccount("owner-b@example.com", models.KEYCLOAK)
		})

		AfterEach(func() {
			config.Config.SetDefault(auth.KeycloakEnabledCfg, false)
			config.Config.SetDefault(auth.AllowUnauthenticatedWritesCfg, false)
			_ = coreDB.Close()
		})

		newAPIHandler := func(middleware ...gin.HandlerFunc) http.Handler {
			handler := server.NewHandler("*", middleware...)
			Expect(AddRecipesAPIToHandler(handler, recipeDB, nil, config.Config)).To(Succeed())
			return handler
		}

		It("POST assigns the authenticated account as owner", func() {
			handler := newAPIHandler(withAccount(ownerA))

			body, _ := json.Marshal(models.Recipe{Name: "owned-by-a", Servings: 2})
			rec := doRequest(handler, http.MethodPost, "/api/v1/recipes", body)

			Expect(rec.Code).To(Equal(http.StatusCreated))
			var created models.Recipe
			Expect(json.Unmarshal(rec.Body.Bytes(), &created)).To(Succeed())
			Expect(created.Owner).To(Equal(ownerA.ID))

			stored := recipeDB.Get(context.Background(), created.ID, ownerA.ID)
			Expect(stored.ID).ToNot(Equal(models.InvalidRecipeID()))
			Expect(stored.Owner).To(Equal(ownerA.ID))
			_ = recipeDB.RemoveByOwner(context.Background(), created.ID, ownerA.ID)
		})

		It("POST returns 401 when no account is authenticated", func() {
			handler := newAPIHandler() // no account middleware

			body, _ := json.Marshal(models.Recipe{Name: "anonymous", Servings: 1})
			rec := doRequest(handler, http.MethodPost, "/api/v1/recipes", body)

			Expect(rec.Code).To(Equal(http.StatusUnauthorized))
		})

		It("POST rejects unauthenticated writes when keycloak is disabled by default", func() {
			config.Config.SetDefault(auth.KeycloakEnabledCfg, false)
			handler := newAPIHandler()

			body, _ := json.Marshal(models.Recipe{Name: "dev-mode", Servings: 1})
			rec := doRequest(handler, http.MethodPost, "/api/v1/recipes", body)
			Expect(rec.Code).To(Equal(http.StatusUnauthorized))
		})

		It("POST permits unauthenticated writes only when explicitly enabled", func() {
			config.Config.SetDefault(auth.KeycloakEnabledCfg, false)
			config.Config.SetDefault(auth.AllowUnauthenticatedWritesCfg, true)
			handler := newAPIHandler()

			body, _ := json.Marshal(models.Recipe{Name: "dev-mode", Servings: 1})
			rec := doRequest(handler, http.MethodPost, "/api/v1/recipes", body)

			Expect(rec.Code).To(Equal(http.StatusCreated))
			var created models.Recipe
			Expect(json.Unmarshal(rec.Body.Bytes(), &created)).To(Succeed())
			Expect(created.Owner).To(Equal(models.AccID(uuid.Nil)))
			_ = recipeDB.RemoveByOwner(context.Background(), created.ID, models.AccID(uuid.Nil))
		})

		It("PUT returns 404 for a non-owner (uniform, anti-enumeration)", func() {
			recipe := models.NewRecipe(models.NewRecipeID())
			recipe.Name = "owned-by-a"
			recipe.Owner = ownerA.ID
			Expect(recipeDB.Insert(context.Background(), recipe)).To(Succeed())
			defer func() { _ = recipeDB.RemoveByOwner(context.Background(), recipe.ID, ownerA.ID) }()

			handler := newAPIHandler(withAccount(ownerB))
			body, _ := json.Marshal(models.Recipe{Name: "hijacked", Servings: 1})
			rec := doRequest(handler, http.MethodPut, "/api/v1/recipes/"+recipe.ID.String(), body)

			Expect(rec.Code).To(Equal(http.StatusNotFound))
		})

		It("PUT succeeds for the owner and keeps the owner unchanged", func() {
			recipe := models.NewRecipe(models.NewRecipeID())
			recipe.Name = "owned-by-a"
			recipe.Owner = ownerA.ID
			Expect(recipeDB.Insert(context.Background(), recipe)).To(Succeed())
			defer func() { _ = recipeDB.RemoveByOwner(context.Background(), recipe.ID, ownerA.ID) }()

			handler := newAPIHandler(withAccount(ownerA))
			body, _ := json.Marshal(models.Recipe{Name: "renamed", Owner: ownerB.ID, Servings: 1}) // client tries to change the owner
			rec := doRequest(handler, http.MethodPut, "/api/v1/recipes/"+recipe.ID.String(), body)

			Expect(rec.Code).To(Equal(http.StatusNoContent))
			stored := recipeDB.Get(context.Background(), recipe.ID, ownerA.ID)
			Expect(stored.Name).To(Equal("renamed"))
			Expect(stored.Owner).To(Equal(ownerA.ID))
		})

		It("DELETE returns 404 for a non-owner and 204 for the owner", func() {
			recipe := models.NewRecipe(models.NewRecipeID())
			recipe.Name = "owned-by-a"
			recipe.Owner = ownerA.ID
			Expect(recipeDB.Insert(context.Background(), recipe)).To(Succeed())

			nonOwnerHandler := newAPIHandler(withAccount(ownerB))
			rec := doRequest(nonOwnerHandler, http.MethodDelete, "/api/v1/recipes/"+recipe.ID.String(), nil)
			Expect(rec.Code).To(Equal(http.StatusNotFound))
			Expect(recipeDB.Get(context.Background(), recipe.ID, ownerA.ID).ID).ToNot(Equal(models.InvalidRecipeID()))

			ownerHandler := newAPIHandler(withAccount(ownerA))
			rec = doRequest(ownerHandler, http.MethodDelete, "/api/v1/recipes/"+recipe.ID.String(), nil)
			Expect(rec.Code).To(Equal(http.StatusNoContent))
			Expect(recipeDB.Get(context.Background(), recipe.ID, ownerA.ID).ID).To(Equal(models.InvalidRecipeID()))
		})

		It("GET /recipes/me returns only the recipes of the authenticated account", func() {
			recipeA := models.NewRecipe(models.NewRecipeID())
			recipeA.Name = "mine"
			recipeA.Owner = ownerA.ID
			recipeB := models.NewRecipe(models.NewRecipeID())
			recipeB.Name = "not-mine"
			recipeB.Owner = ownerB.ID
			Expect(recipeDB.Insert(context.Background(), recipeA)).To(Succeed())
			Expect(recipeDB.Insert(context.Background(), recipeB)).To(Succeed())
			defer func() {
				_ = recipeDB.RemoveByOwner(context.Background(), recipeA.ID, ownerA.ID)
				_ = recipeDB.RemoveByOwner(context.Background(), recipeB.ID, ownerB.ID)
			}()

			handler := newAPIHandler(withAccount(ownerA))
			rec := doRequest(handler, http.MethodGet, "/api/v1/recipes/me", nil)

			Expect(rec.Code).To(Equal(http.StatusOK))
			var mine []*models.Recipe
			Expect(json.Unmarshal(rec.Body.Bytes(), &mine)).To(Succeed())
			Expect(mine).To(HaveLen(1))
			Expect(mine[0].ID).To(Equal(recipeA.ID))
			Expect(mine[0].Owner).To(Equal(ownerA.ID))
		})

		It("GET /recipes/me returns 401 when no account is authenticated", func() {
			handler := newAPIHandler()

			rec := doRequest(handler, http.MethodGet, "/api/v1/recipes/me", nil)

			Expect(rec.Code).To(Equal(http.StatusUnauthorized))
		})
	})
})

// visibleIDs collects the string IDs of the given recipes into a set-friendly slice
func visibleIDs(recipes []*models.Recipe) []string {
	ids := make([]string, 0, len(recipes))
	for _, r := range recipes {
		ids = append(ids, r.ID.String())
	}
	return ids
}

var _ = Describe("recipe visibility", func() {

	Context("db", func() {
		var (
			coreDB   db.DB
			recipeDB RecipeStore
			ownerA   models.AccID
			ownerB   models.AccID
			ownerC   models.AccID // stranger: owns nothing in this context
			pubA     *models.Recipe
			privA    *models.Recipe
			pubB     *models.Recipe
			privB    *models.Recipe
			legacy   *models.Recipe // no visibility set -> legacy document
		)

		newRecipe := func(name string, owner models.AccID, visibility models.Visibility) *models.Recipe {
			recipe := models.NewRecipe(models.NewRecipeID())
			recipe.Name = name
			recipe.Owner = owner
			recipe.Visibility = visibility
			Expect(recipeDB.Insert(context.Background(), recipe)).To(Succeed())
			return recipe
		}

		BeforeEach(func() {
			addr := config.Config.GetString(db.RecipeDBHostCfg)
			var err error
			coreDB, err = db.NewDatabaseClient(addr)
			Expect(err).ToNot(HaveOccurred())
			recipeDB, err = NewRecipeStore(context.Background(), coreDB)
			Expect(err).ToNot(HaveOccurred())

			// start from a known-clean collection so the strict assertions
			// below are independent of other specs' leftovers (ginkgo
			// randomizes the spec order)
			recipeDB.Clear(context.Background())

			ownerA = models.AccID(uuid.New())
			ownerB = models.AccID(uuid.New())
			ownerC = models.AccID(uuid.New())

			pubA = newRecipe("visibility-pub-a", ownerA, models.VisibilityPublic)
			privA = newRecipe("visibility-priv-a", ownerA, models.VisibilityPrivate)
			pubB = newRecipe("visibility-pub-b", ownerB, models.VisibilityPublic)
			privB = newRecipe("visibility-priv-b", ownerB, models.VisibilityPrivate)
			legacy = newRecipe("visibility-legacy", ownerB, "")
		})

		AfterEach(func() {
			recipeDB.Clear(context.Background())
			_ = coreDB.Close()
		})

		It("List shows non-private recipes of everyone plus the owner's private recipes", func() {
			accessibleForA := recipeDB.List(context.Background(), ownerA)
			Expect(visibleIDs(accessibleForA)).To(ConsistOf(
				pubA.ID.String(), privA.ID.String(), pubB.ID.String(), legacy.ID.String(),
			))
			// another user's private recipe stays hidden
			Expect(visibleIDs(accessibleForA)).ToNot(ContainElement(privB.ID.String()))

			accessibleForC := recipeDB.List(context.Background(), ownerC)
			Expect(visibleIDs(accessibleForC)).To(ConsistOf(
				pubA.ID.String(), pubB.ID.String(), legacy.ID.String(),
			))
			Expect(visibleIDs(accessibleForC)).ToNot(ContainElement(privA.ID.String()))
		})

		It("treats a legacy recipe without a visibility value as public", func() {
			// a stranger can fetch it because it is effectively public
			fetched := recipeDB.Get(context.Background(), legacy.ID, ownerC)
			Expect(fetched).NotTo(BeNil())
			Expect(fetched.ID).To(Equal(legacy.ID))

			accessible := recipeDB.List(context.Background(), ownerC)
			Expect(visibleIDs(accessible)).To(ContainElement(legacy.ID.String()))
		})

		It("IDs returns only the IDs accessible to the given user", func() {
			result := recipeDB.IDs(context.Background(), &models.RecipeSearchFilter{}, ownerA)
			Expect(result.Recipes).To(ConsistOf(
				pubA.ID.String(), privA.ID.String(), pubB.ID.String(), legacy.ID.String(),
			))

			strangerResult := recipeDB.IDs(context.Background(), &models.RecipeSearchFilter{}, ownerC)
			Expect(strangerResult.Recipes).To(ConsistOf(
				pubA.ID.String(), pubB.ID.String(), legacy.ID.String(),
			))
		})

		It("IDs honors the owner filter combined with visibility", func() {
			// owner filter matches the querying user: all of the owner's recipes
			result := recipeDB.IDs(context.Background(), &models.RecipeSearchFilter{Owner: ownerA}, ownerA)
			Expect(result.Recipes).To(ConsistOf(
				pubA.ID.String(), privA.ID.String(),
			))

			// owner filter for someone else: only the public/legacy ones
			otherResult := recipeDB.IDs(context.Background(), &models.RecipeSearchFilter{Owner: ownerB}, ownerC)
			Expect(otherResult.Recipes).To(ConsistOf(
				pubB.ID.String(), legacy.ID.String(),
			))
		})

		It("Random only returns recipes accessible to the user", func() {
			accessibleForA := map[string]bool{
				pubA.ID.String():   true,
				privA.ID.String():  true,
				pubB.ID.String():   true,
				legacy.ID.String(): true,
			}
			recipe := recipeDB.Random(context.Background(), ownerA)
			Expect(recipe.ID).ToNot(Equal(models.InvalidRecipeID()))
			Expect(accessibleForA[recipe.ID.String()]).To(BeTrue())
		})

		It("Random returns an invalid recipe when nothing is accessible", func() {
			// remove everything public/legacy so only other users' private recipes remain
			Expect(recipeDB.RemoveByOwner(context.Background(), pubA.ID, ownerA)).To(Succeed())
			Expect(recipeDB.RemoveByOwner(context.Background(), pubB.ID, ownerB)).To(Succeed())
			Expect(recipeDB.RemoveByOwner(context.Background(), legacy.ID, ownerB)).To(Succeed())

			recipe := recipeDB.Random(context.Background(), ownerC)
			Expect(recipe.ID).To(Equal(models.InvalidRecipeID()))
		})
	})

	Context("RemoveAllByOwner", func() {
		var (
			coreDB   db.DB
			recipeDB RecipeStore
			ownerA   models.AccID
			ownerB   models.AccID
			recipeA1 *models.Recipe
			recipeA2 *models.Recipe
			recipeB  *models.Recipe
		)

		BeforeEach(func() {
			addr := config.Config.GetString(db.RecipeDBHostCfg)
			var err error
			coreDB, err = db.NewDatabaseClient(addr)
			Expect(err).ToNot(HaveOccurred())
			recipeDB, err = NewRecipeStore(context.Background(), coreDB)
			Expect(err).ToNot(HaveOccurred())

			recipeDB.Clear(context.Background())

			ownerA = models.AccID(uuid.New())
			ownerB = models.AccID(uuid.New())

			recipeA1 = models.NewRecipe(models.NewRecipeID())
			recipeA1.Name = "delete-by-owner-a1"
			recipeA1.Owner = ownerA
			Expect(recipeDB.Insert(context.Background(), recipeA1)).To(Succeed())

			recipeA2 = models.NewRecipe(models.NewRecipeID())
			recipeA2.Name = "delete-by-owner-a2"
			recipeA2.Owner = ownerA
			Expect(recipeDB.Insert(context.Background(), recipeA2)).To(Succeed())

			recipeB = models.NewRecipe(models.NewRecipeID())
			recipeB.Name = "delete-by-owner-b"
			recipeB.Owner = ownerB
			Expect(recipeDB.Insert(context.Background(), recipeB)).To(Succeed())
		})

		AfterEach(func() {
			recipeDB.Clear(context.Background())
			_ = coreDB.Close()
		})

		It("deletes all recipes of the owner and keeps other owners' recipes", func() {
			Expect(recipeDB.RemoveAllByOwner(context.Background(), ownerA)).To(Succeed())

			Expect(recipeDB.Get(context.Background(), recipeA1.ID, ownerA).ID).To(Equal(models.InvalidRecipeID()))
			Expect(recipeDB.Get(context.Background(), recipeA2.ID, ownerA).ID).To(Equal(models.InvalidRecipeID()))
			Expect(recipeDB.Get(context.Background(), recipeB.ID, ownerB).ID).To(Equal(recipeB.ID))
		})

		It("succeeds without error for an owner without recipes", func() {
			Expect(recipeDB.RemoveAllByOwner(context.Background(), models.AccID(uuid.New()))).To(Succeed())

			// nothing changed
			Expect(recipeDB.Get(context.Background(), recipeA1.ID, ownerA).ID).To(Equal(recipeA1.ID))
			Expect(recipeDB.Get(context.Background(), recipeB.ID, ownerB).ID).To(Equal(recipeB.ID))
		})
	})
})
