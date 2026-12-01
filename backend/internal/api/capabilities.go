package api

import "net/http"

// capabilitiesResponse advertises optional backend features so a newer CLI can
// gate behavior on what this (possibly older, self-hosted) backend supports.
// The body IS the capabilities map — there is no outer wrapper. Old backends
// lack this endpoint entirely, so the CLI treats a 404/absent signal as "off".
type capabilitiesResponse struct {
	// WorkflowFiles reports support for path-encoded workflow subagent file
	// names (subagents/workflows/<runId>/agent-<id>.jsonl).
	WorkflowFiles bool `json:"workflow_files"`
	// WorkflowJournal reports support for the workflow_journal file_type
	// (subagents/workflows/<runId>/journal.jsonl).
	WorkflowJournal bool `json:"workflow_journal"`
	// OpencodeSubagents reports support for ingesting OpenCode subagent JSONL
	// files uploaded as file_type='agent' under the root session (CF-539).
	// A CF-538 CLI gates upload of subagent files on this flag.
	OpencodeSubagents bool `json:"opencode_subagents"`
	// SessionList reports support for GET /api/v1/sessions/owned, the
	// API-key listing of the caller's own sessions (e6e0). The CLI's
	// `confab list` joined mode gates on this flag.
	SessionList bool `json:"session_list"`
}

// handleCapabilities reports the optional capabilities of this build.
// Public, no auth, and dependency-free (no DB/network) so the CLI can probe it
// before holding any session context. The signal is static: a build that ships
// this endpoint supports every capability it advertises. Older backends lack the route
// entirely, so the CLI reads a 404/absent signal as "unsupported".
func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, capabilitiesResponse{
		WorkflowFiles:     true,
		WorkflowJournal:   true,
		OpencodeSubagents: true,
		SessionList:       true,
	})
}
