// SPDX-License-Identifier: MIT

package sources

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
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

	// EnsureSourceClient makes sure the source client for an account source is
	// registered in the in-memory registry (resolved by SyncService via
	// ClientByAccount). Provider state lost across restarts (e.g. the local
	// source root directory) is re-derived from the persisted account source
	// config. Sync/import handlers call this before delegating to the sync
	// service; export re-derives its client on its own.
	EnsureSourceClient(accountID models.AccID, sourceID string) error

	// GetSyncStatus returns the current sync status
	GetSyncStatus(accountID models.AccID, sourceID string) (models.SourceSyncStatus, error)
}

// DefaultAccountSourceService implements AccountSourceService
type DefaultAccountSourceService struct {
	repository    AccountSourceRepository
	oAuthConfig   *oauth2.Config
	encryptionKey []byte // For encrypting OAuth tokens
	driveClient   *DriveClient
	localClient   *LocalClient
	sources       Sources // registry of per-account source clients (used by sync)
}

// NewAccountSourceService creates a new AccountSourceService
func NewAccountSourceService(
	repository AccountSourceRepository,
	driveClient *DriveClient,
	localClient *LocalClient,
	sources Sources,
) *DefaultAccountSourceService {
	return &DefaultAccountSourceService{
		repository:  repository,
		driveClient: driveClient,
		localClient: localClient,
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
	// Check if the requested source type is enabled
	switch sourceType {
	case models.GoogleDriveSource:
		if !IsDriveEnabled() {
			return nil, errors.New("Google Drive integration is disabled. Please enable drive.enabled in the configuration")
		}
	case models.LocalSource:
		if !IsLocalEnabled() {
			return nil, errors.New("Local source integration is disabled. Please enable local.enabled in the configuration")
		}
	default:
		return nil, errors.New("unsupported source type")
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

	// For local sources, we need to initialize the client with the account
	if sourceType == models.LocalSource {
		if s.localClient == nil {
			return nil, errors.New("local client not initialized. Please ensure local.enabled=true and the service is properly configured")
		}
		// Initialize with the account's default directory:
		// <base-local-dir>/<account-uuid>/ (an empty custom path selects it)
		s.localClient.SetRootDirectory(accountID, "")

		log.WithFields(log.Fields{
			"accountID": accountID,
			"sourceID":  sourceID,
		}).Info("Local source created with default directory")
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
func (s *DefaultAccountSourceService) ExportRecipes(accountID models.AccID, sourceID string, recipesToExport []*models.Recipe) (int, error) {
	// Get the account source to determine the type
	accountSource, err := s.repository.GetAccountSource(accountID, sourceID)
	if err != nil {
		return 0, err
	}
	if accountSource == nil {
		return 0, errors.New("account source not found")
	}

	// Handle different source types
	switch accountSource.Type {
	case models.GoogleDriveSource:
		if s.driveClient == nil {
			return 0, errors.New("no drive client configured")
		}
		return s.driveClient.ExportRecipesForAccount(accountID, recipesToExport)
	case models.LocalSource:
		if s.localClient == nil {
			return 0, errors.New("no local client configured")
		}
		// Re-derive the root from the persisted config when the in-memory
		// client state is missing (e.g. after a service restart)
		if !s.localClient.ConnectedForAccount(accountID) {
			s.localClient.SetRootDirectory(accountID, accountSource.Config["directory"])
		}
		return s.localClient.ExportRecipesForAccount(accountID, recipesToExport)
	default:
		return 0, errors.New("unsupported source type for export")
	}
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
// For Local sources, this sets up the local directory connection instead of OAuth.
func (s *DefaultAccountSourceService) StartOAuthFlow(accountID models.AccID, sourceID string, redirectURL string) (string, error) {
	// Get the account source to determine the type
	accountSource, err := s.repository.GetAccountSource(accountID, sourceID)
	if err != nil {
		return "", err
	}
	if accountSource == nil {
		return "", errors.New("account source not found")
	}

	// Handle LocalSource differently - no OAuth needed
	if accountSource.Type == models.LocalSource {
		if s.localClient == nil {
			return "", errors.New("local source integration is disabled")
		}
		// For local sources, we don't need OAuth - just mark as connected
		// The directory will be configured separately
		return "", nil // No OAuth URL needed for local sources
	}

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

	// Handle LocalSource differently - no OAuth needed, the code contains the directory path
	if accountSource.Type == models.LocalSource {
		if s.localClient == nil {
			return errors.New("local source integration is disabled")
		}
		// For local sources, the "code" parameter contains a directory path
		// relative to the account's base directory (empty selects the default).
		// Store the relative path in the config so the root can be re-derived
		// under the current base directory after a restart.
		customPath := strings.TrimLeft(code, "/")
		s.localClient.SetRootDirectory(accountID, customPath)

		// Register the connected client in the per-account source registry so the
		// sync service can resolve it via ClientByAccount
		if s.sources != nil {
			sid, sidErr := SourceIDFromString(sourceID)
			if sidErr != nil {
				return sidErr
			}
			if err := s.sources.AddForAccount(
				NewAccountSourceDescription(sid, accountSource.Name, "1.0", accountID),
				s.localClient, accountID,
			); err != nil {
				return err
			}
		}

		// Update the account source to mark it as connected
		accountSource.SyncStatus = models.SyncStatusSynced
		accountSource.LastSyncedAt = time.Now()
		accountSource.Enabled = true
		accountSource.Config["directory"] = customPath

		return s.repository.UpdateAccountSource(accountSource)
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

	// Ensure the client is registered in the in-memory registry (best effort:
	// the simulation below resolves clients directly, but the real sync
	// resolves them via the registry)
	if err := s.EnsureSourceClient(accountID, sourceID); err != nil {
		log.WithError(err).Warn("Could not ensure source client for sync")
	}

	// For now, just count the recipes to simulate sync
	// The actual sync will be handled by the syncService.SyncWithCount method
	var accountRecipes recipes.Recipes

	switch accountSource.Type {
	case models.LocalSource:
		if s.localClient != nil {
			accountRecipes = s.localClient.RecipesForAccount(accountID)
		}
	case models.GoogleDriveSource:
		if s.driveClient != nil {
			accountRecipes = s.driveClient.RecipesForAccount(accountID)
		}
	}

	if accountRecipes == nil {
		// Not connected yet
		accountSource.SyncStatus = models.SyncStatusError
		return s.repository.UpdateAccountSource(accountSource)
	}

	recipeCount := accountRecipes.Num()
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

// EnsureSourceClient makes sure the source client for an account source is
// registered in the in-memory registry (SyncService resolves clients via
// ClientByAccount). Provider state lost across restarts — e.g. the local
// source root directory — is re-derived from the persisted account source
// config, so sync/import keep working after a backend restart.
func (s *DefaultAccountSourceService) EnsureSourceClient(accountID models.AccID, sourceID string) error {
	accountSource, err := s.repository.GetAccountSource(accountID, sourceID)
	if err != nil {
		return err
	}
	if accountSource == nil {
		return errors.New("account source not found")
	}

	sid, err := SourceIDFromString(sourceID)
	if err != nil {
		return err
	}

	// Already registered?
	if _, err := s.sources.ClientByAccount(accountID, sid); err == nil {
		return nil
	}

	switch accountSource.Type {
	case models.LocalSource:
		if s.localClient == nil {
			return errors.New("local source integration is disabled")
		}
		// Re-establish the root from the persisted config (in-memory state
		// is lost across restarts). SetRootDirectory resolves relative and
		// legacy absolute paths against the account base directory.
		s.localClient.SetRootDirectory(accountID, accountSource.Config["directory"])
		if err := s.sources.AddForAccount(
			NewAccountSourceDescription(sid, accountSource.Name, "1.0", accountID),
			s.localClient, accountID,
		); err != nil {
			log.WithError(err).Error("Failed to register local client")
			return err
		}
	case models.GoogleDriveSource:
		if s.driveClient == nil {
			return errors.New("no drive client configured")
		}
		// Drive client should already be registered during OAuth flow
		if err := s.sources.AddForAccount(
			NewAccountSourceDescription(sid, accountSource.Name, s.driveClient.Version(), accountID),
			s.driveClient, accountID,
		); err != nil {
			log.WithError(err).Error("Failed to register drive client")
			return err
		}
	default:
		return errors.New("unsupported source type: " + string(accountSource.Type))
	}
	return nil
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
