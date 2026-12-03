# Architecture Overview: Recipes Manager

## 📋 Table of Contents

1. [System Overview](#system-overview)
2. [High-Level Architecture](#high-level-architecture)
3. [Component Architecture](#component-architecture)
4. [Data Model](#data-model)
5. [API Design](#api-design)
6. [Authentication & Authorization](#authentication--authorization)
7. [Security Architecture](#security-architecture)
8. [Feature-Specific Architecture](#feature-specific-architecture)
9. [Deployment Architecture](#deployment-architecture)

---

## 🏗️ System Overview

Recipes Manager is a backend service for managing recipes with support for:
- Multi-user recipe management
- Recipe ownership and access control
- External source integration (Google Drive, future: Dropbox, OneDrive)
- Both global and account-specific source configurations

### Core Principles

1. **Separation of Concerns**: Clear separation between recipes, sources, accounts, and authentication
2. **Extensibility**: Plugin-like architecture for adding new source types
3. **Security by Design**: OAuth security, token encryption, IDOR protection
4. **Backward Compatibility**: Support for existing global sources alongside new account-specific features

---

## 🏛️ High-Level Architecture

```
┌─────────────────────────────────────────────────────────────────────────┐
│                              CLIENT APPLICATIONS                          │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐  ┌─────────────┐ │
│  │  Web Frontend │  │   Mobile App │  │    CLI Tool   │  │  Third Party │ │
│  └──────┬───────┘  └──────┬───────┘  └──────┬───────┘  └──────┬──────┘ │
└─────────┼──────────────────┼──────────────────┼──────────────────┼────────┘
          │                  │                  │                  │
          │ REST API (HTTP/JSON)                              │ OAuth
          │                  │                  │                  │
          └──────────────────┴──────────────────┴──────────────────┘
                                    │
                                    ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                           RECIPES MANAGER SERVICE                          │
│  ┌─────────────────────────────────────────────────────────────────────┐ │
│  │                         HTTP Server Layer                            │ │
│  │  ┌─────────────┐  ┌─────────────┐  ┌─────────────────────────────────┐  │ │
│  │  │   Router    │  │ Middleware  │  │         API Handlers            │  │ │
│  │  │             │  │ (Auth, CORS)│  │ (Recipes, Sources, Accounts)    │  │ │
│  │  └──────┬──────┘  └──────┬──────┘  └─────────────┬────────────────┘  │ │
│  └─────────┼──────────────────┼──────────────────┼────────────────────┘ │
│            │                  │                  │                      │
│            ▼                  ▼                  ▼                      │
│  ┌─────────────────────────────────────────────────────────────────────┐ │
│  │                         Service Layer                               │ │
│  │  ┌─────────────┐  ┌─────────────┐  ┌─────────────────────────────┐  │ │
│  │  │ Recipe      │  │ Account     │  │ Source                      │  │ │
│  │  │ Service     │  │ Service     │  │ Service                     │  │ │
│  │  └──────┬──────┘  └──────┬──────┘  └──────────┬─────────────────┘  │ │
│  └─────────┼──────────────────┼──────────────────┼──────────────────┘ │
│            │                  │                  │                      │
│            ▼                  ▼                  ▼                      │
│  ┌─────────────────────────────────────────────────────────────────────┐ │
│  │                         Repository Layer                             │ │
│  │  ┌─────────────┐  ┌─────────────┐  ┌─────────────────────────────┐  │ │
│  │  │ Recipe DB   │  │ Account DB  │  │ Source Repository           │  │ │
│  │  │ (MongoDB)   │  │ (MongoDB)   │  │ (In-Memory + MongoDB)        │  │ │
│  │  └─────────────┘  └─────────────┘  └─────────────────────────────┘  │ │
│  └─────────────────────────────────────────────────────────────────────┘ │
│                                    │                                      │
│                                    ▼                                      │
│  ┌─────────────────────────────────────────────────────────────────────┐ │
│  │                      External Services                               │ │
│  │  ┌─────────────┐  ┌─────────────┐  ┌─────────────────────────────┐  │ │
│  │  │ MongoDB     │  │ Keycloak    │  │ Google Drive API            │  │ │
│  │  │ (Database)   │  │ (Auth)      │  │ (OAuth2)                    │  │ │
│  │  └─────────────┘  └─────────────┘  └─────────────────────────────┘  │ │
│  └─────────────────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────────────────┘
```

---

## 🧩 Component Architecture

### Layer 1: HTTP Server Layer

#### Router (server/server.go, server/handler.go)
- Central routing using Gin framework
- Versioned API endpoints (`/api/v1/*`)
- Static endpoints (`/version`, `/health`, `/swagger`)

#### Middleware (server/auth/middleware.go)
- **OAuth Middleware**: Token validation, Keycloak integration
- **CORS Middleware**: Cross-origin request handling
- **Request Size Limiting**: Prevents large payload attacks
- **GET Path Exemptions**: Public read access for recipe endpoints

#### API Handlers
- **Recipes API**: CRUD operations for recipes
- **Sources API**: Global source management
- **Account Sources API**: Per-user source management (NEW)
- **Authentication API**: Keycloak integration

### Layer 2: Service Layer

#### Recipe Service (internal/features/recipes/)
- Recipe CRUD operations
- Recipe search and filtering
- Owner-based filtering (via Recipe Ownership feature)

#### Account Service (internal/features/account/)
- Account management
- Authentication callbacks
- OAuth token handling

#### Source Service (internal/features/sources/)
- **Global Sources**: Traditional shared sources
- **Account-Specific Sources**: Per-user source connections (NEW)
- Source synchronization
- OAuth flow management

#### Sync Service (internal/features/sources/sync_service.go)
- Rate-limited synchronization
- Overlapping sync prevention
- Background sync operations

### Layer 3: Repository Layer

#### Database Abstraction
- **RecipeDB**: MongoDB-based recipe storage
- **AccountRepository**: Account persistence
- **AccountSourceRepository**: Per-user source mappings (NEW)
- **Sources**: In-memory source registry with account filtering

#### Data Access
- MongoDB collections: `recipes`, `accounts`, `account_sources`
- Indexes for performance (owner, source type, account ID)
- Connection pooling and context handling

---

## 🗃️ Data Model

### Core Entities

#### Account (`models/models.go`)
```go
type Account struct {
  ID          AccID  `json:"id" bson:"id"`
  Name        string `json:"name" bson:"name"` // Verified email used as profile/display data
  Type        Type   `json:"type" bson:"type"`
  OIDCIssuer  string `json:"-" bson:"oidcIssuer,omitempty"`
  OIDCSubject string `json:"-" bson:"oidcSubject,omitempty"`
}
```

OIDC accounts are identified by the compound `(OIDCIssuer, OIDCSubject)` pair;
email is not an authentication key. A partial unique index applies only to
records with both OIDC fields, allowing non-OIDC system accounts to omit them.

#### Recipe (`models/models.go`)
```go
type Recipe struct {
    ID          RecipeID    `json:"id"`
    Name        string      `json:"name"`
    Ingredients []Ingredient `json:"components"`
    Description string      `json:"description"`
    PictureLink []string    `json:"pictureLink"`
    Servings    int8        `json:"servings"`
    Owner       AccID       `json:"owner"`  // Recipe Ownership
}
```

#### Source Types (`models/models.go`)
```go
type SourceType string

const (
    GoogleDriveSource SourceType = "google-drive"
    DropboxSource      SourceType = "dropbox"
    LocalSource        SourceType = "local"
)
```

#### Source (`internal/features/sources/source.go`)
```go
type SourceDescription struct {
    ID          SourceID    `json:"id"`
    Name        string      `json:"name"`
    Version     string      `json:"version"`
    Connected   bool        `json:"connected"`
    AccountID   *AccID      `json:"accountId,omitempty"`  // For account-specific
}

type SourceClient interface {
    ID() SourceID
    Name() string
    Version() string
    Recipes() recipes.Recipes
    OAuthLoginConfig() (*oauth2.Config, error)
    ConnectOAuth(code string) error
    Connected() bool
    // Account-specific methods
    ConnectOAuthForAccount(accountID AccID, code string) error
    ConnectedForAccount(accountID AccID) bool
    RecipesForAccount(accountID AccID) recipes.Recipes
    DisconnectAccount(accountID AccID) error
}
```

#### AccountSource (`models/models.go`)
```go
type AccountSource struct {
    ID            AccID           `json:"id" bson:"id"`
    AccountID     AccID           `json:"accountId" bson:"accountId"`
    SourceID      string          `json:"sourceId" bson:"sourceId"`
    Type          SourceType      `json:"type" bson:"type"`
    Name          string          `json:"name" bson:"name"`
    Config        map[string]string `json:"-" bson:"config"`  // Encrypted!
    ConnectedAt   time.Time       `json:"connectedAt" bson:"connectedAt"`
    LastSyncedAt  time.Time       `json:"lastSyncedAt" bson:"lastSyncedAt"`
    SyncStatus    SourceSyncStatus `json:"syncStatus" bson:"syncStatus"`
    Enabled       bool            `json:"enabled" bson:"enabled"`
}

// Sync Status
type SourceSyncStatus string
const (
    SyncStatusUnknown SourceSyncStatus = "unknown"
    SyncStatusSynced  SourceSyncStatus = "synced"
    SyncStatusSyncing SourceSyncStatus = "syncing"
    SyncStatusError   SourceSyncStatus = "error"
)
```

### Database Schema

#### MongoDB Collections

**recipes**
```javascript
{
  "id": "<RecipeID>",           // Custom ID, not _id
  "name": "Recipe Name",
  "components": [...],
  "description": "...",
  "pictureLink": [...],
  "servings": 4,
  "owner": "<AccID>"            // Recipe Ownership
}
// Indexes: id (unique), owner (non-unique, sparse)
```

**accounts**
```javascript
{
  "id": "<AccID>",
  "email": "user@example.com",
  "name": "User Name",
  "createdAt": ISODate
}
```

**account_sources** (NEW)
```javascript
{
  "id": "<AccID>",              // AccountSource ID
  "accountId": "<AccID>",       // Owning account
  "sourceId": "<string>",       // Source configuration ID
  "type": "google-drive",
  "name": "My Drive",
  "config": {                   // ENCRYPTED at rest
    "access_token": "...",
    "refresh_token": "..."
  },
  "connectedAt": ISODate,
  "lastSyncedAt": ISODate,
  "syncStatus": "synced",
  "enabled": true
}
// Indexes: accountId (non-unique), (accountId + sourceId) (unique)
```

---

## 🔌 API Design

### RESTful Principles

- **Resource-oriented**: `/api/v1/recipes`, `/api/v1/accounts/me/sources`
- **HTTP Methods**: GET (read), POST (create), PUT (update), DELETE (delete), PATCH (partial update)
- **Versioning**: All endpoints under `/api/v1/`
- **JSON**: Request/response format
- **Stateless**: Authentication via tokens (Keycloak)

### Endpoint Organization

#### Recipes API (`/api/v1/recipes`)
- Public read access (GET only)
- Authenticated write access (POST, PUT, DELETE)
- Owner verification for mutations

#### Sources API (`/api/v1/sources`)
- Global source management (legacy)
- OAuth endpoints for global sources

#### Account Sources API (`/api/v1/accounts/me/sources`) (NEW)
- Per-user source management
- OAuth endpoints for account-specific sources
- All endpoints require authentication
- IDOR protection on all operations

#### Authentication API (`/api/v1/auth`)
- Keycloak integration
- Token management

#### Infrastructure (`/`)
- `/version` - Service version
- `/health` - Health check
- `/swagger` - API documentation

### API Versioning

- Current version: `v1`
- Path prefix: `/api/v1/`
- Backward compatible within major versions
- Breaking changes require new version

---

## 🔐 Authentication & Authorization

### Authentication Flow

```
┌─────────┐     ┌──────────────┐     ┌──────────────┐
│ Client  │────▶│ Keycloak Auth │────▶│ Validate Token│
│ (Browser)│     │  (OIDC)       │     │  Middleware   │
└─────────┘     └──────────────┘     └──────┬───────┘
                                               │
                                         ┌──────▼───────┐
                                         │   Account    │
                                         │   Lookup     │
                                         │ (by email)   │
                                         └──────┬───────┘
                                                │
                                         ┌──────▼───────┐
                                         │ Store in     │
                                         │ Context      │
                                         │ (Account)    │
                                         └──────────────┘
```

### Keycloak Configuration

```yaml
keycloak:
  enabled: true
  address: "https://auth.example.com"
  clientID: "recipes-manager"
  clientSecret: "..."
  host: "auth.example.com/auth/realms/recipes"
```

### Public Read Access

- GET requests to `/api/v1/recipes*` are **public** (no authentication required)
- Implemented via `exemptGETPathPrefixes` in OAuth middleware
- POST/PUT/DELETE on same paths **require** authentication

### Dev Mode

- When `keycloak.enabled=false`:
  - No authentication enforcement
  - Zero `AccID` used as default owner
  - Useful for local development
  - **Never use in production**

---

## 🔒 Security Architecture

### OAuth Security

#### State Management
```go
type State struct {
    URL         string        // Return URL
    Signup      bool          // Is signup flow
    StateString string        // Random state value
    createdAt   time.Time     // Creation timestamp
    AccountID   models.AccID  // Authenticated account (for account-specific)
    SourceID    string        // Source ID (for account-specific)
    SourceType  SourceType    // Source type (for account-specific)
}
```

- **TTL**: 10 minutes
- **Single-use**: `FindAndDelete` removes state after use
- **Memory-capped**: Maximum 10,000 states
- **No secrets**: State struct never contains tokens

#### Open Redirect Prevention
- `ValidateReturnURL()` checks against allowlist
- Only localhost and configured URLs allowed by default
- Prevents phishing attacks via malicious redirect URLs

### Token Security

#### Token Encryption
- **Algorithm**: AES-256-GCM (authenticated encryption)
- **Key**: Derived from `drive.tokenEncryptionKey` config via SHA-256
- **Scope**: App-level encryption (not database-level)
- **Format**: `nonce || ciphertext`

#### Token Storage
- **Global sources**: Plaintext files (`token-<id>.json`) - **DEPRECATED**
- **Account sources**: Encrypted files (`token-<id>-<account>.json`)
- **Config field**: `AccountSource.Config` marked with `json:"-"` (never serialized)
- **Never logged**: Tokens are never logged, even at debug level

#### Token Management
- Access token + refresh token stored encrypted
- Automatic refresh with rotation
- Revocation on disconnect via Google revocation endpoint
- Cascade revocation on account deletion (future)

### Access Control

#### IDOR Protection
- Account always derived from authentication token
- Never from client input
- All operations scoped by `account.AccountContextKey`
- Explicit check: `acc.ID == owner.ID` or `acc.ID == stateObj.AccountID`

#### Ownership Model
- **Recipes**: Owned by `AccID` (creator)
- **Account Sources**: Owned by `AccountID`
- **Global Sources**: No owner (system-wide)

#### Authorization Checks
```go
// Recipe operations
if recipe.Owner != currentUser.ID {
    return errors.New("not authorized")  // 403 Forbidden
}

// Account source operations
accountSource, err := accountSourceService.GetAccountSource(acc.ID, sourceID)
if err != nil || accountSource == nil {
    return errors.New("access denied")  // 403 Forbidden
}
```

### Scope Minimization

#### Google Drive Scopes
- **Global source**: `drive.DriveScope` (full Drive access)
- **Account source**: `drive.DriveFileScope` (files created by app only)
- **Benefit**: GDPR data minimization, least privilege

#### Future Sources
- Each source type defines its minimal required scope
- Scope requested at OAuth time based on source type

---

## 🎯 Feature-Specific Architecture

### Recipe Ownership Feature

**Purpose**: Assign ownership to recipes, restrict mutations to owners

**Components**:
1. **Model**: `Recipe.Owner` field (type `AccID`)
2. **Database**: Index on `owner` field (sparse, non-unique)
3. **API**: Owner verification in PUT/DELETE handlers

**Data contract**: This deployment supports clean installs only. Recipe creation
assigns an owner; any future seed/import process must also set `owner` explicitly.
No legacy recipe backfill command is provided.

**Flow**:
```
Client → POST /recipes (with auth) → Owner = authenticated user → 201 Created
Client → PUT /recipes/:id → Check recipe.Owner == currentUser.ID → 403 if not owner
```

### Account-Specific Sources Feature

**Purpose**: Allow each user to connect their own external sources

**Components**:
1. **Model**: `AccountSource` struct with encrypted config
2. **Repository**: `AccountSourceRepository` (MongoDB)
3. **Service**: `AccountSourceService` with OAuth flow
4. **API**: `/api/v1/accounts/me/sources/*` endpoints
5. **Middleware**: `AccountSourceMiddleware` for IDOR protection
6. **Sync**: `SyncService` for per-account synchronization

**Flow**:
```
1. User → POST /accounts/me/sources (type=google-drive)
   ↓
2. Service → Create AccountSource record (status=unknown)
   ↓
3. Service → Generate OAuth state with AccountID
   ↓
4. Service → Return OAuth URL with minimal scope (drive.file)
   ↓
5. User → Redirect to Google OAuth
   ↓
6. User → Authorizes app
   ↓
7. Google → Redirect to /accounts/me/sources/:id/oauth?code=...&state=...
   ↓
8. Callback → Verify state (account match, not expired)
   ↓
9. Callback → Exchange code for token
   ↓
10. Callback → Store token encrypted (AES-256-GCM)
    ↓
11. Callback → Update AccountSource (status=synced)
    ↓
12. User → Redirect to return URL (validated)
```

**Key Design Decisions**:
1. **Extend existing sources package** (not separate package)
2. **Leverage existing SourceClient interface** with new methods
3. **Single OAuth redirect URI** with state differentiation
4. **Encrypted token storage** at app level
5. **Minimal scopes** for account-specific connections

---

## ☁️ Deployment Architecture

### Standalone Deployment

```
┌─────────────────────────────────────────────────────────────┐
│                        DOCKER CONTAINER                        │
│  ┌─────────────────────────────────────────────────────────┐ │
│  │                    recipes-manager                       │ │
│  │  ┌──────────┐  ┌──────────┐  ┌─────────────────────┐   │ │
│  │  │  Service │  │  MongoDB │  │  Configuration       │   │ │
│  │  │  (Go)     │  │  Client  │  │  (YAML/env vars)     │   │ │
│  │  └──────────┘  └──────────┘  └─────────────────────┘   │ │
│  └─────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────┐
│                        EXTERNAL SERVICES                        │
│  ┌──────────────┐  ┌──────────────┐  ┌───────────────────┐ │
│  │   MongoDB    │  │   Keycloak   │  │   Google Drive    │ │
│  │  (Server)    │  │  (Server)    │  │    (API)          │ │
│  └──────────────┘  └──────────────┘  └───────────────────┘ │
└─────────────────────────────────────────────────────────────┘
```

### Kubernetes Deployment (via recipes-manager-deployment)

```
┌─────────────────────────────────────────────────────────────┐
│                       KUBERNETES CLUSTER                       │
│                                                               │
│  ┌──────────────┐  ┌──────────────┐  ┌───────────────────┐ │
│  │  Ingress     │  │  Service     │  │   Deployment      │ │
│  │  Controller  │──▶│  (Load      │──▶│   (Pods)          │ │
│  │              │  │   Balancer)  │  │                    │ │
│  └──────────────┘  └──────────────┘  └──────────┬─────────┘ │
│                                                    │           │
│  ┌──────────────┐  ┌──────────────┐             │           │
│  │  MongoDB     │  │  Keycloak    │◀────────────┘           │
│  │  StatefulSet │  │  StatefulSet │                          │
│  └──────────────┘  └──────────────┘                          │
│                                                               │
│  ┌─────────────────────────────────────────────────────────┐ │
│  │                    External Services                      │ │
│  │  - Google Drive API                                      │ │
│  │  - (Future: Dropbox, OneDrive, etc.)                     │ │
│  └─────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────┘
```

### Configuration

**File-based**:
- `/etc/recipes-manager/recipes-manager-config.yml`
- `~/.recipes-manager/recipes-manager-config.yml`
- `./recipes-manager-config.yml`

**Environment Variables**:
- Prefix: `RECIPES_MANAGER_`
- Example: `RECIPES_MANAGER_RECIPEDB_HOST=mongodb://localhost:27017`
- Dots replaced with underscores

**Configuration Example**:
```yaml
recipeDB:
  host: "mongodb://localhost:27017"

html:
  address: ":8080"
  cors:
    origin: "*"

log:
  level: "info"

keycloak:
  enabled: true
  address: "https://auth.example.com"
  clientID: "recipes-manager"
  clientSecret: "..."
  host: "auth.example.com/auth/realms/recipes"

drive:
  enabled: true
  connection:
    secret:
      file: "/etc/recipes-manager/google-drive-secret.json"
  tokenEncryptionKey: "secret-key-for-encryption"  # For account sources
```

---

## 📚 References

- [FEATURE_RECIPE_OWNERSHIP.md](FEATURE_RECIPE_OWNERSHIP.md) - Recipe ownership design
- [FEATURE_ACCOUNT_SOURCES.md](FEATURE_ACCOUNT_SOURCES.md) - Account-specific sources design
- [README.md](../README.md) - User documentation
- [Makefile](../Makefile) - Build and deployment targets

---

## 🏷️ Version History

| Version | Date | Changes |
|---------|------|---------|
| 1.0 | 2024-12-XX | Initial architecture document |
| 1.1 | 2024-12-XX | Added Account-Specific Sources feature |

---

*This architecture document is maintained alongside the codebase and should be updated when significant architectural changes are made.*
