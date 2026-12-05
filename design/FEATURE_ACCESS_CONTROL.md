# Feature: Access Control and Recipe Visibility

## Overview

This document describes the implementation plan for a new access control system that restricts recipe access to authenticated users only, with support for public/private recipe visibility.

## Current State

Currently, the Recipes Manager application:
- Allows unauthenticated users to read all recipes
- Allows unauthenticated writes only in development mode with explicit configuration
- Supports recipe ownership (each recipe belongs to an account)
- Does NOT enforce authentication for reading recipes

## Target State

### Phase 1: Authentication-Required Access

**Requirement:** Only logged-in users can see recipes.

#### Backend Changes (recipes-manager)

1. **Middleware Configuration**
   - Modify `exemptPathPrefixes` in `internal/features/account/middleware.go`
   - Remove `/api/v1/recipes` from exempt GET paths
   - Keep `/api/v1/auth` and `/api/v1/health` as exempt

2. **API Endpoint Security**
   - All recipe-related endpoints should require authentication:
     - `GET /api/v1/recipes` - List all recipes (authenticated users only)
     - `GET /api/v1/recipes/:id` - Get single recipe (authenticated users only)
     - `GET /api/v1/recipes/me` - Get my recipes (already authenticated)
     - `GET /api/v1/recipes-random` - Get random recipe (authenticated users only)
     - `GET /api/v1/recipes-count` - Get recipe count (can remain public or require auth)
   - Return `401 Unauthorized` for missing tokens
   - Return `403 Forbidden` for invalid/expired tokens

3. **Database Query Modifications**
   - When listing recipes (`GET /api/v1/recipes`), filter by:
     - All public recipes from all users
     - All private recipes owned by the authenticated user
   - Add query parameter `?myRecipes=true` to list only user's own recipes

4. **Configuration**
   - Add new config flag: `security.requireAuthenticationForRead` (default: true)
   - When enabled, enforce authentication on all read operations
   - When disabled, maintain current behavior (backward compatibility)

#### Frontend Changes (recipes-manager-ui)

1. **ProtectedRoute Component**
   - Modify `src/components/ProtectedRoute.tsx`
   - Currently only protects specific routes (e.g., `/my-recipes`, `/add`)
   - **Change:** ALL routes should be protected except `/login` and `/oauth-callback`
   - Redirect to `/login?returnTo=<current-path>` when not authenticated

2. **PublicRoute Component**
   - Currently redirects authenticated users away from login
   - **Change:** Should only allow access to `/login` and `/oauth-callback` when not authenticated
   - Redirect to `/` (or home) if user is already authenticated

3. **App Routing**
   - Wrap all routes except login/oauth-callback in `ProtectedRoute`
   - Example:
     ```tsx
     <Routes>
       <Route path="/login" element={<PublicRoute><LoginPage /></PublicRoute>} />
       <Route path="/oauth-callback" element={<OAuthCallbackPage />} />
       <Route path="/" element={<ProtectedRoute><Home /></ProtectedRoute>} />
       <Route path="/recipes" element={<ProtectedRoute><Recipes /></ProtectedRoute>} />
       <Route path="/my-recipes" element={<ProtectedRoute><MyRecipesPage /></ProtectedRoute>} />
     </Routes>
     ```

4. **AuthContext Updates**
   - Add helper function to check if Keycloak is enabled AND user is authenticated
   - Modify `useRequireAuth` to redirect to login when not authenticated

5. **Error Handling**
   - Handle 401/403 errors from backend
   - Redirect to login page when receiving 401/403
   - Show user-friendly message: "Please log in to view recipes"

#### API Contract Changes

1. **Response Codes**
   - `401 Unauthorized` - Missing or invalid authentication credentials
   - `403 Forbidden` - Valid credentials but insufficient permissions
   - Both should trigger redirect to login in frontend

2. **New Endpoint Parameters**
   - `GET /api/v1/recipes?includePrivate=false` - Only show public recipes
   - `GET /api/v1/recipes?includePrivate=true` - Show all recipes user can access
   - Default: `includePrivate=true` (show all accessible recipes)

### Phase 2: Recipe Visibility (Public/Private)

**Requirement:** Users can mark recipes as public or private.

#### Backend Changes

1. **Database Schema**
   - Add `visibility` field to `Recipe` model in `models/models.go`
   - Type: `Visibility` (new enum type)
   - Values: `PUBLIC` (default), `PRIVATE`
   - MongoDB: Store as string field `visibility`

   ```go
   type Visibility string
   
   const (
       VisibilityPublic  Visibility = "public"
       VisibilityPrivate Visibility = "private"
   )
   
   type Recipe struct {
       // ... existing fields
       Visibility Visibility `json:"visibility" bson:"visibility"`
   }
   ```

2. **API Changes**
   - Add `visibility` field to Recipe creation/update requests
   - Default: `PUBLIC` (for backward compatibility)
   - Modify `GET /api/v1/recipes` to filter by visibility:
     - Authenticated user sees:
       - All PUBLIC recipes from all users
       - All PRIVATE recipes owned by themselves
   - Modify `getMyRecipes` to return all recipes owned by user (regardless of visibility)

3. **Ownership Validation**
   - When creating a recipe: Set owner to authenticated user
   - When updating a recipe: Verify owner matches authenticated user
   - When deleting a recipe: Verify owner matches authenticated user
   - Return `403 Forbidden` if user is not the owner

4. **Database Queries**
   - `List()`: No filtering (admin endpoint, if needed)
   - `ListByOwner(owner)`: All recipes by owner (regardless of visibility)
   - `ListPublic()`: All PUBLIC recipes (new method)
   - `ListAccessible(owner)`: Public recipes + user's private recipes (new method)

#### Frontend Changes

1. **Recipe Form**
   - Add visibility toggle: Public/Private
   - Default: Public
   - Show visibility status in recipe details

2. **Recipe List**
   - Show visibility indicator (e.g., 🔒 for private, 🌐 for public)
   - Filter/sort by visibility (optional)

3. **UI Changes**
   - RecipeCard: Show visibility badge
   - RecipeDialog: Allow editing visibility
   - RecipeForm: Add visibility selector

4. **API Client**
   - Update `getAllRecipes()` to handle authentication requirement
   - Update `getRecipeById()` to handle 403 errors
   - Update `createRecipe()` and `updateRecipe()` to include visibility

#### Migration Strategy

1. **Backward Compatibility**
   - Existing recipes: Default to PUBLIC visibility
   - No migration needed (schema adds field with default value)

2. **Database Migration**
   - Add `visibility` field to MongoDB recipes collection
   - Set default value: `public`
   - Can be done via:
     - MongoDB default value
     - Application migration on startup
     - Manual migration script

3. **API Versioning**
   - No breaking changes to existing API
   - New fields are additive
   - Existing clients continue to work

### Implementation Plan

#### Phase 1: Authentication-Required Access

**Backend (recipes-manager):**
- [ ] Add `security.requireAuthenticationForRead` configuration
- [ ] Modify middleware to remove `/api/v1/recipes` from exempt GET paths
- [ ] Update API handlers to return 401/403 for unauthenticated access
- [ ] Add tests for authentication enforcement

**Frontend (recipes-manager-ui):**
- [ ] Modify ProtectedRoute to protect all routes by default
- [ ] Modify PublicRoute to only allow login/oauth-callback
- [ ] Update App.tsx routing to wrap all routes in ProtectedRoute
- [ ] Add error handling for 401/403 responses
- [ ] Add redirect logic to login page

**Testing:**
- [ ] Test unauthenticated access returns 401/403
- [ ] Test authenticated users can access all recipes
- [ ] Test login redirect flow
- [ ] Test session persistence

#### Phase 2: Recipe Visibility

**Backend (recipes-manager):**
- [ ] Add `Visibility` type to models
- [ ] Add `visibility` field to Recipe struct
- [ ] Update database schema (MongoDB)
- [ ] Update Create/Update handlers to accept visibility
- [ ] Update List endpoints to filter by visibility
- [ ] Add ownership validation for write operations
- [ ] Add tests for visibility and ownership

**Frontend (recipes-manager-ui):**
- [ ] Add visibility field to Recipe type
- [ ] Add visibility toggle to RecipeForm
- [ ] Show visibility badge in RecipeCard
- [ ] Update API client to include visibility
- [ ] Add tests for visibility handling

**Deployment (recipes-manager-deployment):**
- [ ] Update configuration to enable authentication requirement
- [ ] Add migration notes for visibility field
- [ ] Update values files with new settings

### Edge Cases and Considerations

1. **Public Recipes**
   - Should be visible to all authenticated users
   - Should NOT be visible to unauthenticated users (Phase 1 requirement)
   - Can be shared via direct link (if authenticated)

2. **Private Recipes**
   - Only visible to owner
   - Not included in public recipe lists
   - Only returned when owner is authenticated

3. **Ownership**
   - Owner can always see their own recipes (public and private)
   - Owner can edit/delete their own recipes
   - Non-owners cannot edit/delete recipes (403 Forbidden)

4. **Search**
   - Search should only return recipes user can access
   - Public recipes: All users
   - Private recipes: Only owner

5. **API Versioning**
   - No breaking changes
   - New fields are optional
   - Existing clients continue to work

### Backward Compatibility

1. **Phase 1**
   - Can be disabled via configuration flag
   - Default: Disabled (maintain current behavior)
   - Opt-in: Enable via config

2. **Phase 2**
   - New field with default value
   - Existing recipes default to PUBLIC
   - No migration required

### Security Considerations

1. **Token Validation**
   - Always validate tokens on backend
   - Never trust frontend authentication state
   - Use HTTP-only, Secure cookies

2. **Ownership Checks**
   - Always verify ownership on write operations
   - Use atomic operations (UpdateByOwner, RemoveByOwner)
   - Never bypass ownership checks

3. **Visibility Enforcement**
   - Always enforce visibility on backend
   - Never expose private recipes to non-owners
   - Use database-level filters (not application-level)

4. **Error Messages**
   - Generic error messages to frontend
   - Detailed error messages in backend logs
   - Prevent information leakage

### Testing Strategy

1. **Unit Tests**
   - Authentication middleware
   - Ownership validation
   - Visibility filtering

2. **Integration Tests**
   - Full authentication flow
   - Recipe CRUD with visibility
   - Access control scenarios

3. **E2E Tests**
   - User login/logout flow
   - Recipe visibility from multiple users
   - Ownership enforcement

### Rollout Plan

1. **Phase 1: Authentication-Required**
   - Deploy to staging with feature disabled
   - Enable feature flag
   - Test thoroughly
   - Deploy to production

2. **Phase 2: Visibility**
   - Deploy to staging
   - Test visibility features
   - Migrate data (if needed)
   - Deploy to production

### Configuration Reference

**Backend Configuration:**
```yaml
# In config file or environment variables
security:
  requireAuthenticationForRead: true  # Phase 1
  allowUnauthenticatedWrites: false

keycloak:
  enabled: true
  address: "http://keycloak:8080/auth/realms/recipes"
  externalAddress: "http://127.0.0.1:32173/auth/realms/recipes"
  clientID: "recipes-manager"
```

**Environment Variables:**
```bash
RECIPES_MANAGER_SECURITY_REQUIRE_AUTH_FOR_READ=true
RECIPES_MANAGER_KEYCLOAK_ENABLED=true
RECIPES_MANAGER_KEYCLOAK_ADDRESS=http://keycloak:8080/auth/realms/recipes
RECIPES_MANAGER_KEYCLOAK_EXTERNAL_ADDRESS=http://127.0.0.1:32173/auth/realms/recipes
```

### API Changes Summary

**New/Modified Endpoints:**
- `GET /api/v1/recipes` - Now requires authentication
- `GET /api/v1/recipes/:id` - Now requires authentication
- `GET /api/v1/recipes-random` - Now requires authentication
- `POST /api/v1/recipes` - Add `visibility` field
- `PUT /api/v1/recipes/:id` - Add `visibility` field, enforce ownership
- `DELETE /api/v1/recipes/:id` - Enforce ownership

**New Response Codes:**
- `401 Unauthorized` - Missing/invalid authentication
- `403 Forbidden` - Insufficient permissions

**New Request Fields:**
- `visibility: "public" | "private"` (optional, default: "public")

### Frontend Changes Summary

**Modified Components:**
- `ProtectedRoute.tsx` - Protect all routes by default
- `PublicRoute.tsx` - Only allow login/oauth-callback
- `App.tsx` - Wrap all routes in ProtectedRoute
- `RecipeCard.tsx` - Show visibility badge
- `RecipeForm.tsx` - Add visibility selector
- `RecipeDialog.tsx` - Show/edit visibility

**New Types:**
- `type Visibility = "public" | "private"`
- Add `visibility` field to `Recipe` type

**New Helpers:**
- `useAuth()` - Check authentication status
- Redirect to login on 401/403

---

## Timeline

| Phase | Task | Estimated Duration |
|-------|------|-------------------|
| 1 | Backend: Authentication enforcement | 1-2 days |
| 1 | Frontend: Route protection | 1-2 days |
| 1 | Testing: Phase 1 | 1 day |
| 2 | Backend: Visibility model | 1-2 days |
| 2 | Backend: Ownership validation | 1 day |
| 2 | Frontend: Visibility UI | 1-2 days |
| 2 | Testing: Phase 2 | 1 day |
| - | Total | 7-11 days |

---

## Dependencies

1. **Keycloak Integration** - Must be working correctly
2. **Current Auth Middleware** - Must be functional
3. **Current Recipe API** - Must be stable
4. **Database Migration** - For Phase 2 (visibility field)

---

## Open Questions

1. Should `/api/v1/recipes-count` require authentication?
   - Recommendation: No (useful for public stats)
   - Alternative: Yes (consistent with other endpoints)

2. Should there be an admin role that can see all recipes?
   - Recommendation: Not in initial implementation
   - Future: Can be added later

3. Should we support "unlisted" recipes (not in lists but accessible via direct link)?
   - Recommendation: No (adds complexity)
   - Alternative: Yes (useful for sharing)

4. Should visibility be changeable after creation?
   - Recommendation: Yes (owner should be able to change)

5. Should we log access to private recipes?
   - Recommendation: Yes (for security auditing)

---

## Next Steps

1. Review this design with team
2. Prioritize Phase 1 vs Phase 2
3. Create implementation tickets
4. Begin implementation
