package oauth_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
)

var key = []byte("0123456789abcdef0123456789abcdef")

func sampleState(now time.Time) oauth.State {
	return oauth.State{
		Nonce: "nonce", Provider: "google", Intent: oauth.IntentLink, Return: "/settings",
		UserID: "u1", Session: `{"AuthURL":"x"}`, Expires: now.Add(oauth.StateTTL).Unix(),
	}
}

func TestStateRoundTrip(t *testing.T) {
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	want := sampleState(now)
	sealed, err := oauth.SealState(key, want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := oauth.OpenState(key, sealed, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("state = %+v, want %+v", got, want)
	}
}

func TestStateExpiry(t *testing.T) {
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	sealed, _ := oauth.SealState(key, sampleState(now))
	if _, err := oauth.OpenState(key, sealed, now.Add(oauth.StateTTL-time.Second)); err != nil {
		t.Fatalf("must be valid before expiry: %v", err)
	}
	if _, err := oauth.OpenState(key, sealed, now.Add(oauth.StateTTL)); !errors.Is(err, oauth.ErrStateExpired) {
		t.Fatalf("err = %v, want ErrStateExpired", err)
	}
}

func TestStateTamper(t *testing.T) {
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	sealed, _ := oauth.SealState(key, sampleState(now))
	body, sig, _ := strings.Cut(sealed, ".")

	other, _ := oauth.SealState(key, oauth.State{Nonce: "evil", Expires: now.Add(time.Hour).Unix()})
	otherBody, _, _ := strings.Cut(other, ".")

	tests := []struct {
		name  string
		value string
		key   []byte
		want  error
	}{
		{"body swapped", otherBody + "." + sig, key, oauth.ErrStateSignature},
		{"signature flipped", body + "." + flip(sig), key, oauth.ErrStateSignature},
		{"wrong key", sealed, []byte("another-another-another-another-!!"), oauth.ErrStateSignature},
		{"no dot", body, key, oauth.ErrStateMalformed},
		{"empty", "", key, oauth.ErrStateMalformed},
		{"bad base64 signature", body + ".%%%", key, oauth.ErrStateMalformed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := oauth.OpenState(tt.key, tt.value, now); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func flip(s string) string {
	b := []byte(s)
	if b[0] == 'A' {
		b[0] = 'B'
	} else {
		b[0] = 'A'
	}
	return string(b)
}

func TestValidateReturnPath(t *testing.T) {
	tests := []struct {
		in   string
		want string // "" = rejected
	}{
		{"/", "/"},
		{"/settings", "/settings"},
		{"/accounts/12?tab=a#x", "/accounts/12?tab=a"},
		{"", ""},
		{"settings", ""},
		{"//evil.example", ""},
		{"//evil.example/path", ""},
		{"/\\evil.example", ""},
		{"/\\\\evil.example", ""},
		{"/ok\\path", ""},
		{"https://evil.example", ""},
		{"http://evil.example/x", ""},
		{"javascript:alert(1)", ""},
		{"/path\nSet-Cookie: x=1", ""},
		{"/path\r", ""},
		{"/\t/evil.example", ""},
		{"/auth/google", ""},
		{"/" + strings.Repeat("a", 600), ""},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, ok := oauth.ValidateReturnPath(tt.in)
			if tt.want == "" {
				if ok {
					t.Fatalf("ValidateReturnPath(%q) = %q, want rejected", tt.in, got)
				}
				return
			}
			if !ok || got != tt.want {
				t.Fatalf("ValidateReturnPath(%q) = %q, %v, want %q", tt.in, got, ok, tt.want)
			}
		})
	}
}

func TestNewNonce(t *testing.T) {
	a, err := oauth.NewNonce()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := oauth.NewNonce()
	if a == b || len(a) != 43 {
		t.Fatalf("nonce must be 32 random bytes base64url (43 chars), got %q", a)
	}
}
