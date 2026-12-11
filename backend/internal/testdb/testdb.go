// Package testdb gives integration tests an isolated, fully migrated Postgres database.
//
// It reads TEST_DATABASE_URL (any database on a Postgres server the user can create databases on).
// Once per run it builds a template database named piggy_tpl_<migration hash> with goose.
// Every test then clones the template with CREATE DATABASE ... TEMPLATE and drops the clone
// again with t.Cleanup. Tests can use t.Parallel().
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dusansimic/piggy-bank/backend/internal/db"
)

// EnvURL is the environment variable that holds the admin connection URL.
const EnvURL = "TEST_DATABASE_URL"

// advisoryLockKey serializes template building and cloning between test processes.
const advisoryLockKey = 0x70696767795f7462 // "piggy_tb"

var (
	setupOnce sync.Once
	setupErr  error
	admin     *pgxpool.Pool
	tplName   string
	baseCfg   *pgxpool.Config
)

// New creates a fresh database from the migrated template and returns a Store connected to it.
// The database is dropped when the test ends. The test is skipped when TEST_DATABASE_URL is empty.
func New(t testing.TB) *db.Store {
	t.Helper()
	url := lookupURL(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	setupOnce.Do(func() { setupErr = setup(ctx, url) })
	if setupErr != nil {
		t.Fatalf("testdb: setup: %v", setupErr)
	}

	name := "piggy_t_" + randHex(8)
	if err := withLock(ctx, func(conn *pgxpool.Conn) error {
		_, err := conn.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s TEMPLATE %s", ident(name), ident(tplName)))
		return err
	}); err != nil {
		t.Fatalf("testdb: create database: %v", err)
	}

	cfg := baseCfg.Copy()
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		dropDatabase(name)
		t.Fatalf("testdb: connect to %s: %v", name, err)
	}
	t.Cleanup(func() {
		pool.Close()
		dropDatabase(name)
	})
	return db.NewStore(pool)
}

func lookupURL(t testing.TB) string {
	t.Helper()
	url := os.Getenv(EnvURL)
	if url == "" {
		t.Skipf("%s is empty: start Postgres (mise run test:integration) or set it to run integration tests", EnvURL)
	}
	return url
}

// setup connects the admin pool and makes sure the template database exists.
func setup(ctx context.Context, url string) error {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return fmt.Errorf("parse %s: %w", EnvURL, err)
	}
	cfg.MaxConns = 4
	baseCfg = cfg
	admin, err = pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect admin pool: %w", err)
	}

	hash, err := db.MigrationsHash()
	if err != nil {
		return err
	}
	tplName = "piggy_tpl_" + hash

	return withLock(ctx, func(conn *pgxpool.Conn) error {
		var exists bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", tplName).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		return buildTemplate(ctx, conn)
	})
}

// buildTemplate migrates a scratch database and renames it to the template name, so a crash
// never leaves a half-built template behind under the final name.
func buildTemplate(ctx context.Context, conn *pgxpool.Conn) error {
	tmp := tplName + "_build_" + randHex(4)
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident(tmp)); err != nil {
		return err
	}
	cfg := baseCfg.Copy()
	cfg.ConnConfig.Database = tmp
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}
	err = db.MigrateUp(ctx, pool)
	pool.Close() // template must have no connections when it is cloned
	if err != nil {
		_, _ = conn.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", ident(tmp)))
		return fmt.Errorf("migrate template: %w", err)
	}
	if _, err := conn.Exec(ctx, fmt.Sprintf("ALTER DATABASE %s RENAME TO %s", ident(tmp), ident(tplName))); err != nil {
		return err
	}
	// Mark the template so nobody connects to it by accident.
	_, err = conn.Exec(ctx, fmt.Sprintf("ALTER DATABASE %s WITH ALLOW_CONNECTIONS false", ident(tplName)))
	return err
}

// withLock runs fn on an admin connection that holds the advisory lock.
func withLock(ctx context.Context, fn func(conn *pgxpool.Conn) error) error {
	conn, err := admin.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", int64(advisoryLockKey)); err != nil {
		return err
	}
	defer func() {
		// Unlock on a fresh context: ctx may be done. If unlocking fails, drop the connection.
		if _, err := conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", int64(advisoryLockKey)); err != nil {
			_ = conn.Conn().Close(context.WithoutCancel(ctx))
		}
	}()
	return fn(conn)
}

func dropDatabase(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _ = admin.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", ident(name)))
}

func ident(s string) string { return pgx.Identifier{s}.Sanitize() }

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
