package codex

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// maxLineBytes is the longest rollout line ParseRollout decodes; a longer line
// is skipped with a ValidationError instead of aborting the parse. Command
// output is inlined into its line, so real lines reach several MB. The cap
// sits above the 16 MB upload body bound (api.MaxBodyXL) on purpose: it never
// drops uploaded data and only guards inputs that came another way.
const maxLineBytes = 32 * 1024 * 1024

// skillBlockPattern matches one <skill>...</skill> wrapper inside a content
// block that isSkillBlock already classified. Case-insensitive like the
// classifier; non-greedy so several wrappers in one block extract
// individually.
var skillBlockPattern = regexp.MustCompile(`(?is)<skill>(.*?)</skill>`)

// skillNamePattern / skillPathPattern extract the inner metadata tags. Use
// raw (non-multiline) regex; the tags are guaranteed by Codex to sit on
// their own lines but we accept any whitespace around them.
var skillNamePattern = regexp.MustCompile(`<name>\s*(.+?)\s*</name>`)
var skillPathPattern = regexp.MustCompile(`<path>\s*(.+?)\s*</path>`)

// skillsInstructionsBlockPattern extracts the entire <skills_instructions>
// body from the first developer-role message.
var skillsInstructionsBlockPattern = regexp.MustCompile(`(?s)<skills_instructions>(.*?)</skills_instructions>`)

// skillCatalogEntryPattern matches one bullet from the Available skills list:
//
//   - <name>: <description> (file: <path>)
var skillCatalogEntryPattern = regexp.MustCompile(`^-\s+(\S+?):\s+(.+?)\s+\(file:\s+(.+?)\)\s*$`)

// maxCompletionTextLen caps SubagentSpawn.CompletionText to keep ParsedRollout
// memory bounded (Codex subagent outputs can run into hundreds of KB).
const maxCompletionTextLen = 1000

// execOutputSentinel separates the Codex exec_command output preamble from
// the actual command output. The sentinel sits on its own line, so we match
// either at start-of-string or after a newline.
const execOutputSentinel = "Output:\n"

// scriptFailedHeader opens the output of a code-mode `exec` / `wait` call whose
// script threw: Codex's own failure verdict, as an exit code is for
// exec_command. Completed and still-running scripts print "Script completed" /
// "Script running …" instead.
const scriptFailedHeader = "Script failed"

// execExitPattern parses "Process exited with code N" from the preamble.
var execExitPattern = regexp.MustCompile(`Process exited with code\s+(-?\d+)`)

// execWallPattern parses "Wall time: X seconds" (X may be float).
var execWallPattern = regexp.MustCompile(`Wall time:\s+([0-9.]+)\s*seconds?`)

// rawLine is the top-level JSONL envelope. payload is held as raw bytes so
// each line type can decode its payload through its own typed struct.
type rawLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

// payloadType peeks at payload.type without committing to a full schema.
type payloadType struct {
	Type string `json:"type"`
}

// ParseRollout parses a Codex JSONL file and returns a normalized rollout.
// See package documentation for the parsing contract. The error return is kept
// for API stability; ParseRollout always returns a nil error.
func ParseRollout(raw []byte) (*ParsedRollout, error) {
	rollout := &ParsedRollout{
		GitInfo: map[string]any{},
	}
	p := &parser{out: rollout}

	lineNum := 0
	for data := range bytes.Lines(raw) {
		lineNum++
		// Drop "\n" then one "\r", as bufio.ScanLines does.
		data = bytes.TrimSuffix(bytes.TrimSuffix(data, []byte("\n")), []byte("\r"))
		if len(bytes.TrimSpace(data)) == 0 {
			continue
		}
		rollout.TotalLines++

		if len(data) > maxLineBytes {
			rollout.ValidationErrors = append(rollout.ValidationErrors, ValidationError{
				Line:   lineNum,
				Reason: fmt.Sprintf("line exceeds %d MiB cap (%d bytes); skipped", maxLineBytes>>20, len(data)),
			})
			continue
		}

		var line rawLine
		if err := json.Unmarshal(data, &line); err != nil {
			rollout.ValidationErrors = append(rollout.ValidationErrors, ValidationError{
				Line:   lineNum,
				Reason: "JSON decode: " + err.Error(),
			})
			continue
		}

		ts, _ := time.Parse(time.RFC3339Nano, line.Timestamp)
		p.dispatch(line.Type, ts, line.Payload, lineNum)
	}

	p.closeOpenTurn()
	return rollout, nil
}

// parser holds the streaming state machine used during ParseRollout.
type parser struct {
	out *ParsedRollout
	// active is the in-progress turn (nil between task_complete and the next
	// task_started / implicit-turn trigger).
	active *Turn
	// callIndex maps call_id → (turnIdx, toolCallIdx) so out-of-order tool
	// outputs can update the right ToolCall even after their turn closed.
	callIndex map[string]callRef
	// spawnIndex maps spawn_agent call_id → index into out.SubagentSpawns
	// so the matching function_call_output (and later wait_agent results)
	// can update the right record.
	spawnIndex map[string]int
	// waitCallIDs is the set of wait_agent call_ids seen so far. Membership
	// is enough to route a function_call_output to applyWaitAgentOutput —
	// the spawn-to-update lookup goes through spawnAgentIDIndex instead.
	waitCallIDs map[string]struct{}
	// spawnAgentIDIndex maps spawned ResultAgentID → index into
	// out.SubagentSpawns, used by wait_agent output resolution.
	spawnAgentIDIndex map[string]int
	// skillsCatalogPopulated guards against capturing a second
	// <skills_instructions> block (e.g. after compaction).
	skillsCatalogPopulated bool
	// prevTotal is the previous token_count's total_token_usage (nil before
	// the first one). It detects re-emitted events and backs the total-only
	// fallback in addTokenCount.
	prevTotal *tokenCountTotals
}

type callRef struct {
	turnIdx int
	toolIdx int
}

// dispatch routes a parsed line to its handler based on top-level type.
func (p *parser) dispatch(typ string, ts time.Time, payload json.RawMessage, lineNum int) {
	switch typ {
	case "session_meta":
		p.handleSessionMeta(payload, lineNum)
	case "turn_context":
		p.handleTurnContext(payload, lineNum)
	case "response_item":
		p.handleResponseItem(ts, payload, lineNum)
	case "event_msg":
		p.handleEventMsg(ts, payload, lineNum)
	case "compacted":
		p.handleCompacted(ts, payload, lineNum)
	default:
		// Forward-compat: unknown top-level types are silently skipped.
	}
}

// decode unmarshals one line's typed payload into v. A failure is recorded as a
// ValidationError carrying the line, its top-level type and the payload kind
// (payload.type, or the top-level type when the payload has none), and decode
// returns false so the caller skips the line.
func (p *parser) decode(raw json.RawMessage, v any, lineNum int, typ, kind string) bool {
	if err := json.Unmarshal(raw, v); err != nil {
		p.out.ValidationErrors = append(p.out.ValidationErrors, ValidationError{
			Line: lineNum, Type: typ, Reason: kind + " decode: " + err.Error(),
		})
		return false
	}
	return true
}

// ----------------------------------------------------------------------------
// session_meta
// ----------------------------------------------------------------------------

type sessionMetaPayload struct {
	Model         string         `json:"model"`
	ModelProvider string         `json:"model_provider"`
	CWD           string         `json:"cwd"`
	Git           map[string]any `json:"git"`
	CLIVersion    string         `json:"cli_version"`
}

func (p *parser) handleSessionMeta(raw json.RawMessage, lineNum int) {
	var meta sessionMetaPayload
	if !p.decode(raw, &meta, lineNum, "session_meta", "session_meta") {
		return
	}
	if meta.Model != "" {
		p.out.Model = meta.Model
	}
	if meta.ModelProvider != "" {
		p.out.ModelProvider = meta.ModelProvider
	}
	if meta.CWD != "" {
		p.out.CWD = meta.CWD
	}
	if len(meta.Git) > 0 {
		p.out.GitInfo = meta.Git
	}
	if meta.CLIVersion != "" {
		p.out.CLIVersion = meta.CLIVersion
	}
}

// ----------------------------------------------------------------------------
// turn_context
// ----------------------------------------------------------------------------

type turnContextPayload struct {
	Model string `json:"model"`
}

// handleTurnContext fills Model from the per-turn envelope. Codex CLI
// ~0.130+ moved `model` out of session_meta into turn_context; without this
// the rollout's Model stays empty and pricing falls back to $0. Session-
// level Model is only filled when unset (session_meta wins for older
// rollouts that carry both); the active turn picks up the model when
// task_started didn't carry one.
func (p *parser) handleTurnContext(raw json.RawMessage, lineNum int) {
	var tc turnContextPayload
	if !p.decode(raw, &tc, lineNum, "turn_context", "turn_context") {
		return
	}
	if tc.Model == "" {
		return
	}
	if p.out.Model == "" {
		p.out.Model = tc.Model
	}
	if p.active != nil && p.active.Model == "" {
		p.active.Model = tc.Model
	}
}

// ----------------------------------------------------------------------------
// response_item
// ----------------------------------------------------------------------------

type responseMessagePayload struct {
	Role    string                 `json:"role"`
	Content []responseContentBlock `json:"content"`
	Phase   string                 `json:"phase"`
}

type responseContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// toolOutputText is a tool output's `output`. Older CLIs write a string; Codex
// CLI >=0.149.1 writes exec / wait / js results as a list of content blocks.
// A list decodes to its non-empty text blocks joined with "\n", each image
// block becoming an "[image]" line in place, so the image data itself is never
// held. Any other JSON kind is a decode error.
type toolOutputText string

func (o *toolOutputText) UnmarshalJSON(data []byte) error {
	switch {
	case string(data) == "null":
		return nil
	case len(data) > 0 && data[0] == '"':
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*o = toolOutputText(s)
		return nil
	case len(data) > 0 && data[0] == '[':
		var blocks []responseContentBlock
		if err := json.Unmarshal(data, &blocks); err != nil {
			return err
		}
		parts := make([]string, 0, len(blocks))
		for _, b := range blocks {
			switch b.Type {
			case "input_text", "output_text":
				if b.Text != "" {
					parts = append(parts, b.Text)
				}
			case "input_image", "output_image":
				parts = append(parts, "[image]")
			}
		}
		*o = toolOutputText(strings.Join(parts, "\n"))
		return nil
	default:
		return errors.New("output is neither a string nor a list of content blocks")
	}
}

type functionCallPayload struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	CallID    string `json:"call_id"`
}

// toolCallOutputPayload is a function_call_output or custom_tool_call_output.
type toolCallOutputPayload struct {
	CallID string         `json:"call_id"`
	Output toolOutputText `json:"output"`
}

type customToolCallPayload struct {
	Name   string `json:"name"`
	Input  string `json:"input"`
	CallID string `json:"call_id"`
	Status string `json:"status"`
}

type webSearchCallPayload struct {
	Status string         `json:"status"`
	Action map[string]any `json:"action"`
}

func (p *parser) handleResponseItem(ts time.Time, raw json.RawMessage, lineNum int) {
	var pt payloadType
	if !p.decode(raw, &pt, lineNum, "response_item", "payload.type") {
		return
	}

	switch pt.Type {
	case "message":
		var msg responseMessagePayload
		if !p.decode(raw, &msg, lineNum, "response_item", pt.Type) {
			return
		}
		p.handleMessage(ts, msg)
	case "function_call":
		var fc functionCallPayload
		if !p.decode(raw, &fc, lineNum, "response_item", pt.Type) {
			return
		}
		// spawn_agent and wait_agent are subagent-management calls, not
		// generic tool invocations. Route them out of Turn.ToolCalls so
		// they don't pollute the Tools card; analytics consumes them via
		// out.SubagentSpawns (CF-443).
		if fc.Name == "spawn_agent" {
			p.ensureTurn(ts)
			p.openSpawnAgent(ts, fc.CallID, fc.Arguments)
			return
		}
		if fc.Name == "wait_agent" {
			p.rememberWaitAgentCall(fc.CallID)
			return
		}
		p.ensureTurn(ts)
		p.openToolCall(ts, fc.CallID, fc.Name, fc.Arguments)
	case "function_call_output":
		var out toolCallOutputPayload
		if !p.decode(raw, &out, lineNum, "response_item", pt.Type) {
			return
		}
		if idx, ok := p.spawnIndex[out.CallID]; ok {
			p.applySpawnAgentOutput(idx, string(out.Output))
			return
		}
		if _, ok := p.waitCallIDs[out.CallID]; ok {
			p.applyWaitAgentOutput(string(out.Output))
			return
		}
		p.closeToolCallOutput(ts, out, pt.Type, lineNum)
	case "custom_tool_call":
		var ct customToolCallPayload
		if !p.decode(raw, &ct, lineNum, "response_item", pt.Type) {
			return
		}
		p.ensureTurn(ts)
		p.openToolCall(ts, ct.CallID, ct.Name, ct.Input)
		// Some custom tool calls (e.g. apply_patch) report a terminal status
		// inline rather than via a later *_output event. Other statuses fall
		// through to "pending" for a subsequent *_output to resolve. CF-438.
		if ct.Status == "completed" || ct.Status == "failed" {
			if ref, ok := p.callIndex[ct.CallID]; ok {
				p.toolCallAt(ref).Status = ct.Status
			}
		}
	case "custom_tool_call_output":
		var out toolCallOutputPayload
		if !p.decode(raw, &out, lineNum, "response_item", pt.Type) {
			return
		}
		p.closeToolCallOutput(ts, out, pt.Type, lineNum)
	case "reasoning":
		p.ensureTurn(ts)
		// Encrypted-content reasoning has no displayable text; we only count it.
		// Same applies for non-encrypted reasoning (content may carry summary).
		p.active.ReasoningCount++
	case "web_search_call":
		var ws webSearchCallPayload
		if !p.decode(raw, &ws, lineNum, "response_item", pt.Type) {
			return
		}
		p.ensureTurn(ts)
		// Treat web_search_call as a tool call so it counts in analytics.
		args, _ := json.Marshal(ws.Action)
		status := "completed"
		if ws.Status == "failed" {
			status = "failed"
		}
		p.active.ToolCalls = append(p.active.ToolCalls, ToolCall{
			Name:      "web_search_call",
			Arguments: string(args),
			Status:    status,
			Timestamp: ts,
		})
	default:
		// Unknown response_item type — silently skip for forward-compat.
	}
}

// handleMessage processes a response_item.message. Developer-role messages
// are inspected for a <skills_instructions> catalog and then dropped. User
// messages drop every input_text block isContextBlock classifies as injected
// context (AGENTS.md, <environment_context>, <skill>, <turn_aborted>, …; z63s)
// before joining; <skill> blocks additionally produce SkillInvocation
// records. If nothing remains the message is dropped entirely. Assistant
// messages preserve their phase.
func (p *parser) handleMessage(ts time.Time, msg responseMessagePayload) {
	switch msg.Role {
	case "developer":
		if !p.skillsCatalogPopulated {
			if catalog := extractSkillsCatalog(joinContentText(msg.Content)); len(catalog) > 0 {
				p.out.AvailableSkills = catalog
				p.skillsCatalogPopulated = true
			}
		}
	case "user":
		text := strings.TrimSpace(joinContentText(p.dropContextBlocks(ts, msg.Content)))
		if text == "" {
			return
		}
		p.ensureTurn(ts)
		p.active.UserMessages = append(p.active.UserMessages, Message{
			Role: "user", Text: text, Timestamp: ts,
		})
	case "assistant":
		text := joinContentText(msg.Content)
		p.ensureTurn(ts)
		phase := msg.Phase
		if phase == "" {
			phase = "final"
		}
		p.active.AssistantMessages = append(p.active.AssistantMessages, Message{
			Role: "assistant", Text: text, Phase: phase, Timestamp: ts,
		})
	}
}

// dropContextBlocks returns the user-message content without the input_text
// blocks isContextBlock classifies as injected context. Each dropped <skill>
// block first appends a SkillInvocation per wrapper it holds. Empty Name/Path
// still produces an invocation record (the parser is permissive — bucketing
// as "unknown" happens downstream).
func (p *parser) dropContextBlocks(ts time.Time, blocks []responseContentBlock) []responseContentBlock {
	kept := make([]responseContentBlock, 0, len(blocks))
	for _, b := range blocks {
		if b.Type != "input_text" || !isContextBlock(b.Text) {
			kept = append(kept, b)
			continue
		}
		if !isSkillBlock(b.Text) {
			continue
		}
		for _, m := range skillBlockPattern.FindAllStringSubmatch(b.Text, -1) {
			body := m[1]
			p.out.SkillInvocations = append(p.out.SkillInvocations, SkillInvocation{
				Name:      firstSubmatch(skillNamePattern, body),
				Path:      firstSubmatch(skillPathPattern, body),
				Timestamp: ts,
			})
		}
	}
	return kept
}

// firstSubmatch returns the first capture group of re applied to s, or "" if
// no match. Trims surrounding whitespace.
func firstSubmatch(re *regexp.Regexp, s string) string {
	m := re.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// extractSkillsCatalog walks the joined developer-message text and pulls
// every bullet under `### Available skills` from the first
// <skills_instructions> block. Returns nil if the block isn't found.
func extractSkillsCatalog(text string) []SkillAvailable {
	body := firstSubmatch(skillsInstructionsBlockPattern, text)
	if body == "" {
		return nil
	}
	var inAvailable bool
	var out []SkillAvailable
	for line := range strings.SplitSeq(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "### Available skills") {
			inAvailable = true
			continue
		}
		if !inAvailable {
			continue
		}
		if strings.HasPrefix(trimmed, "### ") {
			// Next section reached — stop scanning.
			break
		}
		m := skillCatalogEntryPattern.FindStringSubmatch(trimmed)
		if len(m) == 4 {
			out = append(out, SkillAvailable{
				Name:        m[1],
				Description: m[2],
				Path:        m[3],
			})
		}
	}
	return out
}

// joinContentText concatenates input_text and output_text blocks with "\n".
// Other block types contribute no text.
func joinContentText(blocks []responseContentBlock) string {
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if (b.Type == "input_text" || b.Type == "output_text") && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// ----------------------------------------------------------------------------
// Tool-call pairing
// ----------------------------------------------------------------------------

// spawnAgentArgs decodes spawn_agent arguments. Field names match the Codex
// Rust struct (codex-rs/core/src/tools/handlers/multi_agents/spawn.rs).
type spawnAgentArgs struct {
	AgentType       string `json:"agent_type"`
	Message         string `json:"message"`
	ReasoningEffort string `json:"reasoning_effort"`
	ForkContext     bool   `json:"fork_context"`
}

// spawnAgentResult decodes the spawn_agent function_call_output payload.
type spawnAgentResult struct {
	AgentID  string `json:"agent_id"`
	Nickname string `json:"nickname"`
}

// waitAgentResult decodes the wait_agent function_call_output payload.
// status is a map: agent_id → {<status_key>: <message_or_text>}.
type waitAgentResult struct {
	Status   map[string]map[string]string `json:"status"`
	TimedOut bool                         `json:"timed_out"`
}

// openSpawnAgent appends a SubagentSpawn record at the time the parent's
// spawn_agent function_call fires. Result fields are filled in by the matching
// function_call_output; wait status is filled by a later wait_agent output.
func (p *parser) openSpawnAgent(ts time.Time, callID, args string) {
	var sa spawnAgentArgs
	_ = json.Unmarshal([]byte(args), &sa)
	if p.spawnIndex == nil {
		p.spawnIndex = make(map[string]int)
	}
	p.out.SubagentSpawns = append(p.out.SubagentSpawns, SubagentSpawn{
		CallID:          callID,
		AgentType:       sa.AgentType,
		Message:         sa.Message,
		ReasoningEffort: sa.ReasoningEffort,
		ForkContext:     sa.ForkContext,
		Timestamp:       ts,
	})
	p.spawnIndex[callID] = len(p.out.SubagentSpawns) - 1
}

// applySpawnAgentOutput fills ResultAgentID + ResultNickname on the matching
// SubagentSpawn record and indexes the spawn by its child agent_id so a
// later wait_agent output can find it.
func (p *parser) applySpawnAgentOutput(idx int, raw string) {
	var r spawnAgentResult
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return
	}
	spawn := &p.out.SubagentSpawns[idx]
	spawn.ResultAgentID = r.AgentID
	spawn.ResultNickname = r.Nickname
	if r.AgentID == "" {
		return
	}
	if p.spawnAgentIDIndex == nil {
		p.spawnAgentIDIndex = make(map[string]int)
	}
	p.spawnAgentIDIndex[r.AgentID] = idx
}

// rememberWaitAgentCall records a wait_agent call_id so the matching
// function_call_output routes to applyWaitAgentOutput. The arguments payload
// itself is unused — the spawn-to-update lookup happens by agent_id inside
// the output, via spawnAgentIDIndex.
func (p *parser) rememberWaitAgentCall(callID string) {
	if p.waitCallIDs == nil {
		p.waitCallIDs = make(map[string]struct{})
	}
	p.waitCallIDs[callID] = struct{}{}
}

// applyWaitAgentOutput walks the {status:{agent_id:{key:text}}} map and
// updates Completed / CompletionStatus / CompletionText on each matching
// SubagentSpawn. The "completed" key indicates success; any other key
// (e.g. "failed", "cancelled") indicates an error.
func (p *parser) applyWaitAgentOutput(raw string) {
	var r waitAgentResult
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return
	}
	for agentID, status := range r.Status {
		idx, ok := p.spawnAgentIDIndex[agentID]
		if !ok {
			continue
		}
		// status maps carry exactly one key in practice; take the first.
		for key, text := range status {
			if len(text) > maxCompletionTextLen {
				text = text[:maxCompletionTextLen]
			}
			spawn := &p.out.SubagentSpawns[idx]
			spawn.CompletionStatus = key
			spawn.Completed = key == "completed"
			spawn.CompletionText = text
			break
		}
	}
}

// openToolCall appends a new ToolCall to the active turn and indexes it by call_id.
func (p *parser) openToolCall(ts time.Time, callID, name, args string) {
	if p.callIndex == nil {
		p.callIndex = make(map[string]callRef)
	}
	tc := ToolCall{
		CallID:    callID,
		Name:      name,
		Arguments: args,
		Status:    "pending",
		Timestamp: ts,
	}
	p.active.ToolCalls = append(p.active.ToolCalls, tc)
	p.callIndex[callID] = callRef{
		turnIdx: len(p.out.Turns), // active turn is index len(Turns) (not yet appended)
		toolIdx: len(p.active.ToolCalls) - 1,
	}
}

// closeToolCallOutput attaches an output to a previously-opened ToolCall.
// On orphan output (no matching call_id), emits a synthetic "<unknown>"
// ToolCall so transcript/search still surface the text, and appends a
// ValidationError (typed by the output's payload type, with its line) so
// callers can discover the anomaly. The analytics Tools card drops
// "<unknown>" entries by design (CF-438).
func (p *parser) closeToolCallOutput(ts time.Time, out toolCallOutputPayload, payloadType string, lineNum int) {
	if ref, ok := p.callIndex[out.CallID]; ok {
		applyToolOutput(p.toolCallAt(ref), string(out.Output))
		return
	}
	p.ensureTurn(ts)
	tc := ToolCall{
		CallID:    out.CallID,
		Name:      "<unknown>",
		Timestamp: ts,
	}
	applyToolOutput(&tc, string(out.Output))
	p.active.ToolCalls = append(p.active.ToolCalls, tc)
	p.out.ValidationErrors = append(p.out.ValidationErrors, ValidationError{
		Line:   lineNum,
		Type:   payloadType,
		Reason: "orphan output: no matching call_id " + out.CallID,
	})
}

// toolCallAt returns a pointer into Turns[turnIdx].ToolCalls or the active
// turn's ToolCalls if turnIdx == len(Turns). Output may arrive after the
// originating turn has been closed.
func (p *parser) toolCallAt(ref callRef) *ToolCall {
	if ref.turnIdx < len(p.out.Turns) {
		return &p.out.Turns[ref.turnIdx].ToolCalls[ref.toolIdx]
	}
	return &p.active.ToolCalls[ref.toolIdx]
}

// applyToolOutput populates Output/Status (and exec_command preamble fields).
// A code-mode exec / wait output that opens with "Script failed" marks the call
// failed, overriding the "completed" an exec custom_tool_call reports inline;
// any other output only resolves a pending call.
func applyToolOutput(tc *ToolCall, raw string) {
	if tc.Name == "exec_command" {
		body, exit, wallMs := parseExecOutput(raw)
		tc.Output = body
		tc.ExitCode = &exit
		tc.WallTimeMs = &wallMs
		if exit == 0 {
			tc.Status = "completed"
		} else {
			tc.Status = "failed"
		}
		return
	}
	tc.Output = raw
	switch {
	case (tc.Name == "exec" || tc.Name == "wait") && strings.HasPrefix(raw, scriptFailedHeader):
		tc.Status = "failed"
	case tc.Status == "pending":
		tc.Status = "completed"
	}
}

// parseExecOutput strips the Codex exec_command preamble. Mirrors the
// frontend's parseExecOutput so the displayed/stored body matches the UI.
func parseExecOutput(raw string) (body string, exitCode int, wallTimeMs int) {
	// Sentinel at start of string: no preamble (rare); everything is the body.
	if strings.HasPrefix(raw, execOutputSentinel) {
		return strings.TrimSuffix(raw[len(execOutputSentinel):], "\n"), 0, 0
	}
	// Sentinel must sit on its own line: look for "\n" + sentinel.
	idx := strings.Index(raw, "\n"+execOutputSentinel)
	if idx == -1 {
		// Sentinel missing entirely — treat the whole string as body.
		return strings.TrimSuffix(raw, "\n"), 0, 0
	}
	preamble := raw[:idx+1] // include the trailing newline
	body = strings.TrimSuffix(raw[idx+1+len(execOutputSentinel):], "\n")

	if m := execExitPattern.FindStringSubmatch(preamble); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil {
			exitCode = n
		}
	}
	if m := execWallPattern.FindStringSubmatch(preamble); len(m) == 2 {
		if f, err := strconv.ParseFloat(m[1], 64); err == nil {
			wallTimeMs = int(f * 1000)
		}
	}
	return body, exitCode, wallTimeMs
}

// ----------------------------------------------------------------------------
// event_msg
// ----------------------------------------------------------------------------

type eventTaskStartedPayload struct {
	TurnID    string  `json:"turn_id"`
	StartedAt float64 `json:"started_at"` // unix seconds
	Model     string  `json:"model"`
}

type eventTaskCompletePayload struct {
	TurnID             string  `json:"turn_id"`
	CompletedAt        float64 `json:"completed_at"`
	DurationMs         int64   `json:"duration_ms"`
	TimeToFirstTokenMs int64   `json:"time_to_first_token_ms"`
}

type eventTokenCountPayload struct {
	Info *tokenCountInfo `json:"info"`
}

// tokenCountInfo carries the thread's running total and the usage of the one
// request that produced the event.
type tokenCountInfo struct {
	TotalTokenUsage *tokenCountTotals `json:"total_token_usage"`
	LastTokenUsage  *tokenCountTotals `json:"last_token_usage"`
}

// tokenCountTotals must stay comparable: addTokenCount detects re-emitted
// events with ==.
type tokenCountTotals struct {
	InputTokens           int64 `json:"input_tokens"`
	CachedInputTokens     int64 `json:"cached_input_tokens"`
	CacheWriteInputTokens int64 `json:"cache_write_input_tokens"`
	OutputTokens          int64 `json:"output_tokens"`
	ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`
	TotalTokens           int64 `json:"total_tokens"`
}

// sub returns t - o per field.
func (t tokenCountTotals) sub(o tokenCountTotals) tokenCountTotals {
	return tokenCountTotals{
		InputTokens:           t.InputTokens - o.InputTokens,
		CachedInputTokens:     t.CachedInputTokens - o.CachedInputTokens,
		CacheWriteInputTokens: t.CacheWriteInputTokens - o.CacheWriteInputTokens,
		OutputTokens:          t.OutputTokens - o.OutputTokens,
		ReasoningOutputTokens: t.ReasoningOutputTokens - o.ReasoningOutputTokens,
		TotalTokens:           t.TotalTokens - o.TotalTokens,
	}
}

// anyNegative reports whether any field is below zero.
func (t tokenCountTotals) anyNegative() bool {
	return t.InputTokens < 0 || t.CachedInputTokens < 0 || t.CacheWriteInputTokens < 0 ||
		t.OutputTokens < 0 || t.ReasoningOutputTokens < 0 || t.TotalTokens < 0
}

// addTokenCount adds one token_count event's own usage to out.TokenUsage.
//
// The running total is not trusted as the rollout's usage: a forked thread's
// counter is seeded with its parent's total, and the counter restarts on
// resume and compaction. The per-request last_token_usage is summed instead:
//   - an event whose total equals the previous event's in every field is a
//     re-emission and is skipped;
//   - without last_token_usage the delta is this total minus the previous
//     one, or the whole total for the first event or when any field went
//     down (a restart).
func (p *parser) addTokenCount(info *tokenCountInfo) {
	if info == nil || info.TotalTokenUsage == nil {
		return
	}
	total := *info.TotalTokenUsage
	if p.prevTotal != nil && *p.prevTotal == total {
		return
	}
	delta := total
	if info.LastTokenUsage != nil {
		delta = *info.LastTokenUsage
	} else if p.prevTotal != nil {
		if d := total.sub(*p.prevTotal); !d.anyNegative() {
			delta = d
		}
	}
	p.prevTotal = &total

	u := &p.out.TokenUsage
	u.InputTokens += delta.InputTokens
	u.CachedInputTokens += delta.CachedInputTokens
	u.CacheWriteInputTokens += delta.CacheWriteInputTokens
	u.OutputTokens += delta.OutputTokens
	u.ReasoningOutputTokens += delta.ReasoningOutputTokens
	u.TotalTokens += delta.TotalTokens
}

type eventPatchApplyEndPayload struct {
	CallID  string `json:"call_id"`
	Success *bool  `json:"success"`
}

func (p *parser) handleEventMsg(ts time.Time, raw json.RawMessage, lineNum int) {
	var pt payloadType
	if !p.decode(raw, &pt, lineNum, "event_msg", "payload.type") {
		return
	}

	switch pt.Type {
	case "task_started":
		var ts0 eventTaskStartedPayload
		if !p.decode(raw, &ts0, lineNum, "event_msg", pt.Type) {
			return
		}
		p.closeOpenTurn()
		started := unixSecondsToTime(ts0.StartedAt)
		p.active = &Turn{
			TurnID:    ts0.TurnID,
			StartedAt: started,
			Model:     ts0.Model,
		}
	case "task_complete":
		var tc eventTaskCompletePayload
		if !p.decode(raw, &tc, lineNum, "event_msg", pt.Type) {
			return
		}
		if p.active == nil {
			// task_complete with no preceding task_started — implicitly open
			// a turn so we still capture timing.
			p.active = &Turn{TurnID: tc.TurnID}
		}
		if completed := unixSecondsToTime(tc.CompletedAt); completed != nil {
			p.active.CompletedAt = completed
		}
		if tc.DurationMs > 0 {
			d := tc.DurationMs
			p.active.DurationMs = &d
		}
		if tc.TimeToFirstTokenMs > 0 {
			t := tc.TimeToFirstTokenMs
			p.active.TimeToFirstTokenMs = &t
		}
		p.closeOpenTurn()
	case "token_count":
		var tcnt eventTokenCountPayload
		if !p.decode(raw, &tcnt, lineNum, "event_msg", pt.Type) {
			return
		}
		p.addTokenCount(tcnt.Info)
	case "patch_apply_end":
		var pae eventPatchApplyEndPayload
		if !p.decode(raw, &pae, lineNum, "event_msg", pt.Type) {
			return
		}
		if pae.CallID == "" || pae.Success == nil || *pae.Success {
			return
		}
		if ref, ok := p.callIndex[pae.CallID]; ok {
			p.toolCallAt(ref).Status = "failed"
		}
	case "item_completed":
		p.handleItemCompleted(ts, raw, lineNum)
	default:
		// px58: recognized-and-dropped event_msg types (mirrors the frontend's
		// KNOWN_EVENT_PAYLOAD_TYPES recognize-but-silent set). Redundant with
		// the response_item stream: user_message, agent_message,
		// agent_reasoning, agent_reasoning_raw_content. Redundant with the
		// top-level `compacted` line: context_compacted. Redundant with the
		// paired response_item (already resolved via call_id pairing):
		// web_search_end, mcp_tool_call_end. Internal thread bookkeeping, no
		// analytics use today: thread_settings_applied, thread_goal_updated,
		// thread_rolled_back, sub_agent_activity, entered_review_mode,
		// exited_review_mode, image_generation_end. Anything else falls here
		// too and is silently ignored — no crash, no analytics impact.
	}
}

// ----------------------------------------------------------------------------
// event_msg → item_completed (>=0.149.1)
// ----------------------------------------------------------------------------

// Codex 0.149.1 collapsed user_message, agent_message, patch_apply_end,
// web_search_end and mcp_tool_call_end into one `item_completed` envelope
// discriminated by `item.type`.
//
// The two streams also inverted. A modern shell run's response_item carries
// JavaScript in `input` (`const r = await tools.exec_command({cmd:"…"})`),
// while the structured command, cwd, parsed_cmd and status live only on the
// event side. The streams cannot be merged: their ids never overlap (`call_…`
// vs `exec-…`) and their counts diverge, so each consumer reads whichever
// stream carries its signal.

// eventItemCompletedPayload is the >=0.149.1 event_msg.item_completed payload.
// It is the single decode of that envelope in this package — handleItemCompleted
// below dispatches on the item type, and firstuser.go's eventMsgUserText reads
// the UserMessage case out of the same struct rather than declaring a second
// copy of the shape.
type eventItemCompletedPayload struct {
	Item *completedItem `json:"item"`
}

// completedItem is the union of the item shapes we consume. Fields belonging to
// other item types simply stay zero.
type completedItem struct {
	Type string `json:"type"`

	// UserMessage / AgentMessage: typed text parts. Real rollouts mix non-text
	// parts (e.g. `skill`) in here, and sibling item types capitalize the part
	// type as "Text", so readers match case-insensitively and skip the rest.
	// eventMsgUserText (firstuser.go) is the reader for the UserMessage case.
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`

	// CommandExecution: Codex's own classification of the shell line it ran.
	ParsedCmd []struct {
		Type string `json:"type"`
		Path string `json:"path"`
	} `json:"parsed_cmd"`

	// FileChange: one entry per touched path.
	Changes map[string]struct {
		Type        string `json:"type"`
		UnifiedDiff string `json:"unified_diff"`
		Content     string `json:"content"`
	} `json:"changes"`

	// Extension: `kind` names the extension that ran.
	Kind  string `json:"kind"`
	Query string `json:"query"`
}

// handleItemCompleted routes a >=0.149.1 item to the turn state its analyzers
// read. Items are never recorded as tool calls — modern rollouts already
// surface `exec` and `wait` through response_item, and the two streams are not
// 1:1, so counting both would double the Tools card.
func (p *parser) handleItemCompleted(ts time.Time, raw json.RawMessage, lineNum int) {
	var ev eventItemCompletedPayload
	if !p.decode(raw, &ev, lineNum, "event_msg", "item_completed") || ev.Item == nil {
		return
	}
	item := ev.Item

	switch item.Type {
	case "CommandExecution":
		cmds := make([]ParsedCommand, 0, len(item.ParsedCmd))
		for _, cmd := range item.ParsedCmd {
			if cmd.Type != "" {
				cmds = append(cmds, ParsedCommand{Kind: cmd.Type, Path: cmd.Path})
			}
		}
		if len(cmds) == 0 {
			return
		}
		p.ensureTurn(ts)
		p.active.ParsedCommands = append(p.active.ParsedCommands, cmds...)

	case "FileChange":
		if len(item.Changes) == 0 {
			return
		}
		// `changes` is a JSON object, so decode order is unspecified — sort to
		// keep FileEdits (and every count derived from it) deterministic.
		paths := make([]string, 0, len(item.Changes))
		for path := range item.Changes {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		p.ensureTurn(ts)
		for _, path := range paths {
			change := item.Changes[path]
			p.active.FileEdits = append(p.active.FileEdits, FileEdit{
				Path:        path,
				ChangeType:  change.Type,
				UnifiedDiff: change.UnifiedDiff,
				Content:     change.Content,
				Timestamp:   ts,
			})
		}

	case "Extension":
		// `web.search` is where web_search_call went, and the only kind present
		// in any captured rollout. Synthesize a tool call so modern web
		// searches count like old ones do (mirroring the <=0.130.0 web_search_call
		// synthesis in handleResponseItem), under the raw modern name: the tool
		// vocabulary genuinely changed, and reporting a name that never
		// appeared in the transcript would misstate the data. Extension items
		// carry no status field, so the synthesized call is always "completed";
		// a failed web search is not distinguishable in this format.
		if item.Kind != "web.search" {
			return
		}
		p.ensureTurn(ts)
		p.active.ToolCalls = append(p.active.ToolCalls, ToolCall{
			Name:      "web.search",
			Arguments: item.Query,
			Status:    "completed",
			Timestamp: ts,
		})

	default:
		// UserMessage, AgentMessage, Reasoning, ImageView and anything newer are
		// deliberately not recorded. Modern rollouts carry user and assistant
		// text in BOTH streams — verified across every captured >=0.149.1
		// rollout — and the parser already reads response_item for it, so
		// recording the event copy would double every message count. The one
		// consumer that needs the event-stream user text (server-side
		// first_user_message derivation, which runs before parsing) reads it
		// through UserMessageFromLine in firstuser.go.
	}
}

// ----------------------------------------------------------------------------
// compacted
// ----------------------------------------------------------------------------

type compactedPayload struct {
	ReplacementHistory []json.RawMessage `json:"replacement_history"`
}

// handleCompacted records the compaction even when its payload fails to decode:
// the line itself is the event, and ReplacementCount just stays 0.
func (p *parser) handleCompacted(ts time.Time, raw json.RawMessage, lineNum int) {
	var c compactedPayload
	p.decode(raw, &c, lineNum, "compacted", "compacted")
	p.out.Compactions = append(p.out.Compactions, CompactionEvent{
		Timestamp:        ts,
		ReplacementCount: len(c.ReplacementHistory),
	})
}

// ----------------------------------------------------------------------------
// Turn lifecycle helpers
// ----------------------------------------------------------------------------

// ensureTurn opens an implicit turn if none is active. Called whenever a
// response_item arrives before the first task_started (or after the previous
// turn closed but before the next task_started fires).
func (p *parser) ensureTurn(ts time.Time) {
	if p.active != nil {
		return
	}
	p.active = &Turn{}
	if !ts.IsZero() {
		t := ts
		p.active.StartedAt = &t
	}
	// Inherit session-level model when the implicit turn has no task_started.
	if p.out.Model != "" {
		p.active.Model = p.out.Model
	}
}

// closeOpenTurn finalizes the active turn and appends it to out.Turns.
// Idempotent — safe to call when no turn is open.
func (p *parser) closeOpenTurn() {
	if p.active == nil {
		return
	}
	// Fall back to session-meta model if task_started didn't carry one.
	if p.active.Model == "" && p.out.Model != "" {
		p.active.Model = p.out.Model
	}
	p.out.Turns = append(p.out.Turns, *p.active)
	p.active = nil
}

// unixSecondsToTime converts a Codex unix-seconds float into a UTC time
// pointer. Returns nil for zero/negative values so missing fields show as nil.
func unixSecondsToTime(v float64) *time.Time {
	if v <= 0 {
		return nil
	}
	sec := int64(v)
	nsec := int64((v - float64(sec)) * 1e9)
	t := time.Unix(sec, nsec).UTC()
	return &t
}
