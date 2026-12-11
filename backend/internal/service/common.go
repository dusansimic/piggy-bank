package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"connectrpc.com/connect/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/dusansimic/piggy-bank/backend/internal/clock"
)

// Clock is the time source of a service. Production uses clock.System; tests use clock.Fake.
type Clock = clock.Clock

// Error helpers. Only *connect.Error messages reach clients (connect-go v2), so every message
// built here is public: never put secrets or SQL text in it. Handlers return these directly
// or pass any other error through MapError.

// InvalidArgument returns an InvalidArgument error with the field path in the message,
// for example InvalidArgument("lines[2].amount_minor", "must be greater than 0")
// gives "lines[2].amount_minor: must be greater than 0".
func InvalidArgument(field, msg string) *connect.Error {
	return connect.NewError(connect.CodeInvalidArgument, field+": "+msg)
}

// InvalidArgumentf is InvalidArgument with a formatted message.
func InvalidArgumentf(field, format string, args ...any) *connect.Error {
	return InvalidArgument(field, fmt.Sprintf(format, args...))
}

// NotFound returns a NotFound error. Use it also for objects of other users, so IDs of other
// users cannot be probed. what is a noun such as "account".
func NotFound(what string) *connect.Error {
	return connect.NewError(connect.CodeNotFound, what+" not found")
}

// FailedPrecondition returns a FailedPrecondition error (state of the object forbids the action).
func FailedPrecondition(msg string) *connect.Error {
	return connect.NewError(connect.CodeFailedPrecondition, msg)
}

// PermissionDenied returns a PermissionDenied error.
func PermissionDenied(msg string) *connect.Error {
	return connect.NewError(connect.CodePermissionDenied, msg)
}

// MapError converts any error from a service or from the database layer to a *connect.Error.
//
//   - *connect.Error (also wrapped): returned as is.
//   - pgx.ErrNoRows: NotFound.
//   - Postgres unique violation: AlreadyExists. Foreign key violation: FailedPrecondition.
//     Check violation: InvalidArgument. Serialization failure or deadlock: Aborted.
//   - context cancel / deadline: Canceled / DeadlineExceeded.
//   - everything else: Internal with a fixed message. The original error is the cause (it is
//     logged by the logging interceptor and never sent to the client).
//
// MapError(nil) is nil. Use it as: return nil, MapError(err).
func MapError(err error) error {
	if err == nil {
		return nil
	}
	if cerr, ok := errors.AsType[*connect.Error](err); ok {
		return cerr
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return connect.NewError(connect.CodeNotFound, "not found").WithCause(err)
	}
	if errors.Is(err, context.Canceled) {
		return connect.NewError(connect.CodeCanceled, "request canceled").WithCause(err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return connect.NewError(connect.CodeDeadlineExceeded, "deadline exceeded").WithCause(err)
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pgErr.Code {
		case "23505":
			return connect.NewError(connect.CodeAlreadyExists, "already exists").WithCause(err)
		case "23503":
			return connect.NewError(connect.CodeFailedPrecondition, "object is still in use or does not exist").WithCause(err)
		case "23514", "22P02", "22003":
			return connect.NewError(connect.CodeInvalidArgument, "invalid value").WithCause(err)
		case "40001", "40P01":
			return connect.NewError(connect.CodeAborted, "conflict, try again").WithCause(err)
		}
	}
	return connect.NewError(connect.CodeInternal, "internal error").WithCause(err)
}

// NewLoggingInterceptor logs every RPC (procedure, code, duration). Internal errors are logged
// at error level together with their cause. Request and response messages are never logged,
// because they can hold passwords.
func NewLoggingInterceptor(logger *slog.Logger, c Clock) connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			start := c.Now()
			err := next(ctx, spec, stream)
			attrs := []any{"procedure", spec.Procedure, "duration", c.Now().Sub(start)}
			if err == nil {
				logger.DebugContext(ctx, "rpc", attrs...)
				return nil
			}
			code := connect.CodeOf(err)
			attrs = append(attrs, "code", code.String())
			switch code {
			case connect.CodeInternal, connect.CodeUnknown:
				attrs = append(attrs, "error", err.Error())
				logger.ErrorContext(ctx, "rpc failed", attrs...)
			default:
				logger.InfoContext(ctx, "rpc", attrs...)
			}
			return err
		}
	}
}

// SetCookie adds a Set-Cookie header to the response of the current RPC. Build the value with
// (*http.Cookie).String(), or use auth.Manager.Cookie / ClearCookie for the session cookie.
func SetCookie(ctx context.Context, cookie *http.Cookie) {
	if info, ok := connect.CallInfoForServerContext(ctx); ok {
		info.ResponseHeader().Add("Set-Cookie", cookie.String())
	}
}
