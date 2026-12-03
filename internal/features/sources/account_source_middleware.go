// SPDX-License-Identifier: MIT

package sources

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/models"
	log "github.com/sirupsen/logrus"
)

// AccountSourceMiddleware verifies that the authenticated account owns the source.
// This provides IDOR (Insecure Direct Object Reference) protection.
// The account is always derived from the authenticated token (account.AccountContextKey),
// never from client input.
func AccountSourceMiddleware(accountSourceService AccountSourceService) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Get the authenticated account from context
		acc, err := getAuthenticatedAccountFromContext(c)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
			c.Abort()
			return
		}

		// Get source ID from URL parameter
		sourceID := c.Param("sourceId")
		if sourceID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "source ID is required"})
			c.Abort()
			return
		}

		// Verify the account has access to this source
		accountSource, err := accountSourceService.GetAccountSource(acc.ID, sourceID)
		if err != nil {
			log.WithError(err).Error("Failed to check account source ownership")
			c.JSON(http.StatusInternalServerError, gin.H{"error": "access denied"})
			c.Abort()
			return
		}

		if accountSource == nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "access denied - source does not belong to this account"})
			c.Abort()
			return
		}

		// Store the account source in the context for use by handlers
		c.Set("accountSource", accountSource)

		// Continue to the next handler
		c.Next()
	}
}

// chainMiddleware composes a gin middleware with an API handler so the
// ownership middleware can guard routes registered via server.Routes
// (which only accept plain handler funcs). If the middleware aborts the
// request, the handler is not called.
func chainMiddleware(mw gin.HandlerFunc, next func(c *server.APICallContext)) func(c *server.APICallContext) {
	return func(c *server.APICallContext) {
		mw(c)
		if !c.IsAborted() {
			next(c)
		}
	}
}

// getAuthenticatedAccountFromContext retrieves the authenticated account from the gin context
func getAuthenticatedAccountFromContext(c *gin.Context) (*models.Account, error) {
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
