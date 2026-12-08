---
title: Per-session analytics
description: Cost, tokens, duration, and tool usage for a single session.
---

Every session in Confabulous Code has an analytics summary surfaced alongside the transcript. The summary panel renders one card per dimension; together they answer "what did this session cost, how long did it take, and what did it do?"

## What it shows

Cards appear in this order. A card with nothing to show (no tool calls, no subagents, no redactions) is hidden.

- **Smart recap** — an AI-generated summary of what the session accomplished, with suggestions. See [Smart recap](/features/smart-recap/).
- **Tokens** — input, output, and cache token totals per model, with estimated USD cost from current model pricing.
- **Session** — message counts, duration, models used, and compaction stats.
- **Conversation** — user and assistant turns, average response time, token speed, and utilization.
- **Code activity** — files read and modified, lines added and removed, searches, and the languages of the files touched. File counts are distinct files: a file edited 30 times counts once, including when a subagent touched it too. Languages count distinct files per language; extensions with no known language are grouped under "other". OpenCode sessions still count every file tool call.
- **Tools** — every tool the agent invoked, with success and error counts.
- **Agents and skills** — subagent and skill invocations, broken down by type.
- **Workflows** — one row per workflow run, with agent count, tokens, cost, and duration.
- **Redactions** — counts of secrets redacted from the transcript, by type.

Some providers record less data, so a few cards show less for them. See the [provider pages](/providers/claude-code/) for details.

## How it's computed

Cards are computed in the background after each sync, and on view if they're stale. The computation is deterministic and makes no LLM calls; the numbers come straight from the structured session data the CLI uploads. Smart recap is the exception: it calls an LLM.

There is one model pricing table, served by the backend and fetched by the web app at startup, so cost is computed from the same rates everywhere. Rates are flat per model — they do not vary by session date — and a self-hosted backend picks up new prices without a redeploy.

## Related

- [Organization analytics](/features/organization-analytics/) rolls the same numbers up across every user in your instance.
- [Smart recap](/features/smart-recap/) layers an LLM-generated narrative summary on top of the structural analytics.
