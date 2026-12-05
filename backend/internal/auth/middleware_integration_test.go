package auth_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// middlewareResult is what a wrapped handler observed, plus the response and
// the WARN-level log records the request emitted.
type middlewareResult struct {
	rec     *httptest.ResponseRecorder
	called  bool
	userID  int64
	hasUser bool
	warns   []map[string]any
}

// authRequest is one request's credentials. Empty fields are omitted.
type authRequest struct {
	method        string
	cookie        string // session cookie value
	authorization string // raw Authorization header value
}

// serveThrough sends req through mw and records what the inner handler saw and
// which WARN records the middleware logged on the request-scoped logger.
func serveThrough(mw func(http.Handler) http.Handler, in authRequest) middlewareResult {
	var res middlewareResult
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res.called = true
		res.userID, res.hasUser = auth.GetUserID(r.Context())
		w.WriteHeader(http.StatusOK)
	}))
	method := in.method
	if method == "" {
		method = http.MethodGet
	}
	req := httptest.NewRequest(method, "/test", nil)
	if in.cookie != "" {
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: in.cookie})
	}
	if in.authorization != "" {
		req.Header.Set("Authorization", in.authorization)
	}
	buf := &bytes.Buffer{}
	log := slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	req = req.WithContext(logger.WithLogger(req.Context(), log))

	res.rec = httptest.NewRecorder()
	handler.ServeHTTP(res.rec, req)

	for raw := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if raw == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(raw), &m); err == nil && m["level"] == "WARN" {
			res.warns = append(res.warns, m)
		}
	}
	return res
}

// TestAuthMiddlewareMatrix_Integration pins the behaviour of all four auth
// middlewares (RequireAPIKey, RequireSession, RequireSessionOrAPIKey,
// OptionalAuth) against a real database. The rule under test: a Bearer header
// means API-key auth only on the routes that accept a key, with no fallback to
// the cookie, anonymous access or the demo identity; RequireSession ignores
// Bearer. Every rejection logs exactly one "Auth rejected" WARN with a stable
// reason, and no rejection sets a cookie.
func TestAuthMiddlewareMatrix_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	env.CleanDB(t)

	const (
		demoEmail  = "demo@corp.test"
		demoSecret = "matrix-demo-csrf-secret-0123456789abcdef"
	)

	// Separate users per role, so the user ID reaching the handler shows which
	// credential won. sessionUser is in corp.test, keyUser in other.test.
	sessionUser := testutil.CreateTestUser(t, env, "session@corp.test", "Session User")
	keyUser := testutil.CreateTestUser(t, env, "key@other.test", "Key User")
	inactiveUser := testutil.CreateTestUser(t, env, "inactive@corp.test", "Inactive User")
	readOnlyUser := testutil.CreateTestUser(t, env, "readonly@corp.test", "Read-only User")

	// UTC: web_sessions.expires_at is a timezone-naive TIMESTAMP compared to NOW().
	expiry := time.Now().UTC().Add(time.Hour)
	const sessionCookie = "matrix-session"
	testutil.CreateTestWebSession(t, env, sessionCookie, sessionUser.ID, expiry)
	const readOnlyCookie = "matrix-readonly-session"
	testutil.CreateTestWebSession(t, env, readOnlyCookie, readOnlyUser.ID, expiry)

	validKey := "Bearer " + testutil.CreateTestAPIKeyWithToken(t, env, keyUser.ID, "matrix-key").RawToken
	inactiveKey := "Bearer " + testutil.CreateTestAPIKeyWithToken(t, env, inactiveUser.ID, "matrix-inactive").RawToken
	readOnlyKey := "Bearer " + testutil.CreateTestAPIKeyWithToken(t, env, readOnlyUser.ID, "matrix-readonly").RawToken
	setUserAccountState(t, env, inactiveUser.ID, models.UserStatusInactive, false)
	setUserAccountState(t, env, readOnlyUser.ID, models.UserStatusActive, true)

	if err := auth.BootstrapDemoIdentity(t.Context(), env.DB, demoEmail, demoSecret); err != nil {
		t.Fatalf("BootstrapDemoIdentity: %v", err)
	}
	demoCookie := auth.DemoSessionCookieID(demoSecret, demoEmail)
	var demoUserID int64
	if err := env.DB.QueryRow(env.Ctx, `SELECT id FROM users WHERE email = $1`, demoEmail).Scan(&demoUserID); err != nil {
		t.Fatalf("look up demo user: %v", err)
	}

	const junkKey = "Bearer cfb_not_a_real_key"

	type mwKind string
	const (
		RA  mwKind = "RequireAPIKey"
		RS  mwKind = "RequireSession"
		RSK mwKind = "RequireSessionOrAPIKey"
		OA  mwKind = "OptionalAuth"
	)
	build := func(kind mwKind, demo bool, domains []string) func(http.Handler) http.Handler {
		cfg := &auth.OAuthConfig{AllowedEmailDomains: domains}
		if demo {
			cfg.DemoIdentityEmail = demoEmail
			cfg.CSRFSecretKey = demoSecret
		}
		switch kind {
		case RA:
			return auth.RequireAPIKey(env.DB, domains)
		case RS:
			return auth.RequireSession(env.DB, cfg)
		case RSK:
			return auth.RequireSessionOrAPIKey(env.DB, cfg)
		default:
			return auth.OptionalAuth(env.DB, cfg)
		}
	}

	// want describes the outcome. user > 0: the handler ran as that user;
	// anonymous: the handler ran with no user; otherwise the request was
	// rejected with status/body and exactly one WARN carrying reason.
	type want struct {
		user      int64
		anonymous bool
		readOnly  bool // rejected by the chained read-only gate (structured 403)
		status    int
		body      string
		reason    string
		setCookie bool
	}
	as := func(user int64) want { return want{user: user} }
	anonymous := want{anonymous: true}
	reject := func(status int, body, reason string) want {
		return want{status: status, body: body + "\n", reason: reason}
	}
	var (
		missingHeader  = reject(http.StatusUnauthorized, "Missing Authorization header", "missing_credential")
		malformed      = reject(http.StatusUnauthorized, "Invalid Authorization header format", "malformed_authorization")
		invalidKey     = reject(http.StatusUnauthorized, "Invalid API key", "invalid_api_key")
		deactivated    = reject(http.StatusForbidden, "Account deactivated", "user_inactive")
		noSession      = reject(http.StatusUnauthorized, "Unauthorized", "no_valid_session")
		authRequired   = reject(http.StatusUnauthorized, "Authentication required", "missing_credential")
		domainRejected = reject(http.StatusForbidden, "Email domain not permitted", "email_domain_not_permitted")
		demoUser       = want{user: demoUserID, setCookie: true}
		readOnlyReject = want{readOnly: true}
	)

	type row struct {
		mw      mwKind
		name    string
		req     authRequest
		demo    bool
		domains []string
		want    want
	}
	rows := []row{
		// No credentials.
		{RA, "no credentials", authRequest{}, false, nil, missingHeader},
		{RS, "no credentials", authRequest{}, false, nil, noSession},
		{RSK, "no credentials", authRequest{}, false, nil, noSession},
		{OA, "no credentials", authRequest{}, false, nil, anonymous},
		{OA, "no credentials, domains set", authRequest{}, false, []string{"corp.test"}, authRequired},
		{RS, "no credentials, demo mode", authRequest{}, true, nil, demoUser},
		{RSK, "no credentials, demo mode", authRequest{}, true, nil, demoUser},
		{OA, "no credentials, demo mode", authRequest{}, true, nil, demoUser},
		{RS, "unknown session cookie", authRequest{cookie: "no-such-session"}, false, nil, noSession},
		{RSK, "unknown session cookie", authRequest{cookie: "no-such-session"}, false, nil, noSession},
		{OA, "unknown session cookie", authRequest{cookie: "no-such-session"}, false, nil, anonymous},

		// Invalid Bearer: API-key-only on RA/RSK/OA; RS ignores it.
		{RA, "invalid Bearer", authRequest{authorization: junkKey}, false, nil, invalidKey},
		{RS, "invalid Bearer", authRequest{authorization: junkKey}, false, nil, noSession},
		{RSK, "invalid Bearer", authRequest{authorization: junkKey}, false, nil, invalidKey},
		{OA, "invalid Bearer", authRequest{authorization: junkKey}, false, nil, invalidKey},
		{RA, "empty Bearer token", authRequest{authorization: "Bearer "}, false, nil, invalidKey},
		{RSK, "empty Bearer token", authRequest{authorization: "Bearer "}, false, nil, invalidKey},
		{OA, "empty Bearer token", authRequest{authorization: "Bearer "}, false, nil, invalidKey},
		{RS, "invalid Bearer + cookie", authRequest{cookie: sessionCookie, authorization: junkKey}, false, nil, as(sessionUser.ID)},
		{RSK, "invalid Bearer + cookie", authRequest{cookie: sessionCookie, authorization: junkKey}, false, nil, invalidKey},
		{OA, "invalid Bearer + cookie", authRequest{cookie: sessionCookie, authorization: junkKey}, false, nil, invalidKey},
		{RS, "invalid Bearer, demo mode", authRequest{authorization: junkKey}, true, nil, demoUser},
		{RSK, "invalid Bearer, demo mode", authRequest{authorization: junkKey}, true, nil, invalidKey},
		{OA, "invalid Bearer, demo mode", authRequest{authorization: junkKey}, true, nil, invalidKey},
		{RSK, "invalid Bearer + demo cookie, demo mode", authRequest{cookie: demoCookie, authorization: junkKey}, true, nil, invalidKey},
		{OA, "invalid Bearer + demo cookie, demo mode", authRequest{cookie: demoCookie, authorization: junkKey}, true, nil, invalidKey},

		// Inactive account's key: 403 everywhere a key is accepted.
		{RA, "inactive key", authRequest{authorization: inactiveKey}, false, nil, deactivated},
		{RSK, "inactive key", authRequest{authorization: inactiveKey}, false, nil, deactivated},
		{OA, "inactive key", authRequest{authorization: inactiveKey}, false, nil, deactivated},
		{RSK, "inactive key + cookie", authRequest{cookie: sessionCookie, authorization: inactiveKey}, false, nil, deactivated},
		{OA, "inactive key + cookie", authRequest{cookie: sessionCookie, authorization: inactiveKey}, false, nil, deactivated},
		{RS, "inactive key + cookie", authRequest{cookie: sessionCookie, authorization: inactiveKey}, false, nil, as(sessionUser.ID)},

		// Valid credentials and precedence.
		{RS, "cookie", authRequest{cookie: sessionCookie}, false, nil, as(sessionUser.ID)},
		{RSK, "cookie", authRequest{cookie: sessionCookie}, false, nil, as(sessionUser.ID)},
		{OA, "cookie", authRequest{cookie: sessionCookie}, false, nil, as(sessionUser.ID)},
		{RA, "valid key", authRequest{authorization: validKey}, false, nil, as(keyUser.ID)},
		{RS, "valid key alone", authRequest{authorization: validKey}, false, nil, noSession},
		{RSK, "valid key", authRequest{authorization: validKey}, false, nil, as(keyUser.ID)},
		{OA, "valid key", authRequest{authorization: validKey}, false, nil, as(keyUser.ID)},
		{RA, "cookie + valid key", authRequest{cookie: sessionCookie, authorization: validKey}, false, nil, as(keyUser.ID)},
		{RS, "cookie + valid key", authRequest{cookie: sessionCookie, authorization: validKey}, false, nil, as(sessionUser.ID)},
		{RSK, "cookie + valid key", authRequest{cookie: sessionCookie, authorization: validKey}, false, nil, as(keyUser.ID)},
		{OA, "cookie + valid key", authRequest{cookie: sessionCookie, authorization: validKey}, false, nil, as(keyUser.ID)},
		{RSK, "valid key, demo mode", authRequest{authorization: validKey}, true, nil, as(keyUser.ID)},
		{OA, "valid key, demo mode", authRequest{authorization: validKey}, true, nil, as(keyUser.ID)},

		// Non-Bearer Authorization: malformed for RA, ignored elsewhere.
		{RA, "Basic header", authRequest{authorization: "Basic dXNlcjpwYXNz"}, false, nil, malformed},
		{RA, "Bearer with no space", authRequest{authorization: "Bearer"}, false, nil, malformed},
		{RA, "lowercase bearer", authRequest{authorization: "bearer " + strings.TrimPrefix(validKey, "Bearer ")}, false, nil, malformed},
		{RS, "Basic header + cookie", authRequest{cookie: sessionCookie, authorization: "Basic dXNlcjpwYXNz"}, false, nil, as(sessionUser.ID)},
		{RSK, "Basic header + cookie", authRequest{cookie: sessionCookie, authorization: "Basic dXNlcjpwYXNz"}, false, nil, as(sessionUser.ID)},
		{RSK, "Basic header alone", authRequest{authorization: "Basic dXNlcjpwYXNz"}, false, nil, noSession},
		{RSK, "lowercase bearer + cookie", authRequest{cookie: sessionCookie, authorization: "bearer cfb_x"}, false, nil, as(sessionUser.ID)},
		{OA, "Basic header alone", authRequest{authorization: "Basic dXNlcjpwYXNz"}, false, nil, anonymous},

		// Email-domain allow-list: 403 plus a WARN in every middleware.
		{RA, "key user outside allowed domains", authRequest{authorization: validKey}, false, []string{"corp.test"}, domainRejected},
		{RS, "session user outside allowed domains", authRequest{cookie: sessionCookie}, false, []string{"other.test"}, domainRejected},
		{RSK, "key user outside allowed domains", authRequest{authorization: validKey}, false, []string{"corp.test"}, domainRejected},
		{OA, "key user outside allowed domains", authRequest{authorization: validKey}, false, []string{"corp.test"}, domainRejected},
		{RSK, "session user inside allowed domains", authRequest{cookie: sessionCookie}, false, []string{"corp.test"}, as(sessionUser.ID)},

		// Read-only users may GET but not mutate (chained enforceReadOnly).
		{RA, "read-only key GET", authRequest{authorization: readOnlyKey}, false, nil, as(readOnlyUser.ID)},
		{RA, "read-only key POST", authRequest{method: http.MethodPost, authorization: readOnlyKey}, false, nil, readOnlyReject},
		{RS, "read-only session GET", authRequest{cookie: readOnlyCookie}, false, nil, as(readOnlyUser.ID)},
		{RS, "read-only session POST", authRequest{method: http.MethodPost, cookie: readOnlyCookie}, false, nil, readOnlyReject},
		{RSK, "read-only session POST", authRequest{method: http.MethodPost, cookie: readOnlyCookie}, false, nil, readOnlyReject},
		{RSK, "read-only key POST", authRequest{method: http.MethodPost, authorization: readOnlyKey}, false, nil, readOnlyReject},
		{OA, "read-only key GET", authRequest{authorization: readOnlyKey}, false, nil, as(readOnlyUser.ID)},
		{OA, "read-only key POST", authRequest{method: http.MethodPost, authorization: readOnlyKey}, false, nil, readOnlyReject},
		{OA, "demo user POST", authRequest{method: http.MethodPost}, true, nil, readOnlyReject},
	}

	for _, tc := range rows {
		t.Run(string(tc.mw)+"/"+tc.name, func(t *testing.T) {
			res := serveThrough(build(tc.mw, tc.demo, tc.domains), tc.req)
			w := tc.want
			setCookie := res.rec.Header().Get("Set-Cookie")

			switch {
			case w.readOnly:
				assertReadOnlyRejected(t, res)
				return
			case w.user != 0 || w.anonymous:
				if res.rec.Code != http.StatusOK || !res.called {
					t.Fatalf("status = %d called=%v, want 200; body=%q warns=%v", res.rec.Code, res.called, res.rec.Body.String(), res.warns)
				}
				if w.anonymous && res.hasUser {
					t.Errorf("user in context = %d, want anonymous", res.userID)
				}
				if !w.anonymous && (!res.hasUser || res.userID != w.user) {
					t.Errorf("user in context = (%d, %v), want (%d, true)", res.userID, res.hasUser, w.user)
				}
				if len(res.warns) != 0 {
					t.Errorf("successful request logged WARNs: %v", res.warns)
				}
				if w.setCookie && !strings.Contains(setCookie, auth.SessionCookieName+"=") {
					t.Errorf("Set-Cookie = %q, want the demo session cookie", setCookie)
				}
				if !w.setCookie && setCookie != "" {
					t.Errorf("Set-Cookie = %q, want none", setCookie)
				}
				return
			}

			if res.called {
				t.Error("handler must not run on a rejected request")
			}
			if res.rec.Code != w.status {
				t.Errorf("status = %d, want %d", res.rec.Code, w.status)
			}
			if got := res.rec.Body.String(); got != w.body {
				t.Errorf("body = %q, want %q", got, w.body)
			}
			if setCookie != "" {
				t.Errorf("rejection set a cookie: %q", setCookie)
			}
			if len(res.warns) != 1 {
				t.Fatalf("want exactly one WARN, got %d: %v", len(res.warns), res.warns)
			}
			line := res.warns[0]
			if line["msg"] != "Auth rejected" {
				t.Errorf("msg = %v, want %q", line["msg"], "Auth rejected")
			}
			if line["reason"] != w.reason {
				t.Errorf("reason = %v, want %s", line["reason"], w.reason)
			}
			for _, field := range []string{"client_ip", "method", "path"} {
				if _, ok := line[field]; !ok {
					t.Errorf("WARN missing %s: %v", field, line)
				}
			}
			if raw := tc.req.authorization; raw != "" {
				if token := strings.TrimPrefix(raw, "Bearer "); len(token) > 8 && strings.Contains(fmtLine(line), token) {
					t.Errorf("WARN leaked the credential: %v", line)
				}
			}
		})
	}
}

// fmtLine renders a decoded log record for substring checks.
func fmtLine(line map[string]any) string {
	b, _ := json.Marshal(line)
	return string(b)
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
