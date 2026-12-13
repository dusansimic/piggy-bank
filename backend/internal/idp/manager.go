// Package idp keeps the OAuth provider registry up to date. It merges the providers from the
// environment with the providers an admin made in the UI (stored in the database).
package idp

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"

	"github.com/dusansimic/piggy-bank/backend/internal/config"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
	"github.com/dusansimic/piggy-bank/backend/internal/secret"
)

// Load error texts. The admin UI shows them.
const (
	errOverridden = "overridden by env"
	errDecrypt    = "cannot decrypt client secret (was SECRET_KEY changed?)"
)

// SecretAAD is the additional data that binds an encrypted client secret to its row.
func SecretAAD(name string) []byte { return []byte("auth_providers:" + name) }

// Manager builds the provider set from the environment and the database and puts it in the
// registry. It is safe for concurrent use.
type Manager struct {
	Env        map[string]config.OAuthCredentials // from the environment (cfg.OAuth)
	Store      *db.Store
	Box        *secret.Box // nil when SECRET_KEY is not set
	StateKeyOK bool        // OAUTH_STATE_SECRET is set
	Origin     string      // public origin, for callback URLs
	Registry   *oauth.Registry
	Logger     *slog.Logger

	mu    sync.Mutex // one Reload at a time; guards cache
	cache map[string]cacheEntry

	errMu    sync.RWMutex
	loadErrs map[string]string
}

type cacheEntry struct {
	hash     [sha256.Size]byte
	provider oauth.Provider
}

func (m *Manager) logger() *slog.Logger {
	if m.Logger != nil {
		return m.Logger
	}
	return slog.Default()
}

// IsEnv reports whether the provider name is configured in the environment.
func (m *Manager) IsEnv(name string) bool {
	if m == nil {
		return false
	}
	_, ok := m.Env[name]
	return ok
}

// ManagementDisabledReason returns why providers cannot be created or loaded from the
// database, or "" when they can.
func (m *Manager) ManagementDisabledReason() string {
	switch {
	case m == nil:
		return "Identity provider management is not available."
	case m.Box == nil:
		return "SECRET_KEY is not set. It is needed to store client secrets."
	case !m.StateKeyOK:
		return "OAUTH_STATE_SECRET is not set. It is needed for OAuth logins."
	}
	return ""
}

// LoadErrors returns a copy of the load errors by provider name from the last Reload.
func (m *Manager) LoadErrors() map[string]string {
	if m == nil {
		return nil
	}
	m.errMu.RLock()
	defer m.errMu.RUnlock()
	return maps.Clone(m.loadErrs)
}

// Reload rebuilds the provider set and swaps it into the registry. A provider whose config did
// not change keeps its instance (and its OIDC discovery cache). When the database cannot be
// read, the registry stays as it is and the error is returned.
func (m *Manager) Reload(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	var rows []sqlc.AuthProvider
	if m.Store != nil {
		var err error
		if rows, err = m.Store.ListAuthProviderRows(ctx); err != nil {
			return fmt.Errorf("read identity providers: %w", err)
		}
	}

	next := map[string]cacheEntry{}
	errs := map[string]string{}
	add := func(name string, c config.OAuthCredentials, kind oauth.Kind) {
		h := configHash(name, c, kind, m.Origin)
		if old, ok := m.cache[name]; ok && old.hash == h {
			next[name] = old
			return
		}
		p, err := oauth.BuildProvider(name, c, kind, m.Origin)
		if err != nil {
			errs[name] = err.Error()
			return
		}
		next[name] = cacheEntry{hash: h, provider: p}
	}

	for _, name := range slices.Sorted(maps.Keys(m.Env)) {
		add(name, m.Env[name], oauth.KindAuto)
	}

	reason := m.ManagementDisabledReason()
	for _, row := range rows {
		switch {
		case !row.Enabled:
			continue
		case m.IsEnv(row.Name):
			m.logger().Warn("identity provider in the database is overridden by the environment", "provider", row.Name)
			errs[row.Name] = errOverridden
			continue
		case reason != "":
			errs[row.Name] = reason
			continue
		}
		plain, err := m.Box.Open(row.ClientSecretEnc, SecretAAD(row.Name))
		if err != nil {
			m.logger().Warn("cannot decrypt the client secret of an identity provider", "provider", row.Name)
			errs[row.Name] = errDecrypt
			continue
		}
		c := config.OAuthCredentials{
			ClientID: row.ClientID, ClientSecret: string(plain), DisplayName: row.DisplayName,
			Issuer: row.Issuer.String, Scopes: row.Scopes, TrustEmail: row.TrustEmail,
		}
		kind := oauth.KindGoogle
		if row.Kind == sqlc.AuthProviderKindOidc {
			kind = oauth.KindOIDC
		}
		add(row.Name, c, kind)
	}

	providers := make([]oauth.Provider, 0, len(next))
	for _, name := range slices.Sorted(maps.Keys(next)) {
		providers = append(providers, next[name].provider)
	}
	m.Registry.Replace(providers...)
	m.cache = next
	m.errMu.Lock()
	m.loadErrs = errs
	m.errMu.Unlock()
	for name, msg := range errs {
		if msg != errOverridden {
			m.logger().Warn("identity provider not loaded", "provider", name, "reason", msg)
		}
	}
	return nil
}

// configHash is a digest of every field that changes how a provider works, the secret included.
func configHash(name string, c config.OAuthCredentials, kind oauth.Kind, origin string) [sha256.Size]byte {
	h := sha256.New()
	put := func(s string) {
		_ = binary.Write(h, binary.BigEndian, uint32(len(s))) //nolint:gosec // short strings
		_, _ = h.Write([]byte(s))
	}
	put(name)
	put(string(kind))
	put(origin)
	put(c.ClientID)
	put(c.ClientSecret)
	put(c.Issuer)
	put(c.DisplayName)
	put(fmt.Sprint(c.TrustEmail, c.HasScopes, c.HasTrustEmail))
	_ = binary.Write(h, binary.BigEndian, uint32(len(c.Scopes))) //nolint:gosec // short list
	for _, s := range c.Scopes {
		put(s)
	}
	var out [sha256.Size]byte
	copy(out[:], h.Sum(nil))
	return out
}
