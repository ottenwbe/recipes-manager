// SPDX-License-Identifier: MIT

package auth

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	log "github.com/sirupsen/logrus"
)

const (
	// StateTTL is how long an OAuth state stays valid (10 minutes)
	StateTTL = 10 * time.Minute
	// MaxStates caps the number of cached states to prevent unbounded memory
	// growth via unauthenticated calls to the login endpoint
	MaxStates = 10000
)

// State stored when getting Token
type State struct {
	URL         string
	Signup      bool
	StateString string
	createdAt   time.Time
}

// expired reports whether the state is older than StateTTL
func (s *State) expired() bool {
	return time.Since(s.createdAt) > StateTTL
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

	v, _ := json.Marshal(state)
	log.Infof("State Stored: %s", string(v))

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
