# Tessera

### Many spaces. One picture.

[![React](https://img.shields.io/badge/React-61DAFB?logo=react&logoColor=black)](https://react.dev)
[![Go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-4169E1?logo=postgresql&logoColor=white)](https://www.postgresql.org)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Status](https://img.shields.io/badge/status-early%20development-orange)]()

Tessera is a multi-tenant workspace, project, and task management platform.
Give every team an isolated workspace, organize projects and tasks, and run
everything from one place — with roles, permissions, and a clean API-first
foundation.

Built with **React** on the frontend, **Go** on the backend, and **PostgreSQL**
for durable, relational data.

## Why Tessera

- **Multi-tenant by design** — every workspace is isolated, with its own
  members, roles, and data boundaries.
- **Workspaces → Projects → Tasks** — a hierarchy that scales from a single
  team to an entire organization.
- **Roles & permissions** — owner, admin, member, and guest access per workspace.
- **API-first** — a clean Go API that supports the web app today and mobile,
  bots, and integrations tomorrow.
- **Fast, focused UI** — built for daily use, not configuration.

## V1 stack

| Layer | Technology |
| --- | --- |
| Frontend | React + JavaScript |
| Backend | Go (REST API) |
| Database | PostgreSQL 19 with row-level security |
| Auth | Short-lived access JWT and rotating refresh cookie |
| Sessions and rate limits | Redis 8 with AOF persistence |
| Migrations | Versioned SQL under a separate database role |
| Dev environment | Docker Compose and Mailpit |

## Planned architecture

```text
React SPA ── HTTPS / JSON ──► Go API
                               ├── PostgreSQL 19   workspaces, tasks and activity
                               ├── Redis 8         sessions and rate limits
                               └── SMTP / Mailpit  invitations after commit
```

The [V1 system design](docs/system-design-v1.md) describes the target
architecture and API contracts. The implementation is in progress. Go runs
on the host during the first database lesson, then joins the Compose stack
as the remaining services are added.
