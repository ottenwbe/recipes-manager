// SPDX-License-Identifier: MIT

package models

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func validRecipeForValidation() *Recipe {
	return &Recipe{
		ID:          NewRecipeID(),
		Name:        "Test Recipe",
		Description: "Test Description",
		Servings:    4,
		Visibility:  VisibilityPublic,
		Ingredients: []Ingredients{{Name: "flour", Amount: 100, Unit: "g"}},
	}
}

var _ = Describe("Recipe validation", func() {
	It("accepts a valid recipe", func() {
		Expect(ValidateRecipe(validRecipeForValidation())).To(Succeed())
	})

	It("accepts empty visibility (normalized to public on write)", func() {
		recipe := validRecipeForValidation()
		recipe.Visibility = ""
		Expect(ValidateRecipe(recipe)).To(Succeed())
	})

	It("rejects an empty name", func() {
		recipe := validRecipeForValidation()
		recipe.Name = ""
		Expect(ValidateRecipe(recipe)).To(MatchError("recipe name is required"))
	})

	It("rejects a name that is too long", func() {
		recipe := validRecipeForValidation()
		recipe.Name = strings.Repeat("a", MaxRecipeNameLength+1)
		Expect(ValidateRecipe(recipe)).To(MatchError(ContainSubstring("recipe name too long")))
	})

	It("rejects a description that is too long", func() {
		recipe := validRecipeForValidation()
		recipe.Description = strings.Repeat("a", MaxRecipeDescLength+1)
		Expect(ValidateRecipe(recipe)).To(MatchError(ContainSubstring("recipe description too long")))
	})

	It("rejects servings outside 1-100", func() {
		recipe := validRecipeForValidation()
		recipe.Servings = MinServings - 1
		Expect(ValidateRecipe(recipe)).To(MatchError("servings must be between 1 and 100"))
		recipe.Servings = MaxServings + 1
		Expect(ValidateRecipe(recipe)).To(MatchError("servings must be between 1 and 100"))
	})

	It("rejects an invalid visibility value", func() {
		recipe := validRecipeForValidation()
		recipe.Visibility = "bogus"
		Expect(ValidateRecipe(recipe)).To(MatchError("invalid visibility value"))
	})

	It("rejects too many ingredients", func() {
		recipe := validRecipeForValidation()
		recipe.Ingredients = make([]Ingredients, MaxIngredientsPerRecipe+1)
		Expect(ValidateRecipe(recipe)).To(MatchError(ContainSubstring("too many ingredients")))
	})

	It("rejects an ingredient name or unit that is too long", func() {
		recipe := validRecipeForValidation()
		recipe.Ingredients[0].Name = strings.Repeat("a", MaxIngredientNameLength+1)
		Expect(ValidateRecipe(recipe)).To(MatchError(ContainSubstring("ingredient name too long")))
		recipe = validRecipeForValidation()
		recipe.Ingredients[0].Unit = strings.Repeat("a", MaxIngredientUnitLength+1)
		Expect(ValidateRecipe(recipe)).To(MatchError(ContainSubstring("ingredient unit too long")))
	})

	It("rejects a negative ingredient amount", func() {
		recipe := validRecipeForValidation()
		recipe.Ingredients[0].Amount = -1
		Expect(ValidateRecipe(recipe)).To(MatchError("ingredient amount must not be negative"))
	})
})

var _ = Describe("RecipePicture validation", func() {
	It("accepts a valid picture", func() {
		Expect(ValidateRecipePicture(&RecipePicture{ID: NewRecipeID(), Name: "pic", Picture: "base64"})).To(Succeed())
	})

	It("rejects a name that is too long", func() {
		pic := &RecipePicture{ID: NewRecipeID(), Name: strings.Repeat("a", MaxPictureNameLength+1)}
		Expect(ValidateRecipePicture(pic)).To(MatchError(ContainSubstring("picture name too long")))
	})
})
