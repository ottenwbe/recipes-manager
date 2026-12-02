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

// DefaultSources is the default implementation of a sourceClient repository
type DefaultSources struct {
	sources map[SourceID]*Source
}

// NewSources creates and returns a new sourceClient repository
func NewSources() Sources {
	return &DefaultSources{
		sources: make(map[SourceID]*Source),
	}
}

// JSON returns all sources as JSON
func (s *DefaultSources) JSON() ([]byte, error) {
	result := map[string]*SourceDescription{}

	for k, v := range s.sources {
		result[k.String()] = v.sourceDescription
	}

	return json.Marshal(result)
}

// List all sources and the corresponding sourceDescription information
func (s *DefaultSources) List() (map[SourceID]*SourceDescription, error) {
	log.Debugf("list %v", s.sources)

	return s.descriptionMap(), nil
}

// ListByAccount returns all sources for a specific account
func (s *DefaultSources) ListByAccount(accountID models.AccID) (map[SourceID]*SourceDescription, error) {
	result := map[SourceID]*SourceDescription{}

	for k, v := range s.sources {
		// Include sources with matching accountID or global sources (accountID is zero)
		if v.accountID == accountID || (accountID == models.AccID{}) {
			result[k] = v.sourceDescription
		}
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

// AddForAccount adds a source for a specific account
func (s *DefaultSources) AddForAccount(sourceMeta *SourceDescription, source SourceClient, accountID models.AccID) error {
	if source != nil {
		// Update the source description with account ID
		// Create a new description with the account ID set
		newDescription := *sourceMeta
		newDescription.AccountID = &accountID
		s.sources[sourceMeta.ID] = &Source{
			sourceDescription: &newDescription,
			concrete:          source,
			accountID:         accountID,
		}
		return nil
	}
	return errors.New("could not add invalid sourceClient")
}

// RemoveByID will delete the element with ID id from the repository
func (s *DefaultSources) RemoveByID(id SourceID) error {
	delete(s.sources, id)
	return nil
}

// Remove will delete the given element from the repository.
// The deletion will use the sourceClient's id for this purpose.
func (s *DefaultSources) Remove(source *SourceDescription) error {
	if source != nil {
		delete(s.sources, source.ID)
		return nil
	}
	return errors.New("could not delete invalid sourceClient")
}

// RemoveByAccount removes a source for a specific account
func (s *DefaultSources) RemoveByAccount(accountID models.AccID, id SourceID) error {
	if source, ok := s.sources[id]; ok {
		if source.accountID == accountID {
			delete(s.sources, id)
			return nil
		}
		return errors.New("source does not belong to this account")
	}
	return errors.New("cannot find sourceClient")
}

// Client by id returns the corresponding sourceClient implementations
func (s *DefaultSources) Client(id SourceID) (SourceClient, error) {
	if val, ok := s.sources[id]; ok {
		return val.concrete, nil
	}
	return nil, errors.New("cannot find sourceClient")
}

// ClientByAccount returns the source client for a specific account
func (s *DefaultSources) ClientByAccount(accountID models.AccID, id SourceID) (SourceClient, error) {
	if val, ok := s.sources[id]; ok {
		if val.accountID == accountID {
			return val.concrete, nil
		}
		return nil, errors.New("source does not belong to this account")
	}
	return nil, errors.New("cannot find sourceClient")
}

// Description will return a sourceClient's SourceDescription
func (s *DefaultSources) Description(id SourceID) (*SourceDescription, error) {
	if val, ok := s.sources[id]; ok {
		return val.sourceDescription, nil
	}
	return NewInvalidSourceDescription(), errors.New("cannot find sourceClient")
}

// DescriptionByAccount returns the source description for a specific account
func (s *DefaultSources) DescriptionByAccount(accountID models.AccID, id SourceID) (*SourceDescription, error) {
	if val, ok := s.sources[id]; ok {
		if val.accountID == accountID {
			return val.sourceDescription, nil
		}
		return nil, errors.New("source does not belong to this account")
	}
	return NewInvalidSourceDescription(), errors.New("cannot find sourceClient")
}

// GetAccountID returns the account ID for a given source
func (s *DefaultSources) GetAccountID(id SourceID) (models.AccID, error) {
	if val, ok := s.sources[id]; ok {
		return val.accountID, nil
	}
	return models.AccID{}, errors.New("cannot find sourceClient")
}
