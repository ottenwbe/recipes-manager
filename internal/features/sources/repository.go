/*
 * MIT License  - see LICENSE file for details
 */

package sources

import (
	"encoding/json"
	"errors"

	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
)

// DefaultSources is the default implementation of a sourceClient repository.
// Global sources (accountID == zero) live in sources; account-specific
// sources live in a per-account map so that a global and an account source
// with the same SourceID (e.g., the fixed Drive source UUID) never collide.
type DefaultSources struct {
	sources        map[SourceID]*Source
	accountSources map[models.AccID]map[SourceID]*Source
}

// NewSources creates and returns a new sourceClient repository
func NewSources() Sources {
	return &DefaultSources{
		sources:        make(map[SourceID]*Source),
		accountSources: make(map[models.AccID]map[SourceID]*Source),
	}
}

// JSON returns all global sources as JSON
func (s *DefaultSources) JSON() ([]byte, error) {
	result := map[string]*SourceDescription{}

	for k, v := range s.sources {
		result[k.String()] = v.sourceDescription
	}

	return json.Marshal(result)
}

// List all global sources and the corresponding sourceDescription information
func (s *DefaultSources) List() (map[SourceID]*SourceDescription, error) {
	log.Debugf("list %v", s.sources)

	return s.descriptionMap(), nil
}

// ListByAccount returns the account's own sources plus all global sources.
// It never returns sources owned by other accounts.
func (s *DefaultSources) ListByAccount(accountID models.AccID) (map[SourceID]*SourceDescription, error) {
	result := s.descriptionMap() // global sources are visible to every account

	for k, v := range s.accountSources[accountID] {
		result[k] = v.sourceDescription
	}

	return result, nil
}

func (s *DefaultSources) descriptionMap() map[SourceID]*SourceDescription {
	result := map[SourceID]*SourceDescription{}

	for k, v := range s.sources {
		result[k] = v.sourceDescription
	}

	return result
}

// Add a sourceClient to the default sourceClient (global source)
func (s *DefaultSources) Add(sourceMeta *SourceDescription, source SourceClient) error {
	if source != nil {
		s.sources[sourceMeta.ID] = &Source{
			sourceDescription: sourceMeta,
			concrete:          source,
			accountID:         models.AccID{}, // Zero value = global source
		}
		return nil
	}
	return errors.New("could not add invalid sourceClient")
}

// AddForAccount adds a source for a specific account. The source ID may be
// the same as a global source's ID — account sources are stored separately.
func (s *DefaultSources) AddForAccount(sourceMeta *SourceDescription, source SourceClient, accountID models.AccID) error {
	if source == nil {
		return errors.New("could not add invalid sourceClient")
	}
	newDescription := *sourceMeta
	newDescription.AccountID = &accountID
	if s.accountSources[accountID] == nil {
		s.accountSources[accountID] = make(map[SourceID]*Source)
	}
	s.accountSources[accountID][sourceMeta.ID] = &Source{
		sourceDescription: &newDescription,
		concrete:          source,
		accountID:         accountID,
	}
	return nil
}

// RemoveByID will delete the global element with ID id from the repository
func (s *DefaultSources) RemoveByID(id SourceID) error {
	delete(s.sources, id)
	return nil
}

// Remove will delete the element for the given global source description.
func (s *DefaultSources) Remove(source *SourceDescription) error {
	if source != nil {
		delete(s.sources, source.ID)
		return nil
	}
	return errors.New("could not delete invalid sourceClient")
}

// RemoveByAccount removes a source for a specific account.
// It fails if the source does not exist or belongs to another account.
func (s *DefaultSources) RemoveByAccount(accountID models.AccID, id SourceID) error {
	accountSources, ok := s.accountSources[accountID]
	if !ok {
		return errors.New("cannot find sourceClient")
	}
	if _, ok := accountSources[id]; !ok {
		return errors.New("source does not belong to this account")
	}
	delete(accountSources, id)
	return nil
}

// Client by id returns the corresponding global sourceClient implementation
func (s *DefaultSources) Client(id SourceID) (SourceClient, error) {
	if val, ok := s.sources[id]; ok {
		return val.concrete, nil
	}
	return nil, errors.New("cannot find sourceClient")
}

// ClientByAccount returns the source client for a specific account.
// It fails if the source does not exist or belongs to another account.
func (s *DefaultSources) ClientByAccount(accountID models.AccID, id SourceID) (SourceClient, error) {
	if val, ok := s.accountSources[accountID][id]; ok {
		return val.concrete, nil
	}
	if _, ok := s.sources[id]; ok {
		return nil, errors.New("source does not belong to this account")
	}
	return nil, errors.New("cannot find sourceClient")
}

// Description will return a global sourceClient's SourceDescription
func (s *DefaultSources) Description(id SourceID) (*SourceDescription, error) {
	if val, ok := s.sources[id]; ok {
		return val.sourceDescription, nil
	}
	return NewInvalidSourceDescription(), errors.New("cannot find sourceClient")
}

// DescriptionByAccount returns the source description for a specific account.
// It fails if the source does not exist or belongs to another account.
func (s *DefaultSources) DescriptionByAccount(accountID models.AccID, id SourceID) (*SourceDescription, error) {
	if val, ok := s.accountSources[accountID][id]; ok {
		return val.sourceDescription, nil
	}
	if _, ok := s.sources[id]; ok {
		return nil, errors.New("source does not belong to this account")
	}
	return NewInvalidSourceDescription(), errors.New("cannot find sourceClient")
}

// GetAccountID returns the account ID that owns the given source
// (zero value for global sources)
func (s *DefaultSources) GetAccountID(id SourceID) (models.AccID, error) {
	if _, ok := s.sources[id]; ok {
		return models.AccID{}, nil
	}
	for accountID, accountSources := range s.accountSources {
		if _, ok := accountSources[id]; ok {
			return accountID, nil
		}
	}
	return models.AccID{}, errors.New("cannot find sourceClient")
}
