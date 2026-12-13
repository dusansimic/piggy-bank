//go:build integration

package idp_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/config"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	"github.com/dusansimic/piggy-bank/backend/internal/idp"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
	"github.com/dusansimic/piggy-bank/backend/internal/secret"
	"github.com/dusansimic/piggy-bank/backend/internal/testdb"
)

const origin = "https://piggy.example"

func newBox(t *testing.T, fill byte) *secret.Box {
	t.Helper()
	b, err := secret.NewBox(bytes.Repeat([]byte{fill}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type env struct {
	t     *testing.T
	store *db.Store
	box   *secret.Box
	reg   *oauth.Registry
	mgr   *idp.Manager
}

func newEnv(t *testing.T, envCreds map[string]config.OAuthCredentials) *env {
	t.Helper()
	store := testdb.New(t)
	box := newBox(t, 1)
	reg := oauth.NewRegistry()
	mgr := &idp.Manager{
		Env: envCreds, Store: store, Box: box, StateKeyOK: true, Origin: origin, Registry: reg,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return &env{t: t, store: store, box: box, reg: reg, mgr: mgr}
}

// row inserts a provider row with a client secret sealed by box.
func (e *env) row(box *secret.Box, name string, kind sqlc.AuthProviderKind, enabled bool) sqlc.AuthProvider {
	e.t.Helper()
	enc, err := box.Seal([]byte("client-secret"), idp.SecretAAD(name))
	if err != nil {
		e.t.Fatal(err)
	}
	p := sqlc.CreateAuthProviderRowParams{
		Name: name, Kind: kind, ClientID: "id", ClientSecretEnc: enc, Enabled: enabled, Scopes: []string{"openid", "email"},
	}
	if kind == sqlc.AuthProviderKindOidc {
		p.Issuer = pgtype.Text{String: "http://127.0.0.1:1/" + name, Valid: true}
	}
	r, err := e.store.CreateAuthProviderRow(context.Background(), p)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *env) reload() {
	e.t.Helper()
	if err := e.mgr.Reload(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) names() []string {
	var out []string
	for _, p := range e.reg.List() {
		out = append(out, p.Name())
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

var envCreds = map[string]config.OAuthCredentials{
	"google":    {ClientID: "i", ClientSecret: "s"},
	"authentik": {ClientID: "i", ClientSecret: "s", Issuer: "http://127.0.0.1:1/a", Scopes: config.DefaultOIDCScopes},
}

func TestReloadMergesEnvAndDatabase(t *testing.T) {
	e := newEnv(t, envCreds)
	e.row(e.box, "keycloak", sqlc.AuthProviderKindOidc, true)
	e.row(e.box, "work-google", sqlc.AuthProviderKindGoogle, true)
	e.reload()

	if got := e.names(); !eq(got, []string{"authentik", "google", "keycloak", "work-google"}) {
		t.Fatalf("providers = %v", got)
	}
	if p, _ := e.reg.Get("work-google"); p.DisplayName() != "Google" {
		t.Fatalf("display name = %q", p.DisplayName())
	}
	if len(e.mgr.LoadErrors()) != 0 {
		t.Fatalf("load errors: %v", e.mgr.LoadErrors())
	}
	if !e.mgr.IsEnv("google") || e.mgr.IsEnv("keycloak") {
		t.Fatal("IsEnv is wrong")
	}
	if r := e.mgr.ManagementDisabledReason(); r != "" {
		t.Fatalf("reason = %q", r)
	}
}

func TestEnvWinsOnNameClash(t *testing.T) {
	e := newEnv(t, envCreds)
	e.row(e.box, "google", sqlc.AuthProviderKindGoogle, true)
	e.reload()

	if got := e.names(); !eq(got, []string{"authentik", "google"}) {
		t.Fatalf("providers = %v", got)
	}
	if got := e.mgr.LoadErrors()["google"]; got != "overridden by env" {
		t.Fatalf("load error = %q", got)
	}
}

func TestDisabledRowIsSkipped(t *testing.T) {
	e := newEnv(t, nil)
	e.row(e.box, "off", sqlc.AuthProviderKindOidc, false)
	e.row(e.box, "on", sqlc.AuthProviderKindOidc, true)
	e.reload()

	if got := e.names(); !eq(got, []string{"on"}) {
		t.Fatalf("providers = %v", got)
	}
	if len(e.mgr.LoadErrors()) != 0 {
		t.Fatalf("a disabled row has no load error: %v", e.mgr.LoadErrors())
	}
}

func TestWrongKeyGivesLoadError(t *testing.T) {
	e := newEnv(t, envCreds)
	e.row(newBox(t, 2), "keycloak", sqlc.AuthProviderKindOidc, true)
	e.row(e.box, "okta", sqlc.AuthProviderKindOidc, true)
	e.reload()

	if got := e.names(); !eq(got, []string{"authentik", "google", "okta"}) {
		t.Fatalf("providers = %v", got)
	}
	want := "cannot decrypt client secret (was SECRET_KEY changed?)"
	if got := e.mgr.LoadErrors()["keycloak"]; got != want {
		t.Fatalf("load error = %q", got)
	}
}

func TestRowCopiedToAnotherNameDoesNotOpen(t *testing.T) {
	e := newEnv(t, nil)
	r := e.row(e.box, "one", sqlc.AuthProviderKindOidc, true)
	_, err := e.store.CreateAuthProviderRow(context.Background(), sqlc.CreateAuthProviderRowParams{
		Name: "two", Kind: r.Kind, Issuer: r.Issuer, ClientID: r.ClientID, ClientSecretEnc: r.ClientSecretEnc,
		Scopes: r.Scopes, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.reload()
	if got := e.names(); !eq(got, []string{"one"}) || e.mgr.LoadErrors()["two"] == "" {
		t.Fatalf("providers = %v, errors = %v", got, e.mgr.LoadErrors())
	}
}

func TestManagementDisabled(t *testing.T) {
	e := newEnv(t, envCreds)
	e.row(e.box, "keycloak", sqlc.AuthProviderKindOidc, true)

	e.mgr.Box = nil
	e.reload()
	if e.mgr.ManagementDisabledReason() == "" || e.mgr.LoadErrors()["keycloak"] != e.mgr.ManagementDisabledReason() {
		t.Fatalf("no key: reason %q, errors %v", e.mgr.ManagementDisabledReason(), e.mgr.LoadErrors())
	}
	if got := e.names(); !eq(got, []string{"authentik", "google"}) {
		t.Fatalf("no key: providers = %v", got)
	}

	e.mgr.Box, e.mgr.StateKeyOK = e.box, false
	e.reload()
	if e.mgr.ManagementDisabledReason() == "" || e.mgr.LoadErrors()["keycloak"] != e.mgr.ManagementDisabledReason() {
		t.Fatalf("no state secret: reason %q, errors %v", e.mgr.ManagementDisabledReason(), e.mgr.LoadErrors())
	}
	if got := e.names(); !eq(got, []string{"authentik", "google"}) {
		t.Fatalf("no state secret: providers = %v", got)
	}

	e.mgr.StateKeyOK = true
	e.reload()
	if got := e.names(); !eq(got, []string{"authentik", "google", "keycloak"}) || len(e.mgr.LoadErrors()) != 0 {
		t.Fatalf("recovered: providers = %v, errors = %v", got, e.mgr.LoadErrors())
	}
}

func TestUnchangedProviderIsReused(t *testing.T) {
	e := newEnv(t, envCreds)
	e.row(e.box, "keycloak", sqlc.AuthProviderKindOidc, true)
	e.row(e.box, "okta", sqlc.AuthProviderKindOidc, true)
	e.reload()
	kc1, _ := e.reg.Get("keycloak")
	ok1, _ := e.reg.Get("okta")
	g1, _ := e.reg.Get("google")

	// Change one row. The others must keep their instances.
	if _, err := e.store.UpdateAuthProviderRow(context.Background(), sqlc.UpdateAuthProviderRowParams{
		Name: "okta", DisplayName: "Okta SSO", Issuer: pgtype.Text{String: "http://127.0.0.1:1/okta", Valid: true},
		ClientID: "id", Scopes: []string{"openid"}, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	e.reload()
	kc2, _ := e.reg.Get("keycloak")
	ok2, _ := e.reg.Get("okta")
	g2, _ := e.reg.Get("google")
	if kc1 != kc2 || g1 != g2 {
		t.Fatal("unchanged providers must keep their instance")
	}
	if ok1 == ok2 || ok2.DisplayName() != "Okta SSO" {
		t.Fatalf("changed provider must be rebuilt, display = %q", ok2.DisplayName())
	}
}

func TestDatabaseErrorKeepsSnapshot(t *testing.T) {
	e := newEnv(t, envCreds)
	e.row(e.box, "keycloak", sqlc.AuthProviderKindOidc, true)
	e.reload()
	before := e.names()

	e.store.Close() // every query fails now
	if err := e.mgr.Reload(context.Background()); err == nil {
		t.Fatal("Reload must return the database error")
	}
	if got := e.names(); !eq(got, before) {
		t.Fatalf("providers = %v, want %v", got, before)
	}
}
