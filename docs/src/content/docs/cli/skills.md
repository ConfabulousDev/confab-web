---
title: Skills
description: Bundled slash commands installed by confab setup — /retro.
---

`confab setup` ships one **bundled skill** — a slash command installed into every detected provider, which you invoke from inside an active session. It's pre-wired to talk to the backend you authed against during setup, so there's no extra config.

## How skills are installed

When you run `confab setup`, the CLI:

1. Auto-detects which providers are installed (see [Setup](/cli/overview/#setup)).
2. For each detected provider, writes the skill's `SKILL.md` into the provider's skills directory:
   - Claude Code: `~/.claude/skills/<skill>/SKILL.md`
   - Codex: `~/.codex/skills/<skill>/SKILL.md`
   - OpenCode: `~/.config/opencode/skills/<skill>/SKILL.md`
   - Cursor: `~/.cursor/skills/<skill>/SKILL.md`
3. If the existing file differs from the bundled one, backs it up to `SKILL.md.bak` (replacing any earlier backup) before overwriting it.

The installed `SKILL.md` is a short stub: it tells the agent to run `confab skills show <skill> --provider <name>` for the full instructions, so they always match your installed confab version. Every session start refreshes the stub.

You can install or remove skills manually with `confab skills add` / `confab skills remove` (see [Commands](/cli/commands/#skills)).

The bundled skill is:

## `/retro` — Session retrospective

Fetches and discusses a session you (or a teammate) ran earlier. Useful for reviewing what happened, extracting learnings, or critiquing the approach.

Three things `/retro` is good for:

- **Replay your own work.** Pull a previous session's condensed transcript into a fresh agent so you can pick up where you left off, even days later.
- **Learn from teammates.** Load a teammate's session — even one run in a different provider — and reference how they solved a tricky problem.
- **Synthesize a reusable skill.** When a session captures a workflow worth keeping, ask the agent to distill it into a skill for your provider on the spot.

### Usage

Inside a fresh session of any supported provider:

```
/retro <session-id> [optional question or focus]
```

`<session-id>` is the ID shown on your Confabulous Code dashboard. The optional trailing text steers the discussion.

The agent:

1. Calls `confab retro` to fetch the condensed transcript plus structured metadata into a new temporary directory.
2. On Claude Code and Codex, looks for the session's local raw transcript, which adds tool inputs and outputs the condensed view leaves out. On Cursor and OpenCode, or when no local copy exists, it downloads the raw files with `confab session download` when it needs them.
3. Summarizes the session conversationally — what happened, key outcomes, cost, duration, model.
4. If you supplied a question or focus area, answers it; otherwise opens up to general discussion.

### Under the hood

```bash
confab skills show retro --provider <name>   # the full instructions; the installed stub runs this
confab retro --provider <name> <session-id>
```

`confab retro` writes two files, `response.json` (session metadata) and `transcript.xml` (the condensed transcript), to a new temporary directory, or to `--output-dir <dir>`, and prints their paths on stderr. The instructions from `confab skills show retro` teach the agent how to use them.

## Customizing or replacing skills

Bundled skill files are managed by confab: `confab setup`, `confab skills add`, and every session start rewrite them, so in-place edits don't stick (the previous file is kept as `SKILL.md.bak`). To change how `/retro` behaves, write your own skill under a different name, starting from the output of `confab skills show retro --provider <name>`.

To author entirely new skills for your team's workflow, drop a `SKILL.md` into the provider's skills directory under its own name — Confabulous Code only manages its bundled skills.
