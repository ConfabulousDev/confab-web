-- Drop three tables no code reads or writes (x7tv):
-- - session_card_tokens: the v1 tokens card, superseded by session_card_tokens_v2
--   (000051); its last references were removed in x7tv PR1 (#533).
-- - runs, files: the pre-sync-API upload tables from the initial schema, never
--   referenced since sync_files replaced them.
-- One-way data drop: the down migration recreates the empty tables only.
-- Their indexes, primary keys and BIGSERIAL sequences go with them.
DROP TABLE IF EXISTS session_card_tokens, files, runs;
