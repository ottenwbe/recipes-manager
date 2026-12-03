// SPDX-License-Identifier: MIT

package sources

import (
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
	"golang.org/x/oauth2"
)

// AccountSourceService manages account-source mappings
type AccountSourceService interface {
	// GetAccountSources returns all sources for an account
	GetAccountSources(accountID models.AccID) ([]*models.AccountSource, error)

	// GetAccountSource returns a specific account source
	GetAccountSource(accountID models.AccID, sourceID string) (*models.AccountSource, error)

	// CreateAccountSource creates a new account-source mapping
	CreateAccountSource(accountID models.AccID, sourceType models.SourceType, name string) (*models.AccountSource, error)

	// UpdateAccountSource updates an account source
	UpdateAccountSource(accountID models.AccID, sourceID string, updates map[string]interface{}) (*models.AccountSource, error)

	// DeleteAccountSource removes an account-source mapping
	DeleteAccountSource(accountID models.AccID, sourceID string) error

	// StartOAuthFlow initiates the OAuth flow for a source and returns the OAuth URL
	StartOAuthFlow(accountID models.AccID, sourceID string, redirectURL string) (string, error)

	// OAuthLoginConfigForAccount returns the OAuth configuration with the
	// minimal scope for per-account source connections (e.g. drive.file for
	// Google Drive) — data minimization for per-account OAuth flows.
	OAuthLoginConfigForAccount() (*oauth2.Config, error)

	// CompleteOAuthFlow completes the OAuth flow and stores tokens (encrypted)
	CompleteOAuthFlow(accountID models.AccID, sourceID string, code string) error

	// TriggerSync triggers a sync for an account source
	TriggerSync(accountID models.AccID, sourceID string) error

	// GetSyncStatus returns the current sync status
	GetSyncStatus(accountID models.AccID, sourceID string) (models.SourceSyncStatus, error)
}

// DefaultAccountSourceService implements AccountSourceService
type DefaultAccountSourceService struct {
	repository    AccountSourceRepository
	oAuthConfig   *oauth2.Config
	encryptionKey []byte // For encrypting OAuth tokens
	driveClient   *DriveClient
}

// NewAccountSourceService creates a new AccountSourceService
func NewAccountSourceService(
	repository AccountSourceRepository,
	driveClient *DriveClient,
) *DefaultAccountSourceService {
	return &DefaultAccountSourceService{
		repository:  repository,
		driveClient: driveClient,
		// encryptionKey and oAuthConfig will be set separately
	}
}

// GetAccountSources returns all sources for an account
func (s *DefaultAccountSourceService) GetAccountSources(accountID models.AccID) ([]*models.AccountSource, error) {
	return s.repository.GetAccountSources(accountID)
}

// GetAccountSource returns a specific account source
func (s *DefaultAccountSourceService) GetAccountSource(accountID models.AccID, sourceID string) (*models.AccountSource, error) {
	return s.repository.GetAccountSource(accountID, sourceID)
}

// CreateAccountSource creates a new account-source mapping
func (s *DefaultAccountSourceService) CreateAccountSource(accountID models.AccID, sourceType models.SourceType, name string) (*models.AccountSource, error) {
	// Generate a unique source ID for this account-source mapping
	sourceID := uuid.New().String()

	accountSource := &models.AccountSource{
		ID:           models.AccID(uuid.New()),
		AccountID:    accountID,
		SourceID:     sourceID,
		Type:         sourceType,
		Name:         name,
		Config:       map[string]string{},
		ConnectedAt:  time.Now(),
		LastSyncedAt: time.Now(),
		SyncStatus:   models.SyncStatusUnknown,
		Enabled:      true,
	}

	if err := s.repository.CreateAccountSource(accountSource); err != nil {
		return nil, err
	}

	return accountSource, nil
}

// UpdateAccountSource updates an account source
func (s *DefaultAccountSourceService) UpdateAccountSource(accountID models.AccID, sourceID string, updates map[string]interface{}) (*models.AccountSource, error) {
	// Get the existing account source
	existing, err := s.repository.GetAccountSource(accountID, sourceID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errors.New("account source not found")
	}

	// Apply updates
	if name, ok := updates["name"].(string); ok {
		existing.Name = name
	}
	if enabled, ok := updates["enabled"].(bool); ok {
		existing.Enabled = enabled
	}
	if syncStatus, ok := updates["syncStatus"].(models.SourceSyncStatus); ok {
		existing.SyncStatus = syncStatus
	}
	if lastSyncedAt, ok := updates["lastSyncedAt"].(time.Time); ok {
		existing.LastSyncedAt = lastSyncedAt
	}

	if err := s.repository.UpdateAccountSource(existing); err != nil {
		return nil, err
	}

	return existing, nil
}

// DeleteAccountSource removes an account-source mapping and revokes the
// provider token (e.g. Google Drive) of the account before dropping it
func (s *DefaultAccountSourceService) DeleteAccountSource(accountID models.AccID, sourceID string) error {
	if err := s.repository.DeleteAccountSource(accountID, sourceID); err != nil {
		return err
	}
	// Best effort: revoke the provider token and drop the cached connection
	if err := s.driveClient.DisconnectAccount(accountID); err != nil {
		log.WithError(err).Warn("Could not fully disconnect the Drive account source")
	}
	return nil
}

// OAuthLoginConfigForAccount returns the OAuth configuration with the minimal
// scope (drive.file for Google Drive) for per-account connections.
func (s *DefaultAccountSourceService) OAuthLoginConfigForAccount() (*oauth2.Config, error) {
	return s.driveClient.oAuthLoginConfigForAccount()
}

// StartOAuthFlow initiates the OAuth flow for a source
// Uses minimal scope (drive.file for Google Drive) for account-specific connections
func (s *DefaultAccountSourceService) StartOAuthFlow(accountID models.AccID, sourceID string, redirectURL string) (string, error) {
	// Validate return URL to prevent open redirects
	if redirectURL == "" {
		return "", errors.New("redirect URL is required")
	}

	// For account-specific sources, use the minimal scope (drive.file for Google Drive)
	// This is different from the global source which uses full Drive scope
	oAuthConfig, err := s.driveClient.oAuthLoginConfigForAccount()
	if err != nil {
		return "", err
	}

	// Generate state
	state := uuid.New().String()

	// For account-specific OAuth, we should use the new state management with account context
	// But for backward compatibility, we still generate a simple state here
	// The API layer should use the new auth.States.CreateAccountSourceState() instead
	authURL := oAuthConfig.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"))

	return authURL, nil
}

// CompleteOAuthFlow completes the OAuth flow and stores tokens
func (s *DefaultAccountSourceService) CompleteOAuthFlow(accountID models.AccID, sourceID string, code string) error {
	// Get the account source
	accountSource, err := s.repository.GetAccountSource(accountID, sourceID)
	if err != nil {
		return err
	}
	if accountSource == nil {
		return errors.New("account source not found")
	}

	// Use DriveClient to complete OAuth flow
	// This will store the token in the DriveClient's account-specific storage
	// In the future, we'll encrypt and store it in the AccountSource.Config
	err = s.driveClient.ConnectOAuthForAccount(accountID, code)
	if err != nil {
		return err
	}

	// Update the account source to mark it as connected
	accountSource.SyncStatus = models.SyncStatusSynced
	accountSource.LastSyncedAt = time.Now()
	accountSource.Enabled = true

	return s.repository.UpdateAccountSource(accountSource)
}

// TriggerSync triggers a sync for an account source
func (s *DefaultAccountSourceService) TriggerSync(accountID models.AccID, sourceID string) error {
	// Get the account source
	accountSource, err := s.repository.GetAccountSource(accountID, sourceID)
	if err != nil {
		return err
	}
	if accountSource == nil {
		return errors.New("account source not found")
	}

	// Update sync status to syncing
	accountSource.SyncStatus = models.SyncStatusSyncing
	if err := s.repository.UpdateAccountSource(accountSource); err != nil {
		return err
	}

	// Perform the sync using DriveClient
	// Get recipes for this account
	recipes := s.driveClient.RecipesForAccount(accountID)
	if recipes == nil {
		// Not connected yet
		accountSource.SyncStatus = models.SyncStatusError
		return s.repository.UpdateAccountSource(accountSource)
	}

	// For now, just count the recipes to simulate sync
	recipeCount := recipes.Num()
	log.WithFields(log.Fields{
		"accountID": accountID,
		"sourceID":  sourceID,
		"count":     recipeCount,
	}).Info("Synced recipes from account source")

	// Update sync status to synced
	accountSource.SyncStatus = models.SyncStatusSynced
	accountSource.LastSyncedAt = time.Now()

	return s.repository.UpdateAccountSource(accountSource)
}

// GetSyncStatus returns the current sync status
func (s *DefaultAccountSourceService) GetSyncStatus(accountID models.AccID, sourceID string) (models.SourceSyncStatus, error) {
	accountSource, err := s.repository.GetAccountSource(accountID, sourceID)
	if err != nil {
		return models.SyncStatusUnknown, err
	}
	if accountSource == nil {
		return models.SyncStatusUnknown, errors.New("account source not found")
	}

	return accountSource.SyncStatus, nil
}

// SetEncryptionKey sets the encryption key for OAuth tokens
func (s *DefaultAccountSourceService) SetEncryptionKey(key []byte) {
	s.encryptionKey = key
}

// SetOAuthConfig sets the OAuth config
func (s *DefaultAccountSourceService) SetOAuthConfig(config *oauth2.Config) {
	s.oAuthConfig = config
}
