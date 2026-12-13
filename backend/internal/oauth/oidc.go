package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/markbates/goth/providers/openidConnect"
)

// ErrUnavailable means the provider cannot be used now (for example, discovery failed).
// The handler redirects with the code "provider_unavailable".
var ErrUnavailable = errors.New("oauth provider unavailable")

const (
	discoveryTimeout = 10 * time.Second
	maxDiscoverySize = 1 << 20
	backoffStart     = 2 * time.Second
	backoffMax       = time.Minute
)

// OIDCConfig is the configuration of a generic OpenID Connect provider.
type OIDCConfig struct {
	Name         string // provider key: URL segment and database value
	DisplayName  string
	Issuer       string
	ClientID     string
	ClientSecret string
	CallbackURL  string
	Scopes       []string
	// TrustEmail makes every email with a login count as verified.
	TrustEmail bool

	// HTTPClient is for tests. The default has a timeout.
	HTTPClient *http.Client
	// Now is for tests. The default is time.Now.
	Now func() time.Time
}

// oidcProvider is a Provider on top of goth's openidConnect provider.
//
// What this wrapper adds to goth (v1.82), which does not do these:
//   - Lazy discovery. goth.New fetches the discovery document in the constructor. Here
//     the first use does it, the result is cached, and a failure is retried with a backoff.
//     The server starts when the identity provider is down.
//   - PKCE (S256). goth does not create a code challenge.
//   - The nonce. goth does not send or check it.
//   - A check that the discovery issuer is the configured issuer, and that the ID token has
//     the exp claim (goth panics without it).
//
// goth checks iss, aud and exp of the ID token. It does not check the signature. The OIDC
// specification (Core 3.1.3.7) allows that when the ID token comes straight from the token
// endpoint over TLS, which is the case here (the code flow with a client secret).
type oidcProvider struct {
	cfg OIDCConfig

	mu       sync.Mutex
	inner    *openidConnect.Provider
	failures int
	retryAt  time.Time
}

// NewOIDC returns a provider that discovers its endpoints on first use.
func NewOIDC(cfg OIDCConfig) Provider {
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: discoveryTimeout}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.DisplayName == "" {
		cfg.DisplayName = DefaultDisplayName(cfg.Name)
	}
	return &oidcProvider{cfg: cfg}
}

// DefaultDisplayName is the name capitalized: "authentik" becomes "Authentik".
func DefaultDisplayName(name string) string {
	if name == "" {
		return ""
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func (o *oidcProvider) Name() string        { return o.cfg.Name }
func (o *oidcProvider) DisplayName() string { return o.cfg.DisplayName }

// Discovery is the part of the OIDC discovery document this package uses.
type Discovery struct {
	Issuer        string `json:"issuer"`
	AuthEndpoint  string `json:"authorization_endpoint"`
	TokenEndpoint string `json:"token_endpoint"`
	UserInfo      string `json:"userinfo_endpoint"`
	EndSession    string `json:"end_session_endpoint"`
}

// get returns the goth provider. It runs discovery when there is no cached result and the
// backoff is over.
func (o *oidcProvider) get(ctx context.Context) (*openidConnect.Provider, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.inner != nil {
		return o.inner, nil
	}
	now := o.cfg.Now()
	if now.Before(o.retryAt) {
		return nil, fmt.Errorf("%w: %s: discovery failed, next try in %s", ErrUnavailable, o.cfg.Name, o.retryAt.Sub(now).Round(time.Second))
	}
	p, err := o.discover(ctx)
	if err != nil {
		o.failures++
		backoff := backoffStart << min(o.failures-1, 10)
		o.retryAt = now.Add(min(backoff, backoffMax))
		return nil, fmt.Errorf("%w: %s: %w", ErrUnavailable, o.cfg.Name, err)
	}
	o.inner, o.failures = p, 0
	return p, nil
}

func (o *oidcProvider) discover(ctx context.Context) (*openidConnect.Provider, error) {
	doc, err := Discover(ctx, o.cfg.HTTPClient, o.cfg.Issuer)
	if err != nil {
		return nil, err
	}
	// NewCustomisedURL makes no network calls. goth.New would run its own discovery.
	p, err := openidConnect.NewCustomisedURL(o.cfg.ClientID, o.cfg.ClientSecret, o.cfg.CallbackURL,
		doc.AuthEndpoint, doc.TokenEndpoint, doc.Issuer, doc.UserInfo, doc.EndSession, o.cfg.Scopes...)
	if err != nil {
		return nil, err
	}
	p.SetName(o.cfg.Name)
	p.HTTPClient = o.cfg.HTTPClient
	return p, nil
}

// Discover fetches and checks the discovery document of an issuer. The issuer in the document
// must be the issuer used to fetch it. It takes at most 10 seconds and reads at most 1 MiB.
func Discover(ctx context.Context, client *http.Client, issuer string) (*Discovery, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	issuer = strings.TrimSuffix(issuer, "/")
	discoveryURL := issuer + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil) //nolint:gosec // G704: the issuer is operator configuration
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req) //nolint:gosec // G704: the URL is operator configuration
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("discovery: HTTP %d", res.StatusCode)
	}
	var doc Discovery
	if err := json.NewDecoder(io.LimitReader(res.Body, maxDiscoverySize)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("discovery: %w", err)
	}
	// OIDC Discovery 4.3: the issuer in the document must be the one used to fetch it.
	if strings.TrimSuffix(doc.Issuer, "/") != issuer {
		return nil, fmt.Errorf("discovery: issuer %q differs from the configured issuer %q", doc.Issuer, issuer)
	}
	if doc.AuthEndpoint == "" || doc.TokenEndpoint == "" {
		return nil, errors.New("discovery: authorization_endpoint or token_endpoint is missing")
	}
	return &doc, nil
}

// oidcSession is the opaque session between Begin and Complete. It is sealed in the state cookie.
type oidcSession struct {
	Verifier string `json:"v"`
	Nonce    string `json:"n"`
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (o *oidcProvider) Begin(state string) (string, string, error) {
	p, err := o.get(context.Background())
	if err != nil {
		return "", "", err
	}
	sess, err := p.BeginAuth(state)
	if err != nil {
		return "", "", err
	}
	authURL, err := sess.GetAuthURL()
	if err != nil {
		return "", "", err
	}
	verifier, err := randomToken()
	if err != nil {
		return "", "", err
	}
	nonce, err := randomToken()
	if err != nil {
		return "", "", err
	}
	u, err := url.Parse(authURL)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	q := u.Query()
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	q.Set("code_challenge_method", "S256")
	q.Set("nonce", nonce)
	u.RawQuery = q.Encode()
	raw, err := json.Marshal(oidcSession{Verifier: verifier, Nonce: nonce})
	if err != nil {
		return "", "", err
	}
	return u.String(), string(raw), nil
}

func (o *oidcProvider) Complete(ctx context.Context, session string, query url.Values) (Profile, error) {
	var s oidcSession
	if err := json.Unmarshal([]byte(session), &s); err != nil || s.Verifier == "" || s.Nonce == "" {
		return Profile{}, errors.New("oidc: bad session")
	}
	p, err := o.get(ctx)
	if err != nil {
		return Profile{}, err
	}
	// goth reads code_verifier and redirect_uri from the callback query. The browser controls
	// that query, so set the verifier ourselves and drop redirect_uri.
	q := url.Values{"code": query["code"], "code_verifier": {s.Verifier}}
	gs := &openidConnect.Session{}
	if _, err := gs.Authorize(p, q); err != nil {
		return Profile{}, fmt.Errorf("authorize: %w", err)
	}
	claims, err := idTokenClaims(gs.IDToken)
	if err != nil {
		return Profile{}, err
	}
	if n, _ := claims["nonce"].(string); subtle.ConstantTimeCompare([]byte(n), []byte(s.Nonce)) != 1 {
		return Profile{}, errors.New("id_token nonce does not match")
	}
	if _, ok := claims["exp"].(float64); !ok {
		return Profile{}, errors.New("id_token has no exp claim")
	}
	u, err := p.FetchUser(gs)
	if err != nil {
		return Profile{}, fmt.Errorf("fetch user: %w", err)
	}
	prof := Profile{ProviderUserID: u.UserID, Email: NormalizeEmail(u.Email)}
	// u.RawData holds the ID token claims, overlaid with the userinfo claims.
	prof.EmailVerified = prof.Email != "" && (o.cfg.TrustEmail || ParseEmailVerified(u.RawData["email_verified"]))
	return prof, nil
}

// idTokenClaims decodes the payload of a JWT. It does not verify a signature (see oidcProvider).
func idTokenClaims(token string) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("provider returned no valid id_token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, fmt.Errorf("id_token payload: %w", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, fmt.Errorf("id_token payload: %w", err)
	}
	return claims, nil
}

// ParseEmailVerified reads an email_verified claim. It is a JSON bool, but some providers
// send the string "true". Any other value is false.
func ParseEmailVerified(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.EqualFold(strings.TrimSpace(x), "true")
	}
	return false
}
