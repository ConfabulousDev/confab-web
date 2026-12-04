# anthropic

HTTP client for the Anthropic Messages API.

## Files

| File | Role |
|------|------|
| `client.go` | `Client` struct, constructor with functional options, `CreateMessage` method, response-size cap and error-body truncation |
| `client_test.go` | Tests using `httptest.Server` for `CreateMessage` (structured vs plain errors, error-body truncation, response-size cap), client options, and `GetTextContent` |
| `messages.go` | Request/response types, `APIError`, and helper methods |

## Key Types

- **`Client`** -- HTTP client holding API key, base URL, and `*http.Client`. Created via `NewClient`.
- **`MessagesRequest`** -- Request payload: model, max tokens, system prompt, messages, optional `Thinking`, and optional `OutputConfig`. Optional fields are omitted from the JSON when unset.
- **`ThinkingConfig`** -- Extended-thinking control (`thinking`), e.g. `Type: "disabled"`.
- **`OutputConfig`** / **`OutputFormat`** -- Structured outputs (`output_config.format`): `Type: "json_schema"` plus a raw JSON Schema.
- **`Message`** -- A single conversation turn with `Role` and `Content`.
- **`MessagesResponse`** -- Full API response including content blocks, stop reason, and token usage.
- **`Usage`** -- Token counts: input, output, cache creation, and cache read.
- **`APIError`** -- Structured error from the Anthropic API; implements the `error` interface. Contains a top-level `Type`, a nested `ErrorDetail` of type `ErrorDetails`, and a `StatusCode` (excluded from JSON).
- **`ErrorDetails`** -- Nested error detail within `APIError`, containing `Type` and `Message`.
- **`ContentBlock`** -- A typed content block in the response (currently only `text` type is used).

## Key API

- **`NewClient(apiKey string, opts ...ClientOption) *Client`** -- Creates a client. Default timeout is 60 seconds, default base URL is `https://api.anthropic.com`.
- **`WithBaseURL(url string) ClientOption`** -- Overrides the base URL (useful for testing).
- **`(*Client).CreateMessage(ctx, *MessagesRequest) (*MessagesResponse, error)`** -- Sends a message and returns the response. Returns `*APIError` for HTTP 4xx/5xx responses whose body parses as an Anthropic error with a non-empty `error.message`; returns a plain error otherwise (`API error (status N): <body>`, body echoed up to 2 KiB then `... (truncated)`). A response body over 8 MiB returns `response body exceeds 8388608 bytes`.
- **`(*MessagesResponse).GetTextContent() string`** -- Concatenates all text content blocks into a single string.

## How to Extend

### Adding support for a new API parameter

1. Add the field to `MessagesRequest` in `messages.go` with the appropriate JSON tag.
2. If the response shape changes, update `MessagesResponse` or `ContentBlock` accordingly.

## Invariants

- **This package does no logging.** Every failure path returns a wrapped error; the caller decides what to record. Token usage and generation time are persisted by the caller on the smart-recap card.
- **API errors are structured when they can be.** HTTP 4xx/5xx responses with an Anthropic error body (non-empty `error.message`) are parsed into `*APIError` with status code, error type, and message; callers can type-assert to get details. Any other body (HTML, or JSON that isn't an Anthropic error object, such as `{"detail":"overloaded"}`) becomes a plain error carrying the status and the body, so it is never lost. Such bodies come from proxies and gateways (for example a LiteLLM-style gateway set via `TEST_SMART_RECAP_BASE_URL`).
- **Response reads are bounded.** At most 8 MiB (`maxResponseBytes`) of a response body is read; a larger body is an error, never a truncated parse. Plain error strings echo at most 2 KiB (`maxErrorBodyEcho`) of the body.
- **API version is pinned.** The `anthropic-version` header is set to `2023-06-01` for all requests.

## Design Decisions

**Functional options pattern.** `ClientOption` functions allow optional configuration without a sprawling constructor signature. The defaults (60s timeout, production URL) work for most callers.

**Single `GetTextContent` helper.** Rather than exposing complex content block iteration to callers, the response has a convenience method that handles the common case of extracting concatenated text.

## Testing

```bash
go test ./internal/anthropic/...
```

Tests use `WithBaseURL` to point the client at an `httptest.Server` that returns canned responses.

## Dependencies

**Used by:** `internal/analytics` — the `anthropicRecapLLM` adapter in `smart_recap_llm.go`, selected when `SMART_RECAP_LLM_PROVIDER` is `anthropic` (the default). The adapter owns the smart-recap request shape (structured-output schema, thinking disabled); this package stays a generic client.
