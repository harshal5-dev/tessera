# Tessera — Version 1 System Design Document

> **Many spaces. One picture.**

| Field | Value |
| --- | --- |
| **Project** | Tessera (Multi-Tenant Workspace, Project & Task Management Platform) |
| **Version** | `1.0` — Foundation Release |
| **Status** | Draft / Approved for V1 Implementation |
| **Primary Stack** | React + JavaScript · Go (REST API) · PostgreSQL 16+ |
| **Multi-Tenancy Model** | Shared schema + denormalized `workspace_id` + Composite FKs + PostgreSQL Row-Level Security (RLS) |
| **Auth Model** | Short-lived JWT Access Token (in-memory) + HTTP-only rotated Refresh Token Cookie (token-family replay detection) |
| **Last Updated** | 2026-12-22 |

---

## Executive Summary

**Tessera** is an API-first, multi-tenant workspace, project, and task management platform designed for teams that need strict data isolation without operational complexity. Every workspace acts as an independent tenant boundary with its own members, invitations, roles, projects, tasks, comments, and audit history.

Version 1 prioritizes **architectural clarity, security-by-default multi-tenancy, and clean extensibility**:

1. **Defense-in-Depth Multi-Tenancy**: Every workspace-scoped query is enforced twice — first in the Go service/middleware layer (`RBACGuard`) and second inside PostgreSQL 16+ via **Row-Level Security (RLS)** running under a dedicated `NOBYPASSRLS` application role with transaction-local context (`set_config(..., true)`).
2. **Modular Monolith Backend**: A single static Go binary organized around clear domain boundaries (`auth`, `user`, `workspace`, `project`, `task`, `comment`, `activity`) keeps V1 fast to ship and easy to reason about while preserving clean seams for future extraction.
3. **Zero-Stale-Permission Auth**: Access tokens carry identity claims only (`sub`), never workspace roles or memberships. Role demotions and member removals take effect immediately on the very next API request.
4. **Future-Ready Foundations**: Immutable UUIDs in API paths, nullable password hashes for future OAuth2/OIDC, fractional indexing for O(1) Kanban reordering, and append-only structured `activity_logs` allow V2 capabilities (real-time SSE/WebSockets, attachments, webhooks, API tokens, search) to be added without breaking V1 contracts.

---

## Table of Contents

1. [Goals, V1 Scope](#1-goals-v1-scope)
2. [High-Level System Architecture](#2-high-level-system-architecture)

---

## 1. Goals, V1 Scope

### 1.1 Engineering Goals

- **Zero Cross-Tenant Leakage**: A bug in an application handler or a missing `WHERE workspace_id = $1` clause must not expose or mutate another tenant's rows.
- **Strong Consistency Where It Matters**: RBAC updates, last-owner protection, invitation acceptance, task numbering (`ENG-42`), and refresh-token rotation execute inside ACID PostgreSQL transactions.
- **Predictable Portfolio-Grade Design**: Every technology choice, schema constraint, and API convention reflects production engineering trade-offs rather than premature distributed-systems overhead.
- **API-First Contract**: The React SPA is just one consumer of `/api/v1`; future mobile apps, CLIs, and bots can integrate with the same REST API.

### 1.2 In-Scope for Version 1

| Domain | V1 Capabilities |
| --- | --- |
| **Authentication** | Email/password registration and login (Argon2id), 15-minute JWT access tokens stored in SPA memory, 14-day HTTP-only rotated refresh token cookies with token-family replay detection, single-device logout and logout-all. Schema stays OAuth-ready (`users.password_hash` nullable). |
| **Workspaces** | Users can create and belong to multiple isolated workspaces. Each workspace has an immutable UUID and a unique URL slug (`/:workspaceSlug`). |
| **Token-Based Invitations** | Owners and Admins invite users by email with a pre-assigned role (`admin`, `member`, or `guest`), 7-day expiring SHA-256-hashed invite tokens, revocation, re-invite, and atomic acceptance. |
| **RBAC & Project Visibility** | Four workspace roles (`owner`, `admin`, `member`, `guest`) combined with project-level visibility (`workspace` vs `private`) and `project_members` to scope guests and private projects. |
| **Projects** | Workspace-scoped projects with uppercase key prefix (e.g., `ENG`, `DESIGN`), atomic per-project sequence counter (`task_seq`) generating keys like `ENG-42`, active/archived lifecycle, and optional project lead. |
| **Tasks & Kanban Ordering** | Fixed V1 workflow statuses (`backlog`, `todo`, `in_progress`, `in_review`, `done`, `canceled`), priorities (`none`, `low`, `medium`, `high`, `urgent`), assignee, reporter, due date, Markdown description, soft archive, and O(1) drag-and-drop ordering via lexicographical fractional indexing (`position`). |
| **Task Comments** | Markdown comments on tasks, author editing, soft delete (`deleted_at`), and admin/owner moderation. |
| **Audit & Activity Log** | Append-only `activity_logs` recording workspace governance events (`member.invited`, `member.role_changed`, `project.created`) and task lifecycle changes (`task.status_changed`, `task.assignee_changed`, `task.commented`) with structured `JSONB` metadata. |

---

## 2. High-Level System Architecture

![Tessera High-Level System Architecture](assets/architecture.excalidraw.svg)

### 2.1 Why a Go Modular Monolith for V1?

| Consideration | Modular Monolith (Chosen) | Microservices |
| --- | --- | --- |
| Cross-domain transactions | Native PostgreSQL ACID (e.g., accept invite + insert member + write `activity_logs`) | Requires sagas, outbox, eventual consistency |
| Tenant RLS enforcement | Single `WithTenantTx` abstraction enforces isolation uniformly | Must duplicate authz/tenant propagation across services |
| Deployment & debugging | Single binary, single trace/request ID, Docker Compose in seconds | High orchestration overhead for V1 portfolio scale |
| Future evolution | Internal package boundaries map cleanly to future services if needed | Premature boundary mistakes are expensive to undo |

### 2.2 HTTP Middleware Pipeline

Every incoming request flows through an ordered, deterministic middleware chain:

1. **Recoverer**: Catches unexpected panics, logs stack trace with `request_id`, and returns a safe `500` JSON envelope without leaking internals.
2. **RequestID**: Accepts valid inbound `X-Request-Id` or generates a UUIDv4/ULID; propagates via `context.Context` and response header.
3. **StructuredLogger**: Emits one structured JSON access log (`log/slog`) on completion with `method`, `path`, `status`, `duration_ms`, `request_id`, `user_id`, and `workspace_id`.
4. **SecurityHeaders & CORS**: Sets strict security headers (`X-Content-Type-Options: nosniff`, `Referrer-Policy`, `Strict-Transport-Security` in prod) and enforces an explicit origin allowlist with `Access-Control-Allow-Credentials: true` and `X-CSRF-Token` in allowed headers for cookie-based auth.
5. **RateLimiter**: Token-bucket rate limits keyed by IP (strict on `/api/v1/auth/*`) and authenticated `user_id` (generous on general `/api/v1/*`).
6. **CSRFGuard**: On mutating methods (`POST`, `PUT`, `PATCH`, `DELETE`), verifies `Origin` matches the configured frontend allowlist and enforces `Content-Type: application/json` (protecting pre-session routes such as `/auth/login` and `/auth/register`). On authenticated routes plus `/api/v1/auth/refresh` and `/api/v1/auth/logout`, also verifies `Cookie[csrf_token]` equals `Header[X-CSRF-Token]` using `crypto/subtle.ConstantTimeCompare`.
7. **JWTAuthenticator** *(protected routes)*: Cookie-only — reads `access_token` from the `HttpOnly` cookie, strictly pins valid algorithm to `EdDSA` (`Ed25519`), verifies the signature using the `Ed25519` public key selected by `kid`, checks `iss` and `exp`, and extracts `user_id` into request context.
8. **WorkspaceContext & RBACGuard** *(workspace-scoped routes)*: Parses `{workspaceId}` UUID from the path, queries `workspace_members` in PostgreSQL to confirm active membership and resolve the live `role`, rejects non-members with `404` (anti-enumeration), and attaches `TenantScope{WorkspaceID, UserID, Role}` to the request context.

### 2.3 Internal Domain Modules

- `auth` — registration, login, Argon2id hashing, JWT issuance/verification, refresh token rotation & replay revocation, logout.
- `user` — authenticated profile read/update, password change.
- `workspace` — workspace CRUD, slug lookup, member directory, role updates, last-owner guard, invite creation/preview/revocation/acceptance.
- `project` — project CRUD, archive/restore, visibility enforcement, `project_members` scoping.
- `task` — task CRUD, atomic sequence numbering (`ENG-42`), status transitions, fractional-index board reordering, cross-project "My Tasks" queries.
- `comment` — task comment CRUD, soft delete, moderation.
- `activity` — internal append-only event recorder and cursor-paginated read queries for workspace and task timelines.

---
