// SPDX-License-Identifier: MIT

package account

import (
	"errors"
	"strings"
	"sync"

	"github.com/ottenwbe/recipes-manager/models"
)

// Ensure MockAccountRepository implements AccountRepository
var _ AccountRepository = (*MockAccountRepository)(nil)

// MockAccountRepository is an in-memory implementation of AccountRepository for testing
type MockAccountRepository struct {
	mu       sync.RWMutex
	accounts map[string]*models.Account
}

// NewMockAccountRepository creates a new mock account repository
func NewMockAccountRepository() *MockAccountRepository {
	return &MockAccountRepository{
		accounts: make(map[string]*models.Account),
	}
}

// FindAccount finds an account by email address
func (r *MockAccountRepository) FindAccount(email string) (*models.Account, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, acc := range r.accounts {
		if acc.Name == email {
			return acc, nil
		}
	}
	return nil, errors.New("account not found")
}

func (r *MockAccountRepository) FindAccountByIdentity(issuer, subject string) (*models.Account, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	acc, ok := r.accounts[oidcIdentityKey(issuer, subject)]
	if !ok {
		return nil, errors.New("account not found")
	}
	return acc, nil
}

// FindAccountByEmail finds an account by email address (case-insensitive)
func (r *MockAccountRepository) FindAccountByEmail(email string) (*models.Account, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, acc := range r.accounts {
		if strings.EqualFold(acc.Name, email) {
			return acc, nil
		}
	}
	return nil, errors.New("account not found")
}

// NewAccount creates a new account with the given email and type
func (r *MockAccountRepository) NewAccount(email string, accountType models.Type) (*models.Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Check if account already exists
	key := "email:" + email
	if _, exists := r.accounts[key]; exists {
		return nil, errors.New("account already exists")
	}

	acc := models.NewAccount(email, accountType)
	r.accounts[key] = acc
	return acc, nil
}

func (r *MockAccountRepository) NewAccountWithIdentity(email, issuer, subject string, accountType models.Type) (*models.Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if issuer == "" || subject == "" {
		return nil, errors.New("OIDC issuer and subject are required")
	}
	key := oidcIdentityKey(issuer, subject)
	if _, exists := r.accounts[key]; exists {
		return nil, errors.New("account already exists")
	}
	acc := models.NewOIDCAccount(email, "", "", issuer, subject, accountType)
	r.accounts[key] = acc
	return acc, nil
}

// GetAccountByID finds an account by its ID
func (r *MockAccountRepository) GetAccountByID(id models.AccID) (*models.Account, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, acc := range r.accounts {
		if acc.ID == id {
			return acc, nil
		}
	}
	return nil, errors.New("account not found")
}

// DeleteAccountByID deletes an account by its ID
func (r *MockAccountRepository) DeleteAccountByID(id models.AccID) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for key, acc := range r.accounts {
		if acc.ID == id {
			delete(r.accounts, key)
			return nil
		}
	}
	return errors.New("account not found")
}

// DeleteAccountByName deletes an account by email address
func (r *MockAccountRepository) DeleteAccountByName(email string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for key, acc := range r.accounts {
		if acc.Name == email {
			delete(r.accounts, key)
			return nil
		}
	}
	return errors.New("account not found")
}

// UpdateAccount updates an existing account's fields
func (r *MockAccountRepository) UpdateAccount(account *models.Account) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	key := mockAccountKey(account)
	if _, exists := r.accounts[key]; !exists {
		return errors.New("account not found")
	}
	r.accounts[key] = account
	return nil
}

// AddAccount adds an account directly to the repository (for test setup)
func (r *MockAccountRepository) AddAccount(acc *models.Account) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.accounts[mockAccountKey(acc)] = acc
}

func mockAccountKey(acc *models.Account) string {
	if acc.OIDCIssuer != "" && acc.OIDCSubject != "" {
		return oidcIdentityKey(acc.OIDCIssuer, acc.OIDCSubject)
	}
	return "email:" + acc.Name
}

func oidcIdentityKey(issuer, subject string) string {
	return "oidc:" + issuer + "\x00" + subject
}

// Clear removes all accounts from the repository
func (r *MockAccountRepository) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.accounts = make(map[string]*models.Account)
}

// GetAllAccounts returns all accounts (for test verification)
func (r *MockAccountRepository) GetAllAccounts() []*models.Account {
	r.mu.RLock()
	defer r.mu.RUnlock()

	accounts := make([]*models.Account, 0, len(r.accounts))
	for _, acc := range r.accounts {
		accounts = append(accounts, acc)
	}
	return accounts
}
