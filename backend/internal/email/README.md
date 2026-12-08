# email

Email sending via the Resend API, with per-user sliding-window rate limiting.

## Files

| File | Role |
|------|------|
| `email.go` | `Service` interface, `ResendService` implementation (send endpoint in the unexported `resendEmailsURL` var so tests can point it at a fake server), `RateLimitedService` wrapper, unexported `emailRateLimiter`, HTML/text email templates, and the `humanProviderLabel` / `subjectFor` helpers for provider-aware wording |
| `email_test.go` | Tests for `emailRateLimiter`, `RateLimitedService` (via an in-test `mockService`), template rendering, and the provider-aware wording matrix (`claude-code` / `codex` / `cursor` / `opencode` / legacy / empty / unknown) including an ERROR-log assertion via the `captureLogs` helper |
| `resend_http_test.go` | `NewResendService` fields and `ResendService.SendShareInvitation` against an `httptest` fake Resend API: authenticated JSON request shape, 4xx/5xx and transport errors, canceled context |
| `errors.go` | Package-level sentinel error `ErrRateLimitExceeded` |

## Key Types

- **`Service`** -- Interface with a single method `SendShareInvitation(ctx, ShareInvitationParams) error`.
- **`ResendService`** -- Production implementation that sends emails via the Resend HTTP API. Holds API key, from address/name, frontend URL, and an HTTP client with a 10-second timeout.
- **`RateLimitedService`** -- Wraps any `Service` with per-user hourly rate limiting. Checks the limit before delegating to the inner service.
- **`emailRateLimiter`** (unexported) -- Sliding-window rate limiter that tracks exact send timestamps per user ID. Thread-safe via `sync.Mutex`.
- **`ShareInvitationParams`** -- Parameters for a share invitation email: recipient, sharer info, session title, share URL, optional expiration, plus `Provider` (canonical session type — drives subject/body wording) and `ShareID` (DB share row ID — surfaces in the unknown-provider ERROR log).

## Key API

- **`NewResendService(apiKey, fromAddress, fromName, frontendURL) *ResendService`** -- Creates a production email service.
- **`NewRateLimitedService(service Service, limitPerHour int) *RateLimitedService`** -- Wraps a service with rate limiting.
- **`(*RateLimitedService).SendShareInvitation(ctx, userID, params) error`** -- Checks rate limit, records the attempt, then sends. Returns `ErrRateLimitExceeded` if over limit.
- **`(*RateLimitedService).CheckRateLimit(userID, count) error`** -- Fail-fast batch pre-check: reports whether sending `count` emails would fit the per-hour limit **without recording** them, so a multi-recipient share can be rejected up front (returning `ErrRateLimitExceeded`) before any individual email is sent. Because it only checks (no record), calling it before the per-send loop does not double-count.

## How to Extend

### Adding a new email type

1. Define a new params struct (like `ShareInvitationParams`).
2. Add a new method to the `Service` interface.
3. Implement the method on `ResendService` with HTML and text templates.
4. Add the method to the test doubles that implement `Service` (e.g. `mockService` in `email_test.go`) and cover the Resend request in `resend_http_test.go`.
5. If rate limiting applies, add a corresponding method on `RateLimitedService`.

## Invariants

- **Sliding window, not token bucket.** `emailRateLimiter` tracks exact timestamps and counts emails within the last hour. This prevents bursts, unlike the token-bucket approach used in `internal/ratelimit`. The distinction is intentional (see code comment in `email.go`).
- **Thread safety.** `emailRateLimiter` is protected by a `sync.Mutex`. All its methods acquire the lock.
- **Rate check before send.** `RateLimitedService.SendShareInvitation` checks the limit and records the attempt before calling the inner service. The count is incremented even if the send fails, preventing retries from bypassing the limit.
- **Wordmark is a hosted image.** The HTML header shows `<FRONTEND_URL>/email-wordmark.png` (the Lobster wordmark, generated from `frontend/scripts/email-wordmark.html` and served from `frontend/public/`) with `alt="Confabulous Code"` styled in Georgia italic, so clients that block remote images (or self-hosters whose `FRONTEND_URL` isn't publicly reachable) still show the name. Both bodies append `/email-wordmark.png` and `/unsubscribe` to `frontendURL` directly: the server's `loadConfig` has already stripped any trailing slash from `FRONTEND_URL`.
- **Both HTML and plain text.** Every email is sent with both an HTML body (using `html/template`) and a plain text fallback.
- **Provider-aware wording.** Share invitations identify the agent in the subject and body as `<DisplayName> session` ("Claude Code session" / "Codex session" / "Cursor session" / "OpenCode session"), resolved through `models.ProviderDisplayName` so legacy aliases (`"Claude Code"`) resolve too. Unknown or empty `Provider` values fall back to the neutral phrase "session" and emit an `ERROR` log via `logger.Ctx(ctx)` carrying `provider`, `share_id`, `to_email` so on-call notices unrecognised values. Resolution happens once per send (in `SendShareInvitation`) so the log fires exactly once, not once per template render.

## Design Decisions

**Separate rate limiter from `internal/ratelimit`.** The generic rate limiter uses token buckets (`golang.org/x/time/rate`) which allow bursts. Email rate limiting requires strict "X per hour" enforcement to stay within provider quotas and prevent spam. A sliding-window algorithm with exact timestamp tracking achieves this.

**Resend as the email provider.** The `Service` interface abstracts the provider, so switching from Resend to another API only requires a new implementation.

**`humanProviderLabel` reads the labels from `models`.** The phrase is `models.ProviderDisplayName(provider) + " session"`: `models` owns provider identity (canonical names, legacy aliases such as `"Claude Code"`, and the labels), so email stays a low-level package with no `analytics` import (3pfh). A value with no label gets the neutral fallback and the ERROR log. `models`' tests keep the label map equal to `CanonicalProviders`, and `TestRegistryCoversAllowedProviders` keeps the analytics registry equal to the same list.

## Testing

```bash
go test ./internal/email/...
```

Tests exercise the `emailRateLimiter` sliding window, `RateLimitedService`, template rendering, and `ResendService` against an `httptest` fake Resend API (`resend_http_test.go` overrides the unexported `resendEmailsURL`; those tests must not call `t.Parallel()`). The real Resend API is never called in tests.

## Dependencies

**Uses:** `internal/models` (`ProviderDisplayName` for provider wording), `internal/logger` (unknown-provider ERROR log), `html/template` (email rendering)

**Used by:** `internal/api` (share invitation sending), `cmd/server/main.go` (service initialization)
