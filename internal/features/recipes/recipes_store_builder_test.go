// SPDX-License-Identifier: MIT

package recipes

import (
	"context"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"
)

// fakeDB is a non-mongo db.DB implementation to test the builder's type check.
type fakeDB struct{}

func (f *fakeDB) Close() error { return nil }
func (f *fakeDB) Ping() error  { return nil }

var _ db.DB = (*fakeDB)(nil)

var _ = Describe("NewRecipeStore", func() {
	It("rejects a database client that is not a mongo client", func() {
		store, err := NewRecipeStore(context.Background(), &fakeDB{})

		Expect(err).To(MatchError("provided database is not a mongo client"))
		Expect(store).To(BeNil())
	})

	It("builds a MongoRecipeStore from a mongo client and ensures indexes", func() {
		addr := config.Config.GetString(db.RecipeDBHostCfg)
		coreDB, err := db.NewDatabaseClient(addr)
		Expect(err).ToNot(HaveOccurred())
		defer func() { _ = coreDB.Close() }()

		store, err := NewRecipeStore(context.Background(), coreDB)

		Expect(err).ToNot(HaveOccurred())
		Expect(store).To(BeAssignableToTypeOf(&MongoRecipeStore{}))
		Expect(store.Ping()).To(Succeed())
	})
})
