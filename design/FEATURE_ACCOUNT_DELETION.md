# Feature: Account Deletion with Cascade Recipe Deletion

## Overview

This document describes the design and implementation of the account deletion feature, which allows users to delete their account and all associated recipes in a single operation.

## Feature Description

### User Story
As an authenticated user, I want to be able to delete my account so that all my personal data (including my account information and all my recipes) is permanently removed from the system.

### Acceptance Criteria
- [ ] Authenticated users can delete their own account
- [ ] Deleting an account automatically deletes all recipes owned by that account
- [ ] The operation is permanent and cannot be undone
- [ ] Users must confirm the deletion before it proceeds
- [ ] After deletion, the user is automatically logged out
- [ ] Unauthenticated users cannot delete accounts
- [ ] Users cannot delete other users' accounts

## API Design

### New Endpoint

**DELETE /api/v1/accounts/me**

**Description:** Deletes the authenticated user's account and all their recipes.

**Authentication:** Required (valid JWT token)

**Authorization:** Only the authenticated user can delete their own account

**Request:**
- No request body required
- Requires valid authentication cookie

**Response:**
- **200 OK:** Account and all associated recipes deleted successfully
  ```json
  {
    "message": "account and all associated recipes deleted successfully"
  }
  ```
- **401 Unauthorized:** Authentication required or invalid token
  ```json
  {
    "error": "authentication required"
  }
  ```
- **401 Unauthorized:** Keycloak is disabled
  ```json
  {
    "error": "authentication is disabled"
  }
  ```
- **401 Unauthorized:** Invalid or unverified token
  ```json
  {
    "error": "invalid or unverified token"
  }
  ```
- **401 Unauthorized:** Account not found
  ```json
  {
    "error": "account not found"
  }
  ```
- **500 Internal Server Error:** Failed to delete account
  ```json
  {
    "error": "failed to delete account"
  }
  ```

**Error Codes:**
- `401` - Not authenticated or authentication disabled
- `500` - Internal server error during deletion

## Implementation

### Backend Changes

#### 1. New Interface: RecipeDeleter

**File:** `internal/features/account/api.go`

```go
type RecipeDeleter interface {
    DeleteRecipesByOwner(ownerID models.AccID) error
}
```

This interface defines the contract for deleting recipes by owner, allowing for dependency injection and easier testing.

#### 2. Modified AuthKeyCloakAPI Struct

**File:** `internal/features/account/api.go`

Added `recipeDeleter` field to the struct:

```go
type AuthKeyCloakAPI struct {
    handler        server.Handler
    repo           AccountRepository
    recipeDeleter  RecipeDeleter
    provider       *oidc.Provider
    keyCloakConfig *oauth2.Config
}
```

#### 3. Modified AddAuthAPIsToHandler Function

**File:** `internal/features/account/api.go`

Updated signature to accept RecipeDeleter:

```go
func AddAuthAPIsToHandler(handler server.Handler, repo AccountRepository, recipeDeleter RecipeDeleter)
```

#### 4. New Endpoint Registration

**File:** `internal/features/account/api.go`

Added to `prepareAPI()`:

```go
v1.DELETE("/accounts/me", a.handleDeleteAccount())
```

#### 5. New Handler: handleDeleteAccount

**File:** `internal/features/account/api.go`

Implementation:

```go
func (a *AuthKeyCloakAPI) handleDeleteAccount() func(c *server.APICallContext) {
    return func(c *server.APICallContext) {
        // 1. Verify Keycloak is enabled
        // 2. Get authenticated account from token
        // 3. Find account by OIDC identity (with email fallback)
        // 4. Delete all recipes owned by the account
        // 5. Delete the account
        // 6. Logout (delete token cookies)
        // 7. Return success
    }
}
```

**Key Logic:**
- Uses the same authentication flow as other protected endpoints
- Falls back to email lookup if OIDC identity not found
- Deletes recipes first (if RecipeDeleter is provided)
- Deletes account even if recipe deletion fails (logged but not blocking)
- Automatically logs out the user by deleting token cookies

#### 6. Implement RecipeDeleter in MongoDB Recipes Repository

**File:** `internal/features/recipes/recipes_mongo_db.go`

Add method:

```go
func (r *MongoRecipeRepository) DeleteRecipesByOwner(ownerID models.AccID) error {
    // Delete all recipes where Owner == ownerID
    // Returns error if deletion fails
}
```

#### 7. Update Main Server Initialization

**File:** `main.go`

Update the call to `AddAuthAPIsToHandler` to pass the recipes repository:

```go
// recipesDB implements RecipeDeleter
account.AddAuthAPIsToHandler(handler, accountRepo, recipesDB)
```

### Frontend Changes

#### 1. New API Function: deleteAccount

**File:** `src/api/auth.ts`

```typescript
/**
 * Delete the authenticated user's account and all their recipes.
 * This is a permanent action that cannot be undone.
 * 
 * DELETE /api/v1/accounts/me
 * Requires authentication.
 */
export async function deleteAccount(): Promise<void> {
  const response = await authenticatedFetch('/api/v1/accounts/me', {
    method: 'DELETE',
  });
  
  if (!response.ok) {
    const errorText = await response.text().catch(() => 'Unknown error');
    throw new Error(`Failed to delete account: HTTP ${response.status}: ${errorText}`);
  }
}
```

#### 2. Add Delete Button to Account Component

**File:** `src/common/components/Account.tsx`

- Add a "Delete Account" button
- Show confirmation dialog before deletion
- Call `deleteAccount()` on confirmation
- Redirect to login page after successful deletion

**UI Elements:**
- Delete button (red color, prominent)
- Confirmation dialog with warning
- Confirmation requires typing "DELETE" or similar
- Loading state during deletion

#### 3. Add Confirmation Dialog Component

**File:** `src/common/components/DeleteAccountDialog.tsx` (new)

Reusable confirmation dialog:

```typescript
interface DeleteAccountDialogProps {
  open: boolean;
  onClose: () => void;
  onConfirm: () => void;
  loading: boolean;
}

export function DeleteAccountDialog(props: DeleteAccountDialogProps) {
  const [confirmationText, setConfirmationText] = useState('');
  const [error, setError] = useState('');
  
  const handleConfirm = () => {
    if (confirmationText !== 'DELETE') {
      setError('Please type "DELETE" to confirm');
      return;
    }
    props.onConfirm();
  };
  
  return (
    <Dialog open={props.open} onClose={props.onClose}>
      <DialogTitle>Delete Account</DialogTitle>
      <DialogContent>
        <Typography>
          This will permanently delete your account and all your recipes.
          This action cannot be undone.
        </Typography>
        <TextField
          label="Type 'DELETE' to confirm"
          value={confirmationText}
          onChange={(e) => setConfirmationText(e.target.value)}
          fullWidth
          sx={{ mt: 2 }}
        />
        {error && <Typography color="error">{error}</Typography>}
      </DialogContent>
      <DialogActions>
        <Button onClick={props.onClose} disabled={props.loading}>Cancel</Button>
        <Button onClick={handleConfirm} color="error" disabled={props.loading}>
          {props.loading ? <CircularProgress size={24} /> : 'Delete Account'}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
```

## Database Changes

No schema changes required. The existing schema already supports:
- Deleting accounts from the `accounts` collection
- Deleting recipes from the `recipes` collection
- The `Owner` field in recipes is used to filter recipes by owner

## Security Considerations

### Authentication
- Only authenticated users can call the endpoint
- Token must be valid and not expired
- Email must be verified

### Authorization
- Users can only delete their own account
- The `sub` claim from the JWT is used to identify the account
- Fallback to email lookup for edge cases (Keycloak redeploy)

### Data Deletion
- **Cascade deletion:** All recipes owned by the account are deleted
- **Permanent:** Deletion is permanent, no trash/recycle bin
- **Atomic operations:** Recipe deletion and account deletion are separate operations
  - If recipe deletion fails, account deletion still proceeds (error is logged)

### Rate Limiting
- Consider adding rate limiting to prevent brute force attacks
- Current implementation does not include rate limiting (can be added later)

## Error Handling

### Backend Errors
- `401 Unauthorized` - Not logged in, token invalid, or authentication disabled
- `500 Internal Server Error` - Database error during deletion

### Frontend Errors
- Show user-friendly error messages
- Clear loading state on error
- Allow retry

## Testing

### Backend Tests

**File:** `internal/features/account/api_test.go`

Test cases:
1. Unauthenticated user cannot delete account (401)
2. Authenticated user can delete their own account (200)
3. All recipes owned by the account are deleted
4. Token cookies are cleared after deletion
5. Non-existent account returns 401

**File:** `internal/features/recipes/recipes_mongo_db_test.go`

Test cases:
1. `DeleteRecipesByOwner` deletes only recipes with matching owner
2. `DeleteRecipesByOwner` returns error if database fails
3. `DeleteRecipesByOwner` returns success if no recipes found

### Frontend Tests

**File:** `src/api/auth.test.ts`

Test cases:
1. `deleteAccount` calls correct endpoint with DELETE method
2. `deleteAccount` includes credentials
3. `deleteAccount` throws error on non-200 response

**File:** `src/common/components/Account.test.tsx`

Test cases:
1. Delete button is visible when authenticated
2. Delete button is not visible when not authenticated
3. Clicking delete opens confirmation dialog
4. Confirmation dialog requires typing "DELETE"
5. After deletion, user is redirected to login page

## Deployment Considerations

### Backward Compatibility
- This is a new endpoint, no breaking changes
- Existing functionality is not affected

### Database Migration
- No migration required
- Works with existing database schema

### Rollback Plan
- If issues arise, simply redeploy with previous version
- No database rollback needed

## Open Questions

1. **Should we implement a grace period?**
   - Currently: Immediate deletion
   - Alternative: Mark account as "deleted" and purge after X days

2. **Should we send a confirmation email?**
   - Currently: No email notification
   - Alternative: Send email before or after deletion

3. **Should we allow account recovery?**
   - Currently: No recovery possible
   - Alternative: Store deleted accounts for X days before permanent deletion

4. **What about account sources?**
   - Currently: Only recipes are deleted, not account sources
   - Alternative: Add cascade delete for account sources
   - **Resolved (design)**: `FEATURE_LOCAL_SOURCE_STORAGE.md` §7 adds a
     `SourceDeleter` cascade (`DeleteAllAccountSources`) to account deletion,
     including deletion of local source folders.

## Future Enhancements

1. **Soft delete** - Mark account as deleted instead of permanent deletion
2. **Account recovery** - Allow users to recover deleted accounts within a grace period
3. **Email notification** - Send confirmation email before/after deletion
4. **Data export** - Allow users to export their data before deletion
5. **Audit logging** - Log account deletions for administrative purposes

## References

- [OIDC Standard](https://openid.net/connect/)
- [Keycloak Documentation](https://www.keycloak.org/documentation)
- [MongoDB Delete Operations](https://www.mongodb.com/docs/manual/reference/method/db.collection.deleteMany/)

## Version History

| Version | Date | Author | Changes |
|---------|------|--------|---------|
| 1.0 | 2026-12-04 | Vibe | Initial design |
