// SPDX-License-Identifier: MIT

package account

import (
	"errors"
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

	acc, ok := r.accounts[email]
	if !ok {
		return nil, errors.New("account not found")
	}
	return acc, nil
}

// NewAccount creates a new account with the given email and type
func (r *MockAccountRepository) NewAccount(email string, accountType models.Type) (*models.Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Check if account already exists
	if _, exists := r.accounts[email]; exists {
		return nil, errors.New("account already exists")
	}

	acc := models.NewAccount(email, accountType)
	r.accounts[email] = acc
	return acc, nil
}

// DeleteAccountByID deletes an account by its ID
func (r *MockAccountRepository) DeleteAccountByID(id models.AccID) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for email, acc := range r.accounts {
		if acc.ID == id {
			delete(r.accounts, email)
			return nil
		}
	}
	return errors.New("account not found")
}

// DeleteAccountByName deletes an account by email address
func (r *MockAccountRepository) DeleteAccountByName(email string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.accounts[email]; !exists {
		return errors.New("account not found")
	}
	delete(r.accounts, email)
	return nil
}

// AddAccount adds an account directly to the repository (for test setup)
func (r *MockAccountRepository) AddAccount(acc *models.Account) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.accounts[acc.Name] = acc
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
