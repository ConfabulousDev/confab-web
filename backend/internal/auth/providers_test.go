package auth

import (
	"slices"
	"testing"
)

func providerNames(ps []OAuthProvider) []string {
	names := make([]string, len(ps))
	for i, p := range ps {
		names[i] = p.Name
	}
	return names
}

func TestEnabledOAuthProviders_NoneEnabled(t *testing.T) {
	if got := EnabledOAuthProviders(&OAuthConfig{PasswordEnabled: true}); len(got) != 0 {
		t.Errorf("EnabledOAuthProviders = %v, want none (password is not an OAuth provider)", providerNames(got))
	}
}

func TestEnabledOAuthProviders_AllEnabledInFixedOrder(t *testing.T) {
	got := EnabledOAuthProviders(&OAuthConfig{GitHubEnabled: true, GoogleEnabled: true, OIDCEnabled: true})

	if names := providerNames(got); !slices.Equal(names, []string{"github", "google", "oidc"}) {
		t.Fatalf("names = %v, want [github google oidc]", names)
	}
	wantDisplay := []string{"GitHub", "Google", "SSO"}
	for i, p := range got {
		if p.DisplayName != wantDisplay[i] {
			t.Errorf("%s DisplayName = %q, want %q", p.Name, p.DisplayName, wantDisplay[i])
		}
		if want := "/auth/" + p.Name + "/login"; p.LoginPath != want {
			t.Errorf("%s LoginPath = %q, want %q", p.Name, p.LoginPath, want)
		}
		if want := "/auth/" + p.Name + "/callback"; p.CallbackPath != want {
			t.Errorf("%s CallbackPath = %q, want %q", p.Name, p.CallbackPath, want)
		}
		if p.Login == nil || p.Callback == nil {
			t.Errorf("%s: Login and Callback handlers must be set", p.Name)
		}
	}
}

func TestEnabledOAuthProviders_OnlyEnabledOnesListed(t *testing.T) {
	cases := []struct {
		name string
		cfg  *OAuthConfig
		want []string
	}{
		{"github only", &OAuthConfig{GitHubEnabled: true}, []string{"github"}},
		{"google only", &OAuthConfig{GoogleEnabled: true}, []string{"google"}},
		{"oidc only", &OAuthConfig{OIDCEnabled: true}, []string{"oidc"}},
		{"github and oidc", &OAuthConfig{GitHubEnabled: true, OIDCEnabled: true}, []string{"github", "oidc"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := providerNames(EnabledOAuthProviders(c.cfg)); !slices.Equal(got, c.want) {
				t.Errorf("names = %v, want %v", got, c.want)
			}
		})
	}
}

func TestEnabledOAuthProviders_OIDCDisplayName(t *testing.T) {
	got := EnabledOAuthProviders(&OAuthConfig{OIDCEnabled: true, OIDCDisplayName: "Okta"})
	if len(got) != 1 || got[0].DisplayName != "Okta" {
		t.Errorf("providers = %+v, want one oidc entry named Okta", got)
	}
}
