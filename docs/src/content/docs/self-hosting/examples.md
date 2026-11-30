---
title: Sample deployments
description: An annotated, real-world deployment of Confabulous Code you can copy from.
---

The project's own managed instance runs on Fly.io. Its configuration is public and you can copy from it. For a VM with Docker Compose and Caddy, follow the [Deployment walkthrough](/self-hosting/deploy/).

## Fly.io — `code.confabulous.dev` (managed)

The free managed instance at [code.confabulous.dev](https://code.confabulous.dev) runs on [Fly.io](https://fly.io/), using:

- **App + worker** as separate Fly processes from a single image.
- **Tigris** ([Fly Object Storage](https://fly.io/docs/reference/tigris/)) for S3-compatible session-blob storage.
- **[Neon](https://neon.tech/)** as the managed Postgres provider — connection string passed in as `DATABASE_URL` (a Fly secret).
- **Resend** for share-invitation email.
- **Anthropic** for Smart Recaps.

The full configuration lives in the repo at [`fly.toml`](https://github.com/ConfabulousDev/confab-web/blob/main/fly.toml), with the deploy script at [`deploy-to-fly.sh`](https://github.com/ConfabulousDev/confab-web/blob/main/deploy-to-fly.sh).

Notable choices for a Fly.io deployment:

- Two `[[vm]]` blocks — one for the `app` process (auto-stop enabled), one for the always-on `worker` singleton.
- `S3_ENDPOINT = "fly.storage.tigris.dev"` for Tigris, with `S3_USE_SSL = "true"`.
- Secrets (`AWS_*`, `CSRF_SECRET_KEY`, `RESEND_API_KEY`, and `ANTHROPIC_API_KEY` or `OPENAI_API_KEY` for the smart recap provider) are set via `fly secrets set`, not in `fly.toml`.
- `auto_stop_machines = 'stop'` plus `min_machines_running = 1` keeps response latency low while letting unused machines stop on idle.

### Deploying

```bash
# One-time:
fly launch  # or `fly deploy` if the app already exists

# Run database migrations against the production DB, then deploy:
export PRODUCTION_DATABASE_URL='postgresql://user:pass@host/db?sslmode=require'
./deploy-to-fly.sh
```

## Picking a stack

| If you want… | Use |
|--|--|
| Managed PaaS, scale-to-zero, minimal ops | **Fly.io** (or similar — Railway, Render) |
| Full control of a VM, low monthly cost | **Linode VPS** (or DigitalOcean, Hetzner) + Docker Compose + Caddy |
| Enterprise infra, OIDC SSO | Bring your own — k8s, ECS, etc. Confabulous Code is just a single Docker image plus Postgres + S3. |
