-- 0tx3: release every search_index precompute failure. Until 0tx3 the search
-- index build could panic at the 512,000-byte Weight C cap (crashing the
-- worker) or write byte-cut, invalid UTF-8 / NUL text that Postgres rejects
-- (SQLSTATE 22021), so affected sessions were quarantined from the bucket for
-- good: search_index has no on-view compute to release them. Deleting the
-- rows lets each session retry once; one that still fails re-quarantines
-- after analytics.QuarantineAfterAttempts ordinary failures.
DELETE FROM session_precompute_failures WHERE bucket = 'search_index';
