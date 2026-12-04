---
title: Sessions
description: Browse, search, and inspect every session you've ever run.
---

The **Sessions** page lists every session you own or have access to, with filters for provider, repo, owner, date range, and more.

Admins also get a **Mine & shared** / **All sessions** toggle. **All sessions** lists every session on the instance; opening one shows a read-only, redacted view marked **Viewing as admin**. See [Admin access](/features/sharing/#admin-access).

## Session viewer

Clicking a session opens a three-pane view:

- **Summary** — analytics cards (cost, tokens, tools, conversation shape).
- **Transcript** — the full conversation, rendered with collapsible tool calls. For Claude Code sessions, subagents get their own tabs under the transcript; see [Subagents](/providers/claude-code/#subagents).
- **Smart Recap** — AI-generated summary of what the session accomplished.

## Filters

- **Provider** — Claude Code, Codex, Cursor, OpenCode.
- **Repo** — forks roll up to their upstream root automatically.
- **Owner** — who ran the session.
- **Date range**.
- **Free-text search** — full-text over transcripts.

## Sharing

See [Sharing](/features/sharing/) for the per-session sharing model.
