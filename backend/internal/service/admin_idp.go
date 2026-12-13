package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/dusansimic/piggy-bank/backend/internal/config"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/idp"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
)

// This file has the identity provider RPCs of the AdminService. The client secret goes in only:
// no response, error message or log line has it.

// Limits of the provider fields.
const (
	maxDisplayNameLen  = 64
	maxClientIDLen     = 512
	maxClientSecretLen = 2048
	maxIssuerLen       = 2048
	maxScopes          = 32
	maxScopeLen        = 128
	maxLockoutNames    = 10
	maxTestMessageLen  = 300
)

// scopeToken is one OAuth scope (RFC 6749, 3.3).
var scopeToken = regexp.MustCompile(`^[\x21\x23-\x5B\x5D-\x7E]+$`)

// providerInput is a checked IdentityProviderInput.
type providerInput struct {
	kind        sqlc.AuthProviderKind
	displayName string
	issuer      pgtype.Text
	clientID    string
	secret      string // "" = not given
	scopes      []string
	trustEmail  bool
	enabled     bool
}

// checkProviderInput validates the input of a create or an update. The name is already checked.
func checkProviderInput(in *piggybankv1.IdentityProviderInput, create bool) (providerInput, error) {
	var out providerInput
	var err error
	switch in.GetKind() {
	case piggybankv1.IdentityProviderKind_IDENTITY_PROVIDER_KIND_OIDC:
		out.kind = sqlc.AuthProviderKindOidc
	case piggybankv1.IdentityProviderKind_IDENTITY_PROVIDER_KIND_GOOGLE:
		out.kind = sqlc.AuthProviderKindGoogle
	default:
		return out, InvalidArgument("provider.kind", "must be OIDC or Google")
	}
	if out.displayName, err = optionalText("provider.display_name", in.GetDisplayName(), maxDisplayNameLen); err != nil {
		return out, err
	}
	if out.clientID, err = requireText("provider.client_id", in.GetClientId(), maxClientIDLen); err != nil {
		return out, err
	}
	out.secret = in.GetClientSecret()
	switch {
	case out.secret == "" && create:
		return out, InvalidArgument("provider.client_secret", "is required")
	case len(out.secret) > maxClientSecretLen:
		return out, InvalidArgumentf("provider.client_secret", "must have at most %d bytes", maxClientSecretLen)
	}
	out.enabled = in.GetEnabled()

	if out.kind == sqlc.AuthProviderKindGoogle {
		switch {
		case in.GetIssuer() != "":
			return out, InvalidArgument("provider.issuer", "must be empty for Google")
		case len(in.GetScopes()) > 0:
			return out, InvalidArgument("provider.scopes", "must be empty for Google")
		case in.GetTrustEmail():
			return out, InvalidArgument("provider.trust_email", "must be false for Google")
		}
		out.scopes = []string{}
		return out, nil
	}

	issuer := strings.TrimSpace(in.GetIssuer())
	switch {
	case issuer == "":
		return out, InvalidArgument("provider.issuer", "is required")
	case len(issuer) > maxIssuerLen:
		return out, InvalidArgumentf("provider.issuer", "must have at most %d characters", maxIssuerLen)
	}
	if err := config.ValidateIssuer(issuer); err != nil {
		return out, InvalidArgument("provider.issuer", err.Error())
	}
	out.issuer = pgtype.Text{String: issuer, Valid: true}
	out.trustEmail = in.GetTrustEmail()
	if out.scopes, err = checkScopes(in.GetScopes()); err != nil {
		return out, err
	}
	return out, nil
}

// checkScopes checks the scopes of an OIDC provider. Empty means the default scopes.
func checkScopes(in []string) ([]string, error) {
	if len(in) == 0 {
		return slices.Clone(config.DefaultOIDCScopes), nil
	}
	if len(in) > maxScopes {
		return nil, InvalidArgumentf("provider.scopes", "must have at most %d scopes", maxScopes)
	}
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if len(s) > maxScopeLen || !scopeToken.MatchString(s) {
			return nil, InvalidArgument("provider.scopes", "a scope must have 1 to 128 printable characters, without spaces, quotes or backslashes")
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if !slices.Contains(out, "openid") {
		return nil, InvalidArgument("provider.scopes", "must include openid")
	}
	return out, nil
}

// seal encrypts a client secret for the row of name.
func (a *AdminService) seal(name, plain string) ([]byte, error) {
	enc, err := a.idp.Box.Seal([]byte(plain), idp.SecretAAD(name))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "internal error")
	}
	return enc, nil
}

// reload refreshes the registry after a change. The change is already stored, so a failure
// is only logged: the next scheduler tick tries again.
func (a *AdminService) reload(ctx context.Context) {
	if err := a.idp.Reload(ctx); err != nil {
		slog.ErrorContext(ctx, "reload identity providers after admin change failed", "error", err)
	}
}

func defaultDisplayName(kind sqlc.AuthProviderKind, name string) string {
	if kind == sqlc.AuthProviderKindGoogle {
		return "Google"
	}
	return oauth.DefaultDisplayName(name)
}

func kindToProto(k sqlc.AuthProviderKind) piggybankv1.IdentityProviderKind {
	if k == sqlc.AuthProviderKindGoogle {
		return piggybankv1.IdentityProviderKind_IDENTITY_PROVIDER_KIND_GOOGLE
	}
	return piggybankv1.IdentityProviderKind_IDENTITY_PROVIDER_KIND_OIDC
}

// providerRowToProto converts a row. It has no client secret.
func (a *AdminService) providerRowToProto(r sqlc.AuthProvider, counts map[string]sqlc.CountIdentitiesByProviderRow, loadErrs map[string]string) *piggybankv1.IdentityProvider {
	c := counts[r.Name]
	p := &piggybankv1.IdentityProvider{
		Name: r.Name, Kind: kindToProto(r.Kind),
		Source:      piggybankv1.IdentityProviderSource_IDENTITY_PROVIDER_SOURCE_DATABASE,
		DisplayName: r.DisplayName, ClientId: r.ClientID, TrustEmail: r.TrustEmail, Enabled: r.Enabled,
		CallbackUrl: oauth.CallbackURL(a.origin, r.Name),
		LinkedUsers: int32(c.Linked), PendingInvites: int32(c.Invited), //nolint:gosec // small counts
		UpdatedAt: timestamppb.New(r.UpdatedAt),
	}
	if p.DisplayName == "" {
		p.DisplayName = defaultDisplayName(r.Kind, r.Name)
	}
	if r.Kind == sqlc.AuthProviderKindOidc {
		p.Issuer = r.Issuer.String
		p.Scopes = r.Scopes
	}
	if r.Enabled {
		p.LoadError = loadErrs[r.Name]
	}
	return p
}

func (a *AdminService) envProviderToProto(name string, c config.OAuthCredentials, counts map[string]sqlc.CountIdentitiesByProviderRow, loadErrs map[string]string) *piggybankv1.IdentityProvider {
	kind := sqlc.AuthProviderKindGoogle
	if c.IsOIDC() {
		kind = sqlc.AuthProviderKindOidc
	}
	n := counts[name]
	p := &piggybankv1.IdentityProvider{
		Name: name, Kind: kindToProto(kind),
		Source:      piggybankv1.IdentityProviderSource_IDENTITY_PROVIDER_SOURCE_ENV,
		DisplayName: c.DisplayName, ClientId: c.ClientID, Enabled: true,
		CallbackUrl: oauth.CallbackURL(a.origin, name),
		LinkedUsers: int32(n.Linked), PendingInvites: int32(n.Invited), //nolint:gosec // small counts
		LoadError: loadErrs[name],
	}
	if p.DisplayName == "" {
		p.DisplayName = defaultDisplayName(kind, name)
	}
	if c.IsOIDC() {
		p.Issuer, p.Scopes, p.TrustEmail = c.Issuer, c.Scopes, c.TrustEmail
	}
	return p
}

// providerCounts returns the identity counts by provider name.
func (a *AdminService) providerCounts(ctx context.Context) (map[string]sqlc.CountIdentitiesByProviderRow, error) {
	rows, err := a.store.CountIdentitiesByProvider(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]sqlc.CountIdentitiesByProviderRow, len(rows))
	for _, r := range rows {
		out[r.Provider] = r
	}
	return out, nil
}

// ListIdentityProviders returns the providers from the environment and from the database.
func (a *AdminService) ListIdentityProviders(ctx context.Context, _ *piggybankv1.ListIdentityProvidersRequest) (*piggybankv1.ListIdentityProvidersResponse, error) {
	if _, err := RequireAdmin(ctx); err != nil {
		return nil, err
	}
	rows, err := a.store.ListAuthProviderRows(ctx)
	if err != nil {
		return nil, MapError(err)
	}
	counts, err := a.providerCounts(ctx)
	if err != nil {
		return nil, MapError(err)
	}
	loadErrs := a.idp.LoadErrors()
	var env map[string]config.OAuthCredentials
	if a.idp != nil {
		env = a.idp.Env
	}
	res := &piggybankv1.ListIdentityProvidersResponse{
		PublicUrl: a.origin, ManagementDisabledReason: a.idp.ManagementDisabledReason(),
	}
	for _, name := range slices.Sorted(maps.Keys(env)) {
		res.Providers = append(res.Providers, a.envProviderToProto(name, env[name], counts, loadErrs))
	}
	for _, r := range rows {
		res.Providers = append(res.Providers, a.providerRowToProto(r, counts, loadErrs))
	}
	slices.SortStableFunc(res.Providers, func(x, y *piggybankv1.IdentityProvider) int {
		return strings.Compare(x.GetName(), y.GetName())
	})
	return res, nil
}

// CreateIdentityProvider stores a new provider and loads it.
func (a *AdminService) CreateIdentityProvider(ctx context.Context, req *piggybankv1.CreateIdentityProviderRequest) (*piggybankv1.CreateIdentityProviderResponse, error) {
	actor, err := RequireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	if reason := a.idp.ManagementDisabledReason(); reason != "" {
		return nil, FailedPrecondition(reason)
	}
	in := req.GetProvider()
	if in == nil {
		return nil, InvalidArgument("provider", "is required")
	}
	name := in.GetName()
	if !config.ValidProviderName(name) {
		return nil, InvalidArgument("provider.name", "must start with a lower-case letter, then up to 31 lower-case letters, digits, _ or -")
	}
	if a.idp.IsEnv(name) {
		return nil, connect.NewError(connect.CodeAlreadyExists, "provider.name: a provider with this name is configured in the environment")
	}
	v, err := checkProviderInput(in, true)
	if err != nil {
		return nil, err
	}
	enc, err := a.seal(name, v.secret)
	if err != nil {
		return nil, err
	}
	row, err := a.store.CreateAuthProviderRow(ctx, sqlc.CreateAuthProviderRowParams{
		Name: name, Kind: v.kind, DisplayName: v.displayName, Issuer: v.issuer, ClientID: v.clientID,
		ClientSecretEnc: enc, Scopes: v.scopes, TrustEmail: v.trustEmail, Enabled: v.enabled,
	})
	if isUniqueViolation(err, "auth_providers_pkey") {
		return nil, connect.NewError(connect.CodeAlreadyExists, "provider.name: a provider with this name already exists")
	}
	if err != nil {
		return nil, MapError(err)
	}
	a.reload(ctx)
	audit(ctx, actor, "create_identity_provider", name)
	return &piggybankv1.CreateIdentityProviderResponse{Provider: a.rowResponse(ctx, row)}, nil
}

// rowResponse converts a stored row for a create or update response.
func (a *AdminService) rowResponse(ctx context.Context, r sqlc.AuthProvider) *piggybankv1.IdentityProvider {
	counts, err := a.providerCounts(ctx)
	if err != nil {
		counts = nil // the counts are optional here
	}
	return a.providerRowToProto(r, counts, a.idp.LoadErrors())
}

// UpdateIdentityProvider changes a provider of the database. An empty secret keeps the stored one.
func (a *AdminService) UpdateIdentityProvider(ctx context.Context, req *piggybankv1.UpdateIdentityProviderRequest) (*piggybankv1.UpdateIdentityProviderResponse, error) {
	actor, err := RequireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	in := req.GetProvider()
	if in == nil {
		return nil, InvalidArgument("provider", "is required")
	}
	name := in.GetName()
	if a.idp.IsEnv(name) {
		return nil, FailedPrecondition("this provider is configured in the environment and cannot be changed here")
	}
	if reason := a.idp.ManagementDisabledReason(); reason != "" {
		return nil, FailedPrecondition(reason)
	}
	old, err := a.store.GetAuthProviderRow(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, NotFound("identity provider")
	}
	if err != nil {
		return nil, MapError(err)
	}
	v, err := checkProviderInput(in, false)
	if err != nil {
		return nil, err
	}
	if v.kind != old.Kind {
		return nil, InvalidArgument("provider.kind", "cannot be changed")
	}
	var enc []byte // nil keeps the stored secret
	if v.secret != "" {
		if enc, err = a.seal(name, v.secret); err != nil {
			return nil, err
		}
	}
	row, err := a.store.UpdateAuthProviderRow(ctx, sqlc.UpdateAuthProviderRowParams{
		Name: name, DisplayName: v.displayName, Issuer: v.issuer, ClientID: v.clientID,
		ClientSecretEnc: enc, Scopes: v.scopes, TrustEmail: v.trustEmail, Enabled: v.enabled,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, NotFound("identity provider")
	}
	if err != nil {
		return nil, MapError(err)
	}
	a.reload(ctx)
	audit(ctx, actor, "update_identity_provider", name)
	return &piggybankv1.UpdateIdentityProviderResponse{Provider: a.rowResponse(ctx, row)}, nil
}

// DeleteIdentityProvider removes a provider and all its identities. It is refused when a user
// would have no way to log in.
func (a *AdminService) DeleteIdentityProvider(ctx context.Context, req *piggybankv1.DeleteIdentityProviderRequest) (*piggybankv1.DeleteIdentityProviderResponse, error) {
	actor, err := RequireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	name := req.GetName()
	if a.idp.IsEnv(name) {
		return nil, FailedPrecondition("this provider is configured in the environment and cannot be deleted here")
	}
	var removed int64
	err = a.store.InTx(ctx, func(q *sqlc.Queries) error {
		users, err := q.ListLockoutUsersForProvider(ctx, name)
		if err != nil {
			return err
		}
		if len(users) > 0 {
			shown := users[:min(len(users), maxLockoutNames)]
			list := strings.Join(shown, ", ")
			if len(users) > len(shown) {
				list += fmt.Sprintf(" and %d more", len(users)-len(shown))
			}
			return FailedPrecondition("these users would have no way to log in: " + list + ". Set a password or add another login first.")
		}
		if removed, err = q.DeleteIdentitiesByProvider(ctx, name); err != nil {
			return err
		}
		n, err := q.DeleteAuthProviderRow(ctx, name)
		if err != nil {
			return err
		}
		if n == 0 {
			return NotFound("identity provider")
		}
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	a.reload(ctx)
	audit(ctx, actor, "delete_identity_provider", name)
	return &piggybankv1.DeleteIdentityProviderResponse{RemovedIdentities: int32(removed)}, nil //nolint:gosec // small count
}

// TestIdentityProvider fetches the discovery document of an issuer. A failure is a normal
// answer (ok = false), not an RPC error. The response never has the body of the document.
func (a *AdminService) TestIdentityProvider(ctx context.Context, req *piggybankv1.TestIdentityProviderRequest) (*piggybankv1.TestIdentityProviderResponse, error) {
	if _, err := RequireAdmin(ctx); err != nil {
		return nil, err
	}
	issuer := strings.TrimSpace(req.GetIssuer())
	if err := config.ValidateIssuer(issuer); err != nil {
		return &piggybankv1.TestIdentityProviderResponse{Message: "Invalid issuer: " + err.Error()}, nil
	}
	if _, err := oauth.Discover(ctx, a.client, issuer); err != nil {
		msg := err.Error()
		if len(msg) > maxTestMessageLen {
			msg = msg[:maxTestMessageLen] + "..."
		}
		return &piggybankv1.TestIdentityProviderResponse{Message: msg}, nil
	}
	return &piggybankv1.TestIdentityProviderResponse{Ok: true, Message: "OK: the discovery document is valid"}, nil
}
