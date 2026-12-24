# Architecture Overview: Recipes Manager

## 📋 Table of Contents

1. [System Overview](#system-overview)
2. [High-Level Architecture](#high-level-architecture)
3. [Component Architecture](#component-architecture)
4. [Core Data Model](#core-data-model)
5. [API Design](#api-design)
6. [Security Principles](#security-principles)
7. [Deployment Architecture](#deployment-architecture)
8. [Feature-Specific Designs](#feature-specific-designs)

---

## 🏗️ System Overview

Recipes Manager is a backend service for managing recipes with support for:
- Multi-user recipe management
- Recipe ownership and access control
- External source integration (Google Drive only)
- Account-specific source configurations

### Core Principles

1. **Separation of Concerns**: Clear separation between recipes, sources, accounts, and authentication
2. **Extensibility**: Plugin-like architecture for adding new capabilities
3. **Security by Design**: OAuth security, token encryption, IDOR protection
4. **Account-Specific Sources**: Per-account source connections with minimal scopes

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
│                                                                                │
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
│  │  │ Recipe DB   │  │ Account DB  │  │ Account Source Repository   │  │ │
│  │  │ (MongoDB)   │  │ (MongoDB)   │  │ (MongoDB)                    │  │ │
│  │  └─────────────┘  └─────────────┘  └─────────────────────────────┘  │ │
│  └─────────────────────────────────────────────────────────────────────┘ │
│                                    │                                      │
│                                    ▼                                      │
│  ┌─────────────────────────────────────────────────────────────────────┐ │
│  │                      External Services                               │ │
│  │  - MongoDB                                                          │ │
│  │  - Keycloak (OAuth2/OIDC)                                           │ │
│  │  - Google Drive API (OAuth2)                                        │ │
│  └─────────────────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────────────────┘
```

---

## 🧩 Component Architecture

The service is organized into three layers:

### Layer 1: HTTP Server Layer

- **Router**: Central routing using Gin framework with versioned API endpoints (`/api/v1/*`)
- **Middleware**: OAuth validation, CORS, request size limiting, and authentication exemptions for public GET endpoints
- **API Handlers**: RESTful endpoints for recipes, account sources, and authentication

### Layer 2: Service Layer

- **Recipe Service**: Recipe CRUD, search, filtering, and ownership enforcement
- **Account Service**: Account management, authentication callbacks, OAuth token handling
- **Source Service**: Account-specific source connections, OAuth flows, source synchronization

### Layer 3: Repository Layer

- **RecipeDB**: MongoDB-based recipe storage with ownership-based filtering
- **AccountRepository**: Account persistence and lookup
- **AccountSourceRepository**: Per-user source mappings with encrypted credentials

---

## 🗃️ Core Data Model

### Core Entities

| Entity | Purpose | Key Fields |
|--------|---------|------------|
| Account | User identity and authentication | ID, Name, OIDC Issuer/Subject |
| Recipe | Recipe data | ID, Name, Ingredients, Description, Owner |
| AccountSource | Per-user external source connection | ID, AccountID, SourceID, Type, Config (encrypted) |
| SourceType | External source type | google-drive, local |

### Database Schema (MongoDB)

- **recipes**: Stores recipe data with owner reference
- **accounts**: Stores user accounts with OIDC identity
- **account_sources**: Stores per-user source connections with encrypted OAuth tokens

---

## 🔌 API Design

### RESTful Principles

- **Resource-oriented**: `/api/v1/recipes`, `/api/v1/accounts/me/sources`
- **HTTP Methods**: GET (read), POST (create), PUT (update), DELETE (delete)
- **Versioning**: All endpoints under `/api/v1/`
- **JSON**: Request/response format
- **Stateless**: Authentication via Keycloak tokens

### Endpoint Organization

| Area | Endpoints | Description |
|------|-----------|-------------|
| Recipes | `/api/v1/recipes*` | Authenticated access only, owner verification |
| Account Sources | `/api/v1/accounts/me/sources*` | Per-user source management, OAuth flows |
| Authentication | `/api/v1/auth/*` | Keycloak OAuth integration (unauthenticated access allowed) |
| Infrastructure | `/version`, `/health`, `/swagger` | Service metadata and documentation |

**Recipes list vs. detail shapes (decision, do not "fix"):** `GET /api/v1/recipes` (search/list)
returns only recipe IDs (`RecipeList`) to keep list payloads small, while `GET /api/v1/recipes/me`,
`GET /api/v1/recipes/{id}` and `GET /api/v1/recipes-random` return full recipe objects.
This asymmetry is intentional — list endpoints stay light, detail endpoints carry the full model.

### Access Control

- All recipe endpoints require authentication
- Users can only access their own recipes
- Only OAuth login endpoints are accessible without authentication

---

## 🔒 Security Principles

### Authentication & Authorization

- **OAuth2/OIDC**: Keycloak integration for authentication
- **Token-based**: Stateless authentication using JWT tokens
- **Account context**: Account ID derived from token, never from client input
- **IDOR Protection**: All operations verify ownership before proceeding, and visibility for recippies

### Data Protection

- **Token Encryption**: OAuth tokens encrypted at rest using AES-256-GCM
- **Scope Minimization**: Google Drive uses `drive.file` scope (app-created files only)
- **Secure Storage**: Sensitive data never logged, encrypted in database

### Security Mechanisms

- OAuth state management with TTL and single-use
- Open redirect prevention via URL validation
- Request size limiting to prevent DoS attacks
- Trusted proxy configuration for IP-based features

---

## ☁️ Deployment Architecture

### Standalone Deployment

The service runs in a Docker container with MongoDB and Keycloak as external dependencies.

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

### Kubernetes Deployment

Helm chart available in `recipes-manager-deployment/` with:
- Ingress configuration
- Service load balancing
- StatefulSets for MongoDB and Keycloak
- Deployment for recipes-manager pods

### Configuration

- **File-based**: `/etc/recipes-manager/recipes-manager-config.yml`, `~/.recipes-manager/recipes-manager-config.yml`, or `./recipes-manager-config.yml`
- **Environment Variables**: Prefix with `RECIPES_MANAGER_`, dots replaced with underscores
- **Example**: `RECIPES_MANAGER_RECIPEDB_HOST=mongodb://localhost:27017`

---

## 🎯 Feature-Specific Designs

For detailed design documentation, see the feature-specific documents:

| Feature | Document | Description |
|---------|----------|-------------|
| Recipe Ownership | [FEATURE_RECIPE_OWNERSHIP.md](FEATURE_RECIPE_OWNERSHIP.md) | Recipe ownership model, owner verification, access control |
| Account-Specific Sources | [FEATURE_ACCOUNT_SOURCES.md](FEATURE_ACCOUNT_SOURCES.md) | Per-user source connections, OAuth flows, synchronization |
| Access Control | [FEATURE_ACCESS_CONTROL.md](FEATURE_ACCESS_CONTROL.md) | Visibility model, public/private recipe access |
| Account Deletion | [FEATURE_ACCOUNT_DELETION.md](FEATURE_ACCOUNT_DELETION.md) | Account cleanup, cascade deletion, data removal |

---

## 📚 References

- [FEATURE_RECIPE_OWNERSHIP.md](FEATURE_RECIPE_OWNERSHIP.md) - Recipe ownership design
- [FEATURE_ACCOUNT_SOURCES.md](FEATURE_ACCOUNT_SOURCES.md) - Account-specific sources design
- [FEATURE_ACCESS_CONTROL.md](FEATURE_ACCESS_CONTROL.md) - Access control design
- [FEATURE_ACCOUNT_DELETION.md](FEATURE_ACCOUNT_DELETION.md) - Account deletion design
- [README.md](../README.md) - User documentation
- [Makefile](../Makefile) - Build and deployment targets

---

## 🏷️ Version History

| Version | Date | Changes |
|---------|------|---------|
| 1.0 | 2024-12-XX | Initial architecture document |
| 1.1 | 2024-12-XX | Added Account-Specific Sources feature |

---

*This architecture document provides a high-level overview. See feature-specific documents for implementation details.*
