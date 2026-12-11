//go:build integration

package service_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/period"
	"github.com/dusansimic/piggy-bank/backend/internal/service"
	"github.com/dusansimic/piggy-bank/backend/internal/testdb"
)

// Two envelopes of one EUR account and one envelope of an RSD account in one expense.
func TestExpenseAcrossAccountsAndCurrencies(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	eur := a.account("Euro", "EUR", "Food", "Fun")
	rsd := a.account("Dinar", "RSD", "Rent")
	a.deposit(eur.ID, 100_000, "2026-03-01", ratio(eur.Env["Food"], 1), ratio(eur.Env["Fun"], 1))
	a.deposit(rsd.ID, 5_000_000, "2026-03-01", ratio(rsd.Env["Rent"], 1))

	exp := a.expense("2026-03-05", "Trip", line(eur.Env["Food"], 1250), line(eur.Env["Fun"], 500), line(rsd.Env["Rent"], 120_000))
	if len(exp.GetLines()) != 3 || exp.GetLines()[2].GetAccountId() != rsd.ID || exp.GetLines()[2].GetAmount().GetCurrencyCode() != "RSD" {
		t.Fatalf("lines = %v", exp.GetLines())
	}
	subs := exp.GetSubtotals()
	if len(subs) != 2 || subs[0].GetCurrencyCode() != "EUR" || subs[0].GetAmountMinor() != 1750 || subs[1].GetCurrencyCode() != "RSD" || subs[1].GetAmountMinor() != 120_000 {
		t.Fatalf("subtotals = %v", subs)
	}
	a.wantBalance(eur.ID, "Food", 50_000-1250)
	a.wantBalance(eur.ID, "Fun", 50_000-500)
	a.wantBalance(rsd.ID, "Rent", 5_000_000-120_000)

	got := must(e.Expense.GetExpense(a.ctx(), &piggybankv1.GetExpenseRequest{ExpenseId: exp.GetId()})).GetExpense()
	if got.GetDescription() != "Trip" || got.GetOccurredOn() != "2026-03-05" || len(got.GetLines()) != 3 {
		t.Fatalf("GetExpense = %v", got)
	}

	// Filter by account: both accounts' expenses are found by their own account id.
	for _, id := range []string{eur.ID, rsd.ID} {
		list := must(e.Expense.ListExpenses(a.ctx(), &piggybankv1.ListExpensesRequest{AccountId: id}))
		if len(list.GetExpenses()) != 1 {
			t.Fatalf("filter account %s: %d", id, len(list.GetExpenses()))
		}
	}

	// Update replaces lines in one transaction: the Fun and Rent amounts go back.
	upd := must(e.Expense.UpdateExpense(a.ctx(), &piggybankv1.UpdateExpenseRequest{
		ExpenseId: exp.GetId(), OccurredOn: "2026-03-06", Description: "Trip 2", Note: "n", Lines: []*piggybankv1.ExpenseLine{line(eur.Env["Food"], 2000)},
	})).GetExpense()
	if len(upd.GetLines()) != 1 || upd.GetDescription() != "Trip 2" || upd.GetOccurredOn() != "2026-03-06" {
		t.Fatalf("updated = %v", upd)
	}
	a.wantBalance(eur.ID, "Food", 50_000-2000)
	a.wantBalance(eur.ID, "Fun", 50_000)
	a.wantBalance(rsd.ID, "Rent", 5_000_000)

	if _, err := e.Expense.DeleteExpense(a.ctx(), &piggybankv1.DeleteExpenseRequest{ExpenseId: exp.GetId()}); err != nil {
		t.Fatal(err)
	}
	a.wantBalance(eur.ID, "Food", 50_000)
	_, err := e.Expense.GetExpense(a.ctx(), &piggybankv1.GetExpenseRequest{ExpenseId: exp.GetId()})
	wantCode(t, err, connect.CodeNotFound)
}

func TestExpenseOverspendMakesEnvelopeNegative(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "Food", "Fun")
	a.deposit(acc.ID, 1000, "2026-03-01", ratio(acc.Env["Food"], 1))

	a.expense("2026-03-02", "Big dinner", line(acc.Env["Food"], 2500))
	bal, total := a.balances(acc.ID)
	if bal["Food"] != -1500 || bal["Fun"] != 0 || total != -1500 {
		t.Fatalf("balances = %v total %d", bal, total)
	}
	// A transfer from another envelope fixes it (rule 7.3).
	a.wantBalance(acc.ID, "Food", -1500)
}

func TestExpenseValidation(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "Food", "Fun", "Old")
	if _, err := e.Envelope.ArchiveEnvelope(a.ctx(), &piggybankv1.ArchiveEnvelopeRequest{EnvelopeId: acc.Env["Old"]}); err != nil {
		t.Fatal(err)
	}
	create := func(on, desc string, lines ...*piggybankv1.ExpenseLine) error {
		_, err := e.Expense.CreateExpense(a.ctx(), &piggybankv1.CreateExpenseRequest{OccurredOn: on, Description: desc, Lines: lines})
		return err
	}
	food, fun, old := acc.Env["Food"], acc.Env["Fun"], acc.Env["Old"]

	wantInvalid(t, create("", "x"), "lines")
	wantInvalid(t, create("", "x", line(food, 0)), "lines[0].amount_minor")
	wantInvalid(t, create("", "x", line(food, 10), line(fun, -5)), "lines[1].amount_minor")
	wantInvalid(t, create("", "x", line(food, 1_000_000_000_001)), "lines[0].amount_minor")
	wantInvalid(t, create("", "x", line(food, 10), line(fun, 10), line(food, 10)), "lines[2].envelope_id")
	wantInvalid(t, create("", "x", line(food, 10), line(old, 10)), "lines[1].envelope_id")
	wantInvalid(t, create("", "x", line("nope", 10)), "lines[0].envelope_id")
	wantInvalid(t, create("2026-02-30", "x", line(food, 10)), "occurred_on")
	wantInvalid(t, create("", "", line(food, 10)), "description")
	wantInvalid(t, create("", string(make([]rune, 201)), line(food, 10)), "description")
}

func TestExpenseValidationMore(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "Food")
	_ = a.account("Dinar", "RSD", "Rent")

	// 51 lines.
	var lines []*piggybankv1.ExpenseLine
	for range 51 {
		lines = append(lines, line(acc.Env["Food"], 1))
	}
	_, err := e.Expense.CreateExpense(a.ctx(), &piggybankv1.CreateExpenseRequest{Description: "x", Lines: lines})
	wantInvalid(t, err, "lines")

	// Long note.
	_, err = e.Expense.CreateExpense(a.ctx(), &piggybankv1.CreateExpenseRequest{Description: "x", Note: repeat("n", 1001), Lines: []*piggybankv1.ExpenseLine{line(acc.Env["Food"], 1)}})
	wantInvalid(t, err, "note")

	// Failed calls write nothing.
	list := must(e.Expense.ListExpenses(a.ctx(), &piggybankv1.ListExpensesRequest{}))
	if len(list.GetExpenses()) != 0 {
		t.Fatalf("expenses after failures: %d", len(list.GetExpenses()))
	}
	if _, total := a.balances(acc.ID); total != 0 {
		t.Fatalf("balance = %d", total)
	}

	// Future dates are allowed.
	a.expense("2099-01-01", "future", line(acc.Env["Food"], 5))
}

func repeat(s string, n int) string {
	out := make([]byte, 0, len(s)*n)
	for range n {
		out = append(out, s...)
	}
	return string(out)
}

func TestExpenseFiltersAndPagination(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "Food", "Fun")
	for i := 1; i <= 5; i++ {
		on := sprintDate(2026, 3, i)
		if i == 4 { // two expenses on one day: the order inside a day is by id, newest first
			a.expense(on, "Lunch again", line(acc.Env["Fun"], 7))
		}
		a.expense(on, "Lunch "+string(rune('0'+i)), line(acc.Env["Food"], int64(i)))
	}

	var got []string
	token := ""
	pages := 0
	for {
		res := must(e.Expense.ListExpenses(a.ctx(), &piggybankv1.ListExpensesRequest{PageSize: 2, PageToken: token}))
		pages++
		for _, x := range res.GetExpenses() {
			got = append(got, x.GetId())
		}
		if token = res.GetNextPageToken(); token == "" {
			break
		}
	}
	if pages != 3 || len(got) != 6 || len(slices.Compact(slices.Sorted(slices.Values(got)))) != 6 {
		t.Fatalf("pages %d, ids %d", pages, len(got))
	}
	all := must(e.Expense.ListExpenses(a.ctx(), &piggybankv1.ListExpensesRequest{PageSize: 200}))
	var order []string
	for _, x := range all.GetExpenses() {
		order = append(order, x.GetId())
	}
	if !slices.Equal(order, got) {
		t.Fatal("paged order differs from the full list")
	}
	dates := []string{}
	for _, x := range all.GetExpenses() {
		dates = append(dates, x.GetOccurredOn())
	}
	if !slices.IsSortedFunc(dates, func(a, b string) int { return -compare(a, b) }) {
		t.Fatalf("not newest first: %v", dates)
	}

	list := func(req *piggybankv1.ListExpensesRequest) int {
		return len(must(e.Expense.ListExpenses(a.ctx(), req)).GetExpenses())
	}
	if n := list(&piggybankv1.ListExpensesRequest{FromOn: "2026-03-02", ToOn: "2026-03-04"}); n != 4 {
		t.Fatalf("date range: %d", n)
	}
	if n := list(&piggybankv1.ListExpensesRequest{EnvelopeId: acc.Env["Fun"]}); n != 1 {
		t.Fatalf("envelope filter: %d", n)
	}
	if n := list(&piggybankv1.ListExpensesRequest{AccountId: acc.ID}); n != 6 {
		t.Fatalf("account filter: %d", n)
	}
	if n := list(&piggybankv1.ListExpensesRequest{Text: "AGAIN"}); n != 1 {
		t.Fatalf("text filter: %d", n)
	}
	if n := list(&piggybankv1.ListExpensesRequest{Text: "%"}); n != 0 {
		t.Fatalf("text filter must not use wildcards: %d", n)
	}

	_, err := e.Expense.ListExpenses(a.ctx(), &piggybankv1.ListExpensesRequest{PageToken: "garbage"})
	wantInvalid(t, err, "page_token")
	_, err = e.Expense.ListExpenses(a.ctx(), &piggybankv1.ListExpensesRequest{PageSize: 201})
	wantInvalid(t, err, "page_size")
	_, err = e.Expense.ListExpenses(a.ctx(), &piggybankv1.ListExpensesRequest{FromOn: "2026-03-05", ToOn: "2026-03-01"})
	wantInvalid(t, err, "from_on")
}

func compare(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func TestActivityPagination(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "Food", "Fun")
	a.deposit(acc.ID, 10_000, "2026-03-01", ratio(acc.Env["Food"], 1), ratio(acc.Env["Fun"], 1))
	for i := 2; i <= 6; i++ {
		a.expense(sprintDate(2026, 3, i), "e", line(acc.Env["Food"], 10))
	}
	collect := func(req *piggybankv1.ListActivityRequest) []*piggybankv1.ActivityEntry {
		var out []*piggybankv1.ActivityEntry
		for {
			req.PageSize = 3
			res := must(e.Account.ListActivity(a.ctx(), req))
			out = append(out, res.GetEntries()...)
			if req.PageToken = res.GetNextPageToken(); req.PageToken == "" {
				return out
			}
		}
	}
	all := collect(&piggybankv1.ListActivityRequest{AccountId: acc.ID})
	if len(all) != 7 { // 2 deposit entries + 5 expense entries
		t.Fatalf("entries = %d", len(all))
	}
	ids := map[string]bool{}
	for _, en := range all {
		ids[en.GetId()] = true
	}
	if len(ids) != 7 || all[0].GetOccurredOn() != "2026-03-06" || all[0].GetDescription() != "e" || all[0].GetAmount().GetAmountMinor() != -10 {
		t.Fatalf("entries = %v", all)
	}
	if got := collect(&piggybankv1.ListActivityRequest{EnvelopeId: acc.Env["Fun"]}); len(got) != 1 {
		t.Fatalf("envelope activity = %d", len(got))
	}
	if got := collect(&piggybankv1.ListActivityRequest{AccountId: acc.ID, FromOn: "2026-03-05", ToOn: "2026-03-06"}); len(got) != 2 {
		t.Fatalf("date range = %d", len(got))
	}
	_, err := e.Account.ListActivity(a.ctx(), &piggybankv1.ListActivityRequest{})
	wantInvalid(t, err, "account_id")
}

// CreateExpenseTx is what the scheduler (P6) calls.
func TestCreateExpenseTxForScheduler(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "Food")
	ruleID := e.insertRecurring(a.user.ID, acc.Env["Food"], "2026-04-01")

	in := service.ExpenseInput{
		OccurredOn: period.NewDate(2026, 3, 1), Description: "Netflix",
		Lines:              []service.ExpenseLineInput{{EnvelopeID: uuid.MustParse(acc.Env["Food"]), AmountMinor: 999}},
		RecurringExpenseID: uuid.NullUUID{UUID: ruleID, Valid: true},
		OccurrenceOn:       pgtype.Date{Time: period.NewDate(2026, 3, 1).Time(), Valid: true},
	}
	run := func() error {
		return e.store.InTx(context.Background(), func(q *sqlc.Queries) error {
			_, _, err := service.CreateExpenseTx(context.Background(), q, a.user.ID, in)
			return err
		})
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if err := run(); !errors.Is(err, service.ErrExpenseExists) {
		t.Fatalf("second run = %v, want ErrExpenseExists", err)
	}
	a.wantBalance(acc.ID, "Food", -999)
	list := must(e.Expense.ListExpenses(a.ctx(), &piggybankv1.ListExpensesRequest{}))
	if len(list.GetExpenses()) != 1 || list.GetExpenses()[0].GetRecurringExpenseId() != ruleID.String() || list.GetExpenses()[0].GetOccurrenceOn() != "2026-03-01" {
		t.Fatalf("expenses = %v", list.GetExpenses())
	}

	// The same validation as the RPC: a foreign envelope is rejected.
	b := e.actor()
	in.OccurrenceOn = pgtype.Date{Time: period.NewDate(2026, 3, 2).Time(), Valid: true}
	err := e.store.InTx(context.Background(), func(q *sqlc.Queries) error {
		_, _, err := service.CreateExpenseTx(context.Background(), q, b.user.ID, in)
		return err
	})
	wantCode(t, err, connect.CodeNotFound)
}

// insertRecurring inserts a minimal unfinished recurring rule that uses the envelope. The
// RecurringExpenseService does not exist yet in P5.
func (e *env) insertRecurring(userID uuid.UUID, envelopeID, nextRun string) uuid.UUID {
	e.t.Helper()
	id := testdb.NewID(e.t)
	pool := e.store.Pool()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO recurring_expenses (id, user_id, description, freq, start_on, next_run_on)
		VALUES ($1, $2, 'rule', 'monthly', '2026-01-01', $3)`, id, userID, nextRun); err != nil {
		e.t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO recurring_expense_lines (recurring_expense_id, envelope_id, amount_minor, position)
		VALUES ($1, $2, 100, 0)`, id, envelopeID); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// An expense can be edited when a line keeps its archived envelope. A new line on an archived
// envelope is still refused.
func TestUpdateExpenseKeepsArchivedEnvelope(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "Food", "Old", "Gone")
	a.deposit(acc.ID, 10_000, "2026-03-01", ratio(acc.Env["Food"], 1), ratio(acc.Env["Old"], 1), ratio(acc.Env["Gone"], 1))
	// Spend the whole Old and Gone balances so both can be archived.
	exp := a.expense("2026-03-05", "Mixed", line(acc.Env["Food"], 100), line(acc.Env["Old"], 3333), line(acc.Env["Gone"], 3333))
	for _, name := range []string{"Old", "Gone"} {
		if _, err := e.Envelope.ArchiveEnvelope(a.ctx(), &piggybankv1.ArchiveEnvelopeRequest{EnvelopeId: acc.Env[name]}); err != nil {
			t.Fatalf("archive %s: %v", name, err)
		}
	}
	update := func(lines ...*piggybankv1.ExpenseLine) error {
		_, err := e.Expense.UpdateExpense(a.ctx(), &piggybankv1.UpdateExpenseRequest{
			ExpenseId: exp.GetId(), OccurredOn: "2026-03-05", Description: "Mixed", Lines: lines,
		})
		return err
	}

	// Keeping the archived envelopes is fine, also with changed amounts.
	if err := update(line(acc.Env["Food"], 200), line(acc.Env["Old"], 3000), line(acc.Env["Gone"], 3333)); err != nil {
		t.Fatalf("update with kept archived envelopes: %v", err)
	}
	a.wantBalance(acc.ID, "Old", 333)

	// Dropping one archived envelope works. Adding it again is a new line: refused.
	if err := update(line(acc.Env["Food"], 200), line(acc.Env["Old"], 3000)); err != nil {
		t.Fatalf("drop archived line: %v", err)
	}
	err := update(line(acc.Env["Food"], 200), line(acc.Env["Old"], 3000), line(acc.Env["Gone"], 10))
	wantCode(t, err, connect.CodeInvalidArgument)
	if err == nil || !strings.Contains(err.Error(), "lines[2].envelope_id") {
		t.Fatalf("error = %v", err)
	}
	// The failed update changed nothing.
	got := must(e.Expense.GetExpense(a.ctx(), &piggybankv1.GetExpenseRequest{ExpenseId: exp.GetId()})).GetExpense()
	if len(got.GetLines()) != 2 {
		t.Fatalf("lines after failed update = %v", got.GetLines())
	}

	// A brand new expense on an archived envelope is refused.
	_, err = e.Expense.CreateExpense(a.ctx(), &piggybankv1.CreateExpenseRequest{
		OccurredOn: "2026-03-06", Description: "New", Lines: []*piggybankv1.ExpenseLine{line(acc.Env["Old"], 1)},
	})
	wantCode(t, err, connect.CodeInvalidArgument)
}
