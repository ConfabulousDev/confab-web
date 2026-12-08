// Package codex parses OpenAI Codex rollout JSONL files into a normalized
// representation suitable for analytics, smart recap, and search indexing.
//
// The on-disk format is the Codex CLI's rollout — one JSON object per line —
// with five top-level types: session_meta, turn_context, response_item,
// event_msg, and compacted. ParseRollout consumes the rollout bytes and returns
// a ParsedRollout aggregating turns, token usage, model info, and compactions.
//
// The parser is permissive: unknown line and payload types are skipped silently
// (forward compatibility); JSON-decode failures (of the line or of a known
// payload type) and lines over the 32 MiB cap are recorded as ValidationErrors
// but do not abort the parse; and files that end mid-turn leave the last turn
// open.
package codex

import "time"

// ParsedRollout is the full normalized output of ParseRollout.
type ParsedRollout struct {
	Turns            []Turn
	TokenUsage       TokenUsage
	Model            string         // from session_meta.model (older CLIs) or the first turn_context.model
	ModelProvider    string         // from session_meta (e.g. "openai")
	CWD              string         // from session_meta
	CLIVersion       string         // from session_meta.cli_version (e.g. "0.130.0")
	GitInfo          map[string]any // from session_meta (passthrough)
	Compactions      []CompactionEvent
	ValidationErrors []ValidationError
	TotalLines       int

	// SkillInvocations records every <skill>...</skill> user-message block.
	// Order is rollout order.
	SkillInvocations []SkillInvocation

	// SubagentSpawns records every spawn_agent function_call observed on the
	// parent side, progressively filled in as the matching function_call_output
	// and wait_agent results arrive. Order is rollout order.
	SubagentSpawns []SubagentSpawn

	// AvailableSkills is the catalog enumerated in the first developer-role
	// <skills_instructions> block. Ephemeral — not persisted in any card.
	// Subsequent <skills_instructions> blocks (rare) are ignored.
	AvailableSkills []SkillAvailable
}

// SkillInvocation is one <skill>...</skill> user-message block.
//
// Codex injects a synthetic user-role message whose input_text wraps the entire
// SKILL.md (frontmatter + body) between <skill> tags. The parser extracts the
// metadata fields here and drops the whole block from the surfaced Message.Text.
type SkillInvocation struct {
	Name      string    // from <name> tag
	Path      string    // from <path> tag (absolute file path to SKILL.md)
	Timestamp time.Time // timestamp of the response_item carrying the block
}

// SubagentSpawn is one parent-side spawn_agent function_call paired with its
// matching wait_agent status (when available). spawn_agent / wait_agent are
// excluded from the generic Turn.ToolCalls list — they only appear here.
//
// Built progressively:
//   - spawn_agent function_call fills CallID, AgentType, Message, ReasoningEffort,
//     ForkContext, Timestamp.
//   - spawn_agent function_call_output fills ResultAgentID, ResultNickname.
//   - wait_agent function_call_output fills Completed, CompletionStatus,
//     CompletionText. <subagent_notification> user messages are dropped as
//     injected context and never fill these fields.
//
// Orphan spawns (no matching wait_agent before the rollout ends) keep
// Completed=false and bucket as errors in the AgentsAndSkills card.
type SubagentSpawn struct {
	CallID           string    // function_call.call_id of the spawn_agent
	AgentType        string    // arguments.agent_type (== child's agent_role)
	Message          string    // arguments.message (the prompt sent to child)
	ReasoningEffort  string    // optional
	ForkContext      bool      // optional; carried for future drill-down, not bucketed on
	ResultAgentID    string    // spawn_agent output.agent_id (== child thread id)
	ResultNickname   string    // spawn_agent output.nickname
	Completed        bool      // true iff wait_agent status == "completed"
	CompletionStatus string    // raw status key from wait_agent: "completed" | "failed" | "" (orphan)
	CompletionText   string    // body of the status, truncated at 1000 chars
	Timestamp        time.Time // when spawn_agent fired
}

// SkillAvailable is one entry in the <skills_instructions> catalog. Ephemeral.
type SkillAvailable struct {
	Name        string
	Description string
	Path        string
}

// Turn is one task_started → task_complete cycle (or an implicit/open turn
// when those markers are missing).
type Turn struct {
	TurnID             string
	StartedAt          *time.Time // from task_started.started_at (unix seconds)
	CompletedAt        *time.Time // from task_complete.completed_at
	DurationMs         *int64     // task_complete.duration_ms
	TimeToFirstTokenMs *int64     // task_complete.time_to_first_token_ms
	Model              string     // task_started.model or turn_context.model; falls back to ParsedRollout.Model
	UserMessages       []Message
	AssistantMessages  []Message
	ToolCalls          []ToolCall
	ReasoningCount     int // count of reasoning items (encrypted or otherwise)

	// FileEdits are the file changes reported by >=0.149.1 `item_completed`
	// FileChange items, flattened from the item's per-path map and sorted by
	// path so downstream accumulation never depends on map iteration order.
	// Empty for <=0.130.0 rollouts, where edits arrive as `apply_patch` tool
	// calls carrying a `*** Begin Patch` envelope instead.
	FileEdits []FileEdit

	// ParsedCommands is Codex's own classification of each shell command in a
	// >=0.149.1 `CommandExecution` item — `item.parsed_cmd[]`, in rollout
	// order. Empty for <=0.130.0 rollouts, whose `exec_command` calls carry no
	// equivalent signal.
	ParsedCommands []ParsedCommand
}

// ParsedCommand is one `item.parsed_cmd[]` entry. Kind is its `type`: observed
// values are "read", "search", "list_files" and "unknown", but the list is
// open, so consumers must bucket explicitly and never treat an unrecognized
// kind as a default. Path is the file or directory the command named (a "read"
// names its file), as Codex wrote it — often relative to the session cwd; empty
// when the entry has none (e.g. "unknown").
type ParsedCommand struct {
	Kind string
	Path string
}

// FileEdit is one file touched by a >=0.149.1 `event_msg` FileChange item.
// Which body field is populated follows the change type:
//
//	"update" → UnifiedDiff ("@@ …" hunks; no ---/+++ file header)
//	"add"    → Content (the full new file text)
//
// No captured rollout contains a delete, so which body field one would carry
// is unverified. An entry with neither field set still counts as a touched
// file, contributing zero added and zero removed lines.
type FileEdit struct {
	Path        string    // absolute path — the key of item.changes
	ChangeType  string    // raw change type: "add" | "update" | …
	UnifiedDiff string    // set for "update"
	Content     string    // set for "add"
	Timestamp   time.Time // timestamp of the carrying event_msg
}

// Message is one user or assistant message from response_item.message.
type Message struct {
	Role      string // "user" | "assistant"
	Text      string // concatenated input_text/output_text blocks, joined with "\n"
	Phase     string // assistant: "commentary" | "final"; empty for user
	Timestamp time.Time
}

// ToolCall is a function_call / custom_tool_call paired with its output.
type ToolCall struct {
	CallID     string
	Name       string // function name; "<unknown>" if output arrives without a preceding call
	Arguments  string // raw arguments JSON (function_call) or input string (custom_tool_call)
	Output     string // *_output.output; a content-block list is joined (text blocks by "\n", images as "[image]"); exec_command preamble stripped
	Status     string // "pending" | "completed" | "failed" (exec_command: exit code; exec/wait: a "Script failed" header)
	ExitCode   *int   // exec_command only
	WallTimeMs *int   // exec_command only
	Timestamp  time.Time
}

// TokenUsage is the rollout's own token usage: the sum of each
// event_msg.token_count's per-request last_token_usage, counting re-emitted
// events once. It is not the wire's running total_token_usage, so it excludes
// usage a forked thread inherited from its parent and survives the running
// total restarting (resume, compaction). See the package README for the rule.
//
// CachedInputTokens and CacheWriteInputTokens are both subsets of InputTokens
// (OpenAI's API semantics — not separate counts). Callers that bill them at
// their own rates must subtract both from input before applying the uncached
// rate.
type TokenUsage struct {
	InputTokens           int64
	CachedInputTokens     int64
	CacheWriteInputTokens int64
	OutputTokens          int64
	ReasoningOutputTokens int64
	TotalTokens           int64
}

// CompactionEvent records one `compacted` line in the rollout.
type CompactionEvent struct {
	Timestamp        time.Time
	ReplacementCount int // len(replacement_history)
}

// ValidationError is a parse anomaly. Most are per-line failures: the line
// still counts toward TotalLines but is not otherwise processed. Two are the
// exception: an orphan tool output is still recorded as a synthetic
// "<unknown>" ToolCall, and a compacted line still records its
// CompactionEvent.
type ValidationError struct {
	Line int // 1-based
	// Type is "" for unreadable and over-cap lines; the line's top-level type
	// ("session_meta", "response_item", "event_msg", …) for payload decode
	// failures; and the output's payload type ("function_call_output" /
	// "custom_tool_call_output") for orphan outputs.
	Type string
	// Reason starts with "<kind> decode: " for decode failures, where kind is
	// "payload.type", the payload's type, or the top-level type when the
	// payload has no type (session_meta, turn_context, compacted).
	Reason string
}
