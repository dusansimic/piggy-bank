// Package auth holds password hashing, session tokens, session lifetime rules, the login
// rate limiter and the Connect interceptor that authenticates requests.
package auth

import (
	"errors"
	"fmt"
	"sync"
	"unicode/utf8"

	"github.com/alexedwards/argon2id"
)

// Argon2id parameters: m = 64 MiB, t = 3, p = 2.
var argonParams = &argon2id.Params{
	Memory:      64 * 1024,
	Iterations:  3,
	Parallelism: 2,
	SaltLength:  16,
	KeyLength:   32,
}

// Password length limits (in characters and bytes).
const (
	MinPasswordLen = 10
	MaxPasswordLen = 256 // bytes; also the longest password Login accepts before hashing
)

// ErrWeakPassword is returned by ValidatePassword. Its text is safe to show to a client.
var ErrWeakPassword = fmt.Errorf("password must have at least %d characters and at most %d bytes", MinPasswordLen, MaxPasswordLen)

// ValidatePassword checks the password policy.
func ValidatePassword(pw string) error {
	if len(pw) > MaxPasswordLen || utf8.RuneCountInString(pw) < MinPasswordLen {
		return ErrWeakPassword
	}
	return nil
}

// HashPassword returns a PHC string (argon2id).
func HashPassword(pw string) (string, error) {
	return argon2id.CreateHash(pw, argonParams)
}

// VerifyPassword compares pw with a PHC hash in constant time.
func VerifyPassword(pw, hash string) (bool, error) {
	return argon2id.ComparePasswordAndHash(pw, hash)
}

var (
	dummyOnce sync.Once
	dummyHash string
	errDummy  error
)

// DummyVerify spends the same time as VerifyPassword. Call it when the user does not exist
// (or has no password), so response time does not show which usernames exist.
func DummyVerify(pw string) error {
	dummyOnce.Do(func() { dummyHash, errDummy = HashPassword("dummy-password-for-timing") })
	if errDummy != nil {
		return errors.Join(errors.New("dummy hash"), errDummy)
	}
	_, err := VerifyPassword(pw, dummyHash)
	return err
}
