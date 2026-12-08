// SPDX-License-Identifier: MIT

package sources

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"sync"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/option"
)

// driveRecipes is a cache for recipes from Drive
type driveRecipes struct {
	driveService *drive.Service
	pictures     map[models.RecipeID]map[string]*models.RecipePicture
	recipes      []*models.Recipe
	initializer  sync.Once
}

func (r *driveRecipes) Find(search string) ([]*models.Recipe, error) {
	return nil, errors.New(models.NotSupportedError)
}

func newDriveRecipes(driveService *drive.Service) *driveRecipes {
	return &driveRecipes{
		driveService: driveService,
	}
}

func cacheDriveRecipesFromFiles(driveService *drive.Service, fileList *drive.FileList) ([]*models.Recipe, map[models.RecipeID]map[string]*models.RecipePicture) {
	resultRecipes := make([]*models.Recipe, 0)
	resultPictures := make(map[models.RecipeID]map[string]*models.RecipePicture)
	for _, file := range fileList.Files {
		htmlFile, err := downloadHTML(driveService, file.Id)
		if err != nil {
			log.WithError(err).Error("Could not download html...")
		} else {
			recipe, pictures, err := ParseRecipe(htmlFile, models.NewConsistentRecipeID(file.Id))
			if err != nil {
				log.WithError(err).Errorf("could not parse recipe")
			} else if recipe != nil {
				resultRecipes = append(resultRecipes, recipe)
				resultPictures = appendPictures(pictures, resultPictures, recipe.ID)
			}
		}
	}
	return resultRecipes, resultPictures
}

func (r *driveRecipes) Update(id models.RecipeID, recipe *models.Recipe) error {
	return errors.New(models.NotSupportedError)
}

func appendPictures(pictures map[string]*models.RecipePicture, resultPictures map[models.RecipeID]map[string]*models.RecipePicture, id models.RecipeID) map[models.RecipeID]map[string]*models.RecipePicture {
	for name, pic := range pictures {
		if _, ok := resultPictures[id]; !ok {
			resultPictures[id] = make(map[string]*models.RecipePicture)
		}
		resultPictures[id][name] = pic
	}
	return resultPictures
}

// Insert is not supported for Drive
func (r *driveRecipes) Insert(recipe *models.Recipe) error {
	return errors.New(models.NotSupportedError)
}

// Remove is not supported for Drive
func (r *driveRecipes) RemoveByName(name string) error {
	return errors.New(models.NotSupportedError)
}

func (r *driveRecipes) Remove(id models.RecipeID) error {
	return errors.New(models.NotSupportedError)
}

// Picture by ID and name
func (r *driveRecipes) Picture(id models.RecipeID, name string) *models.RecipePicture {
	r.ensureCache()
	if pic, ok := r.pictures[id][name]; ok {
		return pic
	}
	return nil
}

// Pictures of a given recipe
func (r *driveRecipes) Pictures(id models.RecipeID) map[string]*models.RecipePicture {
	r.ensureCache()
	if pics, ok := r.pictures[id]; ok {
		return pics
	}
	return nil
}

func (r *driveRecipes) ensureCache() {
	r.initializer.Do(func() {
		fileList, err := getRecipesList(r.driveService)
		if err != nil {
			log.WithError(err).Error("Could not list recipes from drive")
			r.recipes, r.pictures = []*models.Recipe{}, map[models.RecipeID]map[string]*models.RecipePicture{}
			return
		}
		r.recipes, r.pictures = cacheDriveRecipesFromFiles(r.driveService, fileList)
	})
}

// AddPicture is not supported for Drive
func (r *driveRecipes) AddPicture(pic *models.RecipePicture) error {
	return errors.New(models.NotSupportedError)
}

// GetByName is not supported for Drive
func (r *driveRecipes) GetByName(name string) (*models.Recipe, error) {
	return nil, errors.New(models.NotSupportedError)
}

// Get a recipe by ID
func (r *driveRecipes) Get(id models.RecipeID) *models.Recipe {
	r.ensureCache()
	for _, recipe := range r.recipes {
		if recipe.ID.String() == id.String() {
			return recipe
		}
	}
	return models.NewInvalidRecipe()
}

// Num recipes that are found in Drive
func (r *driveRecipes) Num() int64 {
	r.ensureCache()
	return int64(len(r.List()))
}

// Random recipe from Drive
func (r *driveRecipes) Random() *models.Recipe {
	r.ensureCache()
	list := r.List()
	if len(list) > 0 {
		nBig, err := rand.Int(rand.Reader, big.NewInt(int64(len(list))))
		if err != nil {
			log.WithError(err).Error("Could not generate random recipe")
			return models.NewInvalidRecipe()
		}
		return list[int(nBig.Int64())]
	}
	return models.NewInvalidRecipe()
}

// IDs returns a list of all recipe IDs
func (r *driveRecipes) IDs(*models.RecipeSearchFilter) models.RecipeList {
	r.ensureCache()
	recipeNames := make([]string, 0)
	for _, recipe := range r.List() {
		recipeNames = append(recipeNames, recipe.Name)
	}
	return models.RecipeList{Recipes: recipeNames}
}

// List all recipes
func (r *driveRecipes) List() []*models.Recipe {
	r.ensureCache()
	return r.recipes
}

// ListByOwner returns all recipes owned by the given account.
// Recipes from a Google Drive source are not owned by a local account,
// so this returns the matching subset of the cached recipes (usually empty).
func (r *driveRecipes) ListByOwner(owner models.AccID) []*models.Recipe {
	r.ensureCache()
	owned := make([]*models.Recipe, 0)
	for _, recipe := range r.recipes {
		if recipe.Owner == owner {
			owned = append(owned, recipe)
		}
	}
	return owned
}

// UpdateByOwner is not supported by the drive source
func (r *driveRecipes) UpdateByOwner(models.RecipeID, models.AccID, *models.Recipe) error {
	return errors.New(models.NotSupportedError)
}

// RemoveByOwner is not supported by the drive source
func (r *driveRecipes) RemoveByOwner(models.RecipeID, models.AccID) error {
	return errors.New(models.NotSupportedError)
}

// DeleteRecipesByOwner is not supported by the drive source
// (Drive recipes are read-only and not stored in our database)
func (r *driveRecipes) DeleteRecipesByOwner(owner models.AccID) error {
	return errors.New(models.NotSupportedError)
}

// ListAccessible returns all recipes accessible to the given user (public + user's private recipes)
// For Drive source, all recipes are considered public (from external sources)
func (r *driveRecipes) ListAccessible(owner models.AccID) []*models.Recipe {
	r.ensureCache()
	return r.recipes
}

// ListPublic returns all PUBLIC recipes
// For Drive source, all recipes are considered public
func (r *driveRecipes) ListPublic() []*models.Recipe {
	r.ensureCache()
	return r.recipes
}

// RandomAccessible returns a random recipe accessible to the given user
// For Drive source, returns a random recipe from the cache
func (r *driveRecipes) RandomAccessible(owner models.AccID) *models.Recipe {
	r.ensureCache()
	if len(r.recipes) == 0 {
		return models.NewInvalidRecipe()
	}
	// crypto/rand pick (gosec G404-safe); fall back to the first entry on error
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(r.recipes))))
	if err != nil {
		return r.recipes[0]
	}
	return r.recipes[n.Int64()]
}

// IDsAccessible returns recipe IDs accessible to the given user
// For Drive source, returns all recipe IDs
func (r *driveRecipes) IDsAccessible(filterQuery *models.RecipeSearchFilter, owner models.AccID) models.RecipeList {
	r.ensureCache()
	result := make([]string, 0)
	for _, recipe := range r.recipes {
		result = append(result, recipe.ID.String())
	}
	return models.RecipeList{Recipes: result}
}

const (
	// DriveEnabledCfg key for the configuration
	DriveEnabledCfg = "drive.enabled"
	// DriveConnectionSecretCfg key for the configuration
	DriveConnectionSecretCfg = "drive.connection.secret.file"
	// DriveRecipesFolderNameCfg key for the configuration
	DriveRecipesFolderNameCfg = "drive.recipes.folder"
	// LocalEnabledCfg key for the configuration
	LocalEnabledCfg = "local.enabled"
	// LocalDefaultDirectoryCfg key for the default local directory path
	LocalDefaultDirectoryCfg = "local.default.directory"
)

func init() {
	config.Config.SetDefault(DriveEnabledCfg, false)
	config.Config.SetDefault(DriveConnectionSecretCfg, "client_secret.json")
	config.Config.SetDefault(DriveRecipesFolderNameCfg, "Rezepte Test")
	config.Config.SetDefault(LocalEnabledCfg, true)
	config.Config.SetDefault(LocalDefaultDirectoryCfg, "data/local")
}

// DriveClient is handling the interaction with Drive.
// All connections are per-account (the old global connection was removed).
type DriveClient struct {
	accountRecipes map[models.AccID]recipes.Recipes
	accountTokens  map[models.AccID]*oauth2.Token
	mu             sync.Mutex
}

// ID of this SourceClient
func (c *DriveClient) ID() SourceID {
	id, err := uuid.Parse("9647df42-737e-412d-bfb6-0c95c71f8218")

	if err != nil {
		return SourceID(uuid.Nil)
	}

	return SourceID(id)
}

// Name of this SourceClient
func (c *DriveClient) Name() string {
	return "Google Drive SourceClient"
}

// Version of this SourceClient
func (c *DriveClient) Version() string {
	return "0.1.0"
}

// RecipesForAccount returns the recipes for a specific account,
// or nil if the account has no connected source
func (c *DriveClient) RecipesForAccount(accountID models.AccID) recipes.Recipes {
	c.mu.Lock()
	defer c.mu.Unlock()
	if recipes, ok := c.accountRecipes[accountID]; ok {
		return recipes
	}
	return nil
}

// RefreshForAccount refreshes the account's OAuth token when it is expired or
// invalid, persists it (encrypted) and updates the cached connection.
// Returns an error if the account has no connection at all.
func (c *DriveClient) RefreshForAccount(accountID models.AccID) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	tok, ok := c.accountTokens[accountID]
	if !ok || tok == nil {
		// Fall back to the persisted (encrypted) token file
		var err error
		tok, err = c.tokenFromFileForAccount(accountID)
		if err != nil {
			return fmt.Errorf("no connection for account: %w", err)
		}
	}

	if tok.Valid() {
		return nil // still valid
	}

	accountConfig, err := c.oAuthLoginConfigForAccount()
	if err != nil {
		return err
	}
	newTok, err := accountConfig.TokenSource(context.Background(), tok).Token()
	if err != nil {
		return fmt.Errorf("could not refresh token for account: %w", err)
	}
	if err := c.saveTokenForAccount(accountID, newTok); err != nil {
		return err
	}
	c.accountTokens[accountID] = newTok
	return c.configureDriveConnectionForAccount(accountConfig, accountID, newTok)
}

// ExportRecipesForAccount is not supported: the Google Drive source is
// read-only (recipes are imported from Drive documents, never written back),
// consistent with driveRecipes.Insert/Remove returning models.NotSupportedError.
func (c *DriveClient) ExportRecipesForAccount(accountID models.AccID, recipes []*models.Recipe) (int, error) {
	return 0, errors.New(models.NotSupportedError + ": export to Google Drive")
}

// DisconnectAccount revokes the account's token at Google and removes the
// connection (memory + token file) for the given account
func (c *DriveClient) DisconnectAccount(accountID models.AccID) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Revoke the token at the provider before dropping it locally (best effort)
	if tok, ok := c.accountTokens[accountID]; ok && tok != nil {
		if err := revokeOAuthToken(tok); err != nil {
			log.WithError(err).Warn("Could not revoke Drive token at Google; continuing with local disconnect")
		}
	}

	delete(c.accountRecipes, accountID)
	delete(c.accountTokens, accountID)

	// Remove the token file for this account
	err := os.Remove(c.tokenFileForAccount(accountID))
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	return nil
}

// OpenNewGoogleDriveConnection creates a DriveClient with empty per-account caches
func OpenNewGoogleDriveConnection() *DriveClient {
	return &DriveClient{
		accountRecipes: make(map[models.AccID]recipes.Recipes),
		accountTokens:  make(map[models.AccID]*oauth2.Token),
	}
}

// ConnectedForAccount returns true if there is a connection established to Drive for the given account
func (c *DriveClient) ConnectedForAccount(accountID models.AccID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.accountRecipes[accountID]
	return ok
}

// ConnectOAuthForAccount connects to Drive for a specific account using OAuth.
// Per-account connections use the minimal drive.file scope (data minimization)
// instead of the full Drive scope used by the global source.
func (c *DriveClient) ConnectOAuthForAccount(accountID models.AccID, code string) (err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	accountConfig, err := c.oAuthLoginConfigForAccount()
	if err != nil {
		return err
	}
	tok, err := c.getTokenForAccount(accountConfig, accountID, code)
	if err != nil {
		return err
	}
	return c.configureDriveConnectionForAccount(accountConfig, accountID, tok)
}

func (c *DriveClient) getTokenForAccount(accountConfig *oauth2.Config, accountID models.AccID, code string) (*oauth2.Token, error) {
	log.Debugf("Fetching token from google for account %s...", uuid.UUID(accountID).String())
	tok, err := accountConfig.Exchange(context.Background(), code)
	if err != nil {
		return nil, err
	}
	err = c.saveTokenForAccount(accountID, tok)
	return tok, err
}

func (c *DriveClient) configureDriveConnectionForAccount(accountConfig *oauth2.Config, accountID models.AccID, token *oauth2.Token) (err error) {
	client := accountConfig.Client(context.Background(), token)
	service, err := drive.NewService(context.Background(), option.WithHTTPClient(client))
	if err != nil {
		return err
	}
	c.accountRecipes[accountID] = newDriveRecipes(service)
	c.accountTokens[accountID] = token
	return nil
}

// oAuthLoginConfigForAccount builds the OAuth config for per-account
// connections with the minimal drive.file scope (only files created by the
// app are accessible — GDPR data minimization)
func (c *DriveClient) oAuthLoginConfigForAccount() (*oauth2.Config, error) {
	b, err := os.ReadFile(config.Config.GetString(DriveConnectionSecretCfg))
	if err != nil {
		return nil, err
	}

	config, err := google.ConfigFromJSON(b, drive.DriveFileScope)
	if err != nil {
		return nil, err
	}
	return config, nil
}

func (c *DriveClient) tokenFileForAccount(accountID models.AccID) string {
	return "token-" + c.ID().String() + "-" + uuid.UUID(accountID).String() + ".json"
}

// saveTokenForAccount persists the account's token encrypted at rest
// (AES-256-GCM when drive.tokenEncryptionKey is configured) with 0600 perms.
// The file path is only logged at debug level.
func (c *DriveClient) saveTokenForAccount(accountID models.AccID, token *oauth2.Token) error {
	file := c.tokenFileForAccount(accountID)
	log.Debugf("Saving credential file for account %s to: %s\n", uuid.UUID(accountID).String(), file)
	return saveEncryptedTokenFile(file, token)
}

func (c *DriveClient) tokenFromFileForAccount(accountID models.AccID) (*oauth2.Token, error) {
	return readTokenFile(c.tokenFileForAccount(accountID))
}

// revokeOAuthToken revokes the token at Google (best effort)
func revokeOAuthToken(tok *oauth2.Token) error {
	token := tok.RefreshToken
	if token == "" {
		token = tok.AccessToken
	}
	if token == "" {
		return nil
	}
	// #nosec G107 -- constant URL
	resp, err := http.PostForm("https://oauth2.googleapis.com/revoke", url.Values{"token": {token}})
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("token revocation failed with status %s", resp.Status)
	}
	return nil
}

// getRecipesList returns the files in the configured recipes folder.
// It returns an error instead of killing the process (no log.Fatal in
// request paths) and terminates when the folder is not found.
func getRecipesList(srv *drive.Service) (*drive.FileList, error) {
	r, err := srv.Files.List().PageSize(10).OrderBy("folder").Do()
	if err != nil {
		return nil, fmt.Errorf("unable to retrieve files from drive: %w", err)
	}

	recipesFolderName := config.Config.GetString(DriveRecipesFolderNameCfg)
	recipesID := ""
	for len(recipesID) == 0 {
		for _, k := range r.Files {
			if k.Name == recipesFolderName {
				recipesID = k.Id
			}
		}

		if len(recipesID) == 0 {
			if len(r.NextPageToken) == 0 {
				return nil, fmt.Errorf("recipes folder %q not found in drive", recipesFolderName)
			}
			r, err = srv.Files.List().PageToken(r.NextPageToken).PageSize(100).OrderBy("folder").Do()
			if err != nil {
				return nil, fmt.Errorf("unable to retrieve next files: %w", err)
			}
		}
	}
	r1, err := srv.Files.List().Q(fmt.Sprintf("'%v' in parents", recipesID)).Do()
	if err != nil {
		return nil, fmt.Errorf("unable to retrieve recipes folder: %w", err)
	}

	return r1, nil
}

func downloadHTML(srv *drive.Service, id string) (io.Reader, error) {
	log.WithField("file", id).Info("Download from drive\n")

	//document: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	child, err := srv.Files.Export(id, "text/html").Download()
	if err != nil {
		log.WithError(err).WithField("file", id).Error("Unable to download file")
	}

	return child.Body, err
}

// IsDriveEnabled checks if the google drive integration is enabled
func IsDriveEnabled() bool {
	return config.Config.GetBool(DriveEnabledCfg)
}

// IsLocalEnabled checks if local source integration is enabled
func IsLocalEnabled() bool {
	return config.Config.GetBool(LocalEnabledCfg)
}

// GetEnabledSourceTypes returns a list of all enabled source types
func GetEnabledSourceTypes() []models.SourceType {
	var enabledTypes []models.SourceType

	if IsDriveEnabled() {
		enabledTypes = append(enabledTypes, models.GoogleDriveSource)
	}
	if IsLocalEnabled() {
		enabledTypes = append(enabledTypes, models.LocalSource)
	}

	return enabledTypes
}
