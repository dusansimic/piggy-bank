//go:build integration

package service_test

import (
	"context"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectinprocess"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/clock"
	"github.com/dusansimic/piggy-bank/backend/internal/config"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
	"github.com/dusansimic/piggy-bank/backend/internal/httpserver"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth/oauthtest"
	"github.com/dusansimic/piggy-bank/backend/internal/testdb"
)

const testPassword = "correct horse battery"

// passwordHash hashes once per test binary: argon2id is slow on purpose.
var passwordHash = sync.OnceValue(func() string {
	h, err := auth.HashPassword(testPassword)
	if err != nil {
		panic(err)
	}
	return h
})

type env struct {
	t     *testing.T
	store *db.Store
	clk   *clock.Fake
	Auth  piggybankv1connect.AuthServiceClient
	Admin piggybankv1connect.AdminServiceClient

	Currency  piggybankv1connect.CurrencyServiceClient
	Account   piggybankv1connect.AccountServiceClient
	Envelope  piggybankv1connect.EnvelopeServiceClient
	Deposit   piggybankv1connect.DepositServiceClient
	Preset    piggybankv1connect.SplitPresetServiceClient
	Expense   piggybankv1connect.ExpenseServiceClient
	Limit     piggybankv1connect.LimitServiceClient
	Recurring piggybankv1connect.RecurringExpenseServiceClient
}

func newEnv(t *testing.T) *env {
	t.Helper()
	store := testdb.New(t)
	clk := clock.NewFake(time.Now())
	server := httpserver.NewConnectServer(httpserver.Deps{
		Config:    config.Config{CookieSecure: true},
		Store:     store,
		Clock:     clk,
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Providers: oauth.NewRegistry(oauthtest.New("google"), oauthtest.New("github")),
	})
	client := connect.NewClient(connectinprocess.New(server))
	return &env{
		t: t, store: store, clk: clk,
		Auth:  piggybankv1connect.NewAuthServiceClient(client),
		Admin: piggybankv1connect.NewAdminServiceClient(client),

		Currency:  piggybankv1connect.NewCurrencyServiceClient(client),
		Account:   piggybankv1connect.NewAccountServiceClient(client),
		Envelope:  piggybankv1connect.NewEnvelopeServiceClient(client),
		Deposit:   piggybankv1connect.NewDepositServiceClient(client),
		Preset:    piggybankv1connect.NewSplitPresetServiceClient(client),
		Expense:   piggybankv1connect.NewExpenseServiceClient(client),
		Limit:     piggybankv1connect.NewLimitServiceClient(client),
		Recurring: piggybankv1connect.NewRecurringExpenseServiceClient(client),
	}
}

// user inserts a user with the test password.
func (e *env) user(opts ...testdb.UserOption) sqlc.User {
	e.t.Helper()
	return testdb.NewUser(e.t, e.store, append([]testdb.UserOption{testdb.WithPasswordHash(passwordHash())}, opts...)...)
}

func (e *env) admin() sqlc.User { return e.user(testdb.WithRole(sqlc.UserRoleAdmin)) }

// loginResult is what a client sees after Login.
type loginResult struct {
	Token  string
	Cookie *http.Cookie
	User   *piggybankv1.User
}

func (e *env) login(username, password string) (loginResult, error) {
	e.t.Helper()
	ctx, info := connect.NewClientContext(context.Background())
	res, err := e.Auth.Login(ctx, &piggybankv1.LoginRequest{Username: username, Password: password})
	if err != nil {
		return loginResult{}, err
	}
	c := setCookie(info, auth.CookieName)
	if c == nil {
		e.t.Fatal("Login did not set the session cookie")
	}
	return loginResult{Token: c.Value, Cookie: c, User: res.GetUser()}, nil
}

func (e *env) mustLogin(u sqlc.User) loginResult {
	e.t.Helper()
	r, err := e.login(u.Username, testPassword)
	if err != nil {
		e.t.Fatalf("login %s: %v", u.Username, err)
	}
	return r
}

// setCookie finds a Set-Cookie of the response.
func setCookie(info *connect.CallInfo, name string) *http.Cookie {
	res := http.Response{Header: http.Header{"Set-Cookie": info.ResponseHeader().Values("Set-Cookie")}}
	for _, c := range res.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// as returns a context that sends the session cookie.
func as(token string) (context.Context, *connect.CallInfo) {
	ctx, info := connect.NewClientContext(context.Background())
	if token != "" {
		info.RequestHeader().Set("Cookie", auth.CookieName+"="+token)
	}
	return ctx, info
}

func wantCode(t *testing.T, err error, code connect.Code) {
	t.Helper()
	if got := connect.CodeOf(err); err == nil || got != code {
		t.Fatalf("error = %v (code %v), want code %v", err, got, code)
	}
}

func (e *env) sessionRow(token string) (sqlc.Session, bool) {
	e.t.Helper()
	var s sqlc.Session
	err := e.store.Pool().QueryRow(context.Background(),
		"SELECT id, user_id, created_at, last_seen_at, expires_at, user_agent FROM sessions WHERE id = $1", auth.TokenID(token),
	).Scan(&s.ID, &s.UserID, &s.CreatedAt, &s.LastSeenAt, &s.ExpiresAt, &s.UserAgent)
	return s, err == nil
}

func TestLoginOK(t *testing.T) {
	e := newEnv(t)
	u := e.user(testdb.WithTimezone("Europe/Belgrade"))
	r := e.mustLogin(u)

	if r.User.GetUsername() != u.Username || !r.User.GetHasPassword() || r.User.GetTimezone() != "Europe/Belgrade" {
		t.Fatalf("user = %v", r.User)
	}
	c := r.Cookie
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge <= 0 {
		t.Fatalf("cookie flags: %+v", c)
	}
	if len(r.Token) != 43 {
		t.Fatalf("token length = %d", len(r.Token))
	}
	// Only the sha256 of the token is stored.
	s, ok := e.sessionRow(r.Token)
	if !ok || s.UserID != u.ID || hex.EncodeToString(s.ID) == r.Token {
		t.Fatalf("session row: %+v ok=%v", s, ok)
	}
	var tokenInDB int
	if err := e.store.Pool().QueryRow(context.Background(),
		"SELECT count(*) FROM sessions WHERE encode(id,'escape') = $1 OR user_agent = $1", r.Token).Scan(&tokenInDB); err != nil || tokenInDB != 0 {
		t.Fatalf("token must not be stored: %d %v", tokenInDB, err)
	}

	ctx, _ := as(r.Token)
	me, err := e.Auth.GetMe(ctx, &piggybankv1.GetMeRequest{})
	if err != nil || me.GetUser().GetId() != u.ID.String() {
		t.Fatalf("GetMe() = %v, %v", me, err)
	}
}

func TestLoginCookieNotSecureWhenConfigured(t *testing.T) {
	store := testdb.New(t)
	server := httpserver.NewConnectServer(httpserver.Deps{Config: config.Config{CookieSecure: false}, Store: store, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	client := piggybankv1connect.NewAuthServiceClient(connect.NewClient(connectinprocess.New(server)))
	u := testdb.NewUser(t, store, testdb.WithPasswordHash(passwordHash()))
	ctx, info := connect.NewClientContext(context.Background())
	if _, err := client.Login(ctx, &piggybankv1.LoginRequest{Username: u.Username, Password: testPassword}); err != nil {
		t.Fatal(err)
	}
	if c := setCookie(info, auth.CookieName); c == nil || c.Secure || !c.HttpOnly {
		t.Fatalf("cookie: %+v", c)
	}
}

func TestLoginFailuresLookAlike(t *testing.T) {
	e := newEnv(t)
	u := e.user()
	oauthOnly := testdb.NewUser(t, e.store)

	_, errBadPW := e.login(u.Username, "wrong password!!")
	_, errNoUser := e.login("nobody", testPassword)
	_, errOAuthOnly := e.login(oauthOnly.Username, testPassword)
	_, errEmpty := e.login("", "")
	for _, err := range []error{errBadPW, errNoUser, errOAuthOnly, errEmpty} {
		wantCode(t, err, connect.CodeUnauthenticated)
	}
	want := errBadPW.Error()
	for _, err := range []error{errNoUser, errOAuthOnly, errEmpty} {
		if err.Error() != want {
			t.Fatalf("error text %q differs from %q", err.Error(), want)
		}
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t)
	u := e.user()
	for range 5 {
		_, err := e.login(u.Username, "wrong password!!")
		wantCode(t, err, connect.CodeUnauthenticated)
	}
	// 6th attempt is blocked, even with the right password.
	_, err := e.login(u.Username, testPassword)
	wantCode(t, err, connect.CodeResourceExhausted)
	// Refill: one attempt per 12 seconds.
	e.clk.Advance(13 * time.Second)
	if _, err := e.login(u.Username, testPassword); err != nil {
		t.Fatalf("login after refill: %v", err)
	}
}

func TestUnauthenticated(t *testing.T) {
	e := newEnv(t)
	_, err := e.Auth.GetMe(context.Background(), &piggybankv1.GetMeRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)

	ctx, info := as("not-a-real-token")
	_, err = e.Auth.GetMe(ctx, &piggybankv1.GetMeRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
	if c := setCookie(info, auth.CookieName); c == nil || c.MaxAge >= 0 {
		t.Fatalf("an invalid cookie must be cleared, got %+v", c)
	}

	// Public procedures work without a session.
	if _, err := e.Auth.ListAuthProviders(context.Background(), &piggybankv1.ListAuthProvidersRequest{}); err != nil {
		t.Fatal(err)
	}
}

func TestSessionExpires(t *testing.T) {
	e := newEnv(t)
	r := e.mustLogin(e.user())
	ctx, _ := as(r.Token)

	e.clk.Advance(29 * 24 * time.Hour)
	if _, err := e.Auth.GetMe(ctx, &piggybankv1.GetMeRequest{}); err != nil {
		t.Fatalf("session must live 29 days idle: %v", err)
	}
	// The call above slid the session, so it lives 30 more days.
	e.clk.Advance(31 * 24 * time.Hour)
	_, err := e.Auth.GetMe(ctx, &piggybankv1.GetMeRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
}

func TestSessionSlidesAtMostHourly(t *testing.T) {
	e := newEnv(t)
	r := e.mustLogin(e.user())
	ctx, _ := as(r.Token)
	before, _ := e.sessionRow(r.Token)

	e.clk.Advance(10 * time.Minute)
	if _, err := e.Auth.GetMe(ctx, &piggybankv1.GetMeRequest{}); err != nil {
		t.Fatal(err)
	}
	same, _ := e.sessionRow(r.Token)
	if !same.ExpiresAt.Equal(before.ExpiresAt) || !same.LastSeenAt.Equal(before.LastSeenAt) {
		t.Fatalf("no update expected within an hour: %+v -> %+v", before, same)
	}

	e.clk.Advance(2 * time.Hour)
	if _, err := e.Auth.GetMe(ctx, &piggybankv1.GetMeRequest{}); err != nil {
		t.Fatal(err)
	}
	after, _ := e.sessionRow(r.Token)
	wantExpiry := e.clk.Now().Add(auth.IdleTimeout)
	if after.ExpiresAt.Sub(wantExpiry).Abs() > time.Second || !after.LastSeenAt.After(before.LastSeenAt) {
		t.Fatalf("session must slide: expires %v, want %v", after.ExpiresAt, wantExpiry)
	}
}

func TestSessionAbsoluteMax(t *testing.T) {
	e := newEnv(t)
	r := e.mustLogin(e.user())
	ctx, _ := as(r.Token)
	created, _ := e.sessionRow(r.Token)

	// Use the session every 29 days: it never idles out, but the 180 day limit still applies.
	for day := 29; day <= 174; day += 29 {
		e.clk.Advance(29 * 24 * time.Hour)
		if _, err := e.Auth.GetMe(ctx, &piggybankv1.GetMeRequest{}); err != nil {
			t.Fatalf("day %d: %v", day, err)
		}
	}
	s, _ := e.sessionRow(r.Token)
	if limit := created.CreatedAt.Add(auth.AbsoluteMax); !s.ExpiresAt.Equal(limit) {
		t.Fatalf("expires_at = %v, want capped at created_at+180d = %v", s.ExpiresAt, limit)
	}
	e.clk.Advance(29 * 24 * time.Hour) // day 203
	_, err := e.Auth.GetMe(ctx, &piggybankv1.GetMeRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
}

func TestLogout(t *testing.T) {
	e := newEnv(t)
	u := e.user()
	r := e.mustLogin(u)
	other := e.mustLogin(u)

	ctx, info := as(r.Token)
	if _, err := e.Auth.Logout(ctx, &piggybankv1.LogoutRequest{}); err != nil {
		t.Fatal(err)
	}
	if c := setCookie(info, auth.CookieName); c == nil || c.MaxAge >= 0 || c.Value != "" {
		t.Fatalf("cookie must be cleared: %+v", c)
	}
	if _, ok := e.sessionRow(r.Token); ok {
		t.Fatal("session row must be deleted")
	}
	_, err := e.Auth.GetMe(ctx, &piggybankv1.GetMeRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
	// Other sessions of the user stay.
	octx, _ := as(other.Token)
	if _, err := e.Auth.GetMe(octx, &piggybankv1.GetMeRequest{}); err != nil {
		t.Fatalf("other session: %v", err)
	}
	// Logout without session fails.
	_, err = e.Auth.Logout(context.Background(), &piggybankv1.LogoutRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
}

func TestListAndRevokeMySessions(t *testing.T) {
	e := newEnv(t)
	u := e.user()
	stranger := e.user()
	s1, s2 := e.mustLogin(u), e.mustLogin(u)
	foreign := e.mustLogin(stranger)

	ctx, _ := as(s1.Token)
	list, err := e.Auth.ListMySessions(ctx, &piggybankv1.ListMySessionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.GetSessions()) != 2 {
		t.Fatalf("sessions = %d, want 2 (only own)", len(list.GetSessions()))
	}
	current := 0
	for _, s := range list.GetSessions() {
		if s.GetCurrent() {
			current++
			if s.GetId() != hex.EncodeToString(auth.TokenID(s1.Token)) {
				t.Fatalf("wrong session marked current: %s", s.GetId())
			}
		}
		if strings.Contains(s.String(), s1.Token) || strings.Contains(s.String(), s2.Token) {
			t.Fatal("token leaked in the session list")
		}
	}
	if current != 1 {
		t.Fatalf("current sessions = %d, want 1", current)
	}

	// Revoke the other session.
	if _, err := e.Auth.RevokeMySession(ctx, &piggybankv1.RevokeMySessionRequest{SessionId: hex.EncodeToString(auth.TokenID(s2.Token))}); err != nil {
		t.Fatal(err)
	}
	ctx2, _ := as(s2.Token)
	_, err = e.Auth.GetMe(ctx2, &piggybankv1.GetMeRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)

	// Sessions of other users and junk ids are NotFound.
	_, err = e.Auth.RevokeMySession(ctx, &piggybankv1.RevokeMySessionRequest{SessionId: hex.EncodeToString(auth.TokenID(foreign.Token))})
	wantCode(t, err, connect.CodeNotFound)
	_, err = e.Auth.RevokeMySession(ctx, &piggybankv1.RevokeMySessionRequest{SessionId: "zz"})
	wantCode(t, err, connect.CodeNotFound)
	fctx, _ := as(foreign.Token)
	if _, err := e.Auth.GetMe(fctx, &piggybankv1.GetMeRequest{}); err != nil {
		t.Fatalf("foreign session must survive: %v", err)
	}
}

func TestAdminService(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	user := e.user()
	admTok, userTok := e.mustLogin(adm), e.mustLogin(user)
	userCtx, _ := as(userTok.Token)
	admCtx, _ := as(admTok.Token)

	t.Run("non-admin is denied", func(t *testing.T) {
		_, err := e.Admin.ListUsers(userCtx, &piggybankv1.ListUsersRequest{})
		wantCode(t, err, connect.CodePermissionDenied)
		_, err = e.Admin.ListSessions(userCtx, &piggybankv1.ListSessionsRequest{})
		wantCode(t, err, connect.CodePermissionDenied)
		_, err = e.Admin.RevokeSession(userCtx, &piggybankv1.RevokeSessionRequest{SessionId: hex.EncodeToString(auth.TokenID(admTok.Token))})
		wantCode(t, err, connect.CodePermissionDenied)
		if _, ok := e.sessionRow(admTok.Token); !ok {
			t.Fatal("denied call must not delete anything")
		}
	})
	t.Run("anonymous is unauthenticated", func(t *testing.T) {
		_, err := e.Admin.ListUsers(context.Background(), &piggybankv1.ListUsersRequest{})
		wantCode(t, err, connect.CodeUnauthenticated)
	})
	t.Run("admin lists", func(t *testing.T) {
		users, err := e.Admin.ListUsers(admCtx, &piggybankv1.ListUsersRequest{})
		if err != nil || len(users.GetUsers()) != 2 {
			t.Fatalf("ListUsers = %v, %v", users, err)
		}
		all, err := e.Admin.ListSessions(admCtx, &piggybankv1.ListSessionsRequest{})
		if err != nil || len(all.GetSessions()) != 2 {
			t.Fatalf("ListSessions = %v, %v", all, err)
		}
		one, err := e.Admin.ListSessions(admCtx, &piggybankv1.ListSessionsRequest{UserId: user.ID.String()})
		if err != nil || len(one.GetSessions()) != 1 || one.GetSessions()[0].GetUsername() != user.Username {
			t.Fatalf("filtered ListSessions = %v, %v", one, err)
		}
		_, err = e.Admin.ListSessions(admCtx, &piggybankv1.ListSessionsRequest{UserId: "nope"})
		wantCode(t, err, connect.CodeInvalidArgument)
	})
	t.Run("admin revokes any session", func(t *testing.T) {
		id := hex.EncodeToString(auth.TokenID(userTok.Token))
		if _, err := e.Admin.RevokeSession(admCtx, &piggybankv1.RevokeSessionRequest{SessionId: id}); err != nil {
			t.Fatal(err)
		}
		_, err := e.Auth.GetMe(userCtx, &piggybankv1.GetMeRequest{})
		wantCode(t, err, connect.CodeUnauthenticated)
		_, err = e.Admin.RevokeSession(admCtx, &piggybankv1.RevokeSessionRequest{SessionId: id})
		wantCode(t, err, connect.CodeNotFound)
	})
}

func TestChangePassword(t *testing.T) {
	e := newEnv(t)
	u := e.user()
	cur, other := e.mustLogin(u), e.mustLogin(u)
	ctx, _ := as(cur.Token)

	_, err := e.Auth.ChangePassword(ctx, &piggybankv1.ChangePasswordRequest{CurrentPassword: "wrong one!!!", NewPassword: "a brand new password"})
	wantCode(t, err, connect.CodePermissionDenied)
	_, err = e.Auth.ChangePassword(ctx, &piggybankv1.ChangePasswordRequest{CurrentPassword: testPassword, NewPassword: "short"})
	wantCode(t, err, connect.CodeInvalidArgument)

	res, err := e.Auth.ChangePassword(ctx, &piggybankv1.ChangePasswordRequest{CurrentPassword: testPassword, NewPassword: "a brand new password"})
	if err != nil || !res.GetUser().GetHasPassword() {
		t.Fatalf("ChangePassword() = %v, %v", res, err)
	}
	if _, err := e.login(u.Username, "a brand new password"); err != nil {
		t.Fatalf("login with new password: %v", err)
	}
	e.clk.Advance(time.Minute) // leave the login rate limit window
	if _, err := e.login(u.Username, testPassword); err == nil {
		t.Fatal("old password must not work")
	}
	// The current session stays, other sessions are revoked.
	if _, err := e.Auth.GetMe(ctx, &piggybankv1.GetMeRequest{}); err != nil {
		t.Fatalf("current session: %v", err)
	}
	octx, _ := as(other.Token)
	_, err = e.Auth.GetMe(octx, &piggybankv1.GetMeRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
}

func TestChangePasswordFirstPasswordOfOAuthUser(t *testing.T) {
	e := newEnv(t)
	u := testdb.NewUser(t, e.store) // no password
	token, _, err := auth.NewManager(e.store, e.clk, true).Create(context.Background(), u.ID, "", netip.Addr{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ := as(token)
	me, _ := e.Auth.GetMe(ctx, &piggybankv1.GetMeRequest{})
	if me.GetUser().GetHasPassword() {
		t.Fatal("OAuth-only user must have has_password=false")
	}
	res, err := e.Auth.ChangePassword(ctx, &piggybankv1.ChangePasswordRequest{NewPassword: "my first password"})
	if err != nil || !res.GetUser().GetHasPassword() {
		t.Fatalf("ChangePassword() = %v, %v", res, err)
	}
	if _, err := e.login(u.Username, "my first password"); err != nil {
		t.Fatalf("login: %v", err)
	}
}

func TestUpdateSettings(t *testing.T) {
	e := newEnv(t)
	r := e.mustLogin(e.user())
	ctx, _ := as(r.Token)

	tests := []struct {
		name string
		req  *piggybankv1.UpdateSettingsRequest
		bad  string // field in the error message; "" = ok
	}{
		{"ok", &piggybankv1.UpdateSettingsRequest{Timezone: "Europe/Belgrade", WeekStart: 0}, ""},
		{"saturday", &piggybankv1.UpdateSettingsRequest{Timezone: "UTC", WeekStart: 6}, ""},
		{"bad tz", &piggybankv1.UpdateSettingsRequest{Timezone: "Mars/Olympus", WeekStart: 1}, "timezone"},
		{"empty tz", &piggybankv1.UpdateSettingsRequest{Timezone: "", WeekStart: 1}, "timezone"},
		{"week 7", &piggybankv1.UpdateSettingsRequest{Timezone: "UTC", WeekStart: 7}, "week_start"},
		{"week -1", &piggybankv1.UpdateSettingsRequest{Timezone: "UTC", WeekStart: -1}, "week_start"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := e.Auth.UpdateSettings(ctx, tt.req)
			if tt.bad == "" {
				if err != nil || res.GetUser().GetTimezone() != tt.req.GetTimezone() || res.GetUser().GetWeekStart() != tt.req.GetWeekStart() {
					t.Fatalf("UpdateSettings() = %v, %v", res, err)
				}
				return
			}
			wantCode(t, err, connect.CodeInvalidArgument)
			if !strings.Contains(err.Error(), tt.bad) {
				t.Fatalf("error %q must name field %q", err, tt.bad)
			}
		})
	}
	me, _ := e.Auth.GetMe(ctx, &piggybankv1.GetMeRequest{})
	if me.GetUser().GetTimezone() != "UTC" || me.GetUser().GetWeekStart() != 6 {
		t.Fatalf("invalid updates must not change settings: %v", me.GetUser())
	}
}

func (e *env) identity(u sqlc.User, provider, uid, email string) sqlc.UserIdentity {
	e.t.Helper()
	i, err := e.store.CreateIdentity(context.Background(), sqlc.CreateIdentityParams{
		ID: testdb.NewID(e.t), UserID: u.ID, Provider: provider,
		ProviderUserID: pgtype.Text{String: uid, Valid: uid != ""}, Email: pgtype.Text{String: email, Valid: email != ""},
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return i
}

func TestListAuthProvidersAndIdentities(t *testing.T) {
	e := newEnv(t)
	u := e.user()
	linked := e.identity(u, "google", "g-1", "me@example.com")
	e.identity(u, "github", "", "me@example.com") // pending invite: not linked
	r := e.mustLogin(u)
	ctx, _ := as(r.Token)

	provs, err := e.Auth.ListAuthProviders(context.Background(), &piggybankv1.ListAuthProvidersRequest{})
	if err != nil || len(provs.GetProviders()) != 2 || provs.GetProviders()[0].GetName() != "github" {
		t.Fatalf("ListAuthProviders() = %v, %v", provs, err)
	}
	ids, err := e.Auth.ListMyIdentities(ctx, &piggybankv1.ListMyIdentitiesRequest{})
	if err != nil || len(ids.GetIdentities()) != 2 {
		t.Fatalf("ListMyIdentities() = %v, %v", ids, err)
	}
	for _, i := range ids.GetIdentities() {
		switch i.GetProvider() {
		case "google":
			if !i.GetLinked() || i.GetId() != linked.ID.String() || i.GetEmail() != "me@example.com" {
				t.Fatalf("google: %v", i)
			}
		case "github":
			if i.GetLinked() || i.GetId() != "" {
				t.Fatalf("github invite must not be linked: %v", i)
			}
		}
	}
}

func TestUnlinkIdentity(t *testing.T) {
	e := newEnv(t)

	t.Run("last login method is rejected", func(t *testing.T) {
		u := testdb.NewUser(t, e.store) // no password
		only := e.identity(u, "google", "g-1", "")
		tok, _, _ := auth.NewManager(e.store, e.clk, true).Create(context.Background(), u.ID, "", netip.Addr{})
		ctx, _ := as(tok)
		_, err := e.Auth.UnlinkIdentity(ctx, &piggybankv1.UnlinkIdentityRequest{IdentityId: only.ID.String()})
		wantCode(t, err, connect.CodeFailedPrecondition)

		// With a second linked identity the first can go.
		second := e.identity(u, "github", "h-1", "")
		if _, err := e.Auth.UnlinkIdentity(ctx, &piggybankv1.UnlinkIdentityRequest{IdentityId: only.ID.String()}); err != nil {
			t.Fatal(err)
		}
		// Now `second` is the last one.
		_, err = e.Auth.UnlinkIdentity(ctx, &piggybankv1.UnlinkIdentityRequest{IdentityId: second.ID.String()})
		wantCode(t, err, connect.CodeFailedPrecondition)
	})
	t.Run("pending invite does not count as a login method", func(t *testing.T) {
		u := testdb.NewUser(t, e.store)
		linked := e.identity(u, "google", "g-2", "")
		e.identity(u, "github", "", "x@example.com")
		tok, _, _ := auth.NewManager(e.store, e.clk, true).Create(context.Background(), u.ID, "", netip.Addr{})
		ctx, _ := as(tok)
		_, err := e.Auth.UnlinkIdentity(ctx, &piggybankv1.UnlinkIdentityRequest{IdentityId: linked.ID.String()})
		wantCode(t, err, connect.CodeFailedPrecondition)
	})
	t.Run("user with password may unlink the only identity", func(t *testing.T) {
		u := e.user()
		only := e.identity(u, "google", "g-3", "")
		ctx, _ := as(e.mustLogin(u).Token)
		if _, err := e.Auth.UnlinkIdentity(ctx, &piggybankv1.UnlinkIdentityRequest{IdentityId: only.ID.String()}); err != nil {
			t.Fatal(err)
		}
		ids, _ := e.Auth.ListMyIdentities(ctx, &piggybankv1.ListMyIdentitiesRequest{})
		for _, i := range ids.GetIdentities() {
			if i.GetLinked() {
				t.Fatalf("identity still linked: %v", i)
			}
		}
	})
	t.Run("unknown and foreign ids are NotFound", func(t *testing.T) {
		u, other := e.user(), e.user()
		foreign := e.identity(other, "google", "g-4", "")
		ctx, _ := as(e.mustLogin(u).Token)
		_, err := e.Auth.UnlinkIdentity(ctx, &piggybankv1.UnlinkIdentityRequest{IdentityId: foreign.ID.String()})
		wantCode(t, err, connect.CodeNotFound)
		_, err = e.Auth.UnlinkIdentity(ctx, &piggybankv1.UnlinkIdentityRequest{IdentityId: "not-a-uuid"})
		wantCode(t, err, connect.CodeNotFound)
		if ids, _ := e.store.ListIdentitiesByUser(context.Background(), other.ID); len(ids) != 1 {
			t.Fatal("foreign identity must stay")
		}
	})
}
