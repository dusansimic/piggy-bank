//go:build integration

package httpserver_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/config"
	"github.com/dusansimic/piggy-bank/backend/internal/httpserver"
	"github.com/dusansimic/piggy-bank/backend/internal/testdb"
)

const password = "correct horse battery"

func newServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	store := testdb.New(t)
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	u := testdb.NewUser(t, store, testdb.WithPasswordHash(hash))
	cfg, err := config.Parse([]string{
		"PUBLIC_URL=https://money.example.com", "TRUST_PROXY=true", "OAUTH_STATE_SECRET=0123456789abcdef0123456789abcdef",
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpserver.NewHandler(httpserver.Deps{
		Config: cfg, Store: store, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}))
	t.Cleanup(srv.Close)
	return srv, u.Username
}

func post(t *testing.T, srv *httptest.Server, proc, body string, hdr map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/piggybank.v1."+proc, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func TestLoginOverHTTP(t *testing.T) {
	srv, username := newServer(t)

	res := post(t, srv, "AuthService/Login", fmt.Sprintf(`{"username":%q,"password":%q}`, username, password),
		map[string]string{"Origin": "https://money.example.com", "User-Agent": "test-agent/1.0"})
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("status = %d, body %s", res.StatusCode, b)
	}
	var c *http.Cookie
	for _, x := range res.Cookies() {
		if x.Name == auth.CookieName {
			c = x
		}
	}
	// PUBLIC_URL is https, so COOKIE_SECURE defaults to true.
	if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
		t.Fatalf("cookie: %+v", c)
	}

	// The cookie authenticates later calls; the User-Agent was stored with the session.
	res = post(t, srv, "AuthService/ListMySessions", `{}`, map[string]string{"Cookie": c.String()})
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), "test-agent/1.0") {
		t.Fatalf("ListMySessions: %d %s", res.StatusCode, body)
	}
	// A foreign origin is rejected even with a valid cookie.
	res = post(t, srv, "AuthService/GetMe", `{}`, map[string]string{"Cookie": c.String(), "Origin": "https://evil.example"})
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin: status = %d", res.StatusCode)
	}
	// Without a cookie the server answers Unauthenticated (HTTP 401).
	res = post(t, srv, "AuthService/GetMe", `{}`, nil)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no cookie: status = %d", res.StatusCode)
	}
}

func TestLoginRateLimitKeys(t *testing.T) {
	login := func(srv *httptest.Server, user, ip string) int {
		res := post(t, srv, "AuthService/Login", fmt.Sprintf(`{"username":%q,"password":"wrong password!!"}`, user), map[string]string{"X-Forwarded-For": ip})
		return res.StatusCode
	}
	t.Run("per username across IPs", func(t *testing.T) {
		srv, _ := newServer(t)
		for i := range 5 {
			if got := login(srv, "victim", fmt.Sprintf("203.0.113.%d", i+1)); got != http.StatusUnauthorized {
				t.Fatalf("attempt %d: status %d", i+1, got)
			}
		}
		if got := login(srv, "victim", "203.0.113.99"); got != http.StatusTooManyRequests {
			t.Fatalf("6th attempt: status %d, want 429", got)
		}
	})
	t.Run("per IP across usernames", func(t *testing.T) {
		srv, _ := newServer(t)
		for i := range 5 {
			if got := login(srv, fmt.Sprintf("user%d", i), "198.51.100.7"); got != http.StatusUnauthorized {
				t.Fatalf("attempt %d: status %d", i+1, got)
			}
		}
		if got := login(srv, "another", "198.51.100.7"); got != http.StatusTooManyRequests {
			t.Fatalf("6th attempt: status %d, want 429", got)
		}
		if got := login(srv, "another", "198.51.100.8"); got != http.StatusUnauthorized {
			t.Fatalf("other IP must still work: status %d", got)
		}
	})
}

func TestHealthzAndSPAFallback(t *testing.T) {
	srv, _ := newServer(t)
	for path, want := range map[string]int{"/healthz": 200, "/accounts": 404 /* no frontend embedded in this test */} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, http.NoBody)
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%s: status = %d, want %d", path, res.StatusCode, want)
		}
	}
}
