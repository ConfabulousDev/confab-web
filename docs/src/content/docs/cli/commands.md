---
title: Commands
description: Full subcommand reference for the confab CLI.
---

The `confab` CLI is built on [Cobra](https://github.com/spf13/cobra). Run `confab --help` or `confab <command> --help` at any time for the canonical, locally-installed reference. This page is organized by what you'd actually use each command for.

## Lifecycle

| Command | What it does |
|---------|--------------|
| `confab setup --backend-url <url>` | One-command onboarding: auth + wire up sync + install bundled skills for every detected provider. See [Overview](/cli/overview/#setup). |
| `confab status` | Print backend auth state (and whether sync is disabled), then per provider: whether its CLI is on `PATH`, whether hooks are installed or outdated, and which skills are installed. |
| `confab login --backend-url <url>` | Just the auth step (device-code flow, or `--api-key` to skip). `--name` names the API key (default: hostname). |
| `confab logout` | Remove the stored top-level API key. Per-config-dir backend bindings are kept; to stop syncing, use `confab disable`. |
| `confab update [--check]` | Install the latest CLI release. `--check` only reports whether one is available. |
| `confab autoupdate [enable\|disable]` | Turn automatic updates on or off. With no argument, print the current setting. |
| `confab disable` | Stop syncing on this machine: pause automatic sync and stop every running sync daemon. Hooks, skills, and credentials stay installed, and `save`, `session`, and `retro` keep working. |
| `confab enable` | Resume automatic sync after `confab disable`, starting with the next agent session or prompt. `confab setup` also re-enables sync. |
| `confab uninstall [--yes]` | Undo `confab setup`: disable sync and remove Confabulous Code's hooks, plugin, and skills from every supported provider, including config dirs set up with `--config-dir`. Keeps `~/.confab` and the `confab` binary. Asks for confirmation; `--yes` skips it (required when stdin isn't a terminal). |
| `confab version` | Print the version, commit, and build date. |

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
| `confab sync start` | Alias for `confab hook session-start`. Reads hook JSON on stdin, so it isn't for interactive use. |
| `confab sync stop` | Alias for `confab hook session-end`. Reads hook JSON on stdin, so it isn't for interactive use. |

## Sessions

| Command | What it does |
|---------|--------------|
| `confab list` | List sessions on this machine for every detected provider, joined with those uploaded to your backend. Filter with `--provider` and `--since`/`-s` (e.g. `2w`, `12h`); `--local` skips the backend; `--wide` shows full IDs and longer titles. |
| `confab save --provider <name> <session-id>...` | Manually upload sessions by their provider-internal ID, or the LOCAL ID prefix `confab list` shows. Useful for backfilling sessions that ran before hooks were installed. For Codex, `save` performs the same tree walk-up as the hook, so passing any subagent UUID syncs the whole tree. |
| `confab session download <id> [--output-dir <dir>]` | Download the raw JSONL transcript files for an uploaded session. `--output-dir` writes every file (transcript and agents) to a directory. |
| `confab session list-files <id>` | List transcript-file metadata for an uploaded session. |

## Retro

| Command | What it does |
|---------|--------------|
| `confab retro <session-id> [--output-dir <dir>]` | Fetch the condensed transcript plus structured metadata for retrospective analysis. Normally invoked by the `/retro` skill. Accepts `--provider` and `--config-dir` to target a non-default backend. |

## Utilities

| Command | What it does |
|---------|--------------|
| `confab install [--dest <dir>]` | Copy the running `confab` binary into `~/.local/bin/`, or `--dest` (manual alternative to the install script). |
| `confab redaction-test <file>` | Test your current redaction rules against a sample transcript file before they affect real uploads. |

## Flags shared across commands

- `--backend-url` — required on `setup` and `login`, which store it. Other commands that hit the backend (`save`, `retro`, `session ...`) take no `--backend-url`; they use the stored backend, or the one bound to `--provider`/`--config-dir`.
- `--api-key` — bypass the device-login flow for `setup` / `login`.
- `--provider <claude-code|codex|opencode|cursor>` — disambiguate which provider a command targets. Defaults vary per command: `setup`, `list`, `hooks add`, and `skills add` default to every detected provider; `hooks remove` and `skills remove` to every provider; `save` and `skills show` require it; `hook` defaults to `claude-code`. On `session` and `retro`, it picks the backend bound to that provider (default: the top-level backend).
- `--config-dir <dir>` — on `setup`, install into a non-default provider config dir and bind it to the given backend rather than the global default. On `save`, `retro`, `session`, and `skills show`, target the backend bound to that dir. Requires `--provider`; Claude Code only. See [Multiple backends](/providers/claude-code/#multiple-backends).
