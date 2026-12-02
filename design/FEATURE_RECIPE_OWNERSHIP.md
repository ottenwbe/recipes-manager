# Feature: Recipe Ownership

> **Implementation status: implemented.** Deviations from the original sketches
> below are marked *(as built)* and summarized in [Implementation notes](#implementation-notes-as-built).

## 📋 Overview

This feature introduces **ownership** for recipes, ensuring that every recipe is associated with an authenticated account. The owner of a recipe has exclusive edit permissions, while all other users can only view the recipe.

### 🎯 Goals

1. **Mandatory Ownership**: Every recipe must be associated with an owner (account)
2. **Exclusive Edit Rights**: Only the owner can create, update, or delete their recipes
3. **Public Read Access**: All authenticated and unauthenticated users can view recipes
4. **Audit Trail**: Track which account owns each recipe for accountability

### 🚫 Non-Goals

- Fine-grained permissions (e.g., shared editing, collaborative recipes)
- Recipe sharing features
- Anonymous recipe creation

---

## 🎨 User Stories

### As a logged-in user:
- I want to create recipes that are automatically associated with my account
- I want to edit and delete only my own recipes
- I want to view all recipes (including those owned by others)
- I want to see which recipes I own

### As an administrator:
- I want to query recipes by owner for management purposes
- I want to ensure no recipe exists without an owner

### As an unauthenticated user:
- I want to view recipes (read-only)

---

## 🏗️ Technical Design

### 1. Data Model Changes

#### Recipe Model (`models/models.go`)

**Add owner field to Recipe:** *(as built: no `bson` tag needed — the struct has no bson tags; the mongo driver stores the field as `owner` by default lowercasing)*

```go
type Recipe struct {
    ID          RecipeID      `json:"id"`
    Name        string        `json:"name"`
    Ingredients []Ingredients `json:"components"`
    Description string        `json:"description"`
    PictureLink []string      `json:"pictureLink"`
    Servings    int8          `json:"servings"`
    Owner       AccID         `json:"owner"`  // NEW: Recipe owner
}
```

**Considerations:**
- Use `AccID` type from `models` package for consistency
- Note: recipe queries in MongoDB use the custom `"id"` field, **not** `_id` (see below)
- Ensure backward compatibility (existing recipes need migration — see `make migrate-owners`)

#### Recipe Filter (`models/models.go`)

**Add owner filter to RecipeSearchFilter:** *(as built; `omitempty` does not omit a zero `AccID` since it is a `[16]byte` array — the DB layer compares against `uuid.Nil` instead)*

```go
type RecipeSearchFilter struct {
    Name        string   `json:"name"`
    Ingredient  []string `json:"ingredients"`
    Description string   `json:"description"`
    Owner       AccID    `json:"owner,omitempty"`  // NEW: Filter by owner
}
```

The owner filter is combined with **AND** (not OR) in `RecipeToBsonM`
(`internal/features/recipes/recipes_mongo_db.go`) and is also exposed as the
`owner` query parameter on `GET /api/v1/recipes`.

---

### 2. Database Changes

#### MongoDB Schema Update

**Collection: recipes**
- Add `owner` field (type: `AccID` / `uuid.UUID`)
- Create index on `owner` for efficient queries *(as built: added to `createDefaultRecipeIndex` in `recipes_mongo_db.go`, non-unique and sparse so legacy documents without `owner` are allowed)*:
  ```go
  indexOwner := mongo.IndexModel{
      Keys:    bson.M{"owner": 1},
      Options: options.Index().SetUnique(false).SetSparse(true),
  }
  ```

#### Data Migration

For existing recipes without an owner:
1. Identify recipes with empty/null owner
2. Assign to a system account (`system@recipes-manager`), which is created in the
   accounts collection automatically if missing

**Migration command:** *(as built: `cmd/migrateowners`, run via `make migrate-owners`)*
```go
// cmd/migrateowners/main.go
filter := bson.M{"$or": []bson.M{
    {"owner": bson.M{"$exists": false}},
    {"owner": nil},
}}
update := bson.M{"$set": bson.M{"owner": systemAccount.ID}}
_, err := collection.UpdateMany(ctx, filter, update)
```

---

### 3. API Changes

#### Recipe Endpoints

**Create Recipe (`POST /api/v1/recipes`)** *(as built: route param is `:recipe` for the id-based routes; POST returns `201` with the created recipe including `owner`)*
- ✅ **Change**: Require authentication (401 if no account when Keycloak is enabled)
- ✅ **Change**: Automatically set `owner` to authenticated user (`recipe.Owner = acc.ID`, client-sent owner is ignored)
- ✅ **Response**: `201` + created recipe JSON including owner

**Update Recipe (`PUT /api/v1/recipes/:recipe`)**
- ✅ **Change**: Verify requester is the owner (403 Forbidden if not owner, 404 if recipe does not exist, 401 if unauthenticated)
- ✅ **Response**: `204 No Content` (unchanged); the update preserves both `ID` and `Owner` of the existing recipe

**Delete Recipe (`DELETE /api/v1/recipes/:recipe`)**
- ✅ **Change**: Verify requester is the owner (403 / 404 / 401 as above)
- ✅ **Response**: `204 No Content` (unchanged)

**Get Recipe (`GET /api/v1/recipes/:recipe`)**
- ✅ **No Change**: Everyone can view (public read, see "Public read access" below)
- ✅ **Response**: Includes owner in response

**List Recipes (`GET /api/v1/recipes`)**
- ✅ **No Change**: Everyone can list
- ✅ **Added**: `owner` query parameter filters by owner account id (UUID)

**New Endpoint: Get My Recipes (`GET /api/v1/recipes/me`)**
- ✅ **New**: Returns only recipes owned by authenticated user (`ListByOwner(acc.ID)`)
- ✅ **Authentication**: Required (401 if unauthenticated)
- ✅ **Filter**: `owner == currentUser.ID`
- Note: the static route `/recipes/me` coexists with `/recipes/:recipe` (same as the existing `/recipes-random`, `/recipes-count`)

---

### 4. Backend Service Changes

#### Recipe Service (`internal/features/recipes/`)

**RecipeDB Interface:** *(as built: the real interface is `RecipeDB = db.DB + Recipes + Clear()`; ownership support was added as `ListByOwner` to the `Recipes` interface, and the owner filter rides on the existing `IDs(filter)` search. Ownership is verified in the API layer via `Get(id)` + owner comparison, so all callers of the recipes API get the check.)*

```go
type Recipes interface {
    // ... existing methods (List, IDs, Num, Get, GetByName, Insert, Update, Remove, ...)
    ListByOwner(owner models.AccID) []*models.Recipe  // NEW: recipes by owner
}
```

**MongoDB Implementation:** *(note: recipes are queried by the custom `"id"` field, not `_id`)*
```go
func (m *MongoRecipeDB) ListByOwner(owner models.AccID) []*models.Recipe {
    collection := m.getRecipesCollection()
    recipes := make([]*models.Recipe, 0)
    c, cancel := createContext()
    defer cancel()
    cursor, err := collection.Find(c, bson.M{"owner": owner})
    // ...
    _ = cursor.All(c, &recipes)
    return recipes
}
```

The ownership check itself is done in the handlers:
```go
existing := rAPI.recipes.Get(recipeID)
if existing.ID == models.InvalidRecipeID() { /* 404 */ }
if existing.Owner != acc.ID { /* 403 */ }
```

---

### 5. API Handler Changes

#### Recipe API (`internal/features/recipes/recipes_api.go`)

**Create Recipe Handler:** *(as built; the context key is the named constant `account.AccountContextKey`)*
```go
func (rAPI *API) postRecipes(c *server.APICallContext) {
    acc, err := currentAccount(c) // 401 "authentication required" if keycloak enabled and no account
    if err != nil {
        c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
        return
    }

    var recipe models.Recipe
    if err := c.BindJSON(&recipe); err != nil {
        c.JSON(http.StatusBadRequest, server.H{"error": "invalid json format"})
        return
    }

    recipe.ID = models.NewRecipeID() // backend-assigned
    recipe.Owner = acc.ID            // owner is always the authenticated account
    if err := rAPI.recipes.Insert(&recipe); err != nil {
        c.JSON(http.StatusInternalServerError, server.H{"error": "could not persist recipe"})
    } else {
        c.JSON(http.StatusCreated, recipe)
    }
}
```

**Update Recipe Handler:** *(as built; 404 if missing, 401 if unauthenticated, 403 if not owner, 204 on success; both `ID` and `Owner` of the existing recipe are preserved because `Update` is a whole-document `ReplaceOne`)*
```go
func (rAPI *API) putRecipe(c *server.APICallContext) {
    recipeID := models.NewRecipeIDFromString(c.Param(RECIPE)) // route param is ":recipe"

    existing := rAPI.recipes.Get(recipeID)
    if existing.ID == models.InvalidRecipeID() {
        c.JSON(http.StatusNotFound, server.H{"error": "recipe not found", "id": recipeID})
        return
    }

    acc, err := currentAccount(c)
    if err != nil {
        c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
        return
    }
    if existing.Owner != acc.ID {
        c.JSON(http.StatusForbidden, server.H{"error": "you can only edit your own recipes"})
        return
    }

    var recipe models.Recipe
    if err := c.BindJSON(&recipe); err != nil {
        c.JSON(http.StatusBadRequest, server.H{"error": "invalid json format"})
        return
    }
    recipe.ID = recipeID         // ID from the URL is authoritative
    recipe.Owner = existing.Owner // owner cannot be changed
    if err := rAPI.recipes.Update(recipeID, &recipe); err != nil {
        c.JSON(http.StatusInternalServerError, server.H{"error": "could not update recipe"})
    } else {
        c.Status(http.StatusNoContent)
    }
}
```

**Delete Recipe Handler:** *(as built: same 404/401/403 checks as update, then 204)*
```go
func (rAPI *API) deleteRecipe(c *server.APICallContext) {
    recipeID := models.NewRecipeIDFromString(c.Param(RECIPE))

    existing := rAPI.recipes.Get(recipeID)
    if existing.ID == models.InvalidRecipeID() {
        c.JSON(http.StatusNotFound, server.H{"error": "recipe not found", "id": recipeID})
        return
    }
    acc, err := currentAccount(c)
    if err != nil {
        c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
        return
    }
    if existing.Owner != acc.ID {
        c.JSON(http.StatusForbidden, server.H{"error": "you can only delete your own recipes"})
        return
    }
    if err := rAPI.recipes.Remove(recipeID); err != nil {
        c.JSON(http.StatusInternalServerError, server.H{"error": "could not delete recipe"})
    } else {
        c.Status(http.StatusNoContent)
    }
}
```

**Get My Recipes Handler:** *(as built)*
```go
func (rAPI *API) getMyRecipes(c *server.APICallContext) {
    acc, err := currentAccount(c)
    if err != nil {
        c.JSON(http.StatusUnauthorized, server.H{"error": err.Error()})
        return
    }
    c.JSON(http.StatusOK, rAPI.recipes.ListByOwner(acc.ID))
}
```

**currentAccount helper** *(as built, in `recipes_api.go`)* — encapsulates the context
lookup and the dev-mode behavior:
```go
func currentAccount(c *server.APICallContext) (*models.Account, error) {
    if !config.Config.GetBool(auth.KeycloakEnabledCfg) {
        return &models.Account{}, nil // dev mode: no auth, owner = zero AccID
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
```

---

### 6. Authentication Integration

The auth middleware (`internal/server/auth/middleware.go`) verifies the token and the
account feature's `OnAuthenticatedCallback` (`internal/features/account/auth_callback.go`)
stores the account in the gin context under the named constant `account.AccountContextKey`
(value `"account"`).

**Middleware Flow:**
1. User makes request with valid token
2. OAuth middleware verifies token
3. `OnAuthenticatedCallback` looks up account by email
4. Account is stored in context: `c.Set(account.AccountContextKey, acc)`
5. Recipe handlers retrieve the account via `currentAccount(c)`

#### Public read access *(as built)*

`NewOAuthMiddleware` now accepts a second exemption list, `exemptGETPathPrefixes`, which
is only honored for `GET` requests. The account middleware passes `["/api/v1/recipes"]`, so
**reads** (list, get, random, count, pictures, `/recipes/me` — which then 401s without an
account) are public, while **POST/PUT/DELETE on the same paths still require a token**.
Prefix-only matching would have opened writes too, hence the method-aware check
(`isPathExempt` in `internal/server/auth/middleware.go`, unit-tested).

#### Keycloak disabled (dev mode) *(as built)*

When `keycloak.enabled=false`, the middleware passes all requests through and no account is
set. `currentAccount` then returns a zero account, so writes are allowed and recipes get the
zero `AccID` as owner. Ownership is therefore only enforced when Keycloak is enabled.

#### Infrastructure endpoints

`/version` and `/health` are registered both at root level (for Kubernetes probes / load
balancers) and under `/api/v1/`; both are exempt from authentication.

---

## 📋 Implementation Plan

### Phase 1: Model & Database Changes
- [x] Add `Owner` field to `Recipe` struct (`models/models.go`)
- [x] Update MongoDB schema (add owner field)
- [x] Create index on owner field (sparse, non-unique, in `createDefaultRecipeIndex`)
- [x] Implement data migration for existing recipes (`make migrate-owners`)

### Phase 2: Service Layer Changes
- [x] Add `ListByOwner` method to `Recipes` interface (+ `MongoRecipeDB` and `driveRecipes`)
- [x] Owner filter in `RecipeToBsonM` / `IDs` (AND-combined) and `owner` query param
- [x] Ownership verification via `Get(id)` + owner comparison in the API layer

### Phase 3: API Handler Changes
- [x] Update `postRecipes` to require authentication and set owner (201 + recipe body)
- [x] Update `putRecipe` to verify ownership (404/401/403, 204, preserves ID+Owner)
- [x] Update `deleteRecipe` to verify ownership (404/401/403, 204)
- [x] Add `GET /api/v1/recipes/me` endpoint
- [x] `getRecipe`/`getRecipes` responses include owner automatically
- [x] GET-only auth exemptions for public recipe reads (`exemptGETPathPrefixes`)

### Phase 4: Testing
- [x] Add unit tests for new service methods (`ListByOwner`, `RecipeToBsonM`, `isPathExempt`)
- [x] Add integration tests for ownership validation (`recipes_ownership_test.go`)
- [x] Test edge cases (unauthenticated access, wrong owner, dev mode without Keycloak)

### Phase 5: Documentation
- [x] Update Swagger annotations (`swag init`)
- [ ] Update frontend to handle new fields (UI repo, out of scope here)

---

## 🧪 Test Cases

### Unit Tests *(as built: Ginkgo v2 specs, per project convention — no plain `testing` functions)*

- `internal/features/recipes/recipes_ownership_test.go` — API-level specs using
  `httptest` (no fixed port) with a fake account middleware and a real MongoDB:
  POST assigns owner / 401 without account / dev-mode zero owner, PUT/DELETE
  403 for non-owner and success for owner (owner preserved), `GET /recipes/me`,
  `ListByOwner`, and `RecipeToBsonM` owner-filter cases.
- `internal/server/auth/middleware_internal_test.go` — `isPathExempt` specs
  (all-method exemptions vs. GET-only exemptions).
- `internal/features/account/mock_repository_test.go` — `MockAccountRepository`,
  an in-memory `AccountRepository` for tests (test-only file, not shipped).

Note: `models.NewRecipe` takes a `RecipeID` (`NewRecipe(id)`), not a name.

### Integration Tests

1. **Create Recipe Flow:**
   - Authenticate user
   - Create recipe
   - Verify owner is set correctly
   - Verify recipe appears in user's recipes

2. **Edit Recipe Flow:**
   - Create recipe as User A
   - Try to edit as User B → Should fail
   - Edit as User A → Should succeed

3. **Delete Recipe Flow:**
   - Create recipe as User A
   - Try to delete as User B → Should fail
   - Delete as User A → Should succeed

4. **View Recipe Flow:**
   - Create recipe as User A
   - View as User B → Should succeed (read-only)
   - View as anonymous → Should succeed (read-only)

---

## 🔒 Security Considerations

### Authentication Requirements
- All recipe modifications (create, update, delete) require authentication
- Read operations (get, list) do NOT require authentication
- Ownership is verified at the service layer, not just the handler layer

### Authorization Checks
```go
// Always verify ownership before modification:
if recipe.Owner != currentUser.ID {
    return errors.New("not authorized")
}
```

### Edge Cases
1. **Unauthenticated users**: Can view recipes but cannot create, update, or delete
2. **Expired sessions**: Middleware will reject requests with invalid/expired tokens
3. **Account deletion**: Recipes remain but owner reference may be invalid (consider cascade delete or soft delete)

---

## 📊 Backward Compatibility

### Database Migration
- Run migration script to assign system account to existing recipes without owner
- OR: Make owner field optional initially, then require it after migration

### API Compatibility
- Existing GET endpoints remain unchanged
- Existing responses include new `owner` field (non-breaking)
- New endpoints (`/recipes/me`) are additive
- Breaking changes: POST/PUT/DELETE now require authentication

**Mitigation for Breaking Changes:**
- Document in release notes
- Provide migration guide for API clients
- Consider versioning the API if needed

---

## 🎯 Rollout Plan

### Step 1: Development
- Implement changes in feature branch
- Write comprehensive tests
- Review code

### Step 2: Staging
- Deploy to staging environment
- Test with existing data
- Run migration scripts
- Verify all functionality

### Step 3: Production
- Announce downtime for migration
- Run database migration
- Deploy new code
- Monitor for errors
- Roll back if issues occur

---

## 📝 Open Questions

1. **What happens to recipes when an account is deleted?**
   - Option A: Cascade delete (delete user's recipes)
   - Option B: Set owner to system account
   - Option C: Soft delete account, keep recipes

2. **Should we support transferring recipe ownership?**
   - Current: No (not in scope)
   - Future: Maybe via admin API

3. **Should we add an endpoint to get recipes by a specific user (not just current user)?**
   - Option: `GET /api/v1/users/{userId}/recipes`
   - Privacy: Only show if requester is the user or admin

4. **Should we add pagination to the my recipes endpoint?**
   - Likely yes, if users have many recipes

5. **Should we index recipes by owner for better query performance?**
   - Yes, already planned

---

## ✅ Acceptance Criteria

- [ ] Every recipe has an owner
- [ ] Only authenticated users can create recipes
- [ ] Recipe creator is automatically set as owner
- [ ] Only owner can update their recipes
- [ ] Only owner can delete their recipes
- [ ] Everyone can view all recipes
- [ ] Users can list their own recipes
- [ ] All tests pass
- [ ] Database migration succeeds
- [ ] Documentation is updated

---

## 📚 References

- [Current Recipe API](internal/features/recipes/recipes_api.go)
- [Authentication Middleware](internal/server/auth/middleware.go)
- [Account Repository](internal/features/account/repository.go)
- [Auth Callbacks](internal/features/account/auth_callback.go)
- [Recipe Model](models/models.go)
- [Migration command](../cmd/migrateowners/main.go)

---

## 🛠️ Implementation notes (as built)

Deviations from the original sketches in this document:

1. Route param for recipe endpoints is `:recipe` (const `RECIPE`), not `{id}`; PUT/DELETE return `204` with no body.
2. The `RecipeDB` interface keeps its existing shape (`db.DB + Recipes + Clear()`); `ListByOwner` was added to `Recipes` and implemented by `MongoRecipeDB` (query) and `driveRecipes` (in-memory filter). Owner filtering in search goes through `RecipeSearchFilter.Owner` + `IDs()`.
3. MongoDB queries use the custom `"id"` field (not `_id`); the `Recipe` struct has no bson tags, so no tag was added for `owner` either.
4. The gin context key is the named constant `account.AccountContextKey`, not a string literal.
5. Public read access required a **method-aware** exemption in the OAuth middleware (`exemptGETPathPrefixes`, GET only) — a plain prefix exemption for `/api/v1/recipes` would also have exempted POST/PUT/DELETE.
6. When `keycloak.enabled=false`, writes are allowed without an account and get the zero `AccID` as owner (dev mode); ownership is enforced only when Keycloak is enabled.
7. Migration lives in `cmd/migrateowners` (`make migrate-owners`) and creates the `system@recipes-manager` account if missing.
8. Tests are Ginkgo v2 specs; API tests use `httptest` and a configurable server address instead of a hardcoded `:8080`.
9. `/version` and `/health` are served at root level (Kubernetes probes) **and** under `/api/v1/`; both are auth-exempt.
