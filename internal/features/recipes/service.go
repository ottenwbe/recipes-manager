// SPDX-License-Identifier: MIT

package recipes

import (
	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/models"
)

// service is the business-logic layer between the recipes HTTP API
// and the persistence layer. It wraps the account-scoped RecipeStore behind
// explicit methods (no embedding, so handlers cannot reach through to the
// store) and adds the cross-cutting concerns the API needs, such as payload
// validation and owner-name population.
type service struct {
	store    RecipeStore
	accounts account.AccountRepository
}

// newService creates the recipes service on top of the shared recipe database.
func newService(store RecipeStore, accounts account.AccountRepository) *service {
	return &service{store: store, accounts: accounts}
}

// The read/mutation methods below are explicit wrappers around the store so
// that the API only ever talks to the service. They follow the store's
// scoping convention: no postfix = accessible scope, ByOwner = owned-only.

// Num returns the number of recipes accessible to the account.
func (s *service) Num(owner models.AccID) int64 { return s.store.Num(owner) }

// Get returns the recipe if it is accessible to the account, else an invalid recipe.
func (s *service) Get(id models.RecipeID, owner models.AccID) *models.Recipe {
	return s.store.Get(id, owner)
}

// IDs returns the IDs of the recipes accessible to the account matching the filter.
func (s *service) IDs(filter *models.RecipeSearchFilter, owner models.AccID) models.RecipeList {
	return s.store.IDs(filter, owner)
}

// Random returns a random recipe accessible to the account.
func (s *service) Random(owner models.AccID) *models.Recipe { return s.store.Random(owner) }

// Picture returns the named picture of an accessible recipe, else an invalid picture.
func (s *service) Picture(id models.RecipeID, name string, owner models.AccID) *models.RecipePicture {
	return s.store.Picture(id, name, owner)
}

// Pictures returns all pictures of an accessible recipe.
func (s *service) Pictures(id models.RecipeID, owner models.AccID) map[string]*models.RecipePicture {
	return s.store.Pictures(id, owner)
}

// ListByOwner returns all recipes owned by the account.
func (s *service) ListByOwner(owner models.AccID) []*models.Recipe {
	return s.store.ListByOwner(owner)
}

// RemoveByOwner deletes the recipe if owned by the account; ErrNotFoundOrNotOwned otherwise.
func (s *service) RemoveByOwner(id models.RecipeID, owner models.AccID) error {
	return s.store.RemoveByOwner(id, owner)
}

// validateRecipe validates a client-provided recipe payload against the
// security constants. On failure it returns the error body for the 400
// response; nil means the payload is valid.
// Callers must normalize Visibility (empty -> public) before calling, so that
// only explicit values are checked here.
// Note: UnmarshalJSON ensures Servings defaults to 1 if not provided or 0.
func (s *service) validateRecipe(recipe *models.Recipe) server.H {
	if recipe.Name == "" {
		return server.H{"error": "recipe name is required"}
	}
	if len(recipe.Name) > MaxRecipeNameLength {
		return server.H{"error": "recipe name too long", "max_length": MaxRecipeNameLength}
	}
	if len(recipe.Description) > MaxRecipeDescLength {
		return server.H{"error": "recipe description too long", "max_length": MaxRecipeDescLength}
	}
	if recipe.Servings < 1 || recipe.Servings > 100 {
		return server.H{"error": "servings must be between 1 and 100"}
	}
	if recipe.Visibility != models.VisibilityPublic && recipe.Visibility != models.VisibilityPrivate {
		return server.H{"error": "invalid visibility value"}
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
	if recipe.Visibility == "" { // empty means public (legacy clients)
		recipe.Visibility = models.VisibilityPublic
	}
	if body := s.validateRecipe(recipe); body != nil {
		return &validationError{body}
	}
	recipe.ID = models.NewRecipeID() // backend assigns the ID, ignoring any client-provided one
	recipe.Owner = acc.ID
	recipe.OwnerName = acc.Name
	return s.store.Insert(recipe)
}

// Update validates the payload and atomically replaces the recipe with the
// given ID if it is owned by acc. The ID is authoritative and the owner cannot
// be changed via update. Returns ErrNotFoundOrNotOwned when the recipe is
// missing or foreign (uniform 404, anti-enumeration), a *validationError for
// a 400, or the store error otherwise.
func (s *service) Update(acc *models.Account, id models.RecipeID, recipe *models.Recipe) error {
	existing := s.store.GetByOwner(id, acc.ID)
	if existing.ID == models.InvalidRecipeID() {
		return ErrNotFoundOrNotOwned
	}
	if recipe.Visibility == "" { // empty means public (legacy clients)
		recipe.Visibility = models.VisibilityPublic
	}
	if body := s.validateRecipe(recipe); body != nil {
		return &validationError{body}
	}
	recipe.ID = id
	recipe.Owner = existing.Owner
	return s.store.UpdateByOwner(id, acc.ID, recipe)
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
