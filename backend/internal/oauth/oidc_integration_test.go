//go:build integration

package oauth_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/clock"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth/oauthtest"
	"github.com/dusansimic/piggy-bank/backend/internal/testdb"
)

// oidcEnv runs the real handler with an OIDC provider that talks to a fake identity provider.
type oidcEnv struct {
	t     *testing.T
	store *db.Store
	idp   *oauthtest.OIDC
	mux   *http.ServeMux
	n     int
}

func newOIDCEnv(t *testing.T, trust bool) *oidcEnv {
	t.Helper()
	store := testdb.New(t)
	clk := clock.NewFake(time.Now())
	idp := oauthtest.NewOIDC(t)
	prov := oauth.NewOIDC(oauth.OIDCConfig{
		Name: "authentik", Issuer: idp.Issuer(), ClientID: idp.ClientID, ClientSecret: idp.ClientSecret,
		CallbackURL: "https://piggy.example/auth/authentik/callback", Scopes: []string{"openid", "email", "profile"},
		TrustEmail: trust, Now: clk.Now,
	})
	mux := http.NewServeMux()
	oauth.NewHandler(oauth.Handler{
		Store: store, Sessions: auth.NewManager(store, clk, true), Providers: oauth.NewRegistry(prov), Clock: clk,
		StateKey: []byte("0123456789abcdef0123456789abcdef"), Secure: true,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}).Register(mux)
	return &oidcEnv{t: t, store: store, idp: idp, mux: mux}
}

func (e *oidcEnv) do(path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, http.NoBody)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	e.n++
	req.RemoteAddr = fmt.Sprintf("192.0.2.%d:4000", e.n%250+1)
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

// login does begin, the identity provider step and the callback for a user with these claims.
func (e *oidcEnv) login(claims map[string]any) *httptest.ResponseRecorder {
	e.t.Helper()
	rec := e.do("/auth/authentik?intent=login")
	if rec.Code != http.StatusSeeOther {
		e.t.Fatalf("begin: status %d, location %q", rec.Code, location(rec))
	}
	authURL := location(rec)
	if !strings.HasPrefix(authURL, e.idp.Issuer()+"/authorize?") {
		e.t.Fatalf("begin: location %q", authURL)
	}
	u, _ := url.Parse(authURL)
	code := e.idp.Authorize(authURL, claims)
	return e.do("/auth/authentik/callback?code="+url.QueryEscape(code)+"&state="+url.QueryEscape(u.Query().Get("state")),
		cookie(rec, oauth.StateCookieName))
}

func (e *oidcEnv) invite(email string) sqlc.User {
	e.t.Helper()
	u := testdb.NewUser(e.t, e.store)
	_, err := e.store.CreateIdentity(context.Background(), sqlc.CreateIdentityParams{
		ID: testdb.NewID(e.t), UserID: u.ID, Provider: "authentik", Email: pgtype.Text{String: email, Valid: true},
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return u
}

func TestOIDCLoginClaimsInviteWithVerifiedEmail(t *testing.T) {
	e := newOIDCEnv(t, false)
	u := e.invite("alice@example.com")
	rec := e.login(map[string]any{"sub": "ak-1", "email": "Alice@Example.com", "email_verified": true})
	if location(rec) != "/" || cookie(rec, auth.CookieName) == nil {
		t.Fatalf("login failed: %d %q", rec.Code, location(rec))
	}
	ids, err := e.store.ListIdentitiesByUser(context.Background(), u.ID)
	if err != nil || len(ids) != 1 || ids[0].ProviderUserID.String != "ak-1" {
		t.Fatalf("invite not claimed: %+v, %v", ids, err)
	}
	// Second login by the subject, with no email at all.
	rec = e.login(map[string]any{"sub": "ak-1"})
	if location(rec) != "/" || cookie(rec, auth.CookieName) == nil {
		t.Fatalf("second login failed: %q", location(rec))
	}
}

func TestOIDCUnverifiedEmailCannotClaimInvite(t *testing.T) {
	for name, claims := range map[string]map[string]any{
		"false":   {"sub": "ak-2", "email": "bob@example.com", "email_verified": false},
		"missing": {"sub": "ak-2", "email": "bob@example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newOIDCEnv(t, false)
			u := e.invite("bob@example.com")
			rec := e.login(claims)
			if location(rec) != "/login?error=not_linked" || cookie(rec, auth.CookieName) != nil {
				t.Fatalf("location %q", location(rec))
			}
			if ids, _ := e.store.ListIdentitiesByUser(context.Background(), u.ID); len(ids) != 1 || ids[0].ProviderUserID.Valid {
				t.Fatalf("invite must stay unclaimed: %+v", ids)
			}
		})
	}
}

func TestOIDCTrustEmailClaimsInviteWithoutVerifiedClaim(t *testing.T) {
	e := newOIDCEnv(t, true)
	e.invite("carol@example.com")
	rec := e.login(map[string]any{"sub": "ak-3", "email": "carol@example.com"})
	if location(rec) != "/" || cookie(rec, auth.CookieName) == nil {
		t.Fatalf("login failed: %q", location(rec))
	}
}

func TestOIDCIdTokenForAnotherClientIsRejected(t *testing.T) {
	e := newOIDCEnv(t, true)
	e.invite("dave@example.com")
	rec := e.login(map[string]any{"sub": "ak-4", "email": "dave@example.com", "aud": "other-client"})
	if location(rec) != "/login?error=oauth_failed" || cookie(rec, auth.CookieName) != nil {
		t.Fatalf("location %q", location(rec))
	}
}

func TestOIDCUnavailableIdentityProvider(t *testing.T) {
	e := newOIDCEnv(t, false)
	e.idp.SetDown(true)
	rec := e.do("/auth/authentik?intent=login")
	if location(rec) != "/login?error=provider_unavailable" {
		t.Fatalf("login location %q", location(rec))
	}
	if cookie(rec, oauth.StateCookieName) != nil {
		t.Fatal("no state cookie expected")
	}
	// The link flow goes to /settings. It needs a session first, so it is sent to /login without one.
	if loc := location(e.do("/auth/authentik?intent=link")); loc != "/login?error=login_required" {
		t.Fatalf("link without session: %q", loc)
	}
}
