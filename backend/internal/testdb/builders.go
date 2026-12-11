package testdb

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
)

func newID(t testing.TB) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("testdb: uuid: %v", err)
	}
	return id
}

// NewID returns a new UUIDv7.
func NewID(t testing.TB) uuid.UUID { return newID(t) }

// UserOption changes the user NewUser creates.
type UserOption func(*sqlc.CreateUserParams)

// WithUsername sets the username (default: random).
func WithUsername(name string) UserOption {
	return func(p *sqlc.CreateUserParams) { p.Username = name }
}

// WithRole sets the role (default: user).
func WithRole(role sqlc.UserRole) UserOption {
	return func(p *sqlc.CreateUserParams) { p.Role = role }
}

// WithTimezone sets the IANA time zone (default: UTC).
func WithTimezone(tz string) UserOption {
	return func(p *sqlc.CreateUserParams) { p.Timezone = tz }
}

// WithWeekStart sets the first day of week, 0=Sunday (default: 1, Monday).
func WithWeekStart(day int16) UserOption {
	return func(p *sqlc.CreateUserParams) { p.WeekStart = day }
}

// WithPasswordHash sets the password hash (default: NULL, an OAuth-only user).
func WithPasswordHash(hash string) UserOption {
	return func(p *sqlc.CreateUserParams) { p.PasswordHash = pgtype.Text{String: hash, Valid: true} }
}

// NewUser inserts a user.
func NewUser(t testing.TB, s *db.Store, opts ...UserOption) sqlc.User {
	t.Helper()
	id := newID(t)
	p := sqlc.CreateUserParams{
		ID:        id,
		Username:  "user-" + id.String(),
		Role:      sqlc.UserRoleUser,
		Timezone:  "UTC",
		WeekStart: 1,
	}
	for _, o := range opts {
		o(&p)
	}
	u, err := s.CreateUser(context.Background(), p)
	if err != nil {
		t.Fatalf("testdb: create user: %v", err)
	}
	return u
}

// AccountOption changes the account NewAccount creates.
type AccountOption func(*sqlc.CreateAccountParams)

// WithCurrency sets the ISO 4217 code (default: EUR).
func WithCurrency(code string) AccountOption {
	return func(p *sqlc.CreateAccountParams) { p.CurrencyCode = code }
}

// WithAccountName sets the account name (default: random).
func WithAccountName(name string) AccountOption {
	return func(p *sqlc.CreateAccountParams) { p.Name = name }
}

// WithAccountKind sets the account kind (default: cash).
func WithAccountKind(kind sqlc.AccountKind) AccountOption {
	return func(p *sqlc.CreateAccountParams) { p.Kind = kind }
}

// NewAccount inserts an account for the user.
func NewAccount(t testing.TB, s *db.Store, user sqlc.User, opts ...AccountOption) sqlc.Account {
	t.Helper()
	id := newID(t)
	p := sqlc.CreateAccountParams{
		ID:           id,
		UserID:       user.ID,
		Name:         "account-" + id.String(),
		Kind:         sqlc.AccountKindCash,
		CurrencyCode: "EUR",
	}
	for _, o := range opts {
		o(&p)
	}
	a, err := s.CreateAccount(context.Background(), p)
	if err != nil {
		t.Fatalf("testdb: create account: %v", err)
	}
	return a
}

// EnvelopeOption changes the envelope NewEnvelope creates.
type EnvelopeOption func(*sqlc.CreateEnvelopeParams)

// WithEnvelopeName sets the envelope name (default: random).
func WithEnvelopeName(name string) EnvelopeOption {
	return func(p *sqlc.CreateEnvelopeParams) { p.Name = name }
}

// WithSortOrder sets the sort order (default: 0).
func WithSortOrder(n int32) EnvelopeOption {
	return func(p *sqlc.CreateEnvelopeParams) { p.SortOrder = n }
}

// NewEnvelope inserts an envelope in the account (ownership is the account's user).
func NewEnvelope(t testing.TB, s *db.Store, account sqlc.Account, opts ...EnvelopeOption) sqlc.Envelope {
	t.Helper()
	id := newID(t)
	p := sqlc.CreateEnvelopeParams{
		ID:        id,
		AccountID: account.ID,
		UserID:    account.UserID,
		Name:      "envelope-" + id.String(),
		Color:     "slate",
	}
	for _, o := range opts {
		o(&p)
	}
	e, err := s.CreateEnvelope(context.Background(), p)
	if err != nil {
		t.Fatalf("testdb: create envelope: %v", err)
	}
	return e
}
