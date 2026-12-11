package oauth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// StateCookieName is the cookie that carries the signed OAuth state.
const StateCookieName = "pb_oauth"

// StateTTL is how long the state cookie is valid.
const StateTTL = 10 * time.Minute

// Intent is what the user wants to do with the OAuth login.
type Intent string

// Intents.
const (
	IntentLogin Intent = "login"
	IntentLink  Intent = "link"
)

// State is the content of the state cookie.
type State struct {
	// Nonce is the random state value sent to the provider (32 random bytes, base64url).
	Nonce string `json:"n"`
	// Provider is bound to the state so a cookie made for one provider is useless for another.
	Provider string `json:"p"`
	Intent   Intent `json:"i"`
	// Return is a same-origin relative path to redirect to after success.
	Return string `json:"r"`
	// UserID is the logged-in user for IntentLink. The callback must run in the same user's session.
	UserID string `json:"u,omitempty"`
	// Session is the opaque provider session from Begin.
	Session string `json:"s,omitempty"`
	// Expires is the Unix time after which the state is invalid.
	Expires int64 `json:"x"`
}

// Errors from OpenState. Handlers treat all of them the same way.
var (
	ErrStateMalformed = errors.New("oauth state: malformed")
	ErrStateSignature = errors.New("oauth state: bad signature")
	ErrStateExpired   = errors.New("oauth state: expired")
)

// NewNonce returns 32 random bytes as base64url.
func NewNonce() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// SealState signs the state with HMAC-SHA256. The result is base64url(json) "." base64url(mac).
// The content is signed, not encrypted: do not put secrets of the user in it.
func SealState(key []byte, s State) (string, error) {
	body, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding.EncodeToString(body)
	return enc + "." + base64.RawURLEncoding.EncodeToString(mac(key, enc)), nil
}

// OpenState verifies the signature and the expiry (against now) and returns the state.
func OpenState(key []byte, value string, now time.Time) (State, error) {
	enc, sig, ok := strings.Cut(value, ".")
	if !ok {
		return State{}, ErrStateMalformed
	}
	gotMAC, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return State{}, ErrStateMalformed
	}
	if !hmac.Equal(gotMAC, mac(key, enc)) {
		return State{}, ErrStateSignature
	}
	body, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return State{}, ErrStateMalformed
	}
	var s State
	if err := json.Unmarshal(body, &s); err != nil {
		return State{}, ErrStateMalformed
	}
	if now.Unix() >= s.Expires {
		return State{}, ErrStateExpired
	}
	return s, nil
}

func mac(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

// stateCookie builds the Set-Cookie for the state. A zero value deletes the cookie.
func stateCookie(value string, secure bool, now time.Time) *http.Cookie {
	c := &http.Cookie{ //nolint:gosec // Secure comes from COOKIE_SECURE: it is off for plain-http development
		Name:     StateCookieName,
		Value:    value,
		Path:     "/auth/", // only the OAuth endpoints need it
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode, // Lax: the callback is a top-level GET navigation from the provider
	}
	if value == "" {
		c.MaxAge = -1
	} else {
		c.MaxAge = int(StateTTL / time.Second)
		c.Expires = now.Add(StateTTL)
	}
	return c
}

// maxReturnLen is the longest return path we accept.
const maxReturnLen = 512

// ValidateReturnPath accepts only same-origin relative paths such as "/settings?tab=a".
// It rejects absolute URLs, scheme-relative URLs ("//host"), backslashes (browsers treat
// them like slashes), control characters and anything that does not start with a single "/".
// It returns the cleaned path and true when the input is acceptable.
func ValidateReturnPath(p string) (string, bool) {
	if p == "" || len(p) > maxReturnLen || p[0] != '/' {
		return "", false
	}
	if len(p) > 1 && (p[1] == '/' || p[1] == '\\') {
		return "", false
	}
	for _, r := range p {
		if r == '\\' || unicode.IsControl(r) || r == ' ' || r == ' ' {
			return "", false
		}
	}
	u, err := url.Parse(p)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || !strings.HasPrefix(u.Path, "/") {
		return "", false
	}
	// Do not bounce back into the OAuth endpoints.
	if strings.HasPrefix(u.Path, "/auth/") {
		return "", false
	}
	return u.RequestURI(), true
}
