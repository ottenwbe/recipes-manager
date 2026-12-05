/*
 * MIT License - see LICENSE file for details
 */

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
	List() []*models.Recipe
	ListByOwner(owner models.AccID) []*models.Recipe
	IDs(filterQuery *models.RecipeSearchFilter) models.RecipeList
	// IDsAccessible returns recipe IDs accessible to the given user (public + user's private recipes)
	IDsAccessible(filterQuery *models.RecipeSearchFilter, owner models.AccID) models.RecipeList
	Num() int64
	Get(id models.RecipeID) *models.Recipe
	GetByName(name string) (*models.Recipe, error)
	Picture(id models.RecipeID, name string) *models.RecipePicture
	Pictures(id models.RecipeID) map[string]*models.RecipePicture
	Random() *models.Recipe
	Insert(recipe *models.Recipe) error
	Update(id models.RecipeID, recipe *models.Recipe) error
	UpdateByOwner(id models.RecipeID, owner models.AccID, recipe *models.Recipe) error
	AddPicture(pic *models.RecipePicture) error
	Remove(id models.RecipeID) error
	RemoveByOwner(id models.RecipeID, owner models.AccID) error
	RemoveByName(name string) error
	// DeleteRecipesByOwner deletes all recipes owned by the given account.
	// This is used for cascading deletion when an account is deleted.
	DeleteRecipesByOwner(owner models.AccID) error
}

// RecipeDB is the interface that all DB implementations have to expose
type RecipeDB interface {
	db.DB
	Recipes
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
