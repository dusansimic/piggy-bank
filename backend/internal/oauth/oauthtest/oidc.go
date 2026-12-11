package oauthtest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"
)

// OIDC is a small OpenID Connect identity provider for tests (discovery, token and userinfo
// endpoints). ID tokens are not signed: the application does not check the signature.
type OIDC struct {
	Server       *httptest.Server
	ClientID     string
	ClientSecret string

	mu        sync.Mutex
	down      bool
	hits      int
	codes     map[string]*oidcCode
	issued    map[string]map[string]any // claims by code, for the userinfo endpoint
	lastRedir string
	issuer    string // override of the issuer in the discovery document
}

type oidcCode struct {
	claims    map[string]any
	nonce     string
	challenge string
}

// NewOIDC starts the server. It stops with the test.
func NewOIDC(t testing.TB) *OIDC {
	t.Helper()
	o := &OIDC{ClientID: "piggy-client", ClientSecret: "piggy-secret", codes: map[string]*oidcCode{}, issued: map[string]map[string]any{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /app/.well-known/openid-configuration", o.discovery)
	mux.HandleFunc("POST /app/token", o.token)
	mux.HandleFunc("GET /app/userinfo", o.userinfo)
	o.Server = httptest.NewServer(mux)
	t.Cleanup(o.Server.Close)
	return o
}

// Issuer is the issuer URL to configure (it has a path, like Authentik issuers).
func (o *OIDC) Issuer() string { return o.Server.URL + "/app" }

// SetDown makes the discovery endpoint answer 503.
func (o *OIDC) SetDown(down bool) { o.mu.Lock(); o.down = down; o.mu.Unlock() }

// SetDiscoveryIssuer makes the discovery document report another issuer.
func (o *OIDC) SetDiscoveryIssuer(iss string) { o.mu.Lock(); o.issuer = iss; o.mu.Unlock() }

// DiscoveryHits is the number of discovery requests so far.
func (o *OIDC) DiscoveryHits() int { o.mu.Lock(); defer o.mu.Unlock(); return o.hits }

// RedirectURI is the redirect_uri of the last token request.
func (o *OIDC) RedirectURI() string { o.mu.Lock(); defer o.mu.Unlock(); return o.lastRedir }

// Authorize plays the browser at the identity provider: it takes the authorization URL from
// Begin and returns the callback code for a user with these claims. Claims "iss", "aud", "exp"
// and "nonce" override the defaults of the ID token. The userinfo endpoint returns the claims
// without those keys.
func (o *OIDC) Authorize(authURL string, claims map[string]any) string {
	u, err := url.Parse(authURL)
	if err != nil {
		panic(err)
	}
	q := u.Query()
	o.mu.Lock()
	defer o.mu.Unlock()
	code := "code-" + strconv.Itoa(len(o.codes)+1)
	o.codes[code] = &oidcCode{claims: claims, nonce: q.Get("nonce"), challenge: q.Get("code_challenge")}
	return code
}

func (o *OIDC) discovery(w http.ResponseWriter, _ *http.Request) {
	o.mu.Lock()
	o.hits++
	down, iss := o.down, o.issuer
	o.mu.Unlock()
	if down {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	if iss == "" {
		iss = o.Issuer()
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"issuer":                 iss,
		"authorization_endpoint": o.Issuer() + "/authorize",
		"token_endpoint":         o.Issuer() + "/token",
		"userinfo_endpoint":      o.Issuer() + "/userinfo",
	})
}

func jwt(claims map[string]any) string {
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return enc(map[string]string{"alg": "none"}) + "." + enc(claims) + "."
}

var tokenOnlyClaims = []string{"iss", "aud", "exp", "iat", "nonce"}

func (o *OIDC) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != o.ClientID || secret != o.ClientSecret {
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		return
	}
	o.mu.Lock()
	c := o.codes[r.PostForm.Get("code")]
	delete(o.codes, r.PostForm.Get("code"))
	if c != nil {
		o.issued[r.PostForm.Get("code")] = c.claims
	}
	o.lastRedir = r.PostForm.Get("redirect_uri")
	o.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if c == nil || c.challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
		http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
		return
	}
	idc := map[string]any{
		"iss": o.Issuer(), "aud": o.ClientID, "exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Unix(), "nonce": c.nonce,
	}
	for k, v := range c.claims {
		if v == nil {
			delete(idc, k)
		} else {
			idc[k] = v
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": "at-" + r.PostForm.Get("code"), "token_type": "Bearer", "expires_in": 3600,
		"id_token": jwt(idc),
	})
}

func (o *OIDC) userinfo(w http.ResponseWriter, r *http.Request) {
	code := r.Header.Get("Authorization")
	const prefix = "Bearer at-"
	if len(code) <= len(prefix) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	o.mu.Lock()
	claims := o.issued[code[len(prefix):]]
	o.mu.Unlock()
	out := map[string]any{}
	for k, v := range claims {
		skip := false
		for _, t := range tokenOnlyClaims {
			skip = skip || k == t
		}
		if !skip && v != nil {
			out[k] = v
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
