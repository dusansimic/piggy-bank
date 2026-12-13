// Command piggybank is the piggy-bank server and its admin CLI.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata" // embed the tz database: user time zones work in minimal containers

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/clock"
	"github.com/dusansimic/piggy-bank/backend/internal/config"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/httpserver"
	"github.com/dusansimic/piggy-bank/backend/internal/idp"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
	"github.com/dusansimic/piggy-bank/backend/internal/scheduler"
	"github.com/dusansimic/piggy-bank/backend/internal/secret"
	"github.com/dusansimic/piggy-bank/backend/internal/web"
)

const usage = `usage: piggybank <command> [flags]

commands:
  serve        run the HTTP server (listens on $API_PORT)
  migrate      database migrations: up | down | status (uses $DATABASE_URL)
  user         manage users: create | passwd | link | list (see "piggybank user help")
  healthcheck  GET /healthz on the local server, exit 0 when healthy
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	cmd, rest := args[0], args[1:]
	var err error
	switch cmd {
	case "serve":
		err = serve(rest)
	case "healthcheck":
		err = healthcheck(rest)
	case "migrate":
		err = migrate(rest)
	case "user":
		err = user(rest)
	case "-h", "--help", "help":
		fmt.Print(usage)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "piggybank %s: %v\n", cmd, err)
		return 1
	}
	return 0
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.DatabaseURL == "" {
		return errors.New("DATABASE_URL is not set")
	}
	logger := newLogger(cfg)
	slog.SetDefault(logger)
	// Providers from the environment must be valid: a mistake stops the start.
	providers, err := oauth.NewRegistryFromConfig(cfg.OAuth, cfg.Origin())
	if err != nil {
		return err
	}
	var box *secret.Box
	if cfg.SecretKey != nil {
		if box, err = secret.NewBox(cfg.SecretKey); err != nil {
			return err
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer store.Close()
	if cfg.MigrateOnStart {
		logger.Info("applying migrations")
		if err := db.MigrateUp(ctx, store.Pool()); err != nil {
			return err
		}
	}

	manager := &idp.Manager{
		Env: cfg.OAuth, Store: store, Box: box, StateKeyOK: len(cfg.OAuthStateSecret) > 0,
		Origin: cfg.Origin(), Registry: providers, Logger: logger,
	}
	// A failure here is not fatal: the server starts with the providers from the environment.
	if err := manager.Reload(ctx); err != nil {
		logger.Error("load identity providers from the database failed", "error", err)
	}
	if reason := manager.ManagementDisabledReason(); reason != "" {
		logger.Info("identity providers cannot be managed in the admin UI", "reason", reason)
	}

	handler := httpserver.NewHandler(httpserver.Deps{
		Config: cfg, Store: store, Logger: logger, Providers: providers, IDP: manager, Web: web.FS(),
	})
	srv := &http.Server{
		Addr:              net.JoinHostPort("", strconv.Itoa(cfg.APIPort)),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	sched := scheduler.New(store, clock.System{}, logger, cfg.SchedulerInterval,
		scheduler.WithSessionCleaner(auth.NewManager(store, clock.System{}, cfg.CookieSecure)),
		scheduler.WithReloader(manager.Reload))
	schedCtx, stopSched := context.WithCancel(ctx)
	schedDone := make(chan struct{})
	go func() {
		defer close(schedDone)
		sched.Run(schedCtx)
	}()
	// Stop the scheduler and wait for a running tick before the deferred store.Close() runs.
	defer func() { stopSched(); <-schedDone }()

	errCh := make(chan error, 1)
	go func() {
		names := make([]string, 0, len(providers.List()))
		for _, p := range providers.List() {
			names = append(names, p.Name())
		}
		logger.Info("listening", "addr", srv.Addr, "public_url", cfg.Origin(), "oauth_providers", names)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogJSON {
		return slog.New(slog.NewJSONHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, opts))
}

const migrateUsage = "usage: piggybank migrate up|down|status"

// migrate runs goose migrations. down rolls back one migration; down-all rolls back all of them.
func migrate(args []string) error {
	if len(args) != 1 {
		return errors.New(migrateUsage)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer store.Close()

	switch args[0] {
	case "up":
		return db.MigrateUp(ctx, store.Pool())
	case "down":
		return db.MigrateDown(ctx, store.Pool())
	case "down-all":
		return db.MigrateDownAll(ctx, store.Pool())
	case "status":
		list, err := db.MigrateStatus(ctx, store.Pool())
		if err != nil {
			return err
		}
		for _, m := range list {
			state := "pending"
			if m.Applied {
				state = "applied"
			}
			fmt.Printf("%05d  %-8s  %s\n", m.Version, state, m.Source)
		}
		return nil
	default:
		return errors.New(migrateUsage)
	}
}

func openStore(ctx context.Context) (*db.Store, error) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return nil, errors.New("DATABASE_URL is not set")
	}
	return db.Connect(ctx, url)
}

func healthcheck(args []string) error {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	url := fs.String("url", "", "health URL (default http://127.0.0.1:$API_PORT/healthz)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *url == "" {
		port, err := config.APIPort()
		if err != nil {
			return err
		}
		*url = "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) + "/healthz"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, *url, http.NoBody)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", res.Status)
	}
	return nil
}
