package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dusansimic/piggy-bank/backend/internal/clock"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
)

// Session lifetime rules.
const (
	// IdleTimeout is how long a session lives without use (sliding).
	IdleTimeout = 30 * 24 * time.Hour
	// AbsoluteMax is the longest life of a session from its creation.
	AbsoluteMax = 180 * 24 * time.Hour
	// TouchInterval is the shortest time between two database updates of one session.
	TouchInterval = time.Hour
)

// CookieName is the name of the session cookie.
const CookieName = "pb_session"

// maxTokenLen is the longest cookie value we try to hash. Real tokens have 43 characters.
const maxTokenLen = 128

// ErrNoSession means the token is missing, unknown or expired.
var ErrNoSession = errors.New("no valid session")

// Principal is the authenticated user and the session of the request.
type Principal struct {
	User    sqlc.User
	Session sqlc.Session
}

// Manager creates, validates and deletes sessions and builds the session cookie.
type Manager struct {
	store  *db.Store
	clock  clock.Clock
	secure bool
}

// NewManager returns a Manager. secure sets the Secure flag of the cookie (COOKIE_SECURE).
func NewManager(store *db.Store, c clock.Clock, secure bool) *Manager {
	return &Manager{store: store, clock: c, secure: secure}
}

// Create stores a new session for the user. It returns the raw token (for the cookie only)
// and the stored row.
func (m *Manager) Create(ctx context.Context, userID uuid.UUID, userAgent string, ip netip.Addr) (string, sqlc.Session, error) {
	token, id, err := NewToken()
	if err != nil {
		return "", sqlc.Session{}, err
	}
	const maxUA = 512
	if len(userAgent) > maxUA {
		userAgent = strings.ToValidUTF8(userAgent[:maxUA], "")
	}
	s, err := m.store.CreateSession(ctx, sqlc.CreateSessionParams{
		ID:        id,
		UserID:    userID,
		ExpiresAt: m.clock.Now().Add(IdleTimeout),
		UserAgent: userAgent,
		Ip:        ip,
	})
	if err != nil {
		return "", sqlc.Session{}, fmt.Errorf("create session: %w", err)
	}
	return token, s, nil
}

// Validate finds the session for a token and applies the lifetime rules. It extends the
// session at most once per TouchInterval, never beyond AbsoluteMax from creation.
// It returns ErrNoSession for a missing, unknown, expired or too old session.
func (m *Manager) Validate(ctx context.Context, token string) (Principal, error) {
	if token == "" || len(token) > maxTokenLen {
		return Principal{}, ErrNoSession
	}
	now := m.clock.Now()
	row, err := m.store.GetSessionWithUser(ctx, sqlc.GetSessionWithUserParams{ID: TokenID(token), Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, ErrNoSession
	}
	if err != nil {
		return Principal{}, fmt.Errorf("get session: %w", err)
	}
	s := row.Session
	hardEnd := s.CreatedAt.Add(AbsoluteMax)
	if !now.Before(hardEnd) {
		_, _ = m.store.DeleteSession(ctx, s.ID) // best effort; cleanup job removes it anyway
		return Principal{}, ErrNoSession
	}
	if now.Sub(s.LastSeenAt) >= TouchInterval {
		expires := now.Add(IdleTimeout)
		if expires.After(hardEnd) {
			expires = hardEnd
		}
		n, err := m.store.TouchSession(ctx, sqlc.TouchSessionParams{ID: s.ID, Now: now, ExpiresAt: expires})
		if err != nil {
			return Principal{}, fmt.Errorf("touch session: %w", err)
		}
		if n == 0 { // revoked between the two queries
			return Principal{}, ErrNoSession
		}
		s.LastSeenAt, s.ExpiresAt = now, expires
	}
	return Principal{User: row.User, Session: s}, nil
}

// ValidateRequest reads the session cookie of r and validates it.
func (m *Manager) ValidateRequest(ctx context.Context, r *http.Request) (Principal, error) {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return Principal{}, ErrNoSession
	}
	return m.Validate(ctx, c.Value)
}

// Delete removes a session by id. It reports whether a row existed.
func (m *Manager) Delete(ctx context.Context, id []byte) (bool, error) {
	n, err := m.store.DeleteSession(ctx, id)
	return n > 0, err
}

// DeleteExpired removes expired sessions. The scheduler (P6) calls it once per hour.
func (m *Manager) DeleteExpired(ctx context.Context) (int64, error) {
	return m.store.DeleteExpiredSessions(ctx, m.clock.Now())
}

// Cookie builds the Set-Cookie value for a new session. The cookie lives as long as the session
// can live at most (AbsoluteMax); the server enforces the idle timeout.
func (m *Manager) Cookie(token string, s sqlc.Session) *http.Cookie {
	return &http.Cookie{ //nolint:gosec // Secure comes from COOKIE_SECURE: it is off for plain-http development
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		Expires:  s.CreatedAt.Add(AbsoluteMax),
		MaxAge:   int(AbsoluteMax / time.Second),
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
	}
}

// ClearCookie builds a Set-Cookie value that deletes the session cookie.
func (m *Manager) ClearCookie() *http.Cookie {
	return &http.Cookie{ //nolint:gosec // Secure comes from COOKIE_SECURE: it is off for plain-http development
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
	}
}
