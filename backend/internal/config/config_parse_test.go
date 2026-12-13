package config_test

import (
	"bytes"
	"encoding/base64"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/dusansimic/piggy-bank/backend/internal/config"
)

const goodSecret = "0123456789abcdef0123456789abcdef"

func TestParseDefaults(t *testing.T) {
	cfg, err := config.Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIPort != 8080 || cfg.Origin() != "http://localhost:8080" || cfg.CookieSecure || cfg.MigrateOnStart {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.SchedulerInterval != 10*time.Minute || cfg.LogLevel != slog.LevelInfo || len(cfg.OAuth) != 0 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestParseValues(t *testing.T) {
	cfg, err := config.Parse([]string{
		"DATABASE_URL=postgres://x", "API_PORT=9000", "PUBLIC_URL=https://money.example.com/",
		"LOG_LEVEL=debug", "LOG_FORMAT=json", "SCHEDULER_INTERVAL=2s", "MIGRATE_ON_START=true",
		"TRUST_PROXY=true", "OAUTH_STATE_SECRET=" + goodSecret,
		"OAUTH_GOOGLE_CLIENT_ID=id", "OAUTH_GOOGLE_CLIENT_SECRET=secret",
		"OAUTH_GITHUB_CLIENT_ID=", "OAUTH_GITHUB_CLIENT_SECRET=",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Origin() != "https://money.example.com" || !cfg.CookieSecure {
		t.Fatalf("origin/cookie: %q %v", cfg.Origin(), cfg.CookieSecure)
	}
	if cfg.APIPort != 9000 || cfg.LogLevel != slog.LevelDebug || !cfg.LogJSON || cfg.SchedulerInterval != 2*time.Second ||
		!cfg.MigrateOnStart || !cfg.TrustProxy || cfg.DatabaseURL != "postgres://x" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if got := cfg.OAuth["google"]; got.ClientID != "id" || got.ClientSecret != "secret" {
		t.Fatalf("google creds: %+v", got)
	}
	if _, ok := cfg.OAuth["github"]; ok {
		t.Fatal("provider with empty values must be off")
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		env  []string
		want string
	}{
		{"bad port", []string{"API_PORT=0"}, "API_PORT"},
		{"public url with path", []string{"PUBLIC_URL=https://a.example/app"}, "PUBLIC_URL"},
		{"public url scheme", []string{"PUBLIC_URL=ftp://a.example"}, "PUBLIC_URL"},
		{"bad bool", []string{"COOKIE_SECURE=maybe"}, "COOKIE_SECURE"},
		{"bad level", []string{"LOG_LEVEL=loud"}, "LOG_LEVEL"},
		{"bad interval", []string{"SCHEDULER_INTERVAL=-1m"}, "SCHEDULER_INTERVAL"},
		{"secure short secret", []string{"COOKIE_SECURE=true", "OAUTH_STATE_SECRET=short"}, "OAUTH_STATE_SECRET"},
		{"secure no secret", []string{"PUBLIC_URL=https://a.example"}, "OAUTH_STATE_SECRET"},
		{"id without secret", []string{"OAUTH_GOOGLE_CLIENT_ID=id"}, "OAUTH_GOOGLE_CLIENT_SECRET is not"},
		{"secret without id", []string{"OAUTH_GOOGLE_CLIENT_SECRET=s"}, "OAUTH_GOOGLE_CLIENT_ID is not"},
		{"issuer without id", []string{"OAUTH_AUTHENTIK_ISSUER=https://a.example/o/x/", "OAUTH_AUTHENTIK_CLIENT_SECRET=s"}, "OAUTH_AUTHENTIK_CLIENT_ID is not set"},
		{"issuer alone", []string{"OAUTH_AUTHENTIK_ISSUER=https://a.example/o/x/"}, "OAUTH_AUTHENTIK_CLIENT_ID is not set"},
		{"issuer not a url", []string{"OAUTH_X_ISSUER=auth.example.com", "OAUTH_X_CLIENT_ID=i", "OAUTH_X_CLIENT_SECRET=s"}, "OAUTH_X_ISSUER"},
		{"issuer with query", []string{"OAUTH_X_ISSUER=https://a.example/?a=b", "OAUTH_X_CLIENT_ID=i", "OAUTH_X_CLIENT_SECRET=s"}, "OAUTH_X_ISSUER"},
		{"bad trust flag", []string{"OAUTH_X_ISSUER=https://a.example", "OAUTH_X_CLIENT_ID=i", "OAUTH_X_CLIENT_SECRET=s", "OAUTH_X_TRUST_EMAIL=maybe"}, "OAUTH_X_TRUST_EMAIL"},
		{"name starts with digit", []string{"OAUTH_1IDP_CLIENT_ID=i", "OAUTH_1IDP_CLIENT_SECRET=s"}, "invalid provider name"},
		{"name too long", []string{"OAUTH_" + strings.Repeat("A", 33) + "_CLIENT_ID=i", "OAUTH_" + strings.Repeat("A", 33) + "_CLIENT_SECRET=s"}, "invalid provider name"},
		{"provider without state secret", []string{"OAUTH_GOOGLE_CLIENT_ID=i", "OAUTH_GOOGLE_CLIENT_SECRET=s"}, "OAUTH_STATE_SECRET is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := config.Parse(tt.env)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Parse() error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestParseShortSecretAllowedInDev(t *testing.T) {
	if _, err := config.Parse([]string{"COOKIE_SECURE=false", "OAUTH_STATE_SECRET=dev"}); err != nil {
		t.Fatal(err)
	}
}

func TestParseOIDCProvider(t *testing.T) {
	cfg, err := config.Parse([]string{
		"OAUTH_STATE_SECRET=dev",
		"OAUTH_AUTHENTIK_ISSUER=https://auth.example.com/application/o/piggy/",
		"OAUTH_AUTHENTIK_CLIENT_ID=id", "OAUTH_AUTHENTIK_CLIENT_SECRET=secret",
		"OAUTH_MY_IDP_ISSUER=http://idp:9000/x", "OAUTH_MY_IDP_CLIENT_ID=i2", "OAUTH_MY_IDP_CLIENT_SECRET=s2",
		"OAUTH_MY_IDP_DISPLAY_NAME=Company SSO", "OAUTH_MY_IDP_SCOPES=openid, email groups",
		"OAUTH_MY_IDP_TRUST_EMAIL=true",
		"OAUTH_OFF_ISSUER=", "OAUTH_OFF_CLIENT_ID=", "OAUTH_OFF_CLIENT_SECRET=", "OAUTH_OFF_TRUST_EMAIL=true",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.OAuth) != 2 {
		t.Fatalf("providers: %+v", cfg.OAuth)
	}
	a := cfg.OAuth["authentik"]
	if !a.IsOIDC() || a.Issuer != "https://auth.example.com/application/o/piggy/" || a.DisplayName != "" || a.TrustEmail ||
		strings.Join(a.Scopes, " ") != "openid email profile" {
		t.Fatalf("authentik: %+v", a)
	}
	m := cfg.OAuth["my_idp"]
	if m.DisplayName != "Company SSO" || !m.TrustEmail || strings.Join(m.Scopes, " ") != "openid email groups" || m.ClientID != "i2" {
		t.Fatalf("my_idp: %+v", m)
	}
}

func TestValidProviderName(t *testing.T) {
	for name, want := range map[string]bool{
		"google": true, "authentik": true, "my-idp_2": true, "a": true, "": false, "1a": false,
		"Google": false, "a b": false, "a/b": false, strings.Repeat("a", 32): true, strings.Repeat("a", 33): false,
	} {
		if got := config.ValidProviderName(name); got != want {
			t.Errorf("ValidProviderName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestParseSecretKey(t *testing.T) {
	good := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	cfg, err := config.Parse([]string{"SECRET_KEY=" + good})
	if err != nil || len(cfg.SecretKey) != 32 {
		t.Fatalf("good key: %v, %d bytes", err, len(cfg.SecretKey))
	}
	cfg, err = config.Parse(nil)
	if err != nil || cfg.SecretKey != nil {
		t.Fatalf("unset key: %v, %v", err, cfg.SecretKey)
	}
	for name, v := range map[string]string{
		"bad base64": "not base64 !!!",
		"url base64": base64.URLEncoding.EncodeToString(bytes.Repeat([]byte{0xfb}, 32)),
		"too short":  base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 31)),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := config.Parse([]string{"SECRET_KEY=" + v})
			if err == nil || !strings.Contains(err.Error(), "SECRET_KEY") {
				t.Fatalf("error = %v", err)
			}
			if strings.Contains(err.Error(), v) {
				t.Fatalf("error must not contain the key: %v", err)
			}
		})
	}
}

func TestValidateIssuer(t *testing.T) {
	for _, ok := range []string{"https://auth.example.com/application/o/piggy/", "http://127.0.0.1:9000/app"} {
		if err := config.ValidateIssuer(ok); err != nil {
			t.Errorf("ValidateIssuer(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", "ftp://x/", "https://", "auth.example.com", "https://a/b?x=1", "https://a/b#f", "https://u:p@a/"} {
		if err := config.ValidateIssuer(bad); err == nil {
			t.Errorf("ValidateIssuer(%q) = nil", bad)
		}
	}
}
