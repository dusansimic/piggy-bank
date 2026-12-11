package oauth_test

import (
	"strings"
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
