// SPDX-License-Identifier: MIT

package account

import (
	"github.com/ottenwbe/recipes-manager/models"
)

// AccountRepository defines the interface for account persistence operations.
// This allows for dependency injection and easier testing.
type AccountRepository interface {
	// FindAccount finds an account by email address
	FindAccount(email string) (*models.Account, error)
	// FindAccountByIdentity finds an account by its trusted OIDC issuer and subject.
	FindAccountByIdentity(issuer, subject string) (*models.Account, error)
	// FindAccountByEmail finds an account by email address (case-insensitive)
	FindAccountByEmail(email string) (*models.Account, error)
	// GetAccountByID finds an account by its ID
	GetAccountByID(id models.AccID) (*models.Account, error)
	// NewAccount creates a new account with the given email and type
	NewAccount(email string, accountType models.Type) (*models.Account, error)
	// NewAccountWithIdentity creates an account bound to an OIDC issuer and subject.
	NewAccountWithIdentity(email, issuer, subject string, accountType models.Type) (*models.Account, error)
	// UpdateAccount updates an existing account's fields
	UpdateAccount(account *models.Account) error
	// DeleteAccountByID deletes an account by its ID
	DeleteAccountByID(id models.AccID) error
	// DeleteAccountByName deletes an account by email address
	DeleteAccountByName(email string) error
}
