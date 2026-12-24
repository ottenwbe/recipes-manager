// SPDX-License-Identifier: MIT

package sources

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
	"golang.org/x/oauth2"
)

// AccountSourceAPI handles account-specific source endpoints
type AccountSourceAPI struct {
	accountSourceService AccountSourceService
	syncService          SyncAccountSource
	recipes              recipes.RecipeStore
}

// AddAccountSourcesAPIToHandler registers account source API endpoints
func AddAccountSourcesAPIToHandler(
	handler server.Handler,
	accountSourceService AccountSourceService,
	syncService SyncAccountSource,
	recipes recipes.RecipeStore,
) {
	api := &AccountSourceAPI{
		accountSourceService: accountSourceService,
		syncService:          syncService,
		recipes:              recipes,
	}
	api.PrepareAPI(handler)
}

// PrepareAPI registers all account source API endpoints
func (a *AccountSourceAPI) PrepareAPI(router server.Handler) {
	v1 := router.API(1)

	// The ownership middleware guards every route with a :sourceId parameter:
	// it verifies the authenticated account owns the source (IDOR protection)
	// before the handler runs.
	guard := func(next func(c *server.APICallContext)) func(c *server.APICallContext) {
		return chainMiddleware(AccountSourceMiddleware(a.accountSourceService), next)
	}

	// Account-specific source endpoints
	// List all sources connected to the authenticated account
	v1.GET("/accounts/me/sources", a.listAccountSources)

	// Connect a new source to the account
	v1.POST("/accounts/me/sources", a.connectAccountSource)

	// Get details of a specific account source
	v1.GET("/accounts/me/sources/:sourceId", guard(a.getAccountSource))

	// Update an account source (e.g., rename)
	v1.PUT("/accounts/me/sources/:sourceId", guard(a.updateAccountSource))

	// Disconnect a source from the account
	v1.DELETE("/accounts/me/sources/:sourceId", guard(a.disconnectAccountSource))

	// OAuth callback for account-specific sources
	v1.GET("/accounts/me/sources/:sourceId/oauth", guard(a.oauthCallback))

	// Initiate OAuth flow for account-specific sources
	v1.GET("/accounts/me/sources/:sourceId/connect", guard(a.oauthConnect))

	// Trigger manual sync for a source
	v1.POST("/accounts/me/sources/:sourceId/sync", guard(a.triggerSync))

	// Get sync status of a source
	v1.GET("/accounts/me/sources/:sourceId/status", guard(a.getSyncStatus))

	// Import recipes from account source
	v1.PATCH("/accounts/me/sources/:sourceId/recipes", guard(a.importFromAccountSource))

	// Export recipes to account source
	v1.POST("/accounts/me/sources/:sourceId/recipes", guard(a.exportToAccountSource))

	// Get source configuration (e.g., check if drive is enabled)
	v1.GET("/accounts/me/sources/config", a.getSourceConfig)
}

// listAccountSources lists all sources connected to the authenticated account
// @Summary List account sources
// @Description List all sources connected to the authenticated account
// @Tags Account Sources
// @Produce json
// @Success 200 {array} models.AccountSource
// @Failure 401 {object} map[string]string "Unauthorized"
// @Router /accounts/me/sources [get]
func (a *AccountSourceAPI) listAccountSources(c *server.APICallContext) {
	// Get authenticated account from context
	acc, err := getAuthenticatedAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
		return
	}

	accountSources, err := a.accountSourceService.GetAccountSources(acc.ID)
	if err != nil {
		log.WithError(err).Error("Failed to get account sources")
		c.JSON(http.StatusInternalServerError, server.H{"error": "failed to get account sources"})
		return
	}

	c.JSON(http.StatusOK, accountSources)
}

// getSourceConfig returns the source configuration, including whether Drive is enabled
// @Summary Get source configuration
// @Description Get source configuration, including whether Google Drive integration is enabled
// @Tags Account Sources
// @Produce json
// @Success 200 {object} SourceConfigResponse
// @Router /accounts/me/sources/config [get]
func (a *AccountSourceAPI) getSourceConfig(c *server.APICallContext) {
	// This endpoint returns configuration info that can be used to determine
	// which source types are available. Requires authentication to be consistent
	// with other account source endpoints.
	if _, err := getAuthenticatedAccount(c); err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, SourceConfigResponse{
		DriveEnabled:   IsDriveEnabled(),
		SupportedTypes: GetEnabledSourceTypes(),
	})
}

// connectAccountSource connects a new source to the account
// @Summary Connect account source
// @Description Connect a new source to the authenticated account
// @Tags Account Sources
// @Accept json
// @Produce json
// @Param request body ConnectAccountSourceRequest true "Source connection request"
// @Success 201 {object} models.AccountSource
// @Failure 400 {object} map[string]string "Bad request"
// @Failure 401 {object} map[string]string "Unauthorized"
// @Router /accounts/me/sources [post]
func (a *AccountSourceAPI) connectAccountSource(c *server.APICallContext) {
	// Get authenticated account from context
	acc, err := getAuthenticatedAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
		return
	}

	var request ConnectAccountSourceRequest
	if err := c.BindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, server.H{"error": "invalid request format"})
		return
	}

	// Check if the requested source type is enabled
	switch request.Type {
	case models.GoogleDriveSource:
		if !IsDriveEnabled() {
			c.JSON(http.StatusBadRequest, server.H{"error": "Google Drive integration is disabled. Please enable drive.enabled in the configuration."})
			return
		}
	case models.LocalSource:
		if !IsLocalEnabled() {
			c.JSON(http.StatusBadRequest, server.H{"error": "Local source integration is disabled. Please enable local.enabled in the configuration."})
			return
		}
	default:
		c.JSON(http.StatusBadRequest, server.H{"error": "unsupported source type"})
		return
	}

	// Create account source
	accountSource, err := a.accountSourceService.CreateAccountSource(
		acc.ID,
		request.Type,
		request.Name,
	)
	if err != nil {
		log.WithError(err).Error("Failed to create account source")
		c.JSON(http.StatusInternalServerError, server.H{"error": "failed to create account source"})
		return
	}

	// Start OAuth flow
	oAuthURL, err := a.accountSourceService.StartOAuthFlow(
		acc.ID,
		accountSource.SourceID,
		c.Request.Referer(),
	)
	if err != nil {
		log.WithError(err).Error("Failed to start OAuth flow")
		// Still return the account source, OAuth can be initiated later
	}

	// Return account source with OAuth URL if available
	response := AccountSourceResponse{
		AccountSource: *accountSource,
		OAuthURL:      oAuthURL,
	}

	c.JSON(http.StatusCreated, response)
}

// getAccountSource gets details of a specific account source
// @Summary Get account source
// @Description Get details of a specific account source
// @Tags Account Sources
// @Produce json
// @Param sourceId path string true "Source ID"
// @Success 200 {object} models.AccountSource
// @Failure 401 {object} map[string]string "Unauthorized"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Not found"
// @Router /accounts/me/sources/{sourceId} [get]
func (a *AccountSourceAPI) getAccountSource(c *server.APICallContext) {
	// Get authenticated account from context
	acc, err := getAuthenticatedAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
		return
	}

	sourceID := c.Param("sourceId")
	if sourceID == "" {
		c.JSON(http.StatusBadRequest, server.H{"error": "source ID is required"})
		return
	}

	accountSource, err := a.accountSourceService.GetAccountSource(acc.ID, sourceID)
	if err != nil {
		log.WithError(err).Error("Failed to get account source")
		c.JSON(http.StatusInternalServerError, server.H{"error": "failed to get account source"})
		return
	}

	if accountSource == nil {
		c.JSON(http.StatusNotFound, server.H{"error": "account source not found"})
		return
	}

	c.JSON(http.StatusOK, accountSource)
}

// updateAccountSource updates an account source
// @Summary Update account source
// @Description Update an account source (e.g., rename)
// @Tags Account Sources
// @Accept json
// @Produce json
// @Param sourceId path string true "Source ID"
// @Param request body UpdateAccountSourceRequest true "Update request"
// @Success 200 {object} models.AccountSource
// @Failure 400 {object} map[string]string "Bad request"
// @Failure 401 {object} map[string]string "Unauthorized"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Not found"
// @Router /accounts/me/sources/{sourceId} [put]
func (a *AccountSourceAPI) updateAccountSource(c *server.APICallContext) {
	// Get authenticated account from context
	acc, err := getAuthenticatedAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
		return
	}

	sourceID := c.Param("sourceId")
	if sourceID == "" {
		c.JSON(http.StatusBadRequest, server.H{"error": "source ID is required"})
		return
	}

	var request UpdateAccountSourceRequest
	if err := c.BindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, server.H{"error": "invalid request format"})
		return
	}

	// Prepare updates
	updates := make(map[string]interface{})
	if request.Name != "" {
		updates["name"] = request.Name
	}
	if request.Enabled != nil {
		updates["enabled"] = *request.Enabled
	}

	accountSource, err := a.accountSourceService.UpdateAccountSource(acc.ID, sourceID, updates)
	if err != nil {
		log.WithError(err).Error("Failed to update account source")
		c.JSON(http.StatusInternalServerError, server.H{"error": "failed to update account source"})
		return
	}

	if accountSource == nil {
		c.JSON(http.StatusNotFound, server.H{"error": "account source not found"})
		return
	}

	c.JSON(http.StatusOK, accountSource)
}

// disconnectAccountSource disconnects a source from the account
// @Summary Disconnect account source
// @Description Disconnect a source from the authenticated account. For local sources, the source's folder on the server (including all exported recipe files) is deleted; if it was the account's last local source, the account's local directory is deleted as well. This is a permanent action that cannot be undone.
// @Tags Account Sources
// @Produce json
// @Param sourceId path string true "Source ID"
// @Success 204 "No Content"
// @Failure 401 {object} map[string]string "Unauthorized"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Not found"
// @Router /accounts/me/sources/{sourceId} [delete]
func (a *AccountSourceAPI) disconnectAccountSource(c *server.APICallContext) {
	// Get authenticated account from context
	acc, err := getAuthenticatedAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
		return
	}

	sourceID := c.Param("sourceId")
	if sourceID == "" {
		c.JSON(http.StatusBadRequest, server.H{"error": "source ID is required"})
		return
	}

	err = a.accountSourceService.DeleteAccountSource(acc.ID, sourceID)
	if err != nil {
		log.WithError(err).Error("Failed to delete account source")
		c.JSON(http.StatusInternalServerError, server.H{"error": "failed to delete account source"})
		return
	}

	c.Status(http.StatusNoContent)
}

// triggerSync triggers a manual sync for a source
// @Summary Trigger sync
// @Description Trigger manual sync for an account source
// @Tags Account Sources
// @Produce json
// @Param sourceId path string true "Source ID"
// @Success 202 {object} SyncResponse
// @Failure 401 {object} map[string]string "Unauthorized"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Not found"
// @Failure 429 {object} map[string]string "Too Many Requests (see Retry-After header)"
// @Router /accounts/me/sources/{sourceId}/sync [post]
func (a *AccountSourceAPI) triggerSync(c *server.APICallContext) {
	// Get authenticated account from context
	acc, err := getAuthenticatedAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
		return
	}

	sourceID := c.Param("sourceId")
	if sourceID == "" {
		c.JSON(http.StatusBadRequest, server.H{"error": "source ID is required"})
		return
	}

	// Reject early when the rate limiter blocks this source, so the user
	// gets an immediate 429 (with Retry-After) instead of a 202 whose sync
	// fails silently
	if err := a.syncService.CheckRateLimit(acc.ID, sourceID); err != nil {
		respondRateLimited(c, err, "")
		return
	}

	// Make sure the source client is registered: the sync service resolves
	// clients via the in-memory registry, which is empty after a restart
	if err := a.accountSourceService.EnsureSourceClient(acc.ID, sourceID); err != nil {
		log.WithError(err).WithFields(log.Fields{
			"accountID": acc.ID,
			"sourceID":  sourceID,
		}).Error("Failed to prepare source for sync")
		c.JSON(http.StatusInternalServerError, server.H{"error": "failed to prepare source for sync: " + err.Error()})
		return
	}

	// Trigger sync asynchronously
	go func() {
		if err := a.syncService.SyncAccountSource(c.Request.Context(), acc.ID, sourceID); err != nil {
			log.WithError(err).Error("Sync failed")
		}
	}()

	c.JSON(http.StatusAccepted, SyncResponse{
		Status:  "syncing",
		Message: "Sync started successfully",
	})
}

// getSyncStatus gets the sync status of a source
// @Summary Get sync status
// @Description Get sync status of an account source
// @Tags Account Sources
// @Produce json
// @Param sourceId path string true "Source ID"
// @Success 200 {object} SyncStatusResponse
// @Failure 401 {object} map[string]string "Unauthorized"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Not found"
// @Router /accounts/me/sources/{sourceId}/status [get]
func (a *AccountSourceAPI) getSyncStatus(c *server.APICallContext) {
	// Get authenticated account from context
	acc, err := getAuthenticatedAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
		return
	}

	sourceID := c.Param("sourceId")
	if sourceID == "" {
		c.JSON(http.StatusBadRequest, server.H{"error": "source ID is required"})
		return
	}

	status, err := a.accountSourceService.GetSyncStatus(acc.ID, sourceID)
	if err != nil {
		log.WithError(err).Error("Failed to get sync status")
		c.JSON(http.StatusInternalServerError, server.H{"error": "failed to get sync status"})
		return
	}

	c.JSON(http.StatusOK, SyncStatusResponse{
		SyncStatus: status,
	})
}

// importFromAccountSource imports recipes from an account source
// @Summary Import from account source
// @Description Import recipes from an account source
// @Tags Account Sources
// @Produce json
// @Param sourceId path string true "Source ID"
// @Success 200 {object} ImportResponse
// @Failure 401 {object} map[string]string "Unauthorized"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Not found"
// @Failure 429 {object} map[string]string "Too Many Requests (see Retry-After header)"
// @Router /accounts/me/sources/{sourceId}/recipes [patch]
func (a *AccountSourceAPI) importFromAccountSource(c *server.APICallContext) {
	// Get authenticated account from context
	acc, err := getAuthenticatedAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
		return
	}

	sourceID := c.Param("sourceId")
	if sourceID == "" {
		c.JSON(http.StatusBadRequest, server.H{"error": "source ID is required"})
		return
	}

	// Make sure the source client is registered: the sync service resolves
	// clients via the in-memory registry, which is empty after a restart
	if err := a.accountSourceService.EnsureSourceClient(acc.ID, sourceID); err != nil {
		log.WithError(err).WithFields(log.Fields{
			"accountID": acc.ID,
			"sourceID":  sourceID,
		}).Error("Failed to prepare source for import")
		c.JSON(http.StatusInternalServerError, server.H{"error": "failed to prepare source for import: " + err.Error()})
		return
	}

	// Trigger sync which will import recipes; the sync returns the number of
	// recipes inserted/updated locally
	count, err := a.syncService.SyncWithCount(c.Request.Context(), acc.ID, sourceID)
	if err != nil {
		log.WithError(err).Error("Failed to sync and import recipes")
		if errors.Is(err, ErrRateLimited) {
			respondRateLimited(c, err, "failed to import recipes: ")
			return
		}
		c.JSON(http.StatusInternalServerError, server.H{"error": "failed to import recipes: " + err.Error()})
		return
	}

	// Get the account source to return the sync status
	accountSource, err := a.accountSourceService.GetAccountSource(acc.ID, sourceID)
	if err != nil || accountSource == nil {
		// Sync succeeded but couldn't get source - still return the count
		c.JSON(http.StatusOK, ImportResponse{Imported: count})
		return
	}

	c.JSON(http.StatusOK, ImportResponse{
		Imported: count,
		Status:   string(accountSource.SyncStatus),
	})
}

// exportToAccountSource exports recipes to an account source
// @Summary Export to account source
// @Description Export recipes to an account source (Drive, Local, etc.)
// @Tags Account Sources
// @Accept json
// @Produce json
// @Param sourceId path string true "Source ID"
// @Param request body ExportRequest true "Export request"
// @Success 200 {object} ExportResponse
// @Failure 400 {object} map[string]string "Bad request"
// @Failure 401 {object} map[string]string "Unauthorized"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Not found"
// @Failure 429 {object} map[string]string "Too Many Requests (see Retry-After header)"
// @Failure 501 {object} map[string]string "Not implemented"
// @Router /accounts/me/sources/{sourceId}/recipes [post]
func (a *AccountSourceAPI) exportToAccountSource(c *server.APICallContext) {
	// Get authenticated account from context
	acc, err := getAuthenticatedAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
		return
	}

	sourceID := c.Param("sourceId")
	if sourceID == "" {
		c.JSON(http.StatusBadRequest, server.H{"error": "source ID is required"})
		return
	}

	// Verify the account has access to this source (IDOR protection)
	accountSource, err := a.accountSourceService.GetAccountSource(acc.ID, sourceID)
	if err != nil {
		log.WithError(err).WithFields(log.Fields{
			"accountID": acc.ID,
			"sourceID":  sourceID,
		}).Error("Failed to verify source ownership for export")
		c.JSON(http.StatusInternalServerError, server.H{"error": "failed to verify source ownership"})
		return
	}
	if accountSource == nil {
		log.WithFields(log.Fields{
			"accountID": acc.ID,
			"sourceID":  sourceID,
		}).Warn("Export attempted for non-existent source")
		c.JSON(http.StatusNotFound, server.H{"error": "source not found or does not belong to this account"})
		return
	}

	// Verify the source type supports export
	if accountSource.Type != models.GoogleDriveSource && accountSource.Type != models.LocalSource {
		log.WithFields(log.Fields{
			"accountID":  acc.ID,
			"sourceID":   sourceID,
			"sourceType": accountSource.Type,
		}).Warn("Export attempted for unsupported source type")
		c.JSON(http.StatusNotImplemented, server.H{"error": "export is not supported for source type: " + string(accountSource.Type)})
		return
	}

	var request ExportRequest
	if err := c.BindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, server.H{"error": "invalid request format"})
		return
	}

	// Get recipes owned by the account (export never touches other accounts'
	// recipes — ListByOwner only)
	ownedRecipes := a.recipes.ListByOwner(c.Request.Context(), acc.ID)

	// Filter by requested recipe IDs if provided
	var filteredRecipes []*models.Recipe
	if len(request.RecipeIDs) > 0 {
		recipeMap := make(map[models.RecipeID]*models.Recipe)
		for _, r := range ownedRecipes {
			recipeMap[r.ID] = r
		}
		for _, id := range request.RecipeIDs {
			if r, ok := recipeMap[id]; ok {
				filteredRecipes = append(filteredRecipes, r)
			}
		}
	} else {
		filteredRecipes = ownedRecipes
	}

	// Perform the export via the account's connected source
	exported, err := a.accountSourceService.ExportRecipes(acc.ID, sourceID, filteredRecipes)
	if err != nil {
		if strings.Contains(err.Error(), models.NotSupportedError) {
			c.JSON(http.StatusNotImplemented, server.H{"error": "export is not supported by this source: " + err.Error()})
			return
		}
		log.WithError(err).WithFields(log.Fields{
			"accountID":   acc.ID,
			"sourceID":    sourceID,
			"sourceType":  accountSource.Type,
			"recipeCount": len(filteredRecipes),
		}).Error("Failed to export recipes")
		c.JSON(http.StatusInternalServerError, server.H{"error": "failed to export recipes: " + err.Error()})
		return
	}

	log.WithFields(log.Fields{
		"accountID":  acc.ID,
		"sourceID":   sourceID,
		"sourceType": accountSource.Type,
		"exported":   exported,
	}).Info("Recipes exported successfully")

	// Record the export as the last sync operation (best effort)
	if _, err := a.accountSourceService.UpdateAccountSource(acc.ID, sourceID, map[string]interface{}{
		"syncStatus":        models.SyncStatusSynced,
		"lastSyncedAt":      time.Now(),
		"lastSyncOperation": models.SyncOperationExport,
	}); err != nil {
		log.WithError(err).Warn("Could not record export operation on the account source")
	}

	c.JSON(http.StatusOK, ExportResponse{
		Exported: exported,
		Message:  "Exported recipes to the connected source",
	})
}

// oauthConnect initiates the OAuth flow for an account-specific source
// @Summary Initiate OAuth flow for account source
// @Description Initiate OAuth flow for connecting an account-specific source
// @Tags Account Sources
// @Produce json
// @Param sourceId path string true "Source ID"
// @Param redirect query string false "Redirect URL after OAuth"
// @Success 200 {object} AccountSourceOAuthResponse
// @Failure 400 {object} map[string]string "Bad request"
// @Failure 401 {object} map[string]string "Unauthorized"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Not found"
// @Router /accounts/me/sources/{sourceId}/connect [get]
func (a *AccountSourceAPI) oauthConnect(c *server.APICallContext) {
	// Get authenticated account from context
	acc, err := getAuthenticatedAccount(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
		return
	}

	sourceID := c.Param("sourceId")
	if sourceID == "" {
		c.JSON(http.StatusBadRequest, server.H{"error": "source ID is required"})
		return
	}

	// Get the account source to verify it exists and belongs to the user
	accountSource, err := a.accountSourceService.GetAccountSource(acc.ID, sourceID)
	if err != nil {
		log.WithError(err).Error("Failed to get account source")
		c.JSON(http.StatusInternalServerError, server.H{"error": "failed to get account source"})
		return
	}
	if accountSource == nil {
		c.JSON(http.StatusNotFound, server.H{"error": "account source not found"})
		return
	}

	// Check if the source type is enabled
	switch accountSource.Type {
	case models.GoogleDriveSource:
		if !IsDriveEnabled() {
			c.JSON(http.StatusBadRequest, server.H{"error": "Google Drive integration is disabled. Please enable drive.enabled in the configuration."})
			return
		}
	case models.LocalSource:
		if !IsLocalEnabled() {
			c.JSON(http.StatusBadRequest, server.H{"error": "Local source integration is disabled. Please enable local.enabled in the configuration."})
			return
		}
	}

	// Get redirect URL from query parameter or use default
	redirectURL := extractSourceRedirectOrDefault(c.Request.URL.Query())

	// Create OAuth state for account-specific flow
	state := auth.States.CreateAccountSourceState(
		redirectURL,
		false, // not signup
		acc.ID,
		sourceID,
		accountSource.Type,
	)
	if state == nil {
		c.JSON(http.StatusBadRequest, server.H{"error": "invalid redirect URL"})
		return
	}

	// Get OAuth config with the minimal scope (drive.file for Google Drive)
	// for account-specific connections (data minimization — GDPR)
	oAuthConfig, err := a.accountSourceService.OAuthLoginConfigForAccount()
	if err != nil {
		c.JSON(http.StatusBadRequest, server.H{"error": err.Error()})
		return
	}

	authURL := oAuthConfig.AuthCodeURL(state.StateString, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"))

	c.JSON(http.StatusOK, AccountSourceOAuthResponse{
		OAuthURL: authURL,
		State:    state.StateString,
	})
}

// oauthCallback handles the OAuth callback for account-specific sources
// @Summary OAuth callback for account source
// @Description Handles the OAuth callback after user authorizes the connection
// @Tags Account Sources
// @Produce json
// @Param sourceId path string true "Source ID"
// @Param state query string true "OAuth state"
// @Param code query string true "OAuth authorization code"
// @Success 302 "Redirect to return URL"
// @Failure 400 {object} map[string]string "Bad request"
// @Failure 401 {object} map[string]string "Unauthorized"
// @Failure 403 {object} map[string]string "Forbidden"
// @Router /accounts/me/sources/{sourceId}/oauth [get]
func (a *AccountSourceAPI) oauthCallback(c *server.APICallContext) {
	// Get authenticated account from context
	acc, err := getAuthenticatedAccount(c)
	if err != nil {
		// In OAuth callback, we can't always require authentication via token
		// because the user might not have a session yet.
		// Instead, we validate via the state parameter.
		// For now, we'll require authentication, but this might need adjustment
		c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
		return
	}

	sourceID := c.Param("sourceId")
	if sourceID == "" {
		c.String(http.StatusBadRequest, "Missing source ID")
		return
	}

	state := c.Query("state")
	code := c.Query("code")

	if state == "" || code == "" {
		c.String(http.StatusBadRequest, "Missing state or code parameter")
		return
	}

	// Find and delete the state (single-use)
	stateObj := auth.States.FindAndDelete(state)
	if stateObj == nil {
		log.WithField("state", state).Error("Invalid or expired OAuth state")
		c.String(http.StatusBadRequest, "Invalid or expired state")
		return
	}

	// Verify the authenticated account matches the OAuth state
	if acc.ID != stateObj.AccountID {
		log.WithFields(log.Fields{
			"expectedAccount": stateObj.AccountID,
			"actualAccount":   acc.ID,
		}).Error("Account mismatch in OAuth callback")
		c.String(http.StatusForbidden, "Account mismatch")
		return
	}

	// Verify the source ID matches
	if sourceID != stateObj.SourceID {
		log.WithFields(log.Fields{
			"expectedSource": stateObj.SourceID,
			"actualSource":   sourceID,
		}).Error("Source ID mismatch in OAuth callback")
		c.String(http.StatusForbidden, "Source ID mismatch")
		return
	}

	// Check if the source type is enabled
	switch stateObj.SourceType {
	case models.GoogleDriveSource:
		if !IsDriveEnabled() {
			log.Error("Google Drive integration is disabled. Please enable drive.enabled in the configuration.")
			c.String(http.StatusBadRequest, "Google Drive integration is disabled")
			return
		}
	case models.LocalSource:
		if !IsLocalEnabled() {
			log.Error("Local source integration is disabled. Please enable local.enabled in the configuration.")
			c.String(http.StatusBadRequest, "Local source integration is disabled")
			return
		}
	}

	// Complete the OAuth flow
	// This will store tokens (encrypted) and mark the source as connected
	err = a.accountSourceService.CompleteOAuthFlow(acc.ID, sourceID, code)
	if err != nil {
		log.WithError(err).Error("Failed to complete OAuth flow")
		// Redirect back with error
		errorURL := stateObj.URL
		if errorURL != "" {
			c.Redirect(http.StatusFound, errorURL+"?error=connection_failed")
		} else {
			c.String(http.StatusInternalServerError, "Failed to connect source")
		}
		return
	}

	// Redirect to the return URL
	if stateObj.URL != "" {
		c.Redirect(http.StatusFound, stateObj.URL)
	} else {
		c.String(http.StatusOK, "Connected successfully")
	}
}

// Request/Response types

// ConnectAccountSourceRequest represents a request to connect a new source
type ConnectAccountSourceRequest struct {
	SourceID string            `json:"sourceId"`
	Type     models.SourceType `json:"type"`
	Name     string            `json:"name"`
}

// UpdateAccountSourceRequest represents a request to update an account source
type UpdateAccountSourceRequest struct {
	Name    string `json:"name,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
}

// ExportRequest represents a request to export recipes
type ExportRequest struct {
	RecipeIDs []models.RecipeID `json:"recipeIds,omitempty"`
}

// AccountSourceResponse represents a response with an account source and OAuth URL
type AccountSourceResponse struct {
	models.AccountSource
	OAuthURL string `json:"oauthUrl,omitempty"`
}

// AccountSourceOAuthResponse represents a response with OAuth URL for connecting a source
type AccountSourceOAuthResponse struct {
	OAuthURL string `json:"oauthUrl"`
	State    string `json:"state"`
}

// SyncResponse represents a sync response
type SyncResponse struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// SyncStatusResponse represents a sync status response
type SyncStatusResponse struct {
	SyncStatus models.SourceSyncStatus `json:"syncStatus"`
}

// ImportResponse represents an import response
type ImportResponse struct {
	Imported int    `json:"imported"`
	Status   string `json:"status"`
}

// ExportResponse represents an export response
type ExportResponse struct {
	Exported int    `json:"exported"`
	Message  string `json:"message"`
}

// SourceConfigResponse represents the source configuration response
type SourceConfigResponse struct {
	DriveEnabled   bool                `json:"driveEnabled"`
	SupportedTypes []models.SourceType `json:"supportedTypes"`
}

// respondRateLimited writes a 429 response for a rate-limit error, including
// the Retry-After header (seconds until the next sync is allowed) when the
// error carries a wait duration. The human-readable wait time is part of the
// error message and therefore also surfaced by clients.
func respondRateLimited(c *server.APICallContext, err error, messagePrefix string) {
	var rlErr *RateLimitError
	if errors.As(err, &rlErr) {
		seconds := int64((rlErr.RetryAfter + time.Second - 1) / time.Second)
		c.Header("Retry-After", strconv.FormatInt(seconds, 10))
	}
	message := err.Error()
	if messagePrefix != "" {
		message = messagePrefix + message
	}
	c.JSON(http.StatusTooManyRequests, server.H{"error": message})
}

// getAuthenticatedAccount retrieves the authenticated account from the context
func getAuthenticatedAccount(c *server.APICallContext) (*models.Account, error) {
	// Get account from context - uses the account.AccountContextKey set by auth middleware
	value, exists := c.Get(account.AccountContextKey)
	if !exists {
		return nil, errors.New("authentication required")
	}
	acc, ok := value.(*models.Account)
	if !ok || acc == nil {
		return nil, errors.New("authentication required")
	}
	return acc, nil
}
