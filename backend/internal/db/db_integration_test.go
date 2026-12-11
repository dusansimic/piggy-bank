//go:build integration

package db_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	"github.com/dusansimic/piggy-bank/backend/internal/testdb"
)

func date(y int, m time.Month, d int) pgtype.Date {
	return pgtype.Date{Time: time.Date(y, m, d, 0, 0, 0, 0, time.UTC), Valid: true}
}

// sqlState returns the Postgres error code of err, or "" when err is not a Postgres error.
func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func requireState(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want SQLSTATE %s, got no error", want)
	}
	if got := sqlState(err); got != want {
		t.Fatalf("want SQLSTATE %s, got %q: %v", want, got, err)
	}
}

const (
	stateUnique = "23505"
	stateFK     = "23503"
	stateCheck  = "23514"
)

// addDeposit writes a deposit and one entry per envelope amount in one transaction.
func addDeposit(t *testing.T, s *db.Store, acc sqlc.Account, on pgtype.Date, lines map[uuid.UUID]int64) sqlc.Deposit {
	t.Helper()
	ctx := context.Background()
	var total int64
	for _, a := range lines {
		total += a
	}
	var dep sqlc.Deposit
	err := s.InTx(ctx, func(q *sqlc.Queries) error {
		var err error
		dep, err = q.CreateDeposit(ctx, sqlc.CreateDepositParams{
			ID: testdb.NewID(t), AccountID: acc.ID, UserID: acc.UserID,
			OccurredOn: on, AmountMinor: total, Rule: []byte(`[]`),
		})
		if err != nil {
			return err
		}
		pos := int32(0)
		for env, amount := range lines {
			n, err := q.InsertDepositEntry(ctx, sqlc.InsertDepositEntryParams{
				ID: testdb.NewID(t), AmountMinor: amount, Position: pos,
				EnvelopeID: env, DepositID: dep.ID, UserID: acc.UserID,
			})
			if err != nil {
				return err
			}
			if n != 1 {
				return errors.New("deposit entry not inserted")
			}
			pos++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("add deposit: %v", err)
	}
	return dep
}

// addExpense writes an expense with one line per envelope (positive amounts).
func addExpense(t *testing.T, s *db.Store, user sqlc.User, on pgtype.Date, lines map[uuid.UUID]int64) sqlc.Expense {
	t.Helper()
	ctx := context.Background()
	var exp sqlc.Expense
	err := s.InTx(ctx, func(q *sqlc.Queries) error {
		var err error
		exp, err = q.CreateExpense(ctx, sqlc.CreateExpenseParams{
			ID: testdb.NewID(t), UserID: user.ID, OccurredOn: on, Description: "test expense",
		})
		if err != nil {
			return err
		}
		return addExpenseLines(ctx, t, q, user, exp, lines)
	})
	if err != nil {
		t.Fatalf("add expense: %v", err)
	}
	return exp
}

func addExpenseLines(ctx context.Context, t *testing.T, q *sqlc.Queries, user sqlc.User, exp sqlc.Expense, lines map[uuid.UUID]int64) error {
	t.Helper()
	pos := int32(0)
	for env, amount := range lines {
		n, err := q.InsertExpenseEntry(ctx, sqlc.InsertExpenseEntryParams{
			ID: testdb.NewID(t), AmountMinor: amount, Position: pos,
			EnvelopeID: env, ExpenseID: exp.ID, UserID: user.ID,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errors.New("expense entry not inserted")
		}
		pos++
	}
	return nil
}

func TestMigrateUpDownUp(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()

	count := func(q string) int {
		t.Helper()
		var n int
		if err := s.Pool().QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	const publicTables = "SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'goose_db_version'"
	const publicTypes = "SELECT count(*) FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace WHERE n.nspname = 'public' AND t.typtype = 'e'"

	if got := count(publicTables); got != 15 {
		t.Fatalf("tables after up: got %d, want 15", got)
	}
	if got := count("SELECT count(*) FROM currencies"); got < 150 {
		t.Fatalf("currencies seeded: %d", got)
	}
	if err := db.MigrateDownAll(ctx, s.Pool()); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := count(publicTables); got != 0 {
		t.Fatalf("tables after down: got %d, want 0", got)
	}
	if got := count(publicTypes); got != 0 {
		t.Fatalf("enum types after down: got %d, want 0", got)
	}
	if err := db.MigrateUp(ctx, s.Pool()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := count(publicTables); got != 15 {
		t.Fatalf("tables after second up: got %d, want 15", got)
	}
	status, err := db.MigrateStatus(ctx, s.Pool())
	if err != nil || len(status) == 0 {
		t.Fatalf("status: %+v, %v", status, err)
	}
	for _, st := range status {
		if !st.Applied {
			t.Fatalf("migration %s not applied: %+v", st.Source, status)
		}
	}
}

func TestCurrencySeed(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()
	for code, want := range map[string]int16{"EUR": 2, "JPY": 0, "RSD": 2, "KWD": 3, "CLF": 4} {
		c, err := s.GetCurrency(ctx, code)
		if err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		if c.MinorUnits != want {
			t.Errorf("%s minor units: got %d, want %d", code, c.MinorUnits, want)
		}
	}
}

func TestDepositBalances(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()
	user := testdb.NewUser(t, s)
	acc := testdb.NewAccount(t, s, user, testdb.WithCurrency("RSD"))
	other := testdb.NewAccount(t, s, user, testdb.WithAccountName("second"))
	rent := testdb.NewEnvelope(t, s, acc, testdb.WithEnvelopeName("Rent"), testdb.WithSortOrder(1))
	food := testdb.NewEnvelope(t, s, acc, testdb.WithEnvelopeName("Food"), testdb.WithSortOrder(2))
	fun := testdb.NewEnvelope(t, s, acc, testdb.WithEnvelopeName("Fun"), testdb.WithSortOrder(3))
	empty := testdb.NewEnvelope(t, s, other)

	dep := addDeposit(t, s, acc, date(2026, 12, 1), map[uuid.UUID]int64{
		rent.ID: 4000000, food.ID: 3000000, fun.ID: 1800000,
	})
	if dep.AmountMinor != 8800000 {
		t.Fatalf("deposit amount: %d", dep.AmountMinor)
	}

	bal, err := s.ListEnvelopeBalances(ctx, sqlc.ListEnvelopeBalancesParams{UserID: user.ID})
	if err != nil {
		t.Fatal(err)
	}
	got := map[uuid.UUID]int64{}
	for _, b := range bal {
		got[b.ID] = b.BalanceMinor
	}
	want := map[uuid.UUID]int64{rent.ID: 4000000, food.ID: 3000000, fun.ID: 1800000, empty.ID: 0}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("envelope %s balance: got %d, want %d", id, got[id], w)
		}
	}
	// Ordered by account sort_order, envelope sort_order, name.
	if len(bal) != 4 {
		t.Fatalf("balances: %d rows", len(bal))
	}

	accBal, err := s.ListAccountBalances(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	gotAcc := map[uuid.UUID]int64{}
	for _, b := range accBal {
		gotAcc[b.AccountID] = b.BalanceMinor
	}
	if gotAcc[acc.ID] != 8800000 || gotAcc[other.ID] != 0 {
		t.Errorf("account balances: %v", gotAcc)
	}

	one, err := s.GetEnvelopeBalance(ctx, sqlc.GetEnvelopeBalanceParams{EnvelopeID: food.ID, UserID: user.ID})
	if err != nil || one != 3000000 {
		t.Errorf("GetEnvelopeBalance: %d, %v", one, err)
	}

	// Another user sees nothing and cannot read the deposit.
	stranger := testdb.NewUser(t, s)
	if b, _ := s.ListEnvelopeBalances(ctx, sqlc.ListEnvelopeBalancesParams{UserID: stranger.ID}); len(b) != 0 {
		t.Errorf("stranger sees %d balances", len(b))
	}
	if _, err := s.GetDeposit(ctx, sqlc.GetDepositParams{ID: dep.ID, UserID: stranger.ID}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("stranger GetDeposit: %v", err)
	}
	// Stranger cannot add an entry for the user's envelope.
	n, err := s.InsertDepositEntry(ctx, sqlc.InsertDepositEntryParams{
		ID: testdb.NewID(t), AmountMinor: 1, EnvelopeID: food.ID, DepositID: dep.ID, UserID: stranger.ID,
	})
	if err != nil || n != 0 {
		t.Errorf("stranger InsertDepositEntry: n=%d err=%v", n, err)
	}
	// A deposit of account A cannot get an entry for an envelope of account B.
	n, err = s.InsertDepositEntry(ctx, sqlc.InsertDepositEntryParams{
		ID: testdb.NewID(t), AmountMinor: 1, EnvelopeID: empty.ID, DepositID: dep.ID, UserID: user.ID,
	})
	if err != nil || n != 0 {
		t.Errorf("cross-account InsertDepositEntry: n=%d err=%v", n, err)
	}

	// Replace the entries of the deposit (update flow).
	if err := s.DeleteLedgerByDeposit(ctx, dep.ID); err != nil {
		t.Fatal(err)
	}
	one, _ = s.GetEnvelopeBalance(ctx, sqlc.GetEnvelopeBalanceParams{EnvelopeID: food.ID, UserID: user.ID})
	if one != 0 {
		t.Errorf("balance after delete entries: %d", one)
	}
}

func TestConstraints(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()
	user := testdb.NewUser(t, s)
	accA := testdb.NewAccount(t, s, user)
	accB := testdb.NewAccount(t, s, user)
	envA := testdb.NewEnvelope(t, s, accA)
	envA2 := testdb.NewEnvelope(t, s, accA)
	envB := testdb.NewEnvelope(t, s, accB)
	exp := addExpense(t, s, user, date(2026, 12, 1), map[uuid.UUID]int64{envA.ID: 100})

	insert := func(kind string, account, envelope uuid.UUID, amount int64, expense uuid.NullUUID) error {
		_, err := s.Pool().Exec(ctx, `INSERT INTO ledger_entries (id, kind, account_id, envelope_id, occurred_on, amount_minor, expense_id)
			VALUES ($1, $2::entry_kind, $3, $4, '2026-12-01', $5, $6)`,
			testdb.NewID(t), kind, account, envelope, amount, expense)
		return err
	}
	expRef := uuid.NullUUID{UUID: exp.ID, Valid: true}

	t.Run("composite FK rejects envelope of another account", func(t *testing.T) {
		requireState(t, insert("expense", accA.ID, envB.ID, -50, expRef), stateFK)
	})
	t.Run("CHECK rejects positive expense entry", func(t *testing.T) {
		requireState(t, insert("expense", accA.ID, envA2.ID, 50, expRef), stateCheck)
	})
	t.Run("CHECK rejects zero amount", func(t *testing.T) {
		requireState(t, insert("expense", accA.ID, envA2.ID, 0, expRef), stateCheck)
	})
	t.Run("CHECK rejects expense entry without expense", func(t *testing.T) {
		requireState(t, insert("expense", accA.ID, envA2.ID, -50, uuid.NullUUID{}), stateCheck)
	})
	t.Run("valid entry passes", func(t *testing.T) {
		if err := insert("expense", accA.ID, envA2.ID, -50, expRef); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("one line per envelope in an expense", func(t *testing.T) {
		requireState(t, insert("expense", accA.ID, envA.ID, -10, expRef), stateUnique)
		n, err := s.InsertExpenseEntry(ctx, sqlc.InsertExpenseEntryParams{
			ID: testdb.NewID(t), AmountMinor: 10, EnvelopeID: envA.ID, ExpenseID: exp.ID, UserID: user.ID,
		})
		if n != 0 && err == nil {
			t.Fatalf("duplicate envelope line inserted (n=%d)", n)
		}
		if err != nil {
			requireState(t, err, stateUnique)
		}
	})
	t.Run("unique envelope name per account", func(t *testing.T) {
		_, err := s.CreateEnvelope(ctx, sqlc.CreateEnvelopeParams{
			ID: testdb.NewID(t), AccountID: accA.ID, UserID: user.ID, Name: envA.Name, Color: "slate",
		})
		requireState(t, err, stateUnique)
	})
	t.Run("envelope in foreign account is refused by ownership insert", func(t *testing.T) {
		stranger := testdb.NewUser(t, s)
		_, err := s.CreateEnvelope(ctx, sqlc.CreateEnvelopeParams{
			ID: testdb.NewID(t), AccountID: accA.ID, UserID: stranger.ID, Name: "x", Color: "slate",
		})
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("got %v, want ErrNoRows", err)
		}
	})
	t.Run("transfer composite FK", func(t *testing.T) {
		_, err := s.Pool().Exec(ctx, `INSERT INTO transfers (id, account_id, from_envelope_id, to_envelope_id, amount_minor, occurred_on)
			VALUES ($1, $2, $3, $4, 10, '2026-12-01')`, testdb.NewID(t), accA.ID, envA.ID, envB.ID)
		requireState(t, err, stateFK)
		_, err = s.Pool().Exec(ctx, `INSERT INTO transfers (id, account_id, from_envelope_id, to_envelope_id, amount_minor, occurred_on)
			VALUES ($1, $2, $3, $3, 10, '2026-12-01')`, testdb.NewID(t), accA.ID, envA.ID)
		requireState(t, err, stateCheck)
	})
	t.Run("archived envelope refused for expense lines", func(t *testing.T) {
		arch := testdb.NewEnvelope(t, s, accA)
		if n, err := s.SetEnvelopeArchived(ctx, sqlc.SetEnvelopeArchivedParams{ID: arch.ID, UserID: user.ID, Archived: true}); err != nil || n != 1 {
			t.Fatalf("archive: %d %v", n, err)
		}
		n, err := s.InsertExpenseEntry(ctx, sqlc.InsertExpenseEntryParams{
			ID: testdb.NewID(t), AmountMinor: 10, EnvelopeID: arch.ID, ExpenseID: exp.ID, UserID: user.ID,
		})
		if err != nil || n != 0 {
			t.Fatalf("n=%d err=%v", n, err)
		}
	})
}

func TestTransferActivityAndArchive(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()
	user := testdb.NewUser(t, s)
	acc := testdb.NewAccount(t, s, user)
	from := testdb.NewEnvelope(t, s, acc, testdb.WithEnvelopeName("From"))
	to := testdb.NewEnvelope(t, s, acc, testdb.WithEnvelopeName("To"))
	addDeposit(t, s, acc, date(2026, 12, 1), map[uuid.UUID]int64{from.ID: 1000})

	err := s.InTx(ctx, func(q *sqlc.Queries) error {
		tr, err := q.CreateTransfer(ctx, sqlc.CreateTransferParams{
			ID: testdb.NewID(t), AccountID: acc.ID, UserID: user.ID,
			FromEnvelopeID: from.ID, ToEnvelopeID: to.ID, AmountMinor: 300, OccurredOn: date(2026, 12, 2), Note: "move",
		})
		if err != nil {
			return err
		}
		for i, e := range []struct {
			env    uuid.UUID
			amount int64
		}{{from.ID, -300}, {to.ID, 300}} {
			n, err := q.InsertTransferEntry(ctx, sqlc.InsertTransferEntryParams{
				ID: testdb.NewID(t), AmountMinor: e.amount, Position: int32(i), EnvelopeID: e.env, TransferID: tr.ID, UserID: user.ID,
			})
			if err != nil || n != 1 {
				return errors.Join(err, errors.New("transfer entry"))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for env, want := range map[uuid.UUID]int64{from.ID: 700, to.ID: 300} {
		got, _ := s.GetEnvelopeBalance(ctx, sqlc.GetEnvelopeBalanceParams{EnvelopeID: env, UserID: user.ID})
		if got != want {
			t.Errorf("balance %s: got %d, want %d", env, got, want)
		}
	}

	feed, err := s.ListActivity(ctx, sqlc.ListActivityParams{UserID: user.ID, PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(feed) != 2 || feed[0].Kind != sqlc.EntryKindTransfer || feed[0].Note != "move" {
		t.Fatalf("feed page 1: %+v", feed)
	}
	last := feed[len(feed)-1]
	feed2, err := s.ListActivity(ctx, sqlc.ListActivityParams{
		UserID: user.ID, PageSize: 10,
		CursorDate: last.OccurredOn, CursorID: uuid.NullUUID{UUID: last.ID, Valid: true},
	})
	if err != nil || len(feed2) != 1 || feed2[0].Kind != sqlc.EntryKindDeposit {
		t.Fatalf("feed page 2: %+v %v", feed2, err)
	}

	// Archive blockers: both envelopes have a non-zero balance.
	blockers, err := s.ListAccountArchiveBlockers(ctx, sqlc.ListAccountArchiveBlockersParams{ID: acc.ID, UserID: user.ID})
	if err != nil || len(blockers) != 2 {
		t.Fatalf("blockers: %+v %v", blockers, err)
	}

	// Deleting the transfer removes its entries.
	tr, err := s.ListActivity(ctx, sqlc.ListActivityParams{UserID: user.ID, PageSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.DeleteTransfer(ctx, sqlc.DeleteTransferParams{ID: tr[0].TransferID.UUID, UserID: user.ID}); err != nil || n != 1 {
		t.Fatalf("delete transfer: %d %v", n, err)
	}
	if got, _ := s.GetEnvelopeBalance(ctx, sqlc.GetEnvelopeBalanceParams{EnvelopeID: to.ID, UserID: user.ID}); got != 0 {
		t.Errorf("balance after transfer delete: %d", got)
	}
	// Only the deposit entry is left; account cannot be deleted, currency cannot change.
	if has, _ := s.AccountHasEntries(ctx, sqlc.AccountHasEntriesParams{ID: acc.ID, UserID: user.ID}); !has {
		t.Error("AccountHasEntries = false")
	}
	if n, err := s.SetAccountCurrency(ctx, sqlc.SetAccountCurrencyParams{ID: acc.ID, UserID: user.ID, CurrencyCode: "USD"}); err != nil || n != 0 {
		t.Errorf("SetAccountCurrency with entries: %d %v", n, err)
	}
	other := testdb.NewAccount(t, s, user)
	if n, err := s.SetAccountCurrency(ctx, sqlc.SetAccountCurrencyParams{ID: other.ID, UserID: user.ID, CurrencyCode: "USD"}); err != nil || n != 1 {
		t.Errorf("SetAccountCurrency empty account: %d %v", n, err)
	}
}

func TestListExpensesPagination(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()
	user := testdb.NewUser(t, s)
	acc := testdb.NewAccount(t, s, user)
	env := testdb.NewEnvelope(t, s, acc)
	envOther := testdb.NewEnvelope(t, s, acc)
	for day := 1; day <= 5; day++ {
		addExpense(t, s, user, date(2026, 12, day), map[uuid.UUID]int64{env.ID: int64(day * 100)})
		addExpense(t, s, user, date(2026, 12, day), map[uuid.UUID]int64{envOther.ID: 1})
	}

	var seen []sqlc.Expense
	var cursor *sqlc.Expense
	for range 10 {
		p := sqlc.ListExpensesParams{UserID: user.ID, PageSize: 3, EnvelopeID: uuid.NullUUID{UUID: env.ID, Valid: true}}
		if cursor != nil {
			p.CursorDate = cursor.OccurredOn
			p.CursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
		}
		page, err := s.ListExpenses(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		seen = append(seen, page...)
		cursor = &page[len(page)-1]
	}
	if len(seen) != 5 {
		t.Fatalf("seen %d expenses, want 5", len(seen))
	}
	for i := 1; i < len(seen); i++ {
		if seen[i-1].OccurredOn.Time.Before(seen[i].OccurredOn.Time) {
			t.Fatalf("not descending at %d", i)
		}
	}

	lines, err := s.ListExpenseLines(ctx, sqlc.ListExpenseLinesParams{ExpenseIds: []uuid.UUID{seen[0].ID}, UserID: user.ID})
	if err != nil || len(lines) != 1 || lines[0].AmountMinor != 500 || lines[0].CurrencyCode != "EUR" {
		t.Fatalf("lines: %+v %v", lines, err)
	}

	text, err := s.ListExpenses(ctx, sqlc.ListExpensesParams{UserID: user.ID, PageSize: 100, TextQuery: pgtype.Text{String: "TEST EXP", Valid: true}})
	if err != nil || len(text) != 10 {
		t.Fatalf("text search: %d %v", len(text), err)
	}
	ranged, err := s.ListExpenses(ctx, sqlc.ListExpensesParams{UserID: user.ID, PageSize: 100, FromDate: date(2026, 12, 2), ToDate: date(2026, 12, 3)})
	if err != nil || len(ranged) != 4 {
		t.Fatalf("range: %d %v", len(ranged), err)
	}
}

func TestListLimitUsage(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()
	user := testdb.NewUser(t, s)
	acc := testdb.NewAccount(t, s, user)
	env := testdb.NewEnvelope(t, s, acc)
	other := testdb.NewEnvelope(t, s, acc)

	// 2026-12-09 is a Wednesday. Monday = 12-07, Sunday = 12-06.
	for day, amount := range map[time.Time]int64{
		time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC): 1000, // previous month
		time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC):  1600,
		time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC):  800, // Saturday
		time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC):  100, // Sunday
		time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC):  200, // Monday
		time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC):  400, // today
		time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC): 5,   // future
	} {
		addExpense(t, s, user, pgtype.Date{Time: day, Valid: true}, map[uuid.UUID]int64{env.ID: amount})
	}
	// Spending on another envelope and a transfer must not count.
	addExpense(t, s, user, date(2026, 12, 9), map[uuid.UUID]int64{other.ID: 9999})
	addDeposit(t, s, acc, date(2026, 12, 8), map[uuid.UUID]int64{env.ID: 77777})

	setLimit := func(e sqlc.Envelope, period sqlc.LimitPeriod, days int32, amount int64) sqlc.EnvelopeLimit {
		t.Helper()
		l, err := s.UpsertLimit(ctx, sqlc.UpsertLimitParams{
			ID: testdb.NewID(t), EnvelopeID: e.ID, UserID: user.ID, LimitPeriod: period,
			Days: pgtype.Int4{Int32: days, Valid: days != 0}, AmountMinor: amount,
		})
		if err != nil {
			t.Fatalf("upsert limit %s: %v", period, err)
		}
		return l
	}
	week := setLimit(env, sqlc.LimitPeriodWeek, 0, 1000)
	setLimit(env, sqlc.LimitPeriodMonth, 0, 5000)
	setLimit(env, sqlc.LimitPeriodYear, 0, 100000)
	setLimit(env, sqlc.LimitPeriodRollingDays, 3, 700)
	// Upsert again: same row, new amount (NULLS NOT DISTINCT unique).
	week2 := setLimit(env, sqlc.LimitPeriodWeek, 0, 1200)
	if week2.ID != week.ID || week2.AmountMinor != 1200 {
		t.Fatalf("upsert did not update: %+v vs %+v", week2, week)
	}
	setLimit(other, sqlc.LimitPeriodWeek, 0, 50) // other envelope, same week

	usage := func(weekStart int32, envs []uuid.UUID) []sqlc.ListLimitUsageRow {
		t.Helper()
		rows, err := s.ListLimitUsage(ctx, sqlc.ListLimitUsageParams{
			UserID: user.ID, Today: date(2026, 12, 9), WeekStart: weekStart, EnvelopeIds: envs,
		})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	byPeriod := func(rows []sqlc.ListLimitUsageRow, p sqlc.LimitPeriod) sqlc.ListLimitUsageRow {
		t.Helper()
		for _, r := range rows {
			if r.Period == p {
				return r
			}
		}
		t.Fatalf("no row for period %s", p)
		return sqlc.ListLimitUsageRow{}
	}
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }
	check := func(name string, r sqlc.ListLimitUsageRow, start, end time.Time, spent, limit int64) {
		t.Helper()
		if !r.StartOn.Time.Equal(start) || !r.EndOn.Time.Equal(end) || r.SpentMinor != spent || r.AmountMinor != limit {
			t.Errorf("%s: start=%s end=%s spent=%d limit=%d; want %s %s %d %d", name,
				r.StartOn.Time.Format(time.DateOnly), r.EndOn.Time.Format(time.DateOnly), r.SpentMinor, r.AmountMinor,
				start.Format(time.DateOnly), end.Format(time.DateOnly), spent, limit)
		}
	}

	// Future dates inside the period count (spent = start <= date < end).
	monday := usage(1, []uuid.UUID{env.ID})
	if len(monday) != 4 {
		t.Fatalf("rows: %d, want 4 (envelope filter)", len(monday))
	}
	check("week, Monday start", byPeriod(monday, sqlc.LimitPeriodWeek), d(2026, 12, 7), d(2026, 12, 14), 200+400+5, 1200)
	check("month", byPeriod(monday, sqlc.LimitPeriodMonth), d(2026, 12, 1), d(2027, 1, 1), 1600+800+100+200+400+5, 5000)
	check("year", byPeriod(monday, sqlc.LimitPeriodYear), d(2026, 1, 1), d(2027, 1, 1), 1000+1600+800+100+200+400+5, 100000)
	check("rolling 3 days", byPeriod(monday, sqlc.LimitPeriodRollingDays), d(2026, 12, 7), d(2026, 12, 10), 200+400, 700)

	sunday := usage(0, []uuid.UUID{env.ID})
	check("week, Sunday start", byPeriod(sunday, sqlc.LimitPeriodWeek), d(2026, 12, 6), d(2026, 12, 13), 100+200+400+5, 1200)

	all := usage(1, nil)
	if len(all) != 5 {
		t.Fatalf("all rows: %d, want 5", len(all))
	}
	acct, err := s.ListLimitUsage(ctx, sqlc.ListLimitUsageParams{
		UserID: user.ID, Today: date(2026, 12, 9), WeekStart: 1, AccountID: uuid.NullUUID{UUID: acc.ID, Valid: true},
	})
	if err != nil || len(acct) != 5 {
		t.Fatalf("account filter: %d %v", len(acct), err)
	}

	// Another user sees no limits; archived envelopes are skipped.
	stranger := testdb.NewUser(t, s)
	if rows, _ := s.ListLimitUsage(ctx, sqlc.ListLimitUsageParams{UserID: stranger.ID, Today: date(2026, 12, 9), WeekStart: 1}); len(rows) != 0 {
		t.Errorf("stranger sees %d limits", len(rows))
	}
	if _, err := s.SetEnvelopeArchived(ctx, sqlc.SetEnvelopeArchivedParams{ID: other.ID, UserID: user.ID, Archived: true}); err != nil {
		t.Fatal(err)
	}
	if rows := usage(1, nil); len(rows) != 4 {
		t.Errorf("rows after archive: %d, want 4", len(rows))
	}
}

func TestRecurringUniqueAndSetNull(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()
	user := testdb.NewUser(t, s)
	acc := testdb.NewAccount(t, s, user)
	env := testdb.NewEnvelope(t, s, acc)

	rec, err := s.CreateRecurring(ctx, sqlc.CreateRecurringParams{
		ID: testdb.NewID(t), UserID: user.ID, Description: "rent", Freq: sqlc.RecurFreqMonthly, IntervalN: 1,
		StartOn: date(2026, 1, 31), NextRunOn: date(2026, 1, 31),
	})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.InsertRecurringLine(ctx, sqlc.InsertRecurringLineParams{
		RecurringExpenseID: rec.ID, EnvelopeID: env.ID, UserID: user.ID, AmountMinor: 500,
	}); err != nil || n != 1 {
		t.Fatalf("line: %d %v", n, err)
	}
	if n, err := s.CountActiveRecurringForEnvelope(ctx, sqlc.CountActiveRecurringForEnvelopeParams{EnvelopeID: env.ID, UserID: user.ID}); err != nil || n != 1 {
		t.Fatalf("active recurring: %d %v", n, err)
	}

	gen := func() (sqlc.Expense, error) {
		return s.CreateGeneratedExpense(ctx, sqlc.CreateGeneratedExpenseParams{
			ID: testdb.NewID(t), UserID: user.ID, OccurredOn: date(2026, 1, 31), Description: "rent",
			RecurringExpenseID: uuid.NullUUID{UUID: rec.ID, Valid: true}, OccurrenceOn: date(2026, 1, 31),
		})
	}
	exp, err := gen()
	if err != nil {
		t.Fatal(err)
	}
	// Second insert of the same occurrence is skipped (ON CONFLICT DO NOTHING, no row).
	if _, err := gen(); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("duplicate occurrence: got %v, want ErrNoRows", err)
	}
	// Plain insert of the same pair violates the unique constraint.
	_, err = s.Pool().Exec(ctx, `INSERT INTO expenses (id, user_id, occurred_on, description, recurring_expense_id, occurrence_on)
		VALUES ($1, $2, '2026-01-31', 'dup', $3, '2026-01-31')`, testdb.NewID(t), user.ID, rec.ID)
	requireState(t, err, stateUnique)
	// A rule reference without occurrence date violates the CHECK.
	_, err = s.Pool().Exec(ctx, `INSERT INTO expenses (id, user_id, occurred_on, description, recurring_expense_id)
		VALUES ($1, $2, '2026-01-31', 'bad', $3)`, testdb.NewID(t), user.ID, rec.ID)
	requireState(t, err, stateCheck)

	// An envelope used by a rule cannot be deleted (NO ACTION, see migration 00003).
	if _, err := s.DeleteEnvelope(ctx, sqlc.DeleteEnvelopeParams{ID: env.ID, UserID: user.ID}); err == nil {
		t.Fatal("envelope with recurring line deleted")
	} else {
		requireState(t, err, "23503") // foreign_key_violation
	}

	// Deleting the rule keeps the expense and clears the link.
	if n, err := s.DeleteRecurring(ctx, sqlc.DeleteRecurringParams{ID: rec.ID, UserID: user.ID}); err != nil || n != 1 {
		t.Fatalf("delete recurring: %d %v", n, err)
	}
	got, err := s.GetExpense(ctx, sqlc.GetExpenseParams{ID: exp.ID, UserID: user.ID})
	if err != nil {
		t.Fatalf("expense after rule delete: %v", err)
	}
	if got.RecurringExpenseID.Valid {
		t.Errorf("recurring_expense_id not cleared: %v", got.RecurringExpenseID)
	}
}

func TestLockDueRecurring(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()

	auckland := testdb.NewUser(t, s, testdb.WithTimezone("Pacific/Auckland")) // UTC+13 in December
	la := testdb.NewUser(t, s, testdb.WithTimezone("America/Los_Angeles"))    // UTC-8 in December

	newRule := func(u sqlc.User, due pgtype.Date, paused bool) sqlc.RecurringExpense {
		t.Helper()
		r, err := s.CreateRecurring(ctx, sqlc.CreateRecurringParams{
			ID: testdb.NewID(t), UserID: u.ID, Description: "r", Freq: sqlc.RecurFreqDaily, IntervalN: 1,
			StartOn: date(2026, 12, 1), NextRunOn: due,
		})
		if err != nil {
			t.Fatal(err)
		}
		if paused {
			if _, err := s.SetRecurringPaused(ctx, sqlc.SetRecurringPausedParams{ID: r.ID, UserID: u.ID, Paused: true, NextRunOn: due}); err != nil {
				t.Fatal(err)
			}
		}
		return r
	}
	dueAuckland := newRule(auckland, date(2026, 12, 11), false)
	notDueLA := newRule(la, date(2026, 12, 11), false)
	dueLA := newRule(la, date(2026, 12, 10), false)
	paused := newRule(auckland, date(2026, 12, 1), true)
	finished := newRule(auckland, pgtype.Date{}, false)

	// 2026-12-10 20:00 UTC = 2026-12-11 09:00 in Auckland, 2026-12-10 12:00 in Los Angeles.
	now := time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)

	lock := func(q *sqlc.Queries) []sqlc.LockDueRecurringRow {
		t.Helper()
		rows, err := q.LockDueRecurring(ctx, sqlc.LockDueRecurringParams{Now: now, BatchSize: 50})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	ids := func(rows []sqlc.LockDueRecurringRow) map[uuid.UUID]string {
		m := map[uuid.UUID]string{}
		for _, r := range rows {
			m[r.ID] = r.Timezone
		}
		return m
	}

	// Time zone handling: the Auckland rule (due 12-11) and the LA rule (due 12-10) are due.
	// The LA rule due 12-11 is not due yet. Paused and finished rules are never due.
	got := ids(lock(s.Queries))
	if len(got) != 2 || got[dueAuckland.ID] != "Pacific/Auckland" || got[dueLA.ID] != "America/Los_Angeles" {
		t.Fatalf("due rules: %v (not due LA %s, paused %s, finished %s)", got, notDueLA.ID, paused.ID, finished.ID)
	}
	rows := lock(s.Queries)
	if len(rows) != 2 || rows[0].NextRunOn.Time.After(rows[1].NextRunOn.Time) {
		t.Fatalf("not ordered by next_run_on: %+v", rows)
	}

	// SKIP LOCKED: while tx1 holds the rows, tx2 sees none. After commit they are visible again.
	err := s.InTx(ctx, func(q1 *sqlc.Queries) error {
		if n := len(lock(q1)); n != 2 {
			t.Errorf("tx1 locked %d rows, want 2", n)
		}
		return s.InTx(ctx, func(q2 *sqlc.Queries) error {
			if n := len(lock(q2)); n != 0 {
				t.Errorf("tx2 saw %d locked rows, want 0", n)
			}
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(lock(s.Queries)); n != 2 {
		t.Errorf("after commit: %d rows, want 2", n)
	}

	// Advancing the schedule removes a rule from the due list.
	if _, err := s.SetRecurringSchedule(ctx, sqlc.SetRecurringScheduleParams{ID: dueLA.ID, NextIndex: 10, NextRunOn: date(2026, 12, 11)}); err != nil {
		t.Fatal(err)
	}
	if got := ids(lock(s.Queries)); len(got) != 1 || got[dueAuckland.ID] == "" {
		t.Errorf("after advance: %v", got)
	}
}

func TestSessions(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()
	user := testdb.NewUser(t, s, testdb.WithPasswordHash("$argon2id$x"))
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	mk := func(id string, ip netip.Addr, expires time.Time) {
		t.Helper()
		if _, err := s.CreateSession(ctx, sqlc.CreateSessionParams{
			ID: []byte(id), UserID: user.ID, ExpiresAt: expires, UserAgent: "go-test", Ip: ip,
		}); err != nil {
			t.Fatalf("create session %s: %v", id, err)
		}
	}
	mk("live", netip.MustParseAddr("203.0.113.7"), now.Add(24*time.Hour))
	mk("noip", netip.Addr{}, now.Add(24*time.Hour))
	mk("old", netip.Addr{}, now.Add(-time.Hour))

	row, err := s.GetSessionWithUser(ctx, sqlc.GetSessionWithUserParams{ID: []byte("live"), Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if row.User.ID != user.ID || row.Session.Ip != netip.MustParseAddr("203.0.113.7") || !row.User.PasswordHash.Valid {
		t.Errorf("session row: %+v", row)
	}
	row, err = s.GetSessionWithUser(ctx, sqlc.GetSessionWithUserParams{ID: []byte("noip"), Now: now})
	if err != nil || row.Session.Ip.IsValid() {
		t.Errorf("noip: %+v %v", row.Session.Ip, err)
	}
	if _, err := s.GetSessionWithUser(ctx, sqlc.GetSessionWithUserParams{ID: []byte("old"), Now: now}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("expired session: %v", err)
	}

	if n, err := s.TouchSession(ctx, sqlc.TouchSessionParams{ID: []byte("noip"), Now: now, ExpiresAt: now.Add(48 * time.Hour)}); err != nil || n != 1 {
		t.Errorf("touch: %d %v", n, err)
	}
	if n, err := s.DeleteExpiredSessions(ctx, now); err != nil || n != 1 {
		t.Errorf("cleanup: %d %v", n, err)
	}
	admin, err := s.ListSessions(ctx, sqlc.ListSessionsParams{PageSize: 10})
	if err != nil || len(admin) != 2 || admin[0].Username != user.Username {
		t.Errorf("admin list: %+v %v", admin, err)
	}
	if n, err := s.DeleteOtherSessionsByUser(ctx, sqlc.DeleteOtherSessionsByUserParams{UserID: user.ID, KeepID: []byte("live")}); err != nil || n != 1 {
		t.Errorf("delete others: %d %v", n, err)
	}
	stranger := testdb.NewUser(t, s)
	if n, _ := s.DeleteSessionForUser(ctx, sqlc.DeleteSessionForUserParams{ID: []byte("live"), UserID: stranger.ID}); n != 0 {
		t.Error("stranger revoked a session")
	}
}

func TestIdentities(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()
	alice := testdb.NewUser(t, s)
	bob := testdb.NewUser(t, s)

	invite := func(u sqlc.User, email string) (sqlc.UserIdentity, error) {
		return s.CreateIdentity(ctx, sqlc.CreateIdentityParams{
			ID: testdb.NewID(t), UserID: u.ID, Provider: "google", Email: pgtype.Text{String: email, Valid: true},
		})
	}
	inv, err := invite(alice, "a@example.com")
	if err != nil {
		t.Fatal(err)
	}
	// Same provider + email invite for another user: partial unique index.
	_, err = invite(bob, "a@example.com")
	requireState(t, err, stateUnique)
	// Same user, same provider again: UNIQUE (user_id, provider).
	_, err = invite(alice, "other@example.com")
	requireState(t, err, stateUnique)
	// Neither provider_user_id nor email: CHECK.
	_, err = s.CreateIdentity(ctx, sqlc.CreateIdentityParams{ID: testdb.NewID(t), UserID: bob.ID, Provider: "github"})
	requireState(t, err, stateCheck)

	found, err := s.GetInviteByEmail(ctx, sqlc.GetInviteByEmailParams{Provider: "google", Email: pgtype.Text{String: "a@example.com", Valid: true}})
	if err != nil || found.ID != inv.ID {
		t.Fatalf("invite lookup: %+v %v", found, err)
	}
	now := time.Now()
	claimed, err := s.ClaimInvite(ctx, sqlc.ClaimInviteParams{ID: inv.ID, ProviderUserID: pgtype.Text{String: "g-123", Valid: true}, Now: now})
	if err != nil || claimed.ProviderUserID.String != "g-123" {
		t.Fatalf("claim: %+v %v", claimed, err)
	}
	// Second claim finds no pending invite.
	if _, err := s.ClaimInvite(ctx, sqlc.ClaimInviteParams{ID: inv.ID, ProviderUserID: pgtype.Text{String: "g-999", Valid: true}}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("second claim: %v", err)
	}
	if _, err := s.GetInviteByEmail(ctx, sqlc.GetInviteByEmailParams{Provider: "google", Email: pgtype.Text{String: "a@example.com", Valid: true}}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("invite still pending: %v", err)
	}
	// Same Google account for Bob: UNIQUE (provider, provider_user_id).
	_, err = s.CreateIdentity(ctx, sqlc.CreateIdentityParams{
		ID: testdb.NewID(t), UserID: bob.ID, Provider: "google", ProviderUserID: pgtype.Text{String: "g-123", Valid: true},
	})
	requireState(t, err, stateUnique)
	byProvider, err := s.GetIdentityByProviderUser(ctx, sqlc.GetIdentityByProviderUserParams{Provider: "google", ProviderUserID: pgtype.Text{String: "g-123", Valid: true}})
	if err != nil || byProvider.UserID != alice.ID {
		t.Fatalf("by provider user: %+v %v", byProvider, err)
	}
	// After the claim the email is free for a new invite.
	if _, err := invite(bob, "a@example.com"); err != nil {
		t.Errorf("new invite after claim: %v", err)
	}
	if n, err := s.CountIdentitiesByUser(ctx, alice.ID); err != nil || n != 1 {
		t.Errorf("count: %d %v", n, err)
	}
}

func TestInTxRollback(t *testing.T) {
	t.Parallel()
	s := testdb.New(t)
	ctx := context.Background()
	sentinel := errors.New("boom")
	var id uuid.UUID
	err := s.InTx(ctx, func(q *sqlc.Queries) error {
		u, err := q.CreateUser(ctx, sqlc.CreateUserParams{ID: testdb.NewID(t), Username: "rollback", Role: sqlc.UserRoleUser, Timezone: "UTC", WeekStart: 1})
		id = u.ID
		if err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.GetUserByID(ctx, id); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("user survived rollback: %v", err)
	}
}
