// SPDX-License-Identifier: MIT

package sources

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
)

// localRecipes is a SourceRecipes implementation for local filesystem operations.
// It only ever holds the recipes of the account it was created for, so no
// owner scoping is needed (see SourceRecipes in source.go).
type localRecipes struct {
	rootDir   string // Root directory for recipes
	accountID models.AccID
	recipes   []*models.Recipe
	pictures  map[models.RecipeID]map[string]*models.RecipePicture
	loaded    bool // cache is populated; cleared by refresh() when the dir changed
	mu        sync.Mutex
}

// newLocalRecipes creates a new localRecipes instance
func newLocalRecipes(rootDir string, accountID models.AccID) *localRecipes {
	return &localRecipes{
		rootDir:   rootDir,
		accountID: accountID,
		pictures:  make(map[models.RecipeID]map[string]*models.RecipePicture),
	}
}

// ensureCache loads the recipes and pictures from the filesystem on first
// use. The result is cached for the lifetime of the instance; call refresh()
// after the directory changed (e.g. an export wrote new files) so the next
// read does not serve stale data.
func (r *localRecipes) ensureCache() {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.loaded {
		return
	}
	r.loaded = true

	// Ensure the directory exists
	if err := os.MkdirAll(r.rootDir, 0750); err != nil {
		log.WithError(err).Errorf("Failed to create directory %s", r.rootDir)
		return
	}

	// Read all recipe files from the directory
	files, err := os.ReadDir(r.rootDir)
	if err != nil {
		log.WithError(err).Errorf("Failed to read directory %s", r.rootDir)
		return
	}

	r.recipes = make([]*models.Recipe, 0)
	r.pictures = make(map[models.RecipeID]map[string]*models.RecipePicture)

	for _, file := range files {
		if file.IsDir() {
			continue
		}

		filePath := filepath.Join(r.rootDir, file.Name())
		ext := strings.ToLower(filepath.Ext(file.Name()))

		switch ext {
		case ".json":
			recipe, pictures, err := parseRecipeFromFile(filePath)
			if err != nil {
				log.WithError(err).Errorf("Failed to parse JSON recipe from %s", filePath)
				continue
			}
			if recipe != nil {
				// Set owner to this account
				recipe.Owner = r.accountID
				r.recipes = append(r.recipes, recipe)
				if pictures != nil {
					r.pictures[recipe.ID] = pictures
				}
			}
		case ".html":
			recipe, pictures, err := parseRecipeFromHTMLFile(filePath)
			if err != nil {
				log.WithError(err).Errorf("Failed to parse HTML recipe from %s", filePath)
				continue
			}
			if recipe != nil {
				// Set owner to this account
				recipe.Owner = r.accountID
				r.recipes = append(r.recipes, recipe)
				if pictures != nil {
					r.pictures[recipe.ID] = pictures
				}
			}
		}
	}

	log.WithFields(log.Fields{
		"accountID": r.accountID,
		"directory": r.rootDir,
		"count":     len(r.recipes),
	}).Debug("Loaded recipes from local directory")
}

// refresh discards the cached listing and reloads it from disk. Call it after
// the account's directory changed (files exported, added or removed outside
// of the cache) so subsequent reads see the current state.
func (r *localRecipes) refresh() {
	r.mu.Lock()
	r.loaded = false
	r.mu.Unlock()

	r.ensureCache()
}

// List returns all recipes from the local directory
func (r *localRecipes) List() []*models.Recipe {
	r.ensureCache()
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.recipes
}

// Num returns the number of recipes
func (r *localRecipes) Num() int64 {
	r.ensureCache()
	r.mu.Lock()
	defer r.mu.Unlock()
	return int64(len(r.recipes))
}

// Pictures returns all pictures for a recipe
func (r *localRecipes) Pictures(id models.RecipeID) map[string]*models.RecipePicture {
	r.ensureCache()
	r.mu.Lock()
	defer r.mu.Unlock()

	if pics, ok := r.pictures[id]; ok {
		return pics
	}
	return nil
}

// localSourceKey identifies one local source: the account + source pair.
// A LocalClient tracks state per source, so an account can hold n local
// sources with n independent folders (see FEATURE_LOCAL_SOURCE_STORAGE.md).
type localSourceKey struct {
	accountID models.AccID
	sourceID  SourceID
}

// localSource is the in-memory state of one local source.
type localSource struct {
	accountID models.AccID
	sourceID  SourceID
	rootDir   string
	recipes   *localRecipes
}

// LocalClient manages the local file system side of per-account local
// sources. State is kept per (account, source) pair, so n local sources of
// one account map to n independent folders. Folder deletion is orchestrated
// by AccountSourceService (DeleteAccountSource) via the guarded helpers
// DeleteSourceDirectory / DeleteAccountDirectory - this client only manages
// in-memory state and never deletes folders on its own.
type LocalClient struct {
	mu      sync.Mutex
	sources map[localSourceKey]*localSource
}

// NewLocalClient creates a new LocalClient
func NewLocalClient() *LocalClient {
	return &LocalClient{
		sources: make(map[localSourceKey]*localSource),
	}
}

// SetRootDirectoryForSource sets the root directory for one local source and
// creates it eagerly. directory is resolved via resolveAccountRoot: empty
// selects the account base directory (legacy sources), relative values
// resolve under the account base, and new sources store their sourceID as
// the relative directory (AccountSourceService.CreateAccountSource).
func (c *LocalClient) SetRootDirectoryForSource(accountID models.AccID, sourceID SourceID, directory string) error {
	finalDir := resolveAccountRoot(accountID, directory)

	if err := os.MkdirAll(finalDir, 0750); err != nil {
		log.WithError(err).WithField("directory", finalDir).Error("Failed to create local source directory")
		return fmt.Errorf("failed to create local source directory %s: %w", finalDir, err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.sources[localSourceKey{accountID: accountID, sourceID: sourceID}] = &localSource{
		accountID: accountID,
		sourceID:  sourceID,
		rootDir:   finalDir,
		recipes:   newLocalRecipes(finalDir, accountID),
	}
	return nil
}

// lookupSource returns the in-memory state of one local source. The lock is
// held only for the map lookup (defer-based, panic-safe); the returned value
// is safe to use afterwards: entries are replaced, never mutated in place,
// and the per-source recipe cache has its own lock.
func (c *LocalClient) lookupSource(accountID models.AccID, sourceID SourceID) (*localSource, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ls, exists := c.sources[localSourceKey{accountID: accountID, sourceID: sourceID}]
	return ls, exists
}

// ConnectedForSource reports whether one local source is connected (has
// in-memory state).
func (c *LocalClient) ConnectedForSource(accountID models.AccID, sourceID SourceID) bool {
	_, exists := c.lookupSource(accountID, sourceID)
	return exists
}

// GetRootDirectoryForSource returns the root directory of one local source
func (c *LocalClient) GetRootDirectoryForSource(accountID models.AccID, sourceID SourceID) (string, error) {
	ls, exists := c.lookupSource(accountID, sourceID)
	if !exists {
		return "", errors.New("local source not configured for this account/source")
	}
	return ls.rootDir, nil
}

// RecipesForSource returns the recipes view of one local source; nil when
// the source is not configured.
func (c *LocalClient) RecipesForSource(accountID models.AccID, sourceID SourceID) SourceRecipes {
	ls, exists := c.lookupSource(accountID, sourceID)
	if !exists {
		return nil
	}
	return ls.recipes
}

// RefreshSource discards the cached directory listing of one local source so
// the next read sees the current state of the folder. The refresh performs
// disk I/O and therefore runs outside the client lock.
func (c *LocalClient) RefreshSource(accountID models.AccID, sourceID SourceID) error {
	ls, exists := c.lookupSource(accountID, sourceID)
	if !exists {
		return errors.New("local source not configured for this account/source")
	}
	ls.recipes.refresh()
	return nil
}

// DisconnectSource removes the in-memory state of one local source. It does
// NOT delete anything on disk - folder deletion is the service's job
// (AccountSourceService.deleteLocalSourceStorage) via the guarded helpers.
func (c *LocalClient) DisconnectSource(accountID models.AccID, sourceID SourceID) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.sources, localSourceKey{accountID: accountID, sourceID: sourceID})
}

// CleanupAccount removes all in-memory state of one account.
func (c *LocalClient) CleanupAccount(accountID models.AccID) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for key := range c.sources {
		if key.accountID == accountID {
			delete(c.sources, key)
		}
	}
}

// AccountBaseDirectory returns the account's base directory:
// <local.default.directory>/<account-uuid>
func (c *LocalClient) AccountBaseDirectory(accountID models.AccID) string {
	return accountBaseDirectory(accountID)
}

// DeleteSourceDirectory deletes the given directory after verifying it is
// contained within the account's base directory (defense in depth -
// resolveAccountRoot already enforces containment). Used when a local source
// is deleted.
func (c *LocalClient) DeleteSourceDirectory(accountID models.AccID, dir string) error {
	base := accountBaseDirectory(accountID)
	if !isWithinDirectory(dir, base) {
		return fmt.Errorf("refusing to delete %q: outside the account base directory %q", dir, base)
	}
	return os.RemoveAll(dir)
}

// DeleteAccountDirectory deletes the account's base directory. Called when
// the last local source of an account is deleted (and as part of the account
// deletion cascade).
func (c *LocalClient) DeleteAccountDirectory(accountID models.AccID) error {
	return os.RemoveAll(accountBaseDirectory(accountID))
}

// accountBaseDirectory returns the account's base directory under the
// configured local default directory.
func accountBaseDirectory(accountID models.AccID) string {
	baseDir := config.Config.GetString(LocalDefaultDirectoryCfg)
	return filepath.Join(baseDir, uuid.UUID(accountID).String())
}

// isWithinDirectory reports whether dir is base itself or located inside it.
func isWithinDirectory(dir, base string) bool {
	cleanedDir := filepath.Clean(dir)
	cleanedBase := filepath.Clean(base)
	return cleanedDir == cleanedBase || strings.HasPrefix(cleanedDir, cleanedBase+string(os.PathSeparator))
}

// localSourceClient binds one (account, source) pair of a LocalClient to the
// SourceClient interface so the sync service can resolve it through the
// per-account registry without changing that interface. Every method
// verifies the account and delegates to the source-scoped LocalClient methods.
type localSourceClient struct {
	client    *LocalClient
	accountID models.AccID
	sourceID  SourceID
}

// NewLocalSourceClient creates a per-source SourceClient view on a LocalClient
func NewLocalSourceClient(client *LocalClient, accountID models.AccID, sourceID SourceID) SourceClient {
	return &localSourceClient{client: client, accountID: accountID, sourceID: sourceID}
}

// ConnectOAuthForAccount - For local sources, we don't use OAuth, but we need to
// initialize the source's local storage directory. The "code" parameter contains
// the directory path (relative to the account's base directory; empty keeps
// the stored directory of the source).
func (c *localSourceClient) ConnectOAuthForAccount(accountID models.AccID, code string) error {
	if accountID != c.accountID {
		return fmt.Errorf("account mismatch for local source %s", c.sourceID)
	}
	return c.client.SetRootDirectoryForSource(c.accountID, c.sourceID, code)
}

// ConnectedForAccount reports whether this source is connected for the account
func (c *localSourceClient) ConnectedForAccount(accountID models.AccID) bool {
	return accountID == c.accountID && c.client.ConnectedForSource(c.accountID, c.sourceID)
}

// RecipesForAccount returns the recipes view of this source for the account
func (c *localSourceClient) RecipesForAccount(accountID models.AccID) SourceRecipes {
	if accountID != c.accountID {
		return nil
	}
	return c.client.RecipesForSource(c.accountID, c.sourceID)
}

// DisconnectAccount removes this source's in-memory state (no folder deletion)
func (c *localSourceClient) DisconnectAccount(accountID models.AccID) error {
	if accountID != c.accountID {
		return fmt.Errorf("account mismatch for local source %s", c.sourceID)
	}
	c.client.DisconnectSource(c.accountID, c.sourceID)
	return nil
}

// RefreshForAccount refreshes this source's cached directory listing
func (c *localSourceClient) RefreshForAccount(accountID models.AccID) error {
	if accountID != c.accountID {
		return fmt.Errorf("account mismatch for local source %s", c.sourceID)
	}
	return c.client.RefreshSource(c.accountID, c.sourceID)
}

// ExportRecipesForAccount exports recipes to this source's folder
func (c *localSourceClient) ExportRecipesForAccount(accountID models.AccID, recipesToExport []*models.Recipe) (int, error) {
	if accountID != c.accountID {
		return 0, fmt.Errorf("account mismatch for local source %s", c.sourceID)
	}
	return c.client.ExportRecipesForSource(c.accountID, c.sourceID, recipesToExport)
}

// resolveAccountRoot returns the final root directory for an account's local
// source:
//   - an empty storedDirectory selects the account's default directory
//     (<base-local-dir>/<account-uuid>)
//   - a relative value is resolved under the account's base directory
//   - an absolute value (e.g. a directory persisted by an earlier version) is
//     accepted only when it stays within the account's base directory;
//     anything else falls back to the default (defense in depth against
//     path traversal)
func resolveAccountRoot(accountID models.AccID, storedDirectory string) string {
	accountBaseDir := accountBaseDirectory(accountID)

	if storedDirectory == "" {
		return accountBaseDir
	}

	candidate := storedDirectory
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(accountBaseDir, candidate)
	}
	cleaned := filepath.Clean(candidate)

	if cleaned != accountBaseDir && !strings.HasPrefix(cleaned, accountBaseDir+string(os.PathSeparator)) {
		log.WithFields(log.Fields{
			"accountID": accountID,
			"directory": storedDirectory,
			"baseDir":   accountBaseDir,
		}).Warn("Local source directory escapes the account base directory; using the default")
		return accountBaseDir
	}
	return cleaned
}

// ExportRecipesForSource exports recipes to the local file system
// Each recipe is saved as a JSON file in the source's local directory
func (c *LocalClient) ExportRecipesForSource(accountID models.AccID, sourceID SourceID, recipesToExport []*models.Recipe) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ls, exists := c.sources[localSourceKey{accountID: accountID, sourceID: sourceID}]
	if !exists {
		log.WithFields(log.Fields{
			"accountID": accountID,
			"sourceID":  sourceID,
		}).Error("Local source not configured for this account/source")
		return 0, fmt.Errorf("local source not configured for account %s source %s", accountID, sourceID)
	}
	rootDir := ls.rootDir

	// Ensure the directory exists
	if err := os.MkdirAll(rootDir, 0750); err != nil {
		log.WithError(err).WithField("directory", rootDir).Error("Failed to create local recipes directory")
		return 0, fmt.Errorf("failed to create directory %s: %w", rootDir, err)
	}

	log.WithFields(log.Fields{
		"accountID": accountID,
		"directory": rootDir,
		"count":     len(recipesToExport),
	}).Debug("Starting local export")

	exported := 0
	for _, recipe := range recipesToExport {
		// Create a safe filename from the recipe name
		safeName := sanitizeFileName(recipe.Name)
		filePath := filepath.Join(rootDir, safeName+".json")

		// Marshal recipe to JSON
		jsonContent := recipe.JSON()

		// Write to file
		if err := os.WriteFile(filePath, jsonContent, 0600); err != nil {
			log.WithError(err).WithFields(log.Fields{
				"recipeID":   recipe.ID,
				"recipeName": recipe.Name,
				"filePath":   filePath,
			}).Error("Failed to export recipe")
			continue
		}

		log.WithFields(log.Fields{
			"recipeID":   recipe.ID,
			"recipeName": recipe.Name,
			"filePath":   filePath,
		}).Debug("Exported recipe to local file")

		// Export pictures if any
		if len(recipe.PictureLink) > 0 {
			for i, picLink := range recipe.PictureLink {
				picName := fmt.Sprintf("picture_%d", i)
				picFilePath := filepath.Join(rootDir, safeName+"_"+picName+".jpg")

				// For local source, we store the picture link as a simple text file
				// In a real implementation, you'd download the image
				if err := os.WriteFile(picFilePath, []byte(picLink), 0600); err != nil {
					log.WithError(err).WithFields(log.Fields{
						"recipeID": recipe.ID,
						"picture":  picLink,
					}).Error("Failed to export picture")
				}
			}
		}

		exported++
	}

	// The files just written are not part of the cache yet (it may have been
	// loaded before the export, or not at all): reload it so subsequent reads
	// - e.g. an import right after an export - see the new files
	ls.recipes.refresh()

	log.WithFields(log.Fields{
		"accountID": accountID,
		"exported":  exported,
	}).Info("Local export completed")

	return exported, nil
}

// sanitizeFileName creates a safe filename from a string
func sanitizeFileName(name string) string {
	// Replace invalid characters with underscores
	invalidChars := []string{"\\", "/", ":", "*", "?", "\"", "<", ">", "|"}
	result := name
	for _, char := range invalidChars {
		result = strings.ReplaceAll(result, char, "_")
	}
	// Remove leading/trailing spaces and underscores
	result = strings.Trim(result, " _")
	// Limit length
	if len(result) > 100 {
		result = result[:100]
	}
	return result
}

// generateRecipeHTML generates HTML representation of a recipe
func generateRecipeHTML(recipe *models.Recipe) string {
	// Simple HTML template for recipe export
	html := `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>` + htmlEscape(recipe.Name) + `</title>
    <style>
        body { font-family: Arial, sans-serif; max-width: 800px; margin: 40px; }
        h1 { color: #333; }
        .ingredients { margin: 20px 0; }
        .ingredients ul { list-style: none; padding: 0; }
        .ingredients li { padding: 5px 0; }
        .instructions { margin: 20px 0; }
        .metadata { color: #666; font-size: 0.9em; margin-top: 40px; }
    </style>
</head>
<body>
    <h1>` + htmlEscape(recipe.Name) + `</h1>
    
    <div class="metadata">
        <p><strong>Servings:</strong> ` + fmt.Sprintf("%d", recipe.Servings) + `</p>
    </div>
    
    <div class="description">
        <h2>Description</h2>
        <p>` + htmlEscape(recipe.Description) + `</p>
    </div>
    
    <div class="ingredients">
        <h2>Ingredients</h2>
        <ul>`

	for _, ingredient := range recipe.Ingredients {
		html += `<li>` + htmlEscape(ingredient.Name)
		if ingredient.Amount != 0 {
			html += ` (` + fmt.Sprintf("%g", ingredient.Amount)
			if ingredient.Unit != "" {
				html += ` ` + htmlEscape(ingredient.Unit)
			}
			html += `)`
		}
		html += `</li>`
	}

	html += `
        </ul>
    </div>
    
    <div class="metadata">
        <p><em>Generated by Recipes Manager</em></p>
    </div>
</body>
</html>`

	return html
}

// htmlEscape escapes special HTML characters
func htmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	s = strings.ReplaceAll(s, "'", "&#39;")
	return s
}

// parseRecipeFromFile parses a recipe from a JSON file
func parseRecipeFromFile(filePath string) (*models.Recipe, map[string]*models.RecipePicture, error) {
	content, err := os.ReadFile(filePath) // #nosec G304 -- filePath derived from sanitized recipe name + account-scoped root dir
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read file %s: %w", filePath, err)
	}

	var recipe *models.Recipe
	if err := json.Unmarshal(content, &recipe); err != nil {
		log.WithError(err).Warnf("Failed to parse JSON recipe from %s", filePath)
		return nil, nil, err
	}

	// If the recipe has an invalid ID, generate a consistent one from the filename
	if recipe.ID == models.InvalidRecipeID() {
		baseName := filepath.Base(filePath)
		recipe.ID = models.NewConsistentRecipeID(baseName)
	}

	// Parse pictures if the recipe has picture links
	var pictures map[string]*models.RecipePicture
	if len(recipe.PictureLink) > 0 {
		pictures = make(map[string]*models.RecipePicture)
		for i, picLink := range recipe.PictureLink {
			picName := fmt.Sprintf("picture_%d", i)
			pictures[picName] = &models.RecipePicture{
				ID:      recipe.ID,
				Name:    picName,
				Picture: picLink,
			}
		}
	}

	return recipe, pictures, nil
}

// parseRecipeFromHTMLFile parses a recipe from an HTML file
func parseRecipeFromHTMLFile(filePath string) (*models.Recipe, map[string]*models.RecipePicture, error) {
	// This is a placeholder implementation
	// In a real implementation, you would parse the HTML to extract recipe data
	// For now, we'll try to read it as JSON first (for backwards compatibility)

	// Try JSON first
	recipe, pictures, err := parseRecipeFromFile(filePath)
	if err == nil && recipe != nil {
		return recipe, pictures, nil
	}

	// If not JSON, try to parse as HTML
	content, err := os.ReadFile(filePath) // #nosec G304 -- filePath derived from sanitized recipe name + account-scoped root dir
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read file %s: %w", filePath, err)
	}

	// Simple HTML parsing - this is a placeholder
	// A real implementation would use an HTML parser like goquery
	log.Warnf("HTML recipe parsing not yet fully implemented for %s", filePath)

	// Try to extract basic info from the HTML
	htmlContent := string(content)

	// Extract title
	titleStart := strings.Index(htmlContent, "<title>")
	titleEnd := strings.Index(htmlContent, "</title>")
	var recipeName string
	if titleStart >= 0 && titleEnd > titleStart {
		recipeName = htmlContent[titleStart+7 : titleEnd]
	} else {
		recipeName = filepath.Base(filePath)
	}

	// Create a basic recipe
	recipe = &models.Recipe{
		ID:   models.NewConsistentRecipeID(filePath),
		Name: recipeName,
	}

	return recipe, nil, nil
}

// parseRecipeFromHTML parses a recipe from an HTML string (kept for backwards compatibility)
func parseRecipeFromHTML(htmlContent string) (*models.Recipe, error) {
	// This is a placeholder - not used in the new implementation
	log.Warn("HTML recipe parsing not yet fully implemented")
	return nil, errors.New("HTML recipe parsing not yet implemented")
}
