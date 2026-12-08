package session

import (
	"context"
	"fmt"
)

// CodexRolloutParams carries the wire fields from a sync/chunk codex_rollout
// metadata block. user_id is passed separately by the caller (the
// authenticated user from the request context).
type CodexRolloutParams struct {
	ThreadUUID       string
	ParentThreadUUID *string
	HostedSessionID  string
	HostedFileName   string
	RolloutPath      string
	CWD              string
	Model            string
	Source           string
	ThreadSource     string
	AgentPath        string
	AgentRole        string
	AgentNickname    string
}

// UpsertCodexRollout inserts or updates a codex_rollouts row.
//
// Semantics (locked by CF-385 spec):
//   - Composite PK (user_id, thread_uuid).
//   - First-write-wins on parent_thread_uuid: COALESCE preserves the existing
//     non-null parent across re-upserts.
//   - Free-form fields (rollout_path, cwd, model, source, thread_source,
//     agent_*) are preserved across re-upserts when the incoming value is
//     empty (COALESCE/NULLIF). Non-empty incoming values overwrite.
//   - updated_at advances on every successful call (NOW()).
func (s *Store) UpsertCodexRollout(ctx context.Context, userID int64, p CodexRolloutParams) error {
	const query = `
		INSERT INTO codex_rollouts (
			thread_uuid, user_id, parent_thread_uuid, hosted_session_id, hosted_file_name,
			rollout_path, cwd, model, source, thread_source,
			agent_path, agent_role, agent_nickname
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		ON CONFLICT (user_id, thread_uuid) DO UPDATE SET
			parent_thread_uuid = COALESCE(codex_rollouts.parent_thread_uuid, EXCLUDED.parent_thread_uuid),
			hosted_session_id  = EXCLUDED.hosted_session_id,
			hosted_file_name   = EXCLUDED.hosted_file_name,
			rollout_path       = COALESCE(NULLIF(EXCLUDED.rollout_path,   ''), codex_rollouts.rollout_path),
			cwd                = COALESCE(NULLIF(EXCLUDED.cwd,            ''), codex_rollouts.cwd),
			model              = COALESCE(NULLIF(EXCLUDED.model,          ''), codex_rollouts.model),
			source             = COALESCE(NULLIF(EXCLUDED.source,         ''), codex_rollouts.source),
			thread_source      = COALESCE(NULLIF(EXCLUDED.thread_source,  ''), codex_rollouts.thread_source),
			agent_path         = COALESCE(NULLIF(EXCLUDED.agent_path,     ''), codex_rollouts.agent_path),
			agent_role         = COALESCE(NULLIF(EXCLUDED.agent_role,     ''), codex_rollouts.agent_role),
			agent_nickname     = COALESCE(NULLIF(EXCLUDED.agent_nickname, ''), codex_rollouts.agent_nickname),
			updated_at         = NOW()
	`

	_, err := s.conn().ExecContext(ctx, query,
		p.ThreadUUID, userID, p.ParentThreadUUID, p.HostedSessionID, p.HostedFileName,
		p.RolloutPath, p.CWD, p.Model, p.Source, p.ThreadSource,
		p.AgentPath, p.AgentRole, p.AgentNickname,
	)
	if err != nil {
		return fmt.Errorf("upsert codex rollout: %w", err)
	}
	return nil
}
