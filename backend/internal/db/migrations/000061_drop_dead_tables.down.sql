-- Recreate the dropped tables in their final pre-000061 shapes (empty; the
-- dropped rows are not restored). Column order matches the original chain.

-- runs: 000001, with the 000010 VARCHAR widths.
CREATE TABLE IF NOT EXISTS runs (
    id BIGSERIAL PRIMARY KEY,
    session_id UUID NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    transcript_path VARCHAR(8192) NOT NULL,
    cwd VARCHAR(8192) NOT NULL,
    reason VARCHAR(2048) NOT NULL,
    end_timestamp TIMESTAMP NOT NULL DEFAULT NOW(),
    s3_uploaded BOOLEAN NOT NULL DEFAULT FALSE,
    git_info JSONB,
    source VARCHAR(50) NOT NULL DEFAULT 'hook',
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    last_activity TIMESTAMP NOT NULL DEFAULT NOW()
);

-- files: 000001, with the 000010 VARCHAR widths.
CREATE TABLE IF NOT EXISTS files (
    id BIGSERIAL PRIMARY KEY,
    run_id BIGINT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    file_path VARCHAR(8192) NOT NULL,
    file_type VARCHAR(50) NOT NULL,
    size_bytes BIGINT NOT NULL,
    s3_key VARCHAR(2048),
    s3_uploaded_at TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_runs_session_id ON runs(session_id);
CREATE INDEX IF NOT EXISTS idx_runs_end_timestamp ON runs(end_timestamp);
CREATE INDEX IF NOT EXISTS idx_runs_created_at ON runs(created_at);
CREATE INDEX IF NOT EXISTS idx_runs_last_activity ON runs(last_activity);
CREATE INDEX IF NOT EXISTS idx_files_run ON files(run_id);
CREATE INDEX IF NOT EXISTS idx_files_run_type_size ON files(run_id, file_type, size_bytes);

-- session_card_tokens: 000015, + estimated_cost_usd (000018),
-- + fast_turns / fast_cost_usd (000039).
CREATE TABLE IF NOT EXISTS session_card_tokens (
    session_id UUID PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    version INT NOT NULL DEFAULT 1,
    computed_at TIMESTAMPTZ NOT NULL,
    up_to_line BIGINT NOT NULL,

    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    cache_creation_tokens BIGINT NOT NULL DEFAULT 0,
    cache_read_tokens BIGINT NOT NULL DEFAULT 0,
    estimated_cost_usd DECIMAL(10,4) NOT NULL DEFAULT 0,
    fast_turns INT NOT NULL DEFAULT 0,
    fast_cost_usd DECIMAL(10,4) NOT NULL DEFAULT 0
);

COMMENT ON TABLE session_card_tokens IS 'Cached token usage metrics for sessions';
COMMENT ON COLUMN session_card_tokens.version IS 'Compute logic version for cache invalidation';
COMMENT ON COLUMN session_card_tokens.up_to_line IS 'JSONL line count when computed';
COMMENT ON COLUMN session_card_tokens.estimated_cost_usd IS 'Estimated API cost in USD based on token usage';
COMMENT ON COLUMN session_card_tokens.fast_turns IS 'Number of assistant turns using fast mode';
COMMENT ON COLUMN session_card_tokens.fast_cost_usd IS 'Estimated cost from fast mode turns';
