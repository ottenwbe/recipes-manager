# Feature: Local Source Storage with Per-Source Folders and Deletion Cascade

## 📋 Overview

This feature makes **local sources** first-class, per-source storage:

1. Every local source gets its **own folder** under the account's directory:
   `<local.default.directory>/<account-uuid>/<source-folder>/`. An account can
   have **n local sources → n folders**.
2. **Deleting a local source deletes its folder** (including all recipe files
   exported into it).
3. If the deleted source was the account's **last local source**, the account
   directory `<local.default.directory>/<account-uuid>/` is deleted as well.
4. **Account deletion cascades**: all source connections are removed — local
   sources with their folders, Drive sources with token revocation.

Google Drive storage is remote, so folder mechanics do not apply to it; the
account-deletion cascade covers it via token revocation (§7).

### Existing gaps this feature closes

Investigation of the current code (`internal/features/sources/`) found:

| # | Gap | Where |
|---|-----|-------|
| G1 | `LocalClient` keeps state **per account** (`accountRoots`/`accountRecipes` keyed by `AccID` only). Multiple local sources of one account **collide** — every `SetRootDirectory` overwrites the previous root, so "n sources → n folders" is impossible today. | `local_client.go` (`LocalClient` struct), `account_source_service.go` (`CreateAccountSource`) |
| G2 | `DeleteAccountSource` deletes only the DB record and the in-memory registry entry (plus Drive tokens). **No folder on disk is ever deleted.** For local sources it doesn't even call `LocalClient.DisconnectAccount`, so in-memory state leaks until restart. | `account_source_service.go` (`DeleteAccountSource`) |
| G3 | `DeleteAccountSource` calls `driveClient.DisconnectAccount(accountID)` **regardless of the deleted source's type** — deleting a *local* source revokes the account's *Drive* connection and deletes its token file. | `account_source_service.go` (`DeleteAccountSource`) |
| G4 | Account deletion (`DELETE /accounts/me`) never calls `DeleteAllAccountSources` — account-source records, Drive tokens and local folders survive account deletion (GDPR Art. 17 gap). Already flagged as open question #4 in `FEATURE_ACCOUNT_DELETION.md`. | `internal/features/account/api.go` (`handleDeleteAccount`) |

### 🎯 Goals

1. Per-source folders under `<account-uuid>/`; n sources → n folders; each
   source syncs/exports independently.
2. Deleting a source removes its folder; deleting the last local source also
   removes the account directory.
3. Account deletion removes all source connections (folders, token revocation,
   DB records).
4. Safety: never delete outside `<local.default.directory>/<account-uuid>/`;
   never delete a folder still used by another local source.

### 🚫 Non-Goals

- Deleting DB recipes that were imported from a deleted source (recipes remain
  the system of record; folder deletion does not cascade into the `recipes`
  collection).
- Multiple Drive sources per account (`DriveClient` tokens stay account-level;
  see open question 2).
- Human-readable folder names (see open question 1).
- UI confirmation dialog (frontend follow-up; the backend API shape is
  unchanged).
- Soft delete / trash — deletion is immediate and permanent.

---

## 🏗️ Technical Design

### 1. Directory layout

```
<local.default.directory>/                # config: local.default.directory (default "data/local")
└── <account-uuid>/                       # account base directory
    ├── <source-id-1>/                    # folder of local source 1
    │   ├── My Recipe.json
    │   └── My Recipe_picture_0.jpg
    ├── <source-id-2>/                    # folder of local source 2
    └── ...
```

- Account base directory: `<local.default.directory>/<account-uuid>` (unchanged).
- **Folder name = sourceID (UUID string)**. Rationale: guaranteed unique
  (n sources → n distinct folders), stable across renames, needs no
  sanitization, no collisions. Human-readable names are open question 1.
- New local sources store their relative directory in
  `AccountSource.Config["directory"]` = their sourceID at creation time; the
  existing resolver (`resolveAccountRoot`) maps that to
  `<account base>/<sourceID>`.
- Custom subdirectories (via the connect "code" parameter) keep working:
  resolved under the account base with the existing path-traversal guard.

### 2. Migration: not required

The app is **not live** — there are no existing local sources or folders to
migrate, so there is **no migration script and no data moves**. New local
sources always get a dedicated `<sourceID>` folder. The resolver keeps its
"empty directory → account base" behavior as a harmless default; in the new
model only sources with an explicitly stored relative directory (their
sourceID or a custom path) exist.

### 3. LocalClient rework: state per (account, source)

Replace the account-keyed maps with a source-keyed store:

```go
type localSourceKey struct {
    accountID models.AccID
    sourceID  SourceID
}

type LocalClient struct {
    mu      sync.Mutex
    sources map[localSourceKey]*localSource
}

type localSource struct {
    accountID models.AccID
    sourceID  SourceID
    rootDir   string
    recipes   *localRecipes
}
```

New/changed methods (all source-scoped):

- `SetRootDirectoryForSource(accountID, sourceID, directory)` — resolves via
  `resolveAccountRoot`; the resolver itself is unchanged (empty → account base
  for legacy sources; new sources never store empty, see §5).
- `RecipesForSource(accountID, sourceID) SourceRecipes`
- `ExportRecipesForSource(accountID, sourceID, recipes) (int, error)`
- `RefreshSource(accountID, sourceID) error`
- `DisconnectSource(accountID, sourceID)` — in-memory cleanup only (no disk
  deletion; that is the service's job, §6)
- `HasSourcesForAccount(accountID) bool`
- `AccountBaseDirectory(accountID) string` — exposed for deletion logic
- `DeleteSourceDirectory(accountID, sourceID) error` — guarded `os.RemoveAll`
  (containment check per the Security Considerations below)

### 4. Per-source client adapter (SourceClient interface unchanged)

The `Sources` registry is keyed by `(accountID, SourceID)`;
`SyncService.syncFromSource` resolves clients via
`ClientByAccount(accountID, sourceID)` and then calls
`RecipesForAccount(accountID)`. If the single shared `LocalClient` were
registered for every local source, its account-level methods could not tell
the sources apart. Therefore the service registers a thin per-source adapter:

```go
type localSourceClient struct {
    client    *LocalClient
    accountID models.AccID
    sourceID  SourceID
}
// Implements SourceClient. Every method verifies the accountID and delegates
// to client.<...>ForSource(c.accountID, c.sourceID).
```

- `CompleteOAuthFlow` and `EnsureSourceClient` register a `localSourceClient`
  instead of the shared `LocalClient`.
- Sync/export/import flow through the adapter and hit the correct folder.
- `SourceClient`, `SourceRecipes` and `Sources` interfaces and `DriveClient`
  are untouched — no Drive-path impact.

**Rejected alternative:** extending `SourceClient` with source-scoped methods
— it would ripple into `DriveClient` and every call site for no gain.

### 5. Connect-flow changes

- `CreateAccountSource` (local): store `Config["directory"] = sourceID`,
  resolve to `<account base>/<sourceID>`, and create the folder eagerly
  (`os.MkdirAll`) — explicit lifecycle instead of lazy creation on first read
  (`ensureCache`). No longer calls the account-level
  `SetRootDirectory(accountID, "")` (fixes G1).
- `CompleteOAuthFlow` (local): the "code" parameter stays an optional custom
  subdirectory under the account base; **an empty code keeps the stored
  `Config["directory"]`** (today it overwrites it with `""`, which would reset
  a new source to the account base — fix).
- `EnsureSourceClient` / `ExportRecipes` (local): re-derive per-source state
  from `Config["directory"]` and register/resolve the adapter — same as
  today, but per source (restart-safe).

### 6. Deletion flow (`DeleteAccountSource`)

```
1. accountSource = repo.GetAccountSource(accountID, sourceID)  // read type + config FIRST
2. repo.DeleteAccountSource(accountID, sourceID)               // DB record; hard failure aborts
3. sources.RemoveByAccount(accountID, sourceIDValue)           // registry (best effort, as today)
4. if driveClient != nil AND accountSource.Type == GoogleDriveSource:
       driveClient.DisconnectAccount(accountID)                // G3 fix: type-aware
5. if accountSource.Type == LocalSource:
       deleteLocalSourceStorage(accountID, accountSource)
```

`deleteLocalSourceStorage`:

```
a. dir = resolveAccountRoot(accountID, accountSource.Config["directory"])  // guarded
b. remaining = repo.GetAccountSources(accountID)   // post-delete: excludes the deleted source
   if any remaining LOCAL source resolves to the same dir:
       log.Warn("folder still in use by another local source; skipping deletion")
       return                                       // shared-directory guard
c. os.RemoveAll(dir)   // best effort; log and continue on error
d. if no remaining local source exists for the account:
       os.RemoveAll(AccountBaseDirectory(accountID))  // last-source rule
       localClient.CleanupAccount(accountID)          // in-memory state
```

**Order rationale:** the DB record is deleted first — a failed folder cleanup
must never leave a DB record pointing at a deleted folder, and a failed DB
deletion must never touch files. Folder cleanup is best effort with warning
logs, consistent with the existing Drive-disconnect and account-deletion
recipe policies.

The "last local source" check is **DB-based** (not in-memory), so it stays
correct across restarts.

**G3 note:** step 4 becomes type-aware — deleting a local source no longer
revokes the account's Drive connection.

### 7. Account-deletion cascade (G4 fix)

New minimal interface in `internal/features/account` (mirrors `RecipeDeleter`):

```go
type SourceDeleter interface {
    DeleteAllAccountSources(accountID models.AccID) error
}
```

- `AddAuthAPIsToHandler(handler, repo, recipeDeleter, sourceDeleter, cfg)` —
  one additional parameter; `main.go` passes `accountSourceService`, which
  already implements `DeleteAllAccountSources`.
- Order in `handleDeleteAccount`: recipes → **account sources (folders + token
  revocation + records)** → account → logout.
- `DeleteAllAccountSources` already loops `DeleteAccountSource`, so it
  inherits the folder deletion of §6 automatically — no separate logic needed.
- Failure policy: log and continue (same as today's recipe deletion) —
  account deletion must not be blocked by storage errors.

### 8. API / docs

- Endpoint shapes unchanged. `DELETE /api/v1/accounts/me/sources/{sourceId}`
  now also deletes the local folder — update the Swagger `@Description` and
  regenerate docs (`make api-docu`).
- `DELETE /api/v1/accounts/me` response message unchanged; behavior extended
  to sources.

---

## 🧪 Test Cases (Ginkgo v2 + Gomega)

`local_client_test.go`:
1. Two local sources of one account have independent roots; recipes exported
   to one are not visible in the other.
2. `SetRootDirectoryForSource` with the new-source default resolves to
   `<base>/<acc>/<sourceID>`.
3. `DeleteSourceDirectory` refuses paths outside the account base (traversal
   attempt is rejected, warning logged).

`account_source_service_test.go`:
4. Deleting a local source deletes its folder (files gone from disk).
5. Deleting one of two local sources leaves the other source's folder intact.
6. Deleting the last local source also deletes the account base directory.
7. Two sources configured with the same custom directory: deleting one keeps
   the folder (shared-directory guard).
8. Stored directory escaping the account base: no deletion, warning logged.
9. Deleting a Drive source does not touch the filesystem and does not delete
   local folders; deleting a local source no longer revokes Drive (G3
   regression).
10. `DeleteAllAccountSources` deletes all local folders + account base and
    revokes Drive connections.

`account/api_test.go`:
11. Account deletion calls `DeleteAllAccountSources`; account deletion still
    proceeds when source cleanup fails (logged).

Sync tests (`sync_service_test.go`):
12. Two local sources of one account sync independently through the registry
    adapter.

## 🔒 Security Considerations

- **Containment:** the deleted path is resolved via `resolveAccountRoot` and
  must stay within `<local.default.directory>/<account-uuid>`; anything else
  is never deleted (reuses the existing traversal guard; log + skip).
- **Shared-directory guard:** a folder referenced by any remaining local
  source is never deleted.
- **No user input in paths:** folder names are server-generated (sourceID
  UUIDs); custom subdirectories pass through the existing allowlist
  resolution.
- **Symlinks:** `os.RemoveAll` removes the link itself and does not recurse
  into symlink targets; the containment check runs on the cleaned path before
  deletion.
- **GDPR Art. 17:** account deletion now actually removes local files and
  revokes Drive tokens (fixes G4).

## 📊 Backward Compatibility

- No API shape changes; behavior change: source deletion becomes destructive
  for local sources (documented in Swagger + release notes).
- Legacy local sources keep working with their existing directories (no file
  moves).
- Drive flows unchanged except the type-aware disconnect fix (G3).

## 📋 Implementation Plan

- [ ] Phase 1: LocalClient rework (per-source state + `localSourceClient`
      adapter) + unit tests
- [ ] Phase 2: Service wiring (Create/Complete/Ensure/Export per source;
      eager folder creation on connect)
- [ ] Phase 3: Deletion flow (`DeleteAccountSource` + guards; G3 type-aware
      disconnect)
- [ ] Phase 4: Account cascade (`SourceDeleter` interface,
      `handleDeleteAccount` wiring, `main.go`)
- [ ] Phase 5: Tests (list above; `make verify`)
- [ ] Phase 6: Docs — Swagger annotations + `make api-docu`; pointer in
      `FEATURE_ACCOUNT_DELETION.md`; release notes
- [ ] Phase 7 (frontend): confirmation dialog (type-to-delete) in the source
      card warning that the folder and its contents will be deleted
      permanently (open question 3, resolved: yes)

## ✅ Acceptance Criteria

- [ ] n local sources per account → n independent folders under
      `<account-uuid>/`
- [ ] Deleting a local source deletes its folder
- [ ] Deleting the last local source also deletes the account directory
- [ ] Account deletion removes all source connections (folders, tokens,
      records)
- [ ] No deletion outside the account base directory; shared legacy folders
      are protected
- [ ] Drive behavior unaffected (except the G3 fix)
- [ ] All tests pass (`make verify`); docs regenerated

## 📝 Open Questions

1. **Folder naming:** ~~sourceID UUID vs. sanitized source name~~
   **Resolved:** sourceID UUID (confirmed at review).
2. **Drive multi-source:** ~~out of scope here?~~
   **Resolved:** out of scope — `DriveClient` tokens stay account-level.
3. **UI:** ~~should the frontend require an explicit confirmation?~~
   **Resolved:** yes — the UI must show a confirmation dialog (type-to-delete)
   before deleting a local source, warning that the folder and its contents
   are deleted permanently. The backend proceeds regardless.

## 📚 References

- `internal/features/sources/local_client.go`, `account_source_service.go`,
  `repository.go`, `sync_service.go`
- `internal/features/account/api.go` (`handleDeleteAccount`, `RecipeDeleter`)
- `design/FEATURE_ACCOUNT_SOURCES.md` (account sources)
- `design/FEATURE_ACCOUNT_DELETION.md` (cascade; its open question #4 is
  resolved by this feature)
