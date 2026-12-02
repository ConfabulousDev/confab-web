package auth_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// middlewareResult is what a wrapped handler observed, plus the response.
type middlewareResult struct {
	rec     *httptest.ResponseRecorder
	called  bool
	userID  int64
	hasUser bool
}

// serveThrough sends method /test through mw with the given credentials (empty
// = omitted) and records what the inner handler saw.
func serveThrough(mw func(http.Handler) http.Handler, method, sessionID, apiKey string) middlewareResult {
	var res middlewareResult
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res.called = true
		res.userID, res.hasUser = auth.GetUserID(r.Context())
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(method, "/test", nil)
	if sessionID != "" {
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: sessionID})
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	res.rec = httptest.NewRecorder()
	handler.ServeHTTP(res.rec, req)
	return res
}

// TestCombinedAuthMiddleware_Integration covers RequireSessionOrAPIKey and
// OptionalAuth against a real database: credential precedence, the anonymous
// path, the domain allow-list, inactive users, and the chained read-only gate.
func TestCombinedAuthMiddleware_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)

	// Two users: one holds a session, the other an API key, so precedence
	// is visible in which user ID reaches the handler.
	type fixture struct {
		sessionUser, keyUser int64
		sessionID, apiKey    string
	}
	setup := func(t *testing.T) fixture {
		t.Helper()
		env.CleanDB(t)
		su := testutil.CreateTestUser(t, env, "session@corp.test", "Session User")
		ku := testutil.CreateTestUser(t, env, "key@other.test", "Key User")
		sid := "combined-session"
		// UTC: web_sessions.expires_at is a timezone-naive TIMESTAMP compared to NOW().
		testutil.CreateTestWebSession(t, env, sid, su.ID, time.Now().UTC().Add(time.Hour))
		key := testutil.CreateTestAPIKeyWithToken(t, env, ku.ID, "combined-key")
		return fixture{sessionUser: su.ID, keyUser: ku.ID, sessionID: sid, apiKey: key.RawToken}
	}

	assertUser := func(t *testing.T, res middlewareResult, want int64) {
		t.Helper()
		if res.rec.Code != http.StatusOK || !res.called {
			t.Fatalf("status = %d called=%v, want 200; body=%q", res.rec.Code, res.called, res.rec.Body.String())
		}
		if !res.hasUser || res.userID != want {
			t.Errorf("user in context = (%d, %v), want (%d, true)", res.userID, res.hasUser, want)
		}
	}
	assertRejected := func(t *testing.T, res middlewareResult, wantStatus int, wantBody string) {
		t.Helper()
		if res.called {
			t.Error("handler must not be called")
		}
		if res.rec.Code != wantStatus {
			t.Errorf("status = %d, want %d", res.rec.Code, wantStatus)
		}
		if got := res.rec.Body.String(); got != wantBody {
			t.Errorf("body = %q, want %q", got, wantBody)
		}
	}

	t.Run("RequireSessionOrAPIKey", func(t *testing.T) {
		mw := func(domains ...string) func(http.Handler) http.Handler {
			return auth.RequireSessionOrAPIKey(env.DB, &auth.OAuthConfig{AllowedEmailDomains: domains})
		}

		t.Run("session alone authenticates", func(t *testing.T) {
			f := setup(t)
			assertUser(t, serveThrough(mw(), http.MethodGet, f.sessionID, ""), f.sessionUser)
		})
		t.Run("API key alone authenticates", func(t *testing.T) {
			f := setup(t)
			assertUser(t, serveThrough(mw(), http.MethodGet, "", f.apiKey), f.keyUser)
		})
		t.Run("session wins over API key", func(t *testing.T) {
			f := setup(t)
			assertUser(t, serveThrough(mw(), http.MethodGet, f.sessionID, f.apiKey), f.sessionUser)
		})
		t.Run("invalid session falls back to API key", func(t *testing.T) {
			f := setup(t)
			assertUser(t, serveThrough(mw(), http.MethodGet, "no-such-session", f.apiKey), f.keyUser)
		})
		t.Run("no credentials is 401", func(t *testing.T) {
			setup(t)
			assertRejected(t, serveThrough(mw(), http.MethodGet, "", ""), http.StatusUnauthorized, "Unauthorized\n")
		})
		t.Run("invalid API key is 401", func(t *testing.T) {
			setup(t)
			assertRejected(t, serveThrough(mw(), http.MethodGet, "", "cfb_not_a_real_key"), http.StatusUnauthorized, "Unauthorized\n")
		})
		t.Run("inactive API key user is 401", func(t *testing.T) {
			f := setup(t)
			setUserAccountState(t, env, f.keyUser, models.UserStatusInactive, false)
			assertRejected(t, serveThrough(mw(), http.MethodGet, "", f.apiKey), http.StatusUnauthorized, "Unauthorized\n")
		})
		t.Run("user outside allowed domains is 403", func(t *testing.T) {
			f := setup(t)
			assertRejected(t, serveThrough(mw("corp.test"), http.MethodGet, "", f.apiKey), http.StatusForbidden, "Email domain not permitted\n")
		})
		t.Run("user inside allowed domains passes", func(t *testing.T) {
			f := setup(t)
			assertUser(t, serveThrough(mw("corp.test"), http.MethodGet, f.sessionID, ""), f.sessionUser)
		})
		t.Run("read-only user may GET but not POST", func(t *testing.T) {
			f := setup(t)
			setUserAccountState(t, env, f.sessionUser, models.UserStatusActive, true)
			assertUser(t, serveThrough(mw(), http.MethodGet, f.sessionID, ""), f.sessionUser)
			assertReadOnlyRejected(t, serveThrough(mw(), http.MethodPost, f.sessionID, ""))
		})
	})

	t.Run("OptionalAuth", func(t *testing.T) {
		mw := func(domains ...string) func(http.Handler) http.Handler {
			return auth.OptionalAuth(env.DB, &auth.OAuthConfig{AllowedEmailDomains: domains})
		}

		t.Run("anonymous continues without a user", func(t *testing.T) {
			setup(t)
			res := serveThrough(mw(), http.MethodGet, "", "")
			if res.rec.Code != http.StatusOK || !res.called || res.hasUser {
				t.Errorf("status=%d called=%v hasUser=%v, want 200 anonymous", res.rec.Code, res.called, res.hasUser)
			}
		})
		t.Run("anonymous with allowed domains configured is 401", func(t *testing.T) {
			setup(t)
			assertRejected(t, serveThrough(mw("corp.test"), http.MethodGet, "", ""), http.StatusUnauthorized, "Authentication required\n")
		})
		t.Run("session alone authenticates", func(t *testing.T) {
			f := setup(t)
			assertUser(t, serveThrough(mw(), http.MethodGet, f.sessionID, ""), f.sessionUser)
		})
		t.Run("API key wins over session", func(t *testing.T) {
			f := setup(t)
			assertUser(t, serveThrough(mw(), http.MethodGet, f.sessionID, f.apiKey), f.keyUser)
		})
		t.Run("inactive API key user falls back to the session", func(t *testing.T) {
			f := setup(t)
			setUserAccountState(t, env, f.keyUser, models.UserStatusInactive, false)
			assertUser(t, serveThrough(mw(), http.MethodGet, f.sessionID, f.apiKey), f.sessionUser)
		})
		t.Run("inactive API key user alone continues anonymously", func(t *testing.T) {
			f := setup(t)
			setUserAccountState(t, env, f.keyUser, models.UserStatusInactive, false)
			res := serveThrough(mw(), http.MethodGet, "", f.apiKey)
			if res.rec.Code != http.StatusOK || !res.called || res.hasUser {
				t.Errorf("status=%d called=%v hasUser=%v, want 200 anonymous", res.rec.Code, res.called, res.hasUser)
			}
		})
		t.Run("user outside allowed domains is 403", func(t *testing.T) {
			f := setup(t)
			assertRejected(t, serveThrough(mw("corp.test"), http.MethodGet, "", f.apiKey), http.StatusForbidden, "Email domain not permitted\n")
		})
		t.Run("read-only user may GET but not POST", func(t *testing.T) {
			f := setup(t)
			setUserAccountState(t, env, f.keyUser, models.UserStatusActive, true)
			assertUser(t, serveThrough(mw(), http.MethodGet, "", f.apiKey), f.keyUser)
			assertReadOnlyRejected(t, serveThrough(mw(), http.MethodPost, "", f.apiKey))
		})
	})
}

// assertReadOnlyRejected checks the structured 403 the chained read-only gate
// returns for a mutating request.
func assertReadOnlyRejected(t *testing.T, res middlewareResult) {
	t.Helper()
	if res.called {
		t.Error("handler must not be called for a read-only user's mutating request")
	}
	if res.rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", res.rec.Code)
	}
	var body auth.ReadOnlyUserError
	if err := json.Unmarshal(res.rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", res.rec.Body.String(), err)
	}
	if body.Error != "read_only_user" {
		t.Errorf("error = %q, want read_only_user", body.Error)
	}
}
