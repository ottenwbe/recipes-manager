// SPDX-License-Identifier: MIT

package auth

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
)

const (
	// StateTTL is how long an OAuth state stays valid (10 minutes)
	StateTTL = 10 * time.Minute
	// MaxStates caps the number of cached states to prevent unbounded memory
	// growth via unauthenticated calls to the login endpoint
	MaxStates = 10000
	// ReturnURLAllowlistCfg is the config key for the comma-separated list of
	// additional allowed OAuth return URLs (env: RECIPES_MANAGER_OAUTH_RETURNURLALLOWLIST).
	// Exact-match allowlist entries prevent open redirects.
	ReturnURLAllowlistCfg = "oauth.returnURLAllowlist"
)

func init() {
	config.Config.SetDefault(ReturnURLAllowlistCfg, "")
}

// State stored when getting Token for OAuth flows
type State struct {
	// URL is the return URL after OAuth completes
	URL string
	// Signup indicates if this OAuth flow is for account signup
	Signup bool
	// StateString is the random string used as the OAuth state parameter
	StateString string
	// createdAt is when this state was created
	createdAt time.Time
	// AccountID is the account that initiated this OAuth flow (for account-specific sources)
	// Zero value means this is a non-account-specific (global) OAuth flow
	AccountID models.AccID
	// SourceID is the source ID for account-specific OAuth flows
	SourceID string
	// SourceType is the type of source (e.g., google-drive, dropbox)
	SourceType models.SourceType
}

// expired reports whether the state is older than StateTTL
func (s *State) expired() bool {
	return time.Since(s.createdAt) > StateTTL
}

// IsAccountSpecific returns true if this state is for an account-specific OAuth flow
func (s *State) IsAccountSpecific() bool {
	return s.AccountID != models.AccID{}
}

// StateMap type to cache all states
type StateMap struct {
	sync.Mutex
	m map[string]*State
}

// States cached for reuse
var States *StateMap

func init() {
	States = &StateMap{m: make(map[string]*State)}
}

// Get the state by key. Expired states are treated as missing.
func (sm *StateMap) Get(key string) (*State, bool) {
	sm.Lock()
	defer sm.Unlock()
	result, ok := sm.m[key]
	if !ok {
		return nil, false
	}
	if result.expired() {
		delete(sm.m, key)
		return nil, false
	}
	return result, true
}

// FindAndDelete returns the state for a given key and deletes the entry of the StateMap.
// Expired states are treated as missing.
func (sm *StateMap) FindAndDelete(key string) *State {
	sm.Lock()
	defer sm.Unlock()
	if result, ok := sm.m[key]; ok {
		delete(sm.m, key)
		if result.expired() {
			return nil
		}
		return result
	}
	return nil
}

// CreateState to reuse later
func (sm *StateMap) CreateState(url string, signup bool) *State {
	var stateSeed [16]byte
	if _, err := rand.Read(stateSeed[:]); err != nil {
		log.WithError(err).Error("Could not create oauth state")
	}
	stateString := hex.EncodeToString(stateSeed[:])

	state := newState(url, signup, stateString)

	// Log state creation without sensitive information
	log.WithFields(log.Fields{
		"state":  stateString,
		"url":    url,
		"signup": signup,
	}).Debug("OAuth state created")

	sm.Lock()
	defer sm.Unlock()
	sm.purgeExpiredLocked()
	if len(sm.m) >= MaxStates {
		log.WithField("maxStates", MaxStates).Warn("OAuth state cache full, dropping oldest state")
		sm.dropOldestLocked()
	}
	sm.m[stateString] = state
	return state
}

// CreateAccountSourceState creates a state for account-specific OAuth flows
func (sm *StateMap) CreateAccountSourceState(url string, signup bool, accountID models.AccID, sourceID string, sourceType models.SourceType) *State {
	var stateSeed [16]byte
	if _, err := rand.Read(stateSeed[:]); err != nil {
		log.WithError(err).Error("Could not create oauth state")
	}
	stateString := hex.EncodeToString(stateSeed[:])

	// Validate the return URL to prevent open redirects
	validatedURL := ValidateReturnURL(url)
	if validatedURL == "" {
		log.WithFields(log.Fields{
			"url":       url,
			"accountID": accountID,
			"sourceID":  sourceID,
		}).Warn("OAuth state creation rejected: invalid return URL")
		return nil
	}

	state := newAccountSourceState(validatedURL, signup, stateString, accountID, sourceID, sourceType)

	// Log state creation without sensitive information
	log.WithFields(log.Fields{
		"state":      stateString,
		"accountID":  accountID,
		"sourceID":   sourceID,
		"sourceType": sourceType,
	}).Debug("Account-specific OAuth state created")

	sm.Lock()
	defer sm.Unlock()
	sm.purgeExpiredLocked()
	if len(sm.m) >= MaxStates {
		log.WithField("maxStates", MaxStates).Warn("OAuth state cache full, dropping oldest state")
		sm.dropOldestLocked()
	}
	sm.m[stateString] = state
	return state
}

// purgeExpiredLocked removes all expired states; caller must hold the lock
func (sm *StateMap) purgeExpiredLocked() {
	for key, state := range sm.m {
		if state.expired() {
			delete(sm.m, key)
		}
	}
}

// dropOldestLocked removes the oldest state; caller must hold the lock
func (sm *StateMap) dropOldestLocked() {
	var oldestKey string
	var oldest time.Time
	for key, state := range sm.m {
		if oldestKey == "" || state.createdAt.Before(oldest) {
			oldestKey = key
			oldest = state.createdAt
		}
	}
	if oldestKey != "" {
		delete(sm.m, oldestKey)
	}
}

func newState(url string, signup bool, stateString string) *State {
	return &State{
		StateString: stateString,
		URL:         url,
		Signup:      signup,
		createdAt:   time.Now(),
	}
}

// newAccountSourceState creates a state for account-specific OAuth flows
func newAccountSourceState(url string, signup bool, stateString string, accountID models.AccID, sourceID string, sourceType models.SourceType) *State {
	return &State{
		StateString: stateString,
		URL:         url,
		Signup:      signup,
		createdAt:   time.Now(),
		AccountID:   accountID,
		SourceID:    sourceID,
		SourceType:  sourceType,
	}
}

// ValidateReturnURL validates a return URL to prevent open redirects.
// It only allows same-origin URLs or URLs from a configured allowlist.
// Returns the validated URL if safe, or an empty string if unsafe.
// This prevents open-redirect/phishing vulnerabilities.
func ValidateReturnURL(returnURL string) string {
	if returnURL == "" {
		return ""
	}

	// For now, implement a simple same-origin check
	// In production, this should be configurable via an allowlist
	// The allowlist can be set via configuration
	allowList := GetAllowedReturnURLs()

	// Check if the URL is in the allowlist
	for _, allowed := range allowList {
		if returnURL == allowed {
			return returnURL
		}
	}

	// Additional security: prevent common open redirect patterns
	// This is a fallback - the allowlist should be the primary mechanism
	// If no allowlist is configured, we use a very restrictive policy
	if len(allowList) == 0 {
		log.Warn("No return URL allowlist configured - OAuth redirects are disabled for security")
		return ""
	}

	return ""
}

// GetAllowedReturnURLs returns the allowlist of return URLs: the built-in
// development defaults plus any entries configured via oauth.returnURLAllowlist
// (comma-separated, e.g. the production UI origin).
func GetAllowedReturnURLs() []string {
	urls := []string{
		"http://localhost:8080/#!/src",
		"http://localhost:3000/settings/sources",
		"https://localhost:8080/#!/src",
		"https://localhost:3000/settings/sources",
	}
	if cfg := strings.TrimSpace(config.Config.GetString(ReturnURLAllowlistCfg)); cfg != "" {
		for _, u := range strings.Split(cfg, ",") {
			if trimmed := strings.TrimSpace(u); trimmed != "" {
				urls = append(urls, trimmed)
			}
		}
	}
	return urls
}
