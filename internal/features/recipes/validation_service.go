// SPDX-License-Identifier: MIT

package recipes

import (
	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/models"
)

// service is the business-logic layer between the recipes HTTP API
// and the persistence layer. It embeds the account-scoped RecipeStore (so all
// scoped read/mutation methods are promoted) and adds the cross-cutting
// concerns the API needs, such as payload validation and owner-name population.
type service struct {
	RecipeStore
	accounts account.AccountRepository
}

// newService creates the recipes validation service on top of the shared recipe database.
func newService(db RecipeStore, accounts account.AccountRepository) *service {
	return &service{RecipeStore: db, accounts: accounts}
}

// validateRecipe validates a client-provided recipe payload against the
// security constants. On failure it returns the error body for the 400
// response; nil means the payload is valid.
// Note: UnmarshalJSON ensures Servings defaults to 1 if not provided or 0.
func (s *service) validateRecipe(recipe *models.Recipe) server.H {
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

// validationError marks a client-fixable payload problem; body is the exact
// response body for the 400.
type validationError struct {
	body server.H
}

func (e *validationError) Error() string {
	if msg, ok := e.body["error"].(string); ok {
		return msg
	}
	return "invalid recipe payload"
}

// Create validates the payload, stamps identity and ownership (the backend
// assigns the ID; the owner is always the authenticated account — in dev mode
// the nil-UUID placeholder), defaults visibility to public and persists the
// recipe. Returns a *validationError for a 400, or the store error otherwise.
func (s *service) Create(acc *models.Account, recipe *models.Recipe) error {
	if body := s.validateRecipe(recipe); body != nil {
		return &validationError{body}
	}
	recipe.ID = models.NewRecipeID() // backend assigns the ID, ignoring any client-provided one
	recipe.Owner = acc.ID
	recipe.OwnerName = acc.Name
	if recipe.Visibility == "" { // empty means public (legacy clients)
		recipe.Visibility = models.VisibilityPublic
	}
	return s.Insert(recipe)
}

// Update validates the payload and atomically replaces the recipe with the
// given ID if it is owned by acc. The ID is authoritative and the owner cannot
// be changed via update. Returns ErrNotFoundOrNotOwned when the recipe is
// missing or foreign (uniform 404, anti-enumeration), a *validationError for
// a 400, or the store error otherwise.
func (s *service) Update(acc *models.Account, id models.RecipeID, recipe *models.Recipe) error {
	existing := s.GetByOwner(id, acc.ID)
	if existing.ID == models.InvalidRecipeID() {
		return ErrNotFoundOrNotOwned
	}
	if body := s.validateRecipe(recipe); body != nil {
		return &validationError{body}
	}
	if recipe.Visibility == "" { // empty means public (legacy clients)
		recipe.Visibility = models.VisibilityPublic
	}
	if recipe.Visibility != models.VisibilityPublic && recipe.Visibility != models.VisibilityPrivate {
		return &validationError{server.H{"error": "invalid visibility value", "id": id}}
	}
	recipe.ID = id
	recipe.Owner = existing.Owner
	return s.UpdateByOwner(id, acc.ID, recipe)
}

// scaleToServings scales the recipe to the requested servings; a non-positive
// servings value leaves the recipe unchanged.
func (s *service) scaleToServings(recipe *models.Recipe, servings int8) {
	if servings > 0 {
		recipe.ScaleTo(servings)
	}
}

// populateOwnerName sets recipe.OwnerName from the accounts repository when
// the recipe has a non-nil owner. It is a no-op in dev mode (nil-UUID owner)
// or when no accounts repository is configured.
func (s *service) populateOwnerName(recipe *models.Recipe) {
	if s.accounts == nil || recipe == nil || recipe.Owner == models.AccID(uuid.Nil) {
		return
	}
	if acc, err := s.accounts.GetAccountByID(recipe.Owner); err == nil && acc != nil {
		recipe.OwnerName = acc.Name
	}
}

// populateOwnerNames adds the owner's name to each recipe by looking up the account
func (s *service) populateOwnerNames(recipes []*models.Recipe) {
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
