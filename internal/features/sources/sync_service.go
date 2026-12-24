// SPDX-License-Identifier: MIT

package sources

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
)

// ErrRateLimited is returned (wrapped, with the wait hint) when a sync is
// rejected by the rate limiter. API handlers map it to HTTP 429.
var ErrRateLimited = errors.New("sync rate limit exceeded")

// SyncAccountSource is the sync operation used by the account source API
// (kept as an interface so it can be mocked in tests).
type SyncAccountSource interface {
	SyncAccountSource(ctx context.Context, accountID models.AccID, sourceID string) error
	SyncWithCount(ctx context.Context, accountID models.AccID, sourceID string) (int, error)
	// CheckRateLimit reports whether a sync for the account-source pair is
	// currently allowed by the rate limiter; it records nothing.
	CheckRateLimit(accountID models.AccID, sourceID string) error
}

// SyncService manages synchronization of account sources
type SyncService struct {
	accountSourceRepo AccountSourceRepository
	sourceService     Sources
	recipeService     recipes.RecipeStore

	// For tracking active syncs to prevent overlapping
	activeSyncs   map[string]bool
	activeSyncsMu sync.Mutex

	// Rate limiting
	syncRateLimiter *rateLimiter
}

// RateLimitError signals that a sync was rejected by the rate limiter.
// RetryAfter is the remaining wait time until the next sync is allowed; API
// handlers expose it via the Retry-After header and the error message.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("sync rate limit exceeded - please wait %s before syncing again", e.RetryAfter.Round(time.Second))
}

// Unwrap allows errors.Is(err, ErrRateLimited) to match.
func (e *RateLimitError) Unwrap() error { return ErrRateLimited }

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

// check reports whether a sync is allowed for the given key and, if not, how
// long the caller must wait before the next sync is allowed.
func (rl *rateLimiter) check(key string) (bool, time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	var wait time.Duration
	if last, ok := rl.lastSuccess[key]; ok {
		if d := rl.interval - time.Since(last); d > wait {
			wait = d
		}
	}
	if last, ok := rl.lastFailure[key]; ok {
		if d := rl.failureBackoff - time.Since(last); d > wait {
			wait = d
		}
	}
	if wait < 0 {
		wait = 0
	}
	return wait == 0, wait
}

// allow checks if a sync is allowed for the given key
func (rl *rateLimiter) allow(key string) bool {
	allowed, _ := rl.check(key)
	return allowed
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

// SyncRateLimitIntervalCfg is the config key for the rate limit on successful
// manual syncs per account-source (duration with unit, e.g. "1h", "30m").
const SyncRateLimitIntervalCfg = "sources.sync.rateLimitInterval"

// SyncRateLimitFailureBackoffCfg is the config key for the backoff applied
// after a failed sync attempt (duration with unit, e.g. "1m").
const SyncRateLimitFailureBackoffCfg = "sources.sync.rateLimitFailureBackoff"

func init() {
	config.Config.SetDefault(SyncRateLimitIntervalCfg, "1h")
	config.Config.SetDefault(SyncRateLimitFailureBackoffCfg, "1m")
}

// NewSyncService creates a new SyncService
func NewSyncService(
	accountSourceRepo AccountSourceRepository,
	sourceService Sources,
	recipeService recipes.RecipeStore,
) *SyncService {
	interval := config.Config.GetDuration(SyncRateLimitIntervalCfg)
	if interval <= 0 {
		log.WithField("key", SyncRateLimitIntervalCfg).Warnf("Invalid sync rate limit interval %q; using default 1h", interval)
		interval = time.Hour
	}
	failureBackoff := config.Config.GetDuration(SyncRateLimitFailureBackoffCfg)
	if failureBackoff <= 0 {
		log.WithField("key", SyncRateLimitFailureBackoffCfg).Warnf("Invalid sync rate limit failure backoff %q; using default 1m", failureBackoff)
		failureBackoff = time.Minute
	}
	return &SyncService{
		accountSourceRepo: accountSourceRepo,
		sourceService:     sourceService,
		recipeService:     recipeService,
		activeSyncs:       make(map[string]bool),
		syncRateLimiter:   newRateLimiter(interval, failureBackoff),
	}
}

// SyncAccountSource syncs recipes from an account's source (see SyncWithCount)
func (s *SyncService) SyncAccountSource(ctx context.Context, accountID models.AccID, sourceID string) error {
	_, err := s.SyncWithCount(ctx, accountID, sourceID)
	return err
}

// CheckRateLimit reports whether a sync for the account-source pair is currently
// allowed by the rate limiter. It records nothing, so handlers can safely use it
// as a pre-check (e.g., to reject early with HTTP 429 instead of accepting a
// request whose sync will fail).
func (s *SyncService) CheckRateLimit(accountID models.AccID, sourceID string) error {
	key := uuid.UUID(accountID).String() + "-" + sourceID
	if allowed, wait := s.syncRateLimiter.check(key); !allowed {
		return &RateLimitError{RetryAfter: wait}
	}
	return nil
}

// SyncWithCount syncs recipes from an account's source and returns the number
// of recipes that were inserted or updated locally
func (s *SyncService) SyncWithCount(ctx context.Context, accountID models.AccID, sourceID string) (int, error) {
	// Generate a unique key for this account-source pair
	key := uuid.UUID(accountID).String() + "-" + sourceID

	// Check rate limit
	if allowed, wait := s.syncRateLimiter.check(key); !allowed {
		return 0, &RateLimitError{RetryAfter: wait}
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
	if err := s.updateSyncStatus(accountID, sourceID, models.SyncStatusSyncing, ""); err != nil {
		return 0, err
	}

	// Perform the sync
	count, err := s.syncFromSource(ctx, accountID, sourceID, accountSource)
	if err != nil {
		s.syncRateLimiter.recordFailure(key)
		// Update status to error
		_ = s.updateSyncStatus(accountID, sourceID, models.SyncStatusError, "")
		return 0, err
	}

	s.syncRateLimiter.recordSuccess(key)
	// Update status to synced and record the operation (import)
	return count, s.updateSyncStatus(accountID, sourceID, models.SyncStatusSynced, models.SyncOperationImport)
}

// syncFromSource performs the actual sync from a source and returns the number
// of recipes inserted/updated. Imported recipes are always owned by the
// importing account; a recipe whose ID is already owned by another account is
// skipped (never overwritten).
func (s *SyncService) syncFromSource(ctx context.Context, accountID models.AccID, sourceID string, accountSource *models.AccountSource) (int, error) {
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
	skippedCount := 0
	for _, recipe := range accountRecipes.List() {
		if recipe == nil {
			continue
		}
		// Imported recipes are always owned by the importing account
		recipe.Owner = accountID

		// The same model invariants as the API write path; invalid source
		// recipes are skipped (one bad document must not block the import)
		if err := models.ValidateRecipe(recipe); err != nil {
			log.WithError(err).WithField("recipeID", recipe.ID).Warn("Skipping invalid recipe from source")
			skippedCount++
			continue
		}

		// Try to insert; on duplicate ID only update if we own the recipe
		if err := s.recipeService.Insert(ctx, recipe); err != nil {
			if updateErr := s.recipeService.UpdateByOwner(ctx, recipe.ID, accountID, recipe); updateErr != nil {
				if errors.Is(updateErr, recipes.ErrNotFoundOrNotOwned) {
					log.WithField("recipeID", recipe.ID).Warn("Skipping recipe owned by another account")
					continue
				}
				log.WithError(updateErr).Error("Could not synchronize recipe")
				continue
			}
		}
		for _, pic := range accountRecipes.Pictures(recipe.ID) {
			if pic == nil {
				continue
			}
			if err := models.ValidateRecipePicture(pic); err != nil {
				log.WithError(err).WithField("pictureName", pic.Name).Warn("Skipping invalid picture from source")
				continue
			}
			if err := s.recipeService.AddPicture(ctx, pic, accountID); err != nil {
				log.WithError(err).Error("Could not synchronize a picture to the db")
			}
		}
		syncedCount++
	}

	log.WithFields(log.Fields{
		"accountID":    accountID,
		"sourceID":     sourceID,
		"syncedCount":  syncedCount,
		"skippedCount": skippedCount,
	}).Info("Synced recipes from account source")

	return syncedCount, nil
}

// updateSyncStatus updates the sync status for an account source. A non-empty
// operation is recorded as the last sync operation (import/export).
func (s *SyncService) updateSyncStatus(accountID models.AccID, sourceID string, status models.SourceSyncStatus, operation models.SourceSyncOperation) error {
	accountSource, err := s.accountSourceRepo.GetAccountSource(accountID, sourceID)
	if err != nil {
		return err
	}
	if accountSource == nil {
		return errors.New("account source not found")
	}

	accountSource.SyncStatus = status
	accountSource.LastSyncedAt = time.Now()
	if operation != "" {
		accountSource.LastSyncOperation = operation
	}

	return s.accountSourceRepo.UpdateAccountSource(accountSource)
}
