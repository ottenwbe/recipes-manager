// SPDX-License-Identifier: MIT

package recipes

import (
	"errors"

	"github.com/ottenwbe/recipes-manager/internal/db"
	"github.com/ottenwbe/recipes-manager/models"
)

// ErrNotFoundOrNotOwned is returned by the owner-scoped mutations when no
// recipe matches both the id and the owner, i.e., the recipe does not exist
// or belongs to a different account.
var ErrNotFoundOrNotOwned = errors.New("recipe not found or not owned by the account")

// Recipes is the account-scoped recipe persistence used by the API and the
// sync service. Only the shared database (MongoRecipeStore) implements it; the
// per-account source providers implement sources.SourceRecipes instead, which
// has a deliberately smaller, owner-free contract.
//
// Scoping convention (see AGENTS.md): methods without a postfix operate on
// the account's accessible scope (its own private recipes plus all public
// recipes); methods with the ByOwner postfix operate on owned-only scope.
// Mutations exist only in owned-only form.
type Recipes interface {
	// List returns all recipes accessible to the account: its own private
	// recipes plus all public recipes
	List(owner models.AccID) []*models.Recipe
	// Get returns the recipe with the given ID if it is accessible to the
	// account (owned or public); an invalid recipe otherwise
	Get(id models.RecipeID, owner models.AccID) *models.Recipe
	// IDs returns the IDs of all recipes accessible to the account that
	// match the filter query
	IDs(filterQuery *models.RecipeSearchFilter, owner models.AccID) models.RecipeList
	// Random returns a random recipe accessible to the account, or an
	// invalid recipe if there are none
	Random(owner models.AccID) *models.Recipe
	// Num returns the number of recipes accessible to the account
	Num(owner models.AccID) int64
	// Picture returns the picture with the given name of the recipe if the
	// recipe is accessible to the account, an invalid picture otherwise
	Picture(id models.RecipeID, name string, owner models.AccID) *models.RecipePicture
	// Pictures returns all pictures of the recipe if the recipe is
	// accessible to the account, an empty map otherwise
	Pictures(id models.RecipeID, owner models.AccID) map[string]*models.RecipePicture

	// ListByOwner returns all recipes owned by the given account
	ListByOwner(owner models.AccID) []*models.Recipe
	// GetByOwner returns the recipe with the given ID if it is owned by the
	// account; an invalid recipe otherwise
	GetByOwner(id models.RecipeID, owner models.AccID) *models.Recipe
	// NumByOwner returns the number of recipes owned by the given account
	NumByOwner(owner models.AccID) int64

	// Insert stores a new recipe; ownership is taken from recipe.Owner
	Insert(recipe *models.Recipe) error
	// UpdateByOwner replaces the recipe with the given ID only if it is owned
	// by the account; returns ErrNotFoundOrNotOwned otherwise
	UpdateByOwner(id models.RecipeID, owner models.AccID, recipe *models.Recipe) error
	// AddPicture stores a picture for its recipe only if that recipe is owned
	// by the account; returns ErrNotFoundOrNotOwned otherwise
	AddPicture(pic *models.RecipePicture, owner models.AccID) error
	// RemoveByOwner deletes the recipe with the given ID only if it is owned
	// by the account; returns ErrNotFoundOrNotOwned otherwise
	RemoveByOwner(id models.RecipeID, owner models.AccID) error
	// RemoveAllByOwner deletes all recipes owned by the given account.
	// This is used for cascading deletion when an account is deleted.
	RemoveAllByOwner(owner models.AccID) error
}

// RecipeStore is the interface that all DB implementations have to expose
type RecipeStore interface {
	db.DB
	Recipes
	// Clear drops all persisted recipe data (test/development helper)
	Clear()
}

// Compile-time interface compliance: MongoRecipeStore is the only implementation.
var _ RecipeStore = (*MongoRecipeStore)(nil)
var _ Recipes = (*MongoRecipeStore)(nil)
