// SPDX-License-Identifier: MIT

package sources

import (
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"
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

	// ExportRecipes exports the given recipes to the account's connected source.
	// Returns the number of exported recipes; read-only sources return
	// models.NotSupportedError.
	ExportRecipes(accountID models.AccID, sourceID string, recipes []*models.Recipe) (int, error)

	// DeleteAllAccountSources removes all source connections of an account and
	// revokes their provider tokens (used for account deletion, GDPR Art. 17)
	DeleteAllAccountSources(accountID models.AccID) error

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
	sources       Sources // registry of per-account source clients (used by sync)
}

// NewAccountSourceService creates a new AccountSourceService
func NewAccountSourceService(
	repository AccountSourceRepository,
	driveClient *DriveClient,
	sources Sources,
) *DefaultAccountSourceService {
	return &DefaultAccountSourceService{
		repository:  repository,
		driveClient: driveClient,
		sources:     sources,
		// encryptionKey and oAuthConfig are optional extras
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
	// Check if Drive is enabled for Google Drive sources
	if sourceType == models.GoogleDriveSource && !IsDriveEnabled() {
		return nil, errors.New("Google Drive integration is disabled. Please enable drive.enabled in the configuration")
	}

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
	// Remove the client from the per-account registry
	if s.sources != nil {
		if sid, err := SourceIDFromString(sourceID); err == nil {
			_ = s.sources.RemoveByAccount(accountID, sid) // best effort
		}
	}
	// Best effort: revoke the provider token and drop the cached connection
	if s.driveClient != nil {
		if err := s.driveClient.DisconnectAccount(accountID); err != nil {
			log.WithError(err).Warn("Could not fully disconnect the Drive account source")
		}
	}
	return nil
}

// ExportRecipes exports the given recipes to the account's connected source
func (s *DefaultAccountSourceService) ExportRecipes(accountID models.AccID, sourceID string, recipes []*models.Recipe) (int, error) {
	if s.driveClient == nil {
		return 0, errors.New("no drive client configured")
	}
	return s.driveClient.ExportRecipesForAccount(accountID, recipes)
}

// DeleteAllAccountSources removes all source connections of an account and
// revokes their provider tokens (account deletion cascade, GDPR Art. 17)
func (s *DefaultAccountSourceService) DeleteAllAccountSources(accountID models.AccID) error {
	accountSources, err := s.repository.GetAccountSources(accountID)
	if err != nil {
		return err
	}
	for _, as := range accountSources {
		if err := s.DeleteAccountSource(accountID, as.SourceID); err != nil {
			log.WithError(err).WithField("sourceID", as.SourceID).Warn("Could not delete account source during cascade")
		}
	}
	return nil
}

// OAuthLoginConfigForAccount returns the OAuth configuration with the minimal
// scope (drive.file for Google Drive) for per-account connections.
func (s *DefaultAccountSourceService) OAuthLoginConfigForAccount() (*oauth2.Config, error) {
	if s.driveClient == nil {
		return nil, errors.New("Google Drive integration is disabled. Please enable drive.enabled in the configuration")
	}
	return s.driveClient.oAuthLoginConfigForAccount()
}

// StartOAuthFlow initiates the OAuth flow for a source.
// It registers a single-use, TTL-capped, account-bound state in auth.States
// and returns the authorize URL using the minimal scope (drive.file for
// Google Drive). The redirect URL is validated against the allowlist to
// prevent open redirects.
func (s *DefaultAccountSourceService) StartOAuthFlow(accountID models.AccID, sourceID string, redirectURL string) (string, error) {
	if redirectURL == "" {
		return "", errors.New("redirect URL is required")
	}
	// Validate the return URL first (open-redirect prevention) — before any
	// provider interaction
	if auth.ValidateReturnURL(redirectURL) == "" {
		return "", errors.New("invalid redirect URL (not on the allowlist)")
	}

	oAuthConfig, err := s.OAuthLoginConfigForAccount()
	if err != nil {
		return "", err
	}

	// Register the state (validated return URL, bound to the account + source)
	state := auth.States.CreateAccountSourceState(redirectURL, false, accountID, sourceID, models.GoogleDriveSource)
	if state == nil {
		return "", errors.New("invalid redirect URL (not on the allowlist)")
	}

	authURL := oAuthConfig.AuthCodeURL(state.StateString, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"))
	return authURL, nil
}

// CompleteOAuthFlow completes the OAuth flow and stores tokens (encrypted)
func (s *DefaultAccountSourceService) CompleteOAuthFlow(accountID models.AccID, sourceID string, code string) error {
	// Get the account source
	accountSource, err := s.repository.GetAccountSource(accountID, sourceID)
	if err != nil {
		return err
	}
	if accountSource == nil {
		return errors.New("account source not found")
	}

	// Use DriveClient to complete OAuth flow — stores the token encrypted
	// in the DriveClient's account-specific storage
	if s.driveClient == nil {
		return errors.New("no drive client configured (drive.enabled=false)")
	}
	err = s.driveClient.ConnectOAuthForAccount(accountID, code)
	if err != nil {
		return err
	}

	// Register the connected client in the per-account source registry so the
	// sync service can resolve it via ClientByAccount
	if s.sources != nil {
		sid, sidErr := SourceIDFromString(sourceID)
		if sidErr != nil {
			return sidErr
		}
		if err := s.sources.AddForAccount(
			NewAccountSourceDescription(sid, accountSource.Name, s.driveClient.Version(), accountID),
			s.driveClient, accountID,
		); err != nil {
			return err
		}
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
