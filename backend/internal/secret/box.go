// Package secret encrypts small secrets (such as OAuth client secrets) before they go into the
// database. It uses AES-256-GCM with a key derived from SECRET_KEY.
//
// Format of a sealed value:
//
//	0x01 || nonce (12 random bytes) || AES-GCM ciphertext with the 16-byte tag
//
// The first byte is the format version. It leaves room for key rotation later. The caller gives
// additional data (AAD), for example the row name, so a value copied to another row does not open.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
)

const (
	version  byte = 0x01
	kdfInfo       = "piggy-bank/auth-provider-secret/v1"
	keyLen        = 32
	minInput      = 32 // shortest raw key material
)

// ErrOpen means the value cannot be opened: wrong key, wrong AAD, damaged or unknown format.
var ErrOpen = errors.New("secret: cannot open value")

// Box seals and opens values with one key.
type Box struct {
	aead cipher.AEAD
}

// NewBox derives the AES key from raw key material (at least 32 bytes) with HKDF-SHA256.
func NewBox(raw []byte) (*Box, error) {
	if len(raw) < minInput {
		return nil, fmt.Errorf("secret: key must have at least %d bytes", minInput)
	}
	key, err := hkdf.Key(sha256.New, raw, nil, kdfInfo, keyLen)
	if err != nil {
		return nil, fmt.Errorf("secret: derive key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	return &Box{aead: aead}, nil
}

// Seal encrypts plain. aad is bound to the result and must be the same in Open.
func (b *Box) Seal(plain, aad []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("secret: nonce: %w", err)
	}
	out := make([]byte, 0, 1+len(nonce)+len(plain)+b.aead.Overhead())
	out = append(out, version)
	out = append(out, nonce...)
	return b.aead.Seal(out, nonce, plain, aad), nil
}

// Open decrypts a value from Seal. It returns ErrOpen when that is not possible.
func (b *Box) Open(enc, aad []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(enc) < 1+n+b.aead.Overhead() || enc[0] != version {
		return nil, ErrOpen
	}
	plain, err := b.aead.Open(nil, enc[1:1+n], enc[1+n:], aad)
	if err != nil {
		return nil, ErrOpen
	}
	return plain, nil
}
