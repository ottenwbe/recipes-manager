/*
 * MIT License - see LICENSE file for details
 */

package recipes

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"

	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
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

// Security Constants for input validation
const (
	MaxRecipeNameLength  = 200
	MaxRecipeDescLength  = 5000
	MaxSearchQueryLength = 200
	MaxPictureNameLength = 255
)

// API for recipes
type API struct {
	handler  server.Handler
	recipes  RecipeDB
	accounts account.AccountRepository
}

// AddRecipesAPIToHandler constructs an API for recipes
func AddRecipesAPIToHandler(handler server.Handler, recipesDB RecipeDB, accountRepo account.AccountRepository) error {

	api := &API{
		handler:  handler,
		recipes:  recipesDB,
		accounts: accountRepo,
	}

	api.prepareAPI()

	return nil
}

// prepareAPI registers all api endpoints for recipes
func (rAPI *API) prepareAPI() {
	rAPI.prepareV1API()
}

func (rAPI *API) prepareV1API() {

	if rAPI.handler == nil {
		log.WithField("Component", "Recipes API").Fatal("No handler defined")
		return
	}

	if rAPI.recipes == nil {
		log.WithField("Component", "Recipes API").Fatal("No persistence defined")
		return
	}

	v1 := rAPI.handler.API(1)

	// GET the list of recipes
	v1.GET("/recipes", rAPI.getRecipes)

	// GET the recipes of the authenticated account
	v1.GET("/recipes/me", rAPI.getMyRecipes)

	// POST a new recipe
	v1.POST("/recipes", rAPI.postRecipes)

	// GET a random recipe
	v1.GET("/recipes-random", rAPI.getRandomRecipe)

	// GET the number of recipe
	v1.GET("/recipes-count", rAPI.getNumberOfRecipes)

	// GET a specific recipe
	v1.GET("/recipes/:recipe", rAPI.getRecipe)

	// PUT updates a specific recipe
	v1.PUT("/recipes/:recipe", rAPI.putRecipe)

	// DELETE removes a specific recipe
	v1.DELETE("/recipes/:recipe", rAPI.deleteRecipe)

	// GET a specific recipe's picture
	v1.GET("/recipes/:recipe/pictures/:name", rAPI.getRecipePicture)

	// GET all pictures of a specific recipe
	v1.GET("/recipes/:recipe/pictures", rAPI.getRecipePictures)

}

// getNumberOfRecipes example
// @Summary Get the number of recipes
// @Description The number of recipes is returned that is managed by the service.
// @Tags Recipes
// @Produce json
// @Success 200 {integer} number
// @Router /recipes-count [get]
func (rAPI *API) getNumberOfRecipes(c *server.APICallContext) {
	num := rAPI.recipes.Num()
	log.Debugf("Number of Recipes %v", num)
	c.JSON(http.StatusOK, num)
}

// getRecipePicture example
// @Summary Get a picture of a recipe
// @Tags Recipes
// @Description A specific picture of a specific recipe is returned
// @Param recipe path string true "models.Recipe ID"
// @Param name path string true "Name of Picture"
// @Produce json
// @Success 200 {object} models.RecipePicture
// @Router /recipes/{recipe}/pictures/{name} [get]
func (rAPI *API) getRecipePicture(c *server.APICallContext) {
	recipeID := models.NewRecipeIDFromString(c.Param(RECIPE))
	name := c.Param(NAME)

	// SECURITY: Check visibility/ownership before returning picture
	// Get the recipe to check visibility
	recipe := rAPI.recipes.Get(recipeID)
	if recipe.ID == models.InvalidRecipeID() {
		// SECURITY: Use generic error to prevent resource enumeration
		log.WithFields(log.Fields{
			"recipe_id":    recipeID,
			"picture_name": name,
		}).Debug("Recipe not found")
		c.JSON(http.StatusNotFound, server.H{"error": "resource not found"})
		return
	}

	// Check if user is authenticated and has access
	acc, err := currentAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}

	// Check visibility - user can only see public recipes or their own private recipes
	if recipe.Visibility == models.VisibilityPrivate && (acc == nil || recipe.Owner != acc.ID) {
		c.JSON(http.StatusForbidden, server.H{"error": "resource not found"})
		return
	}

	picture := rAPI.recipes.Picture(recipeID, name)
	if picture.ID == models.InvalidRecipeID() {
		// SECURITY: Use generic error to prevent resource enumeration
		log.WithFields(log.Fields{
			"recipe_id":    recipeID,
			"picture_name": name,
		}).Debug("Picture not found")
		c.JSON(http.StatusNotFound, server.H{"error": "resource not found"})
	} else {
		c.JSON(http.StatusOK, picture)
	}
}

// getRandomRecipe example
// @Summary Get a Random models.Recipe
// @Description A random recipe is returned. Requires authentication (Phase 1). Returns only accessible recipes (public + user's private) for Phase 2.
// @Tags Recipes
// @Param servings query int false "Number of Servings"
// @Produce json
// @Success 200 {object} models.Recipe
// @Failure 401 {object} map[string]string
// @Router /recipes-random [get]
func (rAPI *API) getRandomRecipe(c *server.APICallContext) {
	// Phase 1: Require authentication for all recipe read operations
	acc, err := currentAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}
	if acc == nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}

	query := c.Request.URL.Query()
	servings := extractServings(query)

	// Phase 2: Use RandomAccessible to get only accessible recipes
	recipe := rAPI.recipes.RandomAccessible(acc.ID)

	if recipe.ID == models.InvalidRecipeID() {
		c.JSON(http.StatusNotFound, server.H{"error": "no accessible recipes found"})
		return
	}

	// Populate owner name
	if recipe.Owner != models.AccID(uuid.Nil) && rAPI.accounts != nil {
		if accData, err := rAPI.accounts.GetAccountByID(recipe.Owner); err == nil && accData != nil {
			recipe.OwnerName = accData.Name
		}
	}

	if servings > 0 {
		recipe.ScaleTo(servings)
	}

	c.JSON(http.StatusOK, recipe)
}

// getRecipePictures example
// @Summary Get all pictures of a recipe
// @Description Get all pictures of a recipe
// @Tags Recipes
// @Param recipe path string true "models.Recipe ID"
// @Produce json
// @Success 200 {object} map[string]models.RecipePicture
// @Router /recipes/{recipe}/pictures [get]
func (rAPI *API) getRecipePictures(c *server.APICallContext) {
	recipeID := models.NewRecipeIDFromString(c.Param("recipe"))
	recipe := rAPI.recipes.Get(recipeID)
	if recipe.ID == models.InvalidRecipeID() {
		c.JSON(http.StatusNotFound, server.H{"error": "resource not found", "id": recipeID})
		return
	}

	// SECURITY: Check visibility/ownership before returning pictures
	acc, err := currentAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}

	// Check visibility - user can only see public recipes or their own private recipes
	if recipe.Visibility == models.VisibilityPrivate && (acc == nil || recipe.Owner != acc.ID) {
		c.JSON(http.StatusForbidden, server.H{"error": "resource not found"})
		return
	}

	pictures := rAPI.recipes.Pictures(recipeID)
	c.JSON(http.StatusOK, pictures)
}

// getRecipes example
// @Summary Get Recipes
// @Description A list of ids of recipes is returned. Requires authentication (Phase 1).
// @Tags Recipes
// @Param name query string false "Search for a specific name"
// @Param description query string false "Search for a specific term in a description"
// @Param ingredient query string false "Search for a specific ingredient"
// @Param owner query string false "Filter by owner account id (UUID)"
// @Produce json
// @Success 200 {object} models.RecipeList
// @Failure 401 {object} map[string]string
// @Failure 403 {object} map[string]string
// @Router /recipes [get]
func (rAPI *API) getRecipes(c *server.APICallContext) {
	// Phase 1: Require authentication for all recipe read operations
	acc, err := currentAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}
	if acc == nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}

	query := c.Request.URL.Query()

	searchFilter := extractSearchFilter(query)

	// If owner filter is specified and doesn't match authenticated user, return empty
	// (for Phase 2: users can only see their own private recipes)
	if searchFilter.Owner != models.AccID(uuid.Nil) && searchFilter.Owner != acc.ID {
		// Non-owners cannot filter by other owners
		c.JSON(http.StatusForbidden, server.H{"error": "cannot filter by other user's recipes"})
		return
	}

	debugFilterJSON, _ := json.Marshal(searchFilter)
	log.WithField("json", string(debugFilterJSON)).Debug("Get Recipes")

	// Phase 2: Use IDsAccessible to filter by visibility
	// If no owner filter, return only accessible recipes (public + user's private)
	if searchFilter.Owner == models.AccID(uuid.Nil) {
		c.JSON(http.StatusOK, rAPI.recipes.IDsAccessible(searchFilter, acc.ID))
	} else {
		// If owner filter is set (and matches auth user), return all their recipes
		c.JSON(http.StatusOK, rAPI.recipes.IDs(searchFilter))
	}
}

// getMyRecipes example
// @Summary Get the recipes of the authenticated account
// @Description All recipes owned by the authenticated account are returned. Requires authentication.
// @Tags Recipes
// @Produce json
// @Success 200 {array} models.Recipe
// @Failure 401 {object} map[string]string
// @Router /recipes/me [get]
func (rAPI *API) getMyRecipes(c *server.APICallContext) {
	acc, err := currentAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}
	if acc == nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}

	recipes := rAPI.recipes.ListByOwner(acc.ID)
	// Populate owner names
	rAPI.populateOwnerNames(recipes)
	c.JSON(http.StatusOK, recipes)
}

// getRecipe documentation
// @Summary Get a specific models.Recipe
// @Description A specific recipe is returned. Requires authentication (Phase 1).
// @Tags Recipes
// @Param servings query int false "Number of Servings"
// @Param recipe path string true "models.Recipe ID"
// @Produce json
// @Success 200 {object} models.Recipe
// @Failure 401 {object} map[string]string
// @Failure 403 {object} map[string]string
// @Router /recipes/{recipe} [get]
func (rAPI *API) getRecipe(c *server.APICallContext) {
	// Phase 1: Require authentication for all recipe read operations
	acc, err := currentAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}
	if acc == nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}

	recipeIDS := c.Param(RECIPE)
	recipeID := models.NewRecipeIDFromString(recipeIDS)

	query := c.Request.URL.Query()
	servings := extractServings(query)

	recipe := rAPI.recipes.Get(recipeID)

	if recipe.ID == models.InvalidRecipeID() {
		c.JSON(http.StatusNotFound, server.H{"error": "resource not found", "id": recipeIDS})
		return
	}

	// Phase 2: Check visibility - user can only see public recipes or their own private recipes
	if recipe.Visibility == models.VisibilityPrivate && recipe.Owner != acc.ID {
		c.JSON(http.StatusForbidden, server.H{"error": "recipe is private", "id": recipeIDS})
		return
	}

	// Populate owner name
	if recipe.Owner != models.AccID(uuid.Nil) && rAPI.accounts != nil {
		if accData, err := rAPI.accounts.GetAccountByID(recipe.Owner); err == nil && accData != nil {
			recipe.OwnerName = accData.Name
		}
	}

	if servings > 0 {
		recipe.ScaleTo(servings)
	}

	c.JSON(http.StatusOK, recipe)
}

// putRecipe example
// @Summary Update a specific models.Recipe
// @Description A specific recipe is updated. Only the owner of the recipe may update it.
// @Tags Recipes
// @Param recipe path string true "models.Recipe ID"
// @Param message body models.Recipe true "models.Recipe"
// @Accept json
// @Produce json
// @Success 204
// @Failure 401 {object} map[string]string
// @Failure 403 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Router /recipes/{recipe} [put]
func (rAPI *API) putRecipe(c *server.APICallContext) {

	recipeID := models.NewRecipeIDFromString(c.Param(RECIPE))
	log.WithField("id", recipeID).Debug("Put models.Recipe called")

	// 1. Check if recipe is valid
	existing := rAPI.recipes.Get(recipeID)
	if existing.ID == models.InvalidRecipeID() {
		c.JSON(http.StatusNotFound, server.H{"error": "resource not found", "id": recipeID})
		return
	}

	// 2. Verify ownership
	acc, err := currentAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}
	if acc == nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}
	if existing.Owner != acc.ID {
		c.JSON(http.StatusForbidden, server.H{"error": "you can only edit your own recipes", "id": recipeID})
		return
	}

	// 3. Bind the request body
	var recipe models.Recipe
	if err := c.BindJSON(&recipe); err != nil {
		c.JSON(http.StatusBadRequest, server.H{"error": "invalid json format"})
		return
	}

	// 4. Validate input using security constants
	if len(recipe.Name) > MaxRecipeNameLength {
		c.JSON(http.StatusBadRequest, server.H{"error": "recipe name too long", "max_length": MaxRecipeNameLength})
		return
	}
	if len(recipe.Description) > MaxRecipeDescLength {
		c.JSON(http.StatusBadRequest, server.H{"error": "recipe description too long", "max_length": MaxRecipeDescLength})
		return
	}
	// Servings validation: ensure it's within reasonable bounds (1-100)
	// Note: UnmarshalJSON ensures Servings defaults to 1 if not provided or 0
	if recipe.Servings < 1 || recipe.Servings > 100 {
		c.JSON(http.StatusBadRequest, server.H{"error": "servings must be between 1 and 100"})
		return
	}
	// Validate/normalize visibility: empty means public (legacy clients)
	if recipe.Visibility == "" {
		recipe.Visibility = models.VisibilityPublic
	}
	if recipe.Visibility != models.VisibilityPublic && recipe.Visibility != models.VisibilityPrivate {
		c.JSON(http.StatusBadRequest, server.H{"error": "invalid visibility value", "id": recipeID})
		return
	}

	// 5. Perform the update; the ID and the owner from the URL/existing recipe are authoritative.
	// UpdateByOwner makes the ownership check atomic with the update.
	recipe.ID = recipeID          // Ensure the ID from the URL is used, not from the body
	recipe.Owner = existing.Owner // The owner cannot be changed via update
	if err := rAPI.recipes.UpdateByOwner(recipeID, acc.ID, &recipe); err != nil {
		if errors.Is(err, ErrNotFoundOrNotOwned) {
			c.JSON(http.StatusForbidden, server.H{"error": "you can only edit your own recipes", "id": recipeID})
			return
		}
		c.JSON(http.StatusInternalServerError, server.H{"error": "could not update recipe"})
	} else {
		c.Status(http.StatusNoContent)
	}
}

// postRecipes example
// @Summary Add a new models.Recipe
// @Description Adds a new recipe, the id will automatically be overridden by the backend and the owner is set to the authenticated account. Requires authentication.
// @Tags Recipes
// @Param message body models.Recipe true "models.Recipe"
// @Accept json
// @Produce json
// @Success 201 {object} models.Recipe
// @Failure 401 {object} map[string]string
// @Router /recipes [post]
func (rAPI *API) postRecipes(c *server.APICallContext) {
	acc, err := currentAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}

	var recipe models.Recipe
	if err := c.BindJSON(&recipe); err != nil {
		c.JSON(http.StatusBadRequest, server.H{"error": "invalid json format"})
		return
	}

	// SECURITY: Enforce input validation using security constants
	if len(recipe.Name) > MaxRecipeNameLength {
		c.JSON(http.StatusBadRequest, server.H{"error": "recipe name too long", "max_length": MaxRecipeNameLength})
		return
	}
	if len(recipe.Description) > MaxRecipeDescLength {
		c.JSON(http.StatusBadRequest, server.H{"error": "recipe description too long", "max_length": MaxRecipeDescLength})
		return
	}
	// Servings validation: ensure it's within reasonable bounds (1-100)
	// Note: UnmarshalJSON ensures Servings defaults to 1 if not provided or 0
	if recipe.Servings < 1 || recipe.Servings > 100 {
		c.JSON(http.StatusBadRequest, server.H{"error": "servings must be between 1 and 100"})
		return
	}

	recipe.ID = models.NewRecipeID() // Assign a new ID, ignoring any client-provided ID
	// Set owner if authenticated; otherwise leave as empty UUID for unauthenticated writes (dev mode)
	if acc != nil {
		recipe.Owner = acc.ID
		recipe.OwnerName = acc.Name
	}
	// Set default visibility to public if not specified
	if recipe.Visibility == "" {
		recipe.Visibility = models.VisibilityPublic
	}
	if err := rAPI.recipes.Insert(&recipe); err != nil {
		c.JSON(http.StatusInternalServerError, server.H{"error": "could not persist recipe"})
	} else {
		c.JSON(http.StatusCreated, recipe)
	}
}

// deleteRecipe example
// @Summary Delete a models.Recipe
// @Description Deletes a recipe by id. Only the owner of the recipe may delete it.
// @Tags Recipes
// @Param recipe path string true "models.Recipe ID"
// @Produce json
// @Success 204
// @Failure 401 {object} map[string]string
// @Failure 403 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Router /recipes/{recipe} [delete]
func (rAPI *API) deleteRecipe(c *server.APICallContext) {
	recipeID := models.NewRecipeIDFromString(c.Param(RECIPE))

	existing := rAPI.recipes.Get(recipeID)
	if existing.ID == models.InvalidRecipeID() {
		c.JSON(http.StatusNotFound, server.H{"error": "resource not found", "id": recipeID})
		return
	}

	acc, err := currentAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}
	if acc == nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return
	}
	if existing.Owner != acc.ID {
		c.JSON(http.StatusForbidden, server.H{"error": "you can only delete your own recipes", "id": recipeID})
		return
	}

	// RemoveByOwner makes the ownership check atomic with the delete
	if err := rAPI.recipes.RemoveByOwner(recipeID, acc.ID); err != nil {
		if errors.Is(err, ErrNotFoundOrNotOwned) {
			c.JSON(http.StatusForbidden, server.H{"error": "you can only delete your own recipes", "id": recipeID})
			return
		}
		log.WithError(err).Error("Could not Delete models.Recipe")
		c.JSON(http.StatusInternalServerError, server.H{"error": "could not delete recipe", "id": recipeID})
	} else {
		c.Status(http.StatusNoContent) // 204 is more idiomatic for a successful DELETE with no body
	}
}

// currentAccount returns the account of the authenticated user from the gin
// context (set by the auth middleware under account.AccountContextKey).
// When keycloak authentication is disabled, operations require the explicit
// security.allowUnauthenticatedWrites development setting, which allows the
// API to be exercised without an authenticated account.
//
// In that development mode we return a placeholder account whose ID is the
// nil UUID. This keeps acc non-nil so handlers can safely use acc.ID (e.g. for
// visibility filtering and ownership checks) without special-casing nil;
// recipes created in dev mode are owned by the nil UUID.
func currentAccount(c *server.APICallContext) (*models.Account, error) {
	if !config.Config.GetBool(auth.KeycloakEnabledCfg) {
		if !config.Config.GetBool(auth.AllowUnauthenticatedWritesCfg) {
			return nil, errors.New("authentication required")
		}
		return &models.Account{}, nil
	}
	value, exists := c.Get(account.AccountContextKey)
	if !exists {
		return nil, errors.New("authentication required")
	}
	acc, ok := value.(*models.Account)
	if !ok || acc == nil {
		return nil, errors.New("authentication required")
	}
	return acc, nil
}

func extractServings(query url.Values) int8 {
	var servings int64 = -1
	if len(query[SERVINGS]) > 0 {
		servingsS := query[SERVINGS][0]
		if num, err := strconv.ParseInt(servingsS, 10, 8); err == nil {
			servings = num
		} else {
			log.WithError(err).Error("Could not convert the amount of servings requested")
		}
	}
	return int8(servings)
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

func extractSearchFilter(query url.Values) *models.RecipeSearchFilter {
	return &models.RecipeSearchFilter{
		Ingredient:  extractIngredientSearchArray(query),
		Name:        extractSearchString(query, NAME),
		Description: extractSearchString(query, DESCRIPTION),
		Owner:       extractOwner(query),
	}
}

func extractOwner(query url.Values) models.AccID {
	owner := extractSearchString(query, OWNER)
	if owner == "" {
		return models.AccID(uuid.Nil)
	}
	id, err := uuid.Parse(owner)
	if err != nil {
		log.WithError(err).Error("Could not parse owner query parameter")
		return models.AccID(uuid.Nil)
	}
	return models.AccID(id)
}

// populateOwnerNames adds the owner's name to each recipe by looking up the account
func (rAPI *API) populateOwnerNames(recipes []*models.Recipe) {
	if rAPI.accounts == nil {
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
		if acc, err := rAPI.accounts.GetAccountByID(ownerID); err == nil && acc != nil {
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
