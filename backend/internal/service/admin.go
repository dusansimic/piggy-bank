package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
)

// adminSessionLimit caps the admin session list (the API has no paging yet).
const adminSessionLimit = 1000

// AdminService implements piggybankv1connect.AdminServiceHandler. Every method needs role admin.
type AdminService struct {
	piggybankv1connect.UnimplementedAdminServiceHandler
	store *db.Store
}

// NewAdminService returns the AdminService.
func NewAdminService(store *db.Store) *AdminService { return &AdminService{store: store} }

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
