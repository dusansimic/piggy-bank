package secret_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/dusansimic/piggy-bank/backend/internal/secret"
)

func newBox(t *testing.T, fill byte) *secret.Box {
	t.Helper()
	b, err := secret.NewBox(bytes.Repeat([]byte{fill}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRoundTrip(t *testing.T) {
	b := newBox(t, 1)
	enc, err := b.Seal([]byte("s3cret"), []byte("auth_providers:x"))
	if err != nil {
		t.Fatal(err)
	}
	if enc[0] != 0x01 || bytes.Contains(enc, []byte("s3cret")) {
		t.Fatalf("bad format: %x", enc)
	}
	got, err := b.Open(enc, []byte("auth_providers:x"))
	if err != nil || string(got) != "s3cret" {
		t.Fatalf("Open() = %q, %v", got, err)
	}
}

func TestOpenFails(t *testing.T) {
	b := newBox(t, 1)
	aad := []byte("auth_providers:x")
	enc, err := b.Seal([]byte("s3cret"), aad)
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Clone(enc)
	tampered[len(tampered)-1] ^= 1
	badVersion := bytes.Clone(enc)
	badVersion[0] = 0x02

	tests := []struct {
		name string
		box  *secret.Box
		enc  []byte
		aad  []byte
	}{
		{"tampered byte", b, tampered, aad},
		{"wrong aad", b, enc, []byte("auth_providers:y")},
		{"wrong key", newBox(t, 2), enc, aad},
		{"unknown version", b, badVersion, aad},
		{"too short", b, enc[:10], aad},
		{"empty", b, nil, aad},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.box.Open(tt.enc, tt.aad); !errors.Is(err, secret.ErrOpen) {
				t.Fatalf("Open() error = %v", err)
			}
		})
	}
}

func TestSealsDiffer(t *testing.T) {
	b := newBox(t, 1)
	a1, _ := b.Seal([]byte("same"), nil)
	a2, _ := b.Seal([]byte("same"), nil)
	if bytes.Equal(a1, a2) {
		t.Fatal("two seals of the same text must differ")
	}
}

func TestShortKey(t *testing.T) {
	if _, err := secret.NewBox(make([]byte, 31)); err == nil {
		t.Fatal("expected an error for a short key")
	}
}
