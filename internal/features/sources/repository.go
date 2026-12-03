/*
 * MIT License  - see LICENSE file for details
 */

package sources

import (
	"errors"

	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
)

// DefaultSources is the default implementation of the account-scoped source
// repository. Every source belongs to exactly one account (the old global
// sources were removed); sources are stored per account so identical
// SourceIDs in different accounts never collide.
type DefaultSources struct {
	accountSources map[models.AccID]map[SourceID]*Source
}

// NewSources creates and returns a new account-scoped source repository
func NewSources() Sources {
	return &DefaultSources{
		accountSources: make(map[models.AccID]map[SourceID]*Source),
	}
}

// ListByAccount returns all sources owned by the account.
// It never returns sources owned by other accounts.
func (s *DefaultSources) ListByAccount(accountID models.AccID) (map[SourceID]*SourceDescription, error) {
	log.Debugf("list sources of account %v", accountID)

	result := map[SourceID]*SourceDescription{}
	for k, v := range s.accountSources[accountID] {
		result[k] = v.sourceDescription
	}

	return result, nil
}

// AddForAccount adds a source for a specific account
func (s *DefaultSources) AddForAccount(sourceMeta *SourceDescription, source SourceClient, accountID models.AccID) error {
	if source == nil || sourceMeta == nil {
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

// ClientByAccount returns the source client for a specific account.
// It fails if the source does not exist or belongs to another account.
func (s *DefaultSources) ClientByAccount(accountID models.AccID, id SourceID) (SourceClient, error) {
	if val, ok := s.accountSources[accountID][id]; ok {
		return val.concrete, nil
	}
	return nil, errors.New("cannot find sourceClient for this account")
}

// DescriptionByAccount returns the source description for a specific account.
// It fails if the source does not exist or belongs to another account.
func (s *DefaultSources) DescriptionByAccount(accountID models.AccID, id SourceID) (*SourceDescription, error) {
	if val, ok := s.accountSources[accountID][id]; ok {
		return val.sourceDescription, nil
	}
	return NewInvalidSourceDescription(), errors.New("cannot find sourceClient for this account")
}

// GetAccountID returns the account ID that owns the given source
func (s *DefaultSources) GetAccountID(id SourceID) (models.AccID, error) {
	for accountID, accountSources := range s.accountSources {
		if _, ok := accountSources[id]; ok {
			return accountID, nil
		}
	}
	return models.AccID{}, errors.New("cannot find sourceClient")
}
