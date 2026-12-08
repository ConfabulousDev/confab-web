---
title: Cursor
description: How Confabulous Code parses, analyzes, and displays Cursor agent sessions.
---

Confabulous Code has first-class support for [Cursor](https://cursor.com) agent sessions. Cursor records a slimmer transcript than other providers, so a few cards behave differently — this page describes exactly what Confabulous Code reads and what it cannot.

## How it syncs

`confab setup` detects Cursor when `cursor-agent` is on your `PATH` or `~/.cursor` exists, so Cursor IDE-only users are covered too. It installs `sessionStart`, `sessionEnd`, `preToolUse`, and `postToolUse` hooks into `~/.cursor/hooks.json` (see [How sync works](/cli/overview/#how-sync-works)); the tool-use hooks also drive [PR linking](/features/pr-linking/).

## What gets parsed

- Conversation history: user and assistant text from the main agent thread.
- Tool **calls** — the tool name plus a one-line summary of its input.
- File reads and edits, inferred from those tool calls.

Cursor's agent transcript records tool **inputs only**, so there are no tool **outputs** to display. Confabulous Code shows each tool call and its arguments, but not the result the tool returned.

Cursor hides some scaffolding in its own UI and writes a bare `[REDACTED]` placeholder into the transcript instead; Confabulous Code strips that on-disk placeholder so transcripts read cleanly. This is Cursor's own scaffolding, not a redacted secret — it is unrelated to the `[REDACTED:TYPE]` markers the confab CLI writes when it scrubs secrets on other providers.

## Analytics cards

Each Cursor session produces the same provider-agnostic cards as every other provider:

- **Tools** — which tools were called and how often, using Cursor's own tool names (`Read`, `Grep`, `Glob`, `SemanticSearch`, `StrReplace`, `Write`, `Shell`, `Delete`, `WebSearch`, `AskQuestion`, `Task`).
- **Conversation** — turn structure and message counts. Cursor's transcript has no per-message timestamps, so per-turn timing and assistant utilization can't be computed; the card shows only the metrics it can derive (user prompts) plus a short note explaining why the timing rows are absent.
- **Code activity** — distinct files read and modified, lines added and removed, searches, and language breakdown, derived from Cursor's file tool calls. A file edited several times counts once.
- **Agents & skills** — subagent (Task) invocations, plus activity aggregated from subagent threads; see [Subagents](#subagents) below.
- **Session** — high-level session metadata.

There is no **Tokens** or **Cost** card for Cursor — see [Tokens and cost](#tokens-and-cost).

## Tokens and cost

**Per-session token counts and cost are not available for Cursor sessions.** This is a limitation of the data Cursor stores locally, not a gap Confabulous Code can backfill:

- Cursor meters tokens server-side. The local agent transcript Confabulous Code ingests has no usable token counts — Cursor staff have confirmed the local `tokenCount` value is best-effort and unreliable.
- Cursor billing is subscription and usage-pool based, so there is no per-message dollar figure to attribute to a session.

Instead of hiding the Tokens card or showing misleading zeros, Confabulous Code shows an info callout on the Session Summary tab and **"Not available"** placeholders (with tooltips) on token and cost rows. The session list cost column shows an em dash rather than `$0.00`, and the Transcript tab has no **Show cost breakdown** toggle. On Trends, when Cursor sessions are in the selected window, the Tokens & Cost card shows the same unavailable state for Cursor's section and an ⓘ caveat on the card title.

Real Cursor cost analytics, sourced from Cursor's Dashboard / Admin API, are planned as future work — they are not part of this release.

## Model

Cursor's agent transcript does not record a per-message model identifier, so Confabulous Code does not show a model for Cursor sessions yet. Model attribution is planned for a future release.

## Subagents

Cursor spawns subagents into separate transcript files. Confabulous Code uploads and parses those subagent files and **aggregates their activity into the parent session**: tool calls, code activity, agent invocations, and search text all include the subagents' work.

Some cards stay main-thread only by design, so they reflect what you actually saw in the session:

- **Conversation** turn counts, message counts, session duration, and model reflect the **main thread** — subagents run within the main session, so they don't widen these.
- The **transcript pane** shows the main thread only; subagent threads contribute to the cards and to search, but are not rendered as separate transcript rows.

Because subagent text feeds the search index, searching for a phrase that appears only inside a subagent will still match the session.

## Deep links

Every Cursor transcript row (prompt, reply, or tool call) has a copy-link button, as in other providers. The link opens the session's Transcript tab, scrolls to that row, and highlights it. If your filters hide that kind of row, opening the link turns all row kinds back on so the row shows.

A copied link keeps working while a live session syncs. Cursor's transcript has no message ids, so a row's link is based on its position in the transcript. Cursor only appends to the transcript, so new messages never move earlier rows.

Subagent threads have no transcript rows (see [Subagents](#subagents)), so you can't link to a subagent's messages.

## Other supported providers

Confabulous Code treats every provider as a first-class citizen. [Claude Code](/providers/claude-code/), [Codex](/providers/codex/), and [OpenCode](/providers/opencode/) are also supported today. New providers slot into the same sync, storage, and analytics pipeline.
