/*
 * MIT License - see LICENSE file for details
 */

package recipes

import (
	"errors"
	"fmt"

	"github.com/ottenwbe/recipes-manager/internal/db"
)

// NewRecipeStore builds a client to communicate with a generic db client from a generic db client
func NewRecipeStore(database db.DB) (RecipeStore, error) {
	mongoClient, ok := database.(*db.MongoClient)
	if !ok {
		return nil, errors.New("provided database is not a mongo client")
	}

	var err error
	m := &MongoRecipeStore{mongoClient: mongoClient}
	if err := m.ensureIndexes(); err != nil {
		return nil, fmt.Errorf("could not ensure indexes: %w", err)
	}
	return m, err
}
