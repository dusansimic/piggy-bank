//go:build integration

package db_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/dusansimic/piggy-bank/backend/internal/testdb"
)

// TestDeleteUserCascades checks that deleting a user removes every row of the user,
// while deleting one envelope that still has entries stays blocked.
func TestDeleteUserCascades(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()

	user := testdb.NewUser(t, s)
	accA := testdb.NewAccount(t, s, user)
	accB := testdb.NewAccount(t, s, user)
	food := testdb.NewEnvelope(t, s, accA)
	fun := testdb.NewEnvelope(t, s, accA)
	trip := testdb.NewEnvelope(t, s, accB)
	on := date(2026, time.December, 1)

	addDeposit(t, s, accA, on, map[uuid.UUID]int64{food.ID: 5000, fun.ID: 5000})
	addExpense(t, s, user, on, map[uuid.UUID]int64{food.ID: 700, trip.ID: 300})

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.Pool().Exec(ctx, sql, args...); err != nil {
			t.Fatalf("exec %q: %v", sql, err)
		}
	}
	// Transfer with its two ledger entries.
	tr := testdb.NewID(t)
	exec(`INSERT INTO transfers (id, account_id, from_envelope_id, to_envelope_id, amount_minor, occurred_on)
	      VALUES ($1, $2, $3, $4, 100, '2026-12-02')`, tr, accA.ID, food.ID, fun.ID)
	exec(`INSERT INTO ledger_entries (id, kind, account_id, envelope_id, occurred_on, amount_minor, transfer_id)
	      VALUES ($1, 'transfer', $2, $3, '2026-12-02', -100, $4), ($5, 'transfer', $2, $6, '2026-12-02', 100, $4)`,
		testdb.NewID(t), accA.ID, food.ID, tr, testdb.NewID(t), fun.ID)
	// Adjustment: a ledger entry without a parent document.
	exec(`INSERT INTO ledger_entries (id, kind, account_id, envelope_id, occurred_on, amount_minor, note)
	      VALUES ($1, 'adjustment', $2, $3, '2026-12-03', -50, 'counted cash')`, testdb.NewID(t), accB.ID, trip.ID)
	// Recurring rule with a line, a limit and a preset item.
	rule := testdb.NewID(t)
	exec(`INSERT INTO recurring_expenses (id, user_id, description, freq, start_on, next_run_on)
	      VALUES ($1, $2, 'rent', 'monthly', '2026-12-01', '2026-12-01')`, rule, user.ID)
	exec(`INSERT INTO recurring_expense_lines (recurring_expense_id, envelope_id, amount_minor, position)
	      VALUES ($1, $2, 100, 0)`, rule, food.ID)
	exec(`INSERT INTO envelope_limits (id, envelope_id, period, amount_minor) VALUES ($1, $2, 'month', 1000)`,
		testdb.NewID(t), food.ID)
	preset := testdb.NewID(t)
	exec(`INSERT INTO split_presets (id, account_id, name) VALUES ($1, $2, 'p')`, preset, accA.ID)
	exec(`INSERT INTO split_preset_items (preset_id, envelope_id, mode, value, position) VALUES ($1, $2, 'ratio', 1, 0)`,
		preset, fun.ID)

	// One envelope with entries cannot be deleted on its own.
	if _, err := s.Pool().Exec(ctx, `DELETE FROM envelopes WHERE id = $1`, trip.ID); err == nil {
		t.Fatal("deleting an envelope with ledger entries must fail")
	} else {
		requireState(t, err, "23503")
	}
	// An envelope used only by a recurring line cannot be deleted on its own either.
	exec(`DELETE FROM ledger_entries WHERE envelope_id = $1`, food.ID)
	if _, err := s.Pool().Exec(ctx, `DELETE FROM envelopes WHERE id = $1`, food.ID); err == nil {
		t.Fatal("deleting an envelope used by a recurring rule must fail")
	} else {
		requireState(t, err, "23503")
	}

	// Deleting the user removes everything.
	exec(`DELETE FROM users WHERE id = $1`, user.ID)
	for _, table := range []string{
		"accounts", "envelopes", "ledger_entries", "deposits", "expenses", "transfers",
		"recurring_expenses", "recurring_expense_lines", "envelope_limits", "split_presets", "split_preset_items",
	} {
		var n int
		if err := s.Pool().QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if n != 0 {
			t.Errorf("%s: %d rows left after user delete", table, n)
		}
	}
}
