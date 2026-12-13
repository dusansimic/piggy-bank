// Package config reads the server configuration from environment variables.
package config

import (
	"encoding/base64"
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

// MinSecretKeyLen is the shortest decoded SECRET_KEY allowed.
const MinSecretKeyLen = 32

// MinStateSecretLen is the shortest OAUTH_STATE_SECRET allowed when COOKIE_SECURE=true.
const MinStateSecretLen = 32

// DefaultSchedulerInterval is used when SCHEDULER_INTERVAL is not set.
const DefaultSchedulerInterval = 10 * time.Minute

// DefaultOIDCScopes are the scopes of an OIDC provider when OAUTH_<NAME>_SCOPES is not set.
var DefaultOIDCScopes = []string{"openid", "email", "profile"}

// OAuthCredentials is the configuration of one OAuth or OIDC provider.
type OAuthCredentials struct {
	ClientID     string
	ClientSecret string
	// Issuer is the OIDC issuer URL (OAUTH_<NAME>_ISSUER). Empty for a built-in provider.
	Issuer string
	// DisplayName is the text of the login button. Empty: the code picks a default.
	DisplayName string
	// Scopes are the OIDC scopes (default: DefaultOIDCScopes). Only used with an issuer.
	Scopes []string
	// TrustEmail makes the email of the provider count as verified (OAUTH_<NAME>_TRUST_EMAIL).
	TrustEmail bool
	// HasScopes and HasTrustEmail tell that the variables were set (for validation).
	HasScopes, HasTrustEmail bool
}

// IsOIDC reports whether the provider is a generic OIDC provider.
func (c OAuthCredentials) IsOIDC() bool { return c.Issuer != "" }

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
	SecretKey         []byte        // SECRET_KEY (standard base64, decoded). nil when not set.
	// OAuth holds the providers with both CLIENT_ID and CLIENT_SECRET set. Key: lower-case name.
	OAuth map[string]OAuthCredentials
}

// Origin returns the external origin (scheme://host[:port]) without a trailing slash.
// It is empty when PublicURL is not set (only in tests that build a Config by hand).
func (c Config) Origin() string {
	if c.PublicURL == nil {
		return ""
	}
	return c.PublicURL.Scheme + "://" + c.PublicURL.Host
}

// Load reads the configuration from the process environment.
func Load() (Config, error) { return Parse(os.Environ()) }

var oauthVar = regexp.MustCompile(`^OAUTH_([A-Z0-9_]+?)_(CLIENT_ID|CLIENT_SECRET|ISSUER|DISPLAY_NAME|SCOPES|TRUST_EMAIL)$`)

// providerName is the allowed form of a provider key. It is a URL segment and a database value.
var providerName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// ValidProviderName reports whether name can be an OAuth provider key.
func ValidProviderName(name string) bool { return providerName.MatchString(name) }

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
	if raw := get("SECRET_KEY"); raw != "" {
		key, err := base64.StdEncoding.DecodeString(raw)
		switch {
		case err != nil:
			fail("invalid SECRET_KEY: must be standard base64 (generate one with: openssl rand -base64 32)")
		case len(key) < MinSecretKeyLen:
			fail("invalid SECRET_KEY: must decode to at least %d bytes (generate one with: openssl rand -base64 32)", MinSecretKeyLen)
		default:
			cfg.SecretKey = key
		}
	}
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

// parseOAuth collects the OAUTH_<NAME>_* variables. A provider is on when at least one of
// CLIENT_ID, CLIENT_SECRET and ISSUER is set. Then CLIENT_ID and CLIENT_SECRET are both required.
// When all three are empty the provider is off (Compose passes empty values).
func parseOAuth(env map[string]string) (map[string]OAuthCredentials, error) {
	seen := map[string]map[string]string{}
	for k, v := range env {
		m := oauthVar.FindStringSubmatch(k)
		if m == nil {
			continue
		}
		name := strings.ToLower(m[1])
		if seen[name] == nil {
			seen[name] = map[string]string{}
		}
		seen[name][m[2]] = strings.TrimSpace(v)
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)

	out := map[string]OAuthCredentials{}
	var errs []error
	for _, n := range names {
		v := seen[n]
		up := strings.ToUpper(n)
		id, secret, issuer := v["CLIENT_ID"], v["CLIENT_SECRET"], v["ISSUER"]
		if id == "" && secret == "" && issuer == "" {
			continue // provider is off
		}
		bad := len(errs)
		if !providerName.MatchString(n) {
			errs = append(errs, fmt.Errorf("OAUTH_%s_*: invalid provider name %q: use a letter, then up to 31 letters, digits, _ or -", up, n))
		}
		if id == "" {
			errs = append(errs, fmt.Errorf("OAUTH_%s_CLIENT_ID is not set", up))
		}
		if secret == "" {
			errs = append(errs, fmt.Errorf("OAUTH_%s_CLIENT_SECRET is not set", up))
		}
		c := OAuthCredentials{ClientID: id, ClientSecret: secret, DisplayName: v["DISPLAY_NAME"]}
		if issuer != "" {
			if err := ValidateIssuer(issuer); err != nil {
				errs = append(errs, fmt.Errorf("invalid OAUTH_%s_ISSUER %q: %w", up, issuer, err))
			}
			c.Issuer = issuer
		}
		c.Scopes = DefaultOIDCScopes
		if raw, ok := v["SCOPES"]; ok && raw != "" {
			c.HasScopes = true
			c.Scopes = strings.Fields(strings.NewReplacer(",", " ").Replace(raw))
		}
		if raw, ok := v["TRUST_EMAIL"]; ok && raw != "" {
			b, err := strconv.ParseBool(raw)
			if err != nil {
				errs = append(errs, fmt.Errorf("invalid OAUTH_%s_TRUST_EMAIL %q: use true or false", up, raw))
			}
			c.TrustEmail, c.HasTrustEmail = b, true
		}
		if len(errs) == bad {
			out[n] = c
		}
	}
	return out, errors.Join(errs...)
}

// ValidateIssuer checks that raw is an http(s) URL that can be an OIDC issuer.
func ValidateIssuer(raw string) error {
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return err
	case u.Scheme != "http" && u.Scheme != "https", u.Host == "":
		return errors.New("must be an http(s) URL such as https://auth.example.com/application/o/piggy/")
	case u.RawQuery != "" || u.Fragment != "" || u.User != nil:
		return errors.New("must not have a query, fragment or user info")
	}
	return nil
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
