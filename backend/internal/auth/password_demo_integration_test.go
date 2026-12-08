package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/db/dbauth"
	dbuser "github.com/ConfabulousDev/confab-web/internal/db/user"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

func postPasswordLogin(handler http.HandlerFunc, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/auth/password/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// loginErrorRedirect asserts a 303 to /login and returns the query.
func loginErrorRedirect(t *testing.T, rec *httptest.ResponseRecorder) url.Values {
	t.Helper()
	return assertRedirect(t, rec, http.StatusSeeOther, "/login")
}

// TestHandlePasswordLogin_RemainingBranches covers the password-login branches
// not exercised by TestHandlePasswordLogin: demo email, domain restriction,
// oversize password, locked account, inactive user, redirect preservation, and
// the post-login redirect sequence (CLI cookie, then the redirect form field;
// the post_login_redirect cookie is never honored).
func TestHandlePasswordLogin_RemainingBranches(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	ctx := context.Background()

	const password = "correct-horse-battery"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	authStore := &dbauth.Store{DB: env.DB}
	newPasswordUser := func(t *testing.T, email string) *models.User {
		t.Helper()
		env.CleanDB(t)
		u, err := authStore.CreatePasswordUser(ctx, email, hash, false)
		if err != nil {
			t.Fatalf("CreatePasswordUser: %v", err)
		}
		return u
	}
	creds := func(email, pw string) url.Values {
		return url.Values{"email": {email}, "password": {pw}}
	}
	plainCfg := &auth.OAuthConfig{FrontendURL: callbackFrontendURL}
	plain := auth.HandlePasswordLogin(env.DB, plainCfg)

	t.Run("demo identity email gets the generic invalid-credentials copy", func(t *testing.T) {
		newPasswordUser(t, "demo@example.com")
		handler := auth.HandlePasswordLogin(env.DB, &auth.OAuthConfig{FrontendURL: callbackFrontendURL, DemoIdentityEmail: "demo@example.com"})
		rec := postPasswordLogin(handler, creds("DEMO@example.com", password))
		if got := loginErrorRedirect(t, rec).Get("error"); got != "Invalid email or password" {
			t.Errorf("error = %q, want generic invalid-credentials copy", got)
		}
		assertNoSessionMinted(t, env, rec)
	})

	t.Run("email domain not permitted is rejected before authentication", func(t *testing.T) {
		newPasswordUser(t, "user@example.com")
		handler := auth.HandlePasswordLogin(env.DB, &auth.OAuthConfig{FrontendURL: callbackFrontendURL, AllowedEmailDomains: []string{"corp.test"}})
		rec := postPasswordLogin(handler, creds("user@example.com", password))
		if got := loginErrorRedirect(t, rec).Get("error"); got != "Your email domain is not permitted. Contact your administrator." {
			t.Errorf("error = %q, want domain rejection", got)
		}
		assertNoSessionMinted(t, env, rec)
	})

	t.Run("password over MaxPasswordBytes is rejected", func(t *testing.T) {
		q := loginErrorRedirect(t, postPasswordLogin(plain, creds("user@example.com", strings.Repeat("x", auth.MaxPasswordBytes+1))))
		if got := q.Get("error"); got != "Password is too long" {
			t.Errorf("error = %q, want Password is too long", got)
		}
	})

	t.Run("validation errors preserve the redirect parameter", func(t *testing.T) {
		form := creds("user@example.com", "")
		form.Set("redirect", "/sessions/7")
		q := loginErrorRedirect(t, postPasswordLogin(plain, form))
		if got := q.Get("error"); got != "Password is required" {
			t.Errorf("error = %q, want Password is required", got)
		}
		if got := q.Get("redirect"); got != "/sessions/7" {
			t.Errorf("redirect = %q, want /sessions/7", got)
		}
	})

	t.Run("locked account reports temporary lock and mints no session", func(t *testing.T) {
		newPasswordUser(t, "locked@example.com")
		if _, err := env.DB.Conn().ExecContext(ctx,
			`UPDATE identity_passwords SET locked_until = NOW() + interval '1 hour'
			 WHERE identity_id IN (
			   SELECT i.id FROM user_identities i JOIN users u ON u.id = i.user_id
			   WHERE u.email = 'locked@example.com' AND i.provider = 'password')`); err != nil {
			t.Fatalf("lock account: %v", err)
		}
		rec := postPasswordLogin(plain, creds("locked@example.com", password))
		if got := loginErrorRedirect(t, rec).Get("error"); got != "Account is temporarily locked. Please try again later." {
			t.Errorf("error = %q, want temporary lock message", got)
		}
		assertNoSessionMinted(t, env, rec)
	})

	t.Run("inactive user cannot log in and gets the generic copy", func(t *testing.T) {
		u := newPasswordUser(t, "inactive@example.com")
		if err := (&dbuser.Store{DB: env.DB}).UpdateUserStatus(ctx, u.ID, models.UserStatusInactive); err != nil {
			t.Fatalf("UpdateUserStatus: %v", err)
		}
		rec := postPasswordLogin(plain, creds("inactive@example.com", password))
		if got := loginErrorRedirect(t, rec).Get("error"); got != "Invalid email or password" {
			t.Errorf("error = %q, want generic copy (must not reveal inactive state)", got)
		}
		assertNoSessionMinted(t, env, rec)
	})

	withRedirect := func(email, redirect string) url.Values {
		form := creds(email, password)
		form.Set("redirect", redirect)
		return form
	}

	t.Run("redirect form field to a frontend path is honored", func(t *testing.T) {
		newPasswordUser(t, "redir@example.com")
		rec := postPasswordLogin(plain, withRedirect("redir@example.com", "/sessions/7"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != callbackFrontendURL+"/sessions/7" {
			t.Errorf("Location = %q, want %s/sessions/7", loc, callbackFrontendURL)
		}
	})

	t.Run("redirect form field to the backend device page is not prefixed", func(t *testing.T) {
		newPasswordUser(t, "device-redir@example.com")
		rec := postPasswordLogin(plain, withRedirect("device-redir@example.com", "/auth/device?code=ABCD-2345"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/auth/device?code=ABCD-2345" {
			t.Errorf("Location = %q, want /auth/device?code=ABCD-2345", loc)
		}
	})

	for _, bad := range []string{"//evil.com/phish", "https://evil.com", "/\\evil.com", "/sessions\x00"} {
		t.Run("unsafe redirect form field "+url.QueryEscape(bad)+" falls back to the frontend root", func(t *testing.T) {
			newPasswordUser(t, "open-redir@example.com")
			rec := postPasswordLogin(plain, withRedirect("open-redir@example.com", bad))
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want 303", rec.Code)
			}
			if loc := rec.Header().Get("Location"); loc != callbackFrontendURL {
				t.Errorf("Location = %q, want frontend root %q", loc, callbackFrontendURL)
			}
		})
	}

	t.Run("cli_redirect cookie wins over the redirect form field", func(t *testing.T) {
		newPasswordUser(t, "cli-first@example.com")
		rec := postPasswordLogin(plain, withRedirect("cli-first@example.com", "/sessions/7"),
			&http.Cookie{Name: "cli_redirect", Value: "/auth/cli/authorize?callback=x&confirmed=1"})
		if loc := rec.Header().Get("Location"); loc != "/auth/cli/authorize?callback=x&confirmed=1" {
			t.Errorf("Location = %q, want the cli_redirect target", loc)
		}
	})

	t.Run("stale post_login_redirect cookie is ignored and cleared", func(t *testing.T) {
		newPasswordUser(t, "stale@example.com")
		rec := postPasswordLogin(plain, creds("stale@example.com", password),
			&http.Cookie{Name: "post_login_redirect", Value: "/sessions/9"})
		if loc := rec.Header().Get("Location"); loc != callbackFrontendURL {
			t.Errorf("Location = %q, want frontend root %q (cookie must not be honored)", loc, callbackFrontendURL)
		}
		if c := findCookie(rec, "post_login_redirect"); c == nil || c.MaxAge != -1 {
			t.Error("post_login_redirect cookie must be cleared")
		}
	})

	t.Run("redirect form field wins over a stale post_login_redirect cookie", func(t *testing.T) {
		newPasswordUser(t, "field-wins@example.com")
		rec := postPasswordLogin(plain, withRedirect("field-wins@example.com", "/sessions/7"),
			&http.Cookie{Name: "post_login_redirect", Value: "/sessions/9"})
		if loc := rec.Header().Get("Location"); loc != callbackFrontendURL+"/sessions/7" {
			t.Errorf("Location = %q, want %s/sessions/7", loc, callbackFrontendURL)
		}
	})

	t.Run("password login from the device page lands back on the device page", func(t *testing.T) {
		newPasswordUser(t, "device-e2e@example.com")
		devicePage := auth.HandleDevicePage(env.DB, plainCfg)

		// 1. Unauthenticated device page bounces to the login selector.
		rec := httptest.NewRecorder()
		devicePage.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/device?code=ABCD-2345", nil))
		redirect := assertRedirect(t, rec, http.StatusTemporaryRedirect, "/login").Get("redirect")
		if redirect != "/auth/device?code=ABCD-2345" {
			t.Fatalf("login redirect param = %q, want /auth/device?code=ABCD-2345", redirect)
		}

		// 2. LoginPage posts that value back as the hidden redirect field.
		rec = postPasswordLogin(plain, withRedirect("device-e2e@example.com", redirect))
		if loc := rec.Header().Get("Location"); loc != redirect {
			t.Fatalf("Location = %q, want %q", loc, redirect)
		}
		session := findCookie(rec, auth.SessionCookieName)
		if session == nil || session.Value == "" {
			t.Fatal("password login must mint a session cookie")
		}

		// 3. Following the redirect with the new session renders the code form.
		req := httptest.NewRequest(http.MethodGet, redirect, nil)
		req.AddCookie(session)
		rec = httptest.NewRecorder()
		devicePage.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("device page status = %d, want 200", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "ABCD-2345") {
			t.Error("device page should prefill the code")
		}
	})

	t.Run("cli_redirect cookie resumes the CLI flow", func(t *testing.T) {
		newPasswordUser(t, "cli@example.com")
		rec := postPasswordLogin(plain, creds("cli@example.com", password),
			&http.Cookie{Name: "cli_redirect", Value: "/auth/cli/authorize?callback=x&confirmed=1"})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/auth/cli/authorize?callback=x&confirmed=1" {
			t.Errorf("Location = %q, want the cli_redirect target", loc)
		}
	})

	t.Run("malformed form body is a 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/auth/password/login", strings.NewReader("%zz"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		plain.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", rec.Code)
		}
	})
}

// TestAutoImpersonateIfDemo_Integration covers the demo fallback against a
// real database: lazy self-healing when the shared row is missing, cookie
// handling for matching and foreign cookies, and provisioning failure.
func TestAutoImpersonateIfDemo_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	defer env.Cleanup(t)
	ctx := context.Background()
	const demoEmail = "demo@confab.test"
	sharedID := auth.DemoSessionCookieID(demoCSRFSecret, demoEmail)
	demoCfg := &auth.OAuthConfig{DemoIdentityEmail: demoEmail, CSRFSecretKey: demoCSRFSecret}

	t.Run("missing shared row is re-provisioned and the cookie set", func(t *testing.T) {
		env.CleanDB(t)
		rec := httptest.NewRecorder()
		res := auth.AutoImpersonateIfDemo(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me", nil), env.DB, demoCfg)
		userID, email, readOnly, ok := auth.AuthResultForTest(res)
		if !ok {
			t.Fatal("expected demo auth result")
		}
		if email != demoEmail || !readOnly {
			t.Errorf("result email=%q readOnly=%v, want read-only demo user", email, readOnly)
		}
		c := findCookie(rec, auth.SessionCookieName)
		if c == nil || c.Value != sharedID || !c.HttpOnly {
			t.Fatalf("shared demo cookie not set correctly: %+v", c)
		}
		// Self-healing: the shared row now exists and resolves to the demo user.
		session, err := (&dbauth.Store{DB: env.DB}).GetWebSession(ctx, sharedID, 0)
		if err != nil {
			t.Fatalf("shared session row not provisioned: %v", err)
		}
		if session.UserID != userID || !session.ReadOnly {
			t.Errorf("shared session = %+v, want read-only row for user %d", session, userID)
		}
	})

	t.Run("bootstrapped identity whose shared row was deleted is re-provisioned read-only", func(t *testing.T) {
		env.CleanDB(t)
		if err := auth.BootstrapDemoIdentity(ctx, env.DB, demoEmail, demoCSRFSecret); err != nil {
			t.Fatalf("BootstrapDemoIdentity: %v", err)
		}
		authStore := &dbauth.Store{DB: env.DB}
		bootstrapped, err := authStore.GetWebSession(ctx, sharedID, 0)
		if err != nil {
			t.Fatalf("bootstrapped shared session: %v", err)
		}
		// Operator story: the user row survives, only the shared row is gone.
		if _, err := env.DB.Conn().ExecContext(ctx, `DELETE FROM web_sessions WHERE id = $1`, sharedID); err != nil {
			t.Fatalf("delete shared row: %v", err)
		}

		rec := httptest.NewRecorder()
		res := auth.AutoImpersonateIfDemo(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me", nil), env.DB, demoCfg)
		userID, email, readOnly, ok := auth.AuthResultForTest(res)
		if !ok {
			t.Fatal("expected demo auth result")
		}
		if email != demoEmail || !readOnly {
			t.Errorf("result email=%q readOnly=%v, want read-only demo user", email, readOnly)
		}
		if userID != bootstrapped.UserID {
			t.Errorf("result user = %d, want the bootstrapped demo user %d (no second user)", userID, bootstrapped.UserID)
		}
		if c := findCookie(rec, auth.SessionCookieName); c == nil || c.Value != sharedID {
			t.Fatalf("shared demo cookie not set correctly: %+v", c)
		}

		session, err := authStore.GetWebSession(ctx, sharedID, 0)
		if err != nil {
			t.Fatalf("shared session row not re-provisioned: %v", err)
		}
		if session.UserID != bootstrapped.UserID || !session.ReadOnly {
			t.Errorf("shared session = %+v, want read-only row for user %d", session, bootstrapped.UserID)
		}
		var rows int
		if err := env.DB.Conn().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM web_sessions WHERE user_id = $1`, bootstrapped.UserID).Scan(&rows); err != nil {
			t.Fatalf("count web_sessions: %v", err)
		}
		if rows != 1 {
			t.Errorf("web_sessions rows for demo user = %d, want exactly 1", rows)
		}
	})

	t.Run("existing shared row with matching cookie does not re-set the cookie", func(t *testing.T) {
		env.CleanDB(t)
		if err := auth.BootstrapDemoIdentity(ctx, env.DB, demoEmail, demoCSRFSecret); err != nil {
			t.Fatalf("BootstrapDemoIdentity: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: sharedID})
		rec := httptest.NewRecorder()
		_, _, readOnly, ok := auth.AuthResultForTest(auth.AutoImpersonateIfDemo(rec, req, env.DB, demoCfg))
		if !ok || !readOnly {
			t.Fatalf("expected read-only demo result, got ok=%v readOnly=%v", ok, readOnly)
		}
		if c := findCookie(rec, auth.SessionCookieName); c != nil {
			t.Errorf("cookie re-set although request already carried it: %+v", c)
		}
	})

	t.Run("existing shared row with a foreign cookie swaps in the demo cookie", func(t *testing.T) {
		env.CleanDB(t)
		if err := auth.BootstrapDemoIdentity(ctx, env.DB, demoEmail, demoCSRFSecret); err != nil {
			t.Fatalf("BootstrapDemoIdentity: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "expired-real-session"})
		rec := httptest.NewRecorder()
		if _, _, _, ok := auth.AuthResultForTest(auth.AutoImpersonateIfDemo(rec, req, env.DB, demoCfg)); !ok {
			t.Fatal("expected demo auth result")
		}
		if c := findCookie(rec, auth.SessionCookieName); c == nil || c.Value != sharedID {
			t.Errorf("demo cookie not set over a foreign cookie: %+v", c)
		}
	})

	t.Run("provisioning failure returns nil and sets no cookie", func(t *testing.T) {
		env.CleanDB(t)
		// A canceled request context makes every DB call fail, so neither the
		// lookup nor the lazy re-provisioning can succeed.
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil).WithContext(cctx)
		rec := httptest.NewRecorder()
		if _, _, _, ok := auth.AuthResultForTest(auth.AutoImpersonateIfDemo(rec, req, env.DB, demoCfg)); ok {
			t.Error("expected nil when the demo identity cannot be provisioned")
		}
		if c := findCookie(rec, auth.SessionCookieName); c != nil {
			t.Errorf("cookie set despite provisioning failure: %+v", c)
		}
	})
}
