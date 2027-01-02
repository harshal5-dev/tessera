# Tessera — Version 1 System Design Document

> **Isolated spaces. Unified work.**

| Field | Value |
| --- | --- |
| **Project** | Tessera (Multi-Tenant Workspace, Project & Task Management Platform) |
| **Version** | `1.0` — Foundation Release |
| **Status** | V1 implementation plan · revised after design review |
| **Primary Stack** | React + JavaScript · Go 1.27+ (REST API) · PostgreSQL 19 · Redis 8 (AOF) · Docker Compose |
| **Multi-Tenancy Model** | Shared schema + denormalized `workspace_id` + Composite FKs + PostgreSQL Row-Level Security (RLS) |
| **Auth Model** | Cookie-only Dual `HttpOnly` Cookies: 15m `EdDSA` (`Ed25519`) Access JWT + 14d Redis-backed rotated Refresh Token + Double-Submit CSRF |
| **Last Updated** | 2027-01-02 |

---

## Table of Contents

1. [Goals, V1 Scope](#1-goals-v1-scope)
2. [High-Level System Architecture](#2-high-level-system-architecture)
3. [Multi-Tenancy & PostgreSQL Row-Level Security (RLS) Deep Dive](#3-multi-tenancy--postgresql-row-level-security-rls-deep-dive)
4. [Authentication & Session Lifecycle](#4-authentication--session-lifecycle)
5. [Authorization & RBAC Model](#5-authorization--rbac-model)
6. [Relational Data Model & PostgreSQL Schema](#6-relational-data-model--postgresql-schema)
7. [Core Domain Workflows & Algorithms](#7-core-domain-workflows--algorithms)
8. [REST API Design (`/api/v1`)](#8-rest-api-design-apiv1)
9. [Frontend Architecture (React + JavaScript SPA)](#9-frontend-architecture-react--javascript-spa)
10. [Planned Repository Layout, Local Dev & Operational Architecture](#10-planned-repository-layout-local-dev--operational-architecture)
11. [Architecture Decision Records (ADRs) Summary](#11-architecture-decision-records-adrs-summary)

---

## 1. Goals, V1 Scope

**How to use this document.** This is the intended V1 contract. The repository builds it incrementally. Keep one Go deployment, one PostgreSQL database and Redis for the specified session and rate-limit operations. Leave service extraction, real-time push and attachments for later.

| Milestone | Decision to implement | Evidence before moving on |
| --- | --- | --- |
| Lessons 03 to 06 | Bounded HTTP lifecycle, PostgreSQL 19, migrations, scoped transactions and registration | A request carries a UUIDv4. Registration scopes the transaction and inserts the user with the same newly generated UUIDv7. |
| Lessons 07 to 10 | Identity, sessions, browser contract, Redis and tenant isolation | Parallel requests share one renewal. A dependency outage is distinguishable from a signed-out user. Reusing a pooled connection across workspaces preserves isolation. |
| Lessons 11 to 16 | Membership, invites, projects, board, comments and activity | A cold link resolves to the right project. Concurrent edits have a defined outcome. |
| Lessons 17 to 20 | React integration, verification and deployment | One browser journey covers an invitation, a move, a reload and a workspace switch. |

**V1 boundary.** The API catalog has 47 business operations under `/api/v1` and two root-level operational probes. The React client consumes these contracts. Do not create a second API surface for the board.

### 1.1 Engineering Goals

- **Zero Cross-Tenant Leakage**: A bug in an application handler or a missing `WHERE workspace_id = $1` clause must not expose or mutate another tenant's rows.
- **Strong Consistency Where It Matters**: RBAC updates, last-owner protection, invitation acceptance, and task numbering (`ENG-42`) execute inside ACID PostgreSQL transactions, while refresh-token rotation and rate limiting execute atomically via Redis Lua scripts.
- **Predictable Portfolio-Grade Design**: Every technology choice, schema constraint, and API convention reflects production engineering trade-offs rather than premature distributed-systems overhead.
- **API-First Contract**: The React SPA is just one consumer of `/api/v1`; future mobile apps, CLIs, and bots can integrate with the same REST API.

### 1.2 In-Scope for Version 1

| Domain | V1 Capabilities |
| --- | --- |
| **Authentication** | Email/password registration and login (Argon2id), cookie-only dual `HttpOnly` cookies (15-minute `EdDSA` / `Ed25519` JWT `access_token` + 14-day path-scoped rotated `refresh_token` stored in Redis 8 with AOF persistence, automatic TTL expiry, bounded replay state with a short retry-grace window, and token-family replay detection), Redis-backed API rate limiting, layered CSRF protection (`SameSite=Lax` + `Origin` check + Double-Submit `X-CSRF-Token`), single-device logout and logout-all. Schema stays OAuth-ready (`users.password_hash` nullable). |
| **Workspaces** | Users can create and belong to multiple isolated workspaces. Each workspace has an immutable UUID and a unique URL slug (`/:workspaceSlug`). |
| **Token-Based Invitations** | Owners and Admins invite users by email with a pre-assigned role (`admin`, `member`, or `guest`), 7-day expiring SHA-256-hashed invite tokens, revocation, re-invite, and atomic acceptance. |
| **RBAC & Project Visibility** | Four workspace roles (`owner`, `admin`, `member`, `guest`) combined with project-level visibility (`workspace` vs `private`) and `project_members` to scope guests and private projects. |
| **Projects** | Workspace-scoped projects with immutable uppercase key prefix (e.g., `ENG`, `DESIGN`), atomic per-project sequence counter (`task_seq`) generating keys like `ENG-42`, status lifecycle (`active`, `paused`, `completed`, `archived`), and optional project lead. |
| **Tasks & Kanban Ordering** | Fixed V1 workflow statuses (`backlog`, `todo`, `in_progress`, `in_review`, `done`, `canceled`), priorities (`none`, `low`, `medium`, `high`, `urgent`), assignee, reporter, due date, Markdown description, soft archive, and usually single-row moves via lexicographical fractional indexing (`position`). |
| **Task Comments** | Markdown comments on tasks, author editing, soft delete (`deleted_at`), and admin/owner moderation. |
| **Audit & Activity Log** | Append-only `activity_logs` recording workspace governance events (`invite.created`, `invite.revoked`, `member.joined`, `member.role_changed`, `project.created`) and task lifecycle changes (`task.status_changed`, `task.assignee_changed`, `task.commented`, `comment.deleted`) with structured `JSONB` metadata. Runtime role has no `UPDATE`/`DELETE` privilege on this table; task/project deletions preserve audit rows via `ON DELETE SET NULL`. |

---

## 2. High-Level System Architecture

![Tessera High-Level System Architecture](assets/architecture.excalidraw.svg)

The diagram follows the main request to PostgreSQL. The Go API also calls Redis 8 for session state and rate limits. Mailpit receives local invitation emails only after a successful commit.

### 2.1 Why a Go Modular Monolith for V1?

| Consideration | Modular Monolith (Chosen) | Microservices |
| --- | --- | --- |
| Cross-domain transactions | Native PostgreSQL ACID (e.g., accept invite + insert member + write `activity_logs`) | Requires sagas, outbox, eventual consistency |
| Tenant RLS enforcement | Single `WithTenantTx` abstraction enforces isolation uniformly | Must duplicate authz/tenant propagation across services |
| Deployment & debugging | Single binary, single trace/request ID, Docker Compose in seconds | High orchestration overhead for V1 portfolio scale |
| Future evolution | Internal package boundaries map cleanly to future services if needed | Premature boundary mistakes are expensive to undo |

### 2.2 HTTP Middleware Pipeline

Every incoming request flows through an ordered, deterministic middleware chain:

Route `GET /healthz` and `GET /readyz` outside the authenticated and Redis-limited API group. Keep request IDs, recovery and logging on both. A liveness request must be able to complete during a dependency outage.

1. **Recoverer**: Catches unexpected panics, logs stack trace with `request_id`, and returns a safe `500` JSON envelope without leaking internals.
2. **RequestID** accepts exactly one `X-Request-Id` value in canonical lowercase UUIDv4 form (36 characters, RFC 9562 variant). For absent, repeated, malformed or wrong-version input, generate `uuid.NewV4().String()` using Go's standard library. Carry the chosen value in `context.Context`, the response header, access logs and any error envelope. Use it only for correlation.
3. **StructuredLogger**: Emits one structured JSON access log (`log/slog`) on completion with `method`, `route` (matched route template), `status`, `duration_ms`, `request_id`, `user_id`, and `workspace_id` (identity values are read from request-scoped state populated by the inner auth/RBAC middleware). Raw paths are logged only when safe; token-bearing routes (`/invites/:token`, `/invites/:token/accept`) log the redacted route template only. Access logs are written after the inner middleware chain returns so auth-derived IDs are available.
4. **SecurityHeaders & CORS**: Sets strict security headers (`X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Content-Security-Policy` with `frame-ancestors 'none'`, `X-Frame-Options: DENY`, `Permissions-Policy`, and `Strict-Transport-Security` in prod) and enforces an explicit origin allowlist with `Access-Control-Allow-Credentials: true` and `X-CSRF-Token` in allowed headers for cookie-based auth.
5. **IP RateLimiter**: Redis-backed atomic Lua token-bucket limiter keyed by trusted client IP (`rl:ip:<ip>`, strict on `/api/v1/auth/*` and `/invites/*`). Extracts client IP from a trusted-proxy allowlist (e.g., `X-Forwarded-For` only from known proxies), never blindly from untrusted headers. Redis unavailability fails closed with `503` on these security-critical routes.
6. **CSRFGuard**: On mutating methods (`POST`, `PUT`, `PATCH`, `DELETE`), verifies `Origin` matches the configured frontend allowlist, and when a request body is present enforces a JSON media type (`application/json` or `application/*+json`, parsed with `mime.ParseMediaType` to allow `; charset=utf-8`). Bodyless mutations remain protected by `Origin` + CSRF-token checks. On authenticated routes plus `/api/v1/auth/refresh`, `/api/v1/auth/logout`, and `/api/v1/auth/password`, also verifies `Cookie[csrf_token]` equals `Header[X-CSRF-Token]` using `crypto/subtle.ConstantTimeCompare`.
7. **JWTAuthenticator** *(protected routes)*: Cookie-only — reads `access_token` from the `HttpOnly` cookie, strictly pins valid algorithm to `EdDSA` (`Ed25519`), verifies the signature using the `Ed25519` public key selected by `kid`, checks `iss` and `exp`, and extracts `user_id` into request context.
8. **User RateLimiter** *(authenticated routes)*: Redis-backed atomic Lua limiter keyed by authenticated `user_id` (`rl:user:<user_id>`, generous sustained bucket for general `/api/v1/*`). Runs after JWT verification so the key is trustworthy; public/auth routes remain covered by the IP limiter in step 5. Redis unavailability fails closed with `503` for rate-limited API traffic.
9. **WorkspaceContext & RBACGuard** *(workspace-scoped routes)*: Parse the workspace UUID and verified user ID. The service opens one scoped transaction, resolves membership and authorizes the action before loading domain data. Return `404` for non-members. Pass the transaction and live role to the repository, with no second connection or separate preflight authorization query. Workspace creation and invitation acceptance have distinct entry points below.

### 2.3 Internal Domain Modules

- `auth` — registration, login, Argon2id hashing, JWT issuance/verification, refresh token rotation & replay revocation, logout.
- `user` — authenticated profile read/update (password changes handled by the `auth` module at `/api/v1/auth/password`).
- `workspace` — workspace CRUD, slug lookup, member directory, role updates, last-owner guard, invite creation/preview/revocation/acceptance.
- `project` — project CRUD, archive/restore, visibility enforcement, `project_members` scoping.
- `task` — task CRUD, atomic sequence numbering (`ENG-42`), status transitions, fractional-index board reordering, cross-project "My Tasks" queries.
- `comment` — task comment CRUD, soft delete, moderation.
- `activity` — internal append-only event recorder and cursor-paginated read queries for workspace and task timelines.

---

## 3. Multi-Tenancy & PostgreSQL Row-Level Security (RLS) Deep Dive

Multi-tenancy is Tessera's defining architectural pillar. Rather than relying solely on developers remembering `WHERE workspace_id = $1` in every SQL query, Tessera enforces **two independent isolation layers**: application RBAC and database-level PostgreSQL RLS.

### 3.1 Strategy Comparison

| Strategy | Data Isolation | Migration Effort (1k Tenants) | Connection Pooling | V1 Fit |
| --- | --- | --- | --- | --- |
| Shared tables, app filtering only | Low (single missed `WHERE` leaks data) | Very low | Optimal | Insufficient |
| **Shared tables + `workspace_id` + RLS (Chosen)** | **High (DB-enforced defense in depth)** | **Very low (one schema)** | **Optimal (with `set_config` local)** | **Best balance** |
| Schema-per-workspace | High | High (1,000x DDL migrations) | Poor (`search_path` bloat, catalog pressure) | Over-engineered |
| Database-per-workspace | Maximum | Very high | Very poor | Enterprise compliance tier only |

### 3.2 Database Role Separation & `FORCE ROW LEVEL SECURITY`

A common PostgreSQL pitfall is running the API server as the table owner or a superuser. **Table owners skip RLS policies unless `FORCE ROW LEVEL SECURITY` is enabled, and roles with `BYPASSRLS` bypass RLS regardless.**

Tessera separates database privileges into two roles:

| Role | Privileges | Purpose |
| --- | --- | --- |
| `tessera_migrator` | Schema owner, DDL privileges (`CREATE`/`ALTER`/`DROP`), **`BYPASSRLS`** | Executed exclusively by deployment/migration tooling and owns the narrow `SECURITY DEFINER` helper functions. Never used by the runtime API pool. |
| `tessera_app` | `NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS`; DML only (`SELECT`/`INSERT`/`UPDATE`/`DELETE`), with `UPDATE`/`DELETE` revoked on append-only `activity_logs` | Runtime role used by the Go API `pgxpool`. Subject to every RLS policy. |

Because `FORCE ROW LEVEL SECURITY` also applies RLS to table owners, **ownership alone does not bypass RLS**. Only a role with explicit `BYPASSRLS` (or a superuser) bypasses it; therefore `tessera_migrator` carries `BYPASSRLS` for migrations and `SECURITY DEFINER` helper ownership (or a dedicated `NOLOGIN BYPASSRLS` definer role can own the helpers). The runtime `tessera_app` role never has `BYPASSRLS`.

As an extra belt-and-suspenders guard, every tenant-scoped table enables **both**:

```sql
ALTER TABLE tasks ENABLE ROW LEVEL SECURITY;
ALTER TABLE tasks FORCE ROW LEVEL SECURITY;
```

### 3.3 Connection Pooling Safety (`set_config(..., true)`)

When using a shared connection pool (`pgxpool`), calling session-level `SET app.current_workspace_id = '...'` is dangerous: if a request forgets to reset it or errors out, the next unrelated request reusing that physical connection inherits the previous tenant's context.

Tessera enforces strict **transaction-local scoping**:

1. For existing members, run workspace-scoped work in `WithTenantTx(ctx, workspaceID, userID, fn)`. The service owns the transaction. Repository methods receive the transaction explicitly. Defer rollback immediately after beginning the transaction and return any commit error.
2. Immediately after `BEGIN`, the helper executes:

   ```sql
   SELECT
     set_config('app.current_workspace_id', $1, true),
     set_config('app.current_user_id',    $2, true);
   ```

3. The third argument (`is_local => true`, equivalent to `SET LOCAL`) binds both settings exclusively to the active transaction. Commit or rollback restores the previous settings. Never set a session-wide tenant default.
4. Inside the same transaction, read the caller’s membership, then check visibility and action permissions. For a write, coordinate membership changes with the lock order in the RBAC section. Write the domain change and its activity row together. Commit before responding or sending email.

For user-only authenticated operations that span workspaces (such as listing the user's own workspace switcher), `WithUserTx(ctx, userID, fn)` sets `app.current_user_id` and explicitly sets `app.current_workspace_id` to `''` (empty string). Policies parse the setting with `(SELECT NULLIF(current_setting('app.current_workspace_id', true), '')::uuid)` — so an unset context evaluates safely to `NULL` and **fails closed** (returns zero rows rather than raising a cast error or leaking rows), and the scalar subquery gives the planner an opportunity to evaluate a stable input once.

**Workspace creation.** Generate a UUIDv7 in Go before opening the dedicated creation transaction. Set both local IDs, insert the workspace with the explicit UUID and insert the caller's owner membership. Avoid a `RETURNING` read before membership exists. The workspace policy checks `created_by = app.current_user_id` and the membership policy checks `workspace_id = app.current_workspace_id`.

**Registration in Lesson 06.** The service calls `userID := uuid.NewV7()` once before opening the transaction. The Store uses that ID for both the `WithUserTx` scope and the explicit `users.id` insert. This satisfies the self-scoped INSERT policy. Return that ID after commit. Never use the incoming request ID as a user ID. Login uses the narrow `auth_lookup_user_by_email` definer helper.

### 3.4 Table RLS Classification & Edge Cases

| Table Class | Tables | Policy Strategy |
| --- | --- | --- |
| **Identity / Workspace Metadata (RLS Enabled)** | `users`, `workspaces` | `users`: runtime may `SELECT`/`INSERT`/`UPDATE`/`DELETE` only rows with `id = app.current_user_id` (registration pre-generates the user UUID and enters `WithUserTx`); login uses the narrow `SECURITY DEFINER` helper `auth_lookup_user_by_email(lower_email)` returning auth fields only. Cross-user display fields (`id`, `full_name`, `avatar_url`) needed for member directories, assignees/reporters, comment authors, and activity actors come from a narrow read-only `SECURITY DEFINER` view/function (`workspace_member_profiles`) that checks shared workspace membership using `app.current_user_id` and never exposes `email` or `password_hash`; guest “own project peers” filtering remains app-layer. `workspaces`: `SELECT` requires membership via `EXISTS` over `workspace_members` for `app.current_user_id`; `INSERT` requires `created_by = app.current_user_id`; `UPDATE` requires owner/admin membership; `DELETE` requires owner membership. Workspace slug resolution therefore cannot expose non-member workspace metadata even if an application query forgets the membership join. |
| **Dual-Access Membership** | `workspace_members` | `SELECT`: allowed if `workspace_id = (SELECT NULLIF(current_setting('app.current_workspace_id', true), '')::uuid) OR user_id = (SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid)` so users can list their own memberships for the workspace switcher without reading other members of unselected workspaces. `INSERT`/`UPDATE`/`DELETE`: strictly require `workspace_id = (SELECT NULLIF(current_setting('app.current_workspace_id', true), '')::uuid)`. Guest member-directory filtering (“own project peers”) remains application-layer because RLS is tenant/identity scoping, not role scoping. |
| **Strict Tenant-Scoped** | `workspace_invites`, `projects`, `project_members`, `tasks`, `task_comments` | Both `USING` (reads/updates/deletes) and `WITH CHECK` (inserts/updates) require `workspace_id = (SELECT NULLIF(current_setting('app.current_workspace_id', true), '')::uuid)` (verify the plan with representative data). |
| **Append-Only Tenant Audit** | `activity_logs` | Strict tenant `SELECT` and `INSERT` policies only; no `UPDATE`/`DELETE` policies and no `UPDATE`/`DELETE` table privileges for `tessera_app`. Task/project deletions use column-targeted `ON DELETE SET NULL` so audit rows survive; only tenant/workspace deletion cascades audit removal. |

#### Solving the Invite Token Lookup Edge Case

When an invitee opens `/invites/:token`, they do not yet belong to the workspace and do not know its `workspace_id`, so strict RLS on `workspace_invites` would normally hide the row.

Rather than weakening `workspace_invites` RLS or granting `BYPASSRLS` to the app role, Tessera exposes a single, minimal **`SECURITY DEFINER`** SQL function owned by `tessera_migrator` (which has `BYPASSRLS`; a dedicated `NOLOGIN BYPASSRLS` owner role is also acceptable). Because `FORCE ROW LEVEL SECURITY` applies to table owners too, the definer owner **must** have explicit `BYPASSRLS` or the function would fail closed and return zero rows:

```sql
CREATE FUNCTION lookup_invite_by_token_hash(p_token_hash text)
RETURNS TABLE (
  id             uuid,
  workspace_id   uuid,
  workspace_name text,
  workspace_slug text,
  email          text,
  role           text,
  expires_at     timestamptz,
  accepted_at    timestamptz,
  revoked_at     timestamptz
)
LANGUAGE sql
SECURITY DEFINER
STABLE
SET search_path = pg_catalog, pg_temp
AS $$
  SELECT
    i.id, i.workspace_id, w.name, w.slug,
    i.email, i.role, i.expires_at, i.accepted_at, i.revoked_at
  FROM public.workspace_invites i
  JOIN public.workspaces w ON w.id = i.workspace_id
  WHERE i.token_hash = p_token_hash
  LIMIT 1;
$$;

REVOKE ALL ON FUNCTION lookup_invite_by_token_hash(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION lookup_invite_by_token_hash(text) TO tessera_app;
```

- It can return **at most one row** and requires knowledge of the exact SHA-256 hash of a 256-bit random token.
- Set a trusted search path and qualify table names. Provision the schema so only trusted owners can create objects there. Create the function and restrict execution in a single migration transaction.
- The function returns the full invite email for server-side validation only; the public `GET /invites/{token}` response masks it (e.g., `a***@example.com`) and never exposes raw tokens or workspace-scoped member data.
- Invitation acceptance uses a dedicated pre-membership transaction. Look up the hash, set both transaction-local IDs using the returned workspace and authenticated user, lock the invite, then recheck its hash, normalized email, expiry and state. Insert membership, mark the invitation accepted and append activity in one commit. Keep this path separate from ordinary member operations.
- Login uses the same pattern via a minimal `SECURITY DEFINER` helper `auth_lookup_user_by_email(p_email text)` (owned by the `BYPASSRLS` definer role, `EXECUTE` granted only to `tessera_app`) returning only the fields required for credential verification; this keeps `users` self-scoped under RLS.

---

## 4. Authentication & Session Lifecycle

### 4.1 Password Hashing

Passwords are hashed with **Argon2id** using unique cryptographically random salts stored in standard PHC string format inside `users.password_hash`:

- Memory: `64 MiB` (`65536 KiB`)
- Iterations (time cost): `3`
- Parallelism: `2` threads
- Salt length: `16 bytes`
- Key length: `32 bytes`

Password length is validated server-side: minimum `10` characters, maximum `128` characters and a `512`-byte UTF-8 cap (preventing oversized inputs from abusing auth endpoints). Emails are trimmed and normalized to lowercase before storage/lookup, matching the `lower(email)` unique index and case-insensitive invite matching. `users.password_hash` is nullable so V2 OAuth2/OIDC accounts can exist without fake password strings; password login for an account with `password_hash IS NULL` always fails with the generic `invalid_credentials` error after the same dummy Argon2id verification used for unknown emails, so no empty-password or timing bypass exists. Concurrent Argon2id verifications are bounded by a server-side semaphore/worker limit to prevent memory exhaustion at 64 MiB per hash, and auth rate limits are applied before hashing.

### 4.2 Cookie-Only Dual-Token & EdDSA (`Ed25519`) Strategy

Tessera V1 uses **cookie-only authentication** with asymmetric **`EdDSA` (`Ed25519`)** JWT signing (Go stdlib `crypto/ed25519`) and a `kid` header for zero-downtime key rotation:

- **Microservice-Ready Key Separation**: Only the auth issuer holds the `Ed25519` private key. If Tessera later splits services, downstream microservices verify `access_token` cookies using only the public key (or a `/.well-known/jwks.json` endpoint) without ever sharing a signing secret.
- **Compact Cookie Footprint**: `Ed25519` signatures are 64 bytes (`~250–300B` total JWT), keeping cookies small on every request — unlike bulky `RS256` tokens (`~550–650B`).
- **Algorithm Pinning**: JWT verification explicitly restricts allowed algorithms to `EdDSA` to prevent algorithm-confusion attacks.

| Cookie | Format & Attributes | Lifetime | Purpose & Security Rationale |
| --- | --- | --- | --- |
| **`access_token`** | `EdDSA` (`Ed25519`) signed JWT carrying **identity claims only** (`sub`, `iss`, `iat`, `exp`, `jti`). `HttpOnly; Secure; SameSite=Lax; Path=/api/v1; Max-Age=900`. | `15 minutes` | Invisible to JS (XSS-resistant), short blast radius if intercepted, compact for every `/api/v1` request. |
| **`refresh_token`** | 256-bit CSPRNG opaque string (base64url). `HttpOnly; Secure; SameSite=Lax; Path=/api/v1/auth; Max-Age=1209600`. Redis 8 stores the token digest and family metadata (AOF-enabled, automatic 14d TTL). | `14 days` (sliding rotation) | Path-scoped strictly to auth endpoints (including `/api/v1/auth/password`, so the current session family can be identified and preserved while revoking other sessions). Server-side Redis storage enables atomic family rotation, refresh revocation, auto-expiry, and replay detection. |
| **`csrf_token`** | 256-bit CSPRNG opaque string (base64url). `Secure; SameSite=Lax; Path=/; Max-Age=1209600` (readable by JS). | `14 days` (rotated with session) | Stateless Double-Submit CSRF defense. SPA reads this cookie and echoes it in the `X-CSRF-Token` header on mutating requests. |

The `access_token` cookie uses `Path=/api/v1` and the `refresh_token` uses `Path=/api/v1/auth`, so refresh credentials are only sent to auth endpoints; `csrf_token` uses `Path=/`. Password changes live at `/api/v1/auth/password` specifically so the refresh cookie accompanies the request and identifies the current family to preserve while revoking other sessions.

> **Why workspace roles are NOT embedded inside the JWT:**
> Embedding memberships or roles in a 15-minute stateless JWT means a demoted admin or removed member keeps elevated privileges until the token expires. Keeping JWTs identity-only and resolving `workspace_members` per request costs one indexed primary-key lookup and applies committed permission changes on the next authorization check.
>
> **Access-token revocation boundary:** Logout, logout-all, and password change revoke refresh-token families immediately, preventing renewal. Because access JWTs are stateless and short-lived, an already-issued access token can remain accepted until its 15-minute expiry unless a per-request session check is added; this is an accepted V1 trade-off and all cookie clearing/rotation behavior must reflect it.

### 4.3 Redis 8 Session Store, Silent Refresh Rotation & Replay Detection

Refresh-token sessions are stored in **Redis 8** with **AOF persistence enabled** (`appendonly yes`, `appendfsync everysec`) so active sessions survive container restarts while native Redis TTLs (`EX 1209600`, 14 days) eliminate expired-row cleanup jobs. Replay state is deliberately bounded so Redis memory stays constant per active family instead of growing with every rotation:

| Redis Key | Value & Type | TTL | Purpose |
| --- | --- | --- | --- |
| `rt:<token_hash>` | JSON `{ user_id, family_id, status: "active" \| "rotated", ip, ua, created_at }` | `14 days` for active; `REPLAY_WINDOW` (e.g., `24h`) for the single rotated predecessor | Stores hashed token state (`status` flips to `"rotated"` when consumed). At most one rotated predecessor per family is retained; rotating again deletes the older rotated key. |
| `rt_family:<family_id>` | JSON `{ active_hash, previous_hash, previous_rotated_at }` (string) | `14 days` (sliding, refreshed on each successful rotation) | O(1) pointer to the current live token plus its immediately previous rotated token for bounded replay detection. |
| `user_families:<user_id>` | Redis `SET` of active `family_id`s | `14 days` (refreshed on login **and every successful rotation**) | Enables `O(K)` `logout-all` and password-change revocation without `SCAN`; stale family IDs are pruned on logout/login or when observed. |

Two configurable windows govern rotation:

- **`GRACE_WINDOW`** (e.g., `30–60s`): a just-rotated predecessor presented again immediately is treated as a benign retry/race/lost-response recovery — the Lua script issues a fresh successor token and advances the family head instead of revoking the family. The SPA serializes renewals across tabs when Web Locks is available. A retry does not restart the original grace clock.
- **`REPLAY_WINDOW`** (e.g., `24h`): once outside the grace window, a rotated predecessor presented again is treated as theft/replay and revokes the entire family.

Every login starts a refresh token **family** identified by a unique `family_id`. Each call to `POST /api/v1/auth/refresh` runs an **atomic Redis Lua script**:

1. Looks up `rt:<old_hash>` and `rt_family:<family_id>` and confirms the token belongs to that family.
2. If `status == "active"` and matches `family.active_hash`: deletes any older `rt:<family.previous_hash>`, marks `rt:<old_hash>` as `"rotated"` with `EX REPLAY_WINDOW`, writes `rt:<new_hash>` (`status: "active"`, `EX 14d`), updates `rt_family:<family_id>` to `{active_hash:new_hash, previous_hash:old_hash, previous_rotated_at:now}` with a refreshed 14-day TTL, and refreshes `user_families:<user_id>` TTL.
3. If `status == "rotated"` and matches `family.previous_hash`:
   - **Within `GRACE_WINDOW`**: benign retry — invalidate the unused interim head, write a fresh successor token as active, keep the presented token as `previous_hash`, advance `rt_family` head, refresh TTLs, and return new cookies without revoking the family.
   - **Outside `GRACE_WINDOW` but within `REPLAY_WINDOW`**: theft/replay — **delete `rt_family:<family_id>`**, delete active/previous `rt:<hash>` keys, remove `family_id` from `user_families:<user_id>`, return `401`, and clear all auth cookies.
4. Unknown, expired, or already-pruned tokens return `401` without attempting family revocation (there is no family to identify); the client must re-authenticate.

**Redis failure handling:** Refresh-token operations are fail-closed. If Redis is unavailable on `/auth/refresh`, `/auth/logout`, `/auth/password`, or `/auth/logout-all`, the API returns `503 Service Unavailable` with a generic error (do not clear cookies or silently bypass rotation/replay checks); `/readyz` reports not ready.

```mermaid
sequenceDiagram
    participant SPA as React SPA (Browser Cookies)
    participant API as Go Auth / API Server
    participant PG as PostgreSQL (users)
    participant Redis as Redis 8 (AOF Sessions)

    SPA->>API: POST /api/v1/auth/login (email, password)
    API->>PG: Fetch user & verify Argon2id hash
    API->>Redis: SET rt:T1 (active), SET rt_family:F1 {active_hash:T1}, SADD user_families:uid F1 (EX 14d)
    API-->>SPA: 200 OK { user } + Set-Cookie access_token (EdDSA, HttpOnly), refresh_token=T1 (HttpOnly), csrf_token

    SPA->>API: GET /api/v1/workspaces/:id/tasks (Cookie: access_token)
    API-->>SPA: 200 OK (valid Ed25519 JWT, live RBAC check passes)

    Note over SPA,API: 15 minutes pass — Access JWT cookie expires
    SPA->>API: GET /api/v1/workspaces/:id/tasks (expired or missing access_token cookie)
    API-->>SPA: 401 Unauthorized (access_required)

    SPA->>API: POST /api/v1/auth/refresh (single-flight + cross-tab lock, Cookie: refresh_token=T1, csrf_token + X-CSRF-Token)
    API->>Redis: Atomic Lua: verify T1 active & family head, mark T1 rotated (bounded TTL), store T2, advance rt_family:F1, refresh user_families TTL
    API-->>SPA: 200 OK + Set-Cookie new access_token, refresh_token=T2, csrf_token

    SPA->>API: Retry queued request (new Cookie: access_token)
    API-->>SPA: 200 OK

    Note over SPA,Redis: Theft / Replay Scenario (attacker presents old T1 outside grace window)
    SPA->>API: POST /api/v1/auth/refresh (Cookie: refresh_token=T1 — already rotated!)
    API->>Redis: Atomic Lua: rotated outside GRACE_WINDOW -> DEL rt_family:F1, delete family rt keys, SREM user_families:uid F1
    API-->>SPA: 401 Unauthorized + clear all auth cookies (forces re-login)
```

> **Lost-response / multi-tab recovery:** If the refresh response is lost in transit or two tabs race with the same `T1`, the second request arriving within `GRACE_WINDOW` receives a fresh successor token rather than revoking the session family. After grace, only the retained predecessor can identify its family. Older or expired records return 401 as specified above. The SPA re-reads the rotated `csrf_token` cookie before retrying queued mutations so retries carry the new header value.

### 4.4 XSS & CSRF Posture

- **XSS Mitigation**: Neither `access_token` nor `refresh_token` is readable by JavaScript (`HttpOnly`), and zero tokens are stored in `localStorage` or `sessionStorage`. Content Security Policy (CSP) restricts script sources and blocks framing (`frame-ancestors 'none'`), Markdown rendering sanitizes HTML output (e.g., disallowing raw `<script>` / `javascript:` URLs), and `Referrer-Policy: no-referrer` prevents token-bearing URLs (notably `/invites/:token`) from leaking through `Referer` headers.
- **CSRF Mitigation (Defense-in-Depth — 3 Layers)**:
  1. **Cookie Attributes**: All auth cookies enforce `SameSite=Lax` and `Secure` (blocking cross-site POST requests by default and restricting transmission to HTTPS). Only `csrf_token` omits `HttpOnly` so the SPA can echo it; it contains no authentication capability by itself.
  2. **Origin & Content-Type Enforcement**: All mutating requests (`POST`, `PUT`, `PATCH`, `DELETE`) verify the `Origin` header matches the configured frontend allowlist (rejecting missing or `null` origins for cookie-authenticated mutations). When a request has a body, the server requires a JSON media type (`application/json` or `application/*+json`, allowing `; charset=utf-8`); bodyless mutations (e.g., `DELETE`, `/auth/refresh`, `/auth/logout`) remain protected by `Origin` + CSRF-token checks. This protects pre-session routes like `/auth/login` and `/auth/register` against cross-site HTML `<form>` submission.
  3. **Stateless Double-Submit CSRF Token**: All authenticated mutations (plus `/api/v1/auth/refresh`, `/api/v1/auth/logout`, and `/api/v1/auth/password`) must echo the `csrf_token` cookie value in the `X-CSRF-Token` header; `CSRFGuard` compares both in constant time (`crypto/subtle.ConstantTimeCompare`). Return `403 Forbidden` if the required header or cookie is missing, empty or inconsistent. Keep the SPA and API on a single trusted origin for V1. The CSRF cookie rotates with refresh; the SPA re-reads it before sending queued retries.
- **Cookie-Auth / API-First Boundary**: Cookie-only auth and `Origin` enforcement are designed for the first-party browser SPA. Future non-browser clients (mobile apps, CLIs, bots) will authenticate with explicit credentials/PATs rather than browser cookies, so `Origin` is not required for those non-cookie schemes. CORS never uses wildcard origins with credentials.
- **Timing & Enumeration Defense**: Login runs a dummy Argon2id check when an email is not found or `password_hash` is `NULL` to equalize latency and returns a generic `invalid_credentials` error. Invite preview exposes only masked email hints; raw invite tokens are never logged.

---

## 5. Authorization & RBAC Model

### 5.1 Role Hierarchy & Project Visibility

Tessera defines four workspace roles with strict precedence:

```text
owner  >  admin  >  member  >  guest
```

Every project has a `visibility` setting:

- **`workspace` (default)**: Visible to all workspace `owner`, `admin`, and `member` users. Visible to `guest` users **only** if explicitly added to `project_members`.
- **`private`**: Visible **only** to users explicitly listed in `project_members`, plus workspace `owner`s (for governance and recovery so no project can become permanently orphaned).

**Project membership & lead rules:**

- The project creator is automatically inserted into `project_members` in the creation transaction, so a creator of a `private` project can immediately access it. If `lead_id` is omitted at creation, the creator is set as the initial lead; if a different lead is supplied, that user must satisfy the lead rules below and is added to `project_members`.
- `lead_id` is optional and must reference a workspace member whose workspace role is `owner`, `admin`, or `member` (never `guest`) **and** who is present in `project_members`. Setting a lead adds them to `project_members` if absent; a guest can never be assigned as lead.
- Demoting a lead to guest or removing that lead from the project clears `lead_id` in the same transaction (and logs the change); a workspace-member removal already clears it through the column-targeted `ON DELETE SET NULL (lead_id)` foreign key.
- Project visibility, guest scoping, and member-directory filtering are enforced in the Go service/RBAC layer (with integration tests); PostgreSQL RLS is the tenant/identity isolation backstop, not a role engine. In particular, `GET /workspaces/{workspaceId}/members` for a guest returns only members who share at least one project with that guest.

**Decision order.** Apply project visibility before consulting any action cell below. This also applies to admins, task links, search results, comments and activity. An admin outside a private project gets no project access. Workspace audit views may show governance events, but must filter private project content using the same predicate. If a project was deleted, restrict its retained project-specific details to workspace owners. Keep a project reference in event metadata for classification after foreign keys are cleared.

### 5.2 Permission Matrix

| Action | Owner | Admin | Member | Guest |
| --- | :---: | :---: | :---: | :---: |
| **Workspace** | | | | |
| View workspace details & switcher | ✅ | ✅ | ✅ | ✅ |
| Update workspace name / slug | ✅ | ✅ | ❌ | ❌ |
| Delete workspace | ✅ | ❌ | ❌ | ❌ |
| **Members & Invites** | | | | |
| List workspace members | ✅ | ✅ | ✅ | Own project peers |
| Invite `member` / `guest` | ✅ | ✅ | ❌ | ❌ |
| Invite `admin` | ✅ | ✅ | ❌ | ❌ |
| Revoke pending invite | ✅ | ✅ | ❌ | ❌ |
| Change role to/from `owner` | ✅ | ❌ | ❌ | ❌ |
| Change role between `admin`/`member`/`guest` | ✅ | ✅ | ❌ | ❌ |
| Remove `owner` | ✅ (not last) | ❌ | ❌ | ❌ |
| Remove `admin`/`member`/`guest` | ✅ | ✅ | ❌ | ❌ |
| Leave workspace voluntarily | ✅ (not last) | ✅ | ✅ | ✅ |
| **Projects** | | | | |
| View `workspace` project | ✅ | ✅ | ✅ | Only if in `project_members` |
| View `private` project | ✅ | Only if in `project_members` | Only if in `project_members` | Only if in `project_members` |
| Create project | ✅ | ✅ | ✅ | ❌ |
| Edit / archive project | ✅ | ✅ | Project lead only | ❌ |
| Manage `project_members` | ✅ | ✅ | Project lead only | ❌ |
| Delete project | ✅ | ✅ | ❌ | ❌ |
| **Tasks** | | | | |
| Read tasks (in accessible project) | ✅ | ✅ | ✅ | ✅ |
| Create task | ✅ | ✅ | ✅ | ✅ (assigned project) |
| Edit / move / assign task | ✅ | ✅ | ✅ | Only assigned or reported tasks |
| Archive / delete task | ✅ | ✅ | Reporter only | ❌ |
| **Comments** | | | | |
| Read & create comments (accessible project) | ✅ | ✅ | ✅ | ✅ |
| Edit own comment | ✅ | ✅ | ✅ | ✅ |
| Delete own comment | ✅ | ✅ | ✅ | ✅ |
| Delete another user's comment (moderation) | ✅ | ✅ | ❌ | ❌ |
| **Activity / Audit Log** | | | | |
| View full workspace audit log | ✅ | ✅ | ❌ | ❌ |
| View task-level activity timeline | ✅ | ✅ | ✅ | ✅ (accessible project) |

### 5.3 Critical RBAC Invariants

1. **Last-Owner & Account-Deletion Protection**: A workspace must always have at least one `owner`. Any operation that demotes or removes an `owner` runs inside a transaction with a row-level lock:

   ```sql
   SELECT user_id FROM workspace_members
   WHERE workspace_id = $1 AND role = 'owner'
   ORDER BY user_id
   FOR UPDATE;
   ```

   If the locked count is `1` and that row is the target, the API aborts with `409 Conflict` (`last_owner_required`). For account deletion (`DELETE /api/v1/me`), lock the caller’s user row before listing affected workspaces in UUID order. Set the transaction-local workspace for each in the same user-deletion transaction. Lock the full owner set for each workspace in that order. The operation aborts with `409 Conflict` (`sole_workspace_owner`) if the user is the sole `owner` of any workspace — requiring ownership transfer or workspace deletion first so `ON DELETE CASCADE` never leaves an ownerless workspace.

   **Lock order for membership changes.** For existing workspaces, lock affected owner sets in workspace UUID order, then remaining membership rows in user ID order, then the project and tasks. Acquire locks before counting owners or changing roles. Recheck the live role under the lock. Treat a deadlock or serialization failure as a failed transaction and retry only the entire safe operation with a bounded budget.

2. **Privilege Escalation Prevention**: An `admin` may never invite, promote, demote, or remove an `owner`, and may never delete the workspace.
3. **Anti-Enumeration (`404` vs `403`)**: Requests to a workspace ID the caller does not belong to — or a private project the caller cannot access — return **`404 Not Found`** so IDs cannot be probed. Requests where the resource is visible to the caller but the action requires a higher role return **`403 Forbidden`**.
4. **Target-Role Rules on Member Mutations**: An `admin` can change roles between `admin`/`member`/`guest` and remove `admin`/`member`/`guest`, but may never target an `owner`, promote anyone to `owner`, or demote/remove the last owner. Only an `owner` may change `owner` membership, except that any member may remove themselves (leave) provided they are not the sole owner. These target-role rules are enforced in addition to the last-owner transaction lock.
5. **Private-Project & Guest Scoping Is Application-Enforced**: RLS enforces the scope supplied by the transaction; Go handlers must still apply project visibility, `project_members` membership, guest task/comment restrictions, and the guest member-directory “own project peers” filter on every path, including cross-project `GET /tasks` and activity feeds.

---

## 6. Relational Data Model & PostgreSQL Schema

### 6.1 Entity-Relationship Diagram

```mermaid
erDiagram
    users ||--o{ workspace_members : "joins"
    workspaces ||--o{ workspace_members : "contains"
    workspaces ||--o{ workspace_invites : "issues"
    workspaces ||--o{ projects : "owns"
    workspaces ||--o{ activity_logs : "records"
    projects ||--o{ project_members : "scopes"
    workspace_members ||--o{ project_members : "assigned"
    projects ||--o{ tasks : "contains"
    projects ||--o{ activity_logs : "logs"
    tasks ||--o{ task_comments : "has"
    tasks ||--o{ activity_logs : "tracks"

    users {
        uuid id PK
        text email UK
        text password_hash
        text full_name
        text avatar_url
        timestamptz email_verified_at
        timestamptz created_at
        timestamptz updated_at
    }

    workspaces {
        uuid id PK
        text name
        text slug UK
        text description
        text logo_url
        uuid created_by FK
        timestamptz created_at
        timestamptz updated_at
    }

    workspace_members {
        uuid workspace_id PK
        uuid user_id PK
        text role
        uuid invited_by FK
        timestamptz joined_at
    }

    workspace_invites {
        uuid id PK
        uuid workspace_id FK
        text email
        text role
        text token_hash UK
        uuid invited_by FK
        timestamptz expires_at
        timestamptz accepted_at
        timestamptz revoked_at
        timestamptz created_at
    }

    projects {
        uuid id PK
        uuid workspace_id FK
        text key UK
        text name
        text description
        text visibility
        text status
        int task_seq
        uuid lead_id FK
        timestamptz created_at
        timestamptz updated_at
    }

    project_members {
        uuid workspace_id FK
        uuid project_id PK
        uuid user_id PK
        timestamptz added_at
    }

    tasks {
        uuid id PK
        uuid workspace_id FK
        uuid project_id FK
        int number
        text title
        text description
        text status
        text priority
        text position
        bigint version
        uuid reporter_id FK
        uuid assignee_id FK
        date due_date
        timestamptz completed_at
        timestamptz archived_at
        timestamptz created_at
        timestamptz updated_at
    }

    task_comments {
        uuid id PK
        uuid workspace_id FK
        uuid task_id FK
        uuid author_id FK
        text body
        timestamptz edited_at
        timestamptz deleted_at
        timestamptz created_at
    }

    activity_logs {
        uuid id PK
        uuid workspace_id FK
        uuid actor_id FK
        text entity_type
        uuid entity_id
        uuid project_id FK
        uuid task_id FK
        text action
        jsonb metadata
        timestamptz created_at
    }
```

### 6.2 Key PostgreSQL 19 Declarative Schema Specification

> The DDL excerpts below specify structural constraints, composite tenant foreign keys, partial indexes, and RLS policies. Actual SQL migration files will be created during implementation.

```sql
-- Identity Table (RLS self-scoped at runtime; auth helpers in §3.4)
CREATE TABLE users (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email             text NOT NULL CHECK (char_length(email) BETWEEN 3 AND 254),
    password_hash     text, -- Nullable for future OAuth2/OIDC accounts
    full_name         text NOT NULL CHECK (char_length(full_name) BETWEEN 1 AND 100),
    avatar_url        text,
    email_verified_at timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_users_email_lower ON users (lower(email));

-- Workspace Metadata (RLS membership-scoped at runtime, see §3.4/§6.4)
CREATE TABLE workspaces (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 80),
    slug        text NOT NULL CHECK (slug ~ '^[a-z0-9](?:[a-z0-9-]{1,48}[a-z0-9])$'), -- 3–50 chars, lowercase alnum/hyphen
    description text CHECK (char_length(description) <= 500),
    logo_url    text,
    created_by  uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (slug)
);

-- Dual-Access Membership Table
CREATE TABLE workspace_members (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role         text NOT NULL CHECK (role IN ('owner', 'admin', 'member', 'guest')),
    invited_by   uuid REFERENCES users(id) ON DELETE SET NULL,
    joined_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id)
);
CREATE INDEX idx_workspace_members_user ON workspace_members (user_id);

-- Strict Tenant-Scoped Tables (Composite Tenant FKs + RLS)
CREATE TABLE workspace_invites (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    email        text NOT NULL CHECK (char_length(email) BETWEEN 3 AND 254),
    role         text NOT NULL CHECK (role IN ('admin', 'member', 'guest')),
    token_hash   text NOT NULL UNIQUE,
    invited_by   uuid REFERENCES users(id) ON DELETE SET NULL,
    expires_at   timestamptz NOT NULL,
    accepted_at  timestamptz,
    revoked_at   timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
-- Note: expires_at > now() is omitted intentionally because now() is not IMMUTABLE.
-- Re-inviting an expired email revokes the stale row in the same transaction.
CREATE UNIQUE INDEX idx_workspace_invites_pending
    ON workspace_invites (workspace_id, lower(email))
    WHERE accepted_at IS NULL AND revoked_at IS NULL;

CREATE TABLE projects (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    key          text NOT NULL CHECK (key ~ '^[A-Z][A-Z0-9]{1,9}$'), -- Immutable for the life of this project
    name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    description  text CHECK (char_length(description) <= 2000),
    visibility   text NOT NULL DEFAULT 'workspace' CHECK (visibility IN ('workspace', 'private')),
    status       text NOT NULL DEFAULT 'active'
                 CHECK (status IN ('active', 'paused', 'completed', 'archived')),
    task_seq     integer NOT NULL DEFAULT 0 CHECK (task_seq >= 0),
    lead_id      uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, workspace_id),
    UNIQUE (workspace_id, key),
    FOREIGN KEY (workspace_id, lead_id)
        REFERENCES workspace_members(workspace_id, user_id)
        ON DELETE SET NULL (lead_id)
);

CREATE TABLE project_members (
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    user_id      uuid NOT NULL,
    added_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, user_id),
    FOREIGN KEY (project_id, workspace_id)
        REFERENCES projects(id, workspace_id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, user_id)
        REFERENCES workspace_members(workspace_id, user_id) ON DELETE CASCADE
);
CREATE INDEX idx_project_members_workspace_user ON project_members (workspace_id, user_id);

CREATE TABLE tasks (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    number       integer NOT NULL CHECK (number > 0),
    title        text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 240),
    description  text CHECK (char_length(description) <= 20000),
    status       text NOT NULL DEFAULT 'todo'
                 CHECK (status IN ('backlog', 'todo', 'in_progress', 'in_review', 'done', 'canceled')),
    priority     text NOT NULL DEFAULT 'none'
                 CHECK (priority IN ('none', 'low', 'medium', 'high', 'urgent')),
    position     text COLLATE "C" NOT NULL,
    version      bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    reporter_id  uuid REFERENCES users(id) ON DELETE SET NULL,
    assignee_id  uuid,
    due_date     date,
    completed_at timestamptz, -- Stamped when status -> 'done', cleared if reopened
    archived_at  timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CHECK ((status = 'done') = (completed_at IS NOT NULL)),
    UNIQUE (id, workspace_id),
    CONSTRAINT idx_tasks_project_num UNIQUE (project_id, number),
    FOREIGN KEY (project_id, workspace_id)
        REFERENCES projects(id, workspace_id) ON DELETE CASCADE,
    -- PostgreSQL 19 column-targeted SET NULL (feature since PostgreSQL 15) keeps workspace_id intact on member removal
    FOREIGN KEY (workspace_id, assignee_id)
        REFERENCES workspace_members(workspace_id, user_id)
        ON DELETE SET NULL (assignee_id)
);

CREATE TABLE task_comments (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL,
    task_id      uuid NOT NULL,
    author_id    uuid REFERENCES users(id) ON DELETE SET NULL,
    body         text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 10000),
    edited_at    timestamptz,
    deleted_at   timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (task_id, workspace_id)
        REFERENCES tasks(id, workspace_id) ON DELETE CASCADE
);

CREATE TABLE activity_logs (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    actor_id     uuid REFERENCES users(id) ON DELETE SET NULL,
    entity_type  text NOT NULL CHECK (entity_type IN ('workspace', 'member', 'invite', 'project', 'task', 'comment')),
    entity_id    uuid NOT NULL,
    project_id   uuid,
    task_id      uuid,
    action       text NOT NULL CHECK (char_length(action) BETWEEN 1 AND 100),
    metadata     jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (pg_column_size(metadata) <= 4096),
    created_at   timestamptz NOT NULL DEFAULT now(),
    -- Audit rows survive project/task deletion; only tenant deletion cascades.
    FOREIGN KEY (project_id, workspace_id)
        REFERENCES projects(id, workspace_id) ON DELETE SET NULL (project_id),
    FOREIGN KEY (task_id, workspace_id)
        REFERENCES tasks(id, workspace_id) ON DELETE SET NULL (task_id)
);
```

#### Why Composite Tenant Foreign Keys Matter

A composite reference checks both the parent ID and its workspace. A task must point to a project in that workspace. An assignee must be a workspace member. Project visibility and eligibility for assignment are still service decisions. Column-targeted `ON DELETE SET NULL (assignee_id)` preserves the workspace key on membership removal. Equivalent targeted actions let audit rows survive project and task deletion. Global user references alone do not establish membership.

#### UUID generation and storage

Use the [Go 1.27+ standard library UUID package](https://pkg.go.dev/uuid) with `import "uuid"`. Choose the version explicitly for each purpose.

| Purpose | Generation | Lifetime |
| --- | --- | --- |
| HTTP correlation | Accept one canonical UUIDv4 or call `uuid.NewV4()` | One request, including its response and logs |
| New entity IDs | Call `uuid.NewV7()` in the service and pass the value explicitly to the INSERT | Stable for the lifetime of a user, workspace, invitation, project, task, comment or activity record |

Use `uuid.UUID` in application code. At the Store boundary, convert a present ID to `pgtype.UUID{Bytes: id, Valid: true}` for pgx/v5 and sqlc. Check `Valid` before converting a database value back with `uuid.UUID(value.Bytes)`. Keep PostgreSQL columns typed as `uuid`. Existing UUIDv4 records remain valid. The `gen_random_uuid()` defaults shown above produce UUIDv4 when an ID is omitted, so application writes always supply the generated UUIDv7. Leave migration 001 unchanged.

[UUIDv7](https://www.rfc-editor.org/rfc/rfc9562.html#section-5.7) groups new keys by generation time, which can improve index locality and exposes an approximate creation time. Keep explicit timestamps and the documented pagination tie-breakers. UUID order cannot establish commit order across replicas. Session, refresh and invitation secrets retain their separate generation rules.

### 6.3 Strategic Query Indexes

| Index Name | Definition | Primary Access Pattern |
| --- | --- | --- |
| `idx_projects_ws_status` | `(workspace_id, status)` | Workspace project directory filtered by status (`active`, `paused`, `completed`, `archived`) |
| `idx_tasks_board` | `(workspace_id, project_id, status, position, id) WHERE archived_at IS NULL` | Kanban board fetch ordered by column and fractional position |
| `idx_tasks_my_tasks` | `(workspace_id, assignee_id, updated_at DESC, id DESC) WHERE archived_at IS NULL` | Cross-project "My Tasks" inbox |
| `idx_tasks_project_num` | `UNIQUE (project_id, number)` (created by the named table constraint on `tasks`) | Resolve `ENG-42` after finding its project |
| `idx_project_members_workspace_user` | `(workspace_id, user_id)` | Guest "project peers" and user project-access lookups |
| `idx_comments_task` | `(workspace_id, task_id, created_at ASC, id ASC) WHERE deleted_at IS NULL` | Task comment thread |
| `idx_activity_ws_feed` | `(workspace_id, created_at DESC, id DESC)` | Cursor-paginated workspace audit log |
| `idx_activity_project_feed` | `(workspace_id, project_id, created_at DESC, id DESC) WHERE project_id IS NOT NULL` | Cursor-paginated project activity feed |
| `idx_activity_task_feed` | `(workspace_id, task_id, created_at ASC, id ASC) WHERE task_id IS NOT NULL` | Per-task chronological history |

> Note `COLLATE "C"` on `tasks.position`: fractional indexing requires deterministic byte-order ASCII comparisons regardless of the database's OS locale collation.

### 6.4 Representative RLS Policy Template

```sql
-- Self-scoped identity and membership-scoped workspace metadata
ALTER TABLE users ENABLE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;

CREATE POLICY users_self ON users FOR ALL
    USING (id = (SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid))
    WITH CHECK (id = (SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid));

ALTER TABLE workspaces ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;

CREATE POLICY ws_member_select ON workspaces FOR SELECT
    USING (EXISTS (
        SELECT 1 FROM workspace_members wm
        WHERE wm.workspace_id = workspaces.id
          AND wm.user_id = (SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid)
    ));

CREATE POLICY ws_create ON workspaces FOR INSERT
    WITH CHECK (created_by = (SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid));

CREATE POLICY ws_admin_update ON workspaces FOR UPDATE
    USING (EXISTS (
        SELECT 1 FROM workspace_members wm
        WHERE wm.workspace_id = workspaces.id
          AND wm.user_id = (SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid)
          AND wm.role IN ('owner', 'admin')
    ))
    WITH CHECK (EXISTS (
        SELECT 1 FROM workspace_members wm
        WHERE wm.workspace_id = workspaces.id
          AND wm.user_id = (SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid)
          AND wm.role IN ('owner', 'admin')
    ));

CREATE POLICY ws_owner_delete ON workspaces FOR DELETE
    USING (EXISTS (
        SELECT 1 FROM workspace_members wm
        WHERE wm.workspace_id = workspaces.id
          AND wm.user_id = (SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid)
          AND wm.role = 'owner'
    ));

-- Dual-access SELECT policy on workspace_members
ALTER TABLE workspace_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_members FORCE ROW LEVEL SECURITY;

CREATE POLICY wm_select ON workspace_members FOR SELECT
    USING (
        workspace_id = (SELECT NULLIF(current_setting('app.current_workspace_id', true), '')::uuid)
        OR user_id   = (SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid)
    );

CREATE POLICY wm_write ON workspace_members FOR ALL
    USING (workspace_id = (SELECT NULLIF(current_setting('app.current_workspace_id', true), '')::uuid))
    WITH CHECK (workspace_id = (SELECT NULLIF(current_setting('app.current_workspace_id', true), '')::uuid));

-- Strict tenant isolation template (applied to workspace_invites, projects, project_members, tasks, task_comments)
ALTER TABLE tasks ENABLE ROW LEVEL SECURITY;
ALTER TABLE tasks FORCE ROW LEVEL SECURITY;

CREATE POLICY tasks_tenant_isolation ON tasks FOR ALL
    USING (workspace_id = (SELECT NULLIF(current_setting('app.current_workspace_id', true), '')::uuid))
    WITH CHECK (workspace_id = (SELECT NULLIF(current_setting('app.current_workspace_id', true), '')::uuid));

-- Append-only audit table: SELECT/INSERT only; no UPDATE/DELETE policies or privileges
ALTER TABLE activity_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE activity_logs FORCE ROW LEVEL SECURITY;

CREATE POLICY activity_tenant_select ON activity_logs FOR SELECT
    USING (workspace_id = (SELECT NULLIF(current_setting('app.current_workspace_id', true), '')::uuid));

CREATE POLICY activity_tenant_insert ON activity_logs FOR INSERT
    WITH CHECK (workspace_id = (SELECT NULLIF(current_setting('app.current_workspace_id', true), '')::uuid));

-- Enforce append-only at the privilege layer as well:
-- REVOKE UPDATE, DELETE ON activity_logs FROM tessera_app;
```

**Plan check.** PostgreSQL may use an InitPlan for an uncorrelated scalar subquery. Confirm the actual plan with `EXPLAIN (ANALYZE, BUFFERS)` on representative reads as `tessera_app`. Small tables may favor sequential scans. Measure before adding indexes.

---

## 7. Core Domain Workflows & Algorithms

### 7.1 Atomic Human-Readable Task Identifiers (`ENG-42`)

Human-readable keys (`ENG-42`) are easier for teams to reference in commits and discussions than raw UUIDs. Inside `WithTenantTx`, creating a task atomically increments the parent project's counter:

```sql
UPDATE projects
SET task_seq = task_seq + 1, updated_at = now()
WHERE id = $1 AND workspace_id = $2
RETURNING key, task_seq;
```

- PostgreSQL's row lock on the single `projects` row serializes concurrent task creation inside the **same** project without blocking other projects or workspaces.
- Deleted/archived tasks never reuse numbers while their project exists, keeping historical references stable. Archiving a project via `status = 'archived'` is the safe way to preserve `ENG-42` references; permanent project deletion removes its tasks and allows the project key to be reused later by a new project.
- Project `key` is immutable during the project lifetime. Persist UUIDs for durable references. A human key may be reused after a permanent project deletion.

### 7.2 Kanban Drag-and-Drop Ordering (Lexicographical Fractional Indexing)

Tessera stores `position TEXT COLLATE "C"` using base-62 lexicographical fractional indexing (`0-9`, `A-Z`, `a-z`). This avoids renumbering a whole column in the common case. Finding neighbors, validating permissions and waiting for locks still cost time.

- Initial cards append with keys such as `"a0"`, `"a1"`, `"a2"`.
- Moving a card between `"a0"` and `"a1"` computes a lexicographical midpoint key (e.g., `"a0V"`) in Go — normally updating one task row plus its activity event when applicable.
- Moving to the top or bottom computes a predecessor/successor relative to the single boundary card.
- **Degenerate-Growth Guard**: Repeatedly inserting cards between the exact same two neighbors eventually lengthens the key. When a newly computed `position` exceeds `32` characters, the transaction executes a single-column rebalance that assigns fresh evenly spaced keys to active tasks in that `(project_id, status)` column only.
- **Tie-breaker**: Board queries sort by `ORDER BY position ASC, id ASC` for deterministic ordering even under rare concurrent drops.

**Concurrent moves.** After membership checks, serialize board-order changes by locking the project row before the task rows. Creation, moves, archive, restore, deletion and rebalance share that order. Re-read the task and destination after acquiring the lock. Check the supplied `expectedVersion` against the locked task. Exclude the moving card from the ordered active column. Two supplied neighbors must still be adjacent. With one neighbor, find the other bound on the server. For a move without neighbors, append. Rebalance and recompute when adjacent keys are equal or no representable midpoint fits.

For PATCH, archive and restore, a stale version or changed gap returns `409 board_conflict`. A successful edit increments `version` and returns the canonical task. Rebalancing other rows changes internal positions only. Revalidate the affected columns after a move. Keep the critical section free of network calls. Revisit finer locking only if measurements warrant it.

### 7.3 Task Status Lifecycle

V1 uses a fixed, well-understood six-state workflow. To keep Kanban dragging frictionless, **any of the six statuses may transition to any other status** via `PATCH` or a board move; there is no server-side transition graph restriction. The diagram below shows a typical happy-path flow, not an enforced state machine. `completed_at` is stamped when entering `done` and cleared when leaving `done`; `archived_at` controls soft-archiving independently of `canceled` and is changed only through the dedicated archive/restore endpoints (with reporter/admin permissions, never by a guest).

```mermaid
stateDiagram-v2
    [*] --> backlog
    [*] --> todo
    backlog --> todo
    todo --> in_progress
    in_progress --> in_review
    in_review --> done
    in_review --> in_progress
    in_progress --> todo
    done --> in_progress : Reopen
    backlog --> canceled
    todo --> canceled
    in_progress --> canceled
    in_review --> canceled
    canceled --> todo : Restore
```

### 7.4 Workspace Invite & Acceptance Flow

```mermaid
sequenceDiagram
    participant Admin as Owner / Admin
    participant API as Go API Server
    participant DB as PostgreSQL (RLS)
    participant Mail as SMTP / Mailpit
    participant Invitee as Invited User

    Admin->>API: POST /api/v1/workspaces/:id/invites { email, role }
    API->>DB: WithTenantTx: Revoke stale pending invite, insert SHA-256(rawToken), append activity_logs (invite.created)
    API->>Mail: After commit, send email with link /invites/{rawToken}
    Note over API,Mail: SMTP failure does not roll back the pending invite. Log delivery failure without the token. The admin can revoke and re-invite.
    API-->>Admin: 201 Created

    Invitee->>API: GET /api/v1/invites/{rawToken}
    API->>DB: Call lookup_invite_by_token_hash(SHA-256(rawToken))
    API-->>Invitee: 200 OK { workspaceName, workspaceSlug, role, emailHint, expiresAt }

    Note over Invitee,API: Invitee logs in or registers with matching email
    Invitee->>API: POST /api/v1/invites/{rawToken}/accept (HttpOnly Cookie + X-CSRF-Token)
    API->>DB: Lookup by hash, validate pending/not expired/revoked/accepted & case-insensitive email match
    API->>DB: Acceptance transaction: set local IDs, lock and recheck invite, insert membership, mark accepted, log member.joined
    API-->>Invitee: 200 OK { workspaceId, workspaceSlug, role }
```

> **Security Note**: Invitations verify exact case-insensitive email match between the authenticated user and `workspace_invites.email`. The invitation link is delivered only to that mailbox. An email comparison by itself does not establish ownership of a mailbox. Invite acceptance is idempotent-safe under concurrency: the invite row is row-locked and `accepted_at` is updated conditionally only while still pending, preventing double-accept races. Public preview returns a masked `emailHint` (full email stays server-side for validation) and raw tokens are never logged.

---

## 8. REST API Design (`/api/v1`)

### 8.1 Design Conventions

- **Base path** · Business routes use `/api/v1`. Mount `/healthz` and `/readyz` at the root. Neither probe requires a session.
- **Resource identifiers**: API endpoints use **immutable UUIDs** (`{workspaceId}`, `{projectId}`, `{taskId}`, `{userId}`, `{inviteId}`, `{commentId}`) so slug renames never break client mutations or integrations. The SPA bootstraps from URL slugs via `GET /api/v1/workspaces/by-slug/{slug}` and can resolve human task keys via `GET /api/v1/workspaces/{workspaceId}/tasks/by-key/{taskKey}` (e.g., `ENG-42`).
- **API names** · Use `camelCase` for request and response JSON keys at every level, including metadata, pagination (`nextCursor`, `hasMore`) and errors (`requestId`). Use the same convention for path and query parameters, such as `{workspaceId}` and `?assigneeId=…&includeArchived=true`. Validation keys match the submitted field names, so React can display `error.details.fullName` beside `fullName`.
- **PostgreSQL and Go** · Keep PostgreSQL tables and columns in `snake_case`. Map `users.full_name` to Go `FullName` and use `json:"fullName"` on the HTTP request and response structs. Build public responses explicitly so database changes cannot expose extra fields.
- **Values and diagnostics** · Keep status values (`in_review`), error codes (`board_conflict`) and event names (`task.status_changed`) stable. The same identifier appears in `error.requestId`, the `X-Request-Id` header and the `request_id` log field. Keep existing cookie names.
- **Timestamps**: RFC 3339 / ISO-8601 UTC (`2026-12-22T10:30:00Z`).
- **Pagination** · Fetch up to `limit + 1` matching rows, return at most `limit` (default 50, maximum 100) and build the next cursor from the last returned row. Each list orders by its sort field and a unique ID. Board columns use `(position, id)` ascending, activity feeds use `(created_at, id)` in their documented direction. A cursor belongs to one scope, filter and ordering. Reset it when these change. Moving rows can cross a page boundary, so refresh affected pages after a board change.
- **Error semantics**: Validation failures use `422` with field-level `details`; role failures `403`; non-member/inaccessible-resource IDs `404`; conflict/last-owner/pending-invite cases `409`; dependency outage (e.g., Redis unavailable on session endpoints) `503` with `Retry-After`.

### 8.2 Endpoint Catalog

| Domain | Method | Path | Min Role | Purpose |
| --- | --- | --- | --- | --- |
| **Auth** | `POST` | `/auth/register` | Public | Register user, start session |
| | `POST` | `/auth/login` | Public | Authenticate, set `access_token`, `refresh_token`, and `csrf_token` cookies |
| | `POST` | `/auth/refresh` | Refresh cookie + CSRF | Rotate `access_token`, `refresh_token`, and `csrf_token` cookies |
| | `POST` | `/auth/logout` | Refresh cookie + CSRF | Revoke current refresh token family and clear all auth cookies |
| | `POST` | `/auth/logout-all` | Auth | Revoke all active refresh families for user (CSRF protected; existing 15m access JWTs expire naturally) |
| | `POST` | `/auth/password` | Auth + refresh cookie + CSRF | Change password (current password required), revoke all other refresh families, preserve current family (refresh cookie required to identify it) |
| **User** | `GET` | `/me` | Auth | Get current user profile |
| | `PATCH` | `/me` | Auth | Update full name / avatar |
| | `DELETE` | `/me` | Auth | Delete user account & revoke all Redis sessions (409 if sole owner of any workspace) |
| **Workspaces** | `GET` | `/workspaces` | Auth | List workspaces user belongs to |
| | `POST` | `/workspaces` | Auth | Create workspace (caller becomes `owner`) |
| | `GET` | `/workspaces/by-slug/{slug}` | Guest+ | Resolve workspace UUID from URL slug for any member, including guests |
| | `GET` | `/workspaces/{workspaceId}` | Guest+ | Get workspace metadata & caller's role |
| | `PATCH` | `/workspaces/{workspaceId}` | Admin+ | Update workspace name, slug, description, or `logoUrl` |
| | `DELETE` | `/workspaces/{workspaceId}` | Owner | Delete workspace and all tenant data |
| **Members** | `GET` | `/workspaces/{workspaceId}/members` | Guest+ | List members visible to caller (guest: only members sharing a project) |
| | `PATCH` | `/workspaces/{workspaceId}/members/{userId}` | Admin+ (owner target rules) | Change role between admin/member/guest; owner transitions owner-only; last-owner guarded |
| | `DELETE` | `/workspaces/{workspaceId}/members/{userId}` | Admin+ or self | Remove member or leave workspace; admins cannot remove owners; last-owner guarded |
| **Invites** | `GET` | `/workspaces/{workspaceId}/invites` | Admin+ | List pending invitations |
| | `POST` | `/workspaces/{workspaceId}/invites` | Admin+ | Create & send email invite |
| | `DELETE` | `/workspaces/{workspaceId}/invites/{inviteId}` | Admin+ | Revoke pending invite (sets `revoked_at`) |
| | `GET` | `/invites/{token}` | Public | Preview invite metadata (masked `emailHint`, workspace, role, expiry; never raw tokens/member data) |
| | `POST` | `/invites/{token}/accept` | Auth | Atomically accept pending invite (matching email required; row-locked) |
| **Projects** | `GET` | `/workspaces/{workspaceId}/projects` | Guest+ | List accessible projects. Optional exact `?key=ENG` filters before pagination and returns zero or one visible project in the same list envelope. |
| | `POST` | `/workspaces/{workspaceId}/projects` | Member+ | Create project; creator auto-added to `project_members` and defaults to lead unless the request supplies `leadId` |
| | `GET` | `/workspaces/{workspaceId}/projects/{projectId}` | Guest+ | Get project details (visibility enforced) |
| | `PATCH` | `/workspaces/{workspaceId}/projects/{projectId}` | Lead / Admin+ | Update project name/description/visibility/status/lead; lead must be non-guest project member; key immutable |
| | `DELETE` | `/workspaces/{workspaceId}/projects/{projectId}` | Admin+ | Permanently delete project (audit rows preserved via `SET NULL`) |
| | `GET` | `/workspaces/{workspaceId}/projects/{projectId}/members` | Guest+ | List project members (accessible project only) |
| | `PUT` | `/workspaces/{workspaceId}/projects/{projectId}/members/{userId}` | Lead / Admin+ | Add workspace member/guest to project (lead auto-added if absent) |
| | `DELETE` | `/workspaces/{workspaceId}/projects/{projectId}/members/{userId}` | Lead / Admin+ | Remove user from project; clears `projects.lead_id` in PostgreSQL if removing the lead |
| **Tasks** | `GET` | `/workspaces/{workspaceId}/tasks` | Guest+ | Cross-project list (supports `assignee=me`, filters; cursor-paginated; project visibility enforced) |
| | `GET` | `/workspaces/{workspaceId}/projects/{projectId}/tasks` | Guest+ | Paginated board/list view (`status`, `priority`, `assigneeId`, `includeArchived`; per-column pagination) |
| | `POST` | `/workspaces/{workspaceId}/projects/{projectId}/tasks` | Guest+ | Create task (atomic `task_seq`; guest must be in assigned project) |
| | `GET` | `/workspaces/{workspaceId}/tasks/by-key/{taskKey}` | Guest+ | Resolve human key like `ENG-42` to task details (project visibility enforced) |
| | `GET` | `/workspaces/{workspaceId}/tasks/{taskId}` | Guest+ | Get task details |
| | `PATCH` | `/workspaces/{workspaceId}/tasks/{taskId}` | Guest+ (scoped) | Require `expectedVersion` for edits and moves. Return the updated task with its new version. |
| | `POST` | `/workspaces/{workspaceId}/tasks/{taskId}/archive` | Reporter (member) / Admin+ | Soft-archive task (sets `archived_at`) |
| | `POST` | `/workspaces/{workspaceId}/tasks/{taskId}/restore` | Reporter (member) / Admin+ | Restore soft-archived task (clears `archived_at`) |
| | `DELETE` | `/workspaces/{workspaceId}/tasks/{taskId}` | Reporter (member) / Admin+ | Permanently delete task (audit rows preserved) |
| **Comments** | `GET` | `/workspaces/{workspaceId}/tasks/{taskId}/comments` | Guest+ | Cursor-paginated comments |
| | `POST` | `/workspaces/{workspaceId}/tasks/{taskId}/comments` | Guest+ | Create Markdown comment |
| | `PATCH` | `/workspaces/{workspaceId}/comments/{commentId}` | Author | Edit comment body |
| | `DELETE` | `/workspaces/{workspaceId}/comments/{commentId}` | Author / Admin+ | Soft-delete comment |
| **Activity** | `GET` | `/workspaces/{workspaceId}/activity` | Admin+ | Workspace-wide audit log (cursor-paginated) |
| | `GET` | `/workspaces/{workspaceId}/projects/{projectId}/activity` | Guest+ | Project-level activity feed (cursor-paginated) |
| | `GET` | `/workspaces/{workspaceId}/tasks/{taskId}/activity` | Guest+ | Task-level history timeline |
| **Ops** | `GET` | `/healthz` | Public | Liveness probe (process running) |
| | `GET` | `/readyz` | Public | Readiness probe (PostgreSQL & Redis ping) |

### 8.3 Contract Examples

#### Move a Task on the Kanban Board (`PATCH /api/v1/workspaces/{workspaceId}/tasks/{taskId}`)

Request:

```json
{
  "expectedVersion": 7,
  "status": "in_review",
  "afterTaskId": "01941f90-2b3a-7c10-9a11-4f8b2c0d1e22",
  "beforeTaskId": "01941f90-2b3a-7c10-9a11-8e7d6c5b4a33"
}
```

> The client sends neighbor IDs (`afterTaskId`, `beforeTaskId`) rather than raw fractional-index strings. The Go server reads neighbor positions inside the transaction, computes the midpoint safely (triggering column rebalance if needed), updates `status` + `position` + `completed_at` (stamped on entering `done`, cleared on leaving `done`), and logs `task.status_changed` when status changed. Both neighbor IDs must reference active tasks in the same project and target status; invalid/foreign/archived neighbors are rejected with `422` (or `404` if outside the caller's scope), and supplying both neighbors must satisfy `position(after) < position(before)`. For a status change with no neighbors, append to the destination. A field-only PATCH preserves order. An explicit move to the end of the same column sends both neighbor keys as JSON null. For archive and restore, include `expectedVersion` in the POST body. Check adjacency under the project lock.

Response (`200 OK`):

```json
{
  "data": {
    "id": "01941f90-2b3a-7c10-9a11-112233445566",
    "workspaceId": "01941f80-1111-7000-8000-000000000001",
    "projectId": "01941f85-2222-7000-8000-000000000002",
    "number": 42,
    "key": "ENG-42",
    "title": "Enforce transaction-local RLS context",
    "status": "in_review",
    "priority": "high",
    "position": "a0V",
    "version": 8,
    "assigneeId": "01941f70-3333-7000-8000-000000000003",
    "reporterId": "01941f70-3333-7000-8000-000000000004",
    "dueDate": "2027-01-10",
    "completedAt": null,
    "archivedAt": null,
    "createdAt": "2026-12-20T09:15:00Z",
    "updatedAt": "2026-12-22T10:30:00Z"
  }
}
```

#### Cursor-Paginated List Response (`GET /api/v1/workspaces/{workspaceId}/activity?limit=1`)

```json
{
  "data": [
    {
      "id": "01941fa0-0000-7000-8000-000000000099",
      "actorId": "01941f70-3333-7000-8000-000000000003",
      "entityType": "task",
      "entityId": "01941f90-2b3a-7c10-9a11-112233445566",
      "projectId": "01941f85-2222-7000-8000-000000000002",
      "taskId": "01941f90-2b3a-7c10-9a11-112233445566",
      "action": "task.status_changed",
      "metadata": { "from": "in_progress", "to": "in_review", "taskKey": "ENG-42" },
      "createdAt": "2026-12-22T10:30:00Z"
    }
  ],
  "page": {
    "nextCursor": "MjAyNi0xMi0yMlQxMDozMDowMFp8MDE5NDFmYTAtMDAwMC03MDAwLTgwMDAtMDAwMDAwMDAwMDk5",
    "hasMore": true
  }
}
```

The opaque cursor encodes base64url(`created_at|id`), enabling indexed seek scans (`WHERE (created_at, id) < ($1, $2)`).

#### Standardized Error Envelope

```json
{
  "error": {
    "code": "last_owner_required",
    "message": "A workspace must retain at least one owner.",
    "details": {},
    "requestId": "bb724f80-f509-42a0-aada-f96393361d32"
  }
}
```

| HTTP Status | Meaning in Tessera |
| --- | --- |
| `400 Bad Request` | Malformed JSON or invalid UUID/cursor syntax |
| `401 Unauthorized` | `access_required` for missing or expired access on protected requests. Invalid login credentials and terminal refresh rejection have distinct codes. A successful in-grace renewal returns 200. |
| `403 Forbidden` | Authenticated member can see resource, lacks permission for action |
| `404 Not Found` | Resource missing, non-member workspace ID, or inaccessible private project (anti-enumeration) |
| `409 Conflict` | Duplicate slug/project key, pending invite exists, `last_owner_required`, `sole_workspace_owner`, `board_conflict` |
| `422 Unprocessable Entity` | Field validation error (`error.details` maps each API field to its message), including invalid task move neighbors |
| `429 Too Many Requests` | Rate limit exceeded (includes `Retry-After`) |
| `500 Internal Server Error` | Unexpected server failure (generic envelope; details/stack traces never exposed) |
| `503 Service Unavailable` | Dependency outage (PostgreSQL/Redis readiness or session-store failure; fail-closed endpoints include `Retry-After`) |

---

## 9. Frontend Architecture (React + JavaScript SPA)

### 9.1 Client Route Map

| Route | View | Notes |
| --- | --- | --- |
| `/login`, `/register` | Auth pages | Redirects to last active workspace or workspace creation |
| `/invites/:token` | Invite preview & accept | Works signed-out (prompts login/signup, preserves token) |
| `/:workspaceSlug/my-tasks` | Cross-project My Tasks | Default workspace landing view |
| `/:workspaceSlug/projects` | Projects directory | Shows visibility badges (`workspace` / `private`) |
| `/:workspaceSlug/projects/:projectKey/board` | Kanban board | Columns per status with optimistic drag-and-drop |
| `/:workspaceSlug/projects/:projectKey/tasks/:taskNumber` | Task detail view/drawer | Resolve `ENG` and `42` via `tasks/by-key/ENG-42`. Description, comments, inline status/assignee, task activity |
| `/:workspaceSlug/settings/members` | Members & Invites | Role management, invite creation/revocation |
| `/:workspaceSlug/settings/general` | Workspace settings | Rename, slug change, delete (owner only) |
| `/:workspaceSlug/settings/activity` | Audit log | Admin/Owner cursor-paginated governance feed |

### 9.2 State Management Separation

1. **Cookie Session & HTTP Client Layer (Zero JS Token Storage)**:
   - JavaScript never reads or stores `access_token` or `refresh_token` (`HttpOnly` cookies are managed automatically by the browser); React stores only non-sensitive current-user profile metadata fetched from `GET /api/v1/me`.
   - Shared fetch wrapper sends `credentials: 'include'`, reads the non-`HttpOnly` `csrf_token` cookie, and attaches `X-CSRF-Token` on all mutating requests (`POST`, `PUT`, `PATCH`, `DELETE`).
   - Share one in-flight promise per signed-in browser context. Only a protected request rejected before handler execution with `401 access_required` can enter renewal. Exclude login, registration and refresh itself. Use a same-origin Web Lock where available. Once inside the lock, recheck `GET /me` with automatic renewal disabled, because another tab may have finished. A BroadcastChannel can signal changes without carrying cookie values.
   - After success re-read the CSRF cookie, verify the original identity and workspace are still current, then retry each eligible request at most once. A terminal refresh 401 ends the local session. A 503 preserves local state and shows temporary unavailability. Never automatically replay a write whose outcome is unknown after a transport timeout.
2. **Server State (TanStack Query)**:
   - Structured query keys prevent cross-workspace cache collisions:
     - `['workspace', workspaceId, 'projects']`
     - `['workspace', workspaceId, 'projects', projectId, 'tasks', filters]`
     - `['workspace', workspaceId, 'tasks', taskId, 'comments']`
   - Cancel old scoped queries, pass the query signal to fetch and remove old data on workspace change. Clear the whole client on identity change. Capture the initiating identity and workspace in each mutation, then ignore late callbacks if the scope changed. Do not carry placeholder data between tenants.
   - For V1 allow one in-flight move per board per tab. Cancel source and destination reads, snapshot the affected pages, then apply the optimistic move. Send neighbor IDs and the task version. On a confirmed failure restore only that snapshot while the originating scope is still active. On conflict refetch both columns. On an ambiguous network result reconcile with the server before allowing another move. Invalidate task detail and My Tasks as well.
3. **Ephemeral UI State**: Active filters, sidebar collapse, modal state, and draft comment inputs.

**Cold navigation.** Opening `/acme/projects/ENG/board` in a fresh tab must work with an empty cache. Resolve `acme` through the slug endpoint, then request `GET /api/v1/workspaces/{workspaceId}/projects?key=ENG`. Treat an empty list as unavailable. Use the returned UUID for column requests, mutations and query keys. Do not scan paginated directory pages. A task deep link can use the workspace-scoped task key directly.

### 9.3 UI Permission Gating vs. Enforcement

UI controls conditionally hide or disable restricted actions (e.g., hiding "Delete Workspace" for non-owners) for clean UX, while the Go API and PostgreSQL RLS remain the **sole source of truth** for security enforcement.

---

## 10. Planned Repository Layout, Local Dev & Operational Architecture

### 10.1 Planned Repository Layout

```text
tessera/
├── cmd/
│   ├── api/                   # Main HTTP server entrypoint & graceful shutdown
│   └── migrate/               # One-shot migration command (connects as tessera_migrator)
├── internal/
│   ├── config/                # Typed environment config loading & validation
│   ├── server/                # Router setup, HTTP timeouts, health probes
│   ├── middleware/            # Recoverer, RequestID, Logger, CORS, RateLimit, CSRF, Auth, RBAC
│   ├── database/              # pgxpool init, WithTenantTx / WithUserTx helpers
│   ├── redis/                 # Redis 8 client, atomic Lua session rotation & rate limiter
│   ├── auth/                  # Argon2id, Ed25519 JWT, cookie & CSRF helpers, refresh rotation, password change
│   ├── user/                  # Profile management
│   ├── workspace/             # Workspaces, members, last-owner guard, invites
│   ├── project/               # Projects, visibility, project_members
│   ├── task/                  # Tasks, atomic task_seq, fractional indexing
│   ├── comment/               # Task comments & soft-delete moderation
│   └── activity/              # Append-only event writer & cursor-paginated reader
├── migrations/                # Versioned up/down SQL migrations (schema + RLS policies + grants)
├── web/                       # React + JavaScript + Vite SPA
├── docs/
│   └── system-design-v1.md    # This document
├── compose.yaml               # Local dev stack (db, redis, mailpit, migrate, api, web)
├── LICENSE
└── README.md
```

### 10.2 Local Development Topology (Docker Compose)

**Build up the stack in stages.** Lesson 04 runs only `db` in Compose and Go on the host. Mount `pgdata19:/var/lib/postgresql`. The version 19 image places data beneath that mount. A host process uses `127.0.0.1:55432`, while a sibling container uses `db:5432`. Start the lab on a new volume. Preserve older volumes and migrate useful data separately.

The bootstrap account creates a restricted `tessera_app` for the first ping. Lesson 05 adds the migration owner and grants. Keep `DATABASE_URL` for runtime and `MIGRATION_DATABASE_URL` for the one-shot command. The migration URL never enters the API container. Lesson 09 adds Redis, Lesson 11 adds Mailpit, and the full stack below is the delivery target. In the final stack, the migration command depends on a healthy `db`. Use the Vite proxy for `/api/v1` and a same-origin HTTPS entry point when exercising Secure cookies.

| Service | Image / Runtime | Purpose |
| --- | --- | --- |
| `db` | `postgres:19-alpine` | Primary DB initialized with `tessera_migrator` (`BYPASSRLS`, migration-only) and `tessera_app` (`NOBYPASSRLS`, runtime-only) roles; named volume `pgdata19:/var/lib/postgresql` |
| `redis` | `redis:8-alpine` | Refresh token sessions & rate limiting (AOF enabled: `--appendonly yes --appendfsync everysec`); named volume `redisdata:/data` so sessions survive container recreation |
| `mailpit` | `axllent/mailpit` | Captures outbound invite emails locally with a web inbox UI |
| `migrate` | Go migration command | One-shot service connecting as `tessera_migrator` to apply versioned up/down SQL migrations; exits 0 before `api` starts |
| `api` | Go API server | Connects strictly as `tessera_app` (`NOBYPASSRLS`); `depends_on: migrate: condition: service_completed_successfully` |
| `web` | Vite / React dev server | Proxies `/api/v1` to `api` (same-site cookies work smoothly in dev) |

> Compose mounts named volumes for PostgreSQL data and Redis AOF (`/data`). Without persistent volumes, recreating containers would discard the database and active sessions despite AOF being enabled.

### 10.3 Observability & Security Hardening Checklist

- **Structured Logging (`log/slog`)**: JSON output including `request_id`, `user_id`, `workspace_id`, `route` (matched template), `status`, `duration_ms`. Passwords, JWTs, refresh tokens, CSRF cookies, auth headers, and raw invite tokens are **never** logged; token-bearing paths log only redacted route templates (`/api/v1/invites/:token`).
- **Health Probes**: `/healthz` checks process liveness; `/readyz` checks PostgreSQL in Lesson 04 and adds Redis in Lesson 09 under one shared short request deadline (returns `503` when either dependency is unavailable, including when Redis fail-closed session/rate-limit behavior is active).
- **HTTP Limits**: Explicit server `ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`, `IdleTimeout`, and request body cap (`1 MiB` default) via `http.MaxBytesReader`; password payloads are additionally capped at 128 characters before Argon2id.
- **Rate Limiting**: Redis-backed stricter bucket on `/api/v1/auth/*` and `/invites/*` (mitigating brute force and token probing); higher sustained per-user bucket for authenticated API traffic. Redis failure fails closed with `503` rather than silently disabling limits.
- **Security Headers**: CSP, `frame-ancestors 'none'`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Permissions-Policy`, and HSTS in production.
- **SQL Safety**: 100% parameterized queries; allowlisted `ORDER BY` / filter fields only.
- **Production Security**: TLS is terminated in front of the API so `Secure` cookies and HSTS work; the Ed25519 private key and signing `kid` are loaded from a secret manager/file (never committed), with overlap retention of the previous public key for rotation. Non-browser clients will later authenticate via PATs rather than browser cookies.
- **Graceful Shutdown**: Handles `SIGINT`/`SIGTERM`, drains in-flight requests, closes `pgxpool` and Redis client.

### 10.4 Testing Strategy

1. **Unit Tests**: Pure domain logic — RBAC permission matrix table tests, fractional indexing midpoint/rebalance edge cases, slug/project-key validators, JWT & Argon2id helpers, invite token/email matching, refresh grace/replay state transitions.
2. **Database, Redis & RLS Integration Tests (`testcontainers-go` + PostgreSQL 19 + Redis 8)**:
   - Spins up real PostgreSQL 19 and Redis 8 containers, applies all migrations as `tessera_migrator`, and connects to Postgres as the `tessera_app` (`NOBYPASSRLS`) role.
   - **Dedicated Tenant-Isolation Test Suite**: Seeds Workspaces A and B, scopes `WithTenantTx` to Workspace A, and executes raw SQL queries that **intentionally omit** `WHERE workspace_id = ...` (`SELECT * FROM tasks`, `UPDATE tasks SET title = 'pwned'`, `DELETE FROM projects`, `DELETE FROM activity_logs`). Asserts PostgreSQL RLS returns zero rows from Workspace B, blocks cross-tenant `INSERT`s via `WITH CHECK`, and denies `activity_logs` mutation/deletion at the privilege/RLS layer while preserving audit rows after task/project deletion.
   - **Global-table & helper tests**: verifies `users`/`workspaces` self/membership-scoped RLS, that cross-user profile reads only expose safe fields via `workspace_member_profiles` for shared workspaces (never `email`/`password_hash`), that `lookup_invite_by_token_hash` and `auth_lookup_user_by_email` work under `FORCE RLS` via the `BYPASSRLS` definer owner, and that concurrent invite acceptance is single-winner.
   - Verifies composite FK enforcement, last-owner concurrent race protection, atomic `task_seq` under parallel goroutines, Redis Lua refresh-token grace/lost-response recovery and replay family revocation, `user_families` TTL sliding, and Redis rate-limit enforcement/fail-closed behavior.
3. **End-to-End Smoke Tests (Playwright)**: Exercises the golden path: Register → Create Workspace → Invite Member → Accept Invite → Create Project → Create & Drag Tasks → Comment → Verify Activity Log, plus logout/password-change revocation and multi-tab refresh coordination.

---

## 11. Architecture Decision Records (ADRs) Summary

### ADR-001: Go Modular Monolith Over Microservices in V1

- **Context**: V1 has a single team, modest throughput targets (`100–200 RPS`), and frequent cross-domain transactions (invite acceptance, task updates + activity logging).
- **Decision**: Build a single Go binary organized into strict internal domain packages.
- **Consequences**: Strong ACID consistency, minimal deployment complexity, and faster iteration. Trade-off: all modules scale together vertically/horizontally until extraction is justified.

### ADR-002: Shared Schema + Composite Tenant Foreign Keys + PostgreSQL RLS

- **Context**: Multi-tenant data leaks are catastrophic, yet schema-per-tenant adds migration and pooling overhead at 1,000+ workspaces.
- **Decision**: Store `workspace_id` on every tenant table, enforce composite tenant foreign keys, run the app as a `NOBYPASSRLS` role, enable `FORCE ROW LEVEL SECURITY` on identity/workspace metadata/tenant tables, bind context with transaction-local `set_config(..., true)`, and restrict `SECURITY DEFINER` helpers to a `BYPASSRLS` definer owner. Make `activity_logs` append-only via privileges, policies, and preserving FKs (`SET NULL`).
- **Consequences**: DB-enforced defense in depth with optimal pooling and single-schema migrations. Trade-off: member operations require `WithTenantTx` and bootstrap operations require their own scoped transactions, global auth lookups must use narrow `SECURITY DEFINER` helpers, and migrations/helpers require a trusted `BYPASSRLS` owner.

### ADR-003: Cookie-Only Dual `HttpOnly` Cookies with `EdDSA` (`Ed25519`) Access JWT & Layered CSRF

- **Context**: Pure stateless JWTs cannot revoke permissions promptly; storing tokens in `localStorage` exposes them to XSS; symmetric `HS256` requires sharing a single secret when splitting into microservices later.
- **Decision**: Use cookie-only authentication with a 15-minute identity-only `EdDSA` (`Ed25519`) JWT in an `HttpOnly` `access_token` cookie (with `kid` header for rotation), a 14-day path-scoped rotated `refresh_token` `HttpOnly` cookie backed by Redis 8 (AOF) with bounded replay state, grace-window retry recovery, and family-based replay detection, and layered CSRF defense (`SameSite=Lax` + `Origin`/JSON media-type validation + stateless Double-Submit `X-CSRF-Token`). Password changes live under `/api/v1/auth` so the refresh cookie identifies the current family; resolve `workspace_members` live per request.
- **Consequences**: HttpOnly limits direct JavaScript access to authentication cookies. Continue to protect the SPA itself. Membership is resolved on each scoped request. Trade-off: requires explicit CSRF middleware, one indexed DB lookup per workspace-scoped request, single-flight + cross-tab refresh coordination in the SPA, and logout/password-change stop renewal immediately while existing 15-minute access JWTs expire naturally.

### ADR-004: Lexicographical Fractional Indexing for Kanban Ordering

- **Context**: Dragging cards on a Kanban board should be fast and avoid locking or rewriting dozens of rows per move.
- **Decision**: Use `position TEXT COLLATE "C"` base-62 fractional indexing computed server-side from neighbor task IDs, with a length threshold rebalance (`> 32` chars).
- **Consequences**: One task row normally changes. Project-level serialization favors correctness over peak same-project write throughput. Trade-off: slightly more complex midpoint helper and occasional single-column rebalance.

### ADR-005: Redis 8 (AOF) for Refresh Token Sessions & Distributed Rate Limiting

- **Context**: Refresh tokens expire automatically after 14 days and require atomic rotation + replay detection; API rate limiting should persist across restarts and scale cleanly across multiple Go API replicas in future deployments.
- **Decision**: Store refresh-token families (`rt:<hash>`, `rt_family:<family_id>`, `user_families:<user_id>`) with at most the active token plus one bounded previous rotated token per family, and rate-limit buckets in Redis 8 with AOF persistence (`appendonly yes`, `appendfsync everysec`), using atomic Lua scripts for rotation/revocation/grace recovery and throttling.
- **Consequences**: Zero expired-row cleanup jobs in PostgreSQL, bounded token history per family, restart recovery via AOF with possible loss of recent writes on a hard crash, and horizontally scalable rate limiting ready for V2/V3 (Pub/Sub, RBAC caching). Trade-off: adds one extra stateful container to deploy, requires explicit fail-closed Redis failure handling on session/rate-limited endpoints, and needs grace-window tuning for lost refresh responses/multi-tab races.

---

## Implementation references

- [PostgreSQL image and data directory](https://hub.docker.com/_/postgres) and [supported releases](https://www.postgresql.org/support/versioning/)
- [PostgreSQL row security](https://www.postgresql.org/docs/19/ddl-rowsecurity.html), [foreign keys](https://www.postgresql.org/docs/19/ddl-constraints.html), [function ownership](https://www.postgresql.org/docs/19/sql-createfunction.html) and [locking](https://www.postgresql.org/docs/19/explicit-locking.html)
- [Redis persistence trade-offs](https://redis.io/docs/latest/operate/oss_and_stack/management/persistence/) and [OWASP CSRF guidance](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html)
- [Web Locks API](https://developer.mozilla.org/en-US/docs/Web/API/Web_Locks_API) and [TanStack Query optimistic updates](https://tanstack.com/query/latest/docs/framework/react/guides/optimistic-updates)
