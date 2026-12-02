-- Irreversible by design: the deleted rows were failure counters for a bug
-- that 0tx3 fixed, and they are rebuilt by the worker if a session still
-- fails. There is nothing to restore, so this down migration is an
-- intentional no-op.
SELECT 1;
