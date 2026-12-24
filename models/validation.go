// SPDX-License-Identifier: MIT

package models

import (
	"errors"
	"fmt"
)

// Payload limits shared by the recipes API and the sync/import path, so both
// write paths enforce the same invariants. Query-string limits are HTTP-layer
// concerns and stay in the recipes API package.
const (
	MaxRecipeNameLength     = 200
	MaxRecipeDescLength     = 5000
	MaxPictureNameLength    = 255
	MaxIngredientsPerRecipe = 100
	MaxIngredientNameLength = 100
	MaxIngredientUnitLength = 20
	// MinServings/MaxServings bound the recipe's servings value
	MinServings = 1
	MaxServings = 100
)

// ValidateRecipe checks the recipe invariants. An empty Visibility counts as
// public (callers normalize it to VisibilityPublic on write). The returned
// error is descriptive and safe to show to clients.
// Note: UnmarshalJSON ensures Servings defaults to 1 if not provided or 0.
func ValidateRecipe(r *Recipe) error {
	if r.Name == "" {
		return errors.New("recipe name is required")
	}
	if len(r.Name) > MaxRecipeNameLength {
		return fmt.Errorf("recipe name too long (max %d characters)", MaxRecipeNameLength)
	}
	if len(r.Description) > MaxRecipeDescLength {
		return fmt.Errorf("recipe description too long (max %d characters)", MaxRecipeDescLength)
	}
	if r.Servings < MinServings || r.Servings > MaxServings {
		return fmt.Errorf("servings must be between %d and %d", MinServings, MaxServings)
	}
	if r.Visibility != "" && r.Visibility != VisibilityPublic && r.Visibility != VisibilityPrivate {
		return errors.New("invalid visibility value")
	}
	if len(r.Ingredients) > MaxIngredientsPerRecipe {
		return fmt.Errorf("too many ingredients (max %d)", MaxIngredientsPerRecipe)
	}
	for _, ingredient := range r.Ingredients {
		if len(ingredient.Name) > MaxIngredientNameLength {
			return fmt.Errorf("ingredient name too long (max %d characters)", MaxIngredientNameLength)
		}
		if len(ingredient.Unit) > MaxIngredientUnitLength {
			return fmt.Errorf("ingredient unit too long (max %d characters)", MaxIngredientUnitLength)
		}
		if ingredient.Amount < 0 {
			return errors.New("ingredient amount must not be negative")
		}
	}
	return nil
}

// ValidateRecipePicture checks the picture invariants.
func ValidateRecipePicture(p *RecipePicture) error {
	if len(p.Name) > MaxPictureNameLength {
		return fmt.Errorf("picture name too long (max %d characters)", MaxPictureNameLength)
	}
	return nil
}
