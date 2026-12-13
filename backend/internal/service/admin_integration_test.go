//go:build integration

package service_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectinprocess"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/config"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
	"github.com/dusansimic/piggy-bank/backend/internal/httpserver"
	"github.com/dusansimic/piggy-bank/backend/internal/idp"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth/oauthtest"
	"github.com/dusansimic/piggy-bank/backend/internal/secret"
	"github.com/dusansimic/piggy-bank/backend/internal/testdb"
)

const clientSecret = "super-secret-client-value"

// adminEnv is an env with a real idp.Manager and an environment provider "google".
type adminEnv struct {
	*env
	mgr *idp.Manager
	reg *oauth.Registry
	tok string // session token of an admin
}

func newAdminEnv(t *testing.T, withKey bool) *adminEnv {
	t.Helper()
	store := testdb.New(t)
	reg := oauth.NewRegistry()
	mgr := &idp.Manager{
		Env:        map[string]config.OAuthCredentials{"google": {ClientID: "i", ClientSecret: "s"}},
		Store:      store,
		StateKeyOK: true,
		Origin:     "https://piggy.example",
		Registry:   reg,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if withKey {
		box, err := secret.NewBox(bytes.Repeat([]byte{9}, 32))
		if err != nil {
			t.Fatal(err)
		}
		mgr.Box = box
	}
	if err := mgr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	server := httpserver.NewConnectServer(httpserver.Deps{
		Config: config.Config{CookieSecure: true, PublicURL: &url.URL{Scheme: "https", Host: "piggy.example"}}, Store: store, Providers: reg, IDP: mgr,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	client := connect.NewClient(connectinprocess.New(server))
	e := &env{
		t: t, store: store,
		Auth:  piggybankv1connect.NewAuthServiceClient(client),
		Admin: piggybankv1connect.NewAdminServiceClient(client),
	}
	a := &adminEnv{env: e, mgr: mgr, reg: reg}
	a.tok = e.mustLogin(e.admin()).Token
	return a
}

func (a *adminEnv) ctx() context.Context {
	ctx, _ := as(a.tok)
	return ctx
}

func oidcInput(name, issuer string) *piggybankv1.IdentityProviderInput {
	return &piggybankv1.IdentityProviderInput{
		Name: name, Kind: piggybankv1.IdentityProviderKind_IDENTITY_PROVIDER_KIND_OIDC,
		Issuer: issuer, ClientId: "piggy-client", ClientSecret: clientSecret, Enabled: true,
	}
}

func (a *adminEnv) createProvider(in *piggybankv1.IdentityProviderInput) (*piggybankv1.IdentityProvider, error) {
	res, err := a.Admin.CreateIdentityProvider(a.ctx(), &piggybankv1.CreateIdentityProviderRequest{Provider: in})
	return res.GetProvider(), err
}

func (a *adminEnv) rowSecret(name string) []byte {
	a.t.Helper()
	r, err := a.store.GetAuthProviderRow(context.Background(), name)
	if err != nil {
		a.t.Fatal(err)
	}
	return r.ClientSecretEnc
}

func (a *adminEnv) listed(name string) *piggybankv1.IdentityProvider {
	a.t.Helper()
	res, err := a.Admin.ListIdentityProviders(a.ctx(), &piggybankv1.ListIdentityProvidersRequest{})
	if err != nil {
		a.t.Fatal(err)
	}
	for _, p := range res.GetProviders() {
		if p.GetName() == name {
			return p
		}
	}
	return nil
}

func (a *adminEnv) publicNames() []string {
	a.t.Helper()
	res, err := a.Auth.ListAuthProviders(context.Background(), &piggybankv1.ListAuthProvidersRequest{})
	if err != nil {
		a.t.Fatal(err)
	}
	var out []string
	for _, p := range res.GetProviders() {
		out = append(out, p.GetName())
	}
	return out
}

func TestAdminNewRPCsNeedAdmin(t *testing.T) {
	a := newAdminEnv(t, true)
	user := a.mustLogin(a.user())
	userCtx, _ := as(user.Token)
	calls := map[string]func(ctx context.Context) error{
		"CreateUser": func(ctx context.Context) error {
			_, err := a.Admin.CreateUser(ctx, &piggybankv1.CreateUserRequest{Username: "nobody", Password: "long enough pw", Timezone: "UTC"})
			return err
		},
		"InviteIdentity": func(ctx context.Context) error {
			_, err := a.Admin.InviteIdentity(ctx, &piggybankv1.InviteIdentityRequest{})
			return err
		},
		"ListIdentityProviders": func(ctx context.Context) error {
			_, err := a.Admin.ListIdentityProviders(ctx, &piggybankv1.ListIdentityProvidersRequest{})
			return err
		},
		"CreateIdentityProvider": func(ctx context.Context) error {
			_, err := a.Admin.CreateIdentityProvider(ctx, &piggybankv1.CreateIdentityProviderRequest{Provider: oidcInput("x", "https://x.example")})
			return err
		},
		"UpdateIdentityProvider": func(ctx context.Context) error {
			_, err := a.Admin.UpdateIdentityProvider(ctx, &piggybankv1.UpdateIdentityProviderRequest{Provider: oidcInput("x", "https://x.example")})
			return err
		},
		"DeleteIdentityProvider": func(ctx context.Context) error {
			_, err := a.Admin.DeleteIdentityProvider(ctx, &piggybankv1.DeleteIdentityProviderRequest{Name: "x"})
			return err
		},
		"TestIdentityProvider": func(ctx context.Context) error {
			_, err := a.Admin.TestIdentityProvider(ctx, &piggybankv1.TestIdentityProviderRequest{Issuer: "https://x.example"})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			wantCode(t, call(userCtx), connect.CodePermissionDenied)
			wantCode(t, call(context.Background()), connect.CodeUnauthenticated)
		})
	}
	var n int
	if err := a.store.Pool().QueryRow(context.Background(), "SELECT count(*) FROM users WHERE username = 'nobody'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("user created by a non-admin: %d %v", n, err)
	}
}

func TestAdminCreateUser(t *testing.T) {
	a := newAdminEnv(t, true)
	ctx := a.ctx()
	const pw = "a long enough password"
	create := func(req *piggybankv1.CreateUserRequest) (*piggybankv1.User, error) {
		res, err := a.Admin.CreateUser(ctx, req)
		return res.GetUser(), err
	}

	t.Run("password only, role is user", func(t *testing.T) {
		u, err := create(&piggybankv1.CreateUserRequest{Username: "alice", Password: pw, Timezone: "Europe/Belgrade"})
		if err != nil {
			t.Fatal(err)
		}
		if u.GetRole() != piggybankv1.UserRole_USER_ROLE_USER || !u.GetHasPassword() || u.GetWeekStart() != 1 || u.GetTimezone() != "Europe/Belgrade" {
			t.Fatalf("user = %v", u)
		}
		if _, err := a.login("alice", pw); err != nil {
			t.Fatalf("the new user cannot log in: %v", err)
		}
	})
	t.Run("invite only", func(t *testing.T) {
		ws := int32(0)
		u, err := create(&piggybankv1.CreateUserRequest{
			Username: "bob", Timezone: "UTC", WeekStart: &ws,
			Invite: &piggybankv1.IdentityInvite{Provider: "Google", Email: " Bob@Example.com "},
		})
		if err != nil {
			t.Fatal(err)
		}
		if u.GetHasPassword() || u.GetWeekStart() != 0 {
			t.Fatalf("user = %v", u)
		}
		inv, err := a.store.GetInviteByEmail(context.Background(), sqlc.GetInviteByEmailParams{Provider: "google", Email: pgtype.Text{String: "bob@example.com", Valid: true}})
		if err != nil || inv.UserID.String() != u.GetId() {
			t.Fatalf("invite = %+v, %v", inv, err)
		}
	})
	t.Run("password and invite", func(t *testing.T) {
		_, err := create(&piggybankv1.CreateUserRequest{
			Username: "carol", Password: pw, Timezone: "UTC",
			Invite: &piggybankv1.IdentityInvite{Provider: "google", Email: "carol@example.com"},
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	ws7 := int32(7)
	bad := map[string]*piggybankv1.CreateUserRequest{
		"neither password nor invite": {Username: "dave", Timezone: "UTC"},
		"bad username":                {Username: "a b", Password: pw, Timezone: "UTC"},
		"short password":              {Username: "dave", Password: "short", Timezone: "UTC"},
		"no timezone":                 {Username: "dave", Password: pw},
		"bad timezone":                {Username: "dave", Password: pw, Timezone: "Mars/Base"},
		"week start 7":                {Username: "dave", Password: pw, Timezone: "UTC", WeekStart: &ws7},
		"unknown provider": {
			Username: "dave", Timezone: "UTC",
			Invite: &piggybankv1.IdentityInvite{Provider: "github", Email: "d@example.com"},
		},
		"bad email": {
			Username: "dave", Timezone: "UTC",
			Invite: &piggybankv1.IdentityInvite{Provider: "google", Email: "nope"},
		},
		"empty invite": {Username: "dave", Timezone: "UTC", Invite: &piggybankv1.IdentityInvite{}},
	}
	for name, req := range bad {
		t.Run(name, func(t *testing.T) {
			_, err := create(req)
			wantCode(t, err, connect.CodeInvalidArgument)
		})
	}

	t.Run("duplicate username", func(t *testing.T) {
		_, err := create(&piggybankv1.CreateUserRequest{Username: "alice", Password: pw, Timezone: "UTC"})
		wantCode(t, err, connect.CodeAlreadyExists)
	})
	t.Run("duplicate invite", func(t *testing.T) {
		_, err := create(&piggybankv1.CreateUserRequest{
			Username: "erin", Timezone: "UTC",
			Invite: &piggybankv1.IdentityInvite{Provider: "google", Email: "bob@example.com"},
		})
		wantCode(t, err, connect.CodeAlreadyExists)
		if _, err := a.store.GetUserByUsername(context.Background(), "erin"); err == nil {
			t.Fatal("the user must not exist after a failed invite")
		}
	})
}

func TestAdminInviteIdentity(t *testing.T) {
	a := newAdminEnv(t, true)
	ctx := a.ctx()
	u := a.user()
	invite := func(userID, provider, email string) error {
		_, err := a.Admin.InviteIdentity(ctx, &piggybankv1.InviteIdentityRequest{
			UserId: userID, Invite: &piggybankv1.IdentityInvite{Provider: provider, Email: email},
		})
		return err
	}

	if err := invite(u.ID.String(), "google", "Me@Example.com"); err != nil {
		t.Fatal(err)
	}
	ids, err := a.store.ListIdentitiesByUser(context.Background(), u.ID)
	if err != nil || len(ids) != 1 || ids[0].Provider != "google" || ids[0].Email.String != "me@example.com" || ids[0].ProviderUserID.Valid {
		t.Fatalf("identities = %+v, %v", ids, err)
	}
	wantCode(t, invite(u.ID.String(), "google", "other@example.com"), connect.CodeAlreadyExists)
	other := a.user()
	wantCode(t, invite(other.ID.String(), "google", "me@example.com"), connect.CodeAlreadyExists)
	wantCode(t, invite(testdb.NewID(t).String(), "google", "x@example.com"), connect.CodeNotFound)
	wantCode(t, invite("not-a-uuid", "google", "x@example.com"), connect.CodeInvalidArgument)
	wantCode(t, invite(other.ID.String(), "github", "x@example.com"), connect.CodeInvalidArgument)
	wantCode(t, invite(other.ID.String(), "google", "x"), connect.CodeInvalidArgument)
}

func TestAdminIdentityProviderCRUD(t *testing.T) {
	a := newAdminEnv(t, true)
	idpSrv := oauthtest.NewOIDC(t)

	// Create: the secret is sealed, never in a response, and the provider is live at once.
	created, err := a.createProvider(oidcInput("sso", idpSrv.Issuer()))
	if err != nil {
		t.Fatal(err)
	}
	if created.GetSource() != piggybankv1.IdentityProviderSource_IDENTITY_PROVIDER_SOURCE_DATABASE ||
		created.GetDisplayName() != "Sso" || created.GetCallbackUrl() != "https://piggy.example/auth/sso/callback" ||
		!created.GetEnabled() || strings.Join(created.GetScopes(), " ") != "openid email profile" {
		t.Fatalf("created = %v", created)
	}
	enc := a.rowSecret("sso")
	if len(enc) == 0 || bytes.Contains(enc, []byte(clientSecret)) {
		t.Fatalf("stored secret is not encrypted: %x", enc)
	}
	if got := a.publicNames(); strings.Join(got, ",") != "google,sso" {
		t.Fatalf("public providers = %v", got)
	}
	if _, ok := a.reg.Get("sso"); !ok {
		t.Fatal("provider is not in the registry")
	}
	if strings.Contains(created.String(), clientSecret) {
		t.Fatal("create response has the secret")
	}

	// List: env and database, sorted, no secret.
	list, err := a.Admin.ListIdentityProviders(a.ctx(), &piggybankv1.ListIdentityProvidersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(list.String(), clientSecret) || list.GetPublicUrl() != "https://piggy.example" || list.GetManagementDisabledReason() != "" {
		t.Fatalf("list = %v", list)
	}
	if len(list.GetProviders()) != 2 || list.Providers[0].GetName() != "google" || list.Providers[0].GetSource() != piggybankv1.IdentityProviderSource_IDENTITY_PROVIDER_SOURCE_ENV ||
		list.Providers[0].GetDisplayName() != "Google" || list.Providers[1].GetName() != "sso" {
		t.Fatalf("providers = %v", list.GetProviders())
	}

	// Duplicates and env names.
	_, err = a.createProvider(oidcInput("sso", idpSrv.Issuer()))
	wantCode(t, err, connect.CodeAlreadyExists)
	_, err = a.createProvider(oidcInput("google", idpSrv.Issuer()))
	wantCode(t, err, connect.CodeAlreadyExists)

	// Update with an empty secret keeps the stored secret. A new secret replaces it.
	upd := oidcInput("sso", idpSrv.Issuer())
	upd.ClientSecret, upd.DisplayName, upd.TrustEmail = "", "Company SSO", true
	res, err := a.Admin.UpdateIdentityProvider(a.ctx(), &piggybankv1.UpdateIdentityProviderRequest{Provider: upd})
	if err != nil {
		t.Fatal(err)
	}
	if res.GetProvider().GetDisplayName() != "Company SSO" || !res.GetProvider().GetTrustEmail() {
		t.Fatalf("updated = %v", res.GetProvider())
	}
	if !bytes.Equal(a.rowSecret("sso"), enc) {
		t.Fatal("an empty secret must keep the stored one")
	}
	if p, _ := a.reg.Get("sso"); p.DisplayName() != "Company SSO" {
		t.Fatalf("registry display name = %q", p.DisplayName())
	}
	upd.ClientSecret = "another-secret"
	if _, err := a.Admin.UpdateIdentityProvider(a.ctx(), &piggybankv1.UpdateIdentityProviderRequest{Provider: upd}); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a.rowSecret("sso"), enc) {
		t.Fatal("a new secret must replace the stored one")
	}

	// Disable: gone from the login buttons, still listed.
	upd.ClientSecret, upd.Enabled = "", false
	if _, err := a.Admin.UpdateIdentityProvider(a.ctx(), &piggybankv1.UpdateIdentityProviderRequest{Provider: upd}); err != nil {
		t.Fatal(err)
	}
	if got := a.publicNames(); strings.Join(got, ",") != "google" {
		t.Fatalf("public providers = %v", got)
	}
	if p := a.listed("sso"); p == nil || p.GetEnabled() {
		t.Fatalf("listed = %v", p)
	}

	// Update errors.
	upd.Kind = piggybankv1.IdentityProviderKind_IDENTITY_PROVIDER_KIND_GOOGLE
	upd.Issuer = ""
	_, err = a.Admin.UpdateIdentityProvider(a.ctx(), &piggybankv1.UpdateIdentityProviderRequest{Provider: upd})
	wantCode(t, err, connect.CodeInvalidArgument) // kind cannot change
	_, err = a.Admin.UpdateIdentityProvider(a.ctx(), &piggybankv1.UpdateIdentityProviderRequest{Provider: oidcInput("nope", idpSrv.Issuer())})
	wantCode(t, err, connect.CodeNotFound)
	_, err = a.Admin.UpdateIdentityProvider(a.ctx(), &piggybankv1.UpdateIdentityProviderRequest{Provider: oidcInput("google", idpSrv.Issuer())})
	wantCode(t, err, connect.CodeFailedPrecondition)

	// Delete.
	_, err = a.Admin.DeleteIdentityProvider(a.ctx(), &piggybankv1.DeleteIdentityProviderRequest{Name: "google"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = a.Admin.DeleteIdentityProvider(a.ctx(), &piggybankv1.DeleteIdentityProviderRequest{Name: "nope"})
	wantCode(t, err, connect.CodeNotFound)
	if _, err := a.Admin.DeleteIdentityProvider(a.ctx(), &piggybankv1.DeleteIdentityProviderRequest{Name: "sso"}); err != nil {
		t.Fatal(err)
	}
	if a.listed("sso") != nil {
		t.Fatal("deleted provider is still listed")
	}
}

func TestAdminIdentityProviderValidation(t *testing.T) {
	a := newAdminEnv(t, true)
	good := func() *piggybankv1.IdentityProviderInput {
		return oidcInput("sso", "https://auth.example.com/o/piggy/")
	}
	google := func() *piggybankv1.IdentityProviderInput {
		return &piggybankv1.IdentityProviderInput{
			Name: "work-google", Kind: piggybankv1.IdentityProviderKind_IDENTITY_PROVIDER_KIND_GOOGLE,
			ClientId: "id", ClientSecret: "s", Enabled: true,
		}
	}
	tests := map[string]func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput{
		"bad name": func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput {
			in.Name = "Bad Name"
			return in
		},
		"no kind": func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput { in.Kind = 0; return in },
		"no issuer": func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput {
			in.Issuer = ""
			return in
		},
		"bad issuer": func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput {
			in.Issuer = "ftp://x"
			return in
		},
		"no client id": func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput {
			in.ClientId = " "
			return in
		},
		"no secret": func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput {
			in.ClientSecret = ""
			return in
		},
		"long secret": func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput {
			in.ClientSecret = strings.Repeat("x", 2049)
			return in
		},
		"long client id": func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput {
			in.ClientId = strings.Repeat("x", 513)
			return in
		},
		"long display name": func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput {
			in.DisplayName = strings.Repeat("x", 65)
			return in
		},
		"scopes without openid": func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput {
			in.Scopes = []string{"email"}
			return in
		},
		"scope with a space": func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput {
			in.Scopes = []string{"openid", "a b"}
			return in
		},
		"scope with a quote": func(in *piggybankv1.IdentityProviderInput) *piggybankv1.IdentityProviderInput {
			in.Scopes = []string{"openid", `a"b`}
			return in
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := a.createProvider(mutate(good()))
			wantCode(t, err, connect.CodeInvalidArgument)
		})
	}
	googleTests := map[string]func(in *piggybankv1.IdentityProviderInput){
		"issuer":      func(in *piggybankv1.IdentityProviderInput) { in.Issuer = "https://x.example" },
		"scopes":      func(in *piggybankv1.IdentityProviderInput) { in.Scopes = []string{"openid"} },
		"trust email": func(in *piggybankv1.IdentityProviderInput) { in.TrustEmail = true },
	}
	for name, mutate := range googleTests {
		t.Run("google with "+name, func(t *testing.T) {
			in := google()
			mutate(in)
			_, err := a.createProvider(in)
			wantCode(t, err, connect.CodeInvalidArgument)
		})
	}

	t.Run("google ok", func(t *testing.T) {
		p, err := a.createProvider(google())
		if err != nil {
			t.Fatal(err)
		}
		if p.GetKind() != piggybankv1.IdentityProviderKind_IDENTITY_PROVIDER_KIND_GOOGLE || p.GetDisplayName() != "Google" {
			t.Fatalf("provider = %v", p)
		}
		if got := a.publicNames(); strings.Join(got, ",") != "google,work-google" {
			t.Fatalf("public providers = %v", got)
		}
	})
	t.Run("custom scopes", func(t *testing.T) {
		in := good()
		in.Scopes = []string{"openid", "groups", "openid"}
		p, err := a.createProvider(in)
		if err != nil || strings.Join(p.GetScopes(), " ") != "openid groups" {
			t.Fatalf("provider = %v, %v", p, err)
		}
	})
}

func TestAdminIdentityProviderNeedsKey(t *testing.T) {
	a := newAdminEnv(t, false)
	_, err := a.createProvider(oidcInput("sso", "https://auth.example.com"))
	wantCode(t, err, connect.CodeFailedPrecondition)
	upd := oidcInput("sso", "https://auth.example.com")
	_, err = a.Admin.UpdateIdentityProvider(a.ctx(), &piggybankv1.UpdateIdentityProviderRequest{Provider: upd})
	wantCode(t, err, connect.CodeFailedPrecondition)

	res, err := a.Admin.ListIdentityProviders(a.ctx(), &piggybankv1.ListIdentityProvidersRequest{})
	if err != nil || !strings.Contains(res.GetManagementDisabledReason(), "SECRET_KEY") || len(res.GetProviders()) != 1 {
		t.Fatalf("list = %v, %v", res, err)
	}
}

func TestAdminDeleteIdentityProviderLockout(t *testing.T) {
	a := newAdminEnv(t, true)
	idpSrv := oauthtest.NewOIDC(t)
	if _, err := a.createProvider(oidcInput("sso", idpSrv.Issuer())); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	link := func(userID uuid.UUID, provider, uid, email string) {
		t.Helper()
		_, err := a.store.CreateIdentity(ctx, sqlc.CreateIdentityParams{
			ID: testdb.NewID(t), UserID: userID, Provider: provider,
			ProviderUserID: pgtype.Text{String: uid, Valid: uid != ""}, Email: pgtype.Text{String: email, Valid: email != ""},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	withPassword := a.user()
	link(withPassword.ID, "sso", "sub-1", "a@example.com")
	oauthOnly := a.user(testdb.WithUsername("oauth-only"))
	if _, err := a.store.Pool().Exec(ctx, "UPDATE users SET password_hash = NULL WHERE id = $1", oauthOnly.ID); err != nil {
		t.Fatal(err)
	}
	link(oauthOnly.ID, "sso", "sub-2", "b@example.com")
	invitedOnly := a.user(testdb.WithUsername("invited-only"))
	if _, err := a.store.Pool().Exec(ctx, "UPDATE users SET password_hash = NULL WHERE id = $1", invitedOnly.ID); err != nil {
		t.Fatal(err)
	}
	link(invitedOnly.ID, "sso", "", "c@example.com")

	if p := a.listed("sso"); p.GetLinkedUsers() != 2 || p.GetPendingInvites() != 1 {
		t.Fatalf("counts = %d linked, %d invited", p.GetLinkedUsers(), p.GetPendingInvites())
	}

	del := func() (*piggybankv1.DeleteIdentityProviderResponse, error) {
		return a.Admin.DeleteIdentityProvider(a.ctx(), &piggybankv1.DeleteIdentityProviderRequest{Name: "sso"})
	}
	_, err := del()
	wantCode(t, err, connect.CodeFailedPrecondition)
	if !strings.Contains(err.Error(), "invited-only, oauth-only") || strings.Contains(err.Error(), withPassword.Username) {
		t.Fatalf("lockout message = %v", err)
	}
	if a.listed("sso") == nil {
		t.Fatal("a refused delete must keep the provider")
	}

	// Another linked login removes the lockout for the first user. The invite-only user gets a password.
	link(oauthOnly.ID, "google", "g-1", "b@example.com")
	if _, err := a.store.Pool().Exec(ctx, "UPDATE users SET password_hash = 'x' WHERE id = $1", invitedOnly.ID); err != nil {
		t.Fatal(err)
	}
	res, err := del()
	if err != nil {
		t.Fatal(err)
	}
	if res.GetRemovedIdentities() != 3 {
		t.Fatalf("removed = %d", res.GetRemovedIdentities())
	}
	if ids, _ := a.store.ListIdentitiesByUser(ctx, withPassword.ID); len(ids) != 0 {
		t.Fatalf("identities left: %v", ids)
	}
	if ids, _ := a.store.ListIdentitiesByUser(ctx, oauthOnly.ID); len(ids) != 1 || ids[0].Provider != "google" {
		t.Fatalf("other identities must stay: %v", ids)
	}
	if got := a.publicNames(); strings.Join(got, ",") != "google" {
		t.Fatalf("public providers = %v", got)
	}
}

func TestAdminTestIdentityProvider(t *testing.T) {
	a := newAdminEnv(t, true)
	idpSrv := oauthtest.NewOIDC(t)
	test := func(issuer string) *piggybankv1.TestIdentityProviderResponse {
		t.Helper()
		res, err := a.Admin.TestIdentityProvider(a.ctx(), &piggybankv1.TestIdentityProviderRequest{Issuer: issuer})
		if err != nil {
			t.Fatalf("Test must not return an RPC error: %v", err)
		}
		return res
	}
	if res := test(idpSrv.Issuer()); !res.GetOk() {
		t.Fatalf("response = %v", res)
	}
	idpSrv.SetDiscoveryIssuer("https://evil.example")
	if res := test(idpSrv.Issuer()); res.GetOk() || !strings.Contains(res.GetMessage(), "differs") {
		t.Fatalf("issuer mismatch: %v", res)
	}
	idpSrv.SetDiscoveryIssuer("")
	idpSrv.SetDown(true)
	if res := test(idpSrv.Issuer()); res.GetOk() || res.GetMessage() == "" {
		t.Fatalf("down: %v", res)
	}
	for _, bad := range []string{"", "ftp://x", "not a url"} {
		if res := test(bad); res.GetOk() || res.GetMessage() == "" {
			t.Fatalf("issuer %q: %v", bad, res)
		}
	}
	if res := test("http://127.0.0.1:1/unreachable"); res.GetOk() || res.GetMessage() == "" {
		t.Fatalf("unreachable: %v", res)
	}
}
