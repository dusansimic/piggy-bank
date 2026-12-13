package service

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/config"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
)

// This file has the user creation logic that the CLI and the admin API share.

var usernameRE = regexp.MustCompile(`^[A-Za-z0-9._-]{2,64}$`)

// ValidateUsername checks that a username has 2 to 64 characters from A-Z a-z 0-9 . _ -
func ValidateUsername(name string) error {
	if !usernameRE.MatchString(name) {
		return errors.New("must have 2 to 64 characters from A-Z a-z 0-9 . _ -")
	}
	return nil
}

// Errors of ParseInvite and NormalizeInvite.
var (
	// ErrInviteFormat means the spec is not provider:email, or the email has no @.
	ErrInviteFormat = errors.New("use provider:email, for example google:me@example.com")
	// ErrInviteProvider means the provider is not a valid provider name.
	ErrInviteProvider = errors.New("invalid provider name (use the name from OAUTH_<NAME>_CLIENT_ID, lower-case)")
)

// Invite is an OAuth identity that a user can claim with a verified email.
type Invite struct{ Provider, Email string }

// ParseInvite parses "provider:email".
func ParseInvite(spec string) (*Invite, error) {
	provider, email, ok := strings.Cut(spec, ":")
	if !ok {
		return nil, ErrInviteFormat
	}
	return NormalizeInvite(provider, email)
}

// NormalizeInvite lower-cases the provider and the email and checks both.
func NormalizeInvite(provider, email string) (*Invite, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	email = oauth.NormalizeEmail(email)
	if provider == "" || !strings.Contains(email, "@") {
		return nil, ErrInviteFormat
	}
	if !config.ValidProviderName(provider) {
		return nil, ErrInviteProvider
	}
	return &Invite{Provider: provider, Email: email}, nil
}

// CreateInvite adds an identity without provider_user_id. It is filled on the first verified login.
func CreateInvite(ctx context.Context, q *sqlc.Queries, userID uuid.UUID, inv *Invite) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = q.CreateIdentity(ctx, sqlc.CreateIdentityParams{
		ID: id, UserID: userID, Provider: inv.Provider, Email: pgtype.Text{String: inv.Email, Valid: true},
	})
	return err
}

// NewUser is the input of CreateUser. The caller checks the values.
type NewUser struct {
	Username     string
	PasswordHash string // "" = no password
	Role         sqlc.UserRole
	Timezone     string
	WeekStart    int16
	Invite       *Invite // optional
}

// CreateUser makes a user and its invite in one transaction. Errors are the raw database
// errors (for example a unique violation): the caller maps them.
func CreateUser(ctx context.Context, store *db.Store, in NewUser) (sqlc.User, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return sqlc.User{}, err
	}
	var user sqlc.User
	err = store.InTx(ctx, func(q *sqlc.Queries) error {
		var err error
		user, err = q.CreateUser(ctx, sqlc.CreateUserParams{
			ID: id, Username: in.Username, PasswordHash: pgtype.Text{String: in.PasswordHash, Valid: in.PasswordHash != ""},
			Role: in.Role, Timezone: in.Timezone, WeekStart: in.WeekStart,
		})
		if err != nil {
			return err
		}
		if in.Invite != nil {
			return CreateInvite(ctx, q, id, in.Invite)
		}
		return nil
	})
	return user, err
}
