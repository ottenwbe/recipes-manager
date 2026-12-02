// SPDX-License-Identifier: MIT

package models

import (
	"encoding/json"

	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
)

const (
	// NoAmountIngredient is the amount value for ingredients when this field is not used
	NoAmountIngredient = -1.0
	// NotSupportedError informs clients about operations that are not supported by a Recipes provider
	NotSupportedError = "recipe operation not supported"
)

// Ingredients of a recipe
type Ingredients struct {
	// Name of the ingredient
	Name string `json:"name"`
	// Amount needed in a recipe of an ingredient
	Amount float64 `json:"amount"`
	// Unit of the Amount
	Unit string `json:"unit"`
}

// RecipeID is a data type that provides a unique id for each recipe
type RecipeID string

// String converts a RecipeID to string
func (r RecipeID) String() string {
	return string(r)
}

// InvalidRecipeID should not be used for any valid Recipe
func InvalidRecipeID() RecipeID {
	return RecipeID(uuid.Nil.String())
}

// NewRecipeID returns a random recipe id
func NewRecipeID() RecipeID {
	return RecipeID(uuid.New().String())
}

// NewConsistentRecipeID returns a deterministic recipe id based on a given string
func NewConsistentRecipeID(id string) RecipeID {
	return RecipeID(uuid.NewSHA1(uuid.NameSpaceURL, []byte(id)).String())
}

// NewRecipeIDFromString converts a string to a recipe id and returns this recipe id.
// Returns the InvalidRecipeID iff the recipe id cannot be converted
func NewRecipeIDFromString(recipeID string) (result RecipeID) {
	if tmp, err := uuid.Parse(recipeID); err != nil {
		result = InvalidRecipeID()
	} else {
		result = RecipeID(tmp.String())
	}
	return
}

// RecipePicture model
type RecipePicture struct {
	ID      RecipeID `json:"id"`
	Name    string   `json:"name"`
	Picture string   `json:"picture"`
}

// NewInvalidRecipePicture returns an invalid picture
func NewInvalidRecipePicture() *RecipePicture {
	return &RecipePicture{
		ID:      InvalidRecipeID(),
		Name:    "",
		Picture: "",
	}
}

// RecipeList models a list of recipes by ID
type RecipeList struct {
	Recipes []string `json:"recipes"`
}

// RecipeSearchFilter models a search query to filter recipes
type RecipeSearchFilter struct {
	Name        string   `json:"name"`
	Ingredient  []string `json:"ingredients"`
	Description string   `json:"description"`
	Owner       AccID    `json:"owner,omitempty"`
}

// Recipe model
type Recipe struct {
	ID          RecipeID      `json:"id"`
	Name        string        `json:"name"`
	Ingredients []Ingredients `json:"components"`
	Description string        `json:"description"`
	PictureLink []string      `json:"pictureLink"`
	Servings    int8          `json:"servings"`
	Owner       AccID         `json:"owner"`
}

// NewInvalidRecipe returns an empty Recipe object. The ID of the returned Recipe is InvalidRecipeID.
func NewInvalidRecipe() *Recipe {
	return &Recipe{
		ID:   InvalidRecipeID(),
		Name: "No Recipe",
	}
}

// NewRecipe creates a new Recipe with a given id
func NewRecipe(id RecipeID) *Recipe {
	return &Recipe{
		ID:          id,
		Name:        "",
		Ingredients: make([]Ingredients, 0),
		Description: "",
		PictureLink: make([]string, 0),
		Servings:    1,
	}
}

// JSON returns the encoded version of the recipe. If an error occurs, '{}' is returned.
func (r *Recipe) JSON() []byte {
	bytes, err := json.Marshal(r)
	if err != nil {
		log.WithError(err).Error("Could not convert recipe to bytes!")
		return []byte("{}")
	}
	return bytes
}

// String (JSON) representation of the recipe
func (r *Recipe) String() string {
	return string(r.JSON())
}

// ScaleBy a factor (of servings) all ingredients of the recipe
func (r *Recipe) ScaleBy(factor float64) {
	for i := range r.Ingredients {
		if r.Ingredients[i].Amount > 0 {
			r.Ingredients[i].Amount *= factor
		}
	}
}

// ScaleTo a desired number of servings
func (r *Recipe) ScaleTo(servings int8) {
	factor := float64(servings) / float64(r.Servings)
	r.Servings = servings
	r.ScaleBy(factor)
}

// Type identifies the type of the account provider
type Type int64

// KEYCLOAK type
const (
	// KEYCLOAK type
	KEYCLOAK Type = 0
)

// AccID identifies the account uniquely
type AccID uuid.UUID

// MarshalJSON serializes the AccID as a UUID string (instead of a raw byte array)
func (a AccID) MarshalJSON() ([]byte, error) {
	return json.Marshal(uuid.UUID(a).String())
}

// UnmarshalJSON parses a UUID string into the AccID
func (a *AccID) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return err
	}
	*a = AccID(id)
	return nil
}

// Account document that can be stored in the database
type Account struct {
	Name string `json:"name"`
	ID   AccID  `json:"id"`
	Type Type   `json:"type"`
}

// NewAccount is created with a specific name (eMail ID) and type (e.g., KEYCLOAK)
func NewAccount(name string, accountType Type) *Account {
	return &Account{
		Name: name,
		ID:   AccID(uuid.New()),
		Type: accountType,
	}
}
