// SPDX-License-Identifier: MIT

package sources

import (
	"errors"
	"sync"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
	"github.com/ottenwbe/recipes-manager/models"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeRecipes is a minimal in-memory recipes.Recipes implementation
type fakeRecipes struct {
	list     []*models.Recipe
	pictures map[models.RecipeID]map[string]*models.RecipePicture
}

func (f *fakeRecipes) List() []*models.Recipe { return f.list }
func (f *fakeRecipes) ListByOwner(owner models.AccID) []*models.Recipe {
	var out []*models.Recipe
	for _, r := range f.list {
		if r.Owner == owner {
			out = append(out, r)
		}
	}
	return out
}
func (f *fakeRecipes) IDs(*models.RecipeSearchFilter) models.RecipeList { return models.RecipeList{} }
func (f *fakeRecipes) IDsAccessible(*models.RecipeSearchFilter, models.AccID) models.RecipeList {
	return models.RecipeList{}
}
func (f *fakeRecipes) ListAccessible(models.AccID) []*models.Recipe { return f.list }
func (f *fakeRecipes) ListPublic() []*models.Recipe                 { return f.list }
func (f *fakeRecipes) RandomAccessible(models.AccID) *models.Recipe {
	if len(f.list) == 0 {
		return models.NewInvalidRecipe()
	}
	return f.list[0]
}
func (f *fakeRecipes) Num() int64 { return int64(len(f.list)) }
func (f *fakeRecipes) Get(id models.RecipeID) *models.Recipe {
	for _, r := range f.list {
		if r.ID == id {
			return r
		}
	}
	return nil
}
func (f *fakeRecipes) GetByName(name string) (*models.Recipe, error) { return nil, errors.New("nf") }
func (f *fakeRecipes) Picture(id models.RecipeID, name string) *models.RecipePicture {
	if pics, ok := f.pictures[id]; ok {
		return pics[name]
	}
	return nil
}
func (f *fakeRecipes) Pictures(id models.RecipeID) map[string]*models.RecipePicture {
	return f.pictures[id]
}
func (f *fakeRecipes) Random() *models.Recipe             { return nil }
func (f *fakeRecipes) Insert(recipe *models.Recipe) error { return errors.New("not supported") }
func (f *fakeRecipes) Update(id models.RecipeID, recipe *models.Recipe) error {
	return errors.New("not supported")
}
func (f *fakeRecipes) UpdateByOwner(models.RecipeID, models.AccID, *models.Recipe) error {
	return errors.New("not supported")
}
func (f *fakeRecipes) AddPicture(pic *models.RecipePicture) error        { return nil }
func (f *fakeRecipes) Remove(id models.RecipeID) error                   { return nil }
func (f *fakeRecipes) RemoveByOwner(models.RecipeID, models.AccID) error { return nil }
func (f *fakeRecipes) RemoveByName(name string) error                    { return nil }
func (f *fakeRecipes) DeleteRecipesByOwner(owner models.AccID) error {
	// Filter out recipes owned by the specified owner
	var remaining []*models.Recipe
	for _, r := range f.list {
		if r.Owner != owner {
			remaining = append(remaining, r)
		}
	}
	f.list = remaining
	return nil
}

// fakeSourceClient implements SourceClient with controllable per-account state
type fakeSourceClient struct {
	recipesForAccount map[models.AccID]*fakeRecipes
	refreshed         []models.AccID
	mu                sync.Mutex
}

func newFakeSourceClient() *fakeSourceClient {
	return &fakeSourceClient{recipesForAccount: make(map[models.AccID]*fakeRecipes)}
}

func (f *fakeSourceClient) ConnectOAuthForAccount(accountID models.AccID, code string) error {
	return nil
}
func (f *fakeSourceClient) ConnectedForAccount(accountID models.AccID) bool {
	_, ok := f.recipesForAccount[accountID]
	return ok
}
func (f *fakeSourceClient) RecipesForAccount(accountID models.AccID) recipes.Recipes {
	if r, ok := f.recipesForAccount[accountID]; ok {
		return r
	}
	return nil
}
func (f *fakeSourceClient) DisconnectAccount(accountID models.AccID) error {
	delete(f.recipesForAccount, accountID)
	return nil
}
func (f *fakeSourceClient) RefreshForAccount(accountID models.AccID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refreshed = append(f.refreshed, accountID)
	return nil
}
func (f *fakeSourceClient) ExportRecipesForAccount(accountID models.AccID, rs []*models.Recipe) (int, error) {
	return 0, errors.New(models.NotSupportedError + ": export")
}

// fakeRecipeDB implements recipes.RecipeDB in memory
type fakeRecipeDB struct {
	recipes  map[models.RecipeID]*models.Recipe
	pictures []*models.RecipePicture
}

func newFakeRecipeDB() *fakeRecipeDB {
	return &fakeRecipeDB{recipes: make(map[models.RecipeID]*models.Recipe)}
}

func (f *fakeRecipeDB) Close() error { return nil }
func (f *fakeRecipeDB) Ping() error  { return nil }
func (f *fakeRecipeDB) Clear()       { f.recipes = make(map[models.RecipeID]*models.Recipe) }
func (f *fakeRecipeDB) List() []*models.Recipe {
	var out []*models.Recipe
	for _, r := range f.recipes {
		out = append(out, r)
	}
	return out
}
func (f *fakeRecipeDB) ListByOwner(owner models.AccID) []*models.Recipe {
	var out []*models.Recipe
	for _, r := range f.recipes {
		if r.Owner == owner {
			out = append(out, r)
		}
	}
	return out
}
func (f *fakeRecipeDB) IDs(*models.RecipeSearchFilter) models.RecipeList { return models.RecipeList{} }
func (f *fakeRecipeDB) IDsAccessible(*models.RecipeSearchFilter, models.AccID) models.RecipeList {
	return models.RecipeList{}
}
func (f *fakeRecipeDB) ListAccessible(models.AccID) []*models.Recipe {
	out := make([]*models.Recipe, 0, len(f.recipes))
	for _, r := range f.recipes {
		out = append(out, r)
	}
	return out
}
func (f *fakeRecipeDB) ListPublic() []*models.Recipe { return f.ListAccessible(models.AccID{}) }
func (f *fakeRecipeDB) RandomAccessible(models.AccID) *models.Recipe {
	for _, r := range f.recipes {
		return r
	}
	return models.NewInvalidRecipe()
}
func (f *fakeRecipeDB) Num() int64 { return int64(len(f.recipes)) }
func (f *fakeRecipeDB) Get(id models.RecipeID) *models.Recipe {
	if r, ok := f.recipes[id]; ok {
		return r
	}
	return nil
}
func (f *fakeRecipeDB) GetByName(name string) (*models.Recipe, error) {
	return nil, errors.New("not found")
}
func (f *fakeRecipeDB) Picture(id models.RecipeID, name string) *models.RecipePicture { return nil }
func (f *fakeRecipeDB) Pictures(id models.RecipeID) map[string]*models.RecipePicture {
	return nil
}
func (f *fakeRecipeDB) Random() *models.Recipe { return nil }
func (f *fakeRecipeDB) Insert(recipe *models.Recipe) error {
	if _, exists := f.recipes[recipe.ID]; exists {
		return errors.New("duplicate id")
	}
	cp := *recipe
	f.recipes[recipe.ID] = &cp
	return nil
}
func (f *fakeRecipeDB) Update(id models.RecipeID, recipe *models.Recipe) error {
	if _, exists := f.recipes[id]; !exists {
		return errors.New("not found")
	}
	cp := *recipe
	f.recipes[id] = &cp
	return nil
}
func (f *fakeRecipeDB) UpdateByOwner(id models.RecipeID, owner models.AccID, recipe *models.Recipe) error {
	existing, exists := f.recipes[id]
	if !exists || existing.Owner != owner {
		return recipes.ErrNotFoundOrNotOwned
	}
	cp := *recipe
	f.recipes[id] = &cp
	return nil
}
func (f *fakeRecipeDB) AddPicture(pic *models.RecipePicture) error {
	f.pictures = append(f.pictures, pic)
	return nil
}
func (f *fakeRecipeDB) Remove(id models.RecipeID) error {
	delete(f.recipes, id)
	return nil
}
func (f *fakeRecipeDB) RemoveByOwner(id models.RecipeID, owner models.AccID) error {
	if r, ok := f.recipes[id]; ok && r.Owner == owner {
		delete(f.recipes, id)
	}
	return nil
}
func (f *fakeRecipeDB) RemoveByName(name string) error { return nil }
func (f *fakeRecipeDB) DeleteRecipesByOwner(owner models.AccID) error {
	// Filter out recipes owned by the specified owner
	for id, r := range f.recipes {
		if r.Owner == owner {
			delete(f.recipes, id)
		}
	}
	return nil
}

var _ = Describe("SyncService", func() {
	var (
		repo    *mockAccountSourceRepository
		sources Sources
		client  *fakeSourceClient
		db      *fakeRecipeDB
		service *SyncService
		accID   = models.AccID(uuid.New())
		srcID   string
	)

	BeforeEach(func() {
		repo = newMockAccountSourceRepository()
		sources = NewSources()
		client = newFakeSourceClient()
		db = newFakeRecipeDB()
		service = NewSyncService(repo, sources, db)

		// Register an account source mapping + matching client
		srcID = uuid.New().String()
		as := &models.AccountSource{
			ID:         models.AccID(uuid.New()),
			AccountID:  accID,
			SourceID:   srcID,
			Type:       models.GoogleDriveSource,
			Enabled:    true,
			SyncStatus: models.SyncStatusUnknown,
		}
		Expect(repo.CreateAccountSource(as)).To(Succeed())

		sid, err := SourceIDFromString(srcID)
		Expect(err).ToNot(HaveOccurred())
		Expect(sources.AddForAccount(NewAccountSourceDescription(sid, "drive", "0.1.0", accID), client, accID)).To(Succeed())
	})

	It("syncs recipes, assigns ownership to the account and returns the count", func() {
		client.recipesForAccount[accID] = &fakeRecipes{list: []*models.Recipe{
			{ID: models.NewRecipeID(), Name: "r1", Servings: 1},
			{ID: models.NewRecipeID(), Name: "r2", Servings: 1},
		}}

		count, err := service.SyncWithCount(accID, srcID)
		Expect(err).ToNot(HaveOccurred())
		Expect(count).To(Equal(2))

		for _, r := range db.List() {
			Expect(r.Owner).To(Equal(accID))
		}

		// token refresh was attempted, status is synced
		Expect(client.refreshed).To(ContainElement(accID))
		as, err := repo.GetAccountSource(accID, srcID)
		Expect(err).ToNot(HaveOccurred())
		Expect(as.SyncStatus).To(Equal(models.SyncStatusSynced))
	})

	It("fails when the source is disabled", func() {
		as, _ := repo.GetAccountSource(accID, srcID)
		as.Enabled = false
		Expect(repo.UpdateAccountSource(as)).To(Succeed())

		_, err := service.SyncWithCount(accID, srcID)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("disabled"))
	})

	It("fails for an unknown source", func() {
		_, err := service.SyncWithCount(accID, uuid.New().String())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("not found"))
	})

	It("fails when the account has no connected client", func() {
		_, err := service.SyncWithCount(accID, srcID)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("not connected"))

		as, _ := repo.GetAccountSource(accID, srcID)
		Expect(as.SyncStatus).To(Equal(models.SyncStatusError))
	})

	It("never overwrites a recipe owned by another account", func() {
		foreignID := models.NewRecipeID()
		db.recipes[foreignID] = &models.Recipe{ID: foreignID, Name: "foreign", Owner: models.AccID(uuid.New())}

		client.recipesForAccount[accID] = &fakeRecipes{list: []*models.Recipe{
			{ID: foreignID, Name: "attempted overwrite"},
		}}

		count, err := service.SyncWithCount(accID, srcID)
		Expect(err).ToNot(HaveOccurred())
		Expect(count).To(Equal(0))
		Expect(db.recipes[foreignID].Name).To(Equal("foreign"))
		Expect(db.recipes[foreignID].Owner).ToNot(Equal(accID))
	})

	It("rejects overlapping syncs for the same account-source", func() {
		client.recipesForAccount[accID] = &fakeRecipes{list: []*models.Recipe{{ID: models.NewRecipeID(), Name: "r", Servings: 1}}}

		// simulate an in-progress sync
		service.activeSyncsMu.Lock()
		service.activeSyncs[uuid.UUID(accID).String()+"-"+srcID] = true
		service.activeSyncsMu.Unlock()

		_, err := service.SyncWithCount(accID, srcID)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("already in progress"))
	})

	It("rate limits repeated manual syncs", func() {
		client.recipesForAccount[accID] = &fakeRecipes{list: []*models.Recipe{{ID: models.NewRecipeID(), Name: "r", Servings: 1}}}

		_, err := service.SyncWithCount(accID, srcID)
		Expect(err).ToNot(HaveOccurred())

		_, err = service.SyncWithCount(accID, srcID)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("rate limit"))
		Expect(err.Error()).To(ContainSubstring("please wait"))

		var rlErr *RateLimitError
		Expect(errors.As(err, &rlErr)).To(BeTrue())
		Expect(errors.Is(err, ErrRateLimited)).To(BeTrue())
		Expect(rlErr.RetryAfter).To(BeNumerically(">", 0))
	})

	It("records failures separately from successes so a failed sync does not consume the hourly slot", func() {
		// no recipes for the account -> the sync fails
		delete(client.recipesForAccount, accID)

		_, err := service.SyncWithCount(accID, srcID)
		Expect(err).To(HaveOccurred())

		key := uuid.UUID(accID).String() + "-" + srcID
		service.syncRateLimiter.mu.Lock()
		_, hasFailure := service.syncRateLimiter.lastFailure[key]
		_, hasSuccess := service.syncRateLimiter.lastSuccess[key]
		service.syncRateLimiter.mu.Unlock()

		// A failure must only trigger the short backoff, not the hourly cooldown
		Expect(hasFailure).To(BeTrue())
		Expect(hasSuccess).To(BeFalse())
	})
})
