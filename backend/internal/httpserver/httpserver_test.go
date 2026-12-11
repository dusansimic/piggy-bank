package httpserver_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectinprocess"

	"github.com/dusansimic/piggy-bank/backend/internal/config"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
	"github.com/dusansimic/piggy-bank/backend/internal/httpserver"
)

func TestHealthz(t *testing.T) {
	srv := httptest.NewServer(httpserver.NewHandler(httpserver.Deps{}))
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/healthz", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", res.StatusCode, http.StatusOK)
	}
}

func TestHealthServiceCheck(t *testing.T) {
	client := piggybankv1connect.NewHealthServiceClient(
		connect.NewClient(connectinprocess.New(httpserver.NewConnectServer(httpserver.Deps{}))),
	)
	res, err := client.Check(context.Background(), &piggybankv1.CheckRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if res.GetStatus() != "ok" {
		t.Fatalf("status = %q, want %q", res.GetStatus(), "ok")
	}
}

func TestForeignOriginIsForbidden(t *testing.T) {
	cfg, err := config.Parse([]string{"PUBLIC_URL=https://money.example.com", "OAUTH_STATE_SECRET=0123456789abcdef0123456789abcdef"})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpserver.NewHandler(httpserver.Deps{Config: cfg}))
	t.Cleanup(srv.Close)

	for _, tt := range []struct {
		origin string
		want   int
	}{
		{"https://evil.example", http.StatusForbidden},
		{"null", http.StatusForbidden},
		{"https://money.example.com", http.StatusOK}, // public origin passes; the public procedure answers
	} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/piggybank.v1.AuthService/ListAuthProviders", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", tt.origin)
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != tt.want {
			t.Errorf("Origin %q: status = %d, want %d", tt.origin, res.StatusCode, tt.want)
		}
	}
}

func TestOAuthPathsAreNotSPARoutes(t *testing.T) {
	srv := httptest.NewServer(httpserver.NewHandler(httpserver.Deps{}))
	t.Cleanup(srv.Close)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/auth/nothing/here/at/all", http.NoBody)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", res.StatusCode)
	}
}
