package db

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const migrationsDir = "migrations"

// MigrationsHash returns a short hash of all migration files (names and content).
// testdb uses it to name the template database.
func MigrationsHash() (string, error) {
	entries, err := fs.ReadDir(migrationsFS, migrationsDir)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, e := range entries {
		b, err := fs.ReadFile(migrationsFS, migrationsDir+"/"+e.Name())
		if err != nil {
			return "", err
		}
		h.Write([]byte(e.Name() + "\x00"))
		h.Write(b)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

func newProvider(pool *pgxpool.Pool) (*goose.Provider, func(), error) {
	sqlDB := stdlib.OpenDBFromPool(pool)
	sub, err := fs.Sub(migrationsFS, migrationsDir)
	if err != nil {
		_ = sqlDB.Close()
		return nil, nil, err
	}
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, sub)
	if err != nil {
		_ = sqlDB.Close()
		return nil, nil, err
	}
	return p, func() { _ = sqlDB.Close() }, nil
}

// MigrateUp applies all pending migrations.
func MigrateUp(ctx context.Context, pool *pgxpool.Pool) error {
	p, closeFn, err := newProvider(pool)
	if err != nil {
		return err
	}
	defer closeFn()
	_, err = p.Up(ctx)
	return err
}

// MigrateDown rolls back the latest migration.
func MigrateDown(ctx context.Context, pool *pgxpool.Pool) error {
	p, closeFn, err := newProvider(pool)
	if err != nil {
		return err
	}
	defer closeFn()
	_, err = p.Down(ctx)
	return err
}

// MigrateDownAll rolls back every migration.
func MigrateDownAll(ctx context.Context, pool *pgxpool.Pool) error {
	p, closeFn, err := newProvider(pool)
	if err != nil {
		return err
	}
	defer closeFn()
	_, err = p.DownTo(ctx, 0)
	return err
}

// MigrationStatus is the state of one migration.
type MigrationStatus struct {
	Version int64
	Source  string
	Applied bool
}

// MigrateStatus lists all migrations and whether they are applied.
func MigrateStatus(ctx context.Context, pool *pgxpool.Pool) ([]MigrationStatus, error) {
	p, closeFn, err := newProvider(pool)
	if err != nil {
		return nil, err
	}
	defer closeFn()
	list, err := p.Status(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MigrationStatus, 0, len(list))
	for _, s := range list {
		out = append(out, MigrationStatus{
			Version: s.Source.Version,
			Source:  s.Source.Path,
			Applied: s.State == goose.StateApplied,
		})
	}
	return out, nil
}
