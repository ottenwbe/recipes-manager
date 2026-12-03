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

// rateLimiter is a simple rate limiter for sync operations
type rateLimiter struct {
	mu       sync.Mutex
	lastSync map[string]time.Time
	interval time.Duration
}

// newRateLimiter creates a new rate limiter
func newRateLimiter(interval time.Duration) *rateLimiter {
	return &rateLimiter{
		lastSync: make(map[string]time.Time),
		interval: interval,
	}
}

// allow checks if a sync is allowed for the given key
func (rl *rateLimiter) allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	last, ok := rl.lastSync[key]
	if !ok {
		rl.lastSync[key] = time.Now()
		return true
	}

	if time.Since(last) >= rl.interval {
		rl.lastSync[key] = time.Now()
		return true
	}

	return false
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
		syncRateLimiter:   newRateLimiter(1 * time.Hour), // Max 1 sync per hour per account-source
	}
}

// SyncAccountSource syncs recipes from an account's source
func (s *SyncService) SyncAccountSource(accountID models.AccID, sourceID string) error {
	// Generate a unique key for this account-source pair
	key := uuid.UUID(accountID).String() + "-" + sourceID

	// Check rate limit
	if !s.syncRateLimiter.allow(key) {
		return errors.New("sync rate limit exceeded - please wait before syncing again")
	}

	// Check for active sync to prevent overlapping
	s.activeSyncsMu.Lock()
	if s.activeSyncs[key] {
		s.activeSyncsMu.Unlock()
		return errors.New("sync already in progress for this account-source")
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
		return err
	}
	if accountSource == nil {
		return errors.New("account source not found")
	}

	// Update sync status to syncing
	if err := s.updateSyncStatus(accountID, sourceID, models.SyncStatusSyncing); err != nil {
		return err
	}

	// Perform the sync
	err = s.syncFromSource(accountID, sourceID, accountSource)
	if err != nil {
		// Update status to error
		s.updateSyncStatus(accountID, sourceID, models.SyncStatusError)
		return err
	}

	// Update status to synced
	return s.updateSyncStatus(accountID, sourceID, models.SyncStatusSynced)
}

// syncFromSource performs the actual sync from a source
func (s *SyncService) syncFromSource(accountID models.AccID, sourceID string, accountSource *models.AccountSource) error {
	// Get the source client - convert sourceID string to SourceID
	sourceIDVal, err := SourceIDFromString(sourceID)
	if err != nil {
		log.WithError(err).Error("Invalid source ID")
		return err
	}
	sourceClient, err := s.sourceService.ClientByAccount(accountID, sourceIDVal)
	if err != nil {
		log.WithError(err).Error("Could not get source client for account")
		return err
	}

	// Get recipes from the source
	accountRecipes := sourceClient.RecipesForAccount(accountID)
	if accountRecipes == nil {
		log.WithFields(log.Fields{
			"accountID": accountID,
			"sourceID":  sourceID,
		}).Error("No recipes found for account source - not connected")
		return errors.New("source not connected")
	}

	// Sync recipes from source to database
	syncedCount := 0
	for _, recipe := range accountRecipes.List() {
		// Set the owner to the account ID
		recipe.Owner = accountID

		// Try to insert; if it fails (duplicate ID), update it instead
		if err := s.recipeService.Insert(recipe); err != nil {
			if updateErr := s.recipeService.Update(recipe.ID, recipe); updateErr != nil {
				log.WithError(updateErr).Error("Could not synchronize recipe")
			}
		}
		syncedCount++
	}

	log.WithFields(log.Fields{
		"accountID":   accountID,
		"sourceID":    sourceID,
		"syncedCount": syncedCount,
	}).Info("Synced recipes from account source")

	return nil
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
