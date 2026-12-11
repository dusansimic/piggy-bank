// Package oauthtest has a fake OAuth provider for tests. It needs no network.
package oauthtest

import (
	"context"
	"errors"
	"net/url"
	"sync"

	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
)

// Fake implements oauth.Provider. The "code" query parameter of the callback selects the
// profile: Profiles[code]. An unknown code makes Complete fail, like a bad code at a real provider.
type Fake struct {
	ProviderName string
	Display      string

	mu       sync.Mutex
	profiles map[string]oauth.Profile
}

var _ oauth.Provider = (*Fake)(nil)

// New returns a fake provider with the given key, for example "google".
func New(name string) *Fake {
	return &Fake{ProviderName: name, Display: name, profiles: map[string]oauth.Profile{}}
}

// Allow makes the callback code return p.
func (f *Fake) Allow(code string, p oauth.Profile) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.profiles[code] = p
	return f
}

// Name implements oauth.Provider.
func (f *Fake) Name() string { return f.ProviderName }

// DisplayName implements oauth.Provider.
func (f *Fake) DisplayName() string { return f.Display }

// SessionValue is the opaque session string the fake returns from Begin.
const SessionValue = `{"fake":true}`

// Begin implements oauth.Provider.
func (f *Fake) Begin(state string) (string, string, error) {
	return "https://" + f.ProviderName + ".example/authorize?state=" + url.QueryEscape(state), SessionValue, nil
}

// Complete implements oauth.Provider. It fails when the session is not the one from Begin.
func (f *Fake) Complete(_ context.Context, session string, q url.Values) (oauth.Profile, error) {
	if session != SessionValue {
		return oauth.Profile{}, errors.New("fake: wrong session")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.profiles[q.Get("code")]
	if !ok {
		return oauth.Profile{}, errors.New("fake: unknown code")
	}
	return p, nil
}
