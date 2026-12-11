// Package db holds the database layer: embedded goose migrations, the sqlc queries and a
// transaction-aware Store.
package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
)

// Store wraps a connection pool and the sqlc queries.
type Store struct {
	pool *pgxpool.Pool
	*sqlc.Queries
}

// NewStore creates a Store on top of an existing pool. The caller owns the pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, Queries: sqlc.New(pool)}
}

// Connect opens a pool for the given URL and checks the connection.
func Connect(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return NewStore(pool), nil
}

// Pool returns the underlying pool.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// Close closes the pool.
func (s *Store) Close() { s.pool.Close() }

// InTx runs fn inside one transaction. It commits when fn returns nil and rolls back otherwise
// (also on panic). Queries given to fn use the transaction. Do not use the Store inside fn.
func (s *Store) InTx(ctx context.Context, fn func(q *sqlc.Queries) error) (err error) {
	return s.InTxOpts(ctx, pgx.TxOptions{}, fn)
}

// InTxOpts is InTx with explicit transaction options (for example a stricter isolation level).
func (s *Store) InTxOpts(ctx context.Context, opts pgx.TxOptions, fn func(q *sqlc.Queries) error) (err error) {
	tx, err := s.pool.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
			panic(p)
		}
		if err != nil {
			if rbErr := tx.Rollback(context.WithoutCancel(ctx)); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
				err = errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
			}
		}
	}()
	if err = fn(sqlc.New(tx)); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}
