package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"connectrpc.com/connect/v2"

	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
)

type ctxKey struct{}

// WithPrincipal returns a context that carries p. The interceptor calls it; tests may too.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// PrincipalFromContext returns the authenticated user and session of the request.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

// UserFromContext returns the authenticated user. It reports false in public procedures.
func UserFromContext(ctx context.Context) (sqlc.User, bool) {
	p, ok := PrincipalFromContext(ctx)
	return p.User, ok
}

// RequireUser is UserFromContext for handlers: it returns an Unauthenticated error when the
// request has no user. Handlers of non-public procedures never see that error in practice.
func RequireUser(ctx context.Context) (sqlc.User, error) {
	u, ok := UserFromContext(ctx)
	if !ok {
		return sqlc.User{}, ErrUnauthenticated
	}
	return u, nil
}

// ErrUnauthenticated is the error clients get when there is no valid session.
var ErrUnauthenticated = connect.NewError(connect.CodeUnauthenticated, "authentication required")

// NewInterceptor returns the server interceptor that reads the session cookie, loads the
// session and the user and puts them in the context. Procedures in public are skipped:
// they run without a user. All other procedures fail with Unauthenticated without a valid
// session. When a cookie was sent but is not valid, the response asks the browser to delete it.
func NewInterceptor(m *Manager, logger *slog.Logger, public ...string) connect.ServerInterceptor {
	isPublic := make(map[string]struct{}, len(public))
	for _, p := range public {
		isPublic[p] = struct{}{}
	}
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			if _, ok := isPublic[spec.Procedure]; ok {
				return next(ctx, spec, stream)
			}
			info, ok := connect.CallInfoForServerContext(ctx)
			if !ok {
				return ErrUnauthenticated
			}
			// Reuse net/http cookie parsing.
			req := http.Request{Header: http.Header{"Cookie": info.RequestHeader().Values("Cookie")}}
			c, err := req.Cookie(CookieName)
			if err != nil {
				return ErrUnauthenticated
			}
			p, err := m.Validate(ctx, c.Value)
			switch {
			case err == nil:
				return next(WithPrincipal(ctx, p), spec, stream)
			case errors.Is(err, ErrNoSession):
				info.ResponseHeader().Add("Set-Cookie", m.ClearCookie().String())
				return ErrUnauthenticated
			default:
				logger.ErrorContext(ctx, "session lookup failed", "procedure", spec.Procedure, "error", err)
				return connect.NewError(connect.CodeInternal, "internal error").WithCause(err)
			}
		}
	}
}
