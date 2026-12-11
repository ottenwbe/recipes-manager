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

// Recipes interface is an abstraction for the provider of a collection of recipes, i.e., a data-base or a cache
type Recipes interface {
	// List returns all recipes known to this provider
	List() []*models.Recipe
	// ListByOwner returns all recipes owned by the given account
	ListByOwner(owner models.AccID) []*models.Recipe
	// IDs returns the IDs of all recipes matching the filter query
	IDs(filterQuery *models.RecipeSearchFilter) models.RecipeList
	// IDsAccessible returns recipe IDs accessible to the given user (public + user's private recipes)
	IDsAccessible(filterQuery *models.RecipeSearchFilter, owner models.AccID) models.RecipeList
	// Num returns the total number of recipes known to this provider
	Num() int64
	// Get returns the recipe with the given ID, or nil if it does not exist
	Get(id models.RecipeID) *models.Recipe
	// GetByName returns the recipe with the given name, or an error if it does not exist
	GetByName(name string) (*models.Recipe, error)
	// Picture returns the picture with the given name of the recipe, or nil
	Picture(id models.RecipeID, name string) *models.RecipePicture
	// Pictures returns all pictures of the recipe, keyed by name
	Pictures(id models.RecipeID) map[string]*models.RecipePicture
	// Random returns an arbitrary recipe, or nil if there are none
	Random() *models.Recipe
	// Insert stores a new recipe
	Insert(recipe *models.Recipe) error
	// Update replaces the recipe with the given ID
	Update(id models.RecipeID, recipe *models.Recipe) error
	// UpdateByOwner replaces the recipe with the given ID only if it is owned
	// by the account; returns ErrNotFoundOrNotOwned otherwise
	UpdateByOwner(id models.RecipeID, owner models.AccID, recipe *models.Recipe) error
	// AddPicture stores a picture for its recipe
	AddPicture(pic *models.RecipePicture) error
	// Remove deletes the recipe with the given ID
	Remove(id models.RecipeID) error
	// RemoveByOwner deletes the recipe with the given ID only if it is owned
	// by the account; returns ErrNotFoundOrNotOwned otherwise
	RemoveByOwner(id models.RecipeID, owner models.AccID) error
	// RemoveByName deletes the recipe with the given name
	RemoveByName(name string) error
	// DeleteRecipesByOwner deletes all recipes owned by the given account.
	// This is used for cascading deletion when an account is deleted.
	DeleteRecipesByOwner(owner models.AccID) error
}

// RecipeDB is the interface that all DB implementations have to expose
type RecipeDB interface {
	db.DB
	Recipes
	// Clear drops all persisted recipe data (test/development helper)
	Clear()
	// ListAccessible returns all recipes accessible to the given user:
	// - All PUBLIC recipes from all users
	// - All PRIVATE recipes owned by the user
	ListAccessible(owner models.AccID) []*models.Recipe
	// ListPublic returns all PUBLIC recipes (regardless of owner)
	ListPublic() []*models.Recipe
	// RandomAccessible returns a random recipe accessible to the given user
	RandomAccessible(owner models.AccID) *models.Recipe
}
