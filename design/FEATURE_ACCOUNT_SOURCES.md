# Feature: Account-Specific Sources

## 📋 Overview

This feature introduces the ability to configure external recipe sources on a per-account basis. **Phase 1 is restricted to Google Drive only**, as it's already implemented in the non-account version. Each user can connect their own Google Drive account and import/export recipes to/from their personal storage. This enables a multi-user deployment where each user manages their own external integrations.

**Note**: While the design supports multiple source types (Google Drive, Dropbox, etc.), the initial implementation focuses solely on Google Drive to maintain scope and leverage existing code.

### **📌 Implementation Approach: Extend Existing Package**

**Option 2: Extend the existing `sources` package** (as requested)

The existing `sources` package will be extended to support both:
1. **Global sources** - Existing behavior, shared across all users
2. **Account-specific sources** - New behavior, each user has their own source connections

**Key Changes Required:**
1. Add `AccountID` field to source-related structures
2. Extend repository to filter by account
3. Modify OAuth flows to store tokens per account-source combination
4. Add account ownership verification
5. Update API endpoints to support account context

**Benefits of this approach:**
- Single package to maintain
- Clean migration path
- Backward compatible with existing global sources
- Leverages existing code (DriveClient, etc.)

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
	ID models.AccID `json:"id" bson:"_id"`
	
	// AccountID is the ID of the account that owns this source
	AccountID models.AccID `json:"accountId" bson:"accountId"`
	
	// SourceID is the ID of the source configuration
	SourceID string `json:"sourceId" bson:"sourceId"`
	
	// Type is the type of source (e.g., "google-drive", "dropbox")
	Type SourceType `json:"type" bson:"type"`
	
	// Name is a user-friendly name for this source connection
	Name string `json:"name" bson:"name"`
	
	// Config contains source-specific configuration (e.g., OAuth tokens)
	// This should be encrypted at rest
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

#### **Account Source Service** (`internal/features/account_sources/`)

**New Package Structure:**
```
internal/features/account_sources/
├── account_source.go        # AccountSource model and service
├── account_source_db.go     # MongoDB repository
├── api.go                   # API handlers
├── oauth_handler.go         # OAuth flow handlers
└── sync_service.go          # Sync coordination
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
1. Store the account ID in the state
2. Verify the authenticated account matches the OAuth state
3. Store OAuth tokens in the account-source mapping

```go
// In internal/features/account_sources/oauth_handler.go

// handleOAuthCallback handles the OAuth callback for account-specific sources
func (a *AccountSourcesAPI) handleOAuthCallback(c *server.APICallContext) {
	state := c.Query("state")
	code := c.Query("code")
	
	// Find and delete the state
	stateObj := States.FindAndDelete(state)
	if stateObj == nil {
		log.WithField("state", state).Error("Invalid state")
		c.Redirect(http.StatusBadRequest, "/error?message=Invalid state")
		return
	}
	
	// Verify the authenticated account matches the OAuth state
	acc, err := currentAccount(c)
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
	
	// Complete the OAuth flow and store tokens
	err = accountSourcesService.CompleteOAuthFlow(acc.ID, stateObj.SourceID, code)
	if err != nil {
		log.WithError(err).Error("Failed to complete OAuth flow")
		c.Redirect(http.StatusInternalServerError, "/error?message=Failed to connect source")
		return
	}
	
	// Redirect back to the return URL or to the sources page
	if stateObj.ReturnURL != "" {
		c.Redirect(http.StatusFound, stateObj.ReturnURL)
	} else {
		c.Redirect(http.StatusFound, "/settings/sources")
	}
}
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
		
		// Get the authenticated account
		acc, err := currentAccount(c)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, server.H{"error": "authentication required"})
			return
		}
		
		// Verify the account has access to this source
		_, err = accountSourcesService.GetAccountSource(acc.ID, sourceID)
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
	// For exports: only recipes owned by the account are exported
	
	return nil
}
```

---

## **📋 Implementation Plan**

**Note**: Phase 1 focuses exclusively on Google Drive sources. The architecture is designed to support additional source types in future phases.

### **Phase 1: Data Model & Database (Google Drive Only)**
- [ ] Add `AccountSource` model to `models/models.go`
- [ ] Extend `Source` model with `IsGlobal` field
- [ ] Create `account_sources` collection in MongoDB
- [ ] Add indexes for `account_sources` collection
- [ ] Create migration script for existing data

### **Phase 2: Service Layer**
- [ ] Create `account_sources` package with service interface
- [ ] Implement MongoDB repository for account sources
- [ ] Modify `sources` package to support account filtering
- [ ] Create sync service for account-specific sources

### **Phase 3: API Layer**
- [ ] Add new endpoints for account sources management
- [ ] Modify existing source endpoints to support account context
- [ ] Add OAuth handlers for account-specific sources
- [ ] Add middleware for account-source authorization

### **Phase 4: OAuth Flow**
- [ ] Extend state management to support account context
- [ ] Modify OAuth callback handlers
- [ ] Store OAuth tokens per account-source
- [ ] Add token refresh logic

### **Phase 5: Frontend Integration** (recipes-manager-ui)
- [ ] Add source management UI
- [ ] Add connect source flow
- [ ] Add source list view
- [ ] Add source details view
- [ ] Add sync status display
- [ ] Modify import/export UI to use account sources

### **Phase 6: Testing**
- [ ] Unit tests for account source service
- [ ] Integration tests for account-specific OAuth
- [ ] End-to-end tests for sync operations
- [ ] Test with multiple accounts

### **Phase 7: Documentation**
- [ ] Update API documentation
- [ ] Update user documentation
- [ ] Add migration guide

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
- OAuth tokens should be encrypted at rest
- Use MongoDB's encrypted fields or application-level encryption
- Consider using a dedicated secrets manager for production

### **Access Control**
- Users can only access their own sources
- API endpoints should verify account ownership
- OAuth state should be tied to the authenticated account

### **Token Security**
- Use short-lived tokens where possible
- Implement token refresh logic
- Handle token revocation

### **Data Privacy**
- Each user's source data is isolated
- No cross-account data leakage
- Audit logging for source operations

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
   - Recommendation: Configurable, default to manual sync only

5. **Should we support incremental sync?**
   - Recommendation: Yes, for efficiency

6. **How do we handle rate limits from external sources?**
   - Recommendation: Implement retry logic with exponential backoff

---

## **✅ Acceptance Criteria**

- [ ] Users can connect sources to their accounts
- [ ] Users can disconnect sources from their accounts
- [ ] Users can see their connected sources
- [ ] OAuth flow works correctly for account-specific sources
- [ ] Import from account sources works
- [ ] Export to account sources works
- [ ] Sync operations work correctly
- [ ] Users cannot access other users' sources
- [ ] Existing global sources continue to work
- [ ] All tests pass
- [ ] Documentation is updated

---

## **📚 References**

- [OAuth 2.0 Specification](https://oauth.net/2/)
- [Google Drive API](https://developers.google.com/drive/api)
- [MongoDB Encryption](https://www.mongodb.com/docs/manual/core/security-encryption-at-rest/)
- [Existing Sources Implementation](../internal/features/sources/)
- [Existing Auth Implementation](../internal/features/account/)
