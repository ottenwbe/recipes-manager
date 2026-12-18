// SPDX-License-Identifier: MIT

package sources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/option"
)

// driveCacheRetryCooldown bounds how often a failed cache initialization is
// retried: after a transient Drive error the next call tries again, but at
// most once per cooldown. This prevents a single transient error from
// poisoning the cache for the lifetime of the connection (which the old
// sync.Once approach did: a failed first listing was cached as empty forever).
const driveCacheRetryCooldown = time.Minute

// driveRecipes is a cache for recipes from Drive. It implements SourceRecipes:
// it only ever holds the recipes of the account it was created for, so no
// owner scoping is needed (see SourceRecipes in source.go).
type driveRecipes struct {
	driveService *drive.Service
	pictures     map[models.RecipeID]map[string]*models.RecipePicture
	recipes      []*models.Recipe
	mu           sync.Mutex
	loaded       bool
	lastFailedAt time.Time
}

func newDriveRecipes(driveService *drive.Service) *driveRecipes {
	return &driveRecipes{
		driveService: driveService,
		recipes:      []*models.Recipe{},
		pictures:     map[models.RecipeID]map[string]*models.RecipePicture{},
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

func appendPictures(pictures map[string]*models.RecipePicture, resultPictures map[models.RecipeID]map[string]*models.RecipePicture, id models.RecipeID) map[models.RecipeID]map[string]*models.RecipePicture {
	for name, pic := range pictures {
		if _, ok := resultPictures[id]; !ok {
			resultPictures[id] = make(map[string]*models.RecipePicture)
		}
		resultPictures[id][name] = pic
	}
	return resultPictures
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
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.loaded {
		return
	}
	// After a failed initialization, retry at most once per cooldown so a
	// transient Drive error does not block every call but also does not
	// hammer the API.
	if !r.lastFailedAt.IsZero() && time.Since(r.lastFailedAt) < driveCacheRetryCooldown {
		return
	}
	fileList, err := getRecipesList(r.driveService)
	if err != nil {
		log.WithError(err).Error("Could not list recipes from drive")
		r.lastFailedAt = time.Now()
		return
	}
	r.recipes, r.pictures = cacheDriveRecipesFromFiles(r.driveService, fileList)
	r.loaded = true
}

// Num recipes that are found in Drive
func (r *driveRecipes) Num() int64 {
	r.ensureCache()
	return int64(len(r.List()))
}

// List all recipes
func (r *driveRecipes) List() []*models.Recipe {
	r.ensureCache()
	return r.recipes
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
	accountRecipes map[models.AccID]SourceRecipes
	accountTokens  map[models.AccID]*oauth2.Token
	mu             sync.Mutex
}

// driveSourceID is the fixed source ID of the Google Drive source client
var driveSourceID = SourceID(uuid.MustParse("9647df42-737e-412d-bfb6-0c95c71f8218"))

// ID of this SourceClient
func (c *DriveClient) ID() SourceID {
	return driveSourceID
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
func (c *DriveClient) RecipesForAccount(accountID models.AccID) SourceRecipes {
	c.mu.Lock()
	defer c.mu.Unlock()
	if recipes, ok := c.accountRecipes[accountID]; ok {
		return recipes
	}
	return nil
}

// tokenForAccount returns the account's cached token (nil when absent). It
// holds the lock only for the lookup, so callers can do disk/network work on
// the result without blocking other accounts.
func (c *DriveClient) tokenForAccount(accountID models.AccID) *oauth2.Token {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.accountTokens[accountID]
}

// RefreshForAccount refreshes the account's OAuth token when it is expired or
// invalid, persists it (encrypted) and updates the cached connection.
// Returns an error if the account has no connection at all.
func (c *DriveClient) RefreshForAccount(accountID models.AccID) error {
	tok := c.tokenForAccount(accountID)
	if tok == nil {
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
	// Token refresh is network I/O: keep it outside the client lock so other
	// accounts are not blocked while Google is slow.
	newTok, err := accountConfig.TokenSource(context.Background(), tok).Token()
	if err != nil {
		return fmt.Errorf("could not refresh token for account: %w", err)
	}
	if err := c.saveTokenForAccount(accountID, newTok); err != nil {
		return err
	}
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
	// Revoke the token at the provider before dropping it locally (best
	// effort). The revocation is network I/O, so it runs without the client
	// lock.
	if tok := c.tokenForAccount(accountID); tok != nil {
		if err := revokeOAuthToken(tok); err != nil {
			log.WithError(err).Warn("Could not revoke Drive token at Google; continuing with local disconnect")
		}
	}

	c.mu.Lock()
	delete(c.accountRecipes, accountID)
	delete(c.accountTokens, accountID)
	c.mu.Unlock()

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
		accountRecipes: make(map[models.AccID]SourceRecipes),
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
	accountConfig, err := c.oAuthLoginConfigForAccount()
	if err != nil {
		return err
	}
	// Code exchange is network I/O: keep it outside the client lock so other
	// accounts are not blocked while Google is slow.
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
	c.mu.Lock()
	defer c.mu.Unlock()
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

	cfg, err := google.ConfigFromJSON(b, drive.DriveFileScope)
	if err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *DriveClient) tokenFileForAccount(accountID models.AccID) string {
	name := "token-" + c.ID().String() + "-" + uuid.UUID(accountID).String() + ".json"
	// Tokens live in the configured directory when set (so deployments can
	// mount it persistently); empty means the working directory.
	if dir := config.Config.GetString(DriveTokenDirectoryCfg); dir != "" {
		return filepath.Join(dir, name)
	}
	return name
}

// saveTokenForAccount persists the account's token encrypted at rest
// (AES-256-GCM when drive.tokenEncryptionKey is configured) with 0600 perms.
// The file path is only logged at debug level.
func (c *DriveClient) saveTokenForAccount(accountID models.AccID, token *oauth2.Token) error {
	file := c.tokenFileForAccount(accountID)
	log.Debugf("Saving credential file for account %s to: %s\n", uuid.UUID(accountID).String(), file)
	if dir := filepath.Dir(file); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	return saveEncryptedTokenFile(file, token)
}

func (c *DriveClient) tokenFromFileForAccount(accountID models.AccID) (*oauth2.Token, error) {
	return readTokenFile(c.tokenFileForAccount(accountID))
}

// revokeTimeout bounds the best-effort token revocation call
const revokeTimeout = 10 * time.Second

// revokeOAuthToken revokes the token at Google (best effort)
func revokeOAuthToken(tok *oauth2.Token) error {
	token := tok.RefreshToken
	if token == "" {
		token = tok.AccessToken
	}
	if token == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), revokeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/revoke", strings.NewReader(url.Values{"token": {token}}.Encode())) // #nosec G107 -- constant URL
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("token revocation failed with status %s", resp.Status)
	}
	return nil
}

// drivePageSize is the page size used for all Drive list calls
const drivePageSize = 100

// findRecipesFolderID searches the account's Drive for the configured recipes
// folder, paginating through all pages until it is found.
func findRecipesFolderID(srv *drive.Service) (string, error) {
	recipesFolderName := config.Config.GetString(DriveRecipesFolderNameCfg)
	pageToken := ""
	for {
		call := srv.Files.List().PageSize(drivePageSize)
		if pageToken != "" {
			call = call.PageToken(pageToken)
		}
		r, err := call.Do()
		if err != nil {
			return "", fmt.Errorf("unable to retrieve files from drive: %w", err)
		}
		for _, k := range r.Files {
			if k.Name == recipesFolderName {
				return k.Id, nil
			}
		}
		if r.NextPageToken == "" {
			return "", fmt.Errorf("recipes folder %q not found in drive", recipesFolderName)
		}
		pageToken = r.NextPageToken
	}
}

// getRecipesList returns all files in the configured recipes folder.
// It paginates through every page of the folder, so accounts with more
// recipes than a single Drive page are listed completely.
// It returns an error instead of killing the process (no log.Fatal in
// request paths) and terminates when the folder is not found.
func getRecipesList(srv *drive.Service) (*drive.FileList, error) {
	recipesID, err := findRecipesFolderID(srv)
	if err != nil {
		return nil, err
	}

	result := &drive.FileList{}
	pageToken := ""
	for {
		call := srv.Files.List().Q(fmt.Sprintf("'%s' in parents", recipesID)).PageSize(drivePageSize)
		if pageToken != "" {
			call = call.PageToken(pageToken)
		}
		r, err := call.Do()
		if err != nil {
			return nil, fmt.Errorf("unable to retrieve recipes folder: %w", err)
		}
		result.Files = append(result.Files, r.Files...)
		if r.NextPageToken == "" {
			break
		}
		pageToken = r.NextPageToken
	}

	return result, nil
}

func downloadHTML(srv *drive.Service, id string) (io.Reader, error) {
	log.WithField("file", id).Info("Download from drive\n")

	//document: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	child, err := srv.Files.Export(id, "text/html").Download()
	if err != nil {
		log.WithError(err).WithField("file", id).Error("Unable to download file")
		// Do not touch child.Body here: on error the response is nil and
		// dereferencing it would panic the request path.
		return nil, err
	}

	return child.Body, nil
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
