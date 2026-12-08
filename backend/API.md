# Confab Backend API Reference

This document describes the backend API surface for the Confab web application. It is intended for engineers (and AI coding agents) working on the frontend or CLI.

## Authentication

Endpoints use one of four authentication modes. Each endpoint section below names the mode it requires.

### 1. API Key Authentication (CLI)
Used by CLI tools. All CLI requests include these headers:
```
Authorization: Bearer cfb_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
User-Agent: confab/1.2.3 (darwin; arm64)
```

The `User-Agent` header includes CLI version, OS, and architecture.

### 2. Session Cookie Authentication (Web)
Used by the web frontend. Session cookie (`confab_session`) is set after OAuth or password login. CSRF protection is provided automatically via Fetch metadata validation (no token required). Requests without a valid session get `401`.

### 3. Session Cookie or API Key
A few endpoints shared by the CLI and the web UI accept either credential (see [Session Cookie or API Key](#session-cookie-or-api-key)). If the request carries `Authorization: Bearer`, the API key is the only credential considered: an invalid key is `401 Invalid API key` and a deactivated account's key `403 Account deactivated`, even when a valid session cookie is also sent. A bad key never falls back to the cookie, anonymous access or the demo identity. CSRF validation runs only for requests without a Bearer header, which are exactly the cookie-authenticated ones.

### 4. Optional Authentication (Canonical Session Access)
Canonical session reads (see [Canonical Session Access](#canonical-session-access-optional-auth)) resolve the caller in this order: API key, then session cookie, then demo auto-impersonation (when `DEMO_IDENTITY_EMAIL` is set), then anonymous. If the request carries `Authorization: Bearer`, the API key is the only credential considered: an invalid key is `401 Invalid API key` and a deactivated account's key `403 Account deactivated`, even when a valid session cookie is also sent. A bad key never falls back to the cookie, anonymous access or the demo identity. Anonymous callers reach only public shares. When `ALLOWED_EMAIL_DOMAINS` is set, anonymous requests get `401` instead.

## Base URL

All API endpoints are prefixed with `/api/v1` unless otherwise noted.

---

## CLI Endpoints (API Key Auth)

### Validate API Key
```
GET /api/v1/auth/validate
Authorization: Bearer <api_key>
```

**Response:**
```json
{
  "valid": true,
  "user_id": 123,
  "email": "user@example.com",
  "name": "User Name"
}
```

---

### Sync Init
Initialize or resume a sync session.

```
POST /api/v1/sync/init
Authorization: Bearer <api_key>
Content-Type: application/json
```

**Request (recommended):**
```json
{
  "provider": "claude-code",
  "external_id": "session-uuid",
  "transcript_path": "/path/to/transcript.jsonl",
  "metadata": {
    "cwd": "/working/directory",
    "git_info": { ... },
    "hostname": "macbook.local",
    "username": "jackie"
  }
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `provider` | string | No | Agent that produced the session: `"claude-code"`, `"codex"`, `"opencode"`, or `"cursor"`. **Omit the field to default to `"claude-code"`** (preserves backward compatibility with older CLIs). An explicit empty string returns 400. Any other value returns 400. |
| `external_id` | string | Yes | Unique session identifier (UUID from the originating agent) |
| `transcript_path` | string | Yes | Path to transcript file on user's machine |
| `metadata` | object | No | Session metadata (see below) |
| `metadata.cwd` | string | No | Current working directory |
| `metadata.git_info` | object | No | Git repository metadata. See [`git_info` fields](#git_info-fields). |
| `metadata.hostname` | string | No | Client machine hostname |
| `metadata.username` | string | No | OS username of the client |

Session uniqueness is `(user_id, provider, external_id)`. The same `external_id` may exist under different providers without colliding.

Re-initializing an existing session updates its metadata, but an omitted or empty `metadata.cwd`, `metadata.hostname` or `metadata.username`, or an omitted `metadata.git_info`, leaves the stored value unchanged (a client cannot clear them). On first init, an empty `cwd`, `hostname` or `username` is stored as null.

##### `git_info` fields

The `git_info` object is stored as JSONB and passed through verbatim, but the
backend validates and consumes a known subset. Unknown fields are preserved
silently. Fields:

| Field | Type | Description |
|-------|------|-------------|
| `repo_url` | string | Canonical repo URL (typically `remote.origin.url`). Owner/repo is extracted from this for the repo filter. |
| `branch` | string | Current branch (e.g. `main`). |
| `commit_sha` | string | Optional commit SHA at session start. |
| `commit_message` | string | Optional commit subject line. |
| `author` | string | Optional commit author. |
| `is_dirty` | bool | Optional working-tree-dirty flag. |
| `remotes` | array | Optional list of git remotes (CF-494). Max 50 entries. Each entry: `name` (string, ≤256 bytes, required, non-empty), `fetch_url` (string, ≤2048 bytes), `push_url` (string, ≤2048 bytes). At least one of `fetch_url`/`push_url` must be non-empty per entry. Malformed entries return 400. |
| `tracking_remote` | string | Optional name of the entry in `remotes` that points to the upstream (CF-494). Max 256 bytes. When set and resolvable, the backend resolves the upstream live at read time (`db.RepoRootExpr`) so it's shown in the repo filter instead of the fork (CF-510). Stored verbatim in `git_info`; nothing is precomputed. |

**Deprecated fields (backward compatibility):**

The following top-level fields are deprecated but still supported for backward compatibility with older CLI versions. When both top-level and `metadata` fields are provided, `metadata` takes precedence.

| Field | Type | Description |
|-------|------|-------------|
| `cwd` | string | *Deprecated:* Use `metadata.cwd` instead |
| `git_info` | object | *Deprecated:* Use `metadata.git_info` instead |

**Response:**
```json
{
  "session_id": "uuid",
  "provider": "claude-code",
  "files": {
    "transcript.jsonl": { "last_synced_line": 150 },
    "agent.jsonl": { "last_synced_line": 42 }
  }
}
```

| Field | Type | Description |
|-------|------|-------------|
| `session_id` | string | Backend UUID for this session |
| `provider` | string | The resolved provider — echoes the request value, or `"claude-code"` if the request omitted it |
| `files` | object | Map of file_name to current sync state |

---

### Sync Chunk
Upload a chunk of lines for a file.

```
POST /api/v1/sync/chunk
Authorization: Bearer <api_key>
Content-Type: application/json
Content-Encoding: zstd  (optional, for compressed payloads)
```

**Request:**
```json
{
  "session_id": "uuid",
  "file_name": "transcript.jsonl",
  "file_type": "transcript",
  "first_line": 151,
  "lines": ["line 151 content", "line 152 content", ...],
  "metadata": {
    "git_info": { ... },
    "summary": "Session summary text",
    "first_user_message": "First user message",
    "codex_rollout": {
      "thread_uuid": "uuid",
      "parent_thread_uuid": "uuid",
      "rollout_path": "/home/user/.codex/sessions/rollout-...jsonl",
      "cwd": "/home/user/project",
      "model": "gpt-5",
      "source": "codex-cli",
      "thread_source": "...",
      "agent_path": "...",
      "agent_role": "...",
      "agent_nickname": "..."
    }
  }
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `session_id` | string | Yes | UUID from sync/init response |
| `file_name` | string | Yes | Name of the file being synced |
| `file_type` | string | Yes | `"transcript"`, `"agent"`, or `"workflow_journal"` (see [Workflow files](#workflow-files) below) |
| `first_line` | int | Yes | Line number of first line (1-indexed, must be contiguous) |
| `lines` | string[] | Yes | Array of line contents |
| `metadata` | object | No | Optional metadata (only processed for transcript files) |
| `metadata.git_info` | object | No | Git repository metadata. See [`git_info` fields](#git_info-fields). |
| `metadata.summary` | string | No | Session summary (nil=don't update, ""=clear) |
| `metadata.first_user_message` | string | No | First user message (nil=don't update, ""=clear). For **cursor** sessions the value is unwrapped from its `<user_query>…</user_query>` envelope before validation/storage so the session-list title shows the human prompt, not the raw tags; a value with no envelope is stored verbatim, and an empty query is dropped (leaves the existing title unchanged). See [Cursor Metadata](#cursor-metadata) below. For **codex** sessions an omitted field is derived server-side from the chunk's own lines — see [Codex first user message](#codex-first-user-message) below. |
| `metadata.latest_message_at` | string (RFC3339) | No | Explicit latest-message timestamp for providers whose transcript lines carry none (cursor). When present on a transcript chunk, it advances `session.last_message_at` the same way per-line timestamp extraction does for other providers. Values more than 48h in the future are silently dropped (the chunk still returns 200) to prevent sort-order abuse; `last_message_at` is left unchanged. Ignored for providers that already extract per-line timestamps. See [Cursor Metadata](#cursor-metadata) below. |
| `metadata.created_at` | string (RFC3339) | No | Explicit session creation time, the start anchor for estimating a cursor session's duration (cursor lines carry no per-line timestamp). When present and earlier than the session's current `first_seen`, it lowers `first_seen` to refine the start anchor; a later value never raises it. Values more than 48h in the future are silently dropped (chunk still returns 200). Ignored for providers that already extract per-line timestamps. See [Cursor Metadata](#cursor-metadata) below. |
| `metadata.model` | string | No | Model that produced a cursor session (the cursor JSONL has no model field). On a cursor transcript chunk a non-empty value is persisted (first non-empty wins) and surfaced as `cards.session.models_used`. Length capped at 255. See [Cursor Metadata](#cursor-metadata) below. |
| `metadata.codex_rollout` | object | No | Codex rollout sidecar metadata (codex sessions only). See [Codex Rollout Metadata](#codex-rollout-metadata) below. |

**Response:**
```json
{
  "last_synced_line": 175
}
```

**Notes:**
- Chunks must be contiguous (no gaps or overlaps with previous chunks)
- Max 30,000 chunks per file
- Request body supports zstd compression

**Ownership errors:** `403 Access denied` when the session exists but belongs to another user; `404 Session not found` when it is missing or `session_id` is not a UUID. The 403 is the CLI's re-auth signal; see [Ownership errors](#ownership-errors).

#### Workflow files

Claude **workflow** subagents (the `Workflow` tool) write their transcripts and a
run journal under a path-encoded `file_name`. The CLI uploads them with these
exact names so the run grouping (`<runId>`) is recoverable from the path alone:

| `file_name` | `file_type` | Parsed? | Analytics |
|-------------|-------------|---------|-----------|
| `subagents/workflows/<runId>/agent-<id>.jsonl` | `agent` | yes (transcript) | tokens attributed to the session, no double count |
| `subagents/workflows/<runId>/journal.jsonl` | `workflow_journal` | status only | excluded from token/transcript compute; parsed for per-agent success in the Workflows card (`cards.workflows`) |

- Slashes in `file_name` are permitted (they become extra S3 key segments). Read
  them back via the [file read endpoint](#download-session-file) with the
  `file_name` query parameter URL-encoded.
- `workflow_journal` is stored and surfaced in the session `files[]` API but is
  never Claude-parsed and never contributes to analytics.
- A backend's support for these files is discoverable via
  [`GET /api/v1/capabilities`](#capabilities); older backends omit that endpoint,
  and the CLI then skips workflow uploads.

#### Codex first user message

Codex sessions never carry a `summary` (a Claude-only concept), so their
visibility in the session list — and their inclusion in Trends and
cost-by-model — rests entirely on `first_user_message`. When a codex
**transcript** chunk with `first_line: 1` arrives **without**
`metadata.first_user_message`, the backend derives the value from the chunk's
own lines instead of leaving the column NULL:

- Read from the `event_msg` stream only, in both wire shapes Codex has emitted:
  `payload.type: "user_message"` (CLI <= 0.130.0) and `payload.type:
  "item_completed"` wrapping an `item.type: "UserMessage"` (CLI >= 0.149.1).
  The user-role `response_item` stream is never read — it carries injected
  context (`<environment_context>`, `AGENTS.md`), not the human prompt.
- The first derivable line in the chunk wins; later user messages are ignored.
- A client-supplied `metadata.first_user_message` always wins verbatim, and its
  presence suppresses derivation entirely.
- Derivation runs on the first chunk only (`first_line: 1`). Sessions whose
  first chunk was uploaded before this behavior existed keep a NULL column.
- An underivable or whitespace-only result leaves the column NULL — never an
  empty-string title.
- A derived value longer than the 8192-byte column limit is truncated on a rune
  boundary rather than rejected (client-supplied values over the limit are still
  a 400).
- The stored JSONL is unchanged; this is read-side interpretation only.

#### Codex Rollout Metadata

When the session's provider is `codex`, each chunk may carry a `codex_rollout`
sub-block that registers the chunk's thread (root or child subagent) in a
metadata sidecar table (`codex_rollouts`). Child rollouts still upload their
content under the **root's hosted session and file**; this block records the
parent-child tree shape and per-thread metadata.

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `thread_uuid` | string | Yes | UUID identifying the thread. Required, must be a valid UUID. |
| `parent_thread_uuid` | string | No | UUID of the parent thread. Omit for root rollouts. If provided: must be a valid UUID and must not equal `thread_uuid`, compared as parsed UUIDs (so differently-cased, unhyphenated or braced spellings of the same UUID count as equal). An explicit empty string is rejected. Orphan parents (referencing UUIDs not yet uploaded) are allowed. |
| `rollout_path` | string | Yes | Filesystem path to the Codex rollout JSONL on the CLI host. ≤ 8192 bytes. |
| `cwd` | string | No | Working directory. ≤ 8192 bytes. |
| `model` | string | No | Model name. ≤ 255 bytes. |
| `source` | string | No | Producer label. ≤ 64 bytes. |
| `thread_source` | string | No | Origin label for the thread. ≤ 255 bytes. |
| `agent_path` | string | No | Agent definition path (subagents only). ≤ 8192 bytes. |
| `agent_role` | string | No | Agent role (subagents only). ≤ 255 bytes. |
| `agent_nickname` | string | No | Agent display name. ≤ 255 bytes. |

**Validation errors (400):**
- `codex_rollout` on a non-codex session
- Missing or invalid `thread_uuid`
- Invalid `parent_thread_uuid` (empty string when set, malformed UUID, the same UUID as `thread_uuid` in any spelling)
- Missing `rollout_path`
- Any field exceeding its length limit

**Idempotency:**
- Repeated upserts (same chunk re-sent, or block included on chunks 1, 2, 3, …) produce a single row.
- **First-write-wins on `parent_thread_uuid`**: once set, never overwritten. A `nil → set` transition is allowed; a `set → different value` is silently preserved as the original.
- Other free-form fields: a non-empty incoming value overwrites the stored value; an empty incoming value preserves the stored non-empty value.

**Cascade behavior:** Deleting the hosted session or the owning user removes the row via `ON DELETE CASCADE`.

#### Cursor Metadata

Cursor agent-transcript JSONL (uploaded from
`~/.cursor/projects/<path>/agent-transcripts/<session-id>.jsonl`) is **not**
Claude Code JSONL: its conversation lines carry no top-level
`timestamp`/`uuid`/`usage`/`model` fields, and tool-use blocks have no `id`.
Two chunk-metadata fields exist specifically so the CLI can supply the timing
and model signals that the transcript lines lack:

| Field | Source on the CLI host | Backend behavior |
|-------|------------------------|------------------|
| `latest_message_at` (RFC3339) | `~/.cursor/chats/<workspace-hash>/<session-id>/meta.json` → `updatedAtMs` (ms → RFC3339) | Advances `session.last_message_at`. Omit when `meta.json` is absent; `last_message_at` stays NULL until a later chunk carries one. Cursor performs **no** per-line timestamp extraction. |
| `created_at` (RFC3339) | same `meta.json` → `createdAtMs` (ms → RFC3339) | Start anchor for estimating session **duration** (`DurationMs` = end − start, where start = `created_at` ?? `first_seen`, end = `last_message_at` ?? `last_sync_at`). Stored by lowering `session.first_seen` when `created_at` is earlier (never raised). Omit when `meta.json` is absent — `first_seen` (set at session init) remains the start anchor. Per-row estimated timestamps for transcript display are interpolated **frontend-side** from these bounds; the stored JSONL is never mutated. |
| `model` | `~/.cursor/.../state.vscdb` → `composerData.modelConfig.modelName`, joined by `composerId == <session-id>` (best-effort; `state.vscdb` is a rotating cache, so the model may be absent for older sessions) | On a transcript chunk a non-empty value is persisted into the `cursor_session_meta` sidecar (PK `session_id`, **first non-empty model wins** — a later chunk never clobbers the first recovered name). The analytics step reads it back so `cards.session.models_used` is `[<model>]`. Absent → no row → `models_used` stays `[]` (never an invented model). Length capped at 255 (over-length → 400). |
| `first_user_message` | first user transcript line (Cursor wraps it in a `<user_query>…</user_query>` envelope) | Unwrapped to the human prompt before validation/storage so the session-list title is clean (the same `<user_query>` extraction the transcript pane, search index, and smart-recap apply). A value with no envelope is stored verbatim; an empty query is dropped. |

**meta.json ↔ transcript correlation:** `meta.json` is keyed by a Cursor
**workspace hash** (`~/.cursor/chats/<hash>/<session-id>/`), while transcripts
live under a **sanitized project path**
(`~/.cursor/projects/<path>/agent-transcripts/<session-id>/`). The CLI must
correlate the two **by session-id**.

Cursor sessions accept the main transcript (`file_type=transcript`) and subagent
transcript files (`subagents/<id>.jsonl`, uploaded as `file_type=agent`). The
backend parses subagent files with the same line envelope as the main thread and
aggregates their tool/code/agent activity and search text into the parent
session; the conversation card, session counts, duration, and `models_used` stay
main-thread only. Subagent files do not advance the session's `last_message_at`.

---

### Sync Event
Record a session lifecycle event.

```
POST /api/v1/sync/event
Authorization: Bearer <api_key>
Content-Type: application/json
```

**Request:**
```json
{
  "session_id": "uuid",
  "event_type": "session_end",
  "timestamp": "2024-01-15T10:30:00Z",
  "payload": { ... }
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `session_id` | string | Yes | UUID from sync/init response |
| `event_type` | string | Yes | Currently only `"session_end"` |
| `timestamp` | string | Yes | ISO 8601 timestamp |
| `payload` | object | No | Event-specific payload |

**Response:**
```json
{
  "success": true
}
```

**Ownership errors:** `403 Access denied` when the session belongs to another user; `404 Session not found` when it is missing or `session_id` is not a UUID. See [Ownership errors](#ownership-errors).

---

### Update Session Summary

```
PATCH /api/v1/sessions/{external_id}/summary
Authorization: Bearer <api_key>
Content-Type: application/json
```

**Request:**
```json
{
  "summary": "New summary text"
}
```

**Response:**
```json
{
  "status": "ok"
}
```

**Ownership errors:** `403 Access denied` when `external_id` exists only under other users (the existence probe is deliberately cross-user, since two users can share an `external_id`); `404 Session not found` when no session has it. See [Ownership errors](#ownership-errors).

---

## External API Endpoints (API Key Auth)

Machine-consumable endpoints for external tooling (local AI, scripts, integrations). These use API key authentication and have a dedicated rate limiter (30 req/s, burst 60).

### Condensed Transcript (by UUID)

Returns a condensed, AI-readable transcript for a session. Uses the canonical access model — owner, recipient share, system share, and public share all grant access.

```
GET /api/v1/sessions/{id}/condensed-transcript
Authorization: Bearer <api_key>
```

**Query Parameters:**
| Parameter  | Type   | Required | Description |
|-----------|--------|----------|-------------|
| `max_chars` | int  | No       | Maximum character limit for the transcript. Truncates from the beginning, keeping the end (resolution) of the session. Preserves complete XML element boundaries. |

**Response:**
```json
{
  "metadata": {
    "session_id": "uuid",
    "external_id": "cli-session-id",
    "title": "Session title",
    "repo": "org/repo",
    "branch": "main",
    "first_seen": "2025-01-01T00:00:00Z",
    "last_sync_at": "2025-01-01T01:00:00Z",
    "total_lines": 500,
    "estimated_cost_usd": 0.42,
    "smart_recap": {
      "recap": "Summary of the session...",
      "went_well": ["Efficient debugging"],
      "went_bad": ["Missed edge case"],
      "human_suggestions": ["Add more tests"],
      "environment_suggestions": [],
      "default_context_suggestions": [],
      "computed_at": "2025-01-01T01:05:00Z"
    },
    "analytics": { }
  },
  "transcript": "<transcript>\n<user id=\"1\">\nHello\n</user>\n<assistant id=\"2\">\nHi there!\n</assistant>\n</transcript>"
}
```

`metadata.title` follows the session list's precedence (`custom_title` > `suggested_session_title` > `summary` > `first_user_message`, skipping empty strings); `""` when none is set. `metadata.repo` is the `owner/repo` extracted from the session's git remote (HTTPS, SSH or `ssh://` remotes, with or without `.git` and trailing slashes). `metadata.repo` and `metadata.branch` are omitted when the session has no repo URL or branch respectively.

`metadata.analytics` is the cached `cards` map from `GET /api/v1/sessions/{id}/analytics` (no computation is triggered); it is omitted when no cards are cached. It has no flat `tokens` card: token usage is in `analytics.tokens_v2`. `metadata.estimated_cost_usd` is `tokens_v2.total_cost_usd` as a number. It is omitted when the session has no cached `tokens_v2` card with provider data, i.e. for token-less and Cursor sessions, rather than reading as `0`.

**Access rules:** Follows the canonical access model (CF-132). Owner always has access. Recipient shares, system shares, and public shares also grant access, and so does admin status (`SUPER_ADMIN_EMAILS` or `users.is_admin`, read-only and redacted). The `SHARE_ALL_SESSIONS_TO_AUTHENTICATED` env var (on-prem) is respected.

**Error responses:**
- `400` — Invalid `max_chars` value
- `401` — Missing or invalid API key
- `404` — Session not found or no access
- `404` — No transcript available (session has no sync files)

---

### List Session Files

Returns the list of transcript files (main transcript + agent files) for a session.

```
GET /api/v1/sessions/{id}/files
Authorization: Bearer <api_key>
```

**Response:**
```json
{
  "files": [
    {
      "file_name": "transcript.jsonl",
      "file_type": "transcript",
      "last_synced_line": 150,
      "updated_at": "2026-03-28T12:00:00Z"
    },
    {
      "file_name": "agent-abc123.jsonl",
      "file_type": "agent",
      "last_synced_line": 42,
      "updated_at": "2026-03-28T12:01:00Z"
    }
  ]
}
```

| Field | Type | Description |
|-------|------|-------------|
| `files[].file_name` | string | File name (e.g., `transcript.jsonl`, `agent-{id}.jsonl`, `subagents/workflows/{runId}/agent-{id}.jsonl`) |
| `files[].file_type` | string | `"transcript"`, `"agent"`, or `"workflow_journal"` (see [Workflow files](#workflow-files)) |
| `files[].last_synced_line` | integer | Number of lines synced for this file |
| `files[].updated_at` | string | ISO 8601 timestamp of last sync |

Uses canonical access model (CF-132) — owner, recipient, system, and public shares. Returns an empty `files` array if the session has no sync files.

**Error responses:**
- `401` — Missing or invalid API key
- `404` — Session not found or no access

### Download Session File

Downloads the full raw JSONL content of a single transcript file.

```
GET /api/v1/sessions/{id}/files/download?file_name=transcript.jsonl
Authorization: Bearer <api_key>
```

**Query Parameters:**
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `file_name` | string | Yes | Name of the file to download (e.g., `transcript.jsonl`) |

**Response:** `text/plain; charset=utf-8` — raw JSONL content (one JSON object per line).

Uses canonical access model (CF-132). Validates the file exists in the session's sync_files before downloading from S3.

**Error responses:**
- `400` — Missing `file_name` query parameter
- `401` — Missing or invalid API key
- `404` — Session not found, no access, or file not found

### List Owned Sessions

Lists the caller's **own** sessions, newest activity first. Used by the confab CLI's `confab list` to join backend sessions with local ones. Unlike the web list (`GET /api/v1/sessions`), it never returns shared sessions, has no `scope=all`, computes no `filter_options`, and applies no listability gate (a synced session with no lines or title still appears). The CLI gates on the [`session_list` capability](#capabilities).

```
GET /api/v1/sessions/owned?provider=codex&since=2026-11-01T00:00:00Z&limit=200
Authorization: Bearer <api_key>
```

**Query Parameters:**
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `provider` | string | No | Comma-separated canonical providers (case-insensitive, e.g. `claude-code,codex`). Legacy `Claude Code` rows match `claude-code`. |
| `since` | string | No | RFC3339 timestamp. Keeps rows with `last_activity_at >= since` (inclusive). Any zone offset is accepted. |
| `cursor` | string | No | Opaque `next_cursor` from the previous page. |
| `limit` | int | No | Page size, 1–500. Default 200. |

**Response:**
```json
{
  "sessions": [
    {
      "id": "uuid",
      "external_id": "cli-session-id",
      "provider": "claude-code",
      "title": "Fix the flaky sync test",
      "last_activity_at": "2026-11-20T12:00:00Z"
    }
  ],
  "has_more": true,
  "next_cursor": "opaque"
}
```

| Field | Type | Description |
|-------|------|-------------|
| `sessions[].id` | string | Session UUID |
| `sessions[].external_id` | string | The agent's session ID |
| `sessions[].provider` | string | Canonical provider (`claude-code`, `codex`, …) |
| `sessions[].title` | string \| null | `custom_title` > `suggested_session_title` > `summary` > `first_user_message`, skipping empty strings; `null` when none is set |
| `sessions[].last_activity_at` | string | `COALESCE(last_message_at, first_seen)`, RFC3339 UTC |
| `has_more` | bool | More rows follow this page |
| `next_cursor` | string | Present only when `has_more` is true |

Ordered by `last_activity_at DESC, id DESC` with a keyset cursor on that pair, so ties on `last_activity_at` paginate without duplicates or gaps.

**Error responses:**
- `400` — Invalid `provider`, `since` (not RFC3339), `cursor`, or `limit` (not an integer in 1–500)
- `401` — Missing or invalid API key (a web session cookie alone is rejected)

---

## Web Endpoints (Session Auth)

Endpoints used by the web dashboard. All require [session cookie authentication](#2-session-cookie-authentication-web) (CSRF enforced via Fetch metadata); a missing or invalid session returns `401`. "Owner" in the Auth column means the caller must own the session; what a non-owner gets is fixed per endpoint, see [Ownership errors](#ownership-errors).

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| `GET` | `/api/v1/me` | Session | Current user, plus onboarding flags `has_own_sessions` and `has_api_keys`, and `is_admin` (`SUPER_ADMIN_EMAILS` or `users.is_admin`). |
| `POST` | `/api/v1/keys` | Session | Create an API key from `{"name": "..."}` (default `"API Key"`). The raw `key` appears only in this response. `409` on a duplicate name or the per-user key limit. |
| `GET` | `/api/v1/keys` | Session | List the caller's API keys (`id`, `user_id`, `name`, `created_at`, `last_used_at`; never the key). |
| `DELETE` | `/api/v1/keys/{id}` | Session | Delete one of the caller's API keys. `204`; `404` if not found; `500` on a database error. |
| `GET` | `/api/v1/sessions` | Session | Cursor-paginated list of sessions visible to the caller, plus filter options. See [List Sessions](#list-sessions). |
| `PATCH` | `/api/v1/sessions/{id}/title` | Session, owner | Set `custom_title` (max 255 bytes after trimming surrounding whitespace; over the limit returns `400` `"Custom title exceeds maximum length of 255 bytes"`), or `null` to revert to the derived title. An empty or whitespace-only string also reverts (stored as `NULL`; the response has no `custom_title`). Returns the updated session detail. |
| `DELETE` | `/api/v1/sessions/{id}` | Session, owner | Delete a session, its stored transcript chunks, and dependent rows (sync files, shares). |
| `POST` | `/api/v1/sessions/{id}/share` | Session, owner | Create a share from `is_public`, `recipients` (required unless public), `expires_in_days`, `skip_notifications`. Emails recipients unless skipped. `403` when `ENABLE_SHARE_CREATION` is off; `429` on the daily share or email quota. |
| `GET` | `/api/v1/sessions/{id}/shares` | Session, owner | List the session's unexpired shares. Each item: `id`, `session_id`, `external_id`, `provider` (canonical), `is_public`, `expires_at`, `created_at`, `last_accessed_at`, and `recipients` (emails; recipient shares only). |
| `GET` | `/api/v1/shares` | Session | List the unexpired shares across all sessions the caller owns, newest first. Each item has the same fields as `GET /api/v1/sessions/{id}/shares` plus `session_title`: the session's display title (custom title, then Smart Recap suggested title, then summary, then first user message, skipping empty values), omitted when the session has none. |
| `DELETE` | `/api/v1/shares/{shareID}` | Session, owner | Revoke a share. `204`; `404` if not found or not the caller's. |
| `DELETE` | `/api/v1/sessions/{id}/github-links/{linkID}` | Session, owner | Remove a GitHub link from a session. `204`. |
| `POST` | `/api/v1/sessions/{id}/analytics/smart-recap/regenerate` | Session, owner | Regenerate the smart recap synchronously and return it in the [session analytics](#get-session-analytics) response shape. `404` when smart recap is disabled; `403` for non-owners or an exhausted recap quota; `409` while a generation is in progress; `500` if the ownership check fails unexpectedly. On success it also releases the worker's `smart_recap` precompute quarantine for the session (see [Release a Precompute Failure](#release-a-precompute-failure)). |
| `POST` | `/api/v1/client-errors` | Session | Log frontend error reports (e.g. transcript schema drift) server-side. Body: `category`, `errors` (1-50 items, each with non-empty `details`), optional `session_id` and `context`. |
| `GET` | `/api/v1/trends` | Session | Aggregated analytics across visible sessions. See [Trends](#trends-aggregated-analytics). |
| `GET` | `/api/v1/org/analytics` | Session | Per-user organization analytics. Registered only when `ENABLE_ORG_ANALYTICS=true`. See [Organization Analytics](#organization-analytics). |
| `GET` | `/api/v1/org/repos` | Session | Repo list for the organization filter. Registered only when `ENABLE_ORG_ANALYTICS=true`. See [List Organization Repos](#list-organization-repos). |

Admin routes under `/api/v1/admin/` use the same session + CSRF chain plus an admin check; see [Admin Endpoints](#admin-endpoints-super-admin-only).

#### Ownership errors

Every owner-only endpoint answers these three cases with a fixed status. Admins get no owner powers here: they see the same statuses as any non-owner.

| Endpoint | Exists, not yours | Missing | Malformed id |
|---|---|---|---|
| `POST /api/v1/sync/chunk` | `403` | `404` | `404` |
| `POST /api/v1/sync/event` | `403` | `404` | `404` |
| `PATCH /api/v1/sessions/{external_id}/summary` | `403` | `404` | n/a |
| `DELETE /api/v1/sessions/{id}` | `403` | `404` | `404` |
| `PATCH /api/v1/sessions/{id}/title` | `403` | `404` | `404` |
| `POST /api/v1/sessions/{id}/analytics/smart-recap/regenerate` | `403` | `404` | `404` |
| `POST /api/v1/sessions/{id}/github-links` | `404` | `404` | `404` |
| `DELETE /api/v1/sessions/{id}/github-links/{linkID}` | `404` | `404` | `404` |
| `POST /api/v1/sessions/{id}/share` | `404` | `404` | `404` |
| `GET /api/v1/sessions/{id}/shares` | `404` | `404` | `404` |
| `DELETE /api/v1/shares/{shareID}` | `404` | `404` | `400` |
| `GET /api/v1/sessions/by-external-id/{external_id}` | `404` | `404` | n/a |

The bodies are `403 Access denied` and `404 Session not found` (`Share not found or unauthorized` for share revoke). A database failure during the check is a `500`.

The `403` on the three CLI sync endpoints is a client contract: the confab CLI daemon re-reads its config and re-initializes on `401`/`403` (how it recovers from an account or API-key switch), but shuts down after three consecutive `404`s. Don't change it to `404` without a CLI release that re-initializes on `404` first. The `404` endpoints never revealed whether another user's session exists, and still don't. Canonical reads have their own rules (see [Canonical Session Access](#canonical-session-access-optional-auth)).

#### `access_type` vocabularies

The session list and the session detail report `access_type` in two different vocabularies. Both are part of the wire format and are kept as is.

| How the caller reached the session | `GET /api/v1/sessions` | `GET /api/v1/sessions/{id}` |
|---|---|---|
| Owns it | `owner` | `owner` |
| Named recipient of a share | `private_share` | `recipient` |
| System share, or any session under `SHARE_ALL_SESSIONS_TO_AUTHENTICATED` | `system_share` | `system` |
| Public share link | not listed | `public` |
| Admin with no owner or share access | `system_share` (with `scope=all`) | `admin` |

When several apply, the list picks `owner` > `private_share` > `system_share`. The detail checks the owner first, then share-all (which returns `system` even for a named recipient), then recipient > system > public shares, then admin.

### List Sessions

Lists the sessions visible to the caller, newest activity first, plus the values for the web dashboard's filter dropdowns. The confab CLI uses [List Owned Sessions](#list-owned-sessions) instead.

```
GET /api/v1/sessions?provider=codex&repo=org/repo&cursor=<next_cursor>
```

**Visibility.** A session is visible when the caller owns it, is a named recipient of an unexpired share, or can see it through an unexpired system share; with `SHARE_ALL_SESSIONS_TO_AUTHENTICATED=true`, every session is visible. `scope=all` (admins only: `SUPER_ADMIN_EMAILS` or `users.is_admin`) lists and builds filter options from every session on the instance, exactly like share-all mode: rows the caller doesn't own carry `access_type: "system_share"` (or `private_share` when the caller is a recipient). Sessions whose owner has been deactivated are omitted from the list and from `filter_options`, except for the owner's own sessions and for an admin's `scope=all` (an admin without `scope=all` doesn't see them either, even with share-all on). With `SHARE_ALL_SESSIONS_TO_AUTHENTICATED=true`, `scope=all` only adds deactivated owners' sessions.

Only listable sessions appear, in the list and in `filter_options`: at least one synced line, and a `summary` or `first_user_message`.

**Query Parameters:**
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `repo` | string | No | Comma-separated `org/repo` values. A session in a fork matches its upstream repo when its git info names a tracking remote pointing there. |
| `branch` | string | No | Comma-separated branch names (exact match). |
| `owner` | string | No | Comma-separated owner emails (case-insensitive). |
| `pr` | string | No | Comma-separated pull request numbers. Matches sessions with a linked PR of that number. |
| `provider` | string | No | Comma-separated canonical providers (case-insensitive, e.g. `claude-code,codex`). Legacy `Claude Code` rows match `claude-code`. |
| `q` | string | No | Search. Matches the session's search index (titles, summary, first message, Smart Recap, user messages; each word prefix-matched), a linked commit SHA prefix, and, from 4 characters, a prefix of the session `id` or `external_id`. |
| `cursor` | string | No | Opaque `next_cursor` from the previous page. Empty means the first page. |
| `scope` | string | No | `all` (admins only; see Visibility above). |

Values within one filter are ORed; different filters are ANDed. Each filter takes at most 50 values of at most 512 bytes each, and `q` at most 1024 bytes.

**Response:**
```json
{
  "sessions": [
    {
      "id": "uuid",
      "external_id": "cli-session-id",
      "first_seen": "2026-11-20T09:15:00Z",
      "file_count": 2,
      "last_sync_time": "2026-11-20T12:00:00Z",
      "custom_title": "Fix the flaky sync test",
      "suggested_session_title": "Stabilize sync retry test",
      "summary": "Fixed the flaky sync test",
      "first_user_message": "The sync test fails one run in five...",
      "provider": "claude-code",
      "total_lines": 1834,
      "git_repo": "org/repo",
      "git_repo_url": "https://github.com/org/repo",
      "git_branch": "fix-sync-test",
      "github_prs": ["https://github.com/org/repo/pull/123"],
      "github_commits": ["a1b2c3d"],
      "is_owner": true,
      "access_type": "owner",
      "owner_email": "user@example.com",
      "estimated_cost_usd": "1.2345"
    }
  ],
  "has_more": true,
  "next_cursor": "opaque",
  "page_size": 50,
  "filter_options": {
    "repos": ["org/repo"],
    "branches": ["fix-sync-test", "main"],
    "owners": ["user@example.com"],
    "providers": ["claude-code", "codex", "opencode", "cursor"]
  }
}
```

| Field | Type | Description |
|-------|------|-------------|
| `sessions` | array | This page's sessions (fields below). `[]` when there are none. |
| `has_more` | bool | More sessions follow this page |
| `next_cursor` | string | Pass as `cursor` for the next page. Present only when `has_more` is true |
| `page_size` | int | Always 50; the page size is not configurable |
| `filter_options.repos` | string[] | Distinct `org/repo` values across the visible listable sessions, forks resolved to their upstream as for the `repo` filter, sorted. Not narrowed by the request's filters. |
| `filter_options.branches` | string[] | Distinct branch names, sorted, likewise |
| `filter_options.owners` | string[] | Distinct owner emails, lowercased and sorted, likewise |
| `filter_options.providers` | string[] | Every canonical provider, whether or not any session uses it |

The `filter_options` arrays are always present, `[]` when empty.

Each item in `sessions`:

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Session UUID |
| `external_id` | string | The agent's session ID |
| `first_seen` | string | When the backend first saw the session, RFC3339 |
| `file_count` | int | Number of synced files |
| `last_sync_time` | string | Timestamp of the newest transcript message (`sessions.last_message_at`), RFC3339. Legacy key name: it is not the time of the last sync. Omitted when the session has no messages yet. |
| `custom_title` | string | User-set title. Omitted when unset |
| `suggested_session_title` | string | Smart Recap's suggested title. Omitted when unset |
| `summary` | string | First summary from the transcript. Omitted when unset |
| `first_user_message` | string | First user message. Omitted when unset |
| `provider` | string | Canonical provider (`claude-code`, `codex`, …). Legacy `Claude Code` rows are reported as `claude-code` |
| `total_lines` | int | Total synced lines across the session's files |
| `git_repo` | string | `org/repo` parsed from `git_repo_url`: the session's own repo, not resolved to an upstream. Omitted when there is no repo URL |
| `git_repo_url` | string | Repository URL from the session's git info. Omitted when absent or empty |
| `git_branch` | string | Branch from the session's git info. Omitted when absent |
| `github_prs` | string[] | Linked pull request URLs, oldest link first. Omitted when there are none (never `[]`) |
| `github_commits` | string[] | Linked commit SHAs, newest link first. Omitted when there are none (never `[]`) |
| `is_owner` | bool | True when `access_type` is `owner` |
| `access_type` | string | `owner`, `private_share` or `system_share`; see [`access_type` vocabularies](#access_type-vocabularies) |
| `shared_by_email` | string | The owner's email on `private_share` and `system_share` rows. Omitted on `owner` rows |
| `owner_email` | string | The session owner's email. Always present |
| `estimated_cost_usd` | string | Estimated API cost in USD as a decimal string, from the session's token analytics. Omitted until those analytics are computed |

Ordered by `COALESCE(last_message_at, first_seen) DESC, id DESC` (that is, `last_sync_time`, falling back to `first_seen`), with a keyset cursor on that pair, so ties paginate without duplicates or gaps.

**Error responses:**
- `400` — Invalid `provider`; a filter with more than 50 values or a value over 512 bytes; `q` over 1024 bytes; a `scope` other than `all`; an invalid `cursor` (one the server did not issue: undecodable, or a non-UUID session id)
- `401` — Missing or invalid session
- `403` — `scope=all` from a non-admin

### Trends (Aggregated Analytics)

#### Get Trends
```
GET /api/v1/trends?start_ts=<epoch>&end_ts=<epoch>&tz_offset=<minutes>&repos=<repos>&include_no_repo=<bool>&provider=<providers>&owner=<emails>&model=<models>&top_n=<n>
```

Returns aggregated analytics across sessions **visible to the authenticated user**. Visibility follows the same model as `GET /api/v1/sessions` — owned ∪ private-share ∪ system-share, or all sessions when `SHARE_ALL_SESSIONS_TO_AUTHENTICATED` is on. As in the list, sessions whose owner has been deactivated are excluded (other than the caller's own) from every card, including `top_sessions`, and from `filter_options`.

**Query Parameters:**
| Parameter | Type | Required | Default | Description |
|-----------|------|----------|---------|-------------|
| start_ts | integer | No | 7 days ago (UTC) | Start of date range as epoch seconds (inclusive, typically local midnight) |
| end_ts | integer | No | tomorrow (UTC) | End of date range as epoch seconds (exclusive, typically local midnight of day after last day) |
| tz_offset | integer | No | 0 | Client timezone offset in minutes (from JS `getTimezoneOffset()`; positive = behind UTC, e.g. 480 for PST) |
| repos | string | No | all | Comma-separated repo names to filter. Omitted/empty = include all repos. Max 50 values. |
| include_no_repo | boolean | No | true | Include sessions without a git repo |
| provider | string | No | all | Comma-separated canonical AI providers (`claude-code`, `codex`). Case-insensitive; the legacy DB form `Claude Code` is rejected on the wire. Returns `400` for unknown values. Omitted/empty aggregates across all providers. |
| owner | string | No | all | Comma-separated owner emails to narrow the visible set (CF-495). Case-insensitive. **Privacy invariant**: narrows within the visible set; cannot broaden access. `?owner=ghost@x.com` for an owner the caller can't see returns zero rows (no 403, no existence leak). Omitted/empty aggregates across all visible owners. Max 50 values. |
| model | string | No | all | Comma-separated model-family keys to narrow the visible set (2hh1), e.g. `opus-4-5`, `opus-4-5 · fast`, `gpt-5` — sourced from `filter_options.models`. **Session-level**: a session matches if any of its `tokens_v2` models normalizes to a selected family (OpenCode's raw vendor keys are normalized before comparison); per-card costs are NOT re-scoped to the selected model's portion. AND-combined with `provider`. Case-insensitive, max 50 values. Omitted/empty = all models. |
| top_n | integer | No | 10 | Limit for the `top_sessions` (Costliest Sessions) card. Allowlist: `10`, `25`, `50`. Any other value — including unparseable or omitted — is normalized to `10`. Does not affect any other card. |

**Constraints:**
- Maximum date range: 90 days
- Maximum repo, provider, owner and model values: 50 each (per `validation.MaxFilterCount`); each value at most 512 bytes (`validation.FilterMaxLen`). Exceeding either returns `400`, e.g. `{"error": "repo filter exceeds maximum of 50 values"}`. The `repos` / `include_no_repo` / `provider` parsing is shared with `GET /api/v1/org/analytics`.

**Response:**
```json
{
  "computed_at": "2024-01-15T10:30:00Z",
  "date_range": {
    "start_date": "2024-01-08",
    "end_date": "2024-01-15"
  },
  "session_count": 42,
  "repos_included": ["org/repo1"],
  "include_no_repo": true,
  "providers_present": ["claude-code", "codex"],
  "cards": {
    "overview": {
      "session_count": 42,
      "total_duration_ms": 86400000,
      "avg_duration_ms": 2057142,
      "days_covered": 7
    },
    "tokens": {
      "total_input_tokens": 5000000,
      "total_output_tokens": 2000000,
      "total_cache_creation_tokens": 100000,
      "total_cache_read_tokens": 500000,
      "total_cost_usd": "125.50",
      "daily_costs": [
        {"date": "2024-01-08", "cost_usd": "15.20", "per_provider": {"claude-code": "14.50", "codex": "0.70"}},
        {"date": "2024-01-09", "cost_usd": "18.50", "per_provider": {"claude-code": "17.80", "codex": "0.70"}}
      ],
      "per_provider": {
        "claude-code": {
          "total_input_tokens": 4500000,
          "total_output_tokens": 1900000,
          "total_cache_creation_tokens": 100000,
          "total_cache_read_tokens": 480000,
          "total_cost_usd": "121.25"
        },
        "codex": {
          "total_input_tokens": 500000,
          "total_output_tokens": 100000,
          "total_cache_creation_tokens": 0,
          "total_cache_read_tokens": 20000,
          "total_cost_usd": "4.25"
        }
      }
    },
    "activity": {
      "total_files_read": 500,
      "total_files_modified": 150,
      "total_lines_added": 5000,
      "total_lines_removed": 2000,
      "daily_session_counts": [
        {"date": "2024-01-08", "session_count": 5, "per_provider": {"claude-code": 4, "codex": 1}},
        {"date": "2024-01-09", "session_count": 8, "per_provider": {"claude-code": 5, "codex": 3}}
      ]
    },
    "tools": {
      "total_calls": 2500,
      "total_errors": 50,
      "tool_stats": {
        "Read": {"success": 800, "errors": 5},
        "Write": {"success": 400, "errors": 10},
        "Bash": {"success": 600, "errors": 30}
      }
    },
    "agents_and_skills": {
      "total_agent_invocations": 45,
      "total_skill_invocations": 20,
      "agent_stats": {
        "Explore": {"success": 20, "errors": 1},
        "Plan": {"success": 12, "errors": 0}
      },
      "skill_stats": {
        "commit": {"success": 10, "errors": 1},
        "review-pr": {"success": 5, "errors": 0}
      }
    },
    "top_sessions": {
      "sessions": [
        {
          "id": "550e8400-e29b-41d4-a716-446655440000",
          "title": "Implement dark mode with theme system",
          "provider": "claude-code",
          "estimated_cost_usd": "45.20",
          "duration_ms": 7200000,
          "git_repo": "org/frontend-app"
        },
        {
          "id": "660e8400-e29b-41d4-a716-446655440001",
          "title": "Debug OAuth redirect loop",
          "provider": "codex",
          "estimated_cost_usd": "32.15",
          "duration_ms": 5400000,
          "git_repo": "org/auth-service"
        }
      ]
    },
    "cost_by_model": {
      "rows": [
        {
          "model": "opus-4-5",
          "provider": "claude-code",
          "cost_usd": "6.40",
          "pct_of_total": 62.4,
          "input": 900000,
          "output": 320000,
          "cache_read": 250000,
          "cache_write": 40000,
          "session_count": 28
        }
      ],
      "covered_session_count": 38,
      "total_session_count": 42,
      "timed_out": false
    },
    "cost_distribution": {
      "buckets": [
        { "label": "$0.01 – $1", "lo": 0.01, "hi": 1, "session_count": 28, "total_usd": "8.08" },
        { "label": "$1 – $10", "lo": 1, "hi": 10, "session_count": 7, "total_usd": "24.90" },
        { "label": "$10 – $100", "lo": 10, "hi": 100, "session_count": 2, "total_usd": "38.20" }
      ],
      "stats": { "p50": "0.42", "p90": "3.80", "p99": "18.60", "avg": "2.10" },
      "covered_session_count": 37,
      "total_session_count": 42,
      "timed_out": false
    }
  },
  "filter_options": {
    "owners": ["alice@example.com", "bob@example.com"],
    "repos": ["org/frontend-app", "org/auth-service"],
    "models": ["gpt-5", "opus-4-5", "opus-4-5 · fast"]
  }
}
```

| Field | Type | Description |
|-------|------|-------------|
| `computed_at` | string | ISO timestamp when trends were computed |
| `date_range.start_date` | string | Start date (inclusive) |
| `date_range.end_date` | string | End date (inclusive) |
| `session_count` | int | Total sessions in the date range |
| `repos_included` | string[] | Repos that were included in the filter |
| `include_no_repo` | bool | Whether sessions without repos were included |
| `providers_present` | string[] | Distinct canonical AI providers in the filtered result set, sorted alphabetically. Always present; `[]` when no sessions match. Originally introduced for the Tokens card's multi-provider caveat (CF-424); now duplicated by `cards.tokens.per_provider` keys, which the Tokens UI switches on. Kept on the top-level response for other consumers (CLI, scripts). |
| `cards.overview.session_count` | int | Total session count |
| `cards.overview.total_duration_ms` | int | Sum of all session durations |
| `cards.overview.avg_duration_ms` | int\|null | Average session duration |
| `cards.overview.days_covered` | int | Number of unique days with sessions |
| `cards.tokens.total_input_tokens` | int | Sum of input tokens across all sessions |
| `cards.tokens.total_output_tokens` | int | Sum of output tokens across all sessions |
| `cards.tokens.total_cost_usd` | string | Total estimated cost across all providers (decimal as string) |
| `cards.tokens.daily_costs` | array | Cost per day for charting. Each entry includes `date` (YYYY-MM-DD), `cost_usd` (cross-provider total), and `per_provider` (canonical provider id → decimal cost string) for the stacked-bar chart. `per_provider` is always present; empty `{}` for days with no sessions. |
| `cards.tokens.per_provider` | object | Per-canonical-provider tokens & cost breakdown (CF-435). Map keyed by canonical provider id (`claude-code`, `codex`); each entry has `total_input_tokens`, `total_output_tokens`, `total_cache_creation_tokens`, `total_cache_read_tokens`, `total_cost_usd`. Always present; `{}` when no sessions match. Legacy `Claude Code` session_type rows fold into the `claude-code` key server-side via `models.NormalizeProvider`. The Tokens UI switches to a per-provider table when this map has 2+ keys. |
| `cards.activity.total_files_read` | int | Sum of each session's files-read count (a file read in 3 sessions counts 3 times) |
| `cards.activity.total_files_modified` | int | Sum of each session's files-modified count |
| `cards.activity.total_lines_added` | int | Sum of lines added |
| `cards.activity.total_lines_removed` | int | Sum of lines removed |
| `cards.activity.daily_session_counts` | array | Sessions per day for charting. Each entry includes `date` (YYYY-MM-DD), `session_count` (cross-provider total), and `per_provider` (canonical provider id → session count) for the stacked-bar chart (CF-444). `per_provider` is always present; empty `{}` for days with no sessions. Legacy `Claude Code` session_type rows fold into the `claude-code` key server-side via `models.NormalizeProvider`. |
| `cards.tools.total_calls` | int | Sum of tool calls across all sessions |
| `cards.tools.total_errors` | int | Sum of tool errors |
| `cards.tools.tool_stats` | object | Per-tool success/error breakdown |
| `cards.agents_and_skills.total_agent_invocations` | int | Sum of agent invocations across all sessions |
| `cards.agents_and_skills.total_skill_invocations` | int | Sum of skill invocations across all sessions |
| `cards.agents_and_skills.agent_stats` | object | Per-agent-type success/error breakdown |
| `cards.agents_and_skills.skill_stats` | object | Per-skill success/error breakdown |
| `cards.top_sessions.sessions` | array | Top 10 most expensive sessions, ordered by cost descending |
| `cards.top_sessions.sessions[].id` | string | Session UUID (for linking to session detail) |
| `cards.top_sessions.sessions[].title` | string | Best available session title (custom > suggested > summary > first message > fallback) |
| `cards.top_sessions.sessions[].provider` | string | Canonical provider value (`claude-code` or `codex`). Legacy `Claude Code` is normalized server-side. |
| `cards.top_sessions.sessions[].estimated_cost_usd` | string | Session cost (decimal as string) |
| `cards.cost_by_model` | object\|null | Per-(provider, model-family) cost/token breakdown over the filtered, visible sessions that carry `tokens_v2` data (2hh1). `null` only on backends predating this card. **Scope caveat**: rows sum the v2 per-model **tree** cost (covers only sessions whose `tokens_v2.by_provider` tree is populated — partial during backfill); the `cards.tokens` grand-total sums each session's v2 **top-level** scalars (every session with a `tokens_v2` card). They are deliberately different scopes and do NOT reconcile — there is no reconciliation line; `pct_of_total` is each row's share of the v2 model-attributed total. |
| `cards.cost_by_model.rows[]` | array | One row per `(provider, model)`, sorted by cost descending (stable secondary sort by provider then model). `model` is the normalized family key: `""` → render as "Unknown"; a `"<family> · fast"` key is kept as its own row. The `<synthetic>` sentinel (Claude's no-real-model turns) is **excluded** from rows and from `filter_options.models`. `provider` is canonical (`claude-code`/`codex`/`opencode`). Fields: `cost_usd` (decimal string), `pct_of_total` (0–100, share of the v2 model-attributed total incl. the Unknown row), `input`, `output`, `cache_read`, `cache_write` (token counts), `session_count` (distinct sessions contributing). |
| `cards.cost_by_model.covered_session_count` | int | Sessions with per-model v2 data contributing to the rows. |
| `cards.cost_by_model.total_session_count` | int | All filtered sessions in range (the caption reads "Covers N of M sessions with per-model data"). |
| `cards.cost_by_model.timed_out` | bool | `true` when the aggregation exceeded its dedicated budget (4s, under the 5s request budget) and degraded to an empty card — the rest of the response still succeeds, and the server logs a PII-safe WARN with the request shape for upstream debugging. |
| `cards.cost_distribution` | object\|null | Log-scale histogram of per-session cost + p50/p90/p99 percentiles over the filtered, visible sessions that carry `tokens_v2` data (y1w5). `null` only on backends predating this card. By default each data point is one session's total cost (`tokens_v2.total_cost_usd`); when `?model=` is active the unit becomes per-(session, selected-model) — each (session, model) pair is one data point and only the selected model's cost counts (the UI flags this with a ⓘ caveat). **Sub-cent (`< $0.01`) data points are excluded entirely** (3tr4) — `$0`/tiny/negative/unpriced values do not appear in any band, the percentiles, or the covered count. Same partial-coverage / timeout-degradation conventions as `cost_by_model`. |
| `cards.cost_distribution.buckets[]` | array | **Dynamic log10 bands**, low→high: the lowest band merges the two sub-`$1` decades into a single `$0.01 – $1` band, and from `$1` up there is one band per power of 10, up to the band containing the most expensive data point — so the top grows with the data (e.g. a `$2M` session yields a `"$1M – $10M"` top band) while empty middle decades are still emitted. There is **no `"< $0.01"` floor band** — sub-cent data points are dropped before bucketing (3tr4); a range with no priced sessions yields `[]`. Each band: `label` (display string, render verbatim — large edges abbreviated e.g. `"$1K – $10K"`), `lo`/`hi` (dollar edges, half-open `[lo, hi)`; `lo` of the first band is `0.01` and its `hi` is `1`, `hi` of the top band is the bounded top decade), `session_count` (data-point count — sessions, or (session,model) pairs under `?model=`), `total_usd` (decimal-string sum across the band). |
| `cards.cost_distribution.stats` | object\|null | `{p50, p90, p99, avg}` of the per-data-point cost values **priced `>= $0.01`** (decimal strings): the percentiles computed with `percentile_cont` (linear-interpolation) semantics, plus the arithmetic mean (`avg`). `null` when there are no priced data points. Biased by the partial `tokens_v2` subset during backfill (the UI caption notes this). |
| `cards.cost_distribution.covered_session_count` | int | Sessions priced `>= $0.01` contributing data points. Sub-cent/`$0`/unpriced sessions are excluded (3tr4), so this is ≤ the count of sessions that merely carry `tokens_v2` data. |
| `cards.cost_distribution.total_session_count` | int | All filtered sessions in range (caption: "Covers N of M sessions priced ≥ $0.01"). |
| `cards.cost_distribution.timed_out` | bool | `true` when the aggregation exceeded its budget and degraded to an empty card (same guardrail + PII-safe WARN as `cost_by_model`). |
| `filter_options.owners` | string[] | Lowercased owner emails from the caller's **listable** visible sessions, alphabetical. **Static across active filters** — mirrors `SessionFilterOptions` shape on `/api/v1/sessions`. Each option maps to ≥1 listable session (synced lines + a summary/first-user-message), so it never orphans to an empty list (0407). Drives the owner dropdown on TrendsPage without a side-call. CF-495. |
| `filter_options.repos` | string[] | Repo names (`owner/name`) from the caller's **listable** visible sessions, alphabetical. Fork→upstream collapsed via `db.RepoRootExpr`, resolved live per session from its own `git_info` (CF-510). Static across active filters; each option maps to ≥1 listable session (0407). CF-495. |
| `filter_options.models` | string[] | Distinct normalized model-family keys (family + `"· fast"` variants) across the caller's **listable** visible sessions, alphabetical, excluding the empty Unknown key. Static across active filters; sources the model dropdown; each option maps to ≥1 listable session (0407). May be empty/sparse until the `tokens_v2` backfill (`POST /cards/invalidate` + precompute) completes. 2hh1. |
| `cards.top_sessions.sessions[].duration_ms` | int\|null | Session duration in milliseconds |
| `cards.top_sessions.sessions[].git_repo` | string\|null | The session's own `owner/repo`, extracted from its git remote (HTTPS, SSH or `ssh://`, trailing slashes and `.git` stripped); null when it has no repo |

**Errors:**
- `400` - Invalid date format or range exceeds 90 days
- `401` - Authentication required

---

### Organization Analytics

#### Get Organization Analytics
```
GET /api/v1/org/analytics?start_ts=<epoch>&end_ts=<epoch>&tz_offset=<minutes>&provider=<list>&repos=<list>&include_no_repo=<bool>
```

Returns per-user aggregated analytics across all sessions in the organization. Requires `ENABLE_ORG_ANALYTICS=true` environment variable.

**Privacy implications:** When enabled, **any authenticated user** can view every other user's name, email, session count, cost, and time breakdowns. This is designed for trusted-team deployments where full visibility is acceptable. There is no role-based restriction — all users see the same data. If you need to limit visibility to admins only, do not enable this feature. If `ALLOWED_EMAIL_DOMAINS` is configured, access is implicitly scoped to users within the allowed domains.

**Query Parameters:**
| Parameter | Type | Required | Default | Description |
|-----------|------|----------|---------|-------------|
| start_ts | integer | No | 7 days ago (UTC) | Start of date range as epoch seconds (inclusive) |
| end_ts | integer | No | tomorrow (UTC) | End of date range as epoch seconds (exclusive) |
| tz_offset | integer | No | 0 | Client timezone offset in minutes |
| provider | string | No | (all) | Comma-separated canonical providers (`claude-code`, `codex`). Case-insensitive. Omitted/empty = aggregate across all providers. Legacy `Claude Code` rows fold into `claude-code` automatically. |
| repos | string | No | all | Comma-separated repo names (`owner/name` form) to include. Omitted/empty = include all repos. |
| include_no_repo | boolean | No | `true` | Whether to include sessions that have no `repo_url` in `git_info`, independent of the `repos` list. |

**Constraints:**
- Maximum date range: 90 days
- Maximum repo and provider values: 50 each, each at most 512 bytes (`400` otherwise; same parsing as `GET /api/v1/trends`)
- Route returns 404 when `ENABLE_ORG_ANALYTICS` is not enabled

**Response:**
```json
{
  "computed_at": "2024-01-15T10:30:00Z",
  "date_range": {
    "start_date": "2024-01-08",
    "end_date": "2024-01-15"
  },
  "providers_present": ["claude-code", "codex"],
  "users": [
    {
      "user": {
        "id": 1,
        "email": "alice@example.com",
        "name": "Alice Chen"
      },
      "session_count": 45,
      "total_cost_usd": "128.50",
      "total_duration_ms": 432000000,
      "total_assistant_time_ms": 216000000,
      "total_user_time_ms": 216000000,
      "avg_cost_usd": "2.86",
      "avg_duration_ms": 9600000,
      "avg_assistant_time_ms": 4800000,
      "avg_user_time_ms": 4800000
    }
  ]
}
```

| Field | Type | Description |
|-------|------|-------------|
| `computed_at` | string | ISO timestamp when analytics were computed |
| `date_range.start_date` | string | Start date (inclusive) |
| `date_range.end_date` | string | End date (inclusive) |
| `providers_present` | array | Canonical providers (e.g. `claude-code`, `codex`) with at least one qualifying session in the date range × repo filter. Independent of the `?provider=` selection so clients can use this to populate a provider-filter dropdown that stays widenable when one provider is pinned. Always non-null; `[]` when nothing matches. |
| `users` | array | One entry per active user |
| `users[].user.id` | int | User ID |
| `users[].user.email` | string | User email |
| `users[].user.name` | string\|null | User display name |
| `users[].session_count` | int | Sessions with both tokens and conversation cards |
| `users[].total_cost_usd` | string | Total estimated cost (decimal as string) |
| `users[].total_duration_ms` | int | Total session duration in milliseconds |
| `users[].total_assistant_time_ms` | int | Total assistant time in milliseconds |
| `users[].total_user_time_ms` | int | Total user time in milliseconds |
| `users[].avg_cost_usd` | string | Average cost per session (decimal as string) |
| `users[].avg_duration_ms` | int\|null | Average session duration (null if 0 sessions) |
| `users[].avg_assistant_time_ms` | int\|null | Average assistant time per session (null if 0 sessions) |
| `users[].avg_user_time_ms` | int\|null | Average user time per session (null if 0 sessions) |

**Errors:**
- `400` - Invalid parameters or range exceeds 90 days
- `401` - Authentication required
- `404` - Feature not enabled (`ENABLE_ORG_ANALYTICS` env var not set)

#### List Organization Repos
```
GET /api/v1/org/repos?start_ts=<epoch>&end_ts=<epoch>&tz_offset=<minutes>
```

Returns the alphabetically sorted, deduplicated list of repos (owner/name) across all org sessions in the date range. Drives the repo filter dropdown on the Organization page.

Requires `ENABLE_ORG_ANALYTICS=true`. Same privacy model and middleware chain as the Organization Analytics endpoint: any authenticated user sees every repo name across the org.

**Query Parameters:** identical to `GET /api/v1/org/analytics` (`start_ts`, `end_ts`, `tz_offset`).

**Response:**
```json
{
  "computed_at": "2024-01-15T10:30:00Z",
  "date_range": {
    "start_date": "2024-01-08",
    "end_date": "2024-01-15"
  },
  "repos": ["ConfabulousDev/confab-cli", "ConfabulousDev/confab-web"]
}
```

| Field | Type | Description |
|-------|------|-------------|
| `repos` | array | Alphabetically sorted `owner/name` strings extracted from sessions.git_info->>'repo_url'. Always non-null; `[]` when nothing matches. |

**Errors:**
- `400` - Invalid parameters or range exceeds 90 days
- `401` - Authentication required
- `404` - Feature not enabled (`ENABLE_ORG_ANALYTICS` env var not set)

---

## Session Cookie or API Key

These endpoints accept either a session cookie or an `Authorization: Bearer` API key. If the request carries `Authorization: Bearer`, the API key is the only credential considered: an invalid key is `401 Invalid API key` and a deactivated account's key `403 Account deactivated`, even when a valid session cookie is also sent. A bad key never falls back to the cookie, anonymous access or the demo identity. CSRF validation runs only for cookie-authenticated requests.

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| `GET` | `/api/v1/sessions/by-external-id/{external_id}` | Session or API key | Look up one of the caller's own sessions by its CLI `external_id`. Returns `{"session_id": "<uuid>"}`; `404` if not found or not owned. |
| `POST` | `/api/v1/sessions/{id}/github-links` | Session or API key, owner | Link a GitHub PR or commit URL to a session. Body: `url`, `source` (`cli_hook` or `manual`), optional `link_type` (must match the URL) and `title`. Returns `201` with the created link. |

---

## Canonical Session Access (Optional Auth)

Session reads that serve owners, share recipients, and anonymous viewers of public shares from one URL. Authentication is [optional](#4-optional-authentication-canonical-session-access). Access resolves in order: owner, then recipient share, then system share (any authenticated user; every session when `SHARE_ALL_SESSIONS_TO_AUTHENTICATED=true`), then public share, then admin (an authenticated `SUPER_ADMIN_EMAILS` or `users.is_admin` user with none of the above). The [External API](#external-api-endpoints-api-key-auth) endpoints use the same model with API key auth.

Admin access is always on, with no config flag, and read-only: write endpoints keep their owner checks. An admin gets the same redacted view as a system-share viewer, including `owner_email` and `shared_by_email`. An admin who is also the owner or a share recipient keeps that access type, and under `SHARE_ALL_SESSIONS_TO_AUTHENTICATED=true` admins get `system` like everyone else. Admin views are not audit-logged.

Unless noted, a caller without access gets `401` ("Sign in to view this session") when the session has non-public shares that signing in could unlock, otherwise `404`. A session whose owner is deactivated returns `403`, except to admins.

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| `GET` | `/api/v1/sessions/{id}` | Optional | Session detail: metadata, git info, and `files` (sync files with `last_synced_line`). `hostname`, `username`, `cwd`, and `transcript_path` are owner-only; public-share viewers don't receive `owner_email`. `access_type` says how the caller reached the session: `owner`, `recipient`, `system`, `public`, or `admin`. |
| `GET` | `/api/v1/sessions/{id}/sync/file` | Optional | Raw JSONL of one sync file as `text/plain`. Query: `file_name` (required), `line_offset` (return only lines whose absolute line number is greater than it; every returned line ends in `\n`). No access returns `404`. |
| `GET` | `/api/v1/sessions/{id}/analytics` | Optional | Computed session analytics. See [Get Session Analytics](#get-session-analytics). |
| `GET` | `/api/v1/sessions/{id}/github-links` | Optional | `{"links": [...]}` for anyone with session access. |

### Session Analytics

#### Get Session Analytics
```
GET /api/v1/sessions/{id}/analytics?as_of_line=<n>
```

Returns computed analytics for a session. Uses the same canonical access model as `GET /api/v1/sessions/{id}` (see [Canonical Session Access](#canonical-session-access-optional-auth)).

**Query Parameters:**
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| as_of_line | integer | No | Client's current line count for conditional requests |

**Conditional Request Behavior:**
- If `as_of_line` >= current transcript line count: returns `304 Not Modified`
- Useful for polling: pass the `computed_lines` from a previous response to avoid redundant computation

**Caching and staleness:**
- Cards are cached per session. When the session has grown since the cards were computed, the endpoint returns the cached cards immediately with the **old** `computed_lines`, which is then lower than the current line count. Clients should keep polling with `as_of_line=<computed_lines>`; the response catches up once a refresh lands.
- A background refresh starts only when the cached cards are more than 2 minutes old, so a live session's analytics lag by up to about 2 minutes plus the compute time.
- On first view, or after a card schema version change, the request waits for the compute. Concurrent requests for the same session share one compute. If the client disconnects, the compute still finishes and caches its result.
- `validation_error_count` is set only on a response that waited for a fresh compute.

**Response:**
```json
{
  "computed_at": "2024-01-15T10:30:00Z",
  "computed_lines": 150,
  "cards": {
    "tokens_v2": {
      "total_cost_usd": "1.230000",
      "total_input": 150000,
      "total_output": 50000,
      "by_provider": {
        "anthropic": {
          "cost_usd": "0.950000",
          "models": {
            "claude-sonnet-4-20250514": {
              "input": 100000,
              "output": 30000,
              "cache_read": 20000,
              "cache_write": 5000,
              "reasoning": 10000,
              "cost_usd": "0.950000"
            }
          }
        },
        "openai": {
          "cost_usd": "0.280000",
          "models": {
            "gpt-4o": {
              "input": 50000,
              "output": 20000,
              "cache_read": 10000,
              "cache_write": 0,
              "reasoning": 0,
              "cost_usd": "0.280000"
            }
          }
        }
      }
    },
    "session": {
      "duration_ms": 3600000,
      "models_used": ["claude-sonnet-4-20241022", "claude-opus-4"],
      "compaction_auto": 3,
      "compaction_manual": 1,
      "compaction_avg_time_ms": 5000
    },
    "tools": {
      "total_calls": 42,
      "tool_stats": {
        "Read": {"success": 15, "errors": 0},
        "Bash": {"success": 10, "errors": 2}
      },
      "error_count": 2
    },
    "code_activity": {
      "files_read": 42,
      "files_modified": 12,
      "lines_added": 156,
      "lines_removed": 23,
      "search_count": 18,
      "language_breakdown": {"go": 24, "typescript": 18, "css": 5}
    },
    "conversation": {
      "user_turns": 15,
      "assistant_turns": 14,
      "avg_assistant_turn_ms": 45000,
      "avg_user_thinking_ms": 120000,
      "total_assistant_duration_ms": 630000,
      "total_user_duration_ms": 1680000,
      "assistant_utilization_pct": 27.3
    },
    "agents_and_skills": {
      "agent_invocations": 5,
      "skill_invocations": 3,
      "agent_stats": {
        "Explore": {"success": 3, "errors": 0},
        "Plan": {"success": 2, "errors": 0}
      },
      "skill_stats": {
        "commit": {"success": 2, "errors": 0},
        "codebase-maintenance": {"success": 1, "errors": 0}
      }
    },
    "redactions": {
      "total_redactions": 5,
      "redaction_counts": {
        "GITHUB_TOKEN": 3,
        "API_KEY": 2
      }
    },
    "workflows": {
      "runs": [
        {
          "run_id": "wf-2026-06-05_a1b2c3",
          "agent_count": 6,
          "input_tokens": 42000,
          "output_tokens": 18000,
          "cache_creation": 12000,
          "cache_read": 96000,
          "estimated_usd": "1.84",
          "succeeded_agents": 6,
          "has_journal": true,
          "duration_ms": 132000
        }
      ]
    }
  }
}
```

| Field | Type | Description |
|-------|------|-------------|
| `computed_at` | string | ISO timestamp when analytics were computed |
| `computed_lines` | int | Line count through which analytics are computed. May be lower than the session's current line count when stale cards are served; see *Caching and staleness* |
| `cards` | object | Card-based analytics data (keyed by card name). Map-typed card fields (`tool_stats`, `language_breakdown`, `agent_stats`, `skill_stats`, `redaction_counts`) are always JSON objects, never null (`{}` when empty) |
| `cards.tokens_v2` | object\|omitted | The session's tokens card: a hierarchical per-provider/per-model token breakdown. Cached for every session and part of the cache-validity gate, but **included in the response only when it has provider data** — omitted for token-less sessions and for Cursor (whose transcripts carry no usage). Built for **all** providers (Claude/Codex via the token analyzers, OpenCode via its compute path). |
| `cards.tokens_v2.total_cost_usd` | string | Total estimated cost (decimal as string), the sum of the per-model costs. Claude includes fast 2× and server-tool cost and assumes 5-min prompt caching unless the transcript carries the 1-hour tier split; Codex prices each rollout at its own model; for OpenCode it is OpenCode's reported per-message cost, falling back to Confab's pricing table for models it reports no cost for. |
| `cards.tokens_v2.total_input` | int | Total input tokens (normalized per provider) |
| `cards.tokens_v2.total_output` | int | Total output tokens |
| `cards.tokens_v2.total_cache_creation` | int | Total tokens written to cache |
| `cards.tokens_v2.total_cache_read` | int | Total tokens served from cache |
| `cards.tokens_v2.by_provider` | object | Map of provider id → `{cost_usd, models}`. Claude/Codex use the canonical agent id (`claude-code`/`codex`) as the single key with `getModelFamily()` model keys (fast turns under `"<family> · fast"`); OpenCode keys by model vendor. Each model entry has `input`, `output`, `cache_read`, `cache_write`, `reasoning`, `cost_usd`. The `<synthetic>` sentinel (Claude's no-real-model turns) is excluded from the model map at compute time (xz6g); a session whose only turns are synthetic carries no provider data and the card is omitted. Historical sessions reflect this after a recompute (`POST /cards/invalidate`). |
| `cards.session.duration_ms` | int\|null | Session duration in ms (null if single message) |
| `cards.session.models_used` | string[] | Unique model IDs used in the session. Always a JSON array, never null. Cursor has no per-line model, so it emits the single model the CLI sent as `metadata.model` (persisted in the `cursor_session_meta` sidecar), or `[]` when none was sent. |
| `cards.session.compaction_auto` | int | Number of automatic context compactions |
| `cards.session.compaction_manual` | int | Number of manual (`/compact`) context compactions |
| `cards.session.compaction_avg_time_ms` | int\|omitted | Average compaction time in ms; omitted when no compaction duration could be measured |
| `cards.tools.total_calls` | int | Total number of tool invocations |
| `cards.tools.tool_stats` | object | Map of tool name to stats object |
| `cards.tools.tool_stats[name].success` | int | Successful calls of this tool |
| `cards.tools.tool_stats[name].errors` | int | Calls of this tool that returned errors |
| `cards.tools.error_count` | int | Number of tool calls that returned errors |
| `cards.code_activity.files_read` | int | Number of unique files read (across main thread and subagents; OpenCode counts read calls) |
| `cards.code_activity.files_modified` | int | Number of unique files modified (across main thread and subagents; OpenCode counts edit calls) |
| `cards.code_activity.lines_added` | int | Total lines added across all edits |
| `cards.code_activity.lines_removed` | int | Total lines removed across all edits |
| `cards.code_activity.search_count` | int | Number of search operations (Grep/Glob) |
| `cards.code_activity.language_breakdown` | object | Map of language label (`go`, `typescript`, …; `other` for unrecognized extensions) to the number of distinct files read or modified in that language. OpenCode sessions count file tool calls and omit `other`. |
| `cards.conversation.user_turns` | int | Number of user prompts (human messages) |
| `cards.conversation.assistant_turns` | int | Number of assistant text responses |
| `cards.conversation.avg_assistant_turn_ms` | int\|null | Average time per assistant turn including tool calls (null if no data) |
| `cards.conversation.avg_user_thinking_ms` | int\|null | Average time between assistant response and next user prompt (null if no data) |
| `cards.conversation.total_assistant_duration_ms` | int\|null | Total time Claude spent working across all turns (null if no data) |
| `cards.conversation.total_user_duration_ms` | int\|null | Total time user spent thinking between turns (null if no data) |
| `cards.conversation.assistant_utilization_pct` | float\|null | Percentage (0-100) of session time Claude was actively working (null if no data) |
| `cards.agents_and_skills.agent_invocations` | int | Total number of subagent/Task invocations |
| `cards.agents_and_skills.skill_invocations` | int | Total number of Skill invocations |
| `cards.agents_and_skills.agent_stats` | object | Map of agent type to stats object |
| `cards.agents_and_skills.agent_stats[type].success` | int | Successful invocations of this agent type |
| `cards.agents_and_skills.agent_stats[type].errors` | int | Failed invocations of this agent type |
| `cards.agents_and_skills.skill_stats` | object | Map of skill name to stats object |
| `cards.agents_and_skills.skill_stats[name].success` | int | Successful invocations of this skill |
| `cards.agents_and_skills.skill_stats[name].errors` | int | Failed invocations of this skill |
| `cards.redactions` | object\|null | Redaction metrics (null/omitted if no redactions) |
| `cards.redactions.total_redactions` | int | Total count of [REDACTED:TYPE] markers found |
| `cards.redactions.redaction_counts` | object | Map of redaction type to occurrence count |
| `cards.workflows` | object\|null | Workflow subagent runs (null/omitted if the session has no workflow runs) |
| `cards.workflows.runs` | array | Per-run aggregates, ordered by run start time |
| `cards.workflows.runs[].run_id` | string | Opaque workflow run ID (the `<runId>` path segment) |
| `cards.workflows.runs[].agent_count` | int | Number of subagent files in the run |
| `cards.workflows.runs[].input_tokens` | int | Input tokens summed across the run's agents |
| `cards.workflows.runs[].output_tokens` | int | Output tokens summed across the run's agents |
| `cards.workflows.runs[].cache_creation` | int | Cache-write tokens summed across the run's agents |
| `cards.workflows.runs[].cache_read` | int | Cache-read tokens summed across the run's agents |
| `cards.workflows.runs[].estimated_usd` | string | Estimated cost for the run |
| `cards.workflows.runs[].succeeded_agents` | int | Agents with a journal `result` line (0 when `has_journal` is false) |
| `cards.workflows.runs[].has_journal` | bool | Whether a run journal was uploaded; when false, `succeeded_agents` is not meaningful |
| `cards.workflows.runs[].duration_ms` | int | Activity span from the run's first to last agent timestamp (0 if unknown) |
| `cards.smart_recap` | object\|null | AI-generated recap (omitted when smart recap is disabled, not yet generated, or unavailable — see `smart_recap_missing_reason`) |
| `cards.smart_recap.recap` | string | Short recap of the session |
| `cards.smart_recap.went_well` / `went_bad` / `human_suggestions` / `environment_suggestions` / `default_context_suggestions` | array | Items of `{text, message_id?}`; `message_id` is a transcript message UUID when present |
| `cards.smart_recap.computed_at` | string | RFC 3339 timestamp of generation |
| `cards.smart_recap.model_used` | string | Model id that generated the recap — an Anthropic (e.g. `claude-haiku-4-5-20251001`) or OpenAI (e.g. `gpt-6-luna`) model id |
| `cards.smart_recap.llm_provider` | string | LLM provider that generated the recap: `"anthropic"` or `"openai"`. Always present; recaps generated before this field existed report `"anthropic"` |
| `card_errors` | object\|null | Map of card key to error message (graceful degradation). Only `smart_recap` is ever set: a failed recap generation |
| `smart_recap_quota` | object\|null | Per-user quota info (present when quota is capped and viewer is owner; omitted when unlimited or non-owner) |
| `smart_recap_quota.used` | int | Recaps generated this month |
| `smart_recap_quota.limit` | int | Monthly cap |
| `smart_recap_quota.exceeded` | bool | Whether the cap has been reached |
| `smart_recap_missing_reason` | string\|null | Why smart recap data is absent: `"quota_exceeded"` (owner) or `"unavailable"` (non-owner). Omitted when smart recap data is present. |

**Graceful Degradation:**

If Smart Recap generation fails, the API still returns the other cards; `cards.smart_recap` is omitted and the error is reported under `card_errors.smart_recap`, so the frontend can show the computed cards alongside the recap's error state. The deterministic cards have no per-card failure mode: they are computed together or not at all.

Example with a failed recap:
```json
{
  "computed_at": "2024-01-15T10:30:00Z",
  "computed_lines": 150,
  "cards": {
    "tokens_v2": { "total_cost_usd": "1.23", ... },
    "session": { "duration_ms": 3600000, ... }
  },
  "card_errors": {
    "smart_recap": "Failed to generate smart recap"
  }
}
```

**Notes:**
- Analytics are cached in the database and recomputed when new data is synced
- Returns empty analytics if session has no transcript file
- `304 Not Modified` has no body

---

## OAuth Endpoints (No prefix)

These endpoints handle browser and CLI login. Provider login/callback routes are registered only when that provider is configured.

| Endpoint | Description |
|----------|-------------|
| `POST /auth/password/login` | Password login (form fields `email`, `password`, optional `redirect`). Sets the session cookie and redirects (303) to the pending CLI authorize flow if a `cli_redirect` cookie is set, else to `redirect` (a relative path: `/auth…` stays a backend path, anything else gets `FRONTEND_URL` prepended; unsafe values are ignored), else to `FRONTEND_URL`. Any `post_login_redirect` cookie is cleared and ignored. A password over 72 bytes redirects to `/login?error=Password is too long` without counting as a failed attempt. Registered only when password auth is enabled. |
| `GET /auth/github/login` | Initiate GitHub OAuth |
| `GET /auth/github/callback` | GitHub OAuth callback |
| `GET /auth/google/login` | Initiate Google OAuth |
| `GET /auth/google/callback` | Google OAuth callback |
| `GET /auth/oidc/login` | Initiate generic OIDC OAuth (Okta, Auth0, Azure AD, Keycloak, etc.) |
| `GET /auth/oidc/callback` | Generic OIDC OAuth callback |
| `GET /auth/logout` | Logout (clears session). Optional `?redirect=` follows the same relative-path rules as the login `redirect` parameter; otherwise redirects to `FRONTEND_URL`. |
| `GET /auth/cli/authorize` | CLI login. Requires a web session for an active account (a missing, expired or inactive session redirects to `/login`), then creates or replaces an API key named by `name` and redirects (`307`) to the localhost `callback` URL with `key=<api key>` added to its query string (existing callback query params are preserved). A user already at the API key limit gets a `409` HTML page that links to `/settings/api-keys` and meta-refreshes after 5 seconds to `callback` with `error=api_key_limit_exceeded` added the same way; no key is minted. Read-only identities, and users outside `ALLOWED_EMAIL_DOMAINS`, are redirected to `/login?error=access_denied` with no key. Non-localhost callbacks get `400`. |

All three login endpoints use **OAuth 2.0 PKCE (S256)**: the login handler generates a `code_verifier` (32 random bytes, base64url) stored in an HttpOnly `oauth_verifier` cookie (alongside `oauth_state`, `MaxAge` 300), and sends `code_challenge=base64url(SHA256(verifier))` + `code_challenge_method=S256` on the authorize URL. The callback reads + clears the single-use verifier cookie (rejecting with `400` if absent, same shape as an invalid `state`) and includes `code_verifier` in the token-exchange POST. No client action required.

A rejected OAuth login redirects (`307`) to `FRONTEND_URL/login?error=<code>&error_description=<message>` and creates no session. The `error` codes:

| `error` | When |
|---------|------|
| `github_error`, `google_error`, `oidc_error` | The provider step failed: token exchange, user-info fetch (including a non-2xx response or a missing user id), OIDC discovery, or an invalid email from the OIDC provider |
| `email_unverified` | The provider does not vouch for the email. GitHub: no primary verified address. Google: `verified_email` false. OIDC: `email_verified` missing or false |
| `access_denied` | Email domain not in `ALLOWED_EMAIL_DOMAINS`, user cap reached, or the demo identity's email |
| `server_error` | The eligibility check itself failed |
| `account_exists` | Another account already has this email and `OAUTH_AUTO_LINK_EMAIL` is off |
| `account_inactive` | The account is deactivated |

Any other failure while creating the user is a `500` with a `text/plain` body.

### OAuth Login Parameters

The login endpoints accept optional query parameters to support share link flows:

| Parameter | Description |
|-----------|-------------|
| `redirect` | Relative URL path to redirect to after successful login (after any pending CLI flow). `/auth…` paths stay backend paths; anything else gets `FRONTEND_URL` prepended. Absolute, protocol-relative (`//`), backslash or control-character values are ignored. |
| `email` | Expected email address (for share link login hints) |

When `email` is provided:
- The login selector page shows "Sign in with **{email}** to view this shared session"
- GitHub OAuth URL includes `&login={email}` (pre-fills username field)
- Google OAuth URL includes `&login_hint={email}` (pre-fills email field)
- After OAuth callback, if the logged-in email doesn't match, redirect includes `?email_mismatch=1&expected={email}&actual={actual_email}`

### Device Code Flow (CLI on headless machines)

| Endpoint | Description |
|----------|-------------|
| `POST /auth/device/code` | Request device code |
| `POST /auth/device/token` | Poll for access token |
| `GET /auth/device` | User verification page |
| `POST /auth/device/verify` | Submit user code |

`/auth/device/code` and `/auth/device/token` responses (including errors) carry `Cache-Control: no-store`.

`POST /auth/device/token` (body `{"device_code": "..."}`) responses:

| Status | Body | When |
|--------|------|------|
| 200 | `{"access_token": "cfb_...", "token_type": "Bearer"}` | Code authorized; the code is consumed and the key issued in one transaction |
| 400 | `{"error": "authorization_pending"}` | Code not yet authorized; keep polling |
| 400 | `{"error": "expired_token"}` | Code expired |
| 400 | `{"error": "invalid_grant"}` | Unknown code, or already exchanged (a code is single-use: of several concurrent polls exactly one gets the 200, the rest get `invalid_grant`) |
| 400 | `{"error": "invalid_request"}` | Malformed body or empty `device_code` |
| 403 | `{"error": "access_denied"}` | The authorizing user is no longer eligible: deactivated, made read-only, deleted, or outside `ALLOWED_EMAIL_DOMAINS` (rechecked at poll time). The code is deleted, so further polls get `invalid_grant` |
| 409 | `{"error": "api_key_limit_exceeded"}` | User is at the API key limit; the code is **not** consumed, so it can be retried until it expires |
| 500 | `{"error": "server_error"}` | Internal error |

---

## Admin Endpoints (Super Admin Only)

Admin API endpoints under `/api/v1/admin/`. Requires web session authentication + CSRF + admin privileges. **Admin = the union of `SUPER_ADMIN_EMAILS` (env) OR the `users.is_admin` column** (5k4v) — the column is toggleable at runtime via the grant/revoke endpoints below, so admins can be managed without an env edit + restart. All admin actions are audit logged.

### List Users
```
GET /api/v1/admin/users
```

**Response:**
```json
{
  "users": [
    {
      "id": 1,
      "email": "user@example.com",
      "name": "User Name",
      "status": "active",
      "session_count": 42,
      "recap_cache_count": 10,
      "recaps_this_month": 3,
      "last_api_key_used": "2024-01-15T10:30:00Z",
      "last_logged_in": "2024-01-20T14:00:00Z",
      "created_at": "2024-01-01T00:00:00Z",
      "is_admin": false,
      "is_super_admin": false
    }
  ],
  "totals": {
    "total_sessions": 100,
    "non_empty_sessions": 80,
    "sessions_with_cache": 50,
    "computations_this_month": 25
  }
}
```

### Create User (Password Auth Only)
```
POST /api/v1/admin/users
```
**Request:** `{ "email": "new@example.com", "password": "securepass123" }`
**Response:** `{ "id": 2, "email": "new@example.com" }`
**Validation:** `password` must be 8–72 bytes (bytes, not characters; 72 is bcrypt's input limit). Over-long passwords are rejected, never truncated.
**Errors:** 400 (validation, e.g. `"Password must be at least 8 characters"` or `"Password must be at most 72 bytes"`; no user is created), 409 (duplicate email)

### Deactivate User
```
POST /api/v1/admin/users/{id}/deactivate
```
**Request:** `{ "confirm": "<target user email>" }` — typed-confirmation echo (kyrr). The server compares it (trim + case-insensitive) to the target's email and rejects on mismatch **before** mutating. Checked after the last-admin guard.
**Response:** `{ "id": 1, "status": "inactive" }`
**Errors:** 400 (`confirm` missing or doesn't match the target email), 404 (user not found; checked before the guard and the confirmation), 409 (Conflict — would deactivate the last effective admin; g0bq)

### Activate User
```
POST /api/v1/admin/users/{id}/activate
```
**Response:** `{ "id": 1, "status": "active" }`
**Errors:** 404 (user not found)

### Grant / Revoke Admin (5k4v)
```
POST /api/v1/admin/users/{id}/grant-admin
POST /api/v1/admin/users/{id}/revoke-admin
```
Toggles the `users.is_admin` column (one half of the admin union; `SUPER_ADMIN_EMAILS` is unaffected). Any admin may toggle any user (flat union, no tiers). Revoke is guarded against orphaning the last effective admin (g0bq): it returns 409 when no other effective admin (column or env super-admin) would remain. Revoking a user who is also an env super-admin is allowed (they keep access via `SUPER_ADMIN_EMAILS`), preserving the env-recovery path.
**Response:** `{ "id": 1, "is_admin": true }`
**Errors:** 400 (grant on a `read_only` user is rejected — demo-site defense-in-depth), 404 (user not found), 409 (revoke would remove the last effective admin)

In the user-list response, `is_admin` is the raw column and `is_super_admin` is whether the email is in `SUPER_ADMIN_EMAILS`. `GET /api/v1/me` returns `is_admin` as the **union** of both.

### Delete User
```
DELETE /api/v1/admin/users/{id}?confirm=<target user email>
```
Deletes S3 data first, then DB record (CASCADE). Uses a 60s timeout; the response write deadline is extended to match, independent of `HTTP_WRITE_TIMEOUT`. The last-effective-admin guard runs **before** the S3 wipe, so a blocked delete mutates nothing.

`confirm` is a typed-confirmation echo (kyrr) carried as a **query param** (DELETE has no body); the server compares it (trim + case-insensitive) to the target's email and rejects on mismatch, after the last-admin guard and before the wipe.
**Response:** 204 No Content
**Errors:** 400 (`confirm` missing or doesn't match the target email), 404 (user not found), 409 (would delete the last effective admin; g0bq)

### List System Shares
```
GET /api/v1/admin/system-shares
```
**Response:**
```json
{
  "shares": [
    {
      "id": 1,
      "session_id": "uuid",
      "external_id": "ext-id",
      "provider": "claude-code",
      "share_url": "https://app.example.com/sessions/uuid",
      "expires_at": null,
      "created_at": "2024-01-01T00:00:00Z",
      "last_accessed_at": "2024-01-15T10:00:00Z"
    }
  ]
}
```

`provider` is the canonical session provider (`"claude-code"` or `"codex"`). Legacy `"Claude Code"` rows are normalized at the DB boundary so the wire value is always canonical.

Expired shares (`expires_at <= NOW()`) are omitted from this listing — only shares that still grant access are returned.

### Create System Share
```
POST /api/v1/admin/system-shares
```
**Request:** `{ "session_id": "uuid" }`
**Response:** `{ "share_id": 1, "external_id": "ext-id", "share_url": "https://..." }`
**Errors:** 400 (shares disabled, missing session_id), 404 (session not found)

### Get Smart Recap Prompt
```
GET /api/v1/admin/settings/smart-recap-prompt
```

Returns the current smart recap system prompt (custom or default) along with the fixed (non-customizable) prompt sections for reference.

**Response:**
```json
{
  "instructions": "You are an expert software engineer...",
  "is_custom": false,
  "updated_at": "2024-01-15T10:30:00Z",
  "input_format": "## Input Format\n...",
  "output_schema": "## Output Schema\n...",
  "example": "## Example\n..."
}
```

| Field | Type | Description |
|-------|------|-------------|
| `instructions` | string | The customizable instructions section (default or admin-set) |
| `is_custom` | bool | `true` if an admin has set custom instructions |
| `updated_at` | string? | RFC 3339 timestamp of last update (only present when `is_custom` is true) |
| `input_format` | string | Fixed input format section (read-only) |
| `output_schema` | string | Fixed output JSON schema section (read-only) |
| `example` | string | Fixed example section (read-only) |

### Get Smart Recap Prompt Default
```
GET /api/v1/admin/settings/smart-recap-prompt/default
```

Returns the hardcoded default instructions, useful for showing a "reset preview" in the UI.

**Response:**
```json
{
  "instructions": "You are an expert software engineer..."
}
```

### Set Smart Recap Prompt
```
PUT /api/v1/admin/settings/smart-recap-prompt
```

Sets custom instructions for the smart recap system prompt. The fixed sections (input format, output schema, example) are not affected.

**Request:**
```json
{
  "instructions": "Custom instructions for the LLM..."
}
```

**Response:**
```json
{
  "instructions": "Custom instructions for the LLM...",
  "is_custom": true,
  "updated_at": "2024-01-15T10:30:00Z"
}
```

**Errors:** 400 (invalid UTF-8, null bytes, exceeds the 50,000-byte limit)

### Reset Smart Recap Prompt
```
DELETE /api/v1/admin/settings/smart-recap-prompt
```

Resets the prompt to the hardcoded default by deleting the custom setting.

**Response:**
```json
{
  "instructions": "You are an expert software engineer...",
  "is_custom": false
}
```

### Get Smart Recap Regenerate Count
```
GET /api/v1/admin/settings/smart-recap-prompt/regenerate-count
```

Returns the number of sessions that have existing smart recap cards (i.e., would be affected by a bulk regeneration).

**Response:**
```json
{
  "count": 42
}
```

### Regenerate All Smart Recaps
```
POST /api/v1/admin/settings/smart-recap-prompt/regenerate-all
```

Triggers bulk regeneration of all smart recaps. Writes a timestamp to `admin_settings`; the background worker picks up cards with `computed_at` before this timestamp as stale (category 4). Admin-triggered regeneration bypasses per-user quota checks.

**Response:**
```json
{
  "sessions_queued": 42
}
```

### Invalidate Cards by Date Range
```
POST /api/v1/admin/cards/invalidate
```

Deletes `session_card_*` rows for sessions in a date window so the precompute worker recomputes them with current logic/pricing on the next tick (CF-343), and/or queues a **session title recompute** (the `session_title` target, nbrd). Writes one audit row per affected session to `admin_card_invalidations` (`card_types` exactly as submitted); a row whose `card_types` includes `session_card_smart_recap` also acts as a per-session smart-recap quota bypass signal (`session_title` never does).

**Request:**
```json
{
  "start_date": "2026-04-01T00:00:00Z",
  "end_date": "2026-04-20T23:59:59Z",
  "card_types": ["session_card_tokens_v2"],
  "providers": ["claude-code"],
  "reason": "Opus 4.7 pricing backfill",
  "dry_run": false,
  "confirm": "1234"
}
```

| Field | Type | Description |
|-------|------|-------------|
| `start_date` | string | Required. ISO-8601 with explicit timezone (`Z` or `±hh:mm`). Filter: `sessions.last_message_at >= start_date`. |
| `end_date` | string | Optional. Same format as `start_date`. Filter: `last_message_at < end_date`. Must be after `start_date`. |
| `card_types` | string[] | Required, non-empty. Each entry must be one of: `session_card_tokens_v2`, `session_card_session`, `session_card_tools`, `session_card_code_activity`, `session_card_conversation`, `session_card_agents_and_skills`, `session_card_redactions`, `session_card_workflows`, `session_card_smart_recap`, `session_title` (see below). Unknown values → `400 unknown card_type: X`. |
| `providers` | string[] | Optional. Canonical providers (`claude-code`, `codex`, `opencode`, `cursor`) to scope **every** selected target to; legacy `session_type` aliases (e.g. `Claude Code`) are matched server-side. Omitted or empty = all providers. Non-canonical values → `400 unknown provider: X`. |
| `reason` | string | Required, 1–500 bytes. Stored in the audit row. |
| `dry_run` | bool | Defaults to `true`. `false` to actually delete. |
| `confirm` | string | Required on execute (`dry_run: false`) — a typed-confirmation echo (kyrr) of the affected-session count. The server **re-counts** affected sessions at execute time and rejects with `400` unless `confirm` equals that fresh count, binding the action to the current blast radius (a stale preview is rejected too). Ignored on dry-run. |

**Response (dry-run or success):**
```json
{
  "correlation_id": "0191a3e0-1234-7000-8000-aabbccddeeff",
  "affected_sessions": 1234,
  "affected_cards": {
    "session_card_tokens_v2": 1234
  },
  "executed": false
}
```

| Field | Type | Description |
|-------|------|-------------|
| `correlation_id` | string | UUID grouping all writes from this run (shared across batches). Generated for dry-run too so the UI can stitch preview → execute. |
| `affected_sessions` | int | `COUNT(DISTINCT s.id)` over the window and `providers` filter, where the session has at least one row in any selected card table **or** (when `session_title` is selected) is a title candidate — the union across targets. `confirm` must echo this number. |
| `affected_cards[<table>]` | int | Per-table count of rows that would be / were deleted. |
| `affected_cards["session_title"]` | int | Present when `session_title` is selected: the number of title candidates that would be / were marked. |
| `executed` | bool | `false` for dry-run; `true` for actual execute. |

**`session_title` target (nbrd).** Selecting it marks each *title candidate* in the window (sets `sessions.title_recompute_requested_at`); nothing is recomputed in the request. A title candidate is a **Codex** session with `first_user_message IS NULL`, or a **Cursor** session whose `first_user_message` still contains `<user_query>`. The precompute worker (bucket 4) then repairs each marked session from data already stored — stored objects are only read, never modified — and clears the mark:

- **Codex (fill-NULL only):** reads the main transcript's chunk 1 and derives the first human prompt exactly as sync ingest does (`event_msg` stream only, clamped to 8192 bytes). A session that gained a title in the meantime is left untouched; nothing derivable leaves the column `NULL` (never `""`).
- **Cursor (envelope-only):** unwraps the stored `<user_query>` envelope. An empty envelope is left as-is so the session stays listable; clean values are untouched.

Dry-run counts candidates from the database only; it does not predict per-session outcomes. The worker logs one line per session (`outcome`: `fixed` / `not_fixable` / `already_set` / `superseded`). A filled title makes a previously hidden Codex session listable and counted by Trends / cost-by-model immediately (both compute live); precomputed cards are **not** recomputed by this target — select the card types too.

Example — repair the Codex 0.149.1 title regression and its cards in one run:
```json
{
  "start_date": "2026-08-20T00:00:00Z",
  "card_types": ["session_card_code_activity", "session_card_tools", "session_card_redactions", "session_card_smart_recap", "session_title"],
  "providers": ["codex"],
  "reason": "Codex 0.149.1 wire-format regression",
  "dry_run": true
}
```

Run this before enabling any session retention that could delete the transcripts it reads.

**Partial-failure response (500):** the body includes `completed_batches` and `affected_sessions_executed` reporting progress before the failure, plus an `error` string. Already-committed batches remain invalidated; re-running the same window is safe.

**Errors:** 400 (validation, or — on execute — `confirm` missing or not equal to the freshly-counted affected-session count).

**Auth:** super-admin only (`admin.Middleware`).

### List Card Invalidations
```
GET /api/v1/admin/cards/invalidations
GET /api/v1/admin/cards/invalidations?correlation_id=<uuid>
```

Returns up to 500 most recent audit rows (ordered by `invalidated_at DESC`). Pass `correlation_id` to drill down into a single run.

**Response:**
```json
{
  "rows": [
    {
      "id": 42,
      "session_id": "...",
      "admin_user_id": 7,
      "admin_email": "admin@example.com",
      "invalidated_at": "2026-04-20T15:30:00Z",
      "card_types": ["session_card_tokens_v2"],
      "correlation_id": "0191a3e0-1234-7000-8000-aabbccddeeff",
      "reason": "Opus 4.7 pricing backfill"
    }
  ]
}
```

`admin_email` is empty (omitted) when the admin user has been deleted.

**Auth:** super-admin only.

---

### List Card Types
```
GET /api/v1/admin/cards/types
```

Returns the canonical list of invalidation targets — every card table name plus `session_title` — the single source of truth (`db.AllInvalidationTargets`) that drives the admin invalidation UI's checkboxes. The frontend renders the list verbatim so it can never drift; `POST /api/v1/admin/cards/invalidate` validates inbound `card_types` against this same list and `400`s unknown values.

**Response:**
```json
{
  "card_types": [
    "session_card_tokens_v2",
    "session_card_session",
    "session_card_tools",
    "session_card_code_activity",
    "session_card_conversation",
    "session_card_agents_and_skills",
    "session_card_redactions",
    "session_card_workflows",
    "session_card_smart_recap",
    "session_title"
  ]
}
```

**Auth:** super-admin only.

---

### List Unpriced Models
```
GET /api/v1/admin/unpriced-models
```

Returns model families seen in stored session data whose family is absent from the active pricing table (`pricing.json`). These cost out at $0 until priced and emit a backend `unknown model for pricing` warning; this surface makes a newly-released unpriced model visible without grepping logs. Bounded-cardinality: keyed by normalized family (e.g. `opus-9`, `gpt-9`), not the raw dated model id, and grouped by canonical provider. The `last_seen` value is the most recent analytics recompute time across the matching sessions — a proxy for "last seen", not a true ingestion time. Rows are ordered by session count descending.

**Response:**
```json
{
  "models": [
    {
      "provider": "claude-code",
      "family": "opus-9",
      "session_count": 42,
      "last_seen": "2026-06-16T12:00:00Z"
    }
  ]
}
```

An empty `models` array means every model family in stored session data is priced.

**Auth:** super-admin only.

---

### Session Insights: Provider Share
```
GET /api/v1/admin/session-insights/provider-share
```

Instance-wide session counts per time bucket and provider, for the admin Session Insights tab (c3ts). Covers every **listable** session on the instance (synced lines plus a summary or first user message), regardless of owner or sharing; `SHARE_ALL` makes no difference. Sessions are bucketed by `first_seen` in UTC. Never capped. Legacy `Claude Code` rows count as `claude-code`.

**Query parameters** (shared with the points endpoint):

| Param | Description |
|-------|-------------|
| `from` | Range start, inclusive: RFC3339 with a timezone, or `YYYY-MM-DD` (UTC midnight). Default: 30 days before `to`. |
| `to` | Range end, exclusive: RFC3339 with a timezone, or `YYYY-MM-DD`, which includes that whole day. Default: now. |
| `all` | `true` for all time (no lower bound). Cannot be combined with `from`. |
| `provider` | Canonical provider (`claude-code`, `codex`, `opencode`, `cursor`), case-insensitive. Repeatable and/or comma-separated. Omitted means every provider. |
| `user_id` | Narrow to one owner's sessions. Positive integer. |

`bucket_size` follows the range span: `day` up to 31 days, `week` (Monday starts) up to 366 days, `month` beyond. For `all=true` the span, and the response `from`, start at the earliest matching session (`to` when nothing matches). `buckets` lists only non-empty buckets in ascending order, so clients zero-fill from `from` to `to`. `totals` covers the whole range.

**Response:**
```json
{
  "from": "2026-03-01T00:00:00Z",
  "to": "2026-03-08T00:00:00Z",
  "bucket_size": "day",
  "buckets": [
    { "start": "2026-03-02T00:00:00Z", "counts": { "claude-code": 6, "codex": 2 } }
  ],
  "totals": { "claude-code": 6, "codex": 2 }
}
```

**Errors:** `400` for an unknown provider (including the legacy `Claude Code` form), an unparseable or timezone-less date, `from` not before `to`, a non-positive `user_id`, an invalid `all`, or `all` with `from`.

**Auth:** admin only (`SUPER_ADMIN_EMAILS` or `users.is_admin`).

---

### Session Insights: Session Points
```
GET /api/v1/admin/session-insights/points
```

One point per matching session for the Session Insights size scatter. Same scope and query parameters as provider share. When more than `limit` (5,000) sessions match, it returns a deterministic sample (ordered by `md5(id)`), which is stable for a given filter set. `total` counts every matching session, and `returned` is the number of points. Points are ordered by `first_seen`.

Per point: `title` uses the session list's precedence (custom title, suggested title, summary, first user message; empty when none). `repo` is the sanitized `owner/repo` form with no host or credentials. `lines` is the synced transcript line count. `tokens` is input + output from the `tokens_v2` card, as on Trends, and `cost_usd` is that card's `total_cost_usd`. `user_turns` comes from the conversation card and `duration_ms` from the session card. Each card-derived metric is `null` until the session has that card.

**Response:**
```json
{
  "total": 12840,
  "returned": 5000,
  "limit": 5000,
  "points": [
    {
      "id": "2a6f42e3-0000-4000-8000-000000000001",
      "first_seen": "2026-03-02T10:00:00Z",
      "provider": "claude-code",
      "title": "Refactor the sync worker",
      "owner_email": "ada@example.com",
      "repo": "acme/widgets",
      "branch": "main",
      "lines": 420,
      "tokens": 120000,
      "cost_usd": 1.85,
      "user_turns": 12,
      "duration_ms": 1800000
    }
  ]
}
```

**Errors:** as for provider share.

**Auth:** admin only (`SUPER_ADMIN_EMAILS` or `users.is_admin`).

---

### List Precompute Failures
```
GET /api/v1/admin/precompute-failures
```

Returns every (session, bucket) the background worker has quarantined after `5` consecutive failed precompute attempts in that bucket (6kbe). A quarantined session is excluded from that bucket's stale-session query, so it stops using worker cycles and `WORKER_MAX_SESSIONS` slots. A panic during an attempt is recovered and counted as a failure with the panic in `last_error` (`precompute <label> panicked: …`); an attempt that crashes the worker process outright (OOM, kill) also counts (`last_error` is then `worker exited during attempt`); a smart-recap quota skip or a shutdown does not. `bucket` is one of `regular_cards`, `smart_recap`, `search_index`, `session_title`. `provider` is the canonical session provider. `last_error` is the most recent error, truncated to 1 KB. Rows are ordered by `quarantined_at` descending.

**Response:**
```json
{
  "failures": [
    {
      "session_id": "2a6f42e3-0000-4000-8000-000000000001",
      "user_id": 1,
      "external_id": "019e3bb1-e75b-7423-b373-f8b8d573b237",
      "provider": "codex",
      "bucket": "regular_cards",
      "attempts": 5,
      "last_error": "parse rollout: token too long",
      "quarantined_at": "2026-10-19T12:00:00Z"
    }
  ]
}
```

An empty `failures` array means nothing is quarantined.

**Auth:** super-admin only.

---

### Release a Precompute Failure
```
POST /api/v1/admin/precompute-failures/release
```

Releases one quarantine: deletes the (session, bucket) row so the worker retries the session on its next cycle with a fresh attempt count. Releasing a row that is not quarantined is a no-op (`released: 0`). Logged as an `ADMIN_AUDIT` line with action `precompute.release`.

A successful on-view compute releases the matching quarantine too: `GET /api/v1/sessions/{id}/analytics` clears `regular_cards` after it computes and stores cards, and `smart_recap` after it generates a recap. A successful `POST /api/v1/sessions/{id}/analytics/smart-recap/regenerate` also clears `smart_recap`.

**Request:**
```json
{
  "session_id": "2a6f42e3-0000-4000-8000-000000000001",
  "bucket": "regular_cards"
}
```

**Response:**
```json
{ "released": 1 }
```

**Errors:** `400` if the body is not JSON, `session_id` is not a UUID, or `bucket` is not one of the four buckets.

**Auth:** super-admin only.

---

### Release All Precompute Failures
```
POST /api/v1/admin/precompute-failures/release-all
```

Releases every quarantine at once, for recovery after an outage (storage, database or LLM down for longer than about five worker cycles) quarantined many sessions. Rows still counting toward quarantine are kept. No request body. Logged as an `ADMIN_AUDIT` line with action `precompute.release_all` and the `released` count.

**Response:**
```json
{ "released": 12 }
```

**Auth:** super-admin only.

---

## Public API Endpoints (No Auth)

### Auth Config
```
GET /api/v1/auth/config
```

Returns the list of enabled authentication providers. No authentication required.

**Response:**
```json
{
  "providers": [
    {
      "name": "password",
      "display_name": "Password",
      "login_url": "/auth/password/login"
    },
    {
      "name": "github",
      "display_name": "GitHub",
      "login_url": "/auth/github/login"
    },
    {
      "name": "google",
      "display_name": "Google",
      "login_url": "/auth/google/login"
    },
    {
      "name": "oidc",
      "display_name": "Okta",
      "login_url": "/auth/oidc/login"
    }
  ],
  "features": {
    "shares_enabled": true,
    "saas_footer_enabled": false,
    "org_analytics_enabled": false,
    "password_auth_enabled": true,
    "smart_recap_enabled": false,
    "support_email": "support@example.com"
  },
  "version": {
    "current": "v0.4.1",
    "latest": "v0.5.0",
    "latest_url": "https://github.com/ConfabulousDev/confab-web/releases/tag/v0.5.0",
    "update_available": true,
    "update_severity": "recommended",
    "update_check_disabled": false,
    "update_check_failed": false
  }
}
```

| Field | Type | Description |
|-------|------|-------------|
| `providers[].name` | string | Provider identifier: `"password"`, `"github"`, `"google"`, or `"oidc"` |
| `providers[].display_name` | string | Human-readable name for the provider (e.g., `"GitHub"`, `"Okta"`) |
| `providers[].login_url` | string | Path to initiate login with this provider |
| `features.shares_enabled` | bool | Whether share creation is enabled (`true` when `ENABLE_SHARE_CREATION=true`) |
| `features.saas_footer_enabled` | bool | Whether the SaaS footer is shown (`true` when `ENABLE_SAAS_FOOTER=true`) |
| `features.org_analytics_enabled` | bool | Whether org-wide analytics is enabled (`true` when `ENABLE_ORG_ANALYTICS=true`). See [Organization Analytics](#organization-analytics) for privacy implications |
| `features.password_auth_enabled` | bool | Whether password-based authentication is enabled |
| `features.smart_recap_enabled` | bool | Whether smart recap generation is active: `true` only when `SMART_RECAP_ENABLED=true` **and** the selected provider's API key and `SMART_RECAP_MODEL` are set |
| `features.support_email` | string | Support contact email address (from `SUPPORT_EMAIL` env var, defaults to `"support@example.com"`) |
| `version.current` | string | Running backend build tag (e.g., `"v0.4.1"`). Empty in local dev (`go run` without ldflags). |
| `version.latest` | string | Latest stable release tag on GitHub. Omitted when the check is disabled or the GitHub fetch failed. |
| `version.latest_url` | string | URL of the latest release notes (GitHub `html_url`). Omitted with `latest`. |
| `version.update_available` | bool | `true` when the frontend should show the update badge. Forced `true` in local dev (empty `current`) so the badge is visible during development. Equivalent to `update_severity != ""`. |
| `version.update_severity` | string | Grades the badge's loudness by how far behind the build is. `"available"` (patch-only behind, or dev build) → regular badge "Update available"; `"recommended"` (minor or major behind) → red badge "Update recommended". Omitted when there is no update to badge. |
| `version.update_check_disabled` | bool | `true` when the operator set `DISABLE_UPDATE_CHECK=true` or `ENABLE_SAAS_FOOTER=true` (SaaS users can't self-upgrade). |
| `version.update_check_failed` | bool | `true` when the most recent GitHub fetch failed; cached for 15 min before retrying. |

Providers are returned in order: password, GitHub, Google, OIDC. Only enabled providers are included.

The `version` object surfaces the running backend build alongside the latest GitHub release so the frontend can render the "Update available" badge. The backend caches the GitHub response for 6 hours (15 minutes on failure) and never blocks the caller for longer than 3 seconds. See [`internal/updatecheck`](internal/updatecheck/) for details.

### Backend Version
```
GET /api/v1/version
```

Reports what build this backend *is*. No authentication required and **no external dependency** — it never touches the database, the update checker, or the network, so it's always fast and safe for liveness probes, post-deploy verification, and the CLI capability probe. "Is there a newer release available?" is a separate question that stays in [`/api/v1/auth/config`](#auth-config) (which does fetch from GitHub).

**Response:**
```json
{
  "version": "v0.4.3",
  "commit": "224ede8a1b2c3d4e5f60718293a4b5c6d7e8f901",
  "build_time": "2026-05-29T21:00:00Z",
  "go_version": "go1.26.3"
}
```

| Field | Type | Description |
|-------|------|-------------|
| `version` | string | Running backend build tag (e.g., `"v0.4.3"`). Reports `"dev"` for non-release builds (`go run`, or a `flyctl` deploy without a release tag). |
| `go_version` | string | Go runtime version the binary was built with (`runtime.Version()`). |
| `commit` | string | Full git SHA the binary was built from. Set via `-ldflags` at build time; **omitted** when unset (e.g. `go run` dev build). |
| `build_time` | string (RFC 3339) | UTC timestamp of the build. Set via `-ldflags` at build time; **omitted** when unset. |

`commit` and `build_time` are injected at build time (see `Dockerfile`, `.github/workflows/release.yml`, and `deploy-to-fly.sh`); `version` and `go_version` are always present. Unlike `version.current` in `/api/v1/auth/config`, this endpoint carries no update-check fields.

### Capabilities
```
GET /api/v1/capabilities
```

Advertises optional backend features so a newer CLI can gate behavior on what
this (possibly older, self-hosted) backend supports. No authentication required
and **no external dependency** — the signal is static for a given build. The
response body **is** the capabilities map (no outer wrapper).

**Response:**
```json
{
  "workflow_files": true,
  "workflow_journal": true,
  "opencode_subagents": true,
  "session_list": true
}
```

| Field | Type | Description |
|-------|------|-------------|
| `workflow_files` | bool | Backend resolves path-encoded workflow subagent file names (`subagents/workflows/<runId>/agent-<id>.jsonl`) and attributes their tokens. |
| `workflow_journal` | bool | Backend accepts, stores, and serves the `workflow_journal` file_type (the run journal), excluding it from analytics. See [Workflow files](#workflow-files). |
| `opencode_subagents` | bool | Backend ingests OpenCode subagent JSONL files uploaded as `file_type='agent'` under the root session and aggregates their tokens / tools / code-activity / agents into the parent session's analytics (Codex-style merge; Conversation card stays main-only). CF-539. |
| `session_list` | bool | Backend serves [`GET /api/v1/sessions/owned`](#list-owned-sessions), the API-key listing of the caller's own sessions (e6e0). The CLI's `confab list` joins backend sessions in only when this is `true`. |

All fields are always `true` on a build that ships this endpoint — its very
presence is the signal. **Older backends omit this endpoint entirely** (404);
the CLI reads that as "all advertised capabilities unsupported" and skips those
uploads (or, for `session_list`, lists local sessions only), keeping the rollout order safe (backend first, then CLI). New
capability fields may be added over time; clients must treat any absent field
as `false`.

### Model Pricing
```
GET /api/v1/pricing
```

Returns the effective per-million-token model price table. No authentication required. The frontend reads it at bootstrap to cost out token usage client-side; downstream self-hosted backends pull it from code.confabulous.dev to refresh their own table without a redeploy.

**Response:**
```json
{
  "schema_version": 0,
  "updated_at": "2026-05-29T00:00:00Z",
  "pricing": {
    "claude-code": {
      "opus-4-7": { "input": 5, "output": 25, "cacheWrite": 6.25, "cacheWrite1h": 10, "cacheRead": 0.5 }
    },
    "codex": {
      "gpt-5": { "input": 1.25, "output": 10, "cacheWrite": 0, "cacheWrite1h": 0, "cacheRead": 0.125 }
    }
  }
}
```

| Field | Type | Description |
|-------|------|-------------|
| `schema_version` | int | Document format version (currently `0`). A reader rejects a version higher than it understands and falls back to its embedded table. |
| `updated_at` | string (RFC 3339) | When the price data was last changed. Drives "freshest-wins": a self-hosted backend adopts a remote table only when it is strictly newer than its embedded copy. |
| `pricing` | object | Provider (`claude-code` / `codex`) → model family → rates. Rates are USD per million tokens. `cacheWrite` is the 5-minute cache-creation rate (1.25x input for Claude); `cacheWrite1h` is the 1-hour rate (2x input). When `cacheWrite1h` is absent or `0`, 1-hour cache tokens fall back to the `cacheWrite` rate (so older/remote docs never bill them at $0). OpenAI rows always carry `cacheWrite1h: 0` (no 1-hour tier) and put the cached-input rate in `cacheRead`; their `cacheWrite` is non-zero on the families that publish one (1.25x short-context input on the 5.6 and 6 families) and `0` on those that don't. |

**Caching:** sent with `Cache-Control: public, max-age=<refresh-interval>` (default 7200s) — a tiny, edge-cacheable payload. The serving backend refreshes its own table from `PRICING_SOURCE_URL` lazily (2h on success, 15m on failure) and always returns a valid table (its embedded floor at worst). See [`internal/pricingsource`](internal/pricingsource/) for details.

---

## Utility Endpoints

| Endpoint | Description |
|----------|-------------|
| `GET /health` | Health check. Response: `{"status": "ok"}` |
| `GET /help/delete-account` | Account deletion help page |
| `GET /install` | `301` redirect to the CLI install script (`https://raw.githubusercontent.com/ConfabulousDev/confab/main/install.sh`) |
| `GET /` | API info: `{"service": "confab-backend", "version": "v1"}`. Registered only when `STATIC_FILES_DIR` is unset; otherwise the frontend is served. |

---

## Error Responses

Most errors return JSON:
```json
{
  "error": "Error message here"
}
```

Some responses are `text/plain` instead (Go's `http.Error`: the bare message plus a newline). Check `Content-Type` before parsing an error body. The text/plain surfaces are:

| Source | Statuses | Example body |
|--------|----------|--------------|
| Auth middlewares (`RequireAPIKey`, `RequireSession`, `RequireSessionOrAPIKey`, `OptionalAuth`) on every authenticated route | 401, 403 | `Unauthorized`, `Missing Authorization header`, `Invalid Authorization header format`, `Invalid API key`, `Authentication required` (401); `Account deactivated`, `Email domain not permitted` (403) |
| Admin middleware (`/api/v1/admin/*`) | 401, 403, 500 | `Forbidden` |
| Rate limiters (global and per-group) | 429 | `Rate limit exceeded. Please try again later.` |
| Content-Type check on `/api/v1` POST/PUT/PATCH | 415 | `Content-Type must be application/json` |
| Device-code issuance (`POST /auth/device/code`) | 400, 500 | `Failed to create device code` |
| Device verification form parse (`POST /auth/device/verify`) | 400 | `Invalid form` (other failures render an HTML page) |
| OAuth login and callback routes (`/auth/{github,google,oidc}/...`) | 400, 500 | `Invalid state parameter`, `Missing code parameter` (eligibility failures redirect to `/login` instead) |
| Password login form parse (`POST /auth/password/login`) | 400 | `Invalid form data` (other failures redirect to `/login`) |
| CLI authorize (`GET /auth/cli/authorize`) | 400, 500 | `Callback must be localhost` |

The read-only 403 (see [Read-Only Identity](#read-only-identity-cf-483-demo-mode)) and the CSRF 403 are JSON. The device-code token exchange (`POST /auth/device/token`) uses the OAuth device-flow JSON shape (`{"error": "access_denied"}`).

Common HTTP status codes:
- `400` - Bad request (validation error)
- `401` - Unauthorized (missing/invalid auth)
- `403` - Forbidden (CSRF validation failure, insufficient permissions, email domain not permitted)
- `404` - Not found
- `409` - Conflict (e.g., API key limit reached — the error message includes the actual maximum, e.g. "maximum of 500 API keys")
- `415` - Unsupported media type (missing or non-JSON `Content-Type` on a request with a body)
- `429` - Too many requests (rate limited)
- `500` - Internal server error

---

## Rate Limits

| Endpoint Group | Limit | Burst |
|----------------|-------|-------|
| Global | 100 req/sec | 200 |
| Auth endpoints (every `/auth/*` route, including the `GET /auth/device` page) | 1 req/sec | 30 |
| Upload endpoints | 2.78 req/sec (10k/hour) | 2000 |
| Validation | 0.5 req/sec | 10 |
| External API | 30 req/sec | 60 |
| Client error reports | 0.5 req/sec | 5 |

Upload rate limiting is per-user (not per-IP) to support backfill scenarios.
External API rate limiting is per-user (keyed by authenticated user ID).
Auth, validation and client-error limits are per client IP.

---

## Email Domain Restrictions

When `ALLOWED_EMAIL_DOMAINS` is set (comma-separated list of domains), only users with matching email domains can access the instance. This applies to all authentication methods.

| Auth Path | Rejection Response |
|-----------|--------------------|
| OAuth callbacks (GitHub, Google, OIDC) | Redirect to `/login?error=access_denied&error_description=Your email domain is not permitted...` |
| Password login | Redirect to `/login?error=Your email domain is not permitted...` |
| API key requests | `403 Forbidden` with body `"Email domain not permitted"` |
| Session-authenticated requests | `403 Forbidden` with body `"Email domain not permitted"` |
| CLI authorize (`/auth/cli/authorize`) | Redirect to `/login?error=access_denied&error_description=Your email domain is not permitted...` (session cookie cleared, no key minted) |
| Device code verification | `403 Forbidden` with HTML error `"Your email domain is not permitted"` |
| Device code token exchange | `403 Forbidden` with JSON `{"error": "access_denied"}` |
| Optional auth endpoints (session detail, analytics, sync file, GitHub links list) | `401 Unauthorized` with `"Authentication required"` (anonymous access blocked) |
| Admin user creation (`POST /api/v1/admin/users`) | `400 Bad Request` with JSON `{"error": "Email domain not permitted"}` |

**Behavior:**
- Empty/unset `ALLOWED_EMAIL_DOMAINS` = no restriction (all domains allowed, backwards compatible)
- Strict domain match: `company.com` matches `@company.com` but NOT `@eng.company.com`
- Case-insensitive comparison
- Invalid domain entries cause fatal startup error
- A non-empty value that contains no domains (only commas or whitespace) causes a fatal startup error rather than silently allowing all domains
- `/api/v1/auth/config` does NOT expose domain restrictions

---

## Request Body Size Limits

| Size | Limit | Used For |
|------|-------|----------|
| XS | 2 KB | Every GET/HEAD/DELETE request (applied router-wide), and some small POSTs |
| S | 16 KB | Auth tokens, simple metadata |
| M | 128 KB | API keys, shares, session updates |
| L | 2 MB | Batch operations |
| XL | 16 MB | Sync chunk uploads |

---

## Read-Only Identity (CF-483 Demo Mode)

When the server is configured with `DEMO_IDENTITY_EMAIL`, requests resolving to the demo user (whether via auto-impersonated session cookie or — should it occur — a leaked API key) get the following uniform error on any mutating method:

**Endpoints affected:** Any `POST`, `PUT`, `PATCH`, or `DELETE` under `/api/v1` when the resolved user has `read_only=true`.

**Response:** `403 Forbidden`

```json
{
  "error": "read_only_user",
  "message": "This identity is read-only."
}
```

GET/HEAD/OPTIONS requests pass through unchanged. The check fires from the `enforceReadOnly` middleware chained inside every auth middleware; it cannot be bypassed by adding a new route group. When `DEMO_IDENTITY_EMAIL` is unset, no user has `read_only=true` and this error never appears.
