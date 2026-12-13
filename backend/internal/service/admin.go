package service

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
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
	"github.com/dusansimic/piggy-bank/backend/internal/idp"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
)

// adminSessionLimit caps the admin session list (the API has no paging yet).
const adminSessionLimit = 1000

// AdminService implements piggybankv1connect.AdminServiceHandler. Every method needs role admin.
type AdminService struct {
	piggybankv1connect.UnimplementedAdminServiceHandler
	store     *db.Store
	idp       *idp.Manager
	providers *oauth.Registry
	origin    string
	client    *http.Client
}

// AdminDeps are the dependencies of the AdminService.
type AdminDeps struct {
	Store *db.Store
	// IDP loads the identity providers. May be nil (then providers cannot be managed).
	IDP *idp.Manager
	// Providers is the registry of the enabled providers. Invites are checked against it.
	Providers *oauth.Registry
	// PublicOrigin is PUBLIC_URL without a path. It is the base of callback URLs.
	PublicOrigin string
	// HTTPClient is for the identity provider test. The default has a 10 second timeout.
	HTTPClient *http.Client
}

// NewAdminService returns the AdminService.
func NewAdminService(d AdminDeps) *AdminService {
	if d.HTTPClient == nil {
		d.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &AdminService{store: d.Store, idp: d.IDP, providers: d.Providers, origin: d.PublicOrigin, client: d.HTTPClient}
}

// audit logs a successful admin change. It never gets secrets or passwords.
func audit(ctx context.Context, actor sqlc.User, action, target string) {
	slog.InfoContext(ctx, "admin action", "action", action, "actor_id", actor.ID.String(), "target", target)
}

// RequireAdmin returns the user when it has role admin, else Unauthenticated / PermissionDenied.
// Other services with admin-only methods can use it too.
func RequireAdmin(ctx context.Context) (sqlc.User, error) {
	u, err := auth.RequireUser(ctx)
	if err != nil {
		return sqlc.User{}, err
	}
	if u.Role != sqlc.UserRoleAdmin {
		return sqlc.User{}, PermissionDenied("admin role required")
	}
	return u, nil
}

// ListUsers returns all users.
func (a *AdminService) ListUsers(ctx context.Context, _ *piggybankv1.ListUsersRequest) (*piggybankv1.ListUsersResponse, error) {
	if _, err := RequireAdmin(ctx); err != nil {
		return nil, err
	}
	users, err := a.store.ListUsers(ctx)
	if err != nil {
		return nil, MapError(err)
	}
	res := &piggybankv1.ListUsersResponse{}
	for _, u := range users {
		res.Users = append(res.Users, UserToProto(u))
	}
	return res, nil
}

// ListSessions returns sessions of all users, or of one user.
func (a *AdminService) ListSessions(ctx context.Context, req *piggybankv1.ListSessionsRequest) (*piggybankv1.ListSessionsResponse, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return nil, auth.ErrUnauthenticated
	}
	if _, err := RequireAdmin(ctx); err != nil {
		return nil, err
	}
	var filter uuid.NullUUID
	if req.GetUserId() != "" {
		id, err := uuid.Parse(req.GetUserId())
		if err != nil {
			return nil, InvalidArgument("user_id", "must be a UUID")
		}
		filter = uuid.NullUUID{UUID: id, Valid: true}
	}
	rows, err := a.store.ListSessions(ctx, sqlc.ListSessionsParams{UserID: filter, PageSize: adminSessionLimit})
	if err != nil {
		return nil, MapError(err)
	}
	res := &piggybankv1.ListSessionsResponse{}
	for _, r := range rows {
		res.Sessions = append(res.Sessions, sessionToProto(r.Session, r.Username, p.Session.ID))
	}
	return res, nil
}

// RevokeSession deletes any session. The owner is logged out on the next request.
func (a *AdminService) RevokeSession(ctx context.Context, req *piggybankv1.RevokeSessionRequest) (*piggybankv1.RevokeSessionResponse, error) {
	if _, err := RequireAdmin(ctx); err != nil {
		return nil, err
	}
	id, ok := parseSessionID(req.GetSessionId())
	if !ok {
		return nil, NotFound("session")
	}
	n, err := a.store.DeleteSession(ctx, id)
	if err != nil {
		return nil, MapError(err)
	}
	if n == 0 {
		return nil, NotFound("session")
	}
	return &piggybankv1.RevokeSessionResponse{}, nil
}

// checkInvite normalizes an invite of a request. The provider must be enabled and loaded.
func (a *AdminService) checkInvite(field string, in *piggybankv1.IdentityInvite) (*Invite, error) {
	inv, err := NormalizeInvite(in.GetProvider(), in.GetEmail())
	switch {
	case errors.Is(err, ErrInviteProvider):
		return nil, InvalidArgument(field+".provider", "is not a valid provider name")
	case err != nil && strings.TrimSpace(in.GetProvider()) == "":
		return nil, InvalidArgument(field+".provider", "is required")
	case err != nil:
		return nil, InvalidArgument(field+".email", "must be an email address")
	}
	if _, ok := a.providers.Get(inv.Provider); !ok {
		return nil, InvalidArgument(field+".provider", "is not an enabled login provider")
	}
	return inv, nil
}

// CreateUser makes a user with role user. It has a password, an invite, or both.
func (a *AdminService) CreateUser(ctx context.Context, req *piggybankv1.CreateUserRequest) (*piggybankv1.CreateUserResponse, error) {
	actor, err := RequireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	if err := ValidateUsername(req.GetUsername()); err != nil {
		return nil, InvalidArgument("username", err.Error())
	}
	pw := req.GetPassword()
	if pw != "" {
		if err := auth.ValidatePassword(pw); err != nil {
			return nil, InvalidArgument("password", err.Error())
		}
	}
	if pw == "" && req.GetInvite() == nil {
		return nil, InvalidArgument("password", "set a password or an invite")
	}
	if err := ValidateTimezone(req.GetTimezone()); err != nil {
		return nil, InvalidArgument("timezone", err.Error())
	}
	weekStart := int32(1)
	if req.WeekStart != nil {
		weekStart = req.GetWeekStart()
	}
	if weekStart < 0 || weekStart > 6 {
		return nil, InvalidArgument("week_start", "must be from 0 to 6")
	}
	var inv *Invite
	if req.GetInvite() != nil {
		if inv, err = a.checkInvite("invite", req.GetInvite()); err != nil {
			return nil, err
		}
	}
	var hash string
	if pw != "" {
		if hash, err = auth.HashPassword(pw); err != nil {
			return nil, MapError(err)
		}
	}
	u, err := CreateUser(ctx, a.store, NewUser{
		Username: req.GetUsername(), PasswordHash: hash, Role: sqlc.UserRoleUser,
		Timezone: req.GetTimezone(), WeekStart: int16(weekStart), Invite: inv,
	})
	switch {
	case isUniqueViolation(err, "users_username_key"):
		return nil, connect.NewError(connect.CodeAlreadyExists, "username: already taken")
	case isUniqueViolation(err, "user_identities_invite"):
		return nil, connect.NewError(connect.CodeAlreadyExists, "invite: this email is already invited for "+inv.Provider)
	case err != nil:
		return nil, MapError(err)
	}
	audit(ctx, actor, "create_user", u.ID.String())
	return &piggybankv1.CreateUserResponse{User: UserToProto(u)}, nil
}

// InviteIdentity adds an OAuth invite to an existing user.
func (a *AdminService) InviteIdentity(ctx context.Context, req *piggybankv1.InviteIdentityRequest) (*piggybankv1.InviteIdentityResponse, error) {
	actor, err := RequireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	userID, err := parseUUID("user_id", req.GetUserId())
	if err != nil {
		return nil, err
	}
	inv, err := a.checkInvite("invite", req.GetInvite())
	if err != nil {
		return nil, err
	}
	err = a.store.InTx(ctx, func(q *sqlc.Queries) error {
		if _, err := q.GetUserByID(ctx, userID); err != nil {
			return err
		}
		return CreateInvite(ctx, q, userID, inv)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, NotFound("user")
	case isUniqueViolation(err, "user_identities_user_id_provider_key"):
		return nil, connect.NewError(connect.CodeAlreadyExists, "user already has a "+inv.Provider+" login or invite")
	case isUniqueViolation(err, "user_identities_invite"):
		return nil, connect.NewError(connect.CodeAlreadyExists, "this email is already invited for "+inv.Provider)
	case err != nil:
		return nil, MapError(err)
	}
	audit(ctx, actor, "invite_identity", userID.String()+" "+inv.Provider)
	return &piggybankv1.InviteIdentityResponse{}, nil
}
