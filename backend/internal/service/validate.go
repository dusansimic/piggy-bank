package service

import (
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	"github.com/dusansimic/piggy-bank/backend/internal/money"
	"github.com/dusansimic/piggy-bank/backend/internal/period"
)

// Limits of the API (plan sections 7 and 10).
const (
	maxNameLen        = 100
	maxDescriptionLen = 200
	maxNoteLen        = 1000
	maxAdjustNoteLen  = 500
	maxColorLen       = 32
	maxExpenseLines   = 50
	maxAllocItems     = 100
	maxOpeningNames   = 50

	defaultPageSize = 50
	maxPageSize     = 200
)

// parseUUID parses an ID of the request. A bad value is an InvalidArgument for the field.
func parseUUID(field, s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, InvalidArgument(field, "must be a valid UUID")
	}
	return id, nil
}

// optionalUUID parses an optional ID: "" gives an invalid NullUUID.
func optionalUUID(field, s string) (uuid.NullUUID, error) {
	if s == "" {
		return uuid.NullUUID{}, nil
	}
	id, err := parseUUID(field, s)
	if err != nil {
		return uuid.NullUUID{}, err
	}
	return uuid.NullUUID{UUID: id, Valid: true}, nil
}

// parseDate parses a required "YYYY-MM-DD" value.
func parseDate(field, s string) (period.Date, error) {
	d, err := period.ParseDate(s)
	if err != nil || !d.IsValid() {
		return period.Date{}, InvalidArgument(field, `must be a date in the form "YYYY-MM-DD"`)
	}
	return d, nil
}

// dateOrDefault parses a date. An empty value gives def (today in the user time zone).
func dateOrDefault(field, s string, def period.Date) (period.Date, error) {
	if s == "" {
		return def, nil
	}
	return parseDate(field, s)
}

// optionalDate parses an optional date: "" gives an invalid pgtype.Date.
func optionalDate(field, s string) (pgtype.Date, error) {
	if s == "" {
		return pgtype.Date{}, nil
	}
	d, err := parseDate(field, s)
	if err != nil {
		return pgtype.Date{}, err
	}
	return pgDate(d), nil
}

// dateRange parses an optional inclusive date range.
func dateRange(fromField, from, toField, to string) (pgtype.Date, pgtype.Date, error) {
	f, err := optionalDate(fromField, from)
	if err != nil {
		return pgtype.Date{}, pgtype.Date{}, err
	}
	t, err := optionalDate(toField, to)
	if err != nil {
		return pgtype.Date{}, pgtype.Date{}, err
	}
	if f.Valid && t.Valid && f.Time.After(t.Time) {
		return pgtype.Date{}, pgtype.Date{}, InvalidArgument(fromField, "must not be after "+toField)
	}
	return f, t, nil
}

func pgDate(d period.Date) pgtype.Date { return pgtype.Date{Time: d.Time(), Valid: true} }

// dateString formats a database date as "YYYY-MM-DD". An invalid (NULL) date gives "".
func dateString(d pgtype.Date) string {
	if !d.Valid {
		return ""
	}
	return period.FromTime(d.Time).String()
}

// userToday returns today in the time zone of the user.
func userToday(u sqlc.User, c Clock) period.Date {
	return period.Today(c.Now(), userLocation(u))
}

func userLocation(u sqlc.User) *time.Location {
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// requireText trims s and checks 1..max characters (runes).
func requireText(field, s string, maxLen int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", InvalidArgument(field, "is required")
	}
	if utf8.RuneCountInString(s) > maxLen {
		return "", InvalidArgumentf(field, "must have at most %d characters", maxLen)
	}
	return s, nil
}

// optionalText trims s and checks at most max characters (runes).
func optionalText(field, s string, maxLen int) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxLen {
		return "", InvalidArgumentf(field, "must have at most %d characters", maxLen)
	}
	return s, nil
}

// checkPositiveAmount checks 0 < amount <= money.MaxAmount.
func checkPositiveAmount(field string, amount int64) error {
	if amount <= 0 {
		return InvalidArgument(field, "must be greater than 0")
	}
	if err := money.CheckAmount(amount); err != nil {
		return InvalidArgumentf(field, "must be at most %d", money.MaxAmount)
	}
	return nil
}

// pageSize validates the page_size of a list request: 0 = default, otherwise 1..200.
func pageSize(n int32) (int32, error) {
	switch {
	case n == 0:
		return defaultPageSize, nil
	case n < 0 || n > maxPageSize:
		return 0, InvalidArgumentf("page_size", "must be between 1 and %d", maxPageSize)
	}
	return n, nil
}

// pageCursor is the position after the last row of a page: keyset (date, id).
type pageCursor struct {
	Date pgtype.Date
	ID   uuid.NullUUID
}

// encodePageToken makes the opaque next_page_token: base64url of "YYYY-MM-DD|uuid".
func encodePageToken(d pgtype.Date, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(dateString(d) + "|" + id.String()))
}

// decodePageToken parses a page token. An empty token gives an empty cursor (first page).
func decodePageToken(token string) (pageCursor, error) {
	if token == "" {
		return pageCursor{}, nil
	}
	bad := InvalidArgument("page_token", "is not valid")
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return pageCursor{}, bad
	}
	date, idStr, ok := strings.Cut(string(raw), "|")
	if !ok {
		return pageCursor{}, bad
	}
	d, err := period.ParseDate(date)
	if err != nil || !d.IsValid() {
		return pageCursor{}, bad
	}
	id, err := uuid.Parse(idStr)
	if err != nil {
		return pageCursor{}, bad
	}
	return pageCursor{Date: pgDate(d), ID: uuid.NullUUID{UUID: id, Valid: true}}, nil
}

// isUniqueViolation reports whether err is a Postgres unique violation of the named constraint.
func isUniqueViolation(err error, constraint string) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}

// isForeignKeyViolation reports whether err is a Postgres foreign key violation.
func isForeignKeyViolation(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pgErr.Code == "23503"
}

// notFoundField is NotFound with a field path in the message, for IDs inside lists.
func notFoundField(field, what string) *connect.Error {
	return connect.NewError(connect.CodeNotFound, field+": "+what+" not found")
}
