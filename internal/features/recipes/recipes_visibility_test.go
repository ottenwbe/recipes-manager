// SPDX-License-Identifier: MIT

package recipes

import (
	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"
	"github.com/ottenwbe/recipes-manager/models"
)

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
			recipeDB RecipeDB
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
			Expect(recipeDB.Insert(recipe)).To(Succeed())
			return recipe
		}

		BeforeEach(func() {
			addr := config.Config.GetString(db.RecipeDBHostCfg)
			var err error
			coreDB, err = db.NewDatabaseClient(addr)
			Expect(err).ToNot(HaveOccurred())
			recipeDB, err = NewRecipeDB(coreDB)
			Expect(err).ToNot(HaveOccurred())

			// start from a known-clean collection so the strict assertions
			// below are independent of other specs' leftovers (ginkgo
			// randomizes the spec order)
			recipeDB.Clear()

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
			recipeDB.Clear()
			_ = coreDB.Close()
		})

		It("ListAccessible shows non-private recipes of everyone plus the owner's private recipes", func() {
			accessibleForA := recipeDB.ListAccessible(ownerA)
			Expect(visibleIDs(accessibleForA)).To(ConsistOf(
				pubA.ID.String(), privA.ID.String(), pubB.ID.String(), legacy.ID.String(),
			))
			// another user's private recipe stays hidden
			Expect(visibleIDs(accessibleForA)).ToNot(ContainElement(privB.ID.String()))

			accessibleForC := recipeDB.ListAccessible(ownerC)
			Expect(visibleIDs(accessibleForC)).To(ConsistOf(
				pubA.ID.String(), pubB.ID.String(), legacy.ID.String(),
			))
			Expect(visibleIDs(accessibleForC)).ToNot(ContainElement(privA.ID.String()))
		})

		It("ListPublic shows all non-private recipes regardless of owner", func() {
			public := recipeDB.ListPublic()
			Expect(visibleIDs(public)).To(ConsistOf(
				pubA.ID.String(), pubB.ID.String(), legacy.ID.String(),
			))
		})

		It("treats a legacy recipe without a visibility value as public", func() {
			fetched := recipeDB.Get(legacy.ID)
			Expect(fetched).ToNot(BeNil())
			Expect(fetched.ID).To(Equal(legacy.ID))

			public := recipeDB.ListPublic()
			Expect(visibleIDs(public)).To(ContainElement(legacy.ID.String()))

			// a stranger can see it because it is effectively public
			accessible := recipeDB.ListAccessible(ownerC)
			Expect(visibleIDs(accessible)).To(ContainElement(legacy.ID.String()))
		})

		It("IDsAccessible returns only the IDs accessible to the given user", func() {
			result := recipeDB.IDsAccessible(&models.RecipeSearchFilter{}, ownerA)
			Expect(result.Recipes).To(ConsistOf(
				pubA.ID.String(), privA.ID.String(), pubB.ID.String(), legacy.ID.String(),
			))

			strangerResult := recipeDB.IDsAccessible(&models.RecipeSearchFilter{}, ownerC)
			Expect(strangerResult.Recipes).To(ConsistOf(
				pubA.ID.String(), pubB.ID.String(), legacy.ID.String(),
			))
		})

		It("IDsAccessible honors the owner filter combined with visibility", func() {
			// owner filter matches the querying user: all of the owner's recipes
			result := recipeDB.IDsAccessible(&models.RecipeSearchFilter{Owner: ownerA}, ownerA)
			Expect(result.Recipes).To(ConsistOf(
				pubA.ID.String(), privA.ID.String(),
			))

			// owner filter for someone else: only the public/legacy ones
			otherResult := recipeDB.IDsAccessible(&models.RecipeSearchFilter{Owner: ownerB}, ownerC)
			Expect(otherResult.Recipes).To(ConsistOf(
				pubB.ID.String(), legacy.ID.String(),
			))
		})

		It("RandomAccessible only returns recipes accessible to the user", func() {
			accessibleForA := map[string]bool{
				pubA.ID.String():   true,
				privA.ID.String():  true,
				pubB.ID.String():   true,
				legacy.ID.String(): true,
			}
			recipe := recipeDB.RandomAccessible(ownerA)
			Expect(recipe.ID).ToNot(Equal(models.InvalidRecipeID()))
			Expect(accessibleForA[recipe.ID.String()]).To(BeTrue())
		})

		It("RandomAccessible returns an invalid recipe when nothing is accessible", func() {
			// remove everything public/legacy so only other users' private recipes remain
			Expect(recipeDB.Remove(pubA.ID)).To(Succeed())
			Expect(recipeDB.Remove(pubB.ID)).To(Succeed())
			Expect(recipeDB.Remove(legacy.ID)).To(Succeed())

			recipe := recipeDB.RandomAccessible(ownerC)
			Expect(recipe.ID).To(Equal(models.InvalidRecipeID()))
		})
	})

	Context("DeleteRecipesByOwner", func() {
		var (
			coreDB   db.DB
			recipeDB RecipeDB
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
			recipeDB, err = NewRecipeDB(coreDB)
			Expect(err).ToNot(HaveOccurred())

			recipeDB.Clear()

			ownerA = models.AccID(uuid.New())
			ownerB = models.AccID(uuid.New())

			recipeA1 = models.NewRecipe(models.NewRecipeID())
			recipeA1.Name = "delete-by-owner-a1"
			recipeA1.Owner = ownerA
			Expect(recipeDB.Insert(recipeA1)).To(Succeed())

			recipeA2 = models.NewRecipe(models.NewRecipeID())
			recipeA2.Name = "delete-by-owner-a2"
			recipeA2.Owner = ownerA
			Expect(recipeDB.Insert(recipeA2)).To(Succeed())

			recipeB = models.NewRecipe(models.NewRecipeID())
			recipeB.Name = "delete-by-owner-b"
			recipeB.Owner = ownerB
			Expect(recipeDB.Insert(recipeB)).To(Succeed())
		})

		AfterEach(func() {
			recipeDB.Clear()
			_ = coreDB.Close()
		})

		It("deletes all recipes of the owner and keeps other owners' recipes", func() {
			Expect(recipeDB.DeleteRecipesByOwner(ownerA)).To(Succeed())

			Expect(recipeDB.Get(recipeA1.ID).ID).To(Equal(models.InvalidRecipeID()))
			Expect(recipeDB.Get(recipeA2.ID).ID).To(Equal(models.InvalidRecipeID()))
			Expect(recipeDB.Get(recipeB.ID).ID).To(Equal(recipeB.ID))
		})

		It("succeeds without error for an owner without recipes", func() {
			Expect(recipeDB.DeleteRecipesByOwner(models.AccID(uuid.New()))).To(Succeed())

			// nothing changed
			Expect(recipeDB.Get(recipeA1.ID).ID).To(Equal(recipeA1.ID))
			Expect(recipeDB.Get(recipeB.ID).ID).To(Equal(recipeB.ID))
		})
	})
})
