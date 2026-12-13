// Package oauth implements OAuth login and account linking on top of goth providers.
//
// It uses the goth provider API directly (BeginAuth, Authorize, FetchUser). It does not use
// gothic or gorilla sessions. State lives in a short signed cookie (see state.go).
// Users are never created here: an OAuth identity must be known (linked) or invited first.
package oauth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/markbates/goth"
	"github.com/markbates/goth/providers/google"

	"github.com/dusansimic/piggy-bank/backend/internal/config"
)

// Profile is what the application needs to know about the user after a provider login.
type Profile struct {
	// ProviderUserID is the stable id of the account at the provider. Required.
	ProviderUserID string
	// Email is the email of the account, lower-case. May be empty.
	Email string
	// EmailVerified tells whether the provider vouches for Email. Only a verified email can
	// claim an invite.
	EmailVerified bool
}

// Provider is the part of a goth provider this package needs. Tests use a fake.
type Provider interface {
	// Name is the provider key used in URLs and in the database, for example "google".
	Name() string
	// DisplayName is the name for buttons, for example "Google".
	DisplayName() string
	// Begin starts the flow. It returns the URL to redirect the browser to and an opaque
	// session string that must be given back to Complete.
	Begin(state string) (authURL, session string, err error)
	// Complete finishes the flow with the query parameters of the callback request.
	Complete(ctx context.Context, session string, query url.Values) (Profile, error)
}

// GothVerifiedFunc tells whether the email of a goth user is verified by the provider.
type GothVerifiedFunc func(goth.User) bool

type gothProvider struct {
	p        goth.Provider
	display  string
	verified GothVerifiedFunc
}

// NewGoth wraps a goth provider. verified may be nil: then no email is treated as verified,
// so only identities that are already linked (or linked by a logged-in user) work.
func NewGoth(p goth.Provider, displayName string, verified GothVerifiedFunc) Provider {
	return &gothProvider{p: p, display: displayName, verified: verified}
}

func (g *gothProvider) Name() string        { return g.p.Name() }
func (g *gothProvider) DisplayName() string { return g.display }

func (g *gothProvider) Begin(state string) (string, string, error) {
	sess, err := g.p.BeginAuth(state)
	if err != nil {
		return "", "", err
	}
	u, err := sess.GetAuthURL()
	if err != nil {
		return "", "", err
	}
	return u, sess.Marshal(), nil
}

func (g *gothProvider) Complete(_ context.Context, session string, query url.Values) (Profile, error) {
	sess, err := g.p.UnmarshalSession(session)
	if err != nil {
		return Profile{}, fmt.Errorf("unmarshal session: %w", err)
	}
	if _, err := sess.Authorize(g.p, query); err != nil {
		return Profile{}, fmt.Errorf("authorize: %w", err)
	}
	u, err := g.p.FetchUser(sess)
	if err != nil {
		return Profile{}, fmt.Errorf("fetch user: %w", err)
	}
	prof := Profile{ProviderUserID: u.UserID, Email: NormalizeEmail(u.Email)}
	prof.EmailVerified = prof.Email != "" && g.verified != nil && g.verified(u)
	return prof, nil
}

// NormalizeEmail lower-cases and trims an email. Invites and lookups use this form.
func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// factory builds a known provider. Adding a provider = one entry in knownProviders.
type factory struct {
	display  string
	build    func(clientID, secret, callbackURL string) goth.Provider
	verified GothVerifiedFunc
}

var knownProviders = map[string]factory{
	"google": {
		display: "Google",
		build: func(id, secret, cb string) goth.Provider {
			return google.New(id, secret, cb, "email") // scope "email" returns id + email + verified_email
		},
		// The userinfo v2 response carries "verified_email".
		verified: func(u goth.User) bool {
			v, _ := u.RawData["verified_email"].(bool)
			return v
		},
	},
}

// KnownNames returns the names of the built-in providers, sorted.
func KnownNames() []string {
	out := make([]string, 0, len(knownProviders))
	for n := range knownProviders {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Kind tells how BuildProvider makes a provider.
type Kind string

const (
	// KindAuto picks the kind from the config: with an issuer it is OIDC, else the built-in
	// provider with the same name. Environment providers use it.
	KindAuto Kind = ""
	// KindOIDC is a generic OpenID Connect provider. The issuer is required.
	KindOIDC Kind = "oidc"
	// KindGoogle is the built-in Google provider, under any name.
	KindGoogle Kind = "google"
)

// CallbackURL is the redirect URI of a provider: <origin>/auth/<name>/callback.
func CallbackURL(publicOrigin, name string) string {
	return strings.TrimSuffix(publicOrigin, "/") + "/auth/" + name + "/callback"
}

// BuildProvider makes one provider from its credentials. No network call is made here: OIDC
// discovery runs on first use.
func BuildProvider(name string, c config.OAuthCredentials, kind Kind, publicOrigin string) (Provider, error) {
	up := strings.ToUpper(name)
	cb := CallbackURL(publicOrigin, name)
	if kind == KindAuto {
		kind = KindGoogle
		if c.IsOIDC() {
			kind = KindOIDC
		} else if _, ok := knownProviders[name]; !ok {
			return nil, fmt.Errorf("OAUTH_%s_*: set OAUTH_%s_ISSUER for an OpenID Connect provider (built-in without issuer: %s)",
				up, up, strings.Join(KnownNames(), ", "))
		}
	}
	switch kind {
	case KindOIDC:
		if !c.IsOIDC() {
			return nil, fmt.Errorf("provider %q: an issuer is required for an OpenID Connect provider", name)
		}
		return NewOIDC(OIDCConfig{
			Name: name, DisplayName: c.DisplayName, Issuer: c.Issuer,
			ClientID: c.ClientID, ClientSecret: c.ClientSecret, CallbackURL: cb,
			Scopes: c.Scopes, TrustEmail: c.TrustEmail,
		}), nil
	case KindGoogle:
		if c.IsOIDC() {
			return nil, fmt.Errorf("provider %q: the built-in Google provider has no issuer", name)
		}
		if c.HasScopes || c.HasTrustEmail {
			return nil, fmt.Errorf("OAUTH_%s_SCOPES and OAUTH_%s_TRUST_EMAIL only work with OAUTH_%s_ISSUER", up, up, up)
		}
		f := knownProviders["google"]
		display := f.display
		if c.DisplayName != "" {
			display = c.DisplayName
		}
		gp := f.build(c.ClientID, c.ClientSecret, cb)
		gp.SetName(name)
		return NewGoth(gp, display, f.verified), nil
	}
	return nil, fmt.Errorf("provider %q: unknown kind %q", name, kind)
}

// NewRegistryFromConfig builds the enabled providers from the config. A provider with an
// issuer is a generic OIDC provider; without one it must be a built-in provider.
// The callback URL of each provider is <PUBLIC_URL>/auth/<name>/callback.
// No network call is made here: OIDC discovery runs on first use.
func NewRegistryFromConfig(creds map[string]config.OAuthCredentials, publicOrigin string) (*Registry, error) {
	var providers []Provider
	var errs []error
	for name, c := range creds {
		p, err := BuildProvider(name, c, KindAuto, publicOrigin)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		providers = append(providers, p)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return NewRegistry(providers...), nil
}

// Registry holds the enabled providers. Replace swaps the whole set at once, so readers
// always see a complete snapshot. It is safe for concurrent use. A nil *Registry is empty.
type Registry struct {
	snap atomic.Pointer[registrySnapshot]
}

type registrySnapshot struct {
	byName map[string]Provider
	names  []string
}

func newSnapshot(providers []Provider) *registrySnapshot {
	s := &registrySnapshot{byName: make(map[string]Provider, len(providers))}
	for _, p := range providers {
		if _, dup := s.byName[p.Name()]; !dup {
			s.names = append(s.names, p.Name())
		}
		s.byName[p.Name()] = p
	}
	sort.Strings(s.names)
	return s
}

// NewRegistry returns a registry of the given providers (also used by tests with fakes).
func NewRegistry(providers ...Provider) *Registry {
	r := &Registry{}
	r.snap.Store(newSnapshot(providers))
	return r
}

// Replace swaps the providers of the registry.
func (r *Registry) Replace(providers ...Provider) { r.snap.Store(newSnapshot(providers)) }

// Get returns the enabled provider with that name.
func (r *Registry) Get(name string) (Provider, bool) {
	if r == nil {
		return nil, false
	}
	s := r.snap.Load()
	if s == nil {
		return nil, false
	}
	p, ok := s.byName[name]
	return p, ok
}

// List returns the enabled providers sorted by name.
func (r *Registry) List() []Provider {
	if r == nil {
		return nil
	}
	s := r.snap.Load()
	if s == nil {
		return nil
	}
	out := make([]Provider, 0, len(s.names))
	for _, n := range s.names {
		out = append(out, s.byName[n])
	}
	return out
}
