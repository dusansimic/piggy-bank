//go:build integration

package service_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/scheduler"
	"github.com/dusansimic/piggy-bank/backend/internal/testdb"
)

func (e *env) scheduler(opts ...scheduler.Option) *scheduler.Scheduler {
	opts = append([]scheduler.Option{scheduler.WithSessionCleaner(auth.NewManager(e.store, e.clk, true))}, opts...)
	return scheduler.New(e.store, e.clk, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Minute, opts...)
}

func (e *env) tick(s *scheduler.Scheduler) scheduler.Stats {
	e.t.Helper()
	st, err := s.TickOnce(context.Background())
	if err != nil {
		e.t.Fatalf("tick: %v", err)
	}
	return st
}

func (a *actor) recurring(desc string, freq piggybankv1.RecurFreq, interval int32, start, end string, lines ...*piggybankv1.ExpenseLine) *piggybankv1.RecurringExpense {
	a.t.Helper()
	return must(a.e.Recurring.CreateRecurringExpense(a.ctx(), &piggybankv1.CreateRecurringExpenseRequest{
		Description: desc, Freq: freq, Interval: interval, StartOn: start, EndOn: end, Lines: lines,
	})).GetRecurringExpense()
}

func (a *actor) monthly(desc, start string, lines ...*piggybankv1.ExpenseLine) *piggybankv1.RecurringExpense {
	a.t.Helper()
	return a.recurring(desc, piggybankv1.RecurFreq_RECUR_FREQ_MONTHLY, 1, start, "", lines...)
}

// refresh logs in again at the current fake time (a session idles out after 30 days).
func (a *actor) refresh() { a.token = a.e.mustLogin(a.user).Token }

func (a *actor) getRule(id string) *piggybankv1.RecurringExpense {
	a.t.Helper()
	return must(a.e.Recurring.GetRecurringExpense(a.ctx(), &piggybankv1.GetRecurringExpenseRequest{RecurringExpenseId: id})).GetRecurringExpense()
}

func (a *actor) expenses() []*piggybankv1.Expense {
	a.t.Helper()
	var out []*piggybankv1.Expense
	tok := ""
	for {
		res := must(a.e.Expense.ListExpenses(a.ctx(), &piggybankv1.ListExpensesRequest{PageSize: 200, PageToken: tok}))
		out = append(out, res.GetExpenses()...)
		if tok = res.GetNextPageToken(); tok == "" {
			return out
		}
	}
}

// occurrences returns the occurrence dates of generated expenses, oldest first.
func (a *actor) occurrences() []string {
	a.t.Helper()
	exps := a.expenses()
	var out []string
	for i := len(exps) - 1; i >= 0; i-- {
		if exps[i].GetRecurringExpenseId() != "" {
			out = append(out, exps[i].GetOccurrenceOn())
		}
	}
	return out
}

func sameStrings(a, b []string) bool { return slices.Equal(a, b) }

func utc(y int, m time.Month, d, h int) time.Time { return time.Date(y, m, d, h, 0, 0, 0, time.UTC) }

func TestRecurringCatchUpMonthlyClamp(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 4, 5, 8)) // 2025 is not a leap year
	a := e.actor()
	acc := a.account("Main", "EUR", "Rent")
	rule := a.monthly("Rent", "2025-01-31", line(acc.Env["Rent"], 5000))
	if rule.GetNextRunOn() != "2025-01-31" || rule.GetPaused() || rule.GetLastError() != "" || len(rule.GetLines()) != 1 {
		t.Fatalf("rule = %v", rule)
	}
	s := e.scheduler()
	st := e.tick(s)
	if st.Created != 3 || st.Failed != 0 {
		t.Fatalf("stats = %+v", st)
	}
	want := []string{"2025-01-31", "2025-02-28", "2025-03-31"}
	if got := a.occurrences(); !sameStrings(got, want) {
		t.Fatalf("occurrences = %v, want %v", got, want)
	}
	for _, x := range a.expenses() {
		if x.GetOccurrenceOn() != x.GetOccurredOn() || x.GetRecurringExpenseId() != rule.GetId() || x.GetDescription() != "Rent" || x.GetSubtotals()[0].GetAmountMinor() != 5000 {
			t.Fatalf("expense = %v", x)
		}
	}
	a.wantBalance(acc.ID, "Rent", -15000)
	if got := a.getRule(rule.GetId()); got.GetNextRunOn() != "2025-04-30" {
		t.Fatalf("next = %v", got)
	}
	// Second run and a run on a later day inside the same occurrence do nothing.
	if st := e.tick(s); st.Rules != 0 || st.Created != 0 {
		t.Fatalf("second tick = %+v", st)
	}
	e.clk.Set(utc(2025, 4, 29, 8))
	if st := e.tick(s); st.Created != 0 {
		t.Fatalf("tick before due = %+v", st)
	}
	e.clk.Set(utc(2025, 4, 30, 0))
	if st := e.tick(s); st.Created != 1 {
		t.Fatalf("tick on due date = %+v", st)
	}
	if n := len(a.occurrences()); n != 4 {
		t.Fatalf("occurrences = %d", n)
	}
}

func TestRecurringLeapFebruary(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2024, 3, 1, 8))
	a := e.actor()
	acc := a.account("Main", "EUR", "Rent")
	a.monthly("Rent", "2024-01-31", line(acc.Env["Rent"], 100))
	e.tick(e.scheduler())
	if got, want := a.occurrences(), []string{"2024-01-31", "2024-02-29"}; !sameStrings(got, want) {
		t.Fatalf("occurrences = %v", got)
	}
}

func TestRecurringParallelTicksNoDuplicates(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 6, 1, 8))
	a := e.actor()
	acc := a.account("Main", "EUR", "Food")
	for i := 0; i < 6; i++ {
		a.recurring("Daily", piggybankv1.RecurFreq_RECUR_FREQ_DAILY, 1, "2025-05-20", "", line(acc.Env["Food"], 10))
	}
	s1, s2 := e.scheduler(scheduler.WithBatchSize(2)), e.scheduler(scheduler.WithBatchSize(2))
	var wg sync.WaitGroup
	var created [2]int
	for i, s := range []*scheduler.Scheduler{s1, s2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, err := s.TickOnce(context.Background())
			if err != nil {
				t.Errorf("tick: %v", err)
			}
			created[i] = st.Created
		}()
	}
	wg.Wait()
	// 6 rules x 13 days (05-20..06-01).
	if total := len(a.expenses()); total != 78 || created[0]+created[1] != 78 {
		t.Fatalf("expenses = %d, created = %v", total, created)
	}
	if st := e.tick(s1); st.Created != 0 {
		t.Fatalf("again = %+v", st)
	}
}

func TestRecurringPausedAndResume(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 1, 10, 8))
	a := e.actor()
	acc := a.account("Main", "EUR", "Food")
	rule := a.monthly("Sub", "2025-01-15", line(acc.Env["Food"], 900))
	s := e.scheduler()

	p := must(e.Recurring.SetPaused(a.ctx(), &piggybankv1.SetPausedRequest{RecurringExpenseId: rule.GetId(), Paused: true})).GetRecurringExpense()
	if !p.GetPaused() {
		t.Fatal("not paused")
	}
	e.clk.Set(utc(2025, 3, 20, 8)) // Jan 15, Feb 15, Mar 15 pass while paused
	a.refresh()
	if st := e.tick(s); st.Rules != 0 || len(a.expenses()) != 0 {
		t.Fatalf("paused rule ran: %+v", st)
	}
	r := must(e.Recurring.SetPaused(a.ctx(), &piggybankv1.SetPausedRequest{RecurringExpenseId: rule.GetId(), Paused: false})).GetRecurringExpense()
	if r.GetPaused() || r.GetNextRunOn() != "2025-04-15" {
		t.Fatalf("resumed = %v", r)
	}
	if st := e.tick(s); st.Created != 0 || len(a.expenses()) != 0 {
		t.Fatalf("missed occurrences were created: %+v", st)
	}
	e.clk.Set(utc(2025, 4, 15, 8))
	if st := e.tick(s); st.Created != 1 {
		t.Fatalf("stats = %+v", st)
	}
	if got := a.occurrences(); !sameStrings(got, []string{"2025-04-15"}) {
		t.Fatalf("occurrences = %v", got)
	}
}

func TestRecurringSkipNext(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 1, 1, 8))
	a := e.actor()
	acc := a.account("Main", "EUR", "Food")
	rule := a.recurring("Gym", piggybankv1.RecurFreq_RECUR_FREQ_MONTHLY, 1, "2025-01-10", "2025-02-20", line(acc.Env["Food"], 900))
	skip := func() (*piggybankv1.RecurringExpense, error) {
		res, err := e.Recurring.SkipNext(a.ctx(), &piggybankv1.SkipNextRequest{RecurringExpenseId: rule.GetId()})
		return res.GetRecurringExpense(), err
	}
	r, err := skip()
	if err != nil || r.GetNextRunOn() != "2025-02-10" {
		t.Fatalf("skip 1 = %v %v", r, err)
	}
	r, err = skip()
	if err != nil || r.GetNextRunOn() != "" { // 03-10 is after end
		t.Fatalf("skip 2 = %v %v", r, err)
	}
	_, err = skip()
	wantCode(t, err, connect.CodeFailedPrecondition)
	e.clk.Set(utc(2025, 5, 1, 8))
	a.refresh()
	if st := e.tick(e.scheduler()); st.Rules != 0 || len(a.expenses()) != 0 {
		t.Fatalf("skipped rule created expenses: %+v", st)
	}
}

func TestRecurringEndDate(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 3, 1, 8))
	a := e.actor()
	acc := a.account("Main", "EUR", "Food")
	rule := a.recurring("Course", piggybankv1.RecurFreq_RECUR_FREQ_WEEKLY, 1, "2025-02-01", "2025-02-15", line(acc.Env["Food"], 100))
	s := e.scheduler()
	if st := e.tick(s); st.Created != 3 {
		t.Fatalf("stats = %+v", st)
	}
	if got := a.getRule(rule.GetId()); got.GetNextRunOn() != "" || got.GetEndOn() != "2025-02-15" {
		t.Fatalf("rule = %v", got)
	}
	e.clk.Set(utc(2025, 6, 1, 8))
	a.refresh()
	if st := e.tick(s); st.Rules != 0 || len(a.expenses()) != 3 {
		t.Fatalf("after end: %+v", st)
	}
}

func TestRecurringFailingRuleDoesNotBlockOthers(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 2, 5, 8))
	a := e.actor()
	acc := a.account("Main", "EUR", "Bad", "Good")
	bad := a.monthly("Bad", "2025-02-01", line(acc.Env["Bad"], 100))
	good := a.monthly("Good", "2025-02-01", line(acc.Env["Good"], 200))
	if _, err := e.store.Pool().Exec(context.Background(), `UPDATE envelopes SET archived_at = now() WHERE id = $1`, acc.Env["Bad"]); err != nil {
		t.Fatal(err)
	}
	s := e.scheduler(scheduler.WithBatchSize(1)) // the bad rule alone fills a batch: the loop must go on and must end
	st := e.tick(s)
	if st.Failed != 1 || st.Created != 1 || st.Rules != 2 {
		t.Fatalf("stats = %+v", st)
	}
	b := a.getRule(bad.GetId())
	if b.GetLastError() == "" || b.GetNextRunOn() != "2025-02-01" {
		t.Fatalf("bad = %v", b)
	}
	t.Log("last_error:", b.GetLastError())
	if g := a.getRule(good.GetId()); g.GetLastError() != "" || g.GetNextRunOn() != "2025-03-01" {
		t.Fatalf("good = %v", g)
	}
	if exps := a.expenses(); len(exps) != 1 || exps[0].GetDescription() != "Good" {
		t.Fatalf("expenses = %v", exps)
	}
	// Next tick retries the bad rule and keeps the error.
	if st := e.tick(s); st.Failed != 1 || st.Created != 0 {
		t.Fatalf("retry = %+v", st)
	}
	// Fixing the rule (update with a live envelope) clears the error and the next tick works.
	acc2 := a.account("Other", "EUR", "Fine")
	must(e.Recurring.UpdateRecurringExpense(a.ctx(), &piggybankv1.UpdateRecurringExpenseRequest{
		RecurringExpenseId: bad.GetId(), Description: "Bad", Freq: piggybankv1.RecurFreq_RECUR_FREQ_MONTHLY, Interval: 1,
		StartOn: "2025-02-01", Lines: []*piggybankv1.ExpenseLine{line(acc2.Env["Fine"], 100)},
	}))
	if b := a.getRule(bad.GetId()); b.GetLastError() != "" {
		t.Fatalf("error not cleared: %v", b)
	}
	if st := e.tick(s); st.Created != 1 || st.Failed != 0 {
		t.Fatalf("after fix = %+v", st)
	}
}

func TestRecurringCatchUpCap(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2026, 6, 1, 8))
	a := e.actor()
	acc := a.account("Main", "EUR", "Food")
	rule := a.recurring("Daily", piggybankv1.RecurFreq_RECUR_FREQ_DAILY, 1, "2025-01-01", "", line(acc.Env["Food"], 1))
	s := e.scheduler()
	if st := e.tick(s); st.Created != 400 {
		t.Fatalf("stats = %+v", st)
	}
	if got := a.getRule(rule.GetId()); got.GetNextRunOn() != "2026-02-05" { // 2025-01-01 + 400 days
		t.Fatalf("next = %v", got.GetNextRunOn())
	}
	// The next tick goes on (here: 400 more, then the rest).
	if st := e.tick(s); st.Created != 117 { // 2026-02-05..2026-06-01
		t.Fatalf("second = %+v", st)
	}
}

func TestRecurringUserTimeZoneBoundary(t *testing.T) {
	e := newEnv(t)
	// 2025-12-10 20:00 UTC: 2025-12-11 09:00 in Auckland, 2025-12-10 12:00 in Los Angeles.
	e.clk.Set(utc(2025, 12, 10, 20))
	nz := e.actor(testdb.WithTimezone("Pacific/Auckland"))
	la := e.actor(testdb.WithTimezone("America/Los_Angeles"))
	nzAcc, laAcc := nz.account("Main", "EUR", "Food"), la.account("Main", "EUR", "Food")
	nz.monthly("NZ", "2025-12-11", line(nzAcc.Env["Food"], 100))
	la.monthly("LA", "2025-12-11", line(laAcc.Env["Food"], 100))
	s := e.scheduler()
	if st := e.tick(s); st.Created != 1 {
		t.Fatalf("stats = %+v", st)
	}
	if len(nz.expenses()) != 1 || len(la.expenses()) != 0 {
		t.Fatalf("nz = %d, la = %d", len(nz.expenses()), len(la.expenses()))
	}
	e.clk.Advance(12 * time.Hour) // 2025-12-11 08:00 UTC = 00:00 in Los Angeles
	if st := e.tick(s); st.Created != 1 {
		t.Fatalf("stats = %+v", st)
	}
	if len(la.expenses()) != 1 {
		t.Fatal("la expense missing")
	}
}

func TestRecurringCountsTowardLimitsAndLists(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 3, 20, 8))
	a := e.actor()
	acc := a.account("Main", "EUR", "Food")
	food := acc.Env["Food"]
	u := setLimit(t, e, a, food, piggybankv1.LimitPeriod_LIMIT_PERIOD_MONTH, 0, 10_000)
	rule := a.monthly("Netflix", "2025-03-10", line(food, 1500))
	e.tick(e.scheduler())
	usages := must(e.Limit.ListLimitUsage(a.ctx(), &piggybankv1.ListLimitUsageRequest{})).GetUsages()
	if len(usages) != 1 || usages[0].GetLimitId() != u.GetLimitId() || usages[0].GetSpent().GetAmountMinor() != 1500 {
		t.Fatalf("usages = %v", usages)
	}
	exps := a.expenses()
	if len(exps) != 1 || exps[0].GetRecurringExpenseId() != rule.GetId() || exps[0].GetOccurrenceOn() != "2025-03-10" {
		t.Fatalf("expenses = %v", exps)
	}
}

func TestRecurringDeleteKeepsExpenses(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 3, 20, 8))
	a := e.actor()
	acc := a.account("Main", "EUR", "Food")
	rule := a.monthly("Netflix", "2025-02-10", line(acc.Env["Food"], 1500))
	e.tick(e.scheduler())
	must(e.Recurring.DeleteRecurringExpense(a.ctx(), &piggybankv1.DeleteRecurringExpenseRequest{RecurringExpenseId: rule.GetId()}))
	exps := a.expenses()
	if len(exps) != 2 {
		t.Fatalf("expenses = %d", len(exps))
	}
	for _, x := range exps {
		if x.GetRecurringExpenseId() != "" {
			t.Fatalf("link not cleared: %v", x)
		}
	}
	a.wantBalance(acc.ID, "Food", -3000)
	_, err := e.Recurring.GetRecurringExpense(a.ctx(), &piggybankv1.GetRecurringExpenseRequest{RecurringExpenseId: rule.GetId()})
	wantCode(t, err, connect.CodeNotFound)
	_, err = e.Recurring.DeleteRecurringExpense(a.ctx(), &piggybankv1.DeleteRecurringExpenseRequest{RecurringExpenseId: rule.GetId()})
	wantCode(t, err, connect.CodeNotFound)
}

func TestRecurringOwnership(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 3, 20, 8))
	a, b := e.actor(), e.actor()
	accA, accB := a.account("A", "EUR", "Food"), b.account("B", "EUR", "Food")
	rule := a.monthly("Mine", "2025-04-10", line(accA.Env["Food"], 100))
	id := rule.GetId()
	ctx := b.ctx()
	_, err := e.Recurring.GetRecurringExpense(ctx, &piggybankv1.GetRecurringExpenseRequest{RecurringExpenseId: id})
	wantCode(t, err, connect.CodeNotFound)
	_, err = e.Recurring.UpdateRecurringExpense(ctx, &piggybankv1.UpdateRecurringExpenseRequest{
		RecurringExpenseId: id, Description: "x", Freq: piggybankv1.RecurFreq_RECUR_FREQ_DAILY, Interval: 1, StartOn: "2025-04-10",
		Lines: []*piggybankv1.ExpenseLine{line(accB.Env["Food"], 1)},
	})
	wantCode(t, err, connect.CodeNotFound)
	_, err = e.Recurring.SetPaused(ctx, &piggybankv1.SetPausedRequest{RecurringExpenseId: id, Paused: true})
	wantCode(t, err, connect.CodeNotFound)
	_, err = e.Recurring.SkipNext(ctx, &piggybankv1.SkipNextRequest{RecurringExpenseId: id})
	wantCode(t, err, connect.CodeNotFound)
	_, err = e.Recurring.DeleteRecurringExpense(ctx, &piggybankv1.DeleteRecurringExpenseRequest{RecurringExpenseId: id})
	wantCode(t, err, connect.CodeNotFound)
	if got := must(e.Recurring.ListRecurringExpenses(ctx, &piggybankv1.ListRecurringExpensesRequest{})).GetRecurringExpenses(); len(got) != 0 {
		t.Fatalf("B sees %v", got)
	}
	// B cannot use A's envelope in a rule.
	_, err = e.Recurring.CreateRecurringExpense(ctx, &piggybankv1.CreateRecurringExpenseRequest{
		Description: "x", Freq: piggybankv1.RecurFreq_RECUR_FREQ_DAILY, Interval: 1, StartOn: "2025-04-10",
		Lines: []*piggybankv1.ExpenseLine{line(accA.Env["Food"], 1)},
	})
	wantCode(t, err, connect.CodeNotFound)
	if r := a.getRule(id); r.GetPaused() {
		t.Fatal("A rule changed by B")
	}
}

func TestRecurringValidation(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 3, 20, 8))
	a := e.actor()
	acc := a.account("Main", "EUR", "Food", "Other")
	food := acc.Env["Food"]
	create := func(mod func(r *piggybankv1.CreateRecurringExpenseRequest)) error {
		r := &piggybankv1.CreateRecurringExpenseRequest{
			Description: "x", Freq: piggybankv1.RecurFreq_RECUR_FREQ_MONTHLY, Interval: 1, StartOn: "2025-04-10",
			Lines: []*piggybankv1.ExpenseLine{line(food, 100)},
		}
		mod(r)
		_, err := e.Recurring.CreateRecurringExpense(a.ctx(), r)
		return err
	}
	cases := map[string]func(r *piggybankv1.CreateRecurringExpenseRequest){
		"freq": func(r *piggybankv1.CreateRecurringExpenseRequest) {
			r.Freq = piggybankv1.RecurFreq_RECUR_FREQ_UNSPECIFIED
		},
		"interval":    func(r *piggybankv1.CreateRecurringExpenseRequest) { r.Interval = 0 },
		"interval#2":  func(r *piggybankv1.CreateRecurringExpenseRequest) { r.Interval = 366 },
		"start_on":    func(r *piggybankv1.CreateRecurringExpenseRequest) { r.StartOn = "2025-02-30" },
		"end_on":      func(r *piggybankv1.CreateRecurringExpenseRequest) { r.EndOn = "2025-04-09" },
		"description": func(r *piggybankv1.CreateRecurringExpenseRequest) { r.Description = " " },
		"lines":       func(r *piggybankv1.CreateRecurringExpenseRequest) { r.Lines = nil },
		"amount_minor": func(r *piggybankv1.CreateRecurringExpenseRequest) {
			r.Lines = []*piggybankv1.ExpenseLine{line(food, 0)}
		},
		"envelope_id": func(r *piggybankv1.CreateRecurringExpenseRequest) {
			r.Lines = []*piggybankv1.ExpenseLine{line(food, 1), line(food, 2)}
		},
	}
	for field, mod := range cases {
		wantInvalid(t, create(mod), strings.Split(field, "#")[0])
	}
	if err := create(func(r *piggybankv1.CreateRecurringExpenseRequest) { r.Interval = 365; r.EndOn = "2025-04-10" }); err != nil {
		t.Fatal(err)
	}
	// Archived envelope.
	if _, err := e.store.Pool().Exec(context.Background(), `UPDATE envelopes SET archived_at = now() WHERE id = $1`, acc.Env["Other"]); err != nil {
		t.Fatal(err)
	}
	wantInvalid(t, create(func(r *piggybankv1.CreateRecurringExpenseRequest) {
		r.Lines = []*piggybankv1.ExpenseLine{line(acc.Env["Other"], 1)}
	}), "archived")
}

func TestRecurringUpdateSchedule(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 3, 20, 8))
	a := e.actor()
	acc := a.account("Main", "EUR", "Food")
	food := acc.Env["Food"]
	rule := a.monthly("Old", "2025-01-05", line(food, 100))
	upd := func(freq piggybankv1.RecurFreq, start, end string, amount int64) *piggybankv1.RecurringExpense {
		return must(e.Recurring.UpdateRecurringExpense(a.ctx(), &piggybankv1.UpdateRecurringExpenseRequest{
			RecurringExpenseId: rule.GetId(), Description: "New", Freq: freq, Interval: 1, StartOn: start, EndOn: end,
			Lines: []*piggybankv1.ExpenseLine{line(food, amount)},
		})).GetRecurringExpense()
	}
	// Text/line change only: the position stays (catch-up of Jan..Mar still due).
	r := upd(piggybankv1.RecurFreq_RECUR_FREQ_MONTHLY, "2025-01-05", "", 250)
	if r.GetNextRunOn() != "2025-01-05" || r.GetDescription() != "New" || r.GetLines()[0].GetAmount().GetAmountMinor() != 250 {
		t.Fatalf("r = %v", r)
	}
	// Only the end moves: position stays.
	r = upd(piggybankv1.RecurFreq_RECUR_FREQ_MONTHLY, "2025-01-05", "2025-12-31", 250)
	if r.GetNextRunOn() != "2025-01-05" || r.GetEndOn() != "2025-12-31" {
		t.Fatalf("r = %v", r)
	}
	// A schedule field changes: no catch-up, first occurrence on or after today.
	r = upd(piggybankv1.RecurFreq_RECUR_FREQ_WEEKLY, "2025-01-05", "", 250) // Tuesdays; today is Saturday 03-20
	if r.GetNextRunOn() != "2025-03-23" {
		t.Fatalf("r = %v", r)
	}
	// Future start.
	r = upd(piggybankv1.RecurFreq_RECUR_FREQ_WEEKLY, "2025-05-01", "", 250)
	if r.GetNextRunOn() != "2025-05-01" {
		t.Fatalf("r = %v", r)
	}
	if st := e.tick(e.scheduler()); st.Rules != 0 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestRecurringListUpcoming(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 3, 20, 8))
	a := e.actor()
	acc := a.account("Main", "EUR", "Food")
	usd := a.account("Usd", "USD", "Fun")
	food := acc.Env["Food"]
	weekly := a.recurring("Weekly", piggybankv1.RecurFreq_RECUR_FREQ_WEEKLY, 1, "2025-03-22", "", line(food, 100), line(usd.Env["Fun"], 7))
	a.monthly("Monthly", "2025-03-25", line(food, 5000))
	paused := a.monthly("Paused", "2025-03-21", line(food, 1))
	must(e.Recurring.SetPaused(a.ctx(), &piggybankv1.SetPausedRequest{RecurringExpenseId: paused.GetId(), Paused: true}))
	a.recurring("Ended", piggybankv1.RecurFreq_RECUR_FREQ_DAILY, 1, "2025-03-01", "2025-03-19", line(food, 1))
	a.monthly("Later", "2025-06-01", line(food, 1))

	list := func(days int32) []*piggybankv1.UpcomingOccurrence {
		return must(e.Recurring.ListUpcoming(a.ctx(), &piggybankv1.ListUpcomingRequest{Days: days})).GetOccurrences()
	}
	got := list(14) // 03-20..04-03
	var seq []string
	for _, o := range got {
		seq = append(seq, o.GetOccursOn()+" "+o.GetDescription())
	}
	wantSeq := []string{"2025-03-22 Weekly", "2025-03-25 Monthly", "2025-03-29 Weekly"}
	if !sameStrings(seq, wantSeq) {
		t.Fatalf("seq = %v", seq)
	}
	first := got[0]
	if first.GetRecurringExpenseId() != weekly.GetId() || len(first.GetLines()) != 2 || len(first.GetSubtotals()) != 2 ||
		first.GetSubtotals()[0].GetCurrencyCode() != "EUR" || first.GetSubtotals()[1].GetAmountMinor() != 7 {
		t.Fatalf("first = %v", first)
	}
	// The window is inclusive on both ends: 03-20 + 2 = 03-22 includes the weekly start.
	if n := len(list(2)); n != 1 {
		t.Fatalf("2 days = %d", n)
	}
	if n := len(list(1)); n != 0 {
		t.Fatalf("1 day = %d", n)
	}
	// 90 days include the Later rule (06-01 is day 73).
	all := list(90)
	if all[len(all)-1].GetOccursOn() > "2025-06-18" {
		t.Fatalf("beyond window: %v", all[len(all)-1])
	}
	for i := 1; i < len(all); i++ {
		if all[i-1].GetOccursOn() > all[i].GetOccursOn() {
			t.Fatal("not ordered")
		}
	}
	for _, d := range []int32{0, 91, -1} {
		_, err := e.Recurring.ListUpcoming(a.ctx(), &piggybankv1.ListUpcomingRequest{Days: d})
		wantInvalid(t, err, "days")
	}
}

func TestSchedulerDeletesExpiredSessionsHourly(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(utc(2025, 3, 20, 8))
	u := e.user()
	mk := func(id string, expires time.Time) {
		if _, err := e.store.CreateSession(context.Background(), sqlc.CreateSessionParams{ID: []byte(id), UserID: u.ID, ExpiresAt: expires}); err != nil {
			t.Fatal(err)
		}
	}
	count := func() int {
		var n int
		if err := e.store.Pool().QueryRow(context.Background(), `SELECT count(*) FROM sessions WHERE id = ANY($1)`, [][]byte{[]byte("old"), []byte("old2"), []byte("live")}).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	mk("old", e.clk.Now().Add(-time.Minute))
	mk("live", e.clk.Now().Add(24*time.Hour))
	s := e.scheduler()
	s.Tick(context.Background()) // first tick cleans
	if n := count(); n != 1 {
		t.Fatalf("sessions = %d", n)
	}
	mk("old2", e.clk.Now().Add(-time.Second))
	e.clk.Advance(30 * time.Minute)
	s.Tick(context.Background()) // not yet an hour
	if n := count(); n != 2 {
		t.Fatalf("sessions after 30m = %d", n)
	}
	e.clk.Advance(31 * time.Minute)
	s.Tick(context.Background())
	if n := count(); n != 1 {
		t.Fatalf("sessions after 61m = %d", n)
	}
}
