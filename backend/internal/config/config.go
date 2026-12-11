// Package config reads the server configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DefaultAPIPort is used when API_PORT is not set (for example in a container).
const DefaultAPIPort = 8080

// MinStateSecretLen is the shortest OAUTH_STATE_SECRET allowed when COOKIE_SECURE=true.
const MinStateSecretLen = 32

// DefaultSchedulerInterval is used when SCHEDULER_INTERVAL is not set.
const DefaultSchedulerInterval = 10 * time.Minute

// OAuthCredentials are the client ID and secret of one OAuth provider.
type OAuthCredentials struct {
	ClientID     string
	ClientSecret string
}

// Config is the parsed server configuration.
type Config struct {
	DatabaseURL       string        // DATABASE_URL
	APIPort           int           // API_PORT (default 8080)
	PublicURL         *url.URL      // PUBLIC_URL: external origin, no path. Default http://localhost:<API_PORT>
	CookieSecure      bool          // COOKIE_SECURE (default: true when PUBLIC_URL is https)
	LogLevel          slog.Level    // LOG_LEVEL: debug|info|warn|error (default info)
	LogJSON           bool          // LOG_FORMAT=json (default: text)
	SchedulerInterval time.Duration // SCHEDULER_INTERVAL (default 10m); used by the scheduler (P6)
	MigrateOnStart    bool          // MIGRATE_ON_START
	TrustProxy        bool          // TRUST_PROXY: take the client IP from the last X-Forwarded-For entry
	OAuthStateSecret  []byte        // OAUTH_STATE_SECRET
	// OAuth holds the providers with both CLIENT_ID and CLIENT_SECRET set. Key: lower-case name.
	OAuth map[string]OAuthCredentials
}

// Origin returns the external origin (scheme://host[:port]) without a trailing slash.
func (c Config) Origin() string { return c.PublicURL.Scheme + "://" + c.PublicURL.Host }

// Load reads the configuration from the process environment.
func Load() (Config, error) { return Parse(os.Environ()) }

var oauthVar = regexp.MustCompile(`^OAUTH_([A-Z0-9]+)_CLIENT_(ID|SECRET)$`)

// Parse reads the configuration from a list of KEY=VALUE strings (os.Environ format).
func Parse(environ []string) (Config, error) {
	env := make(map[string]string, len(environ))
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	get := func(k string) string { return strings.TrimSpace(env[k]) }

	var cfg Config
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	cfg.DatabaseURL = get("DATABASE_URL")

	port, err := parsePort(get("API_PORT"))
	if err != nil {
		fail("%v", err)
	}
	cfg.APIPort = port

	rawURL := get("PUBLIC_URL")
	if rawURL == "" {
		rawURL = "http://localhost:" + strconv.Itoa(cfg.APIPort)
	}
	pu, err := url.Parse(rawURL)
	switch {
	case err != nil:
		fail("invalid PUBLIC_URL %q: %v", rawURL, err)
	case (pu.Scheme != "http" && pu.Scheme != "https") || pu.Host == "" || (pu.Path != "" && pu.Path != "/") || pu.RawQuery != "" || pu.Fragment != "" || pu.User != nil:
		fail("invalid PUBLIC_URL %q: must be an origin such as https://money.example.com", rawURL)
	default:
		cfg.PublicURL = &url.URL{Scheme: pu.Scheme, Host: pu.Host}
	}

	secure := cfg.PublicURL != nil && cfg.PublicURL.Scheme == "https"
	if cfg.CookieSecure, err = parseBool(get("COOKIE_SECURE"), secure); err != nil {
		fail("invalid COOKIE_SECURE: %v", err)
	}
	if cfg.MigrateOnStart, err = parseBool(get("MIGRATE_ON_START"), false); err != nil {
		fail("invalid MIGRATE_ON_START: %v", err)
	}
	if cfg.TrustProxy, err = parseBool(get("TRUST_PROXY"), false); err != nil {
		fail("invalid TRUST_PROXY: %v", err)
	}

	if lvl := get("LOG_LEVEL"); lvl != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(lvl)); err != nil {
			fail("invalid LOG_LEVEL %q: use debug, info, warn or error", lvl)
		}
	}
	switch f := strings.ToLower(get("LOG_FORMAT")); f {
	case "", "text":
	case "json":
		cfg.LogJSON = true
	default:
		fail("invalid LOG_FORMAT %q: use text or json", f)
	}

	cfg.SchedulerInterval = DefaultSchedulerInterval
	if raw := get("SCHEDULER_INTERVAL"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			fail("invalid SCHEDULER_INTERVAL %q: use a positive duration such as 10m", raw)
		} else {
			cfg.SchedulerInterval = d
		}
	}

	cfg.OAuthStateSecret = []byte(env["OAUTH_STATE_SECRET"])
	cfg.OAuth, err = parseOAuth(env)
	if err != nil {
		errs = append(errs, err)
	}

	if cfg.CookieSecure && len(cfg.OAuthStateSecret) < MinStateSecretLen {
		fail("OAUTH_STATE_SECRET must have at least %d bytes when COOKIE_SECURE=true", MinStateSecretLen)
	}
	if len(cfg.OAuth) > 0 && len(cfg.OAuthStateSecret) == 0 {
		fail("OAUTH_STATE_SECRET is required when an OAuth provider is enabled")
	}

	return cfg, errors.Join(errs...)
}

// parseOAuth collects OAUTH_<NAME>_CLIENT_ID / _CLIENT_SECRET pairs. A provider is enabled only
// when both values are set. A lone ID or a lone secret is an error.
func parseOAuth(env map[string]string) (map[string]OAuthCredentials, error) {
	type pair struct{ id, secret string }
	seen := map[string]*pair{}
	for k, v := range env {
		m := oauthVar.FindStringSubmatch(k)
		if m == nil {
			continue
		}
		name := strings.ToLower(m[1])
		p := seen[name]
		if p == nil {
			p = &pair{}
			seen[name] = p
		}
		if m[2] == "ID" {
			p.id = strings.TrimSpace(v)
		} else {
			p.secret = strings.TrimSpace(v)
		}
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)

	out := map[string]OAuthCredentials{}
	var errs []error
	for _, n := range names {
		p := seen[n]
		up := strings.ToUpper(n)
		switch {
		case p.id == "" && p.secret == "":
			// Both empty: provider is off.
		case p.id == "":
			errs = append(errs, fmt.Errorf("OAUTH_%s_CLIENT_SECRET is set but OAUTH_%s_CLIENT_ID is not", up, up))
		case p.secret == "":
			errs = append(errs, fmt.Errorf("OAUTH_%s_CLIENT_ID is set but OAUTH_%s_CLIENT_SECRET is not", up, up))
		default:
			out[n] = OAuthCredentials{ClientID: p.id, ClientSecret: p.secret}
		}
	}
	return out, errors.Join(errs...)
}

func parsePort(raw string) (int, error) {
	if raw == "" {
		return DefaultAPIPort, nil
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("invalid API_PORT %q: must be an integer from 1 to 65535", raw)
	}
	return port, nil
}

func parseBool(raw string, def bool) (bool, error) {
	if raw == "" {
		return def, nil
	}
	return strconv.ParseBool(raw)
}

// APIPort returns the TCP port the API listens on. It reads API_PORT.
func APIPort() (int, error) {
	return parsePort(strings.TrimSpace(os.Getenv("API_PORT")))
}
