// SPDX-License-Identifier: MIT

package sources

import (
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
)

// SyncAccountSource is the sync operation used by the account source API
// (kept as an interface so it can be mocked in tests).
type SyncAccountSource interface {
	SyncAccountSource(accountID models.AccID, sourceID string) error
	SyncWithCount(accountID models.AccID, sourceID string) (int, error)
}

// SyncService manages synchronization of account sources
type SyncService struct {
	accountSourceRepo AccountSourceRepository
	sourceService     Sources
	recipeService     recipes.RecipeDB

	// For tracking active syncs to prevent overlapping
	activeSyncs   map[string]bool
	activeSyncsMu sync.Mutex

	// Rate limiting
	syncRateLimiter *rateLimiter
}

// rateLimiter is a simple rate limiter for sync operations: successful syncs
// are limited to one per interval per key. Failed attempts do not consume the
// full interval — they only trigger a short backoff, so a transient failure
// does not block syncing for an hour.
type rateLimiter struct {
	mu             sync.Mutex
	lastSuccess    map[string]time.Time
	lastFailure    map[string]time.Time
	interval       time.Duration
	failureBackoff time.Duration
}

// newRateLimiter creates a new rate limiter
func newRateLimiter(interval, failureBackoff time.Duration) *rateLimiter {
	return &rateLimiter{
		lastSuccess:    make(map[string]time.Time),
		lastFailure:    make(map[string]time.Time),
		interval:       interval,
		failureBackoff: failureBackoff,
	}
}

// allow checks if a sync is allowed for the given key
func (rl *rateLimiter) allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if last, ok := rl.lastSuccess[key]; ok && time.Since(last) < rl.interval {
		return false
	}
	if last, ok := rl.lastFailure[key]; ok && time.Since(last) < rl.failureBackoff {
		return false
	}
	return true
}

// recordSuccess marks a successful sync for the key
func (rl *rateLimiter) recordSuccess(key string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	rl.lastSuccess[key] = time.Now()
	delete(rl.lastFailure, key)
}

// recordFailure marks a failed sync attempt for the key
func (rl *rateLimiter) recordFailure(key string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	rl.lastFailure[key] = time.Now()
}

// NewSyncService creates a new SyncService
func NewSyncService(
	accountSourceRepo AccountSourceRepository,
	sourceService Sources,
	recipeService recipes.RecipeDB,
) *SyncService {
	return &SyncService{
		accountSourceRepo: accountSourceRepo,
		sourceService:     sourceService,
		recipeService:     recipeService,
		activeSyncs:       make(map[string]bool),
		syncRateLimiter:   newRateLimiter(1*time.Hour, 1*time.Minute), // Max 1 successful sync per hour per account-source; failures only back off briefly
	}
}

// SyncAccountSource syncs recipes from an account's source (see SyncWithCount)
func (s *SyncService) SyncAccountSource(accountID models.AccID, sourceID string) error {
	_, err := s.SyncWithCount(accountID, sourceID)
	return err
}

// SyncWithCount syncs recipes from an account's source and returns the number
// of recipes that were inserted or updated locally
func (s *SyncService) SyncWithCount(accountID models.AccID, sourceID string) (int, error) {
	// Generate a unique key for this account-source pair
	key := uuid.UUID(accountID).String() + "-" + sourceID

	// Check rate limit
	if !s.syncRateLimiter.allow(key) {
		return 0, errors.New("sync rate limit exceeded - please wait before syncing again")
	}

	// Check for active sync to prevent overlapping
	s.activeSyncsMu.Lock()
	if s.activeSyncs[key] {
		s.activeSyncsMu.Unlock()
		return 0, errors.New("sync already in progress for this account-source")
	}
	s.activeSyncs[key] = true
	s.activeSyncsMu.Unlock()

	defer func() {
		s.activeSyncsMu.Lock()
		delete(s.activeSyncs, key)
		s.activeSyncsMu.Unlock()
	}()

	// Get the account source
	accountSource, err := s.accountSourceRepo.GetAccountSource(accountID, sourceID)
	if err != nil {
		return 0, err
	}
	if accountSource == nil {
		return 0, errors.New("account source not found")
	}
	if !accountSource.Enabled {
		return 0, errors.New("account source is disabled")
	}

	// Update sync status to syncing
	if err := s.updateSyncStatus(accountID, sourceID, models.SyncStatusSyncing); err != nil {
		return 0, err
	}

	// Perform the sync
	count, err := s.syncFromSource(accountID, sourceID, accountSource)
	if err != nil {
		s.syncRateLimiter.recordFailure(key)
		// Update status to error
		_ = s.updateSyncStatus(accountID, sourceID, models.SyncStatusError)
		return 0, err
	}

	s.syncRateLimiter.recordSuccess(key)
	// Update status to synced
	return count, s.updateSyncStatus(accountID, sourceID, models.SyncStatusSynced)
}

// syncFromSource performs the actual sync from a source and returns the number
// of recipes inserted/updated. Imported recipes are always owned by the
// importing account; a recipe whose ID is already owned by another account is
// skipped (never overwritten).
func (s *SyncService) syncFromSource(accountID models.AccID, sourceID string, accountSource *models.AccountSource) (int, error) {
	// Convert sourceID string to SourceID
	sourceIDVal, err := SourceIDFromString(sourceID)
	if err != nil {
		log.WithError(err).Error("Invalid source ID")
		return 0, err
	}
	sourceClient, err := s.sourceService.ClientByAccount(accountID, sourceIDVal)
	if err != nil {
		log.WithError(err).Error("Could not get source client for account")
		return 0, err
	}

	// Refresh the OAuth token if expired (best effort)
	if err := sourceClient.RefreshForAccount(accountID); err != nil {
		log.WithError(err).Warn("Could not refresh account token before sync")
	}

	// Get recipes from the source
	accountRecipes := sourceClient.RecipesForAccount(accountID)
	if accountRecipes == nil {
		log.WithFields(log.Fields{
			"accountID": accountID,
			"sourceID":  sourceID,
		}).Error("No recipes found for account source - not connected")
		return 0, errors.New("source not connected")
	}

	// Sync recipes from source to database
	syncedCount := 0
	for _, recipe := range accountRecipes.List() {
		if recipe == nil {
			continue
		}
		// Imported recipes are always owned by the importing account
		recipe.Owner = accountID

		// Try to insert; on duplicate ID only update if we own the recipe
		if err := s.recipeService.Insert(recipe); err != nil {
			if updateErr := s.recipeService.UpdateByOwner(recipe.ID, accountID, recipe); updateErr != nil {
				if errors.Is(updateErr, recipes.ErrNotFoundOrNotOwned) {
					log.WithField("recipeID", recipe.ID).Warn("Skipping recipe owned by another account")
					continue
				}
				log.WithError(updateErr).Error("Could not synchronize recipe")
				continue
			}
		}
		for _, pic := range sourceClient.RecipesForAccount(accountID).Pictures(recipe.ID) {
			if pic == nil {
				continue
			}
			if err := s.recipeService.AddPicture(pic); err != nil {
				log.WithError(err).Error("Could not synchronize a picture to the db")
			}
		}
		syncedCount++
	}

	log.WithFields(log.Fields{
		"accountID":   accountID,
		"sourceID":    sourceID,
		"syncedCount": syncedCount,
	}).Info("Synced recipes from account source")

	return syncedCount, nil
}

// updateSyncStatus updates the sync status for an account source
func (s *SyncService) updateSyncStatus(accountID models.AccID, sourceID string, status models.SourceSyncStatus) error {
	accountSource, err := s.accountSourceRepo.GetAccountSource(accountID, sourceID)
	if err != nil {
		return err
	}
	if accountSource == nil {
		return errors.New("account source not found")
	}

	accountSource.SyncStatus = status
	accountSource.LastSyncedAt = time.Now()

	return s.accountSourceRepo.UpdateAccountSource(accountSource)
}
