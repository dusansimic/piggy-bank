package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
)

// tokenBytes is the number of random bytes in a session token (256 bits).
const tokenBytes = 32

// NewToken returns a new random session token (base64url, no padding) and its database id.
// Only the id is stored. The token goes to the client in the cookie.
func NewToken() (token string, id []byte, err error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", nil, fmt.Errorf("read random bytes: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, TokenID(token), nil
}

// TokenID returns the session id for a token: sha256(token).
func TokenID(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
