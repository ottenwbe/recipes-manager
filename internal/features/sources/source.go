/*
 * MIT License  - see LICENSE file for details
 */

package sources

import (
	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
	"github.com/ottenwbe/recipes-manager/models"
)

// SourceID represents a unique id of a sourceClient
type SourceID uuid.UUID

// SourceIDFromString represents a unique id of a sourceClient
func SourceIDFromString(s string) (SourceID, error) {
	u, err := uuid.Parse(s)
	return SourceID(u), err
}

// String representation of a sourceClient's id
func (s SourceID) String() string {
	return uuid.UUID(s).String()
}

// SourceClient interface — per-account connections only (the old global
// source flow was removed; every source connection belongs to an account)
type SourceClient interface {
	ConnectOAuthForAccount(accountID models.AccID, code string) error
	ConnectedForAccount(accountID models.AccID) bool
	RecipesForAccount(accountID models.AccID) recipes.Recipes
	DisconnectAccount(accountID models.AccID) error
	// RefreshForAccount refreshes the account's OAuth token if expired
	// (best effort; returns an error if the account has no connection)
	RefreshForAccount(accountID models.AccID) error
	// ExportRecipesForAccount exports the given recipes to the account's
	// source. Sources that are read-only (e.g. Google Drive) return
	// models.NotSupportedError. Returns the number of exported recipes.
	ExportRecipesForAccount(accountID models.AccID, recipes []*models.Recipe) (int, error)
}

// SourceDescription describes the sourceClient in detail
type SourceDescription struct {
	ID        SourceID      `json:"id"`
	Name      string        `json:"name"`
	Connected bool          `json:"connected"`
	Version   string        `json:"version"`
	AccountID *models.AccID `json:"accountId,omitempty"`
}

// NewAccountSourceDescription creates a SourceDescription for an account-specific source
func NewAccountSourceDescription(id SourceID, name string, version string, accountID models.AccID) *SourceDescription {
	return &SourceDescription{
		ID:        id,
		Name:      name,
		Connected: true,
		Version:   version,
		AccountID: &accountID,
	}
}

// NewInvalidSourceDescription returns a SourceDescription with all fields set to invalid values
func NewInvalidSourceDescription() *SourceDescription {
	return &SourceDescription{
		ID:        SourceID(uuid.Nil),
		Name:      "invalid",
		Connected: true,
		Version:   "0.0.0",
		AccountID: nil,
	}
}

// Source struct that combines SourceDescriptions with the SourceClient implementation
type Source struct {
	sourceDescription *SourceDescription
	concrete          SourceClient
	accountID         models.AccID
}

// AccountID returns the account ID associated with this source
func (s *Source) AccountID() models.AccID {
	return s.accountID
}

// Sources is the interface for the account-scoped source repository
type Sources interface {
	ListByAccount(accountID models.AccID) (map[SourceID]*SourceDescription, error)
	AddForAccount(sourceMeta *SourceDescription, source SourceClient, accountID models.AccID) error
	RemoveByAccount(accountID models.AccID, id SourceID) error
	DescriptionByAccount(accountID models.AccID, id SourceID) (*SourceDescription, error)
	ClientByAccount(accountID models.AccID, id SourceID) (SourceClient, error)
	GetAccountID(id SourceID) (models.AccID, error)
}
