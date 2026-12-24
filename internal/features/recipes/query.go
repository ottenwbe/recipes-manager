// SPDX-License-Identifier: MIT

package recipes

import (
	"fmt"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/models"
)

const (
	// SERVINGS keyword used as part of the url
	SERVINGS = "servings"
	// RECIPE keyword used as part of the url
	RECIPE = "recipe"
	// NAME keyword used as part of the url
	NAME = "name"
	// INGREDIENT keyword used as part of the url
	INGREDIENT = "ingredient"
	// DESCRIPTION keyword used as part of the url
	DESCRIPTION = "description"
	// OWNER keyword used as part of the url
	OWNER = "owner"
)

// Security Constants for input validation.
// The recipe payload limits (MaxRecipeNameLength, MaxRecipeDescLength,
// MaxPictureNameLength, ingredient limits) live in models/validation.go so
// the API and the sync/import path share them; only the HTTP-layer query
// limit is defined here.
const (
	MaxSearchQueryLength = 200
)

// extractServings parses the optional "servings" query parameter. It returns
// -1 (do not scale) when the parameter is absent, and an error when it is
// present but not a valid int8 — callers turn that into a 400 response.
func extractServings(query url.Values) (int8, error) {
	if len(query[SERVINGS]) == 0 {
		return -1, nil
	}
	servingsS := query[SERVINGS][0]
	num, err := strconv.ParseInt(servingsS, 10, 8)
	if err != nil {
		return 0, fmt.Errorf("invalid servings value %q", servingsS)
	}
	return int8(num), nil
}

func extractSearchString(query url.Values, param string) string {
	var result = ""

	if len(query[param]) > 0 {
		result = query[param][0]
	}

	return result
}

func extractIngredientSearchArray(query url.Values) []string {
	return query[INGREDIENT]
}

func extractSearchFilter(query url.Values) (*models.RecipeSearchFilter, error) {
	owner, err := extractOwner(query)
	if err != nil {
		return nil, err
	}
	filter := &models.RecipeSearchFilter{
		Ingredient:  extractIngredientSearchArray(query),
		Name:        extractSearchString(query, NAME),
		Description: extractSearchString(query, DESCRIPTION),
		Owner:       owner,
	}
	if len(filter.Name) > MaxSearchQueryLength || len(filter.Description) > MaxSearchQueryLength {
		return nil, fmt.Errorf("search query too long (max %d characters)", MaxSearchQueryLength)
	}
	for _, ingredient := range filter.Ingredient {
		if len(ingredient) > MaxSearchQueryLength {
			return nil, fmt.Errorf("ingredient search too long (max %d characters)", MaxSearchQueryLength)
		}
	}
	return filter, nil
}

// extractOwner parses the optional "owner" query parameter. It returns the
// nil UUID when the parameter is absent, and an error when it is present but
// not a valid UUID — callers turn that into a 400 response.
func extractOwner(query url.Values) (models.AccID, error) {
	owner := extractSearchString(query, OWNER)
	if owner == "" {
		return models.AccID(uuid.Nil), nil
	}
	id, err := uuid.Parse(owner)
	if err != nil {
		return models.AccID(uuid.Nil), fmt.Errorf("invalid owner value %q", owner)
	}
	return models.AccID(id), nil
}
