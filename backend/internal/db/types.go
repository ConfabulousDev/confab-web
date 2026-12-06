package db

import (
	"encoding/json"
	"time"
)

// MaxAPIKeysPerUser is the maximum number of API keys a user can have
const MaxAPIKeysPerUser = 500

// DefaultPageSize is the number of sessions per page in paginated results.
const DefaultPageSize = 50

// MaxCustomTitleLength is the maximum length of a custom session title
const MaxCustomTitleLength = 255

// SessionListItem represents a session in the list view
type SessionListItem struct {
	ID                    string     `json:"id"`          // UUID primary key for URL routing
	ExternalID            string     `json:"external_id"` // External system's session ID (e.g., Claude Code's ID)
	FirstSeen             time.Time  `json:"first_seen"`
	FileCount             int        `json:"file_count"`                        // Number of sync files
	LastSyncTime          *time.Time `json:"last_sync_time,omitempty"`          // sessions.last_message_at (newest transcript message), not the last sync
	CustomTitle           *string    `json:"custom_title,omitempty"`            // User-set title override
	SuggestedSessionTitle *string    `json:"suggested_session_title,omitempty"` // AI-suggested title from Smart Recap
	Summary               *string    `json:"summary,omitempty"`                 // First summary from transcript
	FirstUserMessage      *string    `json:"first_user_message,omitempty"`      // First user message
	// Provider is the canonical agent identifier (one of
	// models.CanonicalProviders). Legacy 'Claude Code' DB values are normalized
	// to "claude-code" at Scan time via models.NormalizeProvider so the public
	// API never exposes the historical display form.
	Provider         string   `json:"provider"`
	TotalLines       int64    `json:"total_lines"`                  // Sum of last_synced_line across all files
	GitRepo          *string  `json:"git_repo,omitempty"`           // Git repository (e.g., "org/repo") - extracted from git_info JSONB
	GitRepoURL       *string  `json:"git_repo_url,omitempty"`       // Full git repository URL (e.g., "https://github.com/org/repo")
	GitBranch        *string  `json:"git_branch,omitempty"`         // Git branch - extracted from git_info JSONB
	GitHubPRs        []string `json:"github_prs,omitempty"`         // Linked GitHub PR URLs (e.g., ["https://github.com/org/repo/pull/123"])
	GitHubCommits    []string `json:"github_commits,omitempty"`     // Linked GitHub commit SHAs (latest first)
	IsOwner          bool     `json:"is_owner"`                     // true if user owns this session
	AccessType       string   `json:"access_type"`                  // "owner" | "private_share" | "system_share" (list vocabulary; see db.VisibleSessionsCTE)
	SharedByEmail    *string  `json:"shared_by_email,omitempty"`    // email of user who shared (if not owner)
	OwnerEmail       string   `json:"owner_email"`                  // email of session owner (always populated)
	EstimatedCostUSD *string  `json:"estimated_cost_usd,omitempty"` // Estimated API cost from analytics
}

// SessionListParams contains filtering and pagination parameters for listing sessions
type SessionListParams struct {
	Repos     []string // org/repo values (multi-select, OR within dimension)
	Branches  []string // branch names (multi-select)
	Owners    []string // email addresses (multi-select)
	PRs       []string // PR number strings (multi-select)
	Providers []string // canonical agent identifiers (models.CanonicalProviders); multi-select
	Query     *string  // search across titles + commit SHA prefix

	// AllSessions widens visibility to every session on the instance (the
	// share-all CTE). The handler sets it only for admins on scope=all (xtrf);
	// it is a no-op when ShareAllSessions is already on.
	AllSessions bool

	Cursor   string // opaque cursor for keyset pagination (empty = first page)
	PageSize int    // fixed 50
}

// SessionListResult is the paginated response for listing sessions
type SessionListResult struct {
	Sessions      []SessionListItem    `json:"sessions"`
	HasMore       bool                 `json:"has_more"`
	NextCursor    string               `json:"next_cursor,omitempty"`
	PageSize      int                  `json:"page_size"`
	FilterOptions SessionFilterOptions `json:"filter_options"`
}

// Owned session listing (e6e0): the lean API-key listing behind
// GET /api/v1/sessions/owned, consumed by the confab CLI's `confab list`.
const (
	OwnedSessionsDefaultLimit = 200
	OwnedSessionsMaxLimit     = 500
)

// OwnedSessionListParams filters and paginates the caller's own sessions.
// Shared sessions are never included.
type OwnedSessionListParams struct {
	Providers []string   // canonical agent identifiers; empty = all
	Since     *time.Time // keep rows with last_activity_at >= Since; nil = no bound
	Cursor    string     // opaque keyset cursor (empty = first page)
	Limit     int        // 1..OwnedSessionsMaxLimit; <= 0 = OwnedSessionsDefaultLimit
}

// OwnedSessionListItem is one row of the owned session listing.
type OwnedSessionListItem struct {
	ID         string `json:"id"`
	ExternalID string `json:"external_id"`
	// Provider is canonical ("claude-code", "codex", ...): legacy
	// 'Claude Code' rows are normalized via models.NormalizeProvider.
	Provider string `json:"provider"`
	// Title is custom_title > suggested_session_title > summary >
	// first_user_message (the web UI's order, via db.SessionTitleExpr), skipping
	// empty strings; null when all are NULL or empty.
	Title *string `json:"title"`
	// LastActivityAt is COALESCE(last_message_at, first_seen) in UTC — the
	// same key the web list orders by.
	LastActivityAt time.Time `json:"last_activity_at"`
}

// OwnedSessionListResult is the paginated owned session listing.
type OwnedSessionListResult struct {
	Sessions   []OwnedSessionListItem `json:"sessions"`
	HasMore    bool                   `json:"has_more"`
	NextCursor string                 `json:"next_cursor,omitempty"`
}

// SessionFilterOptions contains pre-materialized filter dropdown values
type SessionFilterOptions struct {
	Repos     []string `json:"repos"`
	Branches  []string `json:"branches"`
	Owners    []string `json:"owners"`
	Providers []string `json:"providers"` // always models.CanonicalProviders (not derived from data)
}

// SessionDetail represents detailed session information (sync-based model)
type SessionDetail struct {
	ID         string `json:"id"`          // UUID primary key for URL routing
	ExternalID string `json:"external_id"` // External system's session ID
	// Provider is the canonical agent identifier (one of
	// models.CanonicalProviders). Legacy 'Claude Code' DB values are normalized
	// to "claude-code" at Scan time via models.NormalizeProvider.
	Provider              string           `json:"provider"`
	CustomTitle           *string          `json:"custom_title,omitempty"`            // User-set title override
	SuggestedSessionTitle *string          `json:"suggested_session_title,omitempty"` // AI-suggested title from Smart Recap
	Summary               *string          `json:"summary,omitempty"`                 // First summary from transcript
	FirstUserMessage      *string          `json:"first_user_message,omitempty"`      // First user message
	FirstSeen             time.Time        `json:"first_seen"`
	CWD                   *string          `json:"cwd,omitempty" pii:"redact"`             // Working directory
	TranscriptPath        *string          `json:"transcript_path,omitempty" pii:"redact"` // Original transcript path
	GitInfo               any              `json:"git_info,omitempty"`                     // Git metadata
	LastSyncAt            *time.Time       `json:"last_sync_at,omitempty"`                 // Last sync timestamp
	Files                 []SyncFileDetail `json:"files"`                                  // Sync files
	Hostname              *string          `json:"hostname,omitempty" pii:"redact"`        // Client machine hostname (owner-only)
	Username              *string          `json:"username,omitempty" pii:"redact"`        // OS username (owner-only)
	IsOwner               *bool            `json:"is_owner,omitempty"`                     // True if viewer is session owner (shared sessions only)
	SharedByEmail         *string          `json:"shared_by_email,omitempty"`              // Email of session owner (non-owner access only)
	OwnerEmail            string           `json:"owner_email"`                            // Email of session owner (always populated)
	// AccessType is how the viewer reached this session (owner, recipient,
	// system, public, admin). Set only on the canonical access path
	// (access.GetSessionDetailWithAccess); not a DB column.
	AccessType SessionAccessType `json:"access_type,omitempty"`
}

// RedactForSharing strips PII fields that should not be visible to non-owners.
// Centralizes all share-related redaction for easy auditing and extension.
func (s *SessionDetail) RedactForSharing() {
	s.Hostname = nil
	s.Username = nil
	s.CWD = nil
	s.TranscriptPath = nil
}

// SyncFileDetail represents a synced file
type SyncFileDetail struct {
	FileName       string    `json:"file_name"`
	FileType       string    `json:"file_type"`
	LastSyncedLine int       `json:"last_synced_line"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// SessionShare represents a share link
type SessionShare struct {
	ID         int64  `json:"id"`
	SessionID  string `json:"session_id"`  // UUID references sessions.id
	ExternalID string `json:"external_id"` // External system's session ID (for display)
	// Provider is the canonical session_type (one of models.CanonicalProviders).
	// All share-store reads (ListShares, ListSystemShares, CreateShare,
	// CreateSystemShare) populate this via models.NormalizeProvider so the
	// legacy "Claude Code" form is never surfaced to callers. CF-370.
	Provider       string     `json:"provider"`
	IsPublic       bool       `json:"is_public"` // true if in session_share_public table
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	LastAccessedAt *time.Time `json:"last_accessed_at,omitempty"`
	Recipients     []string   `json:"recipients,omitempty"` // email addresses of recipients
}

// ShareWithSessionInfo is a share plus its session's display title, computed by
// SessionTitleExpr (custom > suggested > summary > first user message; nil when
// all are null or empty).
type ShareWithSessionInfo struct {
	SessionShare
	SessionTitle *string `json:"session_title,omitempty"`
}

// DeviceCode represents a pending device authorization
type DeviceCode struct {
	ID           int64      `json:"id"`
	DeviceCode   string     `json:"device_code"`
	UserCode     string     `json:"user_code"`
	KeyName      string     `json:"key_name"`
	UserID       *int64     `json:"user_id,omitempty"`
	ExpiresAt    time.Time  `json:"expires_at"`
	AuthorizedAt *time.Time `json:"authorized_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// SyncFileState represents the sync state for a single file
type SyncFileState struct {
	FileName       string `json:"file_name"`
	FileType       string `json:"file_type"`
	LastSyncedLine int    `json:"last_synced_line"`
	// ChunkCount is an estimate of the number of S3 chunks for this file.
	// nil means unknown (legacy), 0 means no chunks yet.
	// NOTE: This is an estimate and may drift due to races or failed uploads.
	// Do NOT use this to truncate key lists on read - always list actual S3 objects.
	// The read path self-heals this value by comparing against actual S3 chunk count.
	ChunkCount *int `json:"chunk_count"`
}

// SyncSessionParams contains parameters for creating/updating a sync session
type SyncSessionParams struct {
	ExternalID     string
	TranscriptPath string
	CWD            string
	GitInfo        json.RawMessage // Optional: JSONB for git metadata
	Hostname       string          // Optional: client machine hostname
	Username       string          // Optional: OS username of the client
	// Provider identifies the agent that produced the session.
	// One of models.CanonicalProviders. Caller (the HTTP handler)
	// must default empty/missing to "claude-code" and validate before
	// passing in.
	Provider string
}

// SessionEventParams contains parameters for inserting a session event
type SessionEventParams struct {
	SessionID      string
	EventType      string
	EventTimestamp time.Time
	Payload        json.RawMessage
}

// SessionAccessType represents how a user can access a session
type SessionAccessType string

const (
	SessionAccessNone      SessionAccessType = "none"
	SessionAccessOwner     SessionAccessType = "owner"
	SessionAccessPublic    SessionAccessType = "public"
	SessionAccessSystem    SessionAccessType = "system"
	SessionAccessRecipient SessionAccessType = "recipient"
	// SessionAccessAdmin: an instance admin (SUPER_ADMIN_EMAILS ∪ users.is_admin)
	// with no owner or share access. Lowest-priority non-none type: an admin who
	// is also owner/recipient/system/public keeps that type. Read-only and
	// redacted like a share (xtrf).
	SessionAccessAdmin SessionAccessType = "admin"
)

// SessionAccessInfo contains information about how a user can access a
// session. Internal only: it is never serialized.
type SessionAccessInfo struct {
	AccessType  SessionAccessType
	ShareID     *int64 // The share ID that granted access (for updating last_accessed_at)
	AuthMayHelp bool   // True if session has non-public shares that require authentication
	// OwnerUserID is the session owner's user id, whatever the viewer's
	// access type. Read handlers use it for the owner's S3 path and recap
	// quota instead of looking the session up again (es1d).
	OwnerUserID int64
}
