package auth_test

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/clock"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := auth.HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("hash has wrong format or parameters: %q", hash)
	}
	if ok, err := auth.VerifyPassword("correct horse battery", hash); err != nil || !ok {
		t.Fatalf("VerifyPassword(correct) = %v, %v", ok, err)
	}
	if ok, err := auth.VerifyPassword("wrong password!", hash); err != nil || ok {
		t.Fatalf("VerifyPassword(wrong) = %v, %v", ok, err)
	}
	other, err := auth.HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if other == hash {
		t.Fatal("hashes of one password must differ (random salt)")
	}
	if err := auth.DummyVerify("anything"); err != nil {
		t.Fatalf("DummyVerify: %v", err)
	}
}

func TestValidatePassword(t *testing.T) {
	tests := []struct {
		name string
		pw   string
		ok   bool
	}{
		{"too short", "123456789", false},
		{"min length", "1234567890", true},
		{"unicode counts runes", "žžžžžžžžžž", true},
		{"max bytes", strings.Repeat("a", auth.MaxPasswordLen), true},
		{"too long", strings.Repeat("a", auth.MaxPasswordLen+1), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := auth.ValidatePassword(tt.pw); (err == nil) != tt.ok {
				t.Fatalf("ValidatePassword() = %v, want ok=%v", err, tt.ok)
			}
		})
	}
}

func TestTokenAndID(t *testing.T) {
	tok, id, err := auth.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(tok)
	if err != nil || len(raw) != 32 {
		t.Fatalf("token must be 32 bytes of base64url, got %d bytes, err %v", len(raw), err)
	}
	if len(id) != 32 || string(id) != string(auth.TokenID(tok)) {
		t.Fatal("id must be sha256(token)")
	}
	if string(id) == tok {
		t.Fatal("id must differ from the token")
	}
	tok2, _, _ := auth.NewToken()
	if tok == tok2 {
		t.Fatal("tokens must be random")
	}
}

func TestLimiter(t *testing.T) {
	fc := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	l := auth.NewLimiter(fc, 5)
	for i := range 5 {
		if !l.Allow("a") {
			t.Fatalf("attempt %d must be allowed", i+1)
		}
	}
	if l.Allow("a") {
		t.Fatal("6th attempt must be denied")
	}
	if !l.Allow("b") {
		t.Fatal("other key must not be affected")
	}
	fc.Advance(13 * time.Second) // one token refills every 12s
	if !l.Allow("a") {
		t.Fatal("a token must refill after 12s")
	}
	if l.Allow("a") {
		t.Fatal("only one token must have refilled")
	}
}

func TestLimiterSweepsIdleKeys(t *testing.T) {
	fc := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	l := auth.NewLimiter(fc, 5)
	for _, k := range []string{"a", "b", "c"} {
		l.Allow(k)
	}
	fc.Advance(15 * time.Minute)
	l.Allow("d")
	if got := l.Len(); got != 1 {
		t.Fatalf("Len() = %d, want 1 after sweep", got)
	}
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		name, peer, xff string
		trust           bool
		want            string
	}{
		{"peer", "192.0.2.7:5555", "", false, "192.0.2.7"},
		{"xff ignored when not trusted", "192.0.2.7:5555", "203.0.113.9", false, "192.0.2.7"},
		{"xff last entry when trusted", "10.0.0.1:1", "1.2.3.4, 203.0.113.9", true, "203.0.113.9"},
		{"bad xff falls back to peer", "10.0.0.1:1", "garbage", true, "10.0.0.1"},
		{"ipv6", "[2001:db8::1]:443", "", false, "2001:db8::1"},
		{"empty", "", "", false, "invalid IP"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := auth.ClientIP(tt.peer, tt.xff, tt.trust).String(); got != tt.want {
				t.Fatalf("ClientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}
