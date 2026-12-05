// SPDX-License-Identifier: MIT

package account

import (
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/ottenwbe/recipes-manager/models"
)

// AccountContextKey is the gin context key under which the authenticated
// account is stored for downstream handlers.
const AccountContextKey = "account"

// OnAuthenticatedCallback creates a callback function for the OAuth middleware that
// validates the authenticated user against the account repository.
//
// This function can be used to create account-specific authentication validation
// that can be passed to the OAuth middleware.
func OnAuthenticatedCallback(repo AccountRepository) func(c *gin.Context, claims map[string]interface{}) error {
	return func(c *gin.Context, claims map[string]interface{}) error {
		_, err := findAccountFromClaims(c, repo, claims)
		return err
	}
}

// OnAuthenticatedWithTypeCallback creates a callback that also validates the account type.
// This can be used when you need to ensure the authenticated user has a specific account type.
func OnAuthenticatedWithTypeCallback(repo AccountRepository, expectedType models.Type) func(c *gin.Context, claims map[string]interface{}) error {
	return func(c *gin.Context, claims map[string]interface{}) error {
		acc, err := findAccountFromClaims(c, repo, claims)
		if err != nil {
			return err
		}

		if acc.Type != expectedType {
			return errors.New("account type not authorized")
		}

		return nil
	}
}

// findAccountFromClaims extracts the email claim, looks up the corresponding
// account in the repository and stores it in the gin context.
// SECURITY: If an account exists by email but with a different OIDC identity,
// this is treated as a potential account takeover attempt and is rejected.
func findAccountFromClaims(c *gin.Context, repo AccountRepository, claims map[string]interface{}) (*models.Account, error) {
	email, ok := claims["email"].(string)
	if !ok || len(email) == 0 {
		return nil, errors.New("email claim missing in id token")
	}
	emailVerified, ok := claims["email_verified"].(bool)
	if !ok || !emailVerified {
		return nil, errors.New("email claim is not verified")
	}
	issuer, ok := claims["iss"].(string)
	if !ok || issuer == "" {
		return nil, errors.New("OIDC issuer claim missing in id token")
	}
	subject, ok := claims["sub"].(string)
	if !ok || subject == "" {
		return nil, errors.New("OIDC subject claim missing in id token")
	}
	acc, err := repo.FindAccountByIdentity(issuer, subject)
	if err != nil {
		// Account not found by OIDC identity, try by email
		acc, err = repo.FindAccountByEmail(email)
		if err != nil {
			return nil, errors.New("account not found")
		}
		// SECURITY CRITICAL: Account exists by email but with DIFFERENT OIDC identity
		// This could be an account takeover attempt.
		// Check if the existing account has a different OIDC identity
		if acc.OIDCIssuer != issuer || acc.OIDCSubject != subject {
			// Reject this authentication attempt to prevent account takeover
			return nil, errors.New("OIDC identity mismatch - account exists with different identity")
		}
		// Found by email with matching OIDC identity - this can happen when Keycloak is redeployed
	}

	// Store the account in the context for downstream handlers
	c.Set(AccountContextKey, acc)
	return acc, nil
}
