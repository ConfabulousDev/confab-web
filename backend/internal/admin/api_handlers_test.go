package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/ConfabulousDev/confab-web/internal/admin"
	"github.com/ConfabulousDev/confab-web/internal/api"
	"github.com/ConfabulousDev/confab-web/internal/auth"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/dbauth"
	dbuser "github.com/ConfabulousDev/confab-web/internal/db/user"
	"github.com/ConfabulousDev/confab-web/internal/logger"
	"github.com/ConfabulousDev/confab-web/internal/models"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

// setupTestServer creates a test HTTP server with the full middleware stack.
func setupTestServer(t *testing.T, env *testutil.TestEnvironment) *testutil.TestServer {
	t.Helper()

	testutil.SetEnvForTest(t, "CSRF_SECRET_KEY", "test-csrf-secret-key-32-bytes!!")
	testutil.SetEnvForTest(t, "ALLOWED_ORIGINS", "http://localhost:3000")
	testutil.SetEnvForTest(t, "FRONTEND_URL", "http://localhost:3000")
	testutil.SetEnvForTest(t, "INSECURE_DEV_MODE", "true")
	testutil.SetEnvForTest(t, "ENABLE_SHARE_CREATION", "true")

	oauthConfig := auth.OAuthConfig{
		PasswordEnabled: true,
	}

	apiServer := api.NewServer(env.DB, env.Storage, &oauthConfig, nil, api.BuildInfo{})
	handler := apiServer.SetupRoutes()

	return testutil.StartTestServer(t, env, handler)
}

// adminClient creates an authenticated test client for the given admin user.
func adminClient(t *testing.T, env *testutil.TestEnvironment, ts *testutil.TestServer, userID int64) *testutil.TestClient {
	t.Helper()
	token := testutil.CreateTestWebSessionWithToken(t, env, userID)
	return testutil.NewTestClient(t, ts).WithSession(token)
}

// TestAdminAPI_RejectsBadInput covers the input-validation branches of the user
// and system-share handlers that the happy-path tests don't reach.
func TestAdminAPI_RejectsBadInput(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
	testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")
	ts := setupTestServer(t, env)
	client := adminClient(t, env, ts, adminUser.ID)

	t.Run("non-numeric user id → 400 on every /users/{id} endpoint", func(t *testing.T) {
		for _, tc := range []struct{ method, path string }{
			{http.MethodPost, "/api/v1/admin/users/abc/deactivate"},
			{http.MethodPost, "/api/v1/admin/users/abc/activate"},
			{http.MethodPost, "/api/v1/admin/users/abc/grant-admin"},
			{http.MethodPost, "/api/v1/admin/users/abc/revoke-admin"},
			{http.MethodDelete, "/api/v1/admin/users/abc?confirm=x"},
		} {
			var body any // DELETE carries no body
			if tc.method == http.MethodPost {
				body = map[string]string{} // POSTs need a JSON Content-Type
			}
			resp, err := client.Request(tc.method, tc.path, body)
			if err != nil {
				t.Fatalf("%s %s: %v", tc.method, tc.path, err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("%s %s: expected 400, got %d", tc.method, tc.path, resp.StatusCode)
			}
		}
	})

	t.Run("grant-admin on unknown user → 404", func(t *testing.T) {
		resp, err := client.Post("/api/v1/admin/users/999999999/grant-admin", map[string]string{})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusNotFound)
		resp.Body.Close()
	})

	t.Run("activate/deactivate/delete on unknown user → 404", func(t *testing.T) {
		for _, tc := range []struct {
			method, path string
			body         any
		}{
			{http.MethodPost, "/api/v1/admin/users/999999999/activate", map[string]string{}},
			// A confirmation that can't match must not mask the missing user.
			{http.MethodPost, "/api/v1/admin/users/999999999/deactivate", map[string]string{"confirm": "x"}},
			{http.MethodDelete, "/api/v1/admin/users/999999999?confirm=x", nil},
		} {
			resp, err := client.Request(tc.method, tc.path, tc.body)
			if err != nil {
				t.Fatalf("%s %s: %v", tc.method, tc.path, err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Errorf("%s %s: must return 404 for an unknown user, got %d: %s", tc.method, tc.path, resp.StatusCode, body)
			}
		}
	})

	t.Run("malformed JSON body → 400 on every decoding endpoint", func(t *testing.T) {
		for _, tc := range []struct{ method, path string }{
			{http.MethodPost, "/api/v1/admin/users"},
			{http.MethodPost, "/api/v1/admin/system-shares"},
			{http.MethodPut, "/api/v1/admin/settings/smart-recap-prompt"},
			{http.MethodPost, "/api/v1/admin/cards/invalidate"},
			{http.MethodPost, "/api/v1/admin/precompute-failures/release"},
		} {
			resp, err := client.Request(tc.method, tc.path, "{")
			if err != nil {
				t.Fatalf("%s %s: %v", tc.method, tc.path, err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("%s %s: expected 400, got %d", tc.method, tc.path, resp.StatusCode)
			}
		}
	})

	t.Run("system share without session_id → 400", func(t *testing.T) {
		resp, err := client.Post("/api/v1/admin/system-shares", map[string]string{})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		resp.Body.Close()
	})
}

// TestAdminUserHandlers_DBErrorIs500: a database failure loading the target
// user is a 500 "Failed to load user" — never a 404 (delete), a 400
// confirmation mismatch (deactivate) or an update with an empty audit email
// (activate). The request context is already cancelled, so every DB call fails.
func TestAdminUserHandlers_DBErrorIs500(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	target := testutil.CreateTestUser(t, env, "target@example.com", "Target")
	h := admin.NewHandlers(env.DB, env.Storage, "http://localhost:3000", nil, true)

	for _, tc := range []struct {
		name    string
		method  string
		target  string
		body    string
		handler http.HandlerFunc
	}{
		{"deactivate", http.MethodPost, "/deactivate", `{"confirm":"target@example.com"}`, h.HandleDeactivateUserAPI},
		{"activate", http.MethodPost, "/activate", `{}`, h.HandleActivateUserAPI},
		{"delete", http.MethodDelete, "?confirm=target@example.com", "", h.HandleDeleteUserAPI},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rctx := chi.NewRouteContext()
			rctx.URLParams.Add("id", strconv.FormatInt(target.ID, 10))
			ctx, cancel := context.WithCancel(context.WithValue(context.Background(), chi.RouteCtxKey, rctx))
			cancel()
			req := httptest.NewRequest(tc.method, "/api/v1/admin/users/"+strconv.FormatInt(target.ID, 10)+tc.target, strings.NewReader(tc.body)).WithContext(ctx)

			rr := httptest.NewRecorder()
			tc.handler(rr, req)

			if rr.Code != http.StatusInternalServerError {
				t.Fatalf("must return 500 on a database error, got %d: %s", rr.Code, rr.Body.String())
			}
			var body struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil || body.Error != "Failed to load user" {
				t.Errorf(`expected error "Failed to load user", got %q (decode err %v)`, rr.Body.String(), err)
			}
		})
	}

	// Nothing was mutated.
	var status string
	if err := env.DB.QueryRow(env.Ctx, "SELECT status FROM users WHERE id = $1", target.ID).Scan(&status); err != nil {
		t.Fatalf("target user must still exist: %v", err)
	}
	if status != "active" {
		t.Errorf("target status must be unchanged, got %q", status)
	}
}

// ===================================================================
// GET /api/v1/me — is_admin field
// ===================================================================

func TestGetMe_IsAdmin(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("admin user sees is_admin true", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, user.ID)

		resp, err := client.Get("/api/v1/me")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}

		testutil.RequireStatus(t, resp, http.StatusOK)

		var body map[string]any
		testutil.ParseJSON(t, resp, &body)
		if body["is_admin"] != true {
			t.Errorf("expected is_admin=true, got %v", body["is_admin"])
		}
	})

	t.Run("non-admin user sees is_admin false", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "user@example.com", "User")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, user.ID)

		resp, err := client.Get("/api/v1/me")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}

		testutil.RequireStatus(t, resp, http.StatusOK)

		var body map[string]any
		testutil.ParseJSON(t, resp, &body)
		if body["is_admin"] != false {
			t.Errorf("expected is_admin=false, got %v", body["is_admin"])
		}
	})
}

// ===================================================================
// Admin API auth enforcement
// ===================================================================

func TestAdminAPI_AuthEnforcement(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	// Use empty body for POST requests to satisfy Content-Type validation middleware
	emptyBody := map[string]string{}

	endpoints := []struct {
		method string
		path   string
		body   any
	}{
		{"GET", "/api/v1/admin/users", nil},
		{"POST", "/api/v1/admin/users", emptyBody},
		{"POST", "/api/v1/admin/users/1/deactivate", emptyBody},
		{"POST", "/api/v1/admin/users/1/activate", emptyBody},
		{"DELETE", "/api/v1/admin/users/1", nil},
		{"GET", "/api/v1/admin/system-shares", nil},
		{"POST", "/api/v1/admin/system-shares", emptyBody},
	}

	t.Run("unauthenticated gets 401", func(t *testing.T) {
		env.CleanDB(t)
		ts := setupTestServer(t, env)
		client := testutil.NewTestClient(t, ts)

		for _, ep := range endpoints {
			resp, err := client.Request(ep.method, ep.path, ep.body)
			if err != nil {
				t.Fatalf("%s %s: request failed: %v", ep.method, ep.path, err)
			}
			if resp.StatusCode != http.StatusUnauthorized {
				resp.Body.Close()
				t.Errorf("%s %s: expected 401, got %d", ep.method, ep.path, resp.StatusCode)
			} else {
				resp.Body.Close()
			}
		}
	})

	t.Run("non-admin gets 403", func(t *testing.T) {
		env.CleanDB(t)
		user := testutil.CreateTestUser(t, env, "user@example.com", "User")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, user.ID)

		for _, ep := range endpoints {
			resp, err := client.Request(ep.method, ep.path, ep.body)
			if err != nil {
				t.Fatalf("%s %s: request failed: %v", ep.method, ep.path, err)
			}
			if resp.StatusCode != http.StatusForbidden {
				resp.Body.Close()
				t.Errorf("%s %s: expected 403, got %d", ep.method, ep.path, resp.StatusCode)
			} else {
				resp.Body.Close()
			}
		}
	})
}

// ===================================================================
// GET /api/v1/admin/users
// ===================================================================

func TestAdminListUsersAPI(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("returns user list with stats", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.CreateTestUser(t, env, "user1@example.com", "User One")
		testutil.CreateTestUser(t, env, "user2@example.com", "User Two")

		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		resp, err := client.Get("/api/v1/admin/users")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}

		testutil.RequireStatus(t, resp, http.StatusOK)

		var result admin.AdminUserListResponse
		testutil.ParseJSON(t, resp, &result)

		if len(result.Users) != 3 {
			t.Fatalf("expected 3 users, got %d", len(result.Users))
		}

		// Verify fields present
		found := false
		for _, u := range result.Users {
			if u.Email == "user1@example.com" {
				found = true
				if u.Status != "active" {
					t.Errorf("expected active status, got %s", u.Status)
				}
				if u.Name == nil || *u.Name != "User One" {
					t.Errorf("expected name 'User One', got %v", u.Name)
				}
			}
		}
		if !found {
			t.Error("user1@example.com not found in response")
		}
	})
}

// ===================================================================
// POST /api/v1/admin/users/{id}/deactivate + activate
// ===================================================================

func TestAdminDeactivateActivateUserAPI(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("deactivate then activate", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		target := testutil.CreateTestUser(t, env, "target@example.com", "Target")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		// Deactivate (kyrr: confirm echoes the target email)
		resp, err := client.Post(fmt.Sprintf("/api/v1/admin/users/%d/deactivate", target.ID), map[string]string{"confirm": "target@example.com"})
		if err != nil {
			t.Fatalf("deactivate request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		var deactivateResult admin.StatusChangeResponse
		testutil.ParseJSON(t, resp, &deactivateResult)
		if deactivateResult.Status != "inactive" {
			t.Errorf("expected inactive, got %s", deactivateResult.Status)
		}

		// Verify in DB
		userStore := &dbuser.Store{DB: env.DB}
		dbTarget, err := userStore.GetUserByID(env.Ctx, target.ID)
		if err != nil {
			t.Fatalf("failed to get user: %v", err)
		}
		if dbTarget.Status != models.UserStatusInactive {
			t.Errorf("expected inactive in DB, got %s", dbTarget.Status)
		}

		// Activate
		resp, err = client.Post(fmt.Sprintf("/api/v1/admin/users/%d/activate", target.ID), map[string]string{})
		if err != nil {
			t.Fatalf("activate request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		var activateResult admin.StatusChangeResponse
		testutil.ParseJSON(t, resp, &activateResult)
		if activateResult.Status != "active" {
			t.Errorf("expected active, got %s", activateResult.Status)
		}
	})
}

// TestAdminLastAdminGuard verifies the last-effective-admin guard (g0bq):
// deactivate/delete/revoke that would orphan the system returns 409; with a
// second admin present the action is allowed.
func TestAdminLastAdminGuard(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")
	env := testutil.SetupTestEnvironment(t)

	t.Run("deactivate last (env super-)admin → 409", func(t *testing.T) {
		env.CleanDB(t)
		solo := testutil.CreateTestUser(t, env, "solo@example.com", "Solo Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "solo@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, solo.ID)
		resp, err := client.Post(fmt.Sprintf("/api/v1/admin/users/%d/deactivate", solo.ID), map[string]string{})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusConflict)
	})

	t.Run("delete last (env super-)admin → 409 (no mutation)", func(t *testing.T) {
		env.CleanDB(t)
		solo := testutil.CreateTestUser(t, env, "solo@example.com", "Solo Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "solo@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, solo.ID)
		resp, err := client.Delete(fmt.Sprintf("/api/v1/admin/users/%d", solo.ID))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusConflict)

		// Guard runs before the irreversible delete — the user must still exist.
		userStore := &dbuser.Store{DB: env.DB}
		if _, err := userStore.GetUserByID(env.Ctx, solo.ID); err != nil {
			t.Errorf("user must NOT be deleted when the guard blocks: %v", err)
		}
	})

	t.Run("revoke last column-admin → 409", func(t *testing.T) {
		env.CleanDB(t)
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "") // no env super-admins
		solo := testutil.CreateTestUser(t, env, "colsolo@example.com", "Col Solo")
		userStore := &dbuser.Store{DB: env.DB}
		if err := userStore.SetUserAdmin(env.Ctx, solo.ID, true); err != nil {
			t.Fatalf("SetUserAdmin: %v", err)
		}

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, solo.ID)
		resp, err := client.Post(fmt.Sprintf("/api/v1/admin/users/%d/revoke-admin", solo.ID), map[string]string{})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusConflict)
	})

	t.Run("deactivate one of two admins → allowed", func(t *testing.T) {
		env.CleanDB(t)
		admin1 := testutil.CreateTestUser(t, env, "admin1@example.com", "Admin One")
		admin2 := testutil.CreateTestUser(t, env, "admin2@example.com", "Admin Two")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin1@example.com,admin2@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, admin1.ID)
		resp, err := client.Post(fmt.Sprintf("/api/v1/admin/users/%d/deactivate", admin2.ID), map[string]string{"confirm": "admin2@example.com"})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)
	})
}

// ===================================================================
// POST /api/v1/admin/users — create user
// ===================================================================

func TestAdminCreateUserAPI(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("creates user with valid data", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		resp, err := client.Post("/api/v1/admin/users", map[string]string{
			"email":    "newuser@example.com",
			"password": "securepassword123",
		})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		var result admin.CreateUserResponse
		testutil.ParseJSON(t, resp, &result)
		if result.Email != "newuser@example.com" {
			t.Errorf("expected email newuser@example.com, got %s", result.Email)
		}
		if result.ID == 0 {
			t.Error("expected non-zero user ID")
		}
	})

	t.Run("rejects short password", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		resp, err := client.Post("/api/v1/admin/users", map[string]string{
			"email":    "newuser@example.com",
			"password": "short",
		})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("rejects 73-byte password with 400 and creates no user", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		resp, err := client.Post("/api/v1/admin/users", map[string]string{
			"email":    "newuser@example.com",
			"password": strings.Repeat("a", 73),
		})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)

		var body map[string]string
		testutil.ParseJSON(t, resp, &body)
		if want := "Password must be at most 72 bytes"; body["error"] != want {
			t.Errorf("expected error %q, got %q", want, body["error"])
		}

		if _, err := (&dbauth.Store{DB: env.DB}).GetUserByEmail(t.Context(), "newuser@example.com"); !errors.Is(err, db.ErrUserNotFound) {
			t.Errorf("expected no user row for rejected password, got err=%v", err)
		}
	})

	t.Run("accepts 72-byte multibyte password", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		resp, err := client.Post("/api/v1/admin/users", map[string]string{
			"email":    "newuser@example.com",
			"password": strings.Repeat("🔥", 18), // 18 runes, 72 bytes
		})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)
	})

	t.Run("rejects invalid email", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		resp, err := client.Post("/api/v1/admin/users", map[string]string{
			"email":    "not-an-email",
			"password": "securepassword123",
		})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("rejects duplicate email", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.CreateTestUser(t, env, "existing@example.com", "Existing")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		resp, err := client.Post("/api/v1/admin/users", map[string]string{
			"email":    "existing@example.com",
			"password": "securepassword123",
		})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusConflict)
	})
}

// ===================================================================
// DELETE /api/v1/admin/users/{id}
// ===================================================================

func TestAdminDeleteUserAPI(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("deletes user DB and S3 data, preserves other users", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		target := testutil.CreateTestUser(t, env, "target@example.com", "Target")
		bystander := testutil.CreateTestUser(t, env, "bystander@example.com", "Bystander")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		// Create sessions with S3 data for target user
		targetSession1 := testutil.CreateTestSessionFull(t, env, target.ID, "target-ext-1", testutil.TestSessionFullOpts{})
		_ = testutil.CreateTestSessionFull(t, env, target.ID, "target-ext-2", testutil.TestSessionFullOpts{})

		// Upload S3 chunks for target
		transcript := testutil.MinimalTranscript()
		testutil.UploadTestChunk(t, env, target.ID, models.ProviderClaudeCode, "target-ext-1", "transcript.jsonl", 1, 3, transcript)
		testutil.UploadTestChunk(t, env, target.ID, models.ProviderClaudeCode, "target-ext-2", "transcript.jsonl", 1, 3, transcript)

		// Create session with S3 data for bystander (must survive)
		_ = testutil.CreateTestSessionFull(t, env, bystander.ID, "bystander-ext-1", testutil.TestSessionFullOpts{})
		testutil.UploadTestChunk(t, env, bystander.ID, models.ProviderClaudeCode, "bystander-ext-1", "transcript.jsonl", 1, 3, transcript)

		// Verify S3 data exists before deletion
		targetS3Key := fmt.Sprintf("%d/claude-code/target-ext-1/chunks/transcript.jsonl/chunk_00000001_00000003.jsonl", target.ID)
		bystanderS3Key := fmt.Sprintf("%d/claude-code/bystander-ext-1/chunks/transcript.jsonl/chunk_00000001_00000003.jsonl", bystander.ID)
		testutil.VerifyFileInS3(t, env, targetS3Key)
		testutil.VerifyFileInS3(t, env, bystanderS3Key)

		// Delete target user
		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		resp, err := client.Delete(fmt.Sprintf("/api/v1/admin/users/%d?confirm=%s", target.ID, url.QueryEscape("target@example.com")))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("expected 204, got %d", resp.StatusCode)
		}

		// Verify target user gone from DB
		userStore := &dbuser.Store{DB: env.DB}
		_, err = userStore.GetUserByID(env.Ctx, target.ID)
		if err == nil {
			t.Error("expected target user to be deleted from DB")
		}

		// Verify target sessions gone from DB (CASCADE)
		ids, err := userStore.GetUserSessionIDs(env.Ctx, target.ID)
		if err != nil {
			t.Fatalf("GetUserSessionIDs failed: %v", err)
		}
		if len(ids) != 0 {
			t.Errorf("expected 0 sessions for deleted user, got %d", len(ids))
		}

		// Verify target S3 data is deleted
		_, err = env.Storage.Download(env.Ctx, targetS3Key)
		if err == nil {
			t.Error("expected target S3 data to be deleted")
		}

		// Verify bystander is untouched — DB and S3
		bystanderUser, err := userStore.GetUserByID(env.Ctx, bystander.ID)
		if err != nil {
			t.Fatalf("bystander user should still exist: %v", err)
		}
		if bystanderUser.Email != "bystander@example.com" {
			t.Errorf("expected bystander email, got %s", bystanderUser.Email)
		}

		bystanderData := testutil.VerifyFileInS3(t, env, bystanderS3Key)
		if len(bystanderData) == 0 {
			t.Error("expected bystander S3 data to still exist")
		}

		// Verify bystander session still in DB
		_ = targetSession1 // used above for S3 key construction
		bystanderIDs, err := userStore.GetUserSessionIDs(env.Ctx, bystander.ID)
		if err != nil {
			t.Fatalf("bystander GetUserSessionIDs failed: %v", err)
		}
		if len(bystanderIDs) != 1 {
			t.Errorf("expected 1 session for bystander, got %d", len(bystanderIDs))
		}
	})

	t.Run("returns 404 for non-existent user", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		resp, err := client.Delete("/api/v1/admin/users/99999")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("expected 404, got %d", resp.StatusCode)
		}
	})
}

// ===================================================================
// kyrr: typed-confirmation echo on destructive admin endpoints
// ===================================================================

// TestAdminDeactivateUserAPI_Confirmation verifies POST /admin/users/{id}/deactivate
// requires a `confirm` body field echoing the target's email; mismatch/blank → 400
// with no mutation, correct (case/space-tolerant) → 200 + inactive.
func TestAdminDeactivateUserAPI_Confirmation(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")
	env := testutil.SetupTestEnvironment(t)

	// statusOf returns the target's current DB status.
	statusOf := func(t *testing.T, id int64) models.UserStatus {
		t.Helper()
		u, err := (&dbuser.Store{DB: env.DB}).GetUserByID(env.Ctx, id)
		if err != nil {
			t.Fatalf("GetUserByID: %v", err)
		}
		return u.Status
	}

	setup := func(t *testing.T) (*testutil.TestClient, int64) {
		t.Helper()
		env.CleanDB(t)
		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		target := testutil.CreateTestUser(t, env, "target@example.com", "Target")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")
		ts := setupTestServer(t, env)
		return adminClient(t, env, ts, adminUser.ID), target.ID
	}

	t.Run("missing confirm → 400, still active", func(t *testing.T) {
		client, id := setup(t)
		resp, err := client.Post(fmt.Sprintf("/api/v1/admin/users/%d/deactivate", id), map[string]string{})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		if s := statusOf(t, id); s != models.UserStatusActive {
			t.Errorf("status after rejected deactivate = %s, want active", s)
		}
	})

	t.Run("wrong confirm → 400, still active", func(t *testing.T) {
		client, id := setup(t)
		resp, err := client.Post(fmt.Sprintf("/api/v1/admin/users/%d/deactivate", id), map[string]string{"confirm": "wrong@example.com"})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		if s := statusOf(t, id); s != models.UserStatusActive {
			t.Errorf("status after wrong confirm = %s, want active", s)
		}
	})

	t.Run("correct confirm (case/space-tolerant) → 200, inactive", func(t *testing.T) {
		client, id := setup(t)
		resp, err := client.Post(fmt.Sprintf("/api/v1/admin/users/%d/deactivate", id), map[string]string{"confirm": "  Target@Example.COM  "})
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)
		if s := statusOf(t, id); s != models.UserStatusInactive {
			t.Errorf("status after confirmed deactivate = %s, want inactive", s)
		}
	})
}

// TestAdminDeleteUserAPI_Confirmation verifies DELETE /admin/users/{id} requires a
// `?confirm=` query param echoing the target's email; mismatch/absent → 400 with the
// user still present, correct → 204 and the user gone.
func TestAdminDeleteUserAPI_Confirmation(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")
	env := testutil.SetupTestEnvironment(t)

	exists := func(t *testing.T, id int64) bool {
		t.Helper()
		_, err := (&dbuser.Store{DB: env.DB}).GetUserByID(env.Ctx, id)
		return err == nil
	}

	setup := func(t *testing.T) (*testutil.TestClient, int64) {
		t.Helper()
		env.CleanDB(t)
		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		target := testutil.CreateTestUser(t, env, "target@example.com", "Target")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")
		ts := setupTestServer(t, env)
		return adminClient(t, env, ts, adminUser.ID), target.ID
	}

	t.Run("absent confirm → 400, user still exists", func(t *testing.T) {
		client, id := setup(t)
		resp, err := client.Delete(fmt.Sprintf("/api/v1/admin/users/%d", id))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		if !exists(t, id) {
			t.Error("user must NOT be deleted when confirm is absent")
		}
	})

	t.Run("wrong confirm → 400, user still exists", func(t *testing.T) {
		client, id := setup(t)
		resp, err := client.Delete(fmt.Sprintf("/api/v1/admin/users/%d?confirm=%s", id, url.QueryEscape("wrong@example.com")))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		if !exists(t, id) {
			t.Error("user must NOT be deleted when confirm is wrong")
		}
	})

	t.Run("correct confirm → 204, user gone", func(t *testing.T) {
		client, id := setup(t)
		resp, err := client.Delete(fmt.Sprintf("/api/v1/admin/users/%d?confirm=%s", id, url.QueryEscape("target@example.com")))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("expected 204, got %d", resp.StatusCode)
		}
		if exists(t, id) {
			t.Error("user should be deleted after confirmed delete")
		}
	})
}

// ===================================================================
// GET + POST /api/v1/admin/system-shares
// ===================================================================

func TestAdminSystemSharesAPI(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("create and list system shares", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		// Create a session to share
		sessionID := testutil.CreateTestSessionFull(t, env, adminUser.ID, "ext-1", testutil.TestSessionFullOpts{})

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		// Create system share
		resp, err := client.Post("/api/v1/admin/system-shares", map[string]string{
			"session_id": sessionID,
		})
		if err != nil {
			t.Fatalf("create request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		var createResult admin.CreateSystemShareResponse
		testutil.ParseJSON(t, resp, &createResult)
		if createResult.ShareURL == "" {
			t.Error("expected non-empty share URL")
		}
		if createResult.ShareID == 0 {
			t.Error("expected non-zero share ID")
		}

		// List system shares
		resp, err = client.Get("/api/v1/admin/system-shares")
		if err != nil {
			t.Fatalf("list request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		var listResult admin.SystemSharesResponse
		testutil.ParseJSON(t, resp, &listResult)
		if len(listResult.Shares) != 1 {
			t.Fatalf("expected 1 share, got %d", len(listResult.Shares))
		}
		if listResult.Shares[0].SessionID != sessionID {
			t.Errorf("expected session ID %s, got %s", sessionID, listResult.Shares[0].SessionID)
		}
	})

	t.Run("returns 404 for non-existent session", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		resp, err := client.Post("/api/v1/admin/system-shares", map[string]string{
			"session_id": "00000000-0000-0000-0000-000000000000",
		})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusNotFound)
	})

	// CF-370: admin must be able to triage Codex vs Claude shares from the list.
	t.Run("list includes canonical provider per row", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		claudeSessionID := testutil.CreateTestSessionWithProvider(t, env, adminUser.ID, "ext-claude", "claude-code")
		codexSessionID := testutil.CreateTestSessionWithProvider(t, env, adminUser.ID, "ext-codex", "codex")
		legacySessionID := testutil.CreateTestSessionLegacyClaudeCode(t, env, adminUser.ID, "ext-legacy")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		for _, sid := range []string{claudeSessionID, codexSessionID, legacySessionID} {
			resp, err := client.Post("/api/v1/admin/system-shares", map[string]string{
				"session_id": sid,
			})
			if err != nil {
				t.Fatalf("create request failed for %s: %v", sid, err)
			}
			testutil.RequireStatus(t, resp, http.StatusOK)
		}

		resp, err := client.Get("/api/v1/admin/system-shares")
		if err != nil {
			t.Fatalf("list request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		var listResult admin.SystemSharesResponse
		testutil.ParseJSON(t, resp, &listResult)
		if len(listResult.Shares) != 3 {
			t.Fatalf("expected 3 shares, got %d", len(listResult.Shares))
		}

		wantProvider := map[string]string{
			claudeSessionID: "claude-code",
			codexSessionID:  "codex",
			legacySessionID: "claude-code", // legacy "Claude Code" normalizes
		}
		for _, share := range listResult.Shares {
			want, ok := wantProvider[share.SessionID]
			if !ok {
				t.Errorf("unexpected share for session %s", share.SessionID)
				continue
			}
			if share.Provider != want {
				t.Errorf("session %s: response.provider = %q, want %q", share.SessionID, share.Provider, want)
			}
		}
	})

	// CF-370: audit trail must carry the provider so historic actions remain
	// interpretable even if the underlying session row is later deleted.
	t.Run("create records provider in audit log", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		codexSessionID := testutil.CreateTestSessionWithProvider(t, env, adminUser.ID, "ext-codex-audit", "codex")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		auditLines := captureAuditLog(t, func() {
			resp, err := client.Post("/api/v1/admin/system-shares", map[string]string{
				"session_id": codexSessionID,
			})
			if err != nil {
				t.Fatalf("create request failed: %v", err)
			}
			testutil.RequireStatus(t, resp, http.StatusOK)
		})

		entry := findAuditEntry(t, auditLines, string(admin.ActionSystemShareCreate))
		if entry["provider"] != "codex" {
			t.Errorf("audit log: provider = %v, want %q (entry=%v)", entry["provider"], "codex", entry)
		}
	})
}

// captureAuditLog redirects the logger output through a pipe so tests can read
// emitted JSON log lines while f runs. The original handler is restored on
// cleanup. LOG_FORMAT=json is already set by the enclosing TestAdminSystemSharesAPI.
func captureAuditLog(t *testing.T, f func()) []map[string]any {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	t.Cleanup(logger.SetOutputForTest(w))

	f()

	if err := w.Close(); err != nil {
		t.Fatalf("close pipe: %v", err)
	}
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("read pipe: %v", err)
	}

	out := strings.TrimSpace(buf.String())
	if out == "" {
		return nil
	}
	lines := strings.Split(out, "\n")
	parsed := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var decoded map[string]any
		if err := json.Unmarshal([]byte(line), &decoded); err != nil {
			continue // skip non-JSON lines (e.g. test harness output)
		}
		parsed = append(parsed, decoded)
	}
	return parsed
}

// findAuditEntry locates the first ADMIN_AUDIT log entry whose "action" field
// matches the wanted action. Fails the test if no such entry is found.
func findAuditEntry(t *testing.T, lines []map[string]any, action string) map[string]any {
	t.Helper()
	for _, line := range lines {
		if line["msg"] == "ADMIN_AUDIT" && line["action"] == action {
			return line
		}
	}
	t.Fatalf("no ADMIN_AUDIT log entry found for action %q in %d captured lines", action, len(lines))
	return nil
}

// ===================================================================
// GET /api/v1/auth/config — password_auth_enabled
// ===================================================================

func TestAuthConfig_PasswordAuthEnabled(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)

	ts := setupTestServer(t, env)
	client := testutil.NewTestClient(t, ts)

	resp, err := client.Get("/api/v1/auth/config")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	testutil.RequireStatus(t, resp, http.StatusOK)

	var body struct {
		Features struct {
			PasswordAuthEnabled bool `json:"password_auth_enabled"`
		} `json:"features"`
	}
	testutil.ParseJSON(t, resp, &body)
	if !body.Features.PasswordAuthEnabled {
		t.Error("expected password_auth_enabled=true")
	}
}

// ===================================================================
// Smart Recap Prompt Settings API
// ===================================================================

func TestAdminSmartRecapPrompt_GetDefault(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("GET returns default when no custom prompt set", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		resp, err := client.Get("/api/v1/admin/settings/smart-recap-prompt")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		var body admin.SmartRecapPromptResponse
		testutil.ParseJSON(t, resp, &body)

		if body.IsCustom {
			t.Error("expected is_custom=false when no custom prompt set")
		}
		if body.Instructions == "" {
			t.Error("expected non-empty default instructions")
		}
		if body.UpdatedAt != nil {
			t.Errorf("expected updated_at to be nil for default, got %v", body.UpdatedAt)
		}
		if body.InputFormat == "" {
			t.Error("expected non-empty input_format")
		}
		if body.OutputSchema == "" {
			t.Error("expected non-empty output_schema")
		}
		if body.Example == "" {
			t.Error("expected non-empty example")
		}
	})
}

func TestAdminSmartRecapPrompt_PutThenGet(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("PUT saves custom prompt, GET returns it with is_custom=true", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		// PUT custom instructions
		putResp, err := client.Request("PUT", "/api/v1/admin/settings/smart-recap-prompt", map[string]string{
			"instructions": "Custom analysis instructions for testing.",
		})
		if err != nil {
			t.Fatalf("PUT request failed: %v", err)
		}
		testutil.RequireStatus(t, putResp, http.StatusOK)

		var putBody admin.SetSmartRecapPromptResponse
		testutil.ParseJSON(t, putResp, &putBody)

		if !putBody.IsCustom {
			t.Error("expected is_custom=true in PUT response")
		}
		if putBody.Instructions != "Custom analysis instructions for testing." {
			t.Errorf("unexpected instructions in PUT response: %q", putBody.Instructions)
		}
		if putBody.UpdatedAt == "" {
			t.Error("expected non-empty updated_at in PUT response")
		}

		// GET should return the custom prompt
		getResp, err := client.Get("/api/v1/admin/settings/smart-recap-prompt")
		if err != nil {
			t.Fatalf("GET request failed: %v", err)
		}
		testutil.RequireStatus(t, getResp, http.StatusOK)

		var getBody admin.SmartRecapPromptResponse
		testutil.ParseJSON(t, getResp, &getBody)

		if !getBody.IsCustom {
			t.Error("expected is_custom=true in GET response after PUT")
		}
		if getBody.Instructions != "Custom analysis instructions for testing." {
			t.Errorf("unexpected instructions in GET response: %q", getBody.Instructions)
		}
		if getBody.UpdatedAt == nil {
			t.Error("expected non-nil updated_at in GET response after PUT")
		}
	})
}

func TestAdminSmartRecapPrompt_PutEmptyString(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("PUT with empty string saves as custom with is_custom=true", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		// PUT empty instructions
		putResp, err := client.Request("PUT", "/api/v1/admin/settings/smart-recap-prompt", map[string]string{
			"instructions": "",
		})
		if err != nil {
			t.Fatalf("PUT request failed: %v", err)
		}
		testutil.RequireStatus(t, putResp, http.StatusOK)

		var putBody admin.SetSmartRecapPromptResponse
		testutil.ParseJSON(t, putResp, &putBody)
		if !putBody.IsCustom {
			t.Error("expected is_custom=true for empty string")
		}
		if putBody.Instructions != "" {
			t.Errorf("expected empty instructions, got %q", putBody.Instructions)
		}

		// GET confirms it
		getResp, err := client.Get("/api/v1/admin/settings/smart-recap-prompt")
		if err != nil {
			t.Fatalf("GET request failed: %v", err)
		}
		testutil.RequireStatus(t, getResp, http.StatusOK)

		var getBody admin.SmartRecapPromptResponse
		testutil.ParseJSON(t, getResp, &getBody)
		if !getBody.IsCustom {
			t.Error("expected is_custom=true in GET after PUT empty string")
		}
		if getBody.Instructions != "" {
			t.Errorf("expected empty instructions in GET, got %q", getBody.Instructions)
		}
	})
}

func TestAdminSmartRecapPrompt_DeleteResets(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("DELETE resets to default, GET returns is_custom=false", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		// First PUT a custom prompt
		putResp, err := client.Request("PUT", "/api/v1/admin/settings/smart-recap-prompt", map[string]string{
			"instructions": "Custom prompt to be deleted.",
		})
		if err != nil {
			t.Fatalf("PUT request failed: %v", err)
		}
		testutil.RequireStatus(t, putResp, http.StatusOK)
		putResp.Body.Close()

		// DELETE to reset
		delResp, err := client.Delete("/api/v1/admin/settings/smart-recap-prompt")
		if err != nil {
			t.Fatalf("DELETE request failed: %v", err)
		}
		testutil.RequireStatus(t, delResp, http.StatusOK)

		var delBody admin.DeleteSmartRecapPromptResponse
		testutil.ParseJSON(t, delResp, &delBody)
		if delBody.IsCustom {
			t.Error("expected is_custom=false in DELETE response")
		}
		if delBody.Instructions == "" {
			t.Error("expected non-empty default instructions in DELETE response")
		}

		// GET should return default
		getResp, err := client.Get("/api/v1/admin/settings/smart-recap-prompt")
		if err != nil {
			t.Fatalf("GET request failed: %v", err)
		}
		testutil.RequireStatus(t, getResp, http.StatusOK)

		var getBody admin.SmartRecapPromptResponse
		testutil.ParseJSON(t, getResp, &getBody)
		if getBody.IsCustom {
			t.Error("expected is_custom=false after DELETE")
		}
		if getBody.UpdatedAt != nil {
			t.Error("expected nil updated_at after DELETE")
		}
	})
}

func TestAdminSmartRecapPrompt_GetDefaultEndpoint(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("GET /default always returns hardcoded default regardless of state", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		// Set a custom prompt first
		putResp, err := client.Request("PUT", "/api/v1/admin/settings/smart-recap-prompt", map[string]string{
			"instructions": "Custom prompt that should not affect /default.",
		})
		if err != nil {
			t.Fatalf("PUT request failed: %v", err)
		}
		testutil.RequireStatus(t, putResp, http.StatusOK)
		putResp.Body.Close()

		// GET /default should still return the hardcoded default
		resp, err := client.Get("/api/v1/admin/settings/smart-recap-prompt/default")
		if err != nil {
			t.Fatalf("GET /default request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		var body map[string]string
		testutil.ParseJSON(t, resp, &body)

		instructions, ok := body["instructions"]
		if !ok {
			t.Fatal("expected 'instructions' field in response")
		}
		if instructions == "" {
			t.Error("expected non-empty default instructions")
		}
		// Should NOT be the custom prompt
		if instructions == "Custom prompt that should not affect /default." {
			t.Error("GET /default should return hardcoded default, not custom prompt")
		}
	})
}

func TestAdminSmartRecapPrompt_PutValidation(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("rejects null bytes", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		resp, err := client.Request("PUT", "/api/v1/admin/settings/smart-recap-prompt", map[string]string{
			"instructions": "contains\x00null",
		})
		if err != nil {
			t.Fatalf("PUT request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		resp.Body.Close()
	})

	t.Run("rejects content exceeding 50000 chars", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		// Create a string that exceeds 50000 chars
		longString := strings.Repeat("a", 50001)

		resp, err := client.Request("PUT", "/api/v1/admin/settings/smart-recap-prompt", map[string]string{
			"instructions": longString,
		})
		if err != nil {
			t.Fatalf("PUT request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
		resp.Body.Close()
	})
}

func TestAdminSmartRecapPrompt_RegenerateCount(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("returns count of smart recap cards", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		// With empty DB, count should be 0
		resp, err := client.Get("/api/v1/admin/settings/smart-recap-prompt/regenerate-count")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		var body map[string]int
		testutil.ParseJSON(t, resp, &body)

		count, ok := body["count"]
		if !ok {
			t.Fatal("expected 'count' field in response")
		}
		if count != 0 {
			t.Errorf("expected count=0 with empty DB, got %d", count)
		}
	})
}

func TestAdminSmartRecapPrompt_RegenerateAll(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	os.Setenv("LOG_FORMAT", "json")

	env := testutil.SetupTestEnvironment(t)

	t.Run("writes regen timestamp and returns count", func(t *testing.T) {
		env.CleanDB(t)

		adminUser := testutil.CreateTestUser(t, env, "admin@example.com", "Admin")
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "admin@example.com")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, adminUser.ID)

		// Trigger regeneration
		resp, err := client.Post("/api/v1/admin/settings/smart-recap-prompt/regenerate-all", map[string]string{})
		if err != nil {
			t.Fatalf("POST request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		var body map[string]int
		testutil.ParseJSON(t, resp, &body)

		_, ok := body["sessions_queued"]
		if !ok {
			t.Fatal("expected 'sessions_queued' field in response")
		}

		// Verify the regen timestamp was written to admin_settings
		var value string
		err = env.DB.Conn().QueryRow(
			"SELECT value FROM admin_settings WHERE key = 'smart_recap_regen_requested_at'",
		).Scan(&value)
		if err != nil {
			t.Fatalf("expected regen timestamp in admin_settings, got error: %v", err)
		}
		if value == "" {
			t.Error("expected non-empty regen timestamp value")
		}
	})
}

// Suppress unused import warning
var _ = json.Marshal

// ===================================================================
// 5k4v: union authz — SUPER_ADMIN_EMAILS (env) OR users.is_admin (column)
// ===================================================================

// setAdminColumn flips the users.is_admin column directly (bypassing the
// grant endpoint) so union tests don't depend on it.
func setAdminColumn(t *testing.T, env *testutil.TestEnvironment, userID int64) {
	t.Helper()
	if _, err := env.DB.Exec(env.Ctx, `UPDATE users SET is_admin = true WHERE id = $1`, userID); err != nil {
		t.Fatalf("set is_admin column: %v", err)
	}
}

func TestAdminUnion_ColumnAdminGetsAccess(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)

	t.Run("column admin (not in SUPER_ADMIN_EMAILS) reaches admin route", func(t *testing.T) {
		env.CleanDB(t)
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "someone-else@example.com")
		user := testutil.CreateTestUser(t, env, "columnadmin@example.com", "Column Admin")
		setAdminColumn(t, env, user.ID)

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, user.ID)

		resp, err := client.Get("/api/v1/admin/users")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)
	})

	t.Run("column admin sees /me is_admin true", func(t *testing.T) {
		env.CleanDB(t)
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "someone-else@example.com")
		user := testutil.CreateTestUser(t, env, "columnadmin@example.com", "Column Admin")
		setAdminColumn(t, env, user.ID)

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, user.ID)

		resp, err := client.Get("/api/v1/me")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)
		var body map[string]any
		testutil.ParseJSON(t, resp, &body)
		if body["is_admin"] != true {
			t.Errorf("expected is_admin=true for column admin, got %v", body["is_admin"])
		}
	})

	t.Run("plain user (neither env nor column) is 403", func(t *testing.T) {
		env.CleanDB(t)
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "someone-else@example.com")
		user := testutil.CreateTestUser(t, env, "plain@example.com", "Plain")

		ts := setupTestServer(t, env)
		client := adminClient(t, env, ts, user.ID)

		resp, err := client.Get("/api/v1/admin/users")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusForbidden)
	})
}

// ===================================================================
// 5k4v: grant/revoke admin endpoints + admin-list flags
// ===================================================================

func setReadOnly(t *testing.T, env *testutil.TestEnvironment, userID int64) {
	t.Helper()
	if _, err := env.DB.Exec(env.Ctx, `UPDATE users SET read_only = true WHERE id = $1`, userID); err != nil {
		t.Fatalf("set read_only: %v", err)
	}
}

func TestAdminGrantRevoke(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	emptyBody := map[string]string{}

	t.Run("grant gives column-admin access; revoke removes it", func(t *testing.T) {
		env.CleanDB(t)
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "super@example.com")
		super := testutil.CreateTestUser(t, env, "super@example.com", "Super")
		target := testutil.CreateTestUser(t, env, "target@example.com", "Target")

		ts := setupTestServer(t, env)
		superClient := adminClient(t, env, ts, super.ID)
		targetClient := adminClient(t, env, ts, target.ID)

		// target starts with no admin access
		resp, _ := targetClient.Get("/api/v1/admin/users")
		testutil.RequireStatus(t, resp, http.StatusForbidden)

		// super grants admin to target
		resp, err := superClient.Post(fmt.Sprintf("/api/v1/admin/users/%d/grant-admin", target.ID), emptyBody)
		if err != nil {
			t.Fatalf("grant: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		// target now reaches the admin route (middleware reads the column live)
		resp, _ = targetClient.Get("/api/v1/admin/users")
		testutil.RequireStatus(t, resp, http.StatusOK)

		// super revokes
		resp, err = superClient.Post(fmt.Sprintf("/api/v1/admin/users/%d/revoke-admin", target.ID), emptyBody)
		if err != nil {
			t.Fatalf("revoke: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusOK)

		// target is 403 again
		resp, _ = targetClient.Get("/api/v1/admin/users")
		testutil.RequireStatus(t, resp, http.StatusForbidden)
	})

	t.Run("grant on read-only user is rejected", func(t *testing.T) {
		env.CleanDB(t)
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "super@example.com")
		super := testutil.CreateTestUser(t, env, "super@example.com", "Super")
		demo := testutil.CreateTestUser(t, env, "demo@example.com", "Demo")
		setReadOnly(t, env, demo.ID)

		ts := setupTestServer(t, env)
		superClient := adminClient(t, env, ts, super.ID)

		resp, err := superClient.Post(fmt.Sprintf("/api/v1/admin/users/%d/grant-admin", demo.ID), emptyBody)
		if err != nil {
			t.Fatalf("grant: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusBadRequest)
	})

	t.Run("non-admin caller cannot grant", func(t *testing.T) {
		env.CleanDB(t)
		testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "super@example.com")
		plain := testutil.CreateTestUser(t, env, "plain@example.com", "Plain")
		victim := testutil.CreateTestUser(t, env, "victim@example.com", "Victim")

		ts := setupTestServer(t, env)
		plainClient := adminClient(t, env, ts, plain.ID)

		resp, err := plainClient.Post(fmt.Sprintf("/api/v1/admin/users/%d/grant-admin", victim.ID), emptyBody)
		if err != nil {
			t.Fatalf("grant: %v", err)
		}
		testutil.RequireStatus(t, resp, http.StatusForbidden)
	})

	// Auditing is log-based (a structured `ADMIN_AUDIT` line with
	// action=user.grant_admin / user.revoke_admin), not a DB table — the
	// handlers call AuditLogFromRequest, same as activate/deactivate.
}

func TestAdminList_AdminFlags(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	env := testutil.SetupTestEnvironment(t)
	env.CleanDB(t)
	testutil.SetEnvForTest(t, "SUPER_ADMIN_EMAILS", "super@example.com")

	super := testutil.CreateTestUser(t, env, "super@example.com", "Super") // env super-admin
	colAdmin := testutil.CreateTestUser(t, env, "col@example.com", "Col")  // column admin
	setAdminColumn(t, env, colAdmin.ID)
	_ = testutil.CreateTestUser(t, env, "plain@example.com", "Plain") // neither

	ts := setupTestServer(t, env)
	client := adminClient(t, env, ts, super.ID)

	resp, err := client.Get("/api/v1/admin/users")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	testutil.RequireStatus(t, resp, http.StatusOK)

	var body struct {
		Users []struct {
			Email        string `json:"email"`
			IsAdmin      bool   `json:"is_admin"`
			IsSuperAdmin bool   `json:"is_super_admin"`
		} `json:"users"`
	}
	testutil.ParseJSON(t, resp, &body)

	byEmail := map[string]struct{ IsAdmin, IsSuperAdmin bool }{}
	for _, u := range body.Users {
		byEmail[u.Email] = struct{ IsAdmin, IsSuperAdmin bool }{u.IsAdmin, u.IsSuperAdmin}
	}
	if got := byEmail["super@example.com"]; got.IsAdmin || !got.IsSuperAdmin {
		t.Errorf("super: is_admin=%v is_super_admin=%v, want false/true", got.IsAdmin, got.IsSuperAdmin)
	}
	if got := byEmail["col@example.com"]; !got.IsAdmin || got.IsSuperAdmin {
		t.Errorf("column admin: is_admin=%v is_super_admin=%v, want true/false", got.IsAdmin, got.IsSuperAdmin)
	}
	if got := byEmail["plain@example.com"]; got.IsAdmin || got.IsSuperAdmin {
		t.Errorf("plain: is_admin=%v is_super_admin=%v, want false/false", got.IsAdmin, got.IsSuperAdmin)
	}
}
