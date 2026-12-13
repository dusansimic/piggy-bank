// Package scheduler runs the background jobs of the server: it creates the expenses of recurring
// rules that are due and deletes expired sessions.
//
// Design:
//   - One tick handles every due rule once. Due rules are read in batches. Each batch is one
//     transaction: LockDueRecurring (FOR UPDATE SKIP LOCKED) locks the rule rows, so several
//     ticks or server instances never handle one rule at the same time.
//   - Each rule runs inside a savepoint. When it fails (for example an archived envelope), only
//     the savepoint rolls back, last_error is set, next_run_on stays, and the other rules of the
//     batch go on. The rule is all-or-nothing: no occurrence of a failed run is kept.
//   - A rule that was handled in the tick (also a failed one, or one that hit the catch-up cap)
//     is passed to the next LockDueRecurring call in exclude_ids. So each rule runs at most once
//     per tick and the batch loop always ends. The next tick retries a failed rule.
//   - Duplicates are impossible: expenses have UNIQUE (recurring_expense_id, occurrence_on) and
//     the insert is ON CONFLICT DO NOTHING. A duplicate is skipped and does not abort the transaction.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dusansimic/piggy-bank/backend/internal/clock"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	"github.com/dusansimic/piggy-bank/backend/internal/period"
	"github.com/dusansimic/piggy-bank/backend/internal/recurrence"
	"github.com/dusansimic/piggy-bank/backend/internal/service"
)

const (
	// DefaultBatchSize is the number of rules locked per transaction.
	DefaultBatchSize = 50
	// CleanupInterval is the time between two deletions of expired sessions.
	CleanupInterval = time.Hour
)

// SessionCleaner deletes expired sessions. auth.Manager implements it.
type SessionCleaner interface {
	DeleteExpired(ctx context.Context) (int64, error)
}

// Stats is the result of one TickOnce.
type Stats struct {
	Rules   int // rules handled (due at the start of their batch)
	Created int // expenses created
	Skipped int // occurrences that already had an expense
	Failed  int // rules that failed (last_error set)
}

// Scheduler creates the expenses of due recurring rules.
type Scheduler struct {
	store      *db.Store
	clock      clock.Clock
	logger     *slog.Logger
	interval   time.Duration
	batchSize  int32
	maxCatchUp int
	cleaner    SessionCleaner
	reloader   func(ctx context.Context) error

	mu          sync.Mutex
	lastCleanup time.Time
}

// Option changes a Scheduler.
type Option func(*Scheduler)

// WithBatchSize sets the number of rules per transaction (default 50).
func WithBatchSize(n int) Option {
	return func(s *Scheduler) { s.batchSize = int32(max(n, 1)) } //nolint:gosec // small
}

// WithMaxCatchUp sets the cap of occurrences per rule per tick (default recurrence.DefaultMaxCatchUp).
func WithMaxCatchUp(n int) Option { return func(s *Scheduler) { s.maxCatchUp = n } }

// WithSessionCleaner enables the hourly deletion of expired sessions.
func WithSessionCleaner(c SessionCleaner) Option { return func(s *Scheduler) { s.cleaner = c } }

// WithReloader runs fn on each tick. The server uses it to reload the identity providers, so
// changes made by another replica show up within one interval. Errors are logged.
func WithReloader(fn func(ctx context.Context) error) Option {
	return func(s *Scheduler) { s.reloader = fn }
}

// New returns a Scheduler. interval is the time between two ticks.
func New(store *db.Store, c clock.Clock, logger *slog.Logger, interval time.Duration, opts ...Option) *Scheduler {
	s := &Scheduler{
		store: store, clock: c, logger: logger, interval: interval,
		batchSize: DefaultBatchSize, maxCatchUp: recurrence.DefaultMaxCatchUp,
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Run ticks at start and then every interval until ctx is done.
func (s *Scheduler) Run(ctx context.Context) {
	s.logger.Info("scheduler started", "interval", s.interval)
	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			s.logger.Info("scheduler stopped")
			return
		case <-t.C:
		}
	}
}

// Tick runs TickOnce, then the session cleanup when the last one is more than CleanupInterval
// ago. It logs errors and never returns them.
func (s *Scheduler) Tick(ctx context.Context) {
	stats, err := s.TickOnce(ctx)
	switch {
	case err != nil && ctx.Err() == nil:
		s.logger.Error("scheduler tick failed", "error", err)
	case stats.Created > 0 || stats.Failed > 0:
		s.logger.Info("scheduler tick", "rules", stats.Rules, "created", stats.Created, "skipped", stats.Skipped, "failed", stats.Failed)
	}
	if ctx.Err() != nil {
		return
	}
	if s.reloader != nil {
		if err := s.reloader(ctx); err != nil && ctx.Err() == nil {
			s.logger.Error("scheduled reload failed", "error", err)
		}
	}
	s.mu.Lock()
	due := s.cleaner != nil && s.clock.Now().Sub(s.lastCleanup) >= CleanupInterval
	if due {
		s.lastCleanup = s.clock.Now()
	}
	s.mu.Unlock()
	if due {
		if n, err := s.cleaner.DeleteExpired(ctx); err != nil {
			s.logger.Error("delete expired sessions failed", "error", err)
		} else if n > 0 {
			s.logger.Info("deleted expired sessions", "count", n)
		}
	}
}

// TickOnce handles every rule that is due now. It returns the stats so far and the first
// infrastructure error (a failed rule is not an error: it sets last_error).
func (s *Scheduler) TickOnce(ctx context.Context) (Stats, error) {
	var total Stats
	now := s.clock.Now()
	handled := []uuid.UUID{}
	for {
		var batch Stats
		var ids []uuid.UUID
		err := s.inTx(ctx, func(q *sqlc.Queries, tx pgx.Tx) error {
			rows, err := q.LockDueRecurring(ctx, sqlc.LockDueRecurringParams{Now: now, ExcludeIds: handled, BatchSize: s.batchSize})
			if err != nil {
				return fmt.Errorf("lock due rules: %w", err)
			}
			for _, r := range rows {
				ids = append(ids, r.ID)
				if err := s.runRule(ctx, q, tx, r, now, &batch); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return total, err
		}
		total.Rules += batch.Rules
		total.Created += batch.Created
		total.Skipped += batch.Skipped
		total.Failed += batch.Failed
		if len(ids) == 0 {
			return total, nil
		}
		handled = append(handled, ids...)
		if len(ids) < int(s.batchSize) {
			return total, nil
		}
	}
}

// inTx is db.Store.InTx with access to the pgx.Tx (needed for savepoints).
func (s *Scheduler) inTx(ctx context.Context, fn func(q *sqlc.Queries, tx pgx.Tx) error) error {
	tx, err := s.store.Pool().Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	if err := fn(sqlc.New(tx), tx); err != nil {
		_ = tx.Rollback(context.WithoutCancel(ctx))
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// runRule creates the due expenses of one locked rule inside a savepoint. It returns an error
// only when the transaction cannot go on.
func (s *Scheduler) runRule(ctx context.Context, q *sqlc.Queries, tx pgx.Tx, r sqlc.LockDueRecurringRow, now time.Time, st *Stats) error {
	st.Rules++
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		loc = time.UTC
	}
	today := period.Today(now, loc)
	rule := service.RuleOf(r.Freq, r.IntervalN, r.StartOn, r.EndOn)
	dates, newIndex, nextRun := recurrence.Due(rule, int(r.NextIndex), today, s.maxCatchUp)

	sp, err := tx.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin savepoint: %w", err)
	}
	sq := q.WithTx(sp)
	created, skipped, genErr := s.generate(ctx, sq, r, dates)
	if genErr == nil {
		if _, genErr = sq.SetRecurringSchedule(ctx, sqlc.SetRecurringScheduleParams{
			ID: r.ID, NextIndex: int32(newIndex), NextRunOn: pgDatePtr(nextRun), //nolint:gosec // small
		}); genErr != nil {
			genErr = fmt.Errorf("set schedule: %w", genErr)
		}
	}
	if genErr == nil {
		if err := sp.Commit(ctx); err != nil {
			return fmt.Errorf("release savepoint: %w", err)
		}
		st.Created += created
		st.Skipped += skipped
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := sp.Rollback(context.WithoutCancel(ctx)); err != nil {
		return fmt.Errorf("rollback savepoint: %w", err)
	}
	st.Failed++
	msg := errorText(genErr)
	s.logger.Warn("recurring expense failed", "recurring_expense_id", r.ID, "user_id", r.UserID, "error", genErr)
	if _, err := q.SetRecurringError(ctx, sqlc.SetRecurringErrorParams{ID: r.ID, LastError: pgText(msg)}); err != nil {
		return fmt.Errorf("set last_error: %w", err)
	}
	return nil
}

func (s *Scheduler) generate(ctx context.Context, q *sqlc.Queries, r sqlc.LockDueRecurringRow, dates []period.Date) (created, skipped int, err error) {
	if len(dates) == 0 {
		return 0, 0, nil
	}
	lines, err := q.ListRecurringLinesForScheduler(ctx, r.ID)
	if err != nil {
		return 0, 0, fmt.Errorf("read rule lines: %w", err)
	}
	in := make([]service.ExpenseLineInput, len(lines))
	for i, l := range lines {
		in[i] = service.ExpenseLineInput{EnvelopeID: l.EnvelopeID, AmountMinor: l.AmountMinor}
	}
	for _, d := range dates {
		_, _, err := service.CreateExpenseTx(ctx, q, r.UserID, service.ExpenseInput{
			OccurredOn: d, Description: r.Description, Note: r.Note, Lines: in,
			RecurringExpenseID: uuid.NullUUID{UUID: r.ID, Valid: true}, OccurrenceOn: pgDate(d),
		})
		switch {
		case errors.Is(err, service.ErrExpenseExists):
			skipped++
		case err != nil:
			return 0, 0, &occurrenceError{on: d, err: err}
		default:
			created++
		}
	}
	return created, skipped, nil
}

// occurrenceError is a failure for one occurrence date.
type occurrenceError struct {
	on  period.Date
	err error
}

func (e *occurrenceError) Error() string { return e.on.String() + ": " + e.err.Error() }
func (e *occurrenceError) Unwrap() error { return e.err }

// errorText makes the last_error text shown to the user. Only messages of API errors (they name
// the field, never SQL) are shown; everything else is "internal error", the details are logged.
func errorText(err error) string {
	on := ""
	if oe, ok := errors.AsType[*occurrenceError](err); ok {
		on = " for " + oe.on.String()
	}
	if cerr, ok := errors.AsType[*connect.Error](err); ok {
		return "Could not create the expense" + on + ": " + cerr.Message()
	}
	return "Could not create the expense" + on + ": internal error"
}
