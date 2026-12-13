package oauth_test

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/dusansimic/piggy-bank/backend/internal/config"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
)

func TestRegistryFromConfig(t *testing.T) {
	reg, err := oauth.NewRegistryFromConfig(map[string]config.OAuthCredentials{
		"google":    {ClientID: "i", ClientSecret: "s"},
		"authentik": {ClientID: "i", ClientSecret: "s", Issuer: "http://127.0.0.1:1/unreachable/", DisplayName: "SSO"},
		"keycloak":  {ClientID: "i", ClientSecret: "s", Issuer: "http://127.0.0.1:1/unreachable/"},
	}, "https://piggy.example/")
	if err != nil { // an unreachable IdP must not stop the start
		t.Fatal(err)
	}
	var got []string
	for _, p := range reg.List() {
		got = append(got, p.Name()+"="+p.DisplayName())
	}
	if strings.Join(got, ",") != "authentik=SSO,google=Google,keycloak=Keycloak" {
		t.Fatalf("providers: %v", got)
	}
}

func TestRegistryFromConfigErrors(t *testing.T) {
	tests := []struct {
		name  string
		creds config.OAuthCredentials
		key   string
		want  string
	}{
		{"unknown without issuer", config.OAuthCredentials{ClientID: "i", ClientSecret: "s"}, "authentik", "OAUTH_AUTHENTIK_ISSUER"},
		{"google with trust flag", config.OAuthCredentials{ClientID: "i", ClientSecret: "s", HasTrustEmail: true}, "google", "only work with"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := oauth.NewRegistryFromConfig(map[string]config.OAuthCredentials{tt.key: tt.creds}, "https://piggy.example")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

type fakeProvider struct{ name string }

func (f fakeProvider) Name() string        { return f.name }
func (f fakeProvider) DisplayName() string { return f.name }
func (fakeProvider) Begin(string) (string, string, error) {
	return "", "", nil
}

func (fakeProvider) Complete(context.Context, string, url.Values) (oauth.Profile, error) {
	return oauth.Profile{}, nil
}

func names(r *oauth.Registry) string {
	var out []string
	for _, p := range r.List() {
		out = append(out, p.Name())
	}
	return strings.Join(out, ",")
}

func TestRegistryReplace(t *testing.T) {
	r := oauth.NewRegistry(fakeProvider{"b"}, fakeProvider{"a"})
	if names(r) != "a,b" {
		t.Fatalf("list = %q", names(r))
	}
	r.Replace(fakeProvider{"c"})
	if names(r) != "c" {
		t.Fatalf("list after Replace = %q", names(r))
	}
	if _, ok := r.Get("a"); ok {
		t.Fatal("a must be gone")
	}
	if p, ok := r.Get("c"); !ok || p.Name() != "c" {
		t.Fatalf("Get(c) = %v, %v", p, ok)
	}
	r.Replace()
	if len(r.List()) != 0 {
		t.Fatal("registry must be empty")
	}
}

func TestRegistryNil(t *testing.T) {
	var r *oauth.Registry
	if _, ok := r.Get("x"); ok || len(r.List()) != 0 {
		t.Fatal("nil registry must be empty")
	}
	var zero oauth.Registry
	if _, ok := zero.Get("x"); ok || len(zero.List()) != 0 {
		t.Fatal("zero registry must be empty")
	}
}

func TestRegistryConcurrent(*testing.T) {
	r := oauth.NewRegistry(fakeProvider{"a"})
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			for range 500 {
				if i%2 == 0 {
					r.Replace(fakeProvider{"a"}, fakeProvider{"b"})
					r.Replace(fakeProvider{"a"})
				} else {
					r.Get("a")
					for _, p := range r.List() {
						_ = p.Name()
					}
				}
			}
		})
	}
	wg.Wait()
}

func TestBuildProvider(t *testing.T) {
	c := config.OAuthCredentials{ClientID: "i", ClientSecret: "s"}
	g, err := oauth.BuildProvider("my-google", c, oauth.KindGoogle, "https://piggy.example")
	if err != nil || g.Name() != "my-google" || g.DisplayName() != "Google" {
		t.Fatalf("google: %v, %v", g, err)
	}
	oc := config.OAuthCredentials{ClientID: "i", ClientSecret: "s", Issuer: "http://127.0.0.1:1/x"}
	o, err := oauth.BuildProvider("sso", oc, oauth.KindOIDC, "https://piggy.example")
	if err != nil || o.Name() != "sso" || o.DisplayName() != "Sso" {
		t.Fatalf("oidc: %v, %v", o, err)
	}
	if _, err := oauth.BuildProvider("sso", c, oauth.KindOIDC, "https://piggy.example"); err == nil {
		t.Fatal("oidc without issuer must fail")
	}
	if _, err := oauth.BuildProvider("g", oc, oauth.KindGoogle, "https://piggy.example"); err == nil {
		t.Fatal("google with issuer must fail")
	}
}
