---
title: CLI overview
description: The confab CLI that syncs your AI coding sessions to Confabulous Code in real time.
---

The `confab` CLI is the bridge between your local AI coding sessions and the Confabulous Code backend. It lives in a separate repository: [ConfabulousDev/confab](https://github.com/ConfabulousDev/confab).

## Installation

```bash
curl -fsSL https://raw.githubusercontent.com/ConfabulousDev/confab/main/install.sh | bash
```

The install script fetches a pre-built binary from [GitHub Releases](https://github.com/ConfabulousDev/confab/releases) for your OS and architecture and drops it on your `PATH`. If you'd rather build from source, clone the repo and `go install ./...`.

## Setup

```bash
confab setup --backend-url https://your-confab-instance.example.com
```

`--backend-url` is required — the CLI doesn't have a default backend. Pass the URL of the Confabulous Code instance you sign in to in the browser:

- **Managed:** `--backend-url https://code.confabulous.dev`
- **Self-hosted:** `--backend-url https://confab.your-company.com`
- **Local prototype:** `--backend-url http://localhost:8080`

The setup flow:

1. **Authenticates** against the backend via a browser device-login flow. Pass `--api-key cfb_...` to skip the device flow and use a key directly.
2. **Auto-detects** installed providers: any whose CLI (`claude`, `codex`, `opencode`, or `cursor-agent`) is on your `PATH` or whose config directory exists (for example `~/.cursor`, which covers Cursor IDE-only users).
3. **Wires up real-time sync** for each detected provider.
4. **Installs the bundled skills** (`/retro`) for each detected provider.

Pass `--provider <name>` (`claude-code`, `codex`, `opencode`, or `cursor`) to restrict setup to one provider.

To verify everything landed correctly, run `confab status` — it prints the backend URL, auth state, and per-provider sync/skill state, with remediation hints if anything's off.

To sync separate Claude Code config dirs to separate backends from one machine, see [Multiple backends](/providers/claude-code/#multiple-backends).

## How sync works

Sync is driven by the **hooks** `confab setup` installs into each provider's configuration:

| Provider | Hooks file |
|----------|------------|
| Claude Code | `~/.claude/settings.json` |
| Codex | `~/.codex/config.toml` |
| Cursor | `~/.cursor/hooks.json` |

The provider invokes these hooks at key lifecycle points (session start, tool use, and, where the provider has them, prompt submit and session end), and new transcript chunks stream to your backend in real time, so messages, tool calls, and analytics appear on the dashboard before the session ends. The tool-use hooks also drive [PR linking](/features/pr-linking/).

OpenCode has no native hook system, so `confab setup` installs a small plugin instead. On each session the plugin starts the sync daemon, which reads OpenCode's local database and streams sessions through the same real-time pipeline. Without tool-use hooks, OpenCode sessions get no PR linking. See [OpenCode](/providers/opencode/) for the details.

A persistent sync **daemon** is spawned per session to handle the streaming. You don't manage it directly — it starts on `session-start` and exits when the session ends — but you can inspect or restart it with `confab sync status` / `confab sync start` if needed.

All upload traffic goes over the [HTTP API](/api/overview/) authenticated with your API token.

## Config directory: `~/.confab/`

All CLI state lives under `~/.confab/`:

| Path | Contents |
|------|----------|
| `~/.confab/config.json` | API key, backend URL, redaction config |
| `~/.confab/state/` | Per-session daemon state (one file per active session) |
| `~/.confab/inbox/` | Queued uploads pending the next sync flush |
| `~/.confab/logs/` | CLI and daemon logs |
| `~/.confab/update.json` | Auto-update timestamp tracking |

The directory is created on first `confab setup`. Deleting it forces a clean re-auth on the next setup; deleting `state/` while a session is running may leave orphaned daemons, so prefer `confab logout` + `confab setup` for a reset.

## Next steps

- [Commands](/cli/commands/) — full subcommand reference.
- [Skills](/cli/skills/) — the bundled `/retro` slash commands.
