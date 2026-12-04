package codex

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Rollout is one row of codex_rollouts, read back by tests to check
// UpsertRollout's semantics. NULL string columns collapse to "".
type Rollout struct {
	ThreadUUID       string
	UserID           int64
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
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

var errRolloutNotFound = errors.New("rollout not found")

// GetRollout reads the rollout row owned by userID with the given thread UUID.
// Returns errRolloutNotFound when the row does not exist for this user.
func (s *Store) GetRollout(ctx context.Context, userID int64, threadUUID string) (*Rollout, error) {
	const query = `SELECT thread_uuid, user_id, parent_thread_uuid, hosted_session_id, hosted_file_name,
		rollout_path, COALESCE(cwd, ''), COALESCE(model, ''), COALESCE(source, ''),
		COALESCE(thread_source, ''), COALESCE(agent_path, ''),
		COALESCE(agent_role, ''), COALESCE(agent_nickname, ''),
		created_at, updated_at
		FROM codex_rollouts WHERE user_id = $1 AND thread_uuid = $2`
	var r Rollout
	err := s.conn().QueryRowContext(ctx, query, userID, threadUUID).Scan(
		&r.ThreadUUID, &r.UserID, &r.ParentThreadUUID, &r.HostedSessionID, &r.HostedFileName,
		&r.RolloutPath, &r.CWD, &r.Model, &r.Source,
		&r.ThreadSource, &r.AgentPath,
		&r.AgentRole, &r.AgentNickname,
		&r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errRolloutNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get codex rollout: %w", err)
	}
	return &r, nil
}
