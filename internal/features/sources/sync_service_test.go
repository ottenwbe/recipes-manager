// SPDX-License-Identifier: MIT

package sources

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
	"github.com/ottenwbe/recipes-manager/models"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeRecipes is a minimal in-memory SourceRecipes implementation
type fakeRecipes struct {
	list     []*models.Recipe
	pictures map[models.RecipeID]map[string]*models.RecipePicture
}

func (f *fakeRecipes) List() []*models.Recipe { return f.list }
func (f *fakeRecipes) Num() int64             { return int64(len(f.list)) }
func (f *fakeRecipes) Pictures(id models.RecipeID) map[string]*models.RecipePicture {
	return f.pictures[id]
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
func (f *fakeSourceClient) RecipesForAccount(accountID models.AccID) SourceRecipes {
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

// fakeRecipeStore implements recipes.RecipeStore in memory
type fakeRecipeStore struct {
	recipes  map[models.RecipeID]*models.Recipe
	pictures []*models.RecipePicture
}

func newFakeRecipeDB() *fakeRecipeStore {
	return &fakeRecipeStore{recipes: make(map[models.RecipeID]*models.Recipe)}
}

func (f *fakeRecipeStore) Close() error { return nil }
func (f *fakeRecipeStore) Ping() error  { return nil }
func (f *fakeRecipeStore) Clear(ctx context.Context) {
	f.recipes = make(map[models.RecipeID]*models.Recipe)
}

// accessible returns true if the recipe is visible to the given account
// (public or owned); mirrors the Mongo visibility semantics
func (f *fakeRecipeStore) accessible(r *models.Recipe, owner models.AccID) bool {
	return r.Visibility != models.VisibilityPrivate || r.Owner == owner
}

func (f *fakeRecipeStore) List(ctx context.Context, owner models.AccID) []*models.Recipe {
	var out []*models.Recipe
	for _, r := range f.recipes {
		if f.accessible(r, owner) {
			out = append(out, r)
		}
	}
	return out
}
func (f *fakeRecipeStore) ListByOwner(ctx context.Context, owner models.AccID) []*models.Recipe {
	var out []*models.Recipe
	for _, r := range f.recipes {
		if r.Owner == owner {
			out = append(out, r)
		}
	}
	return out
}
func (f *fakeRecipeStore) IDs(ctx context.Context, filterQuery *models.RecipeSearchFilter, owner models.AccID) models.RecipeList {
	result := make([]string, 0)
	for _, r := range f.recipes {
		if f.accessible(r, owner) {
			result = append(result, r.ID.String())
		}
	}
	return models.RecipeList{Recipes: result}
}
func (f *fakeRecipeStore) Random(ctx context.Context, owner models.AccID) *models.Recipe {
	for _, r := range f.recipes {
		if f.accessible(r, owner) {
			return r
		}
	}
	return models.NewInvalidRecipe()
}
func (f *fakeRecipeStore) Num(ctx context.Context, owner models.AccID) int64 {
	var num int64
	for _, r := range f.recipes {
		if f.accessible(r, owner) {
			num++
		}
	}
	return num
}
func (f *fakeRecipeStore) NumByOwner(ctx context.Context, owner models.AccID) int64 {
	var num int64
	for _, r := range f.recipes {
		if r.Owner == owner {
			num++
		}
	}
	return num
}
func (f *fakeRecipeStore) Get(ctx context.Context, id models.RecipeID, owner models.AccID) *models.Recipe {
	if r, ok := f.recipes[id]; ok && f.accessible(r, owner) {
		return r
	}
	return models.NewInvalidRecipe()
}
func (f *fakeRecipeStore) GetByOwner(ctx context.Context, id models.RecipeID, owner models.AccID) *models.Recipe {
	if r, ok := f.recipes[id]; ok && r.Owner == owner {
		return r
	}
	return models.NewInvalidRecipe()
}
func (f *fakeRecipeStore) Picture(ctx context.Context, id models.RecipeID, name string, owner models.AccID) *models.RecipePicture {
	return models.NewInvalidRecipePicture()
}
func (f *fakeRecipeStore) Pictures(ctx context.Context, id models.RecipeID, owner models.AccID) map[string]*models.RecipePicture {
	return make(map[string]*models.RecipePicture)
}
func (f *fakeRecipeStore) Insert(ctx context.Context, recipe *models.Recipe) error {
	if _, exists := f.recipes[recipe.ID]; exists {
		return errors.New("duplicate id")
	}
	cp := *recipe
	f.recipes[recipe.ID] = &cp
	return nil
}
func (f *fakeRecipeStore) UpdateByOwner(ctx context.Context, id models.RecipeID, owner models.AccID, recipe *models.Recipe) error {
	existing, exists := f.recipes[id]
	if !exists || existing.Owner != owner {
		return recipes.ErrNotFoundOrNotOwned
	}
	cp := *recipe
	f.recipes[id] = &cp
	return nil
}
func (f *fakeRecipeStore) AddPicture(ctx context.Context, pic *models.RecipePicture, owner models.AccID) error {
	if r, exists := f.recipes[pic.ID]; !exists || r.Owner != owner {
		return recipes.ErrNotFoundOrNotOwned
	}
	f.pictures = append(f.pictures, pic)
	return nil
}
func (f *fakeRecipeStore) RemoveByOwner(ctx context.Context, id models.RecipeID, owner models.AccID) error {
	if r, ok := f.recipes[id]; ok && r.Owner == owner {
		delete(f.recipes, id)
	}
	return nil
}
func (f *fakeRecipeStore) RemoveAllByOwner(ctx context.Context, owner models.AccID) error {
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
		db      *fakeRecipeStore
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

		count, err := service.SyncWithCount(context.Background(), accID, srcID)
		Expect(err).ToNot(HaveOccurred())
		Expect(count).To(Equal(2))

		for _, r := range db.ListByOwner(context.Background(), accID) {
			Expect(r.Owner).To(Equal(accID))
		}

		// token refresh was attempted, status is synced, operation is import
		Expect(client.refreshed).To(ContainElement(accID))
		as, err := repo.GetAccountSource(accID, srcID)
		Expect(err).ToNot(HaveOccurred())
		Expect(as.SyncStatus).To(Equal(models.SyncStatusSynced))
		Expect(as.LastSyncOperation).To(Equal(models.SyncOperationImport))
	})

	It("skips invalid recipes and pictures instead of failing the sync", func() {
		valid := &models.Recipe{ID: models.NewRecipeID(), Name: "ok", Servings: 1}
		invalid := &models.Recipe{ID: models.NewRecipeID(), Name: "", Servings: 1} // empty name
		client.recipesForAccount[accID] = &fakeRecipes{
			list: []*models.Recipe{valid, invalid},
			pictures: map[models.RecipeID]map[string]*models.RecipePicture{
				valid.ID: {
					"good": {ID: valid.ID, Name: "good", Picture: "base64"},
					strings.Repeat("a", models.MaxPictureNameLength+1): {ID: valid.ID, Name: strings.Repeat("a", models.MaxPictureNameLength+1), Picture: "base64"},
				},
			},
		}

		count, err := service.SyncWithCount(context.Background(), accID, srcID)
		Expect(err).ToNot(HaveOccurred())
		Expect(count).To(Equal(1))

		owned := db.ListByOwner(context.Background(), accID)
		Expect(owned).To(HaveLen(1))
		Expect(owned[0].Name).To(Equal("ok"))
		Expect(db.pictures).To(HaveLen(1))
		Expect(db.pictures[0].Name).To(Equal("good"))
	})

	It("fails when the source is disabled", func() {
		as, _ := repo.GetAccountSource(accID, srcID)
		as.Enabled = false
		Expect(repo.UpdateAccountSource(as)).To(Succeed())

		_, err := service.SyncWithCount(context.Background(), accID, srcID)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("disabled"))
	})

	It("fails for an unknown source", func() {
		_, err := service.SyncWithCount(context.Background(), accID, uuid.New().String())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("not found"))
	})

	It("fails when the account has no connected client", func() {
		_, err := service.SyncWithCount(context.Background(), accID, srcID)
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

		count, err := service.SyncWithCount(context.Background(), accID, srcID)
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

		_, err := service.SyncWithCount(context.Background(), accID, srcID)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("already in progress"))
	})

	It("rate limits repeated manual syncs", func() {
		client.recipesForAccount[accID] = &fakeRecipes{list: []*models.Recipe{{ID: models.NewRecipeID(), Name: "r", Servings: 1}}}

		_, err := service.SyncWithCount(context.Background(), accID, srcID)
		Expect(err).ToNot(HaveOccurred())

		_, err = service.SyncWithCount(context.Background(), accID, srcID)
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

		_, err := service.SyncWithCount(context.Background(), accID, srcID)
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
