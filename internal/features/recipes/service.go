// SPDX-License-Identifier: MIT

package recipes

import (
	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/models"
)

// Service is the business-logic layer between the recipes HTTP API and the
// persistence layer. It embeds the account-scoped RecipeDB (so all scoped
// read/mutation methods are promoted) and adds the cross-cutting concerns
// the API needs, such as owner-name population.
type Service struct {
	RecipeDB
	accounts account.AccountRepository
}

// NewService creates the recipes service on top of the shared recipe database.
func NewService(db RecipeDB, accounts account.AccountRepository) *Service {
	return &Service{RecipeDB: db, accounts: accounts}
}

// PopulateOwnerName sets recipe.OwnerName from the accounts repository when
// the recipe has a non-nil owner. It is a no-op in dev mode (nil-UUID owner)
// or when no accounts repository is configured.
func (s *Service) PopulateOwnerName(recipe *models.Recipe) {
	if s.accounts == nil || recipe == nil || recipe.Owner == models.AccID(uuid.Nil) {
		return
	}
	if acc, err := s.accounts.GetAccountByID(recipe.Owner); err == nil && acc != nil {
		recipe.OwnerName = acc.Name
	}
}

// PopulateOwnerNames adds the owner's name to each recipe by looking up the account
func (s *Service) PopulateOwnerNames(recipes []*models.Recipe) {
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
