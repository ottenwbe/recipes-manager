/*
 * MIT License  - see LICENSE file for details
 */

package sources

import (
	"github.com/google/uuid"
	"golang.org/x/oauth2"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
	"github.com/ottenwbe/recipes-manager/models"
)

var _ = Describe("sourceClient repository", func() {

	Context("Sources", func() {
		It("a sourceClient that has been added can be listed", func() {
			s := NewSources()
			var source testSource

			s.Add(NewSourceDescription(SourceID(uuid.New()), "test", "0.1.0", nil), source)
			testData, err := s.List()

			Expect(err).To(BeNil())
			Expect(len(testData)).To(Equal(1))
		})

		It("a sourceClient that has been added can be retrieved", func() {
			s := NewSources()
			var (
				source         testSource
				expectedSource = NewSourceDescription(SourceID(uuid.New()), "test", "0.1.0", nil)
			)

			s.Add(expectedSource, source)
			testData, err := s.Description(expectedSource.ID)

			Expect(err).To(BeNil())
			Expect(testData).To(Equal(expectedSource))
		})

		It("a sourceClient that has been added can be deleted", func() {
			s := NewSources()
			var (
				source         testSource
				expectedSource = NewSourceDescription(SourceID(uuid.New()), "test", "0.1.0", nil)
			)

			s.Add(expectedSource, source)
			s.Remove(expectedSource)
			testData, err := s.Description(expectedSource.ID)

			Expect(err).ToNot(BeNil())
			Expect(testData).To(Equal(NewInvalidSourceDescription()))
		})

		It("a sourceClient that has been added can be deleted (by id)", func() {
			s := NewSources()
			var (
				source         testSource
				expectedSource = NewSourceDescription(SourceID(uuid.New()), "test", "0.1.0", nil)
			)

			s.Add(expectedSource, source)
			s.RemoveByID(expectedSource.ID)
			testData, err := s.Description(expectedSource.ID)

			Expect(err).ToNot(BeNil())
			Expect(testData).To(Equal(NewInvalidSourceDescription()))
		})

	})

	Context("account-specific sources", func() {
		var (
			source testSource
			accA   = models.AccID(uuid.New())
			accB   = models.AccID(uuid.New())
			shared = SourceID(uuid.New()) // same source ID used globally and per account
		)

		BeforeEach(func() {
			source = testSource(uuid.New())
		})

		It("global and account sources with the same ID do not collide", func() {
			s := NewSources()
			globalDesc := NewSourceDescription(shared, "global", "0.1.0", nil)
			Expect(s.Add(globalDesc, source)).To(Succeed())
			Expect(s.AddForAccount(NewSourceDescription(shared, "account", "0.1.0", nil), source, accA)).To(Succeed())

			// global listing still only shows the global source
			globalList, err := s.List()
			Expect(err).ToNot(HaveOccurred())
			Expect(globalList).To(HaveLen(1))
			Expect(globalList[shared].Name).To(Equal("global"))

			// the account sees its own source (marked with the account) plus globals
			accountList, err := s.ListByAccount(accA)
			Expect(err).ToNot(HaveOccurred())
			Expect(accountList).To(HaveLen(1))
			Expect(accountList[shared].Name).To(Equal("account"))
			Expect(accountList[shared].AccountID).ToNot(BeNil())
			Expect(*accountList[shared].AccountID).To(Equal(accA))

			// another account sees only the global source
			otherList, err := s.ListByAccount(accB)
			Expect(err).ToNot(HaveOccurred())
			Expect(otherList).To(HaveLen(1))
			Expect(otherList[shared].Name).To(Equal("global"))
		})

		It("ListByAccount never returns another account's sources", func() {
			s := NewSources()
			Expect(s.AddForAccount(NewSourceDescription(shared, "a-only", "0.1.0", nil), source, accA)).To(Succeed())

			list, err := s.ListByAccount(accB)
			Expect(err).ToNot(HaveOccurred())
			Expect(list).To(BeEmpty())
		})

		It("ClientByAccount/DescriptionByAccount reject other accounts", func() {
			s := NewSources()
			Expect(s.AddForAccount(NewSourceDescription(shared, "a-only", "0.1.0", nil), source, accA)).To(Succeed())

			_, err := s.ClientByAccount(accB, shared)
			Expect(err).To(HaveOccurred())
			_, err = s.DescriptionByAccount(accB, shared)
			Expect(err).To(HaveOccurred())

			_, err = s.ClientByAccount(accA, shared)
			Expect(err).ToNot(HaveOccurred())
		})

		It("RemoveByAccount only removes the owning account's source", func() {
			s := NewSources()
			Expect(s.AddForAccount(NewSourceDescription(shared, "a-only", "0.1.0", nil), source, accA)).To(Succeed())

			Expect(s.RemoveByAccount(accB, shared)).ToNot(Succeed())
			_, err := s.ClientByAccount(accA, shared)
			Expect(err).ToNot(HaveOccurred())

			Expect(s.RemoveByAccount(accA, shared)).To(Succeed())
			_, err = s.ClientByAccount(accA, shared)
			Expect(err).To(HaveOccurred())
		})

		It("GetAccountID returns the owning account or zero for global", func() {
			s := NewSources()
			globalID := SourceID(uuid.New())
			Expect(s.Add(NewSourceDescription(globalID, "global", "0.1.0", nil), source)).To(Succeed())
			Expect(s.AddForAccount(NewSourceDescription(shared, "a-only", "0.1.0", nil), source, accA)).To(Succeed())

			owner, err := s.GetAccountID(shared)
			Expect(err).ToNot(HaveOccurred())
			Expect(owner).To(Equal(accA))

			owner, err = s.GetAccountID(globalID)
			Expect(err).ToNot(HaveOccurred())
			Expect(owner).To(Equal(models.AccID{}))
		})
	})
})

type testSource uuid.UUID

func (s testSource) OAuthLoginConfig() (*oauth2.Config, error) {
	panic("implement me")
}

func (testSource) Recipes() recipes.Recipes {
	panic("implement me")
}

func (testSource) Name() string {
	return "test sourceClient"
}

func (testSource) Version() string {
	return "1.1.1"
}

func (testSource) ConnectOAuth(code string) error {
	panic("implement me")
}

func (testSource) Connected() bool {
	panic("implement me")
}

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
