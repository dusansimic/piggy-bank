//go:build integration

package oauth_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/clock"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	"github.com/dusansimic/piggy-bank/backend/internal/idp"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth/oauthtest"
	"github.com/dusansimic/piggy-bank/backend/internal/secret"
	"github.com/dusansimic/piggy-bank/backend/internal/testdb"
)

type env struct {
	t        *testing.T
	store    *db.Store
	clk      *clock.Fake
	sessions *auth.Manager
	mux      *http.ServeMux
	fake     *oauthtest.Fake
	requests int  // each request gets its own client IP, unless sameIP is set
	sameIP   bool // for the rate limit test
}

func newEnv(t *testing.T) *env {
	t.Helper()
	store := testdb.New(t)
	clk := clock.NewFake(time.Now())
	fake := oauthtest.New("google")
	sessions := auth.NewManager(store, clk, true)
	mux := http.NewServeMux()
	oauth.NewHandler(oauth.Handler{
		Store: store, Sessions: sessions, Providers: oauth.NewRegistry(fake), Clock: clk,
		StateKey: []byte("0123456789abcdef0123456789abcdef"), Secure: true,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}).Register(mux)
	return &env{t: t, store: store, clk: clk, sessions: sessions, mux: mux, fake: fake}
}

func (e *env) do(path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, http.NoBody)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	e.requests++
	if e.sameIP {
		req.RemoteAddr = "192.0.2.1:4000"
	} else {
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:4000", e.requests%250+1) // stay below the per-IP callback limit
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

// begin runs /auth/google?query and returns the state cookie and the state parameter.
func (e *env) begin(query string, cookies ...*http.Cookie) (*http.Cookie, string) {
	e.t.Helper()
	rec := e.do("/auth/google?"+query, cookies...)
	if rec.Code != http.StatusSeeOther {
		e.t.Fatalf("begin: status %d, body %q", rec.Code, rec.Body.String())
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || loc.Host != "google.example" {
		e.t.Fatalf("begin: location %q", rec.Header().Get("Location"))
	}
	c := cookie(rec, oauth.StateCookieName)
	if c == nil || c.Value == "" {
		e.t.Fatal("begin: no state cookie")
	}
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 600 {
		e.t.Fatalf("state cookie flags: %+v", c)
	}
	return c, loc.Query().Get("state")
}

func (e *env) callback(code, state string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("/auth/google/callback?code="+url.QueryEscape(code)+"&state="+url.QueryEscape(state), cookies...)
}

// loginFlow does begin + callback for intent=login.
func (e *env) loginFlow(code string, extraQuery string) *httptest.ResponseRecorder {
	e.t.Helper()
	sc, state := e.begin("intent=login" + extraQuery)
	return e.callback(code, state, sc)
}

func cookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func location(rec *httptest.ResponseRecorder) string { return rec.Header().Get("Location") }

func (e *env) assertNoSession(rec *httptest.ResponseRecorder) {
	e.t.Helper()
	if c := cookie(rec, auth.CookieName); c != nil {
		e.t.Fatalf("no session cookie expected, got %+v", c)
	}
}

func (e *env) sessionCount() int {
	e.t.Helper()
	var n int
	if err := e.store.Pool().QueryRow(context.Background(), "SELECT count(*) FROM sessions").Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) userCount() int64 {
	e.t.Helper()
	n, err := e.store.CountUsers(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) linked(userID uuid.UUID, uid, email string) sqlc.UserIdentity {
	e.t.Helper()
	i, err := e.store.CreateIdentity(context.Background(), sqlc.CreateIdentityParams{
		ID: testdb.NewID(e.t), UserID: userID, Provider: "google",
		ProviderUserID: pgtype.Text{String: uid, Valid: uid != ""}, Email: pgtype.Text{String: email, Valid: email != ""},
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return i
}

func (e *env) identities(userID uuid.UUID) []sqlc.UserIdentity {
	e.t.Helper()
	l, err := e.store.ListIdentitiesByUser(context.Background(), userID)
	if err != nil {
		e.t.Fatal(err)
	}
	return l
}

func TestUnknownProvider(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("/auth/github"); rec.Code != http.StatusNotFound {
		t.Fatalf("begin: status %d", rec.Code)
	}
	if rec := e.do("/auth/github/callback?code=x&state=y"); rec.Code != http.StatusNotFound {
		t.Fatalf("callback: status %d", rec.Code)
	}
	if rec := e.do("/auth/google?intent=nuke"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad intent: status %d", rec.Code)
	}
}

func TestBadStateRejected(t *testing.T) {
	e := newEnv(t)
	u := testdb.NewUser(t, e.store)
	e.linked(u.ID, "g-1", "")
	e.fake.Allow("c1", oauth.Profile{ProviderUserID: "g-1"})

	sc, state := e.begin("intent=login")

	tests := []struct {
		name string
		do   func() *httptest.ResponseRecorder
	}{
		{"state parameter differs", func() *httptest.ResponseRecorder { return e.callback("c1", "other-state", sc) }},
		{"no state parameter", func() *httptest.ResponseRecorder { return e.callback("c1", "", sc) }},
		{"no state cookie", func() *httptest.ResponseRecorder { return e.callback("c1", state) }},
		{"tampered cookie", func() *httptest.ResponseRecorder {
			bad := *sc
			bad.Value = "x" + sc.Value
			return e.callback("c1", state, &bad)
		}},
		{"cookie for another key", func() *httptest.ResponseRecorder {
			v, _ := oauth.SealState([]byte("another-another-another-another-!!"), oauth.State{
				Nonce: state, Provider: "google", Intent: oauth.IntentLogin, Return: "/", Expires: e.clk.Now().Add(time.Hour).Unix(),
			})
			return e.callback("c1", state, &http.Cookie{Name: oauth.StateCookieName, Value: v})
		}},
		{"cookie for another provider", func() *httptest.ResponseRecorder {
			v, _ := oauth.SealState([]byte("0123456789abcdef0123456789abcdef"), oauth.State{
				Nonce: state, Provider: "github", Intent: oauth.IntentLogin, Return: "/", Expires: e.clk.Now().Add(time.Hour).Unix(),
			})
			return e.callback("c1", state, &http.Cookie{Name: oauth.StateCookieName, Value: v})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := tt.do()
			if loc := location(rec); rec.Code != http.StatusSeeOther || !strings.HasSuffix(loc, "error=invalid_state") {
				t.Fatalf("status %d, location %q; want redirect with error=invalid_state", rec.Code, loc)
			}
			e.assertNoSession(rec)
		})
	}

	t.Run("expired cookie", func(t *testing.T) {
		e.clk.Advance(11 * time.Minute)
		rec := e.callback("c1", state, sc)
		if !strings.HasSuffix(location(rec), "error=invalid_state") {
			t.Fatalf("location %q", location(rec))
		}
		e.assertNoSession(rec)
	})
	if n := e.sessionCount(); n != 0 {
		t.Fatalf("%d sessions created by rejected flows", n)
	}
}

func TestKnownIdentityLogsIn(t *testing.T) {
	e := newEnv(t)
	u := testdb.NewUser(t, e.store)
	other := testdb.NewUser(t, e.store)
	e.linked(u.ID, "g-1", "old@example.com")
	// The email in the profile is a different (unverified) address: login is by provider user id only.
	e.fake.Allow("c1", oauth.Profile{ProviderUserID: "g-1", Email: other.Username + "@example.com"})

	rec := e.loginFlow("c1", "")
	if rec.Code != http.StatusSeeOther || location(rec) != "/" {
		t.Fatalf("status %d, location %q", rec.Code, location(rec))
	}
	c := cookie(rec, auth.CookieName)
	if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
		t.Fatalf("session cookie flags: %+v", c)
	}
	p, err := e.sessions.Validate(context.Background(), c.Value)
	if err != nil || p.User.ID != u.ID {
		t.Fatalf("Validate() = %+v, %v; want user %s", p, err, u.ID)
	}
	if sc := cookie(rec, oauth.StateCookieName); sc == nil || sc.MaxAge >= 0 {
		t.Fatalf("state cookie must be deleted after use, got %+v", sc)
	}
	ids := e.identities(u.ID)
	if len(ids) != 1 || !ids[0].LastLoginAt.Valid {
		t.Fatalf("last_login_at not set: %+v", ids)
	}
}

func TestInviteClaimedOnceWithVerifiedEmail(t *testing.T) {
	e := newEnv(t)
	u := testdb.NewUser(t, e.store)
	e.linked(u.ID, "", "alice@example.com") // invite
	e.fake.Allow("first", oauth.Profile{ProviderUserID: "g-2", Email: "Alice@Example.com", EmailVerified: true})
	e.fake.Allow("again", oauth.Profile{ProviderUserID: "g-2", Email: "alice-new@example.com", EmailVerified: true})
	e.fake.Allow("thief", oauth.Profile{ProviderUserID: "g-3", Email: "alice@example.com", EmailVerified: true})

	rec := e.loginFlow("first", "")
	if location(rec) != "/" || cookie(rec, auth.CookieName) == nil {
		t.Fatalf("claim failed: %d %q", rec.Code, location(rec))
	}
	ids := e.identities(u.ID)
	if len(ids) != 1 || ids[0].ProviderUserID.String != "g-2" {
		t.Fatalf("invite not claimed: %+v", ids)
	}

	// The same provider account logs in again by id, even with a new email.
	if rec := e.loginFlow("again", ""); location(rec) != "/" || cookie(rec, auth.CookieName) == nil {
		t.Fatalf("second login: %q", location(rec))
	}
	// Another account with the same verified email cannot claim it again.
	rec = e.loginFlow("thief", "")
	if !strings.HasSuffix(location(rec), "/login?error=not_linked") {
		t.Fatalf("second claim location %q", location(rec))
	}
	e.assertNoSession(rec)
	if ids := e.identities(u.ID); len(ids) != 1 || ids[0].ProviderUserID.String != "g-2" {
		t.Fatalf("identity changed: %+v", ids)
	}
}

func TestUnverifiedEmailCannotClaimInvite(t *testing.T) {
	e := newEnv(t)
	u := testdb.NewUser(t, e.store)
	e.linked(u.ID, "", "bob@example.com")
	e.fake.Allow("c", oauth.Profile{ProviderUserID: "g-4", Email: "bob@example.com", EmailVerified: false})

	rec := e.loginFlow("c", "")
	if location(rec) != "/login?error=not_linked" {
		t.Fatalf("location %q", location(rec))
	}
	e.assertNoSession(rec)
	if ids := e.identities(u.ID); len(ids) != 1 || ids[0].ProviderUserID.Valid {
		t.Fatalf("invite must stay unclaimed: %+v", ids)
	}
}

func TestUnknownIdentityNeverCreatesUser(t *testing.T) {
	e := newEnv(t)
	testdb.NewUser(t, e.store)
	before := e.userCount()
	e.fake.Allow("c", oauth.Profile{ProviderUserID: "g-9", Email: "nobody@example.com", EmailVerified: true})

	rec := e.loginFlow("c", "")
	if location(rec) != "/login?error=not_linked" {
		t.Fatalf("location %q", location(rec))
	}
	e.assertNoSession(rec)
	if got := e.userCount(); got != before {
		t.Fatalf("user count changed from %d to %d", before, got)
	}
}

func TestProviderErrorAndFailedExchange(t *testing.T) {
	e := newEnv(t)
	sc, state := e.begin("intent=login")
	rec := e.do("/auth/google/callback?error=access_denied&state="+url.QueryEscape(state), sc)
	if location(rec) != "/login?error=oauth_denied" {
		t.Fatalf("location %q", location(rec))
	}
	sc, state = e.begin("intent=login")
	rec = e.callback("unknown-code", state, sc)
	if location(rec) != "/login?error=oauth_failed" {
		t.Fatalf("location %q", location(rec))
	}
	e.assertNoSession(rec)
}

func TestLinkWhileLoggedIn(t *testing.T) {
	e := newEnv(t)
	u := testdb.NewUser(t, e.store)
	token, sess, err := e.sessions.Create(context.Background(), u.ID, "ua", netip.Addr{})
	_ = sess
	if err != nil {
		t.Fatal(err)
	}
	session := &http.Cookie{Name: auth.CookieName, Value: token}
	e.fake.Allow("c", oauth.Profile{ProviderUserID: "g-5", Email: "me@example.com"})

	sc, state := e.begin("intent=link", session)
	rec := e.callback("c", state, sc, session)
	if rec.Code != http.StatusSeeOther || location(rec) != "/settings" {
		t.Fatalf("status %d, location %q", rec.Code, location(rec))
	}
	e.assertNoSession(rec) // keeps the current session, makes no new one
	ids := e.identities(u.ID)
	if len(ids) != 1 || ids[0].ProviderUserID.String != "g-5" || ids[0].Email.String != "me@example.com" {
		t.Fatalf("identity not linked: %+v", ids)
	}

	// The linked identity now logs in as this user.
	if rec := e.loginFlow("c", ""); location(rec) != "/" || cookie(rec, auth.CookieName) == nil {
		t.Fatalf("login with linked identity: %q", location(rec))
	}
}

func TestLinkRequiresSession(t *testing.T) {
	e := newEnv(t)
	rec := e.do("/auth/google?intent=link")
	if location(rec) != "/login?error=login_required" {
		t.Fatalf("begin without session: %q", location(rec))
	}
	u := testdb.NewUser(t, e.store)
	token, _, _ := e.sessions.Create(context.Background(), u.ID, "", netip.Addr{})
	session := &http.Cookie{Name: auth.CookieName, Value: token}
	e.fake.Allow("c", oauth.Profile{ProviderUserID: "g-6"})
	sc, state := e.begin("intent=link", session)
	rec = e.callback("c", state, sc) // session cookie missing at the callback
	if location(rec) != "/login?error=login_required" {
		t.Fatalf("callback without session: %q", location(rec))
	}
	if len(e.identities(u.ID)) != 0 {
		t.Fatal("identity must not be linked")
	}
}

func TestLinkFlowStartedByAnotherUserIsRejected(t *testing.T) {
	e := newEnv(t)
	a, b := testdb.NewUser(t, e.store), testdb.NewUser(t, e.store)
	tokA, _, _ := e.sessions.Create(context.Background(), a.ID, "", netip.Addr{})
	tokB, _, _ := e.sessions.Create(context.Background(), b.ID, "", netip.Addr{})
	e.fake.Allow("c", oauth.Profile{ProviderUserID: "g-7"})

	sc, state := e.begin("intent=link", &http.Cookie{Name: auth.CookieName, Value: tokA})
	rec := e.callback("c", state, sc, &http.Cookie{Name: auth.CookieName, Value: tokB})
	if location(rec) != "/settings?error=invalid_state" {
		t.Fatalf("location %q", location(rec))
	}
	if len(e.identities(a.ID))+len(e.identities(b.ID)) != 0 {
		t.Fatal("nothing must be linked")
	}
}

func TestLinkIdentityOfAnotherUser(t *testing.T) {
	e := newEnv(t)
	owner, me := testdb.NewUser(t, e.store), testdb.NewUser(t, e.store)
	e.linked(owner.ID, "g-8", "owner@example.com")
	tok, _, _ := e.sessions.Create(context.Background(), me.ID, "", netip.Addr{})
	session := &http.Cookie{Name: auth.CookieName, Value: tok}
	e.fake.Allow("c", oauth.Profile{ProviderUserID: "g-8", Email: "owner@example.com", EmailVerified: true})

	sc, state := e.begin("intent=link", session)
	rec := e.callback("c", state, sc, session)
	if location(rec) != "/settings?error=identity_in_use" {
		t.Fatalf("location %q", location(rec))
	}
	if len(e.identities(me.ID)) != 0 || len(e.identities(owner.ID)) != 1 {
		t.Fatal("identities must not change")
	}
}

func TestLinkClaimsOwnInviteAndRejectsSecondAccount(t *testing.T) {
	e := newEnv(t)
	u := testdb.NewUser(t, e.store)
	e.linked(u.ID, "", "invited@example.com")
	tok, _, _ := e.sessions.Create(context.Background(), u.ID, "", netip.Addr{})
	session := &http.Cookie{Name: auth.CookieName, Value: tok}
	e.fake.Allow("one", oauth.Profile{ProviderUserID: "g-10", Email: "different@example.com"})
	e.fake.Allow("two", oauth.Profile{ProviderUserID: "g-11"})

	sc, state := e.begin("intent=link", session)
	if rec := e.callback("one", state, sc, session); location(rec) != "/settings" {
		t.Fatalf("location %q", location(rec))
	}
	ids := e.identities(u.ID)
	if len(ids) != 1 || ids[0].ProviderUserID.String != "g-10" {
		t.Fatalf("invite not filled: %+v", ids)
	}
	sc, state = e.begin("intent=link", session)
	if rec := e.callback("two", state, sc, session); location(rec) != "/settings?error=already_linked" {
		t.Fatalf("location %q", location(rec))
	}
}

func TestReturnPath(t *testing.T) {
	e := newEnv(t)
	u := testdb.NewUser(t, e.store)
	e.linked(u.ID, "g-1", "")
	e.fake.Allow("c", oauth.Profile{ProviderUserID: "g-1"})

	tests := []struct{ ret, want string }{
		{"/accounts/42?tab=a", "/accounts/42?tab=a"},
		{"//evil.example", "/"},
		{"https://evil.example/", "/"},
		{"/\\evil.example", "/"},
		{"javascript:alert(1)", "/"},
		{"", "/"},
	}
	for _, tt := range tests {
		t.Run(tt.ret, func(t *testing.T) {
			rec := e.loginFlow("c", "&return="+url.QueryEscape(tt.ret))
			if got := location(rec); got != tt.want {
				t.Fatalf("Location = %q, want %q", got, tt.want)
			}
			if cookie(rec, auth.CookieName) == nil {
				t.Fatal("login must succeed")
			}
		})
	}
}

func TestCallbackRateLimitPerIP(t *testing.T) {
	e := newEnv(t)
	e.sameIP = true
	for i := range 5 {
		rec := e.callback("x", "y")
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("attempt %d: status %d", i+1, rec.Code)
		}
	}
	if rec := e.callback("x", "y"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("6th attempt: status %d, want 429", rec.Code)
	}
}

// A provider that an admin adds is live at once (no restart): its begin and callback work and
// an invited user can log in. When the row is deleted, the provider is gone again.
func TestProviderAddedThroughManager(t *testing.T) {
	store := testdb.New(t)
	clk := clock.NewFake(time.Now())
	srv := oauthtest.NewOIDC(t)
	box, err := secret.NewBox(bytes.Repeat([]byte{5}, 32))
	if err != nil {
		t.Fatal(err)
	}
	reg := oauth.NewRegistry()
	mgr := &idp.Manager{
		Store: store, Box: box, StateKeyOK: true, Origin: "https://piggy.example", Registry: reg,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	mux := http.NewServeMux()
	oauth.NewHandler(oauth.Handler{
		Store: store, Sessions: auth.NewManager(store, clk, true), Providers: reg, Clock: clk,
		StateKey: []byte("0123456789abcdef0123456789abcdef"), Secure: true,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}).Register(mux)
	e := &oidcEnv{t: t, store: store, idp: srv, mux: mux}

	if rec := e.do("/auth/authentik?intent=login"); rec.Code != http.StatusNotFound {
		t.Fatalf("before: status %d", rec.Code)
	}

	enc, err := box.Seal([]byte(srv.ClientSecret), idp.SecretAAD("authentik"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAuthProviderRow(context.Background(), sqlc.CreateAuthProviderRowParams{
		Name: "authentik", Kind: sqlc.AuthProviderKindOidc, Issuer: pgtype.Text{String: srv.Issuer(), Valid: true},
		ClientID: srv.ClientID, ClientSecretEnc: enc, Scopes: []string{"openid", "email", "profile"}, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}

	u := e.invite("erin@example.com")
	rec := e.login(map[string]any{"sub": "ak-9", "email": "erin@example.com", "email_verified": true})
	if location(rec) != "/" || cookie(rec, auth.CookieName) == nil {
		t.Fatalf("login failed: %d %q", rec.Code, location(rec))
	}
	if got := srv.RedirectURI(); got != "https://piggy.example/auth/authentik/callback" {
		t.Fatalf("redirect_uri = %q", got)
	}
	if ids, err := store.ListIdentitiesByUser(context.Background(), u.ID); err != nil || len(ids) != 1 || ids[0].ProviderUserID.String != "ak-9" {
		t.Fatalf("invite not claimed: %+v, %v", ids, err)
	}

	if _, err := store.DeleteAuthProviderRow(context.Background(), "authentik"); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec := e.do("/auth/authentik?intent=login"); rec.Code != http.StatusNotFound {
		t.Fatalf("after delete: status %d", rec.Code)
	}
}
