# events

Session event insertion for recording timestamped events with JSON payloads.

## Files

| File | Role |
|------|------|
| `store.go` | `Store` struct definition |
| `events.go` | `InsertSessionEvent` -- inserts a row into `session_events` |
| `events_integration_test.go` | Integration tests for the happy path, nil-payload JSONB-null path, FK violation, and CHECK-constraint rejection of unknown `event_type` values |

## Key API

- **`InsertSessionEvent(ctx, params)`** -- Inserts a session event with `session_id`, `event_type`, `event_timestamp`, and a `json.RawMessage` payload. This is a simple append-only write with no deduplication or upsert logic.

## How to Extend

1. **New event type**: Add a migration that widens the `valid_event_type` CHECK constraint on `session_events.event_type` (currently `IN ('session_end')`, migration `000002`), then pass the new `event_type` string in `SessionEventParams`. Unknown values are rejected by the database.
2. **Querying events**: Add a `GetSessionEvents(ctx, sessionID, eventType)` method if event retrieval is needed. Currently events are write-only from this package's perspective.
3. **Batch insertion**: Add a multi-row INSERT variant if high-throughput event ingestion is needed.

## Invariants

- Events are append-only. There is no update or delete API.
- The `session_id` must reference an existing session (foreign key constraint in the database).
- `event_timestamp` is the time the event occurred (provided by the caller), not the database insertion time.
- `event_type` is limited by the `valid_event_type` CHECK constraint to `'session_end'`.

## Design Decisions

- **Minimal package**: This package has a single function. It exists as a separate sub-package to keep the DB layer's domain boundaries clean rather than attaching event insertion to the session package.
- **Raw JSON payload**: Events use `json.RawMessage` for the payload to avoid coupling the DB layer to specific event schemas. Interpretation of the payload is the caller's responsibility.

## Testing

- Integration tests in `events_integration_test.go` cover `InsertSessionEvent`: happy path (round-trip including JSONB payload), nil-payload column-NULL handling, FK violation when `session_id` does not match an existing session, and the CHECK constraint that limits `event_type` to the documented allow-list. Uses `testutil.SetupTestEnvironment`.

## Dependencies

- `github.com/ConfabulousDev/confab-web/internal/db` -- Root DB package for `SessionEventParams` type
