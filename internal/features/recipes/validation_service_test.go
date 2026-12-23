// SPDX-License-Identifier: MIT

package recipes

import (
	"errors"
	"strings"

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/models"
)

// stubAccountRepository is a minimal in-memory account.AccountRepository for
// service tests. It counts GetAccountByID calls so tests can assert that
// lookups are batched per unique owner.
type stubAccountRepository struct {
	byID        map[models.AccID]*models.Account
	lookupCalls int
}

func newStubAccountRepository(accounts ...*models.Account) *stubAccountRepository {
	stub := &stubAccountRepository{byID: map[models.AccID]*models.Account{}}
	for _, acc := range accounts {
		stub.byID[acc.ID] = acc
	}
	return stub
}

func (s *stubAccountRepository) FindAccount(email string) (*models.Account, error) {
	return nil, errors.New("not implemented")
}

func (s *stubAccountRepository) FindAccountByIdentity(issuer, subject string) (*models.Account, error) {
	return nil, errors.New("not implemented")
}

func (s *stubAccountRepository) FindAccountByEmail(email string) (*models.Account, error) {
	return nil, errors.New("not implemented")
}

func (s *stubAccountRepository) GetAccountByID(id models.AccID) (*models.Account, error) {
	s.lookupCalls++
	if acc, ok := s.byID[id]; ok {
		return acc, nil
	}
	return nil, errors.New("account not found")
}

func (s *stubAccountRepository) NewAccount(email string, accountType models.Type) (*models.Account, error) {
	return nil, errors.New("not implemented")
}

func (s *stubAccountRepository) NewAccountWithIdentity(email, issuer, subject string, accountType models.Type) (*models.Account, error) {
	return nil, errors.New("not implemented")
}

func (s *stubAccountRepository) UpdateAccount(account *models.Account) error {
	return errors.New("not implemented")
}

func (s *stubAccountRepository) DeleteAccountByID(id models.AccID) error {
	return errors.New("not implemented")
}

func (s *stubAccountRepository) DeleteAccountByName(email string) error {
	return errors.New("not implemented")
}

func validRecipe() *models.Recipe {
	return &models.Recipe{
		ID:          models.NewRecipeID(),
		Name:        "Test Recipe",
		Description: "Test Description",
		Servings:    4,
	}
}

var _ = Describe("Validation Service", func() {

	Context("validateRecipe", func() {
		var svc *validationService

		BeforeEach(func() {
			svc = newValidationService(nil, nil)
		})

		It("accepts a valid recipe", func() {
			Expect(svc.validateRecipe(validRecipe())).To(BeNil())
		})

		It("accepts the boundary servings values 1 and 100", func() {
			recipe := validRecipe()
			recipe.Servings = 1
			Expect(svc.validateRecipe(recipe)).To(BeNil())
			recipe.Servings = 100
			Expect(svc.validateRecipe(recipe)).To(BeNil())
		})

		It("rejects a name that is too long", func() {
			recipe := validRecipe()
			recipe.Name = strings.Repeat("a", MaxRecipeNameLength+1)
			Expect(svc.validateRecipe(recipe)).To(Equal(server.H{
				"error":      "recipe name too long",
				"max_length": MaxRecipeNameLength,
			}))
		})

		It("rejects a description that is too long", func() {
			recipe := validRecipe()
			recipe.Description = strings.Repeat("a", MaxRecipeDescLength+1)
			Expect(svc.validateRecipe(recipe)).To(Equal(server.H{
				"error":      "recipe description too long",
				"max_length": MaxRecipeDescLength,
			}))
		})

		It("rejects servings below 1", func() {
			recipe := validRecipe()
			recipe.Servings = 0
			Expect(svc.validateRecipe(recipe)).To(Equal(server.H{
				"error": "servings must be between 1 and 100",
			}))
		})

		It("rejects servings above 100", func() {
			recipe := validRecipe()
			recipe.Servings = 101
			Expect(svc.validateRecipe(recipe)).To(Equal(server.H{
				"error": "servings must be between 1 and 100",
			}))
		})
	})

	Context("populateOwnerName", func() {
		ownerID := models.AccID(uuid.New())

		It("sets the owner name when the account exists", func() {
			repo := newStubAccountRepository(&models.Account{ID: ownerID, Name: "Alice"})
			svc := newValidationService(nil, repo)
			recipe := &models.Recipe{Owner: ownerID}

			svc.populateOwnerName(recipe)

			Expect(recipe.OwnerName).To(Equal("Alice"))
		})

		It("does nothing for the nil-UUID (dev mode) owner", func() {
			repo := newStubAccountRepository()
			svc := newValidationService(nil, repo)
			recipe := &models.Recipe{Owner: models.AccID(uuid.Nil)}

			svc.populateOwnerName(recipe)

			Expect(recipe.OwnerName).To(BeEmpty())
			Expect(repo.lookupCalls).To(Equal(0))
		})

		It("leaves the name empty when the account is not found", func() {
			repo := newStubAccountRepository()
			svc := newValidationService(nil, repo)
			recipe := &models.Recipe{Owner: ownerID}

			svc.populateOwnerName(recipe)

			Expect(recipe.OwnerName).To(BeEmpty())
		})

		It("does nothing when no accounts repository is configured", func() {
			svc := newValidationService(nil, nil)
			recipe := &models.Recipe{Owner: ownerID}

			svc.populateOwnerName(recipe)

			Expect(recipe.OwnerName).To(BeEmpty())
		})
	})

	Context("populateOwnerNames", func() {
		It("populates all recipes and looks up each unique owner only once", func() {
			aliceID := models.AccID(uuid.New())
			bobID := models.AccID(uuid.New())
			repo := newStubAccountRepository(
				&models.Account{ID: aliceID, Name: "Alice"},
				&models.Account{ID: bobID, Name: "Bob"},
			)
			svc := newValidationService(nil, repo)
			recipes := []*models.Recipe{
				{Owner: aliceID},
				{Owner: bobID},
				{Owner: aliceID},                // duplicate owner must not trigger a second lookup
				{Owner: models.AccID(uuid.Nil)}, // dev-mode owner is skipped
			}

			svc.populateOwnerNames(recipes)

			Expect(recipes[0].OwnerName).To(Equal("Alice"))
			Expect(recipes[1].OwnerName).To(Equal("Bob"))
			Expect(recipes[2].OwnerName).To(Equal("Alice"))
			Expect(recipes[3].OwnerName).To(BeEmpty())
			Expect(repo.lookupCalls).To(Equal(2))
		})

		It("leaves names empty for unknown owners", func() {
			repo := newStubAccountRepository()
			svc := newValidationService(nil, repo)
			recipes := []*models.Recipe{{Owner: models.AccID(uuid.New())}}

			svc.populateOwnerNames(recipes)

			Expect(recipes[0].OwnerName).To(BeEmpty())
		})

		It("does nothing when no accounts repository is configured", func() {
			svc := newValidationService(nil, nil)
			recipes := []*models.Recipe{{Owner: models.AccID(uuid.New())}}

			svc.populateOwnerNames(recipes)

			Expect(recipes[0].OwnerName).To(BeEmpty())
		})
	})
})
