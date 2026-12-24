// SPDX-License-Identifier: MIT

package recipes

import (
	"context"
	"errors"
	"fmt"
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
		Visibility:  models.VisibilityPublic,
	}
}

// fakeStore implements RecipeStore by embedding the interface (unimplemented
// methods panic if called) and overriding only what Create/Update touch.
type fakeStore struct {
	RecipeStore
	byOwner   map[models.RecipeID]*models.Recipe
	inserted  *models.Recipe
	updated   *models.Recipe
	insertErr error
}

func newFakeStore(existing ...*models.Recipe) *fakeStore {
	f := &fakeStore{byOwner: map[models.RecipeID]*models.Recipe{}}
	for _, r := range existing {
		f.byOwner[r.ID] = r
	}
	return f
}

func (f *fakeStore) GetByOwner(ctx context.Context, id models.RecipeID, owner models.AccID) *models.Recipe {
	if r, ok := f.byOwner[id]; ok && r.Owner == owner {
		return r
	}
	return models.NewInvalidRecipe()
}

func (f *fakeStore) Insert(ctx context.Context, recipe *models.Recipe) error {
	f.inserted = recipe
	return f.insertErr
}

func (f *fakeStore) UpdateByOwner(ctx context.Context, id models.RecipeID, owner models.AccID, recipe *models.Recipe) error {
	if r, ok := f.byOwner[id]; !ok || r.Owner != owner {
		return ErrNotFoundOrNotOwned
	}
	f.updated = recipe
	return nil
}

var _ = Describe("Validation Service", func() {

	Context("validateRecipe", func() {
		var svc *service

		BeforeEach(func() {
			svc = newService(nil, nil)
		})

		It("accepts a valid recipe", func() {
			Expect(svc.validateRecipe(validRecipe())).To(BeNil())
		})

		It("accepts the boundary servings values 1 and 100", func() {
			recipe := validRecipe()
			recipe.Servings = models.MinServings
			Expect(svc.validateRecipe(recipe)).To(BeNil())
			recipe.Servings = models.MaxServings
			Expect(svc.validateRecipe(recipe)).To(BeNil())
		})

		It("rejects a name that is too long", func() {
			recipe := validRecipe()
			recipe.Name = strings.Repeat("a", models.MaxRecipeNameLength+1)
			Expect(svc.validateRecipe(recipe)).To(Equal(server.H{
				"error": fmt.Sprintf("recipe name too long (max %d characters)", models.MaxRecipeNameLength),
			}))
		})

		It("rejects a description that is too long", func() {
			recipe := validRecipe()
			recipe.Description = strings.Repeat("a", models.MaxRecipeDescLength+1)
			Expect(svc.validateRecipe(recipe)).To(Equal(server.H{
				"error": fmt.Sprintf("recipe description too long (max %d characters)", models.MaxRecipeDescLength),
			}))
		})

		It("rejects servings below 1", func() {
			recipe := validRecipe()
			recipe.Servings = models.MinServings - 1
			Expect(svc.validateRecipe(recipe)).To(Equal(server.H{
				"error": "servings must be between 1 and 100",
			}))
		})

		It("rejects servings above 100", func() {
			recipe := validRecipe()
			recipe.Servings = models.MaxServings + 1
			Expect(svc.validateRecipe(recipe)).To(Equal(server.H{
				"error": "servings must be between 1 and 100",
			}))
		})

		It("rejects an empty name", func() {
			recipe := validRecipe()
			recipe.Name = ""
			Expect(svc.validateRecipe(recipe)).To(Equal(server.H{
				"error": "recipe name is required",
			}))
		})

		It("rejects an invalid visibility value", func() {
			recipe := validRecipe()
			recipe.Visibility = "bogus"
			Expect(svc.validateRecipe(recipe)).To(Equal(server.H{
				"error": "invalid visibility value",
			}))
		})

		It("accepts public and private visibility", func() {
			recipe := validRecipe()
			recipe.Visibility = models.VisibilityPrivate
			Expect(svc.validateRecipe(recipe)).To(BeNil())
		})
	})

	Context("Create", func() {
		acc := &models.Account{ID: models.AccID(uuid.New()), Name: "Alice"}

		It("stamps id, owner and owner name, defaults visibility and inserts", func() {
			store := newFakeStore()
			svc := newService(store, nil)
			recipe := validRecipe()
			recipe.ID = models.NewRecipeID() // client-provided ID must be overridden

			Expect(svc.Create(context.Background(), acc, recipe)).To(Succeed())

			Expect(store.inserted).To(Equal(recipe))
			Expect(recipe.ID).ToNot(Equal(models.InvalidRecipeID()))
			Expect(recipe.Owner).To(Equal(acc.ID))
			Expect(recipe.OwnerName).To(Equal("Alice"))
			Expect(recipe.Visibility).To(Equal(models.VisibilityPublic))
		})

		It("returns a validation error and does not insert for an invalid payload", func() {
			store := newFakeStore()
			svc := newService(store, nil)
			recipe := validRecipe()
			recipe.Servings = models.MinServings - 1

			err := svc.Create(context.Background(), acc, recipe)

			var ve *validationError
			Expect(errors.As(err, &ve)).To(BeTrue())
			Expect(ve.body).To(Equal(server.H{"error": "servings must be between 1 and 100"}))
			Expect(store.inserted).To(BeNil())
		})

		It("propagates the store error", func() {
			store := newFakeStore()
			store.insertErr = errors.New("db down")
			svc := newService(store, nil)

			Expect(svc.Create(context.Background(), acc, validRecipe())).To(MatchError("db down"))
		})
	})

	Context("Update", func() {
		acc := &models.Account{ID: models.AccID(uuid.New()), Name: "Alice"}

		It("stamps the authoritative id and the existing owner, then updates", func() {
			existing := &models.Recipe{ID: models.NewRecipeID(), Owner: acc.ID, Servings: 2}
			store := newFakeStore(existing)
			svc := newService(store, nil)
			recipe := validRecipe()
			recipe.Owner = models.AccID(uuid.New()) // must be overridden with the existing owner

			Expect(svc.Update(context.Background(), acc, existing.ID, recipe)).To(Succeed())

			Expect(store.updated).To(Equal(recipe))
			Expect(recipe.ID).To(Equal(existing.ID))
			Expect(recipe.Owner).To(Equal(acc.ID))
		})

		It("returns ErrNotFoundOrNotOwned for a missing or foreign recipe", func() {
			store := newFakeStore()
			svc := newService(store, nil)

			err := svc.Update(context.Background(), acc, models.NewRecipeID(), validRecipe())

			Expect(errors.Is(err, ErrNotFoundOrNotOwned)).To(BeTrue())
			Expect(store.updated).To(BeNil())
		})

		It("rejects an invalid visibility value", func() {
			existing := &models.Recipe{ID: models.NewRecipeID(), Owner: acc.ID, Servings: 2}
			store := newFakeStore(existing)
			svc := newService(store, nil)
			recipe := validRecipe()
			recipe.Visibility = "bogus"

			err := svc.Update(context.Background(), acc, existing.ID, recipe)

			var ve *validationError
			Expect(errors.As(err, &ve)).To(BeTrue())
			Expect(store.updated).To(BeNil())
		})
	})

	Context("scaleToServings", func() {
		It("scales the recipe when servings is positive", func() {
			svc := newService(nil, nil)
			recipe := &models.Recipe{
				Servings:    2,
				Ingredients: []models.Ingredients{{Name: "flour", Amount: 100, Unit: "g"}},
			}

			svc.scaleToServings(recipe, 4)

			Expect(recipe.Servings).To(Equal(int8(4)))
			Expect(recipe.Ingredients[0].Amount).To(Equal(200.0))
		})

		It("leaves the recipe unchanged for non-positive servings", func() {
			svc := newService(nil, nil)
			recipe := &models.Recipe{
				Servings:    2,
				Ingredients: []models.Ingredients{{Name: "flour", Amount: 100, Unit: "g"}},
			}

			svc.scaleToServings(recipe, 0)
			svc.scaleToServings(recipe, -1)

			Expect(recipe.Servings).To(Equal(int8(2)))
			Expect(recipe.Ingredients[0].Amount).To(Equal(100.0))
		})
	})

	Context("populateOwnerName", func() {
		ownerID := models.AccID(uuid.New())

		It("sets the owner name when the account exists", func() {
			repo := newStubAccountRepository(&models.Account{ID: ownerID, Name: "Alice"})
			svc := newService(nil, repo)
			recipe := &models.Recipe{Owner: ownerID}

			svc.populateOwnerName(recipe)

			Expect(recipe.OwnerName).To(Equal("Alice"))
		})

		It("does nothing for the nil-UUID (dev mode) owner", func() {
			repo := newStubAccountRepository()
			svc := newService(nil, repo)
			recipe := &models.Recipe{Owner: models.AccID(uuid.Nil)}

			svc.populateOwnerName(recipe)

			Expect(recipe.OwnerName).To(BeEmpty())
			Expect(repo.lookupCalls).To(Equal(0))
		})

		It("leaves the name empty when the account is not found", func() {
			repo := newStubAccountRepository()
			svc := newService(nil, repo)
			recipe := &models.Recipe{Owner: ownerID}

			svc.populateOwnerName(recipe)

			Expect(recipe.OwnerName).To(BeEmpty())
		})

		It("does nothing when no accounts repository is configured", func() {
			svc := newService(nil, nil)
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
			svc := newService(nil, repo)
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
			svc := newService(nil, repo)
			recipes := []*models.Recipe{{Owner: models.AccID(uuid.New())}}

			svc.populateOwnerNames(recipes)

			Expect(recipes[0].OwnerName).To(BeEmpty())
		})

		It("does nothing when no accounts repository is configured", func() {
			svc := newService(nil, nil)
			recipes := []*models.Recipe{{Owner: models.AccID(uuid.New())}}

			svc.populateOwnerNames(recipes)

			Expect(recipes[0].OwnerName).To(BeEmpty())
		})
	})
})
