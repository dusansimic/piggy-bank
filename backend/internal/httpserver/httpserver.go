// Package httpserver builds the HTTP handler of the API server: Connect services, OAuth
// endpoints, /healthz and the SPA.
package httpserver

import (
	"io/fs"
	"log/slog"
	"net/http"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/clock"
	"github.com/dusansimic/piggy-bank/backend/internal/config"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
	"github.com/dusansimic/piggy-bank/backend/internal/idp"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
	"github.com/dusansimic/piggy-bank/backend/internal/service"
)

// Deps are the shared dependencies of the server.
type Deps struct {
	Config    config.Config
	Store     *db.Store
	Clock     clock.Clock // default: clock.System
	Logger    *slog.Logger
	Providers *oauth.Registry // enabled OAuth providers; may be nil
	IDP       *idp.Manager    // loads providers from env and database into Providers; may be nil
	Web       fs.FS           // frontend files; nil = none (every SPA path is a 404)
}

func (d *Deps) defaults() {
	if d.Clock == nil {
		d.Clock = clock.System{}
	}
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
}

// publicProcedures run without a session. Every other procedure needs one.
var publicProcedures = []string{
	piggybankv1connect.AuthServiceListAuthProvidersProcedure,
	piggybankv1connect.AuthServiceLoginProcedure,
	piggybankv1connect.HealthServiceCheckProcedure,
}

// NewConnectServer returns the Connect server with the interceptors and every service.
// Tests use it with connectinprocess.New(server).
//
// To add a service (P5, P6): construct it in service/, then add one
// piggybankv1connect.RegisterXxxHandler(server, service.NewXxx(...)) line below.
func NewConnectServer(d Deps) *connect.Server {
	d.defaults()
	sessions := auth.NewManager(d.Store, d.Clock, d.Config.CookieSecure)
	server := connect.NewServer(
		service.NewLoggingInterceptor(d.Logger, d.Clock), // outermost: also sees auth failures
		auth.NewInterceptor(sessions, d.Logger, publicProcedures...),
	)

	piggybankv1connect.RegisterHealthServiceHandler(server, service.HealthService{})
	piggybankv1connect.RegisterAuthServiceHandler(server, service.NewAuthService(service.AuthDeps{
		Store: d.Store, Sessions: sessions, Clock: d.Clock, Providers: d.Providers, TrustProxy: d.Config.TrustProxy,
	}))
	piggybankv1connect.RegisterAdminServiceHandler(server, service.NewAdminService(service.AdminDeps{
		Store: d.Store, IDP: d.IDP, Providers: d.Providers, PublicOrigin: d.Config.Origin(),
	}))
	piggybankv1connect.RegisterCurrencyServiceHandler(server, service.NewCurrencyService(d.Store))
	piggybankv1connect.RegisterAccountServiceHandler(server, service.NewAccountService(d.Store, d.Clock))
	piggybankv1connect.RegisterEnvelopeServiceHandler(server, service.NewEnvelopeService(d.Store, d.Clock))
	piggybankv1connect.RegisterDepositServiceHandler(server, service.NewDepositService(d.Store, d.Clock))
	piggybankv1connect.RegisterSplitPresetServiceHandler(server, service.NewSplitPresetService(d.Store))
	piggybankv1connect.RegisterExpenseServiceHandler(server, service.NewExpenseService(d.Store, d.Clock))
	piggybankv1connect.RegisterLimitServiceHandler(server, service.NewLimitService(d.Store, d.Clock))
	piggybankv1connect.RegisterRecurringExpenseServiceHandler(server, service.NewRecurringExpenseService(d.Store, d.Clock))
	return server
}

// NewHandler returns the root HTTP handler.
func NewHandler(d Deps) http.Handler {
	d.defaults()
	sessions := auth.NewManager(d.Store, d.Clock, d.Config.CookieSecure)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	connecthttp.Mount(mux, NewConnectServer(d))
	oauth.NewHandler(oauth.Handler{
		Store: d.Store, Sessions: sessions, Providers: d.Providers, Clock: d.Clock, Logger: d.Logger,
		StateKey: d.Config.OAuthStateSecret, Secure: d.Config.CookieSecure, TrustProxy: d.Config.TrustProxy,
	}).Register(mux)
	mux.Handle("/auth/", http.NotFoundHandler()) // unknown /auth/... paths are not SPA routes
	// No method in the pattern: "GET /" would conflict with the Connect service patterns.
	web := d.Web
	if web == nil {
		web = emptyFS{}
	}
	mux.Handle("/", SPAHandler(web))

	var h http.Handler = mux
	h = OriginCheck(d.Config.PublicURL)(h)
	h = SecurityHeaders(h)
	h = RequestLog(d.Logger, d.Clock)(h)
	return Recover(d.Logger)(h)
}

// emptyFS is a file system without files.
type emptyFS struct{}

func (emptyFS) Open(string) (fs.File, error) { return nil, fs.ErrNotExist }
