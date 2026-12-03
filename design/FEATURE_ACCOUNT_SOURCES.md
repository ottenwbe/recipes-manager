# Feature: Account-Specific Sources

## 📋 Overview

This feature introduces the ability to configure external recipe sources on a per-account basis. **Phase 1 is restricted to Google Drive only**, as it's already implemented in the non-account version. Each user can connect their own Google Drive account and import/export recipes to/from their personal storage. This enables a multi-user deployment where each user manages their own external integrations.

**Note**: While the design supports multiple source types (Google Drive, Dropbox, etc.), the initial implementation focuses solely on Google Drive to maintain scope and leverage existing code.

### **📌 Implementation Approach: Extend the Existing `sources` Package**

**Decision: extend the existing `internal/features/sources` package** — do *not* create a parallel `account_sources` package. The `SourceClient` interface already declares per-account methods (`ConnectOAuthForAccount`, `ConnectedForAccount`, `RecipesForAccount`, `DisconnectAccount` in `source.go`), and `SourceDescription` already has an `AccountID` field — so the per-account support is half-built already and the new mapping model (`AccountSource`) plus its repository belong in the same package.

The existing `sources` package will be extended to support both:
1. **Global sources** - Existing behavior, shared across all users
2. **Account-specific sources** - New behavior, each user has their own source connections

**Key Changes Required:**
1. Add `AccountSource` model + repository (per-account mappings) — see §1
2. Extend repository to filter by account
3. Modify OAuth flows to store tokens per account-source combination (encrypted, see §5)
4. Add account ownership verification on every account-source endpoint (account is always derived from the token, never from client input)
5. Update API endpoints to support account context

**Benefits of this approach:**
- Single package to maintain
- Clean migration path
- Backward compatible with existing global sources
- Leverages existing code (`DriveClient`, the `...ForAccount` client methods, `auth.States`)

### 🎯 Goals

**Phase 1 (Google Drive Only):**
1. **User Isolation**: Each account has its own Google Drive source configuration
2. **Personal Data**: Users only see and manage their own connected Google Drive account
3. **Flexibility**: Users can connect multiple Google Drive accounts
4. **Security**: OAuth tokens and credentials are stored securely per-account
5. **Seamless Experience**: Import/export operations work with the authenticated user's Google Drive

**Future Phases:**
- Extend to other source types (Dropbox, OneDrive, etc.)
- Add source type discovery
- Support source templates

### 🚫 Non-Goals

- Sharing sources between accounts
- Global/admin-configured sources (out of scope for this feature)
- Source access control beyond ownership
- Source discovery or marketplace

---

## 🎨 User Stories

### **As a logged-in user:**
**Phase 1 (Google Drive):**
- I want to connect my Google Drive account to import recipes
- I want to connect multiple Google Drive accounts
- I want to see which Google Drive accounts are connected to my account
- I want to disconnect a Google Drive account from my account
- I want to import recipes from my connected Google Drive
- I want to export recipes to my connected Google Drive
- I want to see the sync status of my Google Drive
- I want to manually trigger a sync for my Google Drive

**Future:**
- Connect other cloud storage providers (Dropbox, OneDrive, etc.)

### **As an administrator:**
- I want to see which users have connected sources
- I want to understand source usage across the system
- I want to disable specific source types if needed

---

## 🏗️ Technical Design

**Note**: This design describes a generic multi-source architecture, but **Phase 1 implementation is limited to Google Drive only**. All examples and code snippets will focus on Google Drive, while the architecture supports future expansion to other source types.

**Implementation Strategy**: Extend the existing `internal/features/sources` package to support account-specific sources while maintaining backward compatibility with global sources.

### **1. Data Model Changes**

#### **Account Source Model** (`models/models.go`)

```go
// SourceType identifies the type of external source
type SourceType string

const (
	// GoogleDriveSource is a Google Drive source (Phase 1)
	GoogleDriveSource SourceType = "google-drive"
	// DropboxSource is a Dropbox source (Future Phase)
	DropboxSource SourceType = "dropbox"
	// LocalSource is a local filesystem source (for testing, Phase 1)
	LocalSource SourceType = "local"
)

// AccountSource represents a user's connection to an external recipe source
type AccountSource struct {
	// ID is the unique identifier for this account-source mapping
	// (bson key "id" for consistency with the rest of the codebase, not "_id")
	ID models.AccID `json:"id" bson:"id"`

	// AccountID is the ID of the account that owns this source
	AccountID models.AccID `json:"accountId" bson:"accountId"`

	// SourceID is the ID of the source configuration
	SourceID string `json:"sourceId" bson:"sourceId"`

	// Type is the type of source (e.g., "google-drive", "dropbox")
	Type SourceType `json:"type" bson:"type"`

	// Name is a user-friendly name for this source connection
	Name string `json:"name" bson:"name"`

	// Config contains source-specific secrets (OAuth access/refresh tokens).
	// NEVER serialized to JSON (json:"-") and NEVER logged. Stored
	// ENCRYPTED at rest (app-level AES-GCM; see Security Considerations) —
	// do NOT follow the existing global-source pattern of a plaintext
	// token-<id>.json file on disk.
	Config map[string]string `json:"-" bson:"config"`
	
	// ConnectedAt is when the source was first connected
	ConnectedAt time.Time `json:"connectedAt" bson:"connectedAt"`
	
	// LastSyncedAt is when the source was last synchronized
	LastSyncedAt time.Time `json:"lastSyncedAt" bson:"lastSyncedAt"`
	
	// SyncStatus is the current synchronization status
	SyncStatus SourceSyncStatus `json:"syncStatus" bson:"syncStatus"`
	
	// Enabled indicates if this source is active
	Enabled bool `json:"enabled" bson:"enabled"`
}

// SourceSyncStatus represents the synchronization status of a source
type SourceSyncStatus string

const (
	// SyncStatusUnknown means the sync status is not known
	SyncStatusUnknown SourceSyncStatus = "unknown"
	// SyncStatusSynced means the source is up to date
	SyncStatusSynced SourceSyncStatus = "synced"
	// SyncStatusSyncing means a sync is currently in progress
	SyncStatusSyncing SourceSyncStatus = "syncing"
	// SyncStatusError means the last sync failed
	SyncStatusError SourceSyncStatus = "error"
)
```

#### **Source Model Extension** (`models/models.go`)

Extend the existing `Source` model to support account-specific features:

```go
// Source represents an external recipe source configuration
type Source struct {
	// ID is the unique identifier for this source
	ID string `json:"id" bson:"_id"`
	
	// Type is the type of source
	Type SourceType `json:"type" bson:"type"`
	
	// Name is a display name for this source
	Name string `json:"name" bson:"name"`
	
	// IsGlobal indicates if this is a global (system-wide) source
	// If false, this source is only accessible via AccountSource mappings
	IsGlobal bool `json:"isGlobal" bson:"isGlobal"`
	
	// CreatedAt is when the source was created
	CreatedAt time.Time `json:"createdAt" bson:"createdAt"`
}
```

---

### **2. Database Changes**

#### **MongoDB Collections**

**New Collection: `account_sources`**
- Stores the mapping between accounts and their connected sources
- Indexes needed:
  ```go
  // Index on AccountID for fast lookups
  accountSourceIndex := mongo.IndexModel{
      Keys:    bson.D{{Key: "accountId", Value: 1}},
      Options: options.Index().SetUnique(false),
  }
  
  // Compound index for account + source lookups
  accountSourceCompoundIndex := mongo.IndexModel{
      Keys:    bson.D{
          {Key: "accountId", Value: 1},
          {Key: "sourceId", Value: 1},
      },
      Options: options.Index().SetUnique(true),
  }
  
  // Index on Type for filtering by source type
  typeIndex := mongo.IndexModel{
      Keys:    bson.D{{Key: "type", Value: 1}},
      Options: options.Index().SetUnique(false),
  }
  ```

**Modified Collection: `sources`**
- Add `isGlobal` field to distinguish global from per-account sources
- Add index on `type` for filtering

---

### **3. API Changes**

#### **Account Sources Endpoints**

**New Endpoints:**

| Method | Endpoint | Description | Auth Required |
|--------|----------|-------------|---------------|
| GET | `/api/v1/accounts/me/sources` | List all sources connected to the authenticated account | ✅ Yes |
| POST | `/api/v1/accounts/me/sources` | Connect a new source to the account | ✅ Yes |
| GET | `/api/v1/accounts/me/sources/{sourceId}` | Get details of a specific account source | ✅ Yes |
| PUT | `/api/v1/accounts/me/sources/{sourceId}` | Update an account source (e.g., rename) | ✅ Yes |
| DELETE | `/api/v1/accounts/me/sources/{sourceId}` | Disconnect a source from the account | ✅ Yes |
| POST | `/api/v1/accounts/me/sources/{sourceId}/sync` | Trigger manual sync for a source | ✅ Yes |
| GET | `/api/v1/accounts/me/sources/{sourceId}/status` | Get sync status of a source | ✅ Yes |

**Authorization rules for all of the above:**
- The account is **always derived from the authenticated token** (`account.AccountContextKey`, set by the auth middleware) — never from a request parameter or body. Responses may *show* `accountId`, but must never *accept* it.
- These paths are **not** in the middleware's exempt lists, so they require a valid token whenever Keycloak is enabled.
- Caveat: when `keycloak.enabled=false` (dev mode), `currentAccount` returns the zero account, so all dev-mode users share it and cross-account isolation silently collapses — fine for local dev, never for production.
- Every `{sourceId}` lookup must be scoped by the authenticated account (IDOR protection): `GetAccountSource(acc.ID, sourceID)`, 403 on mismatch.

**Request/Response Examples:**

**List Account Sources:**
```
GET /api/v1/accounts/me/sources

Response (200):
[
  {
    "id": "acc123-source456",
    "accountId": "acc123",
    "sourceId": "src456",
    "type": "google-drive",
    "name": "My Google Drive",
    "connectedAt": "2024-12-18T10:00:00Z",
    "lastSyncedAt": "2024-12-18T11:00:00Z",
    "syncStatus": "synced",
    "enabled": true
  },
  {
    "id": "acc123-source789",
    "accountId": "acc123",
    "sourceId": "src789",
    "type": "dropbox",
    "name": "My Dropbox",
    "connectedAt": "2024-12-17T14:30:00Z",
    "lastSyncedAt": "2024-12-18T10:30:00Z",
    "syncStatus": "error",
    "enabled": true
  }
]
```

**Connect a Source:**
```
POST /api/v1/accounts/me/sources

Request:
{
  "sourceId": "google-drive",
  "type": "google-drive",
  "name": "My Google Drive"
}

Response (201):
{
  "id": "acc123-source456",
  "accountId": "acc123",
  "sourceId": "google-drive",
  "type": "google-drive",
  "name": "My Google Drive",
  "connectedAt": "2024-12-18T12:00:00Z",
  "syncStatus": "unknown",
  "enabled": true
}

// The response includes a redirect URL for OAuth flow
// Or for sources that don't need OAuth, it's ready to use immediately
```

**Trigger Sync:**
```
POST /api/v1/accounts/me/sources/acc123-source456/sync

Response (202):
{
  "status": "syncing",
  "message": "Sync started successfully"
}
```

#### **Modified Endpoints:**

**Import from Source:**
```
PATCH /api/v1/accounts/me/sources/{sourceId}/recipes

// This replaces the existing PATCH /api/v1/sources/{source}/recipes
// Now it only imports recipes for the authenticated account's source
```

**Export to Source:**
```
POST /api/v1/accounts/me/sources/{sourceId}/recipes

// Export recipes to the account's connected source
{
  "recipeIds": ["recipe1", "recipe2", "recipe3"]
}
```

---

### **4. Backend Service Changes**

#### **Account Source Service** (extend `internal/features/sources/`)

Per the implementation approach above, there is **no new `account_sources` package** — everything lives in the existing `sources` feature package:
```
internal/features/sources/
├── account_source.go        # AccountSource model + repository interface
├── account_source_db.go     # MongoDB repository (account_sources collection)
├── source_api.go            # + account-source endpoints (see §3)
├── oauth handlers           # + per-account OAuth callback handling
└── sync logic               # + account-scoped sync (see §7)
```

**AccountSourceService Interface:**
```go
package account_sources

import (
	"github.com/ottenwbe/recipes-manager/models"
)

// AccountSourceService manages account-source mappings
type AccountSourceService interface {
	// GetAccountSources returns all sources for an account
	GetAccountSources(accountID models.AccID) ([]AccountSource, error)
	
	// GetAccountSource returns a specific account source
	GetAccountSource(accountID models.AccID, sourceID string) (*AccountSource, error)
	
	// CreateAccountSource creates a new account-source mapping
	CreateAccountSource(accountID models.AccID, sourceType models.SourceType, name string) (*AccountSource, error)
	
	// UpdateAccountSource updates an account source
	UpdateAccountSource(accountID models.AccID, sourceID string, updates map[string]interface{}) (*AccountSource, error)
	
	// DeleteAccountSource removes an account-source mapping
	DeleteAccountSource(accountID models.AccID, sourceID string) error
	
	// StartOAuthFlow initiates the OAuth flow for a source
	StartOAuthFlow(accountID models.AccID, sourceID string, redirectURL string) (string, error)
	
	// CompleteOAuthFlow completes the OAuth flow and stores tokens
	CompleteOAuthFlow(accountID models.AccID, sourceID string, code string) error
	
	// TriggerSync triggers a sync for an account source
	TriggerSync(accountID models.AccID, sourceID string) error
	
	// GetSyncStatus returns the current sync status
	GetSyncStatus(accountID models.AccID, sourceID string) (SourceSyncStatus, error)
}
```

#### **Source Service Modifications** (`internal/features/sources/`)

Modify the existing source service to support account-specific operations:

```go
// SourceService now accepts an optional account context
type SourceService interface {
	// Existing methods for global sources
	ListSources() []Source
	GetSource(id string) *Source
	
	// New methods that support account filtering
	ListSourcesForAccount(accountID models.AccID) ([]Source, error)
	GetSourceForAccount(accountID models.AccID, sourceID string) (*Source, error)
	
	// Sync methods with account context
	SyncSourceForAccount(accountID models.AccID, sourceID string) error
	
	// OAuth callback handler with account context
	HandleOAuthCallbackForAccount(accountID models.AccID, sourceID string, code string) error
}
```

---

### **5. OAuth Flow Modifications**

#### **Per-Account OAuth State**

The existing `State` struct in the account package needs to be extended to support account-specific OAuth flows:

```go
// State represents the OAuth state for a connection request
type State struct {
	// Existing fields
	StateString string
	ReturnURL   string
	Signup      bool
	
	// New fields for account-specific sources
	AccountID models.AccID
	SourceID  string
	SourceType models.SourceType
}

// States is a global registry of valid states
var States = NewStateRegistry()
```

#### **Account-Specific OAuth Handlers**

Modify the OAuth handlers to:
1. Store the account ID and source ID in the state
2. Verify the authenticated account matches the OAuth state
3. Store OAuth tokens in the account-source mapping — **encrypted** (see Security Considerations)
4. **Validate `ReturnURL` before redirecting**: only allow same-origin or explicitly allowlisted URLs (e.g., configured UI origin). Never redirect to a raw client-supplied URL — that is an open-redirect/phishing vector. (The Keycloak flow deliberately hardcodes its redirect for the same reason.)
5. Register a **single fixed OAuth redirect URI** with Google; per-account flows are distinguished by the state, not by per-account redirect URIs.

Notes on the existing state store (`internal/server/auth`):
- `auth.States` entries are single-use (`FindAndDelete`) and now have a 10-minute TTL + a 10k-entry cap — per-account source states inherit this automatically. Keep secrets out of the `State` struct (it is logged as JSON on creation).
- Request the **minimal Google scope** `drive.file` (only files created by the app), NOT the current `drive.DriveScope` (full Drive access) used by the global source.

```go
// In internal/features/account_sources/oauth_handler.go

// handleOAuthCallback handles the OAuth callback for account-specific sources
func (a *AccountSourcesAPI) handleOAuthCallback(c *server.APICallContext) {
	state := c.Query("state")
	code := c.Query("code")

	// Find and delete the state (single-use; TTL enforced by the state registry)
	stateObj := States.FindAndDelete(state)
	if stateObj == nil {
		log.WithField("state", state).Error("Invalid state")
		c.Redirect(http.StatusBadRequest, "/error?message=Invalid state")
		return
	}

	// The account always comes from the authenticated token, never from the request
	acc, err := currentAccount(c) // reads account.AccountContextKey
	if err != nil {
		log.WithError(err).Error("Authentication required")
		c.Redirect(http.StatusUnauthorized, "/401")
		return
	}

	if acc.ID != stateObj.AccountID {
		log.WithFields(log.Fields{
			"expected": stateObj.AccountID,
			"actual": acc.ID,
		}).Error("Account mismatch")
		c.Redirect(http.StatusForbidden, "/403")
		return
	}

	// Complete the OAuth flow and store tokens (encrypted) in the account-source mapping
	err = accountSourcesService.CompleteOAuthFlow(acc.ID, stateObj.SourceID, code)
	if err != nil {
		log.WithError(err).Error("Failed to complete OAuth flow")
		c.Redirect(http.StatusInternalServerError, "/error?message=Failed to connect source")
		return
	}

	// Redirect only to a validated URL (same-origin / allowlist) — never raw client input
	if returnURL := validatedReturnURL(stateObj.ReturnURL); returnURL != "" {
		c.Redirect(http.StatusFound, returnURL)
	} else {
		c.Redirect(http.StatusFound, "/settings/sources")
	}
}

// validatedReturnURL returns the URL if it is same-origin or on the configured
// allowlist, and "" otherwise (prevents open redirects).
func validatedReturnURL(url string) string { /* allowlist check */ return "" }
```

---

### **6. Middleware Changes**

#### **Account Source Middleware**

Add middleware to verify that a user has access to a specific source:

```go
// AccountSourceMiddleware verifies that the authenticated account owns the source
func AccountSourceMiddleware(accountSourcesService AccountSourceService) gin.HandlerFunc {
	return func(c *gin.Context) {
		sourceID := c.Param("sourceId")

		// The account always comes from the token (account.AccountContextKey), never the request
		acc, err := currentAccount(c)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
			return
		}

		// Verify the account has access to this source (IDOR protection)
		accountSource, err := accountSourcesService.GetAccountSource(acc.ID, sourceID)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusForbidden, server.H{"error": "access denied"})
			return
		}

		// Store the account source in the context
		c.Set("accountSource", accountSource)
		c.Next()
	}
}
```

---

### **7. Sync Service**

#### **Account-Specific Sync**

Create a sync service that handles synchronization for account-specific sources:

```go
// SyncService manages synchronization of account sources
type SyncService struct {
	sourceService        sources.SourceService
	accountSourceService AccountSourceService
	recipeService        recipes.RecipeDB
	// ... other dependencies
}

// SyncAccountSource syncs recipes from an account's source
func (s *SyncService) SyncAccountSource(accountID models.AccID, sourceID string) error {
	// Get the account source
	accountSource, err := s.accountSourceService.GetAccountSource(accountID, sourceID)
	if err != nil {
		return err
	}
	
	// Update sync status
	err = s.accountSourceService.UpdateAccountSource(accountID, sourceID, map[string]interface{}{
		"syncStatus": models.SyncStatusSyncing,
	})
	if err != nil {
		return err
	}
	
	// Get the source
	source, err := s.sourceService.GetSourceForAccount(accountID, sourceID)
	if err != nil {
		return err
	}
	
	// Perform the sync
	err = s.syncFromSource(source, accountSource)
	if err != nil {
		// Update status to error
		s.accountSourceService.UpdateAccountSource(accountID, sourceID, map[string]interface{}{
			"syncStatus":    models.SyncStatusError,
			"lastSyncedAt":  time.Now(),
		})
		return err
	}
	
	// Update status to synced
	err = s.accountSourceService.UpdateAccountSource(accountID, sourceID, map[string]interface{}{
		"syncStatus":    models.SyncStatusSynced,
		"lastSyncedAt":  time.Now(),
	})
	return err
}

// syncFromSource performs the actual sync from a source
func (s *SyncService) syncFromSource(source *sources.Source, accountSource *AccountSource) error {
	// Use the source's existing sync logic
	// But filter recipes by the account's ID

	// For imports: recipes from the source are assigned to the account
	// (recipe.Owner = accountSource.AccountID — composes with the recipe
	// ownership feature; imported recipes must never be world-assigned)
	// For exports: only recipes owned by the account are exported
	// (recipes.ListByOwner(accountSource.AccountID))

	return nil
}
```

**Sync safety rules:**
- **Imports parse untrusted Drive files**: cap file count and file size, parse defensively, and sanitize picture/file names against path traversal before storing (see `sources/images.go`).
- **Prevent overlapping syncs** per account-source: atomically claim the `syncing` status (e.g., `FindOneAndUpdate` with `syncStatus != "syncing"` filter) so double-triggers 409 instead of racing.
- **Rate-limit manual sync triggers** (the global per-IP limiter applies; additionally cap syncs per account-source per hour).
- **Export scope**: only `ListByOwner(account.ID)` — never export another account's recipes.

---

## **📋 Implementation Plan**

**Note**: Phase 1 focuses exclusively on Google Drive sources. The architecture is designed to support additional source types in future phases.

### **Phase 1: Data Model & Database (Google Drive Only)**
- [x] Add `AccountSource` model to `models/models.go`
- [x] Extend `Source` model with `IsGlobal` field
- [x] Create `account_sources` collection in MongoDB
- [x] Add indexes for `account_sources` collection
- [x] Create migration script for existing data (`cmd/migrateaccountsources`, `make migrate-account-sources`)

### **Phase 2: Service Layer**
- [x] Service interface + implementation in the existing `sources` package (per the decision above, no separate `account_sources` package): `AccountSourceService` in `account_source_service.go`
- [x] Implement MongoDB repository for account sources (`account_source_db.go`, `account_sources` collection, compound unique index on `accountId`+`sourceId`)
- [x] Modify `sources` package to support account filtering (`Sources.ListByAccount` / `...ByAccount` accessors with per-account map)
- [x] Create sync service for account-specific sources (`sync_service.go`: overlap guard, 1/h rate limit, disabled-source check, owner-safe upsert)

### **Phase 3: API Layer**
- [x] Add new endpoints for account sources management (`/api/v1/accounts/me/sources...` in `account_source_api.go`)
- [ ] Modify existing source endpoints to support account context (global `/api/v1/sources` left as-is for backward compatibility; account context via the new endpoints)
- [x] Add OAuth handlers for account-specific sources (`.../connect`, `.../oauth`)
- [x] Add middleware for account-source authorization (`AccountSourceMiddleware`, wired onto every `:sourceId` route)

### **Phase 4: OAuth Flow**
- [x] Extend state management to support account context (`auth.States.CreateAccountSourceState`, single-use, TTL, account+source bound)
- [x] Modify OAuth callback handlers (account and source ID verified against the state)
- [x] Store OAuth tokens per account-source — encrypted at rest (AES-256-GCM, `token_store.go`, per-account token files; note: file-based rather than `AccountSource.Config` in Mongo, because the Drive client is file-oriented; `Config` stays `json:"-"`)
- [x] Add token refresh logic (`DriveClient.RefreshForAccount`, called before every sync)

### **Phase 5: Frontend Integration** (recipes-manager-ui)
- [ ] Add source management UI
- [ ] Add connect source flow
- [ ] Add source list view
- [ ] Add source details view
- [ ] Add sync status display
- [ ] Modify import/export UI to use account sources

### **Phase 6: Testing**
- [x] Unit tests for account source service (`account_source_service_test.go`), sync service (`sync_service_test.go`), middleware (`account_source_middleware_test.go`) and API (`account_source_api_test.go`)
- [ ] Integration tests for account-specific OAuth (requires a real Google client secret)
- [ ] End-to-end tests for sync operations
- [x] Test with multiple accounts (repository + service specs cover cross-account isolation)

### **Phase 7: Documentation**
- [x] Update API documentation (Swagger annotations + regenerated `docs/`, README endpoint tables)
- [ ] Update user documentation
- [x] Add migration guide (`make migrate-account-sources`)

---

## **🧪 Test Cases**

### **Account Source Management**
1. User can list their connected sources
2. User can connect a new source
3. User can disconnect a source
4. User cannot access another user's sources
5. Admin can see all sources (if admin feature exists)

### **OAuth Flow**
1. OAuth flow stores tokens with the correct account
2. OAuth flow redirects back to the correct return URL
3. OAuth flow handles errors gracefully
4. OAuth tokens are refreshed automatically

### **Sync Operations**
1. Manual sync triggers correctly
2. Auto-sync works on a schedule
3. Sync status updates correctly
4. Sync errors are handled gracefully

### **Import/Export**
1. Import from account source works
2. Import assigns recipes to the correct account
3. Export to account source works
4. Export only exports the account's recipes

---

## **🔒 Security Considerations**

### **OAuth Token Storage**
- OAuth tokens **must be encrypted at rest, app-level (AES-GCM)** with the key from an env var / secret manager — MongoDB CSFLE "encrypted fields" require Enterprise/Atlas, which the community deployment does not have.
- **Never** store tokens in plaintext files: the existing global-source Drive client writes `token-<id>.json` to the working directory — per-account tokens must not follow that pattern.
- `AccountSource.Config` is `json:"-"` (never serialized to API responses) and must never be logged.
- Revoke tokens at the provider (Google revocation endpoint) on disconnect and on account deletion.

### **OAuth Flow**
- Minimal scope: request `drive.file` (files created by the app), **not** the full `drive.DriveScope` currently used by the global source.
- Single fixed redirect URI registered with Google; per-account flows distinguished via `auth.States` (single-use, 10-min TTL, capped).
- State is bound to the authenticated account (`acc.ID == stateObj.AccountID` check).
- **`ReturnURL` must be validated** (same-origin / allowlist) before any redirect — open-redirect prevention.

### **Access Control**
- Account is always derived from the token (`account.AccountContextKey`), never from client input; all `{sourceId}` lookups scoped by `acc.ID` (IDOR protection, 403 on mismatch).
- New `/api/v1/accounts/**` endpoints are **not** auth-exempt.
- Dev-mode caveat: with `keycloak.enabled=false`, all requests share the zero account and isolation collapses — acceptable locally, never in production.

### **Token Security**
- Short-lived access tokens + refresh tokens; store both encrypted; refresh with rotation.
- Revoke on disconnect/account deletion.

### **Input & Sync Safety**
- Imported Drive files are untrusted: cap file count/size, defensive parsing, sanitize picture filenames against path traversal.
- Imported recipes get `Owner = importing account` (ownership feature).
- Exports use `ListByOwner(acc.ID)` only.
- Prevent overlapping syncs per source (atomic `syncing` claim); rate-limit manual sync triggers.
- Request bodies are capped globally at 1 MB (`server.MaxRequestBodyBytes`).

### **Logging & Audit**
- Never log tokens, `Config`, or emails. Audit logs for source operations use pseudonymized account UUIDs + action + timestamp, and are retained time-bounded.
- The rate limiter stores only hashed IPs (already the case) — keep it that way.

## **🧾 PII / GDPR Considerations**

1. **Data minimization**: `drive.file` scope only; do not read or store Drive metadata beyond what import needs.
2. **Public-read tension**: under the recipe-ownership feature, recipes are world-readable by default. Importing a personal Drive folder can therefore publish personal data (names, notes in recipe files) to anonymous users. **Product decision required**: either add a visibility flag and default imported recipes to private, or show an explicit warning before connect/import.
3. **Emails are account identifiers** — stored in the accounts collection and present in token claims; never log them and never return them in API payloads (owner is exposed as UUID `AccID`, which is fine).
4. **Right to erasure (Art. 17)**: when account deletion is implemented, cascade: delete `account_sources`, **revoke provider tokens**, and apply the recipe policy decided in the ownership design (cascade delete vs. reassign to system account).
5. **International transfers (Art. 44+)**: Drive data is processed on Google infrastructure, possibly outside the EEA — rely on Google's SCCs and document the transfer impact assessment.
6. **Retention**: define retention for sync metadata and audit logs; delete on account deletion.
7. **DPA**: Google acts as processor for Drive content — covered by Google Cloud DPA; document it.

---

## **📊 Backward Compatibility**

### **Existing Global Sources**
- Global sources continue to work as before
- The `IsGlobal` flag distinguishes them from account-specific sources
- Existing endpoints remain functional

### **Migration Strategy**
1. Add new fields to existing models
2. Create new collections for account-specific data
3. Update existing endpoints to support both global and account-specific modes
4. Gradually migrate users to the new system

### **API Compatibility**
- New endpoints are additive
- Existing endpoints continue to work
- Deprecate old endpoints gradually

---

## **🎯 Rollout Plan**

### **Step 1: Development**
- Implement backend changes
- Implement frontend changes
- Write tests

### **Step 2: Staging**
- Deploy to staging environment
- Test with multiple accounts
- Test OAuth flows
- Test sync operations

### **Step 3: Production**
- Announce new feature
- Deploy to production
- Monitor for issues
- Collect feedback

### **Step 4: Migration**
- Migrate existing global sources if needed
- Help users connect their personal sources
- Deprecate old global source system if desired

---

## **📝 Open Questions**

**Note**: Questions 3, 5, and 6 below are for future phases. Phase 1 (Google Drive) focuses only on implementing Google Drive support.

1. **Should we support both global and account-specific sources simultaneously?**
   - Pro: Flexibility, gradual migration
   - Con: Complexity, two systems to maintain
   - Recommendation: Support both for backward compatibility

2. **How should we handle source conflicts?**
   - Example: Two users connect to the same Google Drive folder
   - Recommendation: Each connection is independent, conflicts are resolved at the file level

3. **Should we support source sharing between accounts?**
   - Pro: Collaboration
   - Con: Complexity, security concerns
   - Recommendation: Not in v1, but good enhancement

4. **What's the default sync frequency?**
   - **Resolved**: manual sync only by default (`POST .../sync`), with a per-account-source rate limit of 1/hour and an overlap guard. No background scheduler in phase 1.

5. **Should we support incremental sync?**
   - Recommendation: Yes, for efficiency
   - **Status**: not yet — sync is a full upsert (insert, or owner-scoped update on ID collision)

6. **How do we handle rate limits from external sources?**
   - Recommendation: Implement retry logic with exponential backoff

7. **Export to Google Drive?** (added during implementation)
   - **Resolved**: the Drive source is read-only by design (`driveRecipes.Insert/Remove` return `NotSupportedError`), so `POST .../recipes` (export) returns **501 Not Implemented** with a clear message instead of pretending success. Export is implemented behind `SourceClient.ExportRecipesForAccount` and will work for future writable source types.

---

## **✅ Acceptance Criteria**

- [x] Users can connect sources to their accounts
- [x] Users can disconnect sources from their accounts (provider token revoked)
- [x] Users can see their connected sources
- [x] OAuth flow works correctly for account-specific sources (account-bound single-use state, minimal `drive.file` scope, allowlisted return URL)
- [x] Import from account sources works (owner assigned, real count returned, owner-safe upsert)
- [~] Export to account sources: API ready, returns 501 for read-only Drive (see open question 7)
- [x] Sync operations work correctly (manual trigger, overlap guard, rate limit, status tracking)
- [x] Users cannot access other users' sources (middleware + account-scoped lookups, 403 on mismatch)
- [x] Existing global sources continue to work
- [x] All tests pass
- [x] Documentation is updated

---

## **📚 References**

- [OAuth 2.0 Specification](https://oauth.net/2/)
- [Google Drive API](https://developers.google.com/drive/api) — use the `drive.file` scope
- [MongoDB Encryption](https://www.mongodb.com/docs/manual/core/security-encryption-at-rest/) (Enterprise/Atlas only — use app-level encryption on community edition)
- [GDPR Art. 5 (data minimization)](https://gdpr-info.eu/art-5-gdpr/), [Art. 17 (erasure)](https://gdpr-info.eu/art-17-gdpr/), [Art. 44 (transfers)](https://gdpr-info.eu/art-44-gdpr/)
- [Existing Sources Implementation](../internal/features/sources/) — incl. the existing `...ForAccount` methods on `SourceClient`
- [Existing Auth Implementation](../internal/features/account/) — `account.AccountContextKey`, `auth.States` (TTL + cap)
- [Recipe Ownership Design](./FEATURE_RECIPE_OWNERSHIP.md) — imported recipes get `Owner = account`; public-read implications
