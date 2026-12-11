package oauth_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth/oauthtest"
)

const cb = "https://piggy.example/auth/authentik/callback"

func newOIDC(idp *oauthtest.OIDC, mod func(*oauth.OIDCConfig)) oauth.Provider {
	cfg := oauth.OIDCConfig{
		Name: "authentik", Issuer: idp.Issuer(), ClientID: idp.ClientID, ClientSecret: idp.ClientSecret,
		CallbackURL: cb, Scopes: []string{"openid", "email", "profile"},
	}
	if mod != nil {
		mod(&cfg)
	}
	return oauth.NewOIDC(cfg)
}

// login runs Begin, the browser step and Complete.
func login(t *testing.T, p oauth.Provider, idp *oauthtest.OIDC, claims map[string]any) (oauth.Profile, error) {
	t.Helper()
	authURL, session, err := p.Begin("the-state")
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	code := idp.Authorize(authURL, claims)
	return p.Complete(context.Background(), session, url.Values{"code": {code}, "state": {"the-state"}})
}

func TestOIDCBeginSendsPKCEAndNonce(t *testing.T) {
	idp := oauthtest.NewOIDC(t)
	p := newOIDC(idp, nil)
	authURL, session, err := p.Begin("st")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(authURL)
	q := u.Query()
	if !strings.HasPrefix(authURL, idp.Issuer()+"/authorize?") || q.Get("state") != "st" || q.Get("client_id") != idp.ClientID ||
		q.Get("redirect_uri") != cb || q.Get("response_type") != "code" || q.Get("scope") != "openid email profile" {
		t.Fatalf("auth URL %q", authURL)
	}
	if q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" {
		t.Fatalf("PKCE or nonce missing: %q", authURL)
	}
	if session == "" || strings.Contains(session, q.Get("code_challenge")) {
		t.Fatalf("session %q", session)
	}
	if p.Name() != "authentik" || p.DisplayName() != "Authentik" {
		t.Fatalf("name %q display %q", p.Name(), p.DisplayName())
	}
}

func TestOIDCCompleteEmailVerified(t *testing.T) {
	tests := []struct {
		name  string
		claim any
		trust bool
		want  bool
	}{
		{"true", true, false, true},
		{"false", false, false, false},
		{"string true", "true", false, true},
		{"string True", "True", false, true},
		{"string false", "false", false, false},
		{"missing", nil, false, false},
		{"number", 1.0, false, false},
		{"false but trusted", false, true, true},
		{"missing but trusted", nil, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idp := oauthtest.NewOIDC(t)
			p := newOIDC(idp, func(c *oauth.OIDCConfig) { c.TrustEmail = tt.trust })
			claims := map[string]any{"sub": "u-1", "email": " Alice@Example.COM "}
			if tt.claim != nil {
				claims["email_verified"] = tt.claim
			}
			prof, err := login(t, p, idp, claims)
			if err != nil {
				t.Fatal(err)
			}
			if prof.ProviderUserID != "u-1" || prof.Email != "alice@example.com" || prof.EmailVerified != tt.want {
				t.Fatalf("profile %+v, want verified=%v", prof, tt.want)
			}
		})
	}
}

func TestOIDCTrustEmailNeedsAnEmail(t *testing.T) {
	idp := oauthtest.NewOIDC(t)
	p := newOIDC(idp, func(c *oauth.OIDCConfig) { c.TrustEmail = true })
	prof, err := login(t, p, idp, map[string]any{"sub": "u-1"})
	if err != nil || prof.EmailVerified {
		t.Fatalf("profile %+v, err %v: no email must not count as verified", prof, err)
	}
}

func TestOIDCRejectsBadIDTokens(t *testing.T) {
	tests := []struct {
		name   string
		claims map[string]any
	}{
		{"wrong audience", map[string]any{"sub": "u", "aud": "someone-else"}},
		{"wrong issuer", map[string]any{"sub": "u", "iss": "https://evil.example"}},
		{"wrong nonce", map[string]any{"sub": "u", "nonce": "other"}},
		{"missing nonce", map[string]any{"sub": "u", "nonce": nil}},
		{"expired", map[string]any{"sub": "u", "exp": time.Now().Add(-time.Hour).Unix()}},
		{"missing exp", map[string]any{"sub": "u", "exp": nil}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idp := oauthtest.NewOIDC(t)
			if _, err := login(t, newOIDC(idp, nil), idp, tt.claims); err == nil {
				t.Fatal("Complete() must fail")
			}
		})
	}
}

func TestOIDCAudienceList(t *testing.T) {
	idp := oauthtest.NewOIDC(t)
	prof, err := login(t, newOIDC(idp, nil), idp, map[string]any{"sub": "u", "aud": []string{"other", idp.ClientID}})
	if err != nil || prof.ProviderUserID != "u" {
		t.Fatalf("profile %+v, err %v", prof, err)
	}
}

func TestOIDCPKCEIsEnforced(t *testing.T) {
	idp := oauthtest.NewOIDC(t)
	p := newOIDC(idp, nil)
	_, session, err := p.Begin("s")
	if err != nil {
		t.Fatal(err)
	}
	// A code that was issued for another challenge (another login attempt) must not work.
	other, _, _ := p.Begin("s")
	code := idp.Authorize(other, map[string]any{"sub": "u"})
	if _, err := p.Complete(context.Background(), session, url.Values{"code": {code}}); err == nil {
		t.Fatal("a code from another flow must be rejected")
	}
}

func TestOIDCCallbackQueryCannotChangeRedirectURIOrVerifier(t *testing.T) {
	idp := oauthtest.NewOIDC(t)
	p := newOIDC(idp, nil)
	authURL, session, err := p.Begin("s")
	if err != nil {
		t.Fatal(err)
	}
	code := idp.Authorize(authURL, map[string]any{"sub": "u"})
	_, err = p.Complete(context.Background(), session, url.Values{
		"code": {code}, "redirect_uri": {"https://evil.example/cb"}, "code_verifier": {"attacker"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := idp.RedirectURI(); got != cb {
		t.Fatalf("redirect_uri at the token endpoint = %q", got)
	}
}

func TestOIDCBadSession(t *testing.T) {
	idp := oauthtest.NewOIDC(t)
	p := newOIDC(idp, nil)
	for _, s := range []string{"", "{}", "not json", `{"v":"x"}`} {
		if _, err := p.Complete(context.Background(), s, url.Values{"code": {"c"}}); err == nil {
			t.Fatalf("session %q must be rejected", s)
		}
	}
}

func TestOIDCLazyDiscoveryWithBackoff(t *testing.T) {
	idp := oauthtest.NewOIDC(t)
	idp.SetDown(true)
	now := time.Now()
	p := newOIDC(idp, func(c *oauth.OIDCConfig) { c.Now = func() time.Time { return now } })
	if idp.DiscoveryHits() != 0 {
		t.Fatal("the constructor must not use the network")
	}

	if _, _, err := p.Begin("s"); !errors.Is(err, oauth.ErrUnavailable) {
		t.Fatalf("Begin() error = %v, want ErrUnavailable", err)
	}
	if idp.DiscoveryHits() != 1 {
		t.Fatalf("hits = %d", idp.DiscoveryHits())
	}
	// The IdP is up again, but the backoff is not over: no new request.
	idp.SetDown(false)
	if _, _, err := p.Begin("s"); !errors.Is(err, oauth.ErrUnavailable) || idp.DiscoveryHits() != 1 {
		t.Fatalf("during backoff: error %v, hits %d", err, idp.DiscoveryHits())
	}
	now = now.Add(3 * time.Second)
	if _, _, err := p.Begin("s"); err != nil {
		t.Fatalf("after backoff: %v", err)
	}
	// The result is cached.
	if _, _, err := p.Begin("s"); err != nil || idp.DiscoveryHits() != 2 {
		t.Fatalf("cache: error %v, hits %d", err, idp.DiscoveryHits())
	}
}

func TestOIDCBackoffGrows(t *testing.T) {
	idp := oauthtest.NewOIDC(t)
	idp.SetDown(true)
	now := time.Now()
	p := newOIDC(idp, func(c *oauth.OIDCConfig) { c.Now = func() time.Time { return now } })
	for _, step := range []time.Duration{0, 3 * time.Second, 5 * time.Second} { // waits: 2s, 4s
		now = now.Add(step)
		_, _, _ = p.Begin("s")
	}
	hits := idp.DiscoveryHits()
	now = now.Add(3 * time.Second) // less than the 8s wait after 3 failures
	_, _, _ = p.Begin("s")
	if hits != 3 || idp.DiscoveryHits() != 3 {
		t.Fatalf("hits before %d, after %d; want 3 and 3", hits, idp.DiscoveryHits())
	}
}

func TestOIDCDiscoveryIssuerMismatch(t *testing.T) {
	idp := oauthtest.NewOIDC(t)
	idp.SetDiscoveryIssuer("https://evil.example/app")
	if _, _, err := newOIDC(idp, nil).Begin("s"); !errors.Is(err, oauth.ErrUnavailable) {
		t.Fatalf("Begin() error = %v, want ErrUnavailable", err)
	}
}

func TestOIDCIssuerTrailingSlash(t *testing.T) {
	idp := oauthtest.NewOIDC(t)
	idp.SetDiscoveryIssuer(idp.Issuer() + "/") // Authentik issuers end with a slash
	p := newOIDC(idp, func(c *oauth.OIDCConfig) { c.Issuer += "/" })
	// The ID token carries the issuer from the discovery document.
	authURL, session, err := p.Begin("s")
	if err != nil {
		t.Fatal(err)
	}
	code := idp.Authorize(authURL, map[string]any{"sub": "u", "iss": idp.Issuer() + "/"})
	if _, err := p.Complete(context.Background(), session, url.Values{"code": {code}}); err != nil {
		t.Fatal(err)
	}
}

func TestParseEmailVerified(t *testing.T) {
	tests := []struct {
		in   any
		want bool
	}{
		{true, true},
		{false, false},
		{"true", true},
		{" TRUE ", true},
		{"false", false},
		{"yes", false},
		{"1", false},
		{1.0, false},
		{nil, false},
	}
	for _, tt := range tests {
		if got := oauth.ParseEmailVerified(tt.in); got != tt.want {
			t.Errorf("ParseEmailVerified(%#v) = %v, want %v", tt.in, got, tt.want)
		}
	}
}
