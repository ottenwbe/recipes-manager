# AGENTS.md — recipes-manager (Go backend)

Go backend for Recipes Manager: Gin REST API, MongoDB, Viper config, Keycloak auth, Google Drive sources, Swagger.

Module: `github.com/ottenwbe/recipes-manager` (Go 1.26). Application-internal packages live under `internal/` (currently `internal/config`, `internal/db`, `internal/logging`, `internal/server`, `internal/version`, and `internal/features/` with the feature packages `internal/features/account`, `internal/features/recipes` and `internal/features/sources`). The shared recipe domain types live in `models/`. Feature packages live in `internal/features/`; entrypoint is `main.go` at the root. The former monolithic `core/` package has been split into focused packages.

**Note**: For a comprehensive overview of the system architecture, including the updated design with account-specific sources, refer to [design/ARCHITECTURE.md](design/ARCHITECTURE.md).

## Go standards

- Follow standard Go conventions: idiomatic naming, small focused functions, explicit error handling (`if err != nil { ... }`), no panics in request paths.
- Every `.go` file starts with an SPDX license identifier as its first line (same convention as the Python recommender service):
  ```go
  // SPDX-License-Identifier: MIT
  ```
  (The project is MIT-licensed — see `LICENSE`. Older files still carry the `/* MIT License - see LICENSE file */` block comment; new and touched files use the SPDX line.)
- Logging via logrus, imported as `log "github.com/sirupsen/logrus"`.
- Locking: prefer `defer mu.Unlock()`. When a lock-guarded lookup's result is used outside the lock (e.g., disk I/O afterwards), factor the lookup into a small helper that holds the lock only for the lookup (see `LocalClient.lookupSource`) instead of repeating explicit `Lock()`/`Unlock()` pairs at call sites.
- Format and vet before committing: `make fmt` (gofmt -s) and `make vet` (`go vet ./...`). `make verify` runs all QA steps (mod verify, vet, test). Keep dependencies tidy with `go mod tidy`; add new deps via `go get`. API endpoints carry Swagger annotations; regenerate docs with `make api-docu` (`swag init`).

**Build and Quality Commands**: Use the provided `make` commands for all build and quality checks:
- `make fmt` - Format code with gofmt
- `make vet` - Run go vet
- `make verify` - Run all QA steps (mod verify, vet, test)
- `make test` - Run all tests with MongoDB container
- `make build` - Build the application

If these commands are not natively executable in your environment (e.g., due to missing dependencies like gcc for cgo), it is acceptable to run them in a container with the appropriate Go toolchain and dependencies installed.

## Testing — use Ginkgo

All tests use **Ginkgo v2 + Gomega** (already in `go.mod`). Do not write plain `testing` table tests for new specs.

- Each package has one suite bootstrap file, e.g. `recipes/recipes_suite_test.go`:
  ```go
  package recipes

  import (
      "testing"

      . "github.com/onsi/ginkgo/v2"
      . "github.com/onsi/gomega"
  )

  func TestRecipes(t *testing.T) {
      RegisterFailHandler(Fail)
      RunSpecs(t, "Recipes Suite")
  }
  ```
- Specs live in `*_test.go` files in the same package, using dot imports and BDD style:
  ```go
  var _ = Describe("Utils", func() {
      Context("UniqueSlice", func() {
          It("should remove duplicates", func() {
              Expect(UniqueSlice([]string{"a", "b", "a"})).To(Equal([]string{"a", "b"}))
          })
      })
  })
  ```
- Run tests with `make test` (runs `test.sh`: starts a MongoDB container, then `ginkgo -v -cover ./...`). DB-backed tests require that MongoDB, so prefer `make test` over raw `go test`. For a single package: `ginkgo ./recipes/...`.
- New package? Add a `<pkg>_suite_test.go` bootstrap with `RunSpecs` before adding specs.
- **Specs must not leak global state or depend on execution order.** Ginkgo randomizes the top-level container order on every run, so later-running specs must see the same configuration as earlier ones. Suite bootstraps own suite-wide config defaults (e.g., `sources_suite_test.go` enables `drive.enabled`); specs must not override those in `BeforeEach`/`AfterEach` — if a spec truly needs a different value, save and restore the exact previous value and never leave a default behind that breaks other specs.

### Test file layout

These rules apply to packages under `internal/` and to `models/` (not to the root `main.go`).

- **Every non-test `*.go` file with logic has a corresponding `*_test.go`** with the same base name, holding that file's unit specs: `service.go` → `service_test.go`, `query.go` → `query_test.go`, etc. When you rename or split a source file, move/rename its test file the same way (`git mv` to keep history).
- **Declaration-only files** (interfaces, constants, sentinel errors — no behavior) are exempt from the test-file rule; instead put compile-time assertions in the source file itself, e.g. `var _ RecipeStore = (*MongoRecipeStore)(nil)` at the bottom of the interface file.
- All specs are **behavior-driven**: Ginkgo v2 `Describe`/`Context`/`It` with Gomega matchers, as shown above. No plain `testing` table tests (Ginkgo's own `DescribeTable`/`Entry` is fine).
- Specs that exercise a **whole feature across several files or layers** (e.g. store + HTTP API together, like the recipe ownership/visibility specs) are **integration tests** and live in `<package>_test.go` (e.g. `recipes_test.go`) — not in per-file test files. The suite bootstrap stays in `<package>_suite_test.go`.
- Keep per-file test files focused on their own unit; shared test helpers (fakes, request helpers) may live in the `<package>_test.go` integration file.
- **Coverage floor (ratchet):** CI must fail when a package's statement coverage drops below its committed baseline. The baseline is ratcheted upward as packages improve — the target for feature packages under `internal/features/` is **80%**. Do not set a hard 80% floor repo-wide today: packages with heavy external integration (e.g. `account`, `server/auth`) sit far below that and a hard floor would block every PR.

## Configuration Management

All configuration follows a consistent pattern to ensure maintainability, testability, and explicit dependencies:

### Rules

1. **Module-owned configuration**
   - Each package defines its own configuration constants in a `constants.go` file or at the top of the relevant source file.

2. **Module-prefixed naming**
   - Configuration keys MUST use the module name as a prefix, e.g., `account.allowed_redirect_hosts`, `server.cors_origin`.
   - Use lowercase with underscores for multi-word keys.

3. **Constants for config keys**
   - Config keys MUST be defined as package-level `const` values.
   - Never use raw string literals for config keys in code.

4. **Defaults in factory functions**
   - Module defaults MUST be set in factory functions (e.g., `NewAuthMiddleware`, `NewService`) using `cfg.SetDefault()`.
   - Do NOT use `init()` for setting defaults (non-deterministic order, hard to test).
   - Do NOT rely on `main.go` for module-specific defaults.

5. **Dependency injection**
   - Pass `config.RecipeConfig` to struct constructors/factory functions.
   - Store config as a field on the struct for access in methods.
   - Do NOT access the global `config.Config` directly from package-level functions.

6. **Access pattern**
   - Within a struct method: `m.cfg.GetString(account.SomeConfigCfg)`
   - In a factory function: `cfg.SetDefault(account.SomeConfigCfg, defaultValue)`

### Example

```go
// internal/features/account/constants.go
package account

const AllowedRedirectHostsCfg = "account.allowed_redirect_hosts"

// internal/features/account/auth.go
type AuthService struct {
    cfg  config.RecipeConfig
    repo AccountRepository
}

func NewAuthService(cfg config.RecipeConfig, repo AccountRepository) *AuthService {
    // Set module-specific defaults
    cfg.SetDefault(AllowedRedirectHostsCfg, []string{})
    return &AuthService{cfg: cfg, repo: repo}
}

func (a *AuthService) IsSafeRedirect(rawURL string) bool {
    allowedHosts := a.cfg.GetStringSlice(AllowedRedirectHostsCfg)
    // ... validation logic
}

// Usage in handler setup
func AddAuthAPIsToHandler(handler server.Handler, repo AccountRepository, cfg config.RecipeConfig) {
    authService := NewAuthService(cfg, repo)
    // ... register handlers
}
```

## Recipe interfaces: DB-side scoping convention and source-side reads

There are two recipe interfaces, split by responsibility:

* **`recipes.Recipes` / `recipes.RecipeStore`** (`internal/features/recipes/recipes_interface.go`) —
  the account-scoped database interface, implemented by `MongoRecipeStore` only. It backs the REST
  API and the sync service (which copies source recipes into the database).
* **`sources.SourceRecipes`** (`internal/features/sources/source.go`) — the minimal read-only
  interface (`List`, `Pictures`, `Num`) implemented by the per-account source providers
  (`localRecipes`, `driveRecipes`). A source only ever holds the recipes of the one account it
  belongs to, so `SourceRecipes` deliberately has **no owner parameter and no visibility
  scoping** — the data is isolated by construction. Providers must never implement
  `recipes.Recipes`; the sync service stamps `recipe.Owner = accountID` before inserting into
  the database.

All `Recipes`/`RecipeStore` methods take `ctx context.Context` as their **first parameter**; handlers pass
`c.Request.Context()` so cancellation and deadlines reach the database layer (the store additionally wraps
it in a 10s operation timeout). The sync service and tests pass their own ctx (e.g. `context.Background()`).

All `Recipes` methods follow one scoping convention, so account-facing code can never accidentally
touch another account's data:

1. **Accessible scope — no postfix.** `List(owner)`, `Get(id, owner)`, `IDs(filter, owner)`,
   `Random(owner)`, `Num(owner)`, `Picture(id, name, owner)`/`Pictures(id, owner)` return what the
   account can see: its own private recipes plus all public recipes.
   `Get`/`GetByOwner` return an invalid recipe when the id does not exist or is not accessible.
2. **Owned-only scope — `ByOwner` postfix.** `ListByOwner(owner)`, `GetByOwner(id, owner)`,
   `NumByOwner(owner)`, `UpdateByOwner(id, owner, recipe)`, `RemoveByOwner(id, owner)`,
   `RemoveAllByOwner(owner)`, `AddPicture(pic, owner)` operate only on recipes owned by the
   account. Owner-guarded mutations return `ErrNotFoundOrNotOwned` when the recipe does not
   exist or belongs to someone else (never a different "not found" error — that would leak
   existence across accounts). API handlers map both "missing" and "not owned" onto the same
   404 (anti-enumeration).
3. **Mutations exist only in owned-only form.** There is no unscoped `Update`/`Remove` on the
   interface. `Insert(recipe)` is the one exception: it creates a recipe and ownership comes
   from `recipe.Owner`.
4. **The owner is always an explicit `models.AccID` parameter.** The interface must not resolve
   the account from request context — it is also used by the sync service and by tests.
5. **No unscoped helpers exist.** Methods that ignore accounts entirely (the former concrete
   `Update`, `Remove`, `GetByName`, `RemoveByName` on `MongoRecipeStore`) were removed: every
   mutation goes through the owned-only `ByOwner` methods, and tests use scoped lookups plus
   `Clear()`. Do not reintroduce account-ignoring methods on the store.

When adding a method to `Recipes`, first decide its scope (accessible vs. owned-only) and
name it accordingly; update this convention only consciously. Source providers only ever
implement `SourceRecipes` — do not add owner-aware methods to them.

## Package structure

Rules for organizing code; rationale and the future direction live in [DESIGN_PACKAGE_STRUCTURE.md](design/DESIGN_PACKAGE_STRUCTURE.md).

- **Feature-first packages**: application functionality lives under `internal/features/<name>/`, one directory per domain concept (`account`, `recipes`, `sources`). Do not introduce layer-first packages that cut across features (a global `internal/service` or `internal/http`).
- **Feature boundaries use consumer-defined interfaces**: one feature must not import another feature's concrete types. The consumer declares the small interface (see `account.RecipeDeleter` and `account.SourceDeleter`) and the provider feature implements it — dependency inversion keeps the graph acyclic and features testable in isolation.
- **External systems behind adapters**: identity providers, cloud storage and similar dependencies are accessed only through ports/adapters; provider-specific types must not cross feature boundaries.
- **Naming**: packages are domain nouns; technology names go in subpackages (e.g. `identity/keycloak/`, never a top-level `keycloak/`).
- **`models/` is a shrinking shared kernel**: it exists only because Go forbids import cycles. New types belong in the feature that owns them; reserve `models/` for truly cross-cutting value objects (`AccID`, `RecipeID`, ...).
- **Splitting a package is a conscious decision**: split only when one of the triggers in the design doc applies (halves changing for different reasons, heavy mocking to test one half, swapping an external dependency, ~2–3k+ lines). When splitting, refactor incrementally — keep the repo buildable and tests green at every step and move tests with the code; no big-bang rewrites.

## Design Documents

The `design/` directory contains the system architecture and feature specifications. **[ARCHITECTURE.md](design/ARCHITECTURE.md)** is the primary reference for understanding the overall system architecture. Feature-specific designs are documented in files following the `FEATURE_*.md` naming pattern. Cross-cutting architectural decisions and future direction are documented as `DESIGN_*.md` — see [DESIGN_PACKAGE_STRUCTURE.md](design/DESIGN_PACKAGE_STRUCTURE.md) (proposed package-structure direction and split decision framework; status: future design, not yet implemented).

**Important**: Before implementing any new feature, document its requirements and specifications in the `design/` folder first, following the `FEATURE_*.md` pattern.
