/*
 * MIT License  - see LICENSE file for details
 */

package sources

import (
	"github.com/google/uuid"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
	"github.com/ottenwbe/recipes-manager/models"
)

var _ = Describe("sourceClient repository", func() {

	Context("account-specific sources", func() {
		var (
			source testSource
			accA   = models.AccID(uuid.New())
			accB   = models.AccID(uuid.New())
			shared = SourceID(uuid.New()) // same source ID can exist for different accounts
		)

		BeforeEach(func() {
			source = testSource(uuid.New())
		})

		It("sources with the same ID for different accounts do not collide", func() {
			s := NewSources()
			Expect(s.AddForAccount(NewAccountSourceDescription(shared, "a-drive", "0.1.0", accA), source, accA)).To(Succeed())
			Expect(s.AddForAccount(NewAccountSourceDescription(shared, "b-drive", "0.1.0", accB), source, accB)).To(Succeed())

			listA, err := s.ListByAccount(accA)
			Expect(err).ToNot(HaveOccurred())
			Expect(listA).To(HaveLen(1))
			Expect(listA[shared].Name).To(Equal("a-drive"))
			Expect(listA[shared].AccountID).ToNot(BeNil())
			Expect(*listA[shared].AccountID).To(Equal(accA))

			listB, err := s.ListByAccount(accB)
			Expect(err).ToNot(HaveOccurred())
			Expect(listB).To(HaveLen(1))
			Expect(listB[shared].Name).To(Equal("b-drive"))
		})

		It("ListByAccount never returns another account's sources", func() {
			s := NewSources()
			Expect(s.AddForAccount(NewAccountSourceDescription(shared, "a-only", "0.1.0", accA), source, accA)).To(Succeed())

			list, err := s.ListByAccount(accB)
			Expect(err).ToNot(HaveOccurred())
			Expect(list).To(BeEmpty())
		})

		It("ClientByAccount/DescriptionByAccount reject other accounts", func() {
			s := NewSources()
			Expect(s.AddForAccount(NewAccountSourceDescription(shared, "a-only", "0.1.0", accA), source, accA)).To(Succeed())

			_, err := s.ClientByAccount(accB, shared)
			Expect(err).To(HaveOccurred())
			_, err = s.DescriptionByAccount(accB, shared)
			Expect(err).To(HaveOccurred())

			_, err = s.ClientByAccount(accA, shared)
			Expect(err).ToNot(HaveOccurred())
			desc, err := s.DescriptionByAccount(accA, shared)
			Expect(err).ToNot(HaveOccurred())
			Expect(desc.Name).To(Equal("a-only"))
		})

		It("RemoveByAccount only removes the owning account's source", func() {
			s := NewSources()
			Expect(s.AddForAccount(NewAccountSourceDescription(shared, "a-only", "0.1.0", accA), source, accA)).To(Succeed())

			Expect(s.RemoveByAccount(accB, shared)).ToNot(Succeed())
			_, err := s.ClientByAccount(accA, shared)
			Expect(err).ToNot(HaveOccurred())

			Expect(s.RemoveByAccount(accA, shared)).To(Succeed())
			_, err = s.ClientByAccount(accA, shared)
			Expect(err).To(HaveOccurred())
		})

		It("GetAccountID returns the owning account", func() {
			s := NewSources()
			Expect(s.AddForAccount(NewAccountSourceDescription(shared, "a-only", "0.1.0", accA), source, accA)).To(Succeed())

			owner, err := s.GetAccountID(shared)
			Expect(err).ToNot(HaveOccurred())
			Expect(owner).To(Equal(accA))

			_, err = s.GetAccountID(SourceID(uuid.New()))
			Expect(err).To(HaveOccurred())
		})
	})
})

type testSource uuid.UUID

func (testSource) ConnectOAuthForAccount(accountID models.AccID, code string) error {
	panic("implement me")
}

func (testSource) ConnectedForAccount(accountID models.AccID) bool {
	panic("implement me")
}

func (testSource) RecipesForAccount(accountID models.AccID) recipes.Recipes {
	panic("implement me")
}

func (testSource) DisconnectAccount(accountID models.AccID) error {
	panic("implement me")
}

func (testSource) RefreshForAccount(accountID models.AccID) error {
	panic("implement me")
}

func (testSource) ExportRecipesForAccount(accountID models.AccID, recipes []*models.Recipe) (int, error) {
	panic("implement me")
}
