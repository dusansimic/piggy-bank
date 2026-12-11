package config_test

import (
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
