package service

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
)

const (
	loginAttemptsPerMinute = 5
	// maxLoginUsernameLen and the password cap keep Login cheap for junk input.
	maxLoginUsernameLen = 256
	invalidLoginMessage = "invalid username or password"
)

// AuthService implements piggybankv1connect.AuthServiceHandler.
type AuthService struct {
	piggybankv1connect.UnimplementedAuthServiceHandler

	store      *db.Store
	sessions   *auth.Manager
	clock      Clock
	providers  *oauth.Registry
	trustProxy bool

	ipLimiter       *auth.Limiter // Login attempts per client IP
	userLimiter     *auth.Limiter // Login attempts per username
	passwordLimiter *auth.Limiter // current-password checks in ChangePassword, per user id
}

// AuthDeps are the dependencies of AuthService.
type AuthDeps struct {
	Store      *db.Store
	Sessions   *auth.Manager
	Clock      Clock
	Providers  *oauth.Registry // enabled OAuth providers; may be nil
	TrustProxy bool            // use X-Forwarded-For (TRUST_PROXY)
}

// NewAuthService returns the AuthService.
func NewAuthService(d AuthDeps) *AuthService {
	return &AuthService{
		store: d.Store, sessions: d.Sessions, clock: d.Clock, providers: d.Providers, trustProxy: d.TrustProxy,
		ipLimiter:       auth.NewLimiter(d.Clock, loginAttemptsPerMinute),
		userLimiter:     auth.NewLimiter(d.Clock, loginAttemptsPerMinute),
		passwordLimiter: auth.NewLimiter(d.Clock, loginAttemptsPerMinute),
	}
}

// ListAuthProviders returns the enabled OAuth providers. Public.
func (s *AuthService) ListAuthProviders(context.Context, *piggybankv1.ListAuthProvidersRequest) (*piggybankv1.ListAuthProvidersResponse, error) {
	res := &piggybankv1.ListAuthProvidersResponse{}
	for _, p := range s.providers.List() {
		res.Providers = append(res.Providers, &piggybankv1.AuthProvider{Name: p.Name(), DisplayName: p.DisplayName()})
	}
	return res, nil
}

// Login checks the password and sets the session cookie. Public.
func (s *AuthService) Login(ctx context.Context, req *piggybankv1.LoginRequest) (*piggybankv1.LoginResponse, error) {
	info, _ := connect.CallInfoForServerContext(ctx)
	ip, ua := s.requestOrigin(info)

	username := strings.TrimSpace(req.GetUsername())
	pw := req.GetPassword()

	// Count every attempt against both buckets (do not short-circuit).
	okIP := s.ipLimiter.Allow(ip.String())
	okUser := s.userLimiter.Allow(strings.ToLower(username))
	if !okIP || !okUser {
		return nil, connect.NewError(connect.CodeResourceExhausted, "too many login attempts, try again later")
	}
	if username == "" || len(username) > maxLoginUsernameLen || len(pw) > auth.MaxPasswordLen {
		_ = auth.DummyVerify(pw[:min(len(pw), auth.MaxPasswordLen)])
		return nil, connect.NewError(connect.CodeUnauthenticated, invalidLoginMessage)
	}

	user, err := s.store.GetUserByUsername(ctx, username)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Same work as for a real user, so timing does not reveal which usernames exist.
		_ = auth.DummyVerify(pw)
		return nil, connect.NewError(connect.CodeUnauthenticated, invalidLoginMessage)
	case err != nil:
		return nil, MapError(err)
	}
	if !user.PasswordHash.Valid { // OAuth-only user
		_ = auth.DummyVerify(pw)
		return nil, connect.NewError(connect.CodeUnauthenticated, invalidLoginMessage)
	}
	match, err := auth.VerifyPassword(pw, user.PasswordHash.String)
	if err != nil {
		return nil, MapError(err)
	}
	if !match {
		return nil, connect.NewError(connect.CodeUnauthenticated, invalidLoginMessage)
	}

	token, sess, err := s.sessions.Create(ctx, user.ID, ua, ip)
	if err != nil {
		return nil, MapError(err)
	}
	SetCookie(ctx, s.sessions.Cookie(token, sess))
	return &piggybankv1.LoginResponse{User: UserToProto(user)}, nil
}

// Logout deletes the current session and clears the cookie.
func (s *AuthService) Logout(ctx context.Context, _ *piggybankv1.LogoutRequest) (*piggybankv1.LogoutResponse, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return nil, auth.ErrUnauthenticated
	}
	if _, err := s.sessions.Delete(ctx, p.Session.ID); err != nil {
		return nil, MapError(err)
	}
	SetCookie(ctx, s.sessions.ClearCookie())
	return &piggybankv1.LogoutResponse{}, nil
}

// GetMe returns the current user.
func (s *AuthService) GetMe(ctx context.Context, _ *piggybankv1.GetMeRequest) (*piggybankv1.GetMeResponse, error) {
	u, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	return &piggybankv1.GetMeResponse{User: UserToProto(u)}, nil
}

// ChangePassword changes the password, or sets the first one for an OAuth-only user.
// All other sessions of the user are revoked.
func (s *AuthService) ChangePassword(ctx context.Context, req *piggybankv1.ChangePasswordRequest) (*piggybankv1.ChangePasswordResponse, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return nil, auth.ErrUnauthenticated
	}
	if err := auth.ValidatePassword(req.GetNewPassword()); err != nil {
		return nil, InvalidArgument("new_password", err.Error())
	}
	if p.User.PasswordHash.Valid {
		// Someone with a stolen session must not be able to guess the current password at full speed.
		if !s.passwordLimiter.Allow(p.User.ID.String()) {
			return nil, connect.NewError(connect.CodeResourceExhausted, "too many attempts, try again later")
		}
		if len(req.GetCurrentPassword()) > auth.MaxPasswordLen {
			return nil, PermissionDenied("current password is wrong")
		}
		match, err := auth.VerifyPassword(req.GetCurrentPassword(), p.User.PasswordHash.String)
		if err != nil {
			return nil, MapError(err)
		}
		if !match {
			return nil, PermissionDenied("current password is wrong")
		}
	}
	hash, err := auth.HashPassword(req.GetNewPassword())
	if err != nil {
		return nil, MapError(err)
	}
	var user sqlc.User
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		if _, err := q.SetUserPassword(ctx, sqlc.SetUserPasswordParams{ID: p.User.ID, PasswordHash: pgText(hash)}); err != nil {
			return err
		}
		if _, err := q.DeleteOtherSessionsByUser(ctx, sqlc.DeleteOtherSessionsByUserParams{UserID: p.User.ID, KeepID: p.Session.ID}); err != nil {
			return err
		}
		user, err = q.GetUserByID(ctx, p.User.ID)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.ChangePasswordResponse{User: UserToProto(user)}, nil
}

// UpdateSettings changes the time zone and the week start.
func (s *AuthService) UpdateSettings(ctx context.Context, req *piggybankv1.UpdateSettingsRequest) (*piggybankv1.UpdateSettingsResponse, error) {
	u, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := ValidateTimezone(req.GetTimezone()); err != nil {
		return nil, InvalidArgument("timezone", err.Error())
	}
	if req.GetWeekStart() < 0 || req.GetWeekStart() > 6 {
		return nil, InvalidArgument("week_start", "must be between 0 (Sunday) and 6 (Saturday)")
	}
	updated, err := s.store.UpdateUserSettings(ctx, sqlc.UpdateUserSettingsParams{
		ID: u.ID, Timezone: req.GetTimezone(), WeekStart: int16(req.GetWeekStart()), //nolint:gosec // range 0..6 checked above
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.UpdateSettingsResponse{User: UserToProto(updated)}, nil
}

// ValidateTimezone checks that name is a loadable IANA time zone name.
// It rejects "" and "Local". The binary embeds the tz database (time/tzdata).
func ValidateTimezone(name string) error {
	if name == "" || name == "Local" || len(name) > 64 {
		return errors.New("must be an IANA time zone name such as Europe/Belgrade")
	}
	if _, err := time.LoadLocation(name); err != nil {
		return errors.New("unknown time zone; use an IANA name such as Europe/Belgrade")
	}
	return nil
}

// ListMySessions returns all sessions of the current user.
func (s *AuthService) ListMySessions(ctx context.Context, _ *piggybankv1.ListMySessionsRequest) (*piggybankv1.ListMySessionsResponse, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return nil, auth.ErrUnauthenticated
	}
	rows, err := s.store.ListSessionsByUser(ctx, p.User.ID)
	if err != nil {
		return nil, MapError(err)
	}
	res := &piggybankv1.ListMySessionsResponse{}
	for _, r := range rows {
		res.Sessions = append(res.Sessions, sessionToProto(r, "", p.Session.ID))
	}
	return res, nil
}

// RevokeMySession deletes one session of the current user. It can delete the current one too.
func (s *AuthService) RevokeMySession(ctx context.Context, req *piggybankv1.RevokeMySessionRequest) (*piggybankv1.RevokeMySessionResponse, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return nil, auth.ErrUnauthenticated
	}
	id, ok := parseSessionID(req.GetSessionId())
	if !ok {
		return nil, NotFound("session")
	}
	n, err := s.store.DeleteSessionForUser(ctx, sqlc.DeleteSessionForUserParams{ID: id, UserID: p.User.ID})
	if err != nil {
		return nil, MapError(err)
	}
	if n == 0 {
		return nil, NotFound("session")
	}
	if string(id) == string(p.Session.ID) {
		SetCookie(ctx, s.sessions.ClearCookie())
	}
	return &piggybankv1.RevokeMySessionResponse{}, nil
}

// ListMyIdentities returns one entry per enabled provider with the link state.
func (s *AuthService) ListMyIdentities(ctx context.Context, _ *piggybankv1.ListMyIdentitiesRequest) (*piggybankv1.ListMyIdentitiesResponse, error) {
	u, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.store.ListIdentitiesByUser(ctx, u.ID)
	if err != nil {
		return nil, MapError(err)
	}
	res := &piggybankv1.ListMyIdentitiesResponse{}
	for _, p := range s.providers.List() {
		out := &piggybankv1.Identity{Provider: p.Name(), DisplayName: p.DisplayName()}
		if i := slices.IndexFunc(rows, func(r sqlc.UserIdentity) bool { return r.Provider == p.Name() }); i >= 0 {
			r := rows[i]
			out.Email = r.Email.String
			// A pending invite (no provider user id yet) is not a linked account.
			if r.ProviderUserID.Valid {
				out.Id = r.ID.String()
				out.Linked = true
				out.LastLoginAt = tsOrNil(r.LastLoginAt.Time, r.LastLoginAt.Valid)
			}
		}
		res.Identities = append(res.Identities, out)
	}
	return res, nil
}

// UnlinkIdentity removes a linked identity. It is rejected when it would leave the user
// without any way to log in (no password and no other linked identity).
func (s *AuthService) UnlinkIdentity(ctx context.Context, req *piggybankv1.UnlinkIdentityRequest) (*piggybankv1.UnlinkIdentityResponse, error) {
	u, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.GetIdentityId())
	if err != nil {
		return nil, NotFound("identity")
	}
	// Serializable: two parallel unlinks must not both pass the "last method" check.
	err = s.store.InTxOpts(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable}, func(q *sqlc.Queries) error {
		user, err := q.GetUserByID(ctx, u.ID)
		if err != nil {
			return err
		}
		rows, err := q.ListIdentitiesByUser(ctx, u.ID)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(rows, func(r sqlc.UserIdentity) bool { return r.ID == id }) {
			return NotFound("identity")
		}
		if !user.PasswordHash.Valid {
			others := 0
			for _, r := range rows {
				if r.ID != id && r.ProviderUserID.Valid {
					others++
				}
			}
			if others == 0 {
				return FailedPrecondition("this is your last way to log in: set a password or link another account first")
			}
		}
		_, err = q.DeleteIdentity(ctx, sqlc.DeleteIdentityParams{ID: id, UserID: u.ID})
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.UnlinkIdentityResponse{}, nil
}

// requestOrigin returns the client IP and the User-Agent of the request.
func (s *AuthService) requestOrigin(info *connect.CallInfo) (netip.Addr, string) {
	if info == nil {
		return netip.Addr{}, ""
	}
	return auth.ClientIP(info.PeerAddr, info.RequestHeader().Get("X-Forwarded-For"), s.trustProxy),
		info.RequestHeader().Get("User-Agent")
}
