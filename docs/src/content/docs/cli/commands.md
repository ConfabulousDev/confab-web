---
title: Commands
description: Full subcommand reference for the confab CLI.
---

The `confab` CLI is built on [Cobra](https://github.com/spf13/cobra). Run `confab --help` or `confab <command> --help` at any time for the canonical, locally-installed reference. This page is organized by what you'd actually use each command for.

## Lifecycle

| Command | What it does |
|---------|--------------|
| `confab setup --backend-url <url>` | One-command onboarding: auth + wire up sync + install bundled skills for every detected provider. See [Overview](/cli/overview/#setup). |
| `confab status` | Print backend auth state and per-provider sync/skill status. Detects orphans (sync installed but the provider CLI isn't on `PATH`). |
| `confab login --backend-url <url>` | Just the auth step (device-code flow, or `--api-key` to skip). |
| `confab logout` | Clear stored credentials. |
| `confab update` | Check for and install a newer CLI release. |
| `confab autoupdate enable\|disable` | Toggle automatic update checks. |
| `confab version` | Print version, build info, and config dir path. |

## Hooks

Hooks are the bridge between your provider and the sync daemon. `confab setup` installs them automatically; these commands are for manual repair. OpenCode has no hooks, so these commands install and remove its plugin instead — see [How sync works](/cli/overview/#how-sync-works).

| Command | What it does |
|---------|--------------|
| `confab hooks add [--provider <name>]` | Install Confabulous Code hooks into each detected provider's config, or only the named provider's. |
| `confab hooks remove [--provider <name>]` | Remove Confabulous Code hooks from every provider's config, or only the named provider's. |

The individual `confab hook session-start` / `session-end` / `pre-tool-use` / `post-tool-use` / `user-prompt-submit` subcommands are invoked **by the provider CLI**, not by you directly. They read JSON from stdin and write JSON to stdout — running them by hand isn't useful.

## Skills

| Command | What it does |
|---------|--------------|
| `confab skills add [--provider <name>]` | Install the bundled skills for detected providers, or only the named provider (also done automatically by `confab setup`). |
| `confab skills remove [--provider <name>]` | Remove the bundled skills from every provider, or only the named provider. |
| `confab skills show <skill> --provider <name>` | Print a bundled skill's full instructions. The installed skill runs this for you. |

See [Skills](/cli/skills/) for what the skills actually do.

## Sync daemon

The sync daemon is the long-running process that streams transcript chunks to the backend. You usually don't touch it — it spawns and exits with each session. These commands are for troubleshooting.

| Command | What it does |
|---------|--------------|
| `confab sync status` | Show which sync daemons are running, per-session. |
| `confab sync start` | Start a daemon for the current session (rarely needed — hooks do this). |
| `confab sync stop` | Stop the daemon for the current session. |

## Sessions

| Command | What it does |
|---------|--------------|
| `confab list` | List sessions on this machine for every detected provider, joined with those uploaded to your backend. Filter with `--provider` and `--since` (e.g. `2w`, `12h`); `--local` skips the backend. |
| `confab save --provider <name> <session-id>...` | Manually upload sessions by their provider-internal ID, or the LOCAL ID prefix `confab list` shows. Useful for backfilling sessions that ran before hooks were installed. For Codex, `save` performs the same tree walk-up as the hook, so passing any subagent UUID syncs the whole tree. |
| `confab session get-summary <id>` | Fetch a condensed transcript for an uploaded session from the backend. |
| `confab session download <id>` | Download the raw JSONL transcript files for an uploaded session. |
| `confab session list-files <id>` | List transcript-file metadata for an uploaded session. |

## Retro

| Command | What it does |
|---------|--------------|
| `confab retro <session-id> [--output-dir <dir>]` | Fetch the condensed transcript plus structured metadata for retrospective analysis. Normally invoked by the `/retro` skill. |

## Utilities

| Command | What it does |
|---------|--------------|
| `confab install` | Copy the running `confab` binary into `~/.local/bin/` (manual alternative to the install script). |
| `confab redaction-test <file>` | Test your current redaction rules against a sample transcript file before they affect real uploads. |
| `confab announce` | Internal — used by the auto-update flow to surface release-notes messages. |

## Flags shared across commands

- `--backend-url` — passed to commands that hit the backend (`setup`, `login`, `save`, `retro`, `session ...`). When omitted, the CLI uses the URL stored in `~/.confab/config.json` from the last `setup` / `login`.
- `--api-key` — bypass the device-login flow for `setup` / `login`.
- `--provider <claude-code|codex|opencode|cursor>` — disambiguate which provider a command targets. Defaults vary per command: `setup`, `list`, `hooks add`, and `skills add` default to every detected provider; `hooks remove` and `skills remove` to every provider; `save` and `skills show` require it.
- `--config-dir <dir>` — on `setup`, install into a non-default provider config dir and bind it to the given backend rather than the global default. Requires `--provider`. See [Multiple backends](/providers/claude-code/#multiple-backends).
