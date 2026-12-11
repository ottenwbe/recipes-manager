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

// LocalClient implements SourceClient for local file system operations
// Local sources don't require OAuth - they work directly with files
type LocalClient struct {
	accountRecipes map[models.AccID]SourceRecipes
	accountRoots   map[models.AccID]string // Account ID -> root directory for local files
	mu             sync.Mutex
}

// NewLocalClient creates a new LocalClient
func NewLocalClient() *LocalClient {
	return &LocalClient{
		accountRecipes: make(map[models.AccID]SourceRecipes),
		accountRoots:   make(map[models.AccID]string),
	}
}

// ID of this SourceClient
func (c *LocalClient) ID() SourceID {
	id, err := uuid.Parse("a1b2c3d4-e5f6-7890-abcd-ef1234567890")
	if err != nil {
		// This should never happen as we're using a fixed UUID
		log.WithError(err).Error("Failed to parse LocalClient ID")
		return SourceID(uuid.Nil)
	}
	return SourceID(id)
}

// ConnectOAuthForAccount - For local sources, we don't use OAuth, but we need to
// initialize the account's local storage directory. The "code" parameter contains
// the directory path (relative to the account's base directory; empty selects the
// base directory itself).
func (c *LocalClient) ConnectOAuthForAccount(accountID models.AccID, code string) error {
	finalDir := resolveAccountRoot(accountID, code)

	c.mu.Lock()
	defer c.mu.Unlock()

	c.accountRoots[accountID] = finalDir
	c.accountRecipes[accountID] = newLocalRecipes(finalDir, accountID)

	return nil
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
	baseDir := config.Config.GetString(LocalDefaultDirectoryCfg)
	accountBaseDir := filepath.Join(baseDir, uuid.UUID(accountID).String())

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

// ConnectedForAccount checks if an account has a local source configured
func (c *LocalClient) ConnectedForAccount(accountID models.AccID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	_, exists := c.accountRoots[accountID]
	return exists
}

// RecipesForAccount returns the recipes interface for an account
func (c *LocalClient) RecipesForAccount(accountID models.AccID) SourceRecipes {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.accountRecipes[accountID]; !exists {
		// Initialize lazily with the account's default directory
		finalDir := resolveAccountRoot(accountID, "")
		c.accountRoots[accountID] = finalDir
		c.accountRecipes[accountID] = newLocalRecipes(finalDir, accountID)
	}
	return c.accountRecipes[accountID]
}

// DisconnectAccount removes an account's local source connection
func (c *LocalClient) DisconnectAccount(accountID models.AccID) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.accountRecipes, accountID)
	delete(c.accountRoots, accountID)

	return nil
}

// RefreshForAccount refreshes the account's view of its local source. There
// are no OAuth tokens to refresh, but the cached directory listing goes stale
// whenever files on disk changed (e.g. after an export or manual edits), so
// it is reloaded here to make the next sync see the current state.
func (c *LocalClient) RefreshForAccount(accountID models.AccID) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if lr, ok := c.accountRecipes[accountID].(*localRecipes); ok {
		lr.refresh()
	}
	return nil
}

// ExportRecipesForAccount exports recipes to the local file system
// Each recipe is saved as a JSON file in the account's local directory
func (c *LocalClient) ExportRecipesForAccount(accountID models.AccID, recipesToExport []*models.Recipe) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	rootDir, exists := c.accountRoots[accountID]
	if !exists {
		log.WithField("accountID", accountID).Error("Local source not configured for this account")
		return 0, fmt.Errorf("local source not configured for account %s", accountID)
	}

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
	if lr, ok := c.accountRecipes[accountID].(*localRecipes); ok {
		lr.refresh()
	}

	log.WithFields(log.Fields{
		"accountID": accountID,
		"exported":  exported,
	}).Info("Local export completed")

	return exported, nil
}

// ImportFromDirectory imports recipes from a local directory
func (c *LocalClient) ImportFromDirectory(accountID models.AccID, directory string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Store the directory as the root for this account
	c.accountRoots[accountID] = directory

	// Initialize recipes for this account and eagerly read the directory
	// (files may have changed since a previous cache was loaded)
	lr := newLocalRecipes(directory, accountID)
	c.accountRecipes[accountID] = lr
	lr.refresh()

	// Return the count
	count := c.accountRecipes[accountID].Num()
	return int(count), nil
}

// SyncFromDirectory syncs recipes from a local directory (full sync)
func (c *LocalClient) SyncFromDirectory(accountID models.AccID, directory string) (int, error) {
	// For local sources, sync is the same as import from directory
	return c.ImportFromDirectory(accountID, directory)
}

// GetRootDirectory returns the root directory for an account's local source
func (c *LocalClient) GetRootDirectory(accountID models.AccID) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	root, exists := c.accountRoots[accountID]
	if !exists {
		return "", errors.New("local source not configured for this account")
	}
	return root, nil
}

// SetRootDirectory sets the root directory for an account's local source.
// directory is resolved via resolveAccountRoot: empty selects the account's
// default directory, relative values resolve under the account base, and
// absolute values are accepted only within it.
func (c *LocalClient) SetRootDirectory(accountID models.AccID, directory string) {
	finalDir := resolveAccountRoot(accountID, directory)

	c.mu.Lock()
	defer c.mu.Unlock()

	c.accountRoots[accountID] = finalDir
	// Update the recipes for this account
	c.accountRecipes[accountID] = newLocalRecipes(finalDir, accountID)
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
