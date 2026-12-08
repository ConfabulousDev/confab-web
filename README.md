# Confabulous Code

Self-hosted analytics for your Claude Code, Codex, Cursor, and OpenCode sessions.

[![GitHub Stars](https://img.shields.io/github/stars/ConfabulousDev/confab-web)](https://github.com/ConfabulousDev/confab-web)
[![Docker Image](https://img.shields.io/badge/ghcr.io-confabulousdev%2Fconfab--web-blue?logo=docker)](https://ghcr.io/confabulousdev/confab-web)
[![License: MIT](https://img.shields.io/badge/license-MIT-green)](LICENSE)

<table>
<tr>
<td align="center">
<img src="docs/public/screenshot-summary.png" width="300"/>
<br/><b>Session Summary</b>
</td>
<td align="center">
<img src="docs/public/screenshot-transcript.png" width="300"/>
<br/><b>Transcript</b>
</td>
<td align="center">
<img src="docs/public/screenshot-analytics.png" width="300"/>
<br/><b>Analytics</b>
</td>
</tr>
</table>

**Open-source, self-hosted** platform for archiving, searching, and analyzing your [Claude Code](https://code-docs.confabulous.dev/providers/claude-code/), [Codex](https://code-docs.confabulous.dev/providers/codex/), [Cursor](https://code-docs.confabulous.dev/providers/cursor/), and [OpenCode](https://code-docs.confabulous.dev/providers/opencode/) sessions. Runs entirely in Docker on **your own infrastructure**.

> [!IMPORTANT]
> Code sessions contain proprietary code, architecture decisions, and internal workflows. The self hosted Confabulous Code stack keeps all of it on your network — no third-party access, no vendor lock-in.

> [!TIP]
> **Don't want to self-host?** Use the **free, fully featured** managed instance at **[code.confabulous.dev](https://code.confabulous.dev)** — no install required.

## Quickstart

Run your own instance in under a minute with the [deployment walkthrough](https://code-docs.confabulous.dev/self-hosting/deploy/#1-quickstart): clone the repo, `docker compose up -d`, and the dashboard is live at [http://localhost:8080](http://localhost:8080) (`admin@local.dev` / `localdevpassword`).

Developing against the code? See [Local Development](#local-development).

### Connect the CLI

Install the [Confab CLI](https://github.com/ConfabulousDev/confab) and point it at your instance:

```bash
curl -fsSL https://raw.githubusercontent.com/ConfabulousDev/confab/main/install.sh | bash
confab setup --backend-url http://localhost:8080
```

Start a Claude Code, Codex, Cursor, or OpenCode session — it appears in the dashboard automatically.

## Features

- **Session Management** — Archive, browse, search sessions; full transcript viewer
- **Analytics & Smart Recaps** — Cost tracking, AI-powered recaps (requires an Anthropic or OpenAI API key)
- **Sharing** — Fine-grained session-by-session sharing, or open sharing policy for self-hosted high-trust deployments
- **Multi-User Auth** — Password auth, GitHub OAuth, Google OAuth, or OIDC (Okta, Auth0, Azure AD, Keycloak)
- **Admin Panel** — User management, activation/deactivation, storage monitoring
- **Developer Experience** — GitHub link detection, API keys, per-user rate limiting
- **Infrastructure** — Single Docker image (frontend + backend), Docker Compose one-command deploy, PostgreSQL + MinIO, custom domain support

## How It Works

<img src="docs/public/how-it-works.svg" alt="Architecture diagram" width="700"/>

## Self-Hosting

See the [deployment walkthrough](https://code-docs.confabulous.dev/self-hosting/deploy/) for complete deployment instructions including HTTPS setup, authentication options, and production hardening.

## Configuration

Configuration is simple — everything is controlled through environment variables. See the [configuration reference](https://code-docs.confabulous.dev/self-hosting/configuration/) for the full list.

## Deploying to a Cloud Host

- **VPS + Docker Compose + Caddy** — follow the [deployment walkthrough](https://code-docs.confabulous.dev/self-hosting/deploy/).
- **Fly.io + Neon** — [`deploy-to-fly.sh`](deploy-to-fly.sh) and [`fly.toml`](fly.toml) power [code.confabulous.dev](https://code.confabulous.dev), the production reference deployment.

## Developer Docs

### Project Guides

- [`CLAUDE.md`](CLAUDE.md) -- Development workflow, testing, coding conventions
- [Configuration reference](https://code-docs.confabulous.dev/self-hosting/configuration/) -- Full environment variable reference (docs site; source in `docs/src/content/docs/self-hosting/`)
- [Deployment walkthrough](https://code-docs.confabulous.dev/self-hosting/deploy/) -- Deployment, HTTPS, auth setup, production hardening (docs site)

### Backend

- [`backend/API.md`](backend/API.md) -- REST API reference (endpoints, request/response schemas, auth)
- [`backend/internal/README.md`](backend/internal/README.md) -- Package index, dependency map, data flow, layering rules

### Frontend

- [`frontend/src/README.md`](frontend/src/README.md) -- Module index, data flow, architectural patterns

## Local Development

One path: infra in Docker, backend and frontend native for hot reload. Everything runs through the root `Makefile` — `make help` lists every target.

**Prerequisites:** Docker & Docker Compose, Go 1.27+, Node.js 24+.

```bash
make setup    # first run only: creates backend/.env, installs frontend deps
make dev      # infra + backend + frontend in one terminal (Ctrl-C stops all)
```

Open [http://localhost:5173](http://localhost:5173) and sign in with `ADMIN_BOOTSTRAP_EMAIL` / `ADMIN_BOOTSTRAP_PASSWORD` from `backend/.env` (defaults `admin@local.dev` / `localdevpassword`).

Prefer separate terminals? Run the pieces on their own:

```bash
make up         # infra (Postgres + MinIO) + migrations
make backend    # backend → http://localhost:8080
make frontend   # frontend → http://localhost:5173
```

### Running Tests

```bash
make check       # the CI gates: fmt-check, vet, tests, builds, lint, docs (run before a PR)
make check-full  # check + Storybook build, mobile overflow scan, govulncheck
make test        # backend + frontend tests only
make coverage    # backend coverage (sharded)
```

### Project Structure

```
confab-web/
├── docker-compose.yml       # Canonical self-host deploy stack (full app, from the prebuilt image)
├── docker-compose.infra.yml # Local dev infrastructure only (Postgres + MinIO + migrate)
├── .env.example             # Self-host config template (copy to .env)
├── Caddyfile                # Reverse proxy for the HTTPS (caddy) profile
├── docs/                    # User-facing docs site (Starlight), incl. the self-hosting and configuration pages
├── backend/               # Backend service (Go)
│   ├── cmd/server/       # Server entry point
│   ├── internal/         # Internal packages
│   │   ├── api/         # HTTP handlers
│   │   ├── auth/        # OAuth & API keys
│   │   ├── db/          # PostgreSQL layer
│   │   ├── storage/     # MinIO/S3 client
│   │   └── testutil/    # Test infrastructure
│   └── README.md
│
└── frontend/              # React web dashboard
    ├── src/pages/        # Pages and routes
    ├── src/services/     # API client
    └── README.md
```

See also: [Confab CLI](https://github.com/ConfabulousDev/confab) (separate repo)

## License

[MIT](LICENSE)
