package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCreateMessage(t *testing.T) {
	t.Run("successful request", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Verify headers
			if r.Header.Get("X-API-Key") != "test-key" {
				t.Errorf("expected X-API-Key header to be test-key, got %s", r.Header.Get("X-API-Key"))
			}
			if r.Header.Get("anthropic-version") != apiVersion {
				t.Errorf("expected anthropic-version header to be %s, got %s", apiVersion, r.Header.Get("anthropic-version"))
			}
			if r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("expected Content-Type header to be application/json, got %s", r.Header.Get("Content-Type"))
			}

			// Verify request body
			var req MessagesRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("failed to decode request body: %v", err)
			}
			if req.Model != "claude-haiku-4-5-20251101" {
				t.Errorf("expected model to be claude-haiku-4-5-20251101, got %s", req.Model)
			}
			if req.MaxTokens != 1400 {
				t.Errorf("expected max_tokens to be 1400, got %d", req.MaxTokens)
			}

			// Return mock response
			resp := MessagesResponse{
				ID:   "msg_123",
				Type: "message",
				Role: "assistant",
				Content: []ContentBlock{
					{Type: "text", Text: `{"recap":"test recap"}`},
				},
				Model:      "claude-haiku-4-5-20251101",
				StopReason: "end_turn",
				Usage: Usage{
					InputTokens:  100,
					OutputTokens: 50,
				},
			}
			json.NewEncoder(w).Encode(resp)
		}))
		defer server.Close()

		client := NewClient("test-key", WithBaseURL(server.URL))

		resp, err := client.CreateMessage(context.Background(), &MessagesRequest{
			Model:     "claude-haiku-4-5-20251101",
			MaxTokens: 1400,
			System:    "You are a helpful assistant.",
			Messages: []Message{
				{Role: "user", Content: "Analyze this session"},
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if resp.ID != "msg_123" {
			t.Errorf("expected ID to be msg_123, got %s", resp.ID)
		}
		if resp.Usage.InputTokens != 100 {
			t.Errorf("expected InputTokens to be 100, got %d", resp.Usage.InputTokens)
		}
		if resp.Usage.OutputTokens != 50 {
			t.Errorf("expected OutputTokens to be 50, got %d", resp.Usage.OutputTokens)
		}
		if resp.GetTextContent() != `{"recap":"test recap"}` {
			t.Errorf("unexpected text content: %s", resp.GetTextContent())
		}
	})

	t.Run("API error response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			resp := APIError{
				Type: "error",
				ErrorDetail: ErrorDetails{
					Type:    "invalid_request_error",
					Message: "Invalid model specified",
				},
			}
			json.NewEncoder(w).Encode(resp)
		}))
		defer server.Close()

		client := NewClient("test-key", WithBaseURL(server.URL))

		_, err := client.CreateMessage(context.Background(), &MessagesRequest{
			Model:     "invalid-model",
			MaxTokens: 100,
			Messages: []Message{
				{Role: "user", Content: "test"},
			},
		})
		if err == nil {
			t.Fatal("expected error, got nil")
		}

		apiErr, ok := err.(*APIError)
		if !ok {
			t.Fatalf("expected *APIError, got %T", err)
		}
		if apiErr.StatusCode != http.StatusBadRequest {
			t.Errorf("expected status code 400, got %d", apiErr.StatusCode)
		}
		if apiErr.ErrorDetail.Type != "invalid_request_error" {
			t.Errorf("expected error type invalid_request_error, got %s", apiErr.ErrorDetail.Type)
		}
	})

	t.Run("rate limit error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			resp := APIError{
				Type: "error",
				ErrorDetail: ErrorDetails{
					Type:    "rate_limit_error",
					Message: "Rate limit exceeded",
				},
			}
			json.NewEncoder(w).Encode(resp)
		}))
		defer server.Close()

		client := NewClient("test-key", WithBaseURL(server.URL))

		_, err := client.CreateMessage(context.Background(), &MessagesRequest{
			Model:     "claude-haiku-4-5-20251101",
			MaxTokens: 100,
			Messages: []Message{
				{Role: "user", Content: "test"},
			},
		})
		if err == nil {
			t.Fatal("expected error, got nil")
		}

		apiErr, ok := err.(*APIError)
		if !ok {
			t.Fatalf("expected *APIError, got %T", err)
		}
		if apiErr.StatusCode != http.StatusTooManyRequests {
			t.Errorf("expected status code 429, got %d", apiErr.StatusCode)
		}
	})

	t.Run("non-JSON error body returns plain error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>bad gateway</html>"))
		}))
		defer server.Close()

		client := NewClient("test-key", WithBaseURL(server.URL))

		_, err := client.CreateMessage(context.Background(), &MessagesRequest{
			Model:     "claude-haiku-4-5-20251101",
			MaxTokens: 100,
			Messages:  []Message{{Role: "user", Content: "test"}},
		})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if _, ok := err.(*APIError); ok {
			t.Fatalf("non-JSON body must not produce *APIError, got %v", err)
		}
		want := "API error (status 502): <html>bad gateway</html>"
		if err.Error() != want {
			t.Errorf("error = %q, want %q", err.Error(), want)
		}
	})

	t.Run("malformed success body", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("not json"))
		}))
		defer server.Close()

		client := NewClient("test-key", WithBaseURL(server.URL))

		resp, err := client.CreateMessage(context.Background(), &MessagesRequest{
			Model:     "claude-haiku-4-5-20251101",
			MaxTokens: 100,
			Messages:  []Message{{Role: "user", Content: "test"}},
		})
		if err == nil {
			t.Fatalf("expected unmarshal error, got response %+v", resp)
		}
		if !strings.HasPrefix(err.Error(), "failed to unmarshal response: ") {
			t.Errorf("error = %q, want failed to unmarshal response prefix", err.Error())
		}
	})

	t.Run("context cancellation", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(100 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		client := NewClient("test-key", WithBaseURL(server.URL))

		ctx, cancel := context.WithCancel(context.Background())
		cancel() // Cancel immediately

		_, err := client.CreateMessage(ctx, &MessagesRequest{
			Model:     "claude-haiku-4-5-20251101",
			MaxTokens: 100,
			Messages: []Message{
				{Role: "user", Content: "test"},
			},
		})
		if err == nil {
			t.Fatal("expected error due to cancelled context, got nil")
		}
	})
}

func TestMessagesRequest_ThinkingAndOutputConfigSerialization(t *testing.T) {
	t.Run("omitted when nil", func(t *testing.T) {
		raw, err := json.Marshal(MessagesRequest{Model: "m", MaxTokens: 1, Messages: []Message{{Role: "user", Content: "u"}}})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		for _, k := range []string{"thinking", "output_config", "temperature"} {
			if _, ok := body[k]; ok {
				t.Errorf("%q must be omitted when unset, got %s", k, raw)
			}
		}
	})

	t.Run("serialized when set", func(t *testing.T) {
		raw, err := json.Marshal(MessagesRequest{
			Model:     "m",
			MaxTokens: 1,
			Messages:  []Message{{Role: "user", Content: "u"}},
			Thinking:  &ThinkingConfig{Type: "disabled"},
			OutputConfig: &OutputConfig{Format: &OutputFormat{
				Type:   "json_schema",
				Schema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
			}},
		})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		var body struct {
			Thinking     map[string]any `json:"thinking"`
			OutputConfig struct {
				Format struct {
					Type   string         `json:"type"`
					Schema map[string]any `json:"schema"`
				} `json:"format"`
			} `json:"output_config"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if body.Thinking["type"] != "disabled" || len(body.Thinking) != 1 {
			t.Errorf("thinking = %v, want {type: disabled}", body.Thinking)
		}
		if body.OutputConfig.Format.Type != "json_schema" {
			t.Errorf("output_config.format.type = %q", body.OutputConfig.Format.Type)
		}
		if body.OutputConfig.Format.Schema["type"] != "object" || body.OutputConfig.Format.Schema["additionalProperties"] != false {
			t.Errorf("output_config.format.schema = %v, want the raw schema inlined", body.OutputConfig.Format.Schema)
		}
	})
}

func TestClientOptions(t *testing.T) {
	t.Run("WithBaseURL", func(t *testing.T) {
		client := NewClient("test-key", WithBaseURL("https://custom.api.com"))
		if client.baseURL != "https://custom.api.com" {
			t.Errorf("expected baseURL to be https://custom.api.com, got %s", client.baseURL)
		}
	})
}

func TestMessagesResponse_GetTextContent(t *testing.T) {
	resp := MessagesResponse{
		Content: []ContentBlock{
			{Type: "text", Text: "Hello "},
			{Type: "text", Text: "world!"},
		},
	}
	if resp.GetTextContent() != "Hello world!" {
		t.Errorf("expected 'Hello world!', got %s", resp.GetTextContent())
	}
}

func TestAPIError_Error(t *testing.T) {
	err := &APIError{
		Type:        "error",
		ErrorDetail: ErrorDetails{Type: "invalid_request_error", Message: "Invalid model specified"},
		StatusCode:  http.StatusBadRequest,
	}
	want := "anthropic API error (status 400, type invalid_request_error): Invalid model specified"
	if got := err.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func testRequest() *MessagesRequest {
	return &MessagesRequest{
		Model:     "claude-haiku-4-5-20251101",
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "test"}},
	}
}

func TestCreateMessage_ErrorBodyWithoutMessageReturnsPlainError(t *testing.T) {
	// Valid JSON that is not an Anthropic error object (no error.message), e.g.
	// from a proxy or gateway, must not be surfaced as an empty *APIError.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"detail":"overloaded"}`))
	}))
	defer server.Close()

	_, err := NewClient("k", WithBaseURL(server.URL)).CreateMessage(context.Background(), testRequest())
	if err == nil {
		t.Fatal("expected error for 503")
	}
	if apiErr, ok := errors.AsType[*APIError](err); ok {
		t.Fatalf("body without error.message must not produce *APIError, got %v", apiErr)
	}
	want := `API error (status 503): {"detail":"overloaded"}`
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

func TestCreateMessage_ErrorBodyEchoIsTruncated(t *testing.T) {
	t.Run("body over 2 KiB is truncated", func(t *testing.T) {
		body := strings.Repeat("a", maxErrorBodyEcho) + strings.Repeat("Z", 1000)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(body))
		}))
		defer server.Close()

		_, err := NewClient("k", WithBaseURL(server.URL)).CreateMessage(context.Background(), testRequest())
		if err == nil {
			t.Fatal("expected error for 502")
		}
		want := "API error (status 502): " + strings.Repeat("a", maxErrorBodyEcho) + "... (truncated)"
		if err.Error() != want {
			t.Errorf("error must echo at most %d body bytes then a truncation marker; got %d chars", maxErrorBodyEcho, len(err.Error()))
		}
	})

	t.Run("multi-byte rune at the cut is not split", func(t *testing.T) {
		// "é" is 2 bytes and starts at byte 2047, so a raw 2048-byte cut would split it.
		body := strings.Repeat("a", maxErrorBodyEcho-1) + "é" + "tail"
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(body))
		}))
		defer server.Close()

		_, err := NewClient("k", WithBaseURL(server.URL)).CreateMessage(context.Background(), testRequest())
		if err == nil {
			t.Fatal("expected error for 502")
		}
		if !utf8.ValidString(err.Error()) {
			t.Fatal("truncated error string must be valid UTF-8")
		}
		want := "API error (status 502): " + strings.Repeat("a", maxErrorBodyEcho-1) + "... (truncated)"
		if err.Error() != want {
			t.Errorf("truncation must back off to the rune boundary; got suffix %q", err.Error()[len(err.Error())-30:])
		}
	})

	t.Run("body of exactly 2 KiB is echoed whole", func(t *testing.T) {
		body := strings.Repeat("a", maxErrorBodyEcho)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(body))
		}))
		defer server.Close()

		_, err := NewClient("k", WithBaseURL(server.URL)).CreateMessage(context.Background(), testRequest())
		if err == nil {
			t.Fatal("expected error for 502")
		}
		if want := "API error (status 502): " + body; err.Error() != want {
			t.Errorf("a body at the echo limit must not be marked truncated; got suffix %q", err.Error()[len(err.Error())-20:])
		}
	})
}

func TestCreateMessage_ResponseBodyIsBounded(t *testing.T) {
	t.Run("body over the cap is rejected, not parsed truncated", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(w, io.LimitReader(repeatReader('a'), maxResponseBytes+1))
		}))
		defer server.Close()

		_, err := NewClient("k", WithBaseURL(server.URL)).CreateMessage(context.Background(), testRequest())
		if err == nil {
			t.Fatal("expected error for oversized body")
		}
		if want := "response body exceeds 8388608 bytes"; err.Error() != want {
			t.Errorf("error = %q, want %q", err.Error(), want)
		}
	})

	t.Run("body exactly at the cap is parsed", func(t *testing.T) {
		payload := `{"id":"msg_cap","content":[{"type":"text","text":"ok"}]}`
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, payload)
			_, _ = io.Copy(w, io.LimitReader(repeatReader(' '), int64(maxResponseBytes-len(payload))))
		}))
		defer server.Close()

		resp, err := NewClient("k", WithBaseURL(server.URL)).CreateMessage(context.Background(), testRequest())
		if err != nil {
			t.Fatalf("a body of exactly %d bytes must be accepted: %v", maxResponseBytes, err)
		}
		if resp.ID != "msg_cap" || resp.GetTextContent() != "ok" {
			t.Errorf("resp = %+v", resp)
		}
	})
}

// repeatReader yields an endless stream of its own byte value.
type repeatReader byte

func (r repeatReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(r)
	}
	return len(p), nil
}
