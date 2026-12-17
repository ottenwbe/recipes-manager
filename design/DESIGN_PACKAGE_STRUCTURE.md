# Design: Package Structure and Future Refactoring Direction

## Status

**Future design (proposed, not implemented).** Recorded 2026-12-17 during the
review of PR #83 (local source folders). The current feature-first structure
stays in place until one of the split triggers (§5) applies — see the decision
framework in §6.

## Context

The backend is a small, well-tested **modular monolith**: feature packages
live under `internal/features/`, shared domain types in `models/`, the HTTP
foundation in `internal/server/`. This document records *how the packages are
organized today*, *what is mixed inside them*, and *the best-practice
direction to take if/when the project outgrows the current shape* — so the
rationale survives beyond this review conversation.

Measured production-code sizes (2026-12-17, `*_test.go` excluded):

| Package | Lines | Contents |
|---|---|---|
| `internal/features/sources` | ~3980 | source plugin framework, per-account connections, Drive/local adapters, token store, sync orchestration |
| `internal/features/recipes` | ~1440 | recipe domain, Mongo repository, API |
| `internal/features/account` | ~1100 | account domain, Keycloak OIDC authn API, auth middleware wiring |
| `internal/server/auth` | ~820 | OAuth state registry, middleware, token helpers |
| `models` | ~320 | shared kernel: `Account`, `Recipe`, `AccountSource`, ID types |

## 1. What is mixed today (diagnosis)

### `account/` bundles three concerns that change for different reasons

| Concern | Pieces | Changes when… |
|---|---|---|
| **Identity / authn** | Keycloak OIDC flows, token exchange, claims, callbacks (`api.go`, `auth_callback.go`) | the identity provider or its config changes |
| **Account domain** | the account as a business entity: ownership, GDPR deletion cascade | business rules change |
| **HTTP plumbing** | route registration, request/response shapes | the API surface changes |

### `sources/` bundles four concerns

| Concern | Pieces |
|---|---|
| **Plugin framework** | `SourceClient`, `SourceRecipes`, `SourceDescription`, the `Sources` registry |
| **Per-account connections** | `AccountSource` CRUD, connect/disconnect/OAuth lifecycle, ownership middleware |
| **Provider adapters** | Drive client, local client, encrypted token store — external-system specifics |
| **Orchestration** | `SyncService`, which spans sources *and* recipes |

## 2. Guiding principles

1. **Package by what changes together, not by what touches.** Keycloak
   (swappable external system, stable) and the account domain (business
   rules) evolve independently — that mismatch is the smell.
2. **Ports & adapters for anything external.** Define an `IdentityProvider`
   port (LoginURL, HandleCallback, UserInfo, RevokeToken); Keycloak becomes
   one adapter. Tests then need no Keycloak, and a second IdP is a new
   adapter, not a refactor.
3. **Consumer-defined interfaces** (Go proverb: *accept interfaces, return
   structs; define interfaces where they are used*). This repo already
   applies the pattern at feature boundaries — `account.RecipeDeleter` and
   `account.SourceDeleter` are defined by the consumer and implemented by
   `sources`/`recipes`. The same inversion should carry the identity
   boundary.
4. **Shrink the shared kernel over time.** `models/` exists because Go
   forbids import cycles. Long-term, each type should live with its owning
   feature (`AccountSource` with source connections, …); only true
   cross-cutting value objects (`AccID`, `RecipeID`) stay global.
5. **Naming:** packages are domain nouns (`account`, `recipe`, `source`);
   technology names live in subpackages (`identity/keycloak/`, never
   `keycloak/`).

## 3. Future target shape (if/when)

```
internal/
├── identity/                 # "who are you" — authN only
│   ├── provider.go           #   IdentityProvider port
│   ├── keycloak/             #   Keycloak adapter (OIDC, tokens)
│   └── state/                #   OAuth state registry (from server/auth)
├── account/                  # "your account" — domain + use cases
│   ├── service.go            #   deletion cascade (calls SourceDeleter etc.)
│   ├── mongo/                #   repository adapter
│   └── http/                 #   thin handlers
├── recipes/                  # same pattern (unchanged in practice)
├── sources/                  # plugin framework + provider adapters only
│   ├── source.go             #   SourceClient/SourceRecipes/registry
│   ├── drive/  local/  tokenstore/
├── sourceconnections/        # per-account connection lifecycle
│                             #   (or sources/connections/ as a subpackage)
└── sync/                     # orchestration: sources → recipes DB
```

## 4. Migration sketch (ordered, each step independent)

Every step keeps the repo buildable and green; tests move *with* the code
they cover; no big-bang rewrites.

1. **Extract `identity/`** — move `server/auth` and the Keycloak-specific
   parts of `account/` behind an `IdentityProvider` port. Biggest coupling
   win: enables an IdP swap and Keycloak-free account tests.
2. **Decompose `sources/`** — split the plugin framework + adapters from
   per-account connections and sync orchestration (it is already ~4k lines,
   the closest package to a split trigger).
3. **Shrink the `models/` kernel** — move feature-owned types into their
   packages last; it touches the most imports, so do it when convenient.

## 5. Split triggers (when to actually do it)

Split a package when **any** of these holds:

1. Two halves change for different reasons (SRP at package level)
2. You need heavy mocking of one half to test the other
3. You want to swap an external dependency (e.g. Keycloak → something else)
4. The package passes roughly 2–3k lines, or needs two adjectives to describe

## 6. When *not* to split

1. The split would force artificial interfaces just to satisfy the boundary
2. One ordinary use case would require importing five packages
3. The project stays small — **package sprawl is a real cost** (more
   indirection, harder navigation)

## 7. Current assessment

The current feature-first structure is **right for the scale**: feature
packages map 1:1 onto future bounded contexts (a good foundation if the
services are ever extracted), and the dependency-inversion pattern is
already established at the `account` ↔ `recipes`/`sources` boundaries. The
recommended stance: **keep the current layout, apply the inversion pattern
to new boundaries as they are introduced, and revisit §5 triggers when
`sources/` or the identity coupling starts to hurt.**

## References

- `AGENTS.md` — package conventions and the recipe interface scoping rules
- `design/FEATURE_ACCOUNT_SOURCES.md`, `design/FEATURE_ACCOUNT_DELETION.md` — feature designs that shaped the current boundaries
- PR #83 (`feature/local-source-folders`) — the review conversation this document records
- Go proverb: "The bigger the interface, the weaker the abstraction"; Rob Pike on consumer-defined interfaces
