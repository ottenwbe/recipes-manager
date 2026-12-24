// SPDX-License-Identifier: MIT

package models

import (
	"encoding/json"
	"time"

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

// Visibility represents the access level of a recipe
type Visibility string

const (
	// VisibilityPublic means the recipe is visible to all authenticated users
	VisibilityPublic Visibility = "public"
	// VisibilityPrivate means the recipe is only visible to its owner
	VisibilityPrivate Visibility = "private"
)

// Recipe model
type Recipe struct {
	ID          RecipeID      `json:"id"`
	Name        string        `json:"name"`
	Ingredients []Ingredients `json:"components"`
	Description string        `json:"description"`
	PictureLink []string      `json:"pictureLink"`
	Servings    int8          `json:"servings"`
	Owner       AccID         `json:"owner"`
	OwnerName   string        `json:"ownerName,omitempty"`
	Visibility  Visibility    `json:"visibility,omitempty" bson:"visibility,omitempty"`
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

// UnmarshalJSON implements json.Unmarshaler to ensure Servings defaults to 1
// when not provided or when it's 0 (to prevent division by zero in ScaleTo)
func (r *Recipe) UnmarshalJSON(data []byte) error {
	// Use a type alias to avoid infinite recursion
	type Alias Recipe
	aux := &struct {
		*Alias
	}{
		Alias: (*Alias)(r),
	}

	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}

	// Ensure Servings is at least 1 to prevent division by zero and to satisfy validation
	if r.Servings <= 0 {
		r.Servings = 1
	}

	return nil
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
	// SECURITY: Prevent division by zero if Servings is 0
	if r.Servings == 0 {
		// If current servings is 0, we can't scale. Set to 1 to avoid division by zero.
		// This shouldn't happen if validation is in place, but we handle it defensively.
		r.Servings = 1
	}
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
	Name        string `json:"name" bson:"name"`
	ID          AccID  `json:"id" bson:"id"`
	Type        Type   `json:"type" bson:"type"`
	OIDCIssuer  string `json:"-" bson:"oidcIssuer,omitempty"`
	OIDCSubject string `json:"-" bson:"oidcSubject,omitempty"`
	FirstName   string `json:"firstName,omitempty" bson:"firstName,omitempty"`
	LastName    string `json:"lastName,omitempty" bson:"lastName,omitempty"`
}

// NewAccount is created with a specific name (eMail ID) and type (e.g., KEYCLOAK)
func NewAccount(name string, accountType Type) *Account {
	return &Account{
		Name: name,
		ID:   AccID(uuid.New()),
		Type: accountType,
	}
}

// NewOIDCAccount creates an account bound to a verified OIDC issuer and subject.
func NewOIDCAccount(name, firstName, lastName, issuer, subject string, accountType Type) *Account {
	account := &Account{
		Name:        name,
		ID:          AccID(uuid.New()),
		Type:        accountType,
		FirstName:   firstName,
		LastName:    lastName,
		OIDCIssuer:  issuer,
		OIDCSubject: subject,
	}
	return account
}

// SourceType identifies the type of external source
type SourceType string

const (
	// GoogleDriveSource is a Google Drive source
	GoogleDriveSource SourceType = "google-drive"
	// LocalSource is a local filesystem source (for testing)
	LocalSource SourceType = "local"
)

// SourceSyncStatus represents the synchronization status of a source
type SourceSyncStatus string

const (
	// SyncStatusUnknown means the sync status is not known
	SyncStatusUnknown SourceSyncStatus = "unknown"
	// SyncStatusSynced means the source is up to date
	SyncStatusSynced SourceSyncStatus = "synced"
	// SyncStatusSyncing means a sync is currently in progress
	SyncStatusSyncing SourceSyncStatus = "syncing"
	// SyncStatusError means the last sync failed
	SyncStatusError SourceSyncStatus = "error"
)

// SourceSyncOperation is the kind of the last sync operation on a source
type SourceSyncOperation string

const (
	// SyncOperationImport means the last operation imported recipes from the source
	SyncOperationImport SourceSyncOperation = "import"
	// SyncOperationExport means the last operation exported recipes to the source
	SyncOperationExport SourceSyncOperation = "export"
)

// AccountSource represents a user's connection to an external recipe source
type AccountSource struct {
	// ID is the unique identifier for this account-source mapping
	// (bson key "id" for consistency with the rest of the codebase, not "_id")
	ID AccID `json:"id" bson:"id"`

	// AccountID is the ID of the account that owns this source
	AccountID AccID `json:"accountId" bson:"accountId"`

	// SourceID is the ID of the source configuration
	SourceID string `json:"sourceId" bson:"sourceId"`

	// Type is the type of source (e.g., "google-drive", "dropbox")
	Type SourceType `json:"type" bson:"type"`

	// Name is a user-friendly name for this source connection
	Name string `json:"name" bson:"name"`

	// Config contains source-specific secrets (OAuth access/refresh tokens).
	// NEVER serialized to JSON (json:"-") and NEVER logged. Stored
	// ENCRYPTED at rest (app-level AES-GCM; see Security Considerations) —
	// do NOT follow the existing global-source pattern of a plaintext
	// token-<id>.json file on disk.
	Config map[string]string `json:"-" bson:"config"`

	// ConnectedAt is when the source was first connected
	ConnectedAt time.Time `json:"connectedAt" bson:"connectedAt"`

	// LastSyncedAt is when the source was last synchronized
	LastSyncedAt time.Time `json:"lastSyncedAt" bson:"lastSyncedAt"`

	// SyncStatus is the current synchronization status
	SyncStatus SourceSyncStatus `json:"syncStatus" bson:"syncStatus"`

	// LastSyncOperation is the kind of the last sync operation (import/export);
	// empty when the source was never synced
	LastSyncOperation SourceSyncOperation `json:"lastSyncOperation,omitempty" bson:"lastSyncOperation,omitempty"`

	// Enabled indicates if this source is active
	Enabled bool `json:"enabled" bson:"enabled"`
}
