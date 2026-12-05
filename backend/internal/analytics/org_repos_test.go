package analytics_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/testutil"
)

func TestListOrgRepos(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	env := testutil.SetupTestEnvironment(t)
	store := analytics.NewStore(env.DB.Conn())
	ctx := context.Background()
	now := time.Now().UTC()
	start, end := now.Add(-7*24*time.Hour).Unix(), now.Add(24*time.Hour).Unix()

	t.Run("sorted distinct repos across active users, collapsing forks", func(t *testing.T) {
		env.CleanDB(t)
		alice := testutil.CreateTestUser(t, env, "alice@repos.test", "Alice")
		bob := testutil.CreateTestUser(t, env, "bob@repos.test", "Bob")
		testutil.CreateTestSessionWithGitInfo(t, env, alice.ID, "a1", "https://github.com/acme/zeta.git")
		testutil.CreateTestSessionWithGitInfo(t, env, bob.ID, "b1", "git@github.com:acme/zeta.git")
		testutil.CreateTestSessionWithGitInfo(t, env, bob.ID, "b2", "https://github.com/acme/alpha.git")
		fork := testutil.CreateTestSessionWithGitInfo(t, env, bob.ID, "b3", "https://github.com/bob/alpha.git")
		testutil.SetSessionUpstream(t, env, fork, "https://github.com/bob/alpha.git", "https://github.com/acme/alpha.git")
		testutil.CreateTestSession(t, env, alice.ID, "a-norepo")

		got, err := store.ListOrgRepos(ctx, start, end)
		if err != nil {
			t.Fatalf("ListOrgRepos: %v", err)
		}
		if want := []string{"acme/alpha", "acme/zeta"}; !slices.Equal(got, want) {
			t.Errorf("ListOrgRepos = %v, want %v", got, want)
		}
	})

	t.Run("excludes inactive users and sessions outside the range", func(t *testing.T) {
		env.CleanDB(t)
		active := testutil.CreateTestUser(t, env, "active@repos.test", "Active")
		gone := testutil.CreateTestUser(t, env, "gone@repos.test", "Gone")
		testutil.CreateTestSessionWithGitInfo(t, env, active.ID, "in", "https://github.com/acme/kept.git")
		old := testutil.CreateTestSessionWithGitInfo(t, env, active.ID, "old", "https://github.com/acme/old.git")
		testutil.CreateTestSessionWithGitInfo(t, env, gone.ID, "g", "https://github.com/acme/inactive.git")
		if _, err := env.DB.Exec(env.Ctx, `UPDATE sessions SET first_seen = NOW() - INTERVAL '30 days' WHERE id = $1`, old); err != nil {
			t.Fatalf("backdate session: %v", err)
		}
		if _, err := env.DB.Exec(env.Ctx, `UPDATE users SET status = 'inactive' WHERE id = $1`, gone.ID); err != nil {
			t.Fatalf("deactivate user: %v", err)
		}

		got, err := store.ListOrgRepos(ctx, start, end)
		if err != nil {
			t.Fatalf("ListOrgRepos: %v", err)
		}
		if want := []string{"acme/kept"}; !slices.Equal(got, want) {
			t.Errorf("ListOrgRepos = %v, want %v", got, want)
		}
	})

	t.Run("empty range returns a non-nil empty slice", func(t *testing.T) {
		env.CleanDB(t)
		got, err := store.ListOrgRepos(ctx, start, end)
		if err != nil {
			t.Fatalf("ListOrgRepos: %v", err)
		}
		if got == nil || len(got) != 0 {
			t.Errorf("ListOrgRepos = %#v, want []string{}", got)
		}
	})
}
