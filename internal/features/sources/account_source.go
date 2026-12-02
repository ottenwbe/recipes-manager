// SPDX-License-Identifier: MIT

package sources

import (
	"github.com/ottenwbe/recipes-manager/models"
)

// AccountSourceRepository is the interface for account source persistence
type AccountSourceRepository interface {
	// GetAccountSources returns all sources for an account
	GetAccountSources(accountID models.AccID) ([]*models.AccountSource, error)
	
	// GetAccountSource returns a specific account source
	GetAccountSource(accountID models.AccID, sourceID string) (*models.AccountSource, error)
	
	// CreateAccountSource creates a new account-source mapping
	CreateAccountSource(accountSource *models.AccountSource) error
	
	// UpdateAccountSource updates an account source
	UpdateAccountSource(accountSource *models.AccountSource) error
	
	// DeleteAccountSource removes an account-source mapping
	DeleteAccountSource(accountID models.AccID, sourceID string) error
	
	// GetAccountSourceByID returns an account source by its ID
	GetAccountSourceByID(id models.AccID) (*models.AccountSource, error)
}
