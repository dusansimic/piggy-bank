package httpserver_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"testing/fstest"

	"github.com/dusansimic/piggy-bank/backend/internal/httpserver"
)

func TestOriginCheck(t *testing.T) {
	public, _ := url.Parse("https://money.example.com")
	h := httpserver.OriginCheck(public)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	tests := []struct {
		name, origin, host string
		want               int
	}{
		{"no origin", "", "money.example.com", http.StatusNoContent},
		{"public origin", "https://money.example.com", "internal:8080", http.StatusNoContent},
		{"own origin", "http://localhost:3000", "localhost:3000", http.StatusNoContent},
		{"foreign origin", "https://evil.example", "money.example.com", http.StatusForbidden},
		{"null origin", "null", "money.example.com", http.StatusForbidden},
		{"scheme differs", "http://money.example.com", "internal:8080", http.StatusForbidden},
		{"suffix trick", "https://money.example.com.evil.example", "money.example.com", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/piggybank.v1.AuthService/Login", http.NoBody)
			req.Host = tt.host
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

func TestSPAHandler(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html":       {Data: []byte("<html>app</html>")},
		"assets/app-1.js":  {Data: []byte("console.log(1)")},
		"favicon.svg":      {Data: []byte("<svg/>")},
		"nested/page.html": {Data: []byte("x")},
	}
	h := httpserver.SPAHandler(fsys)
	get := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, http.NoBody))
		return rec
	}

	if rec := get(http.MethodGet, "/"); rec.Code != 200 || rec.Body.String() != "<html>app</html>" {
		t.Fatalf("/: %d %q", rec.Code, rec.Body.String())
	}
	if rec := get(http.MethodGet, "/accounts/42"); rec.Code != 200 || rec.Body.String() != "<html>app</html>" {
		t.Fatalf("deep link must get index.html: %d %q", rec.Code, rec.Body.String())
	}
	if rec := get(http.MethodGet, "/index.html"); rec.Code != 200 || rec.Body.String() != "<html>app</html>" {
		t.Fatalf("/index.html: %d", rec.Code)
	}
	rec := get(http.MethodGet, "/assets/app-1.js")
	if rec.Code != 200 || rec.Body.String() != "console.log(1)" {
		t.Fatalf("asset: %d %q", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("asset Cache-Control = %q", cc)
	}
	if rec := get(http.MethodGet, "/assets/missing.js"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing asset must be 404, got %d", rec.Code)
	}
	if rec := get(http.MethodGet, "/piggybank.v1.NoSuchService/NoMethod"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown Connect procedure must be 404, got %d", rec.Code)
	}
	if rec := get(http.MethodGet, "/../../etc/passwd"); rec.Code != 200 || rec.Body.String() != "<html>app</html>" {
		t.Fatalf("path traversal must not leave the FS: %d %q", rec.Code, rec.Body.String())
	}
	if rec := get(http.MethodPost, "/"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST must be 405, got %d", rec.Code)
	}
}

func TestSPAHandlerWithoutBuild(t *testing.T) {
	h := httpserver.SPAHandler(fstest.MapFS{".gitkeep": {}})
	for _, p := range []string{"/", "/accounts"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, http.NoBody))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: status = %d, want 404", p, rec.Code)
		}
	}
}
