// SPDX-License-Identifier: MIT

package recipes

import (
	"errors"
	"net/http"

	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"
	"github.com/ottenwbe/recipes-manager/models"
)

// currentAccount returns the account of the authenticated user from the gin
// context (set by the auth middleware under account.AccountContextKey).
// When keycloak authentication is disabled, operations require the explicit
// security.allowUnauthenticatedWrites development setting, which allows the
// API to be exercised without an authenticated account.
//
// In that development mode we return a placeholder account whose ID is the
// nil UUID. This keeps acc non-nil so handlers can safely use acc.ID (e.g. for
// visibility filtering and ownership checks) without special-casing nil;
// recipes created in dev mode are owned by the nil UUID.
func currentAccount(c *server.APICallContext, cfg config.RecipeConfig) (*models.Account, error) {
	if !cfg.GetBool(auth.KeycloakEnabledCfg) {
		if !cfg.GetBool(auth.AllowUnauthenticatedWritesCfg) {
			return nil, errors.New("authentication required")
		}
		return &models.Account{}, nil
	}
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

// requireAccount returns the authenticated account for this request. On
// authentication failure it writes the 401 response itself and returns
// false, so handlers can simply:
//
//	acc, ok := requireAccount(c, cfg)
//	if !ok {
//		return
//	}
//
// It never returns a nil account together with true (currentAccount either
// fails or returns the dev-mode placeholder), so acc is safe to use after
// the ok check.
func requireAccount(c *server.APICallContext, cfg config.RecipeConfig) (*models.Account, bool) {
	acc, err := currentAccount(c, cfg)
	if err != nil || acc == nil {
		c.JSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
		return nil, false
	}
	return acc, true
}
