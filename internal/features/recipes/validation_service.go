// SPDX-License-Identifier: MIT

package recipes

import (
	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/models"
)

// validationService is the business-logic layer between the recipes HTTP API
// and the persistence layer. It embeds the account-scoped RecipeDB (so all
// scoped read/mutation methods are promoted) and adds the cross-cutting
// concerns the API needs, such as payload validation and owner-name population.
type validationService struct {
	RecipeDB
	accounts account.AccountRepository
}

// newValidationService creates the recipes validation service on top of the shared recipe database.
func newValidationService(db RecipeDB, accounts account.AccountRepository) *validationService {
	return &validationService{RecipeDB: db, accounts: accounts}
}

// validateRecipe validates a client-provided recipe payload against the
// security constants. On failure it returns the error body for the 400
// response; nil means the payload is valid.
// Note: UnmarshalJSON ensures Servings defaults to 1 if not provided or 0.
func (s *validationService) validateRecipe(recipe *models.Recipe) server.H {
	if len(recipe.Name) > MaxRecipeNameLength {
		return server.H{"error": "recipe name too long", "max_length": MaxRecipeNameLength}
	}
	if len(recipe.Description) > MaxRecipeDescLength {
		return server.H{"error": "recipe description too long", "max_length": MaxRecipeDescLength}
	}
	if recipe.Servings < 1 || recipe.Servings > 100 {
		return server.H{"error": "servings must be between 1 and 100"}
	}
	return nil
}

// populateOwnerName sets recipe.OwnerName from the accounts repository when
// the recipe has a non-nil owner. It is a no-op in dev mode (nil-UUID owner)
// or when no accounts repository is configured.
func (s *validationService) populateOwnerName(recipe *models.Recipe) {
	if s.accounts == nil || recipe == nil || recipe.Owner == models.AccID(uuid.Nil) {
		return
	}
	if acc, err := s.accounts.GetAccountByID(recipe.Owner); err == nil && acc != nil {
		recipe.OwnerName = acc.Name
	}
}

// populateOwnerNames adds the owner's name to each recipe by looking up the account
func (s *validationService) populateOwnerNames(recipes []*models.Recipe) {
	if s.accounts == nil {
		return
	}

	// Collect unique owner IDs
	ownerIDs := make(map[models.AccID]bool)
	for _, recipe := range recipes {
		if recipe.Owner != models.AccID(uuid.Nil) {
			ownerIDs[recipe.Owner] = true
		}
	}

	// Look up all unique owners
	owners := make(map[models.AccID]*models.Account)
	for ownerID := range ownerIDs {
		if acc, err := s.accounts.GetAccountByID(ownerID); err == nil && acc != nil {
			owners[ownerID] = acc
		}
	}

	// Populate owner names in recipes
	for _, recipe := range recipes {
		if recipe.Owner != models.AccID(uuid.Nil) {
			if acc, ok := owners[recipe.Owner]; ok {
				recipe.OwnerName = acc.Name
			}
		}
	}
}
