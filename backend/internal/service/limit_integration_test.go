//go:build integration

package service_test

import (
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"

	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/testdb"
)

func setLimit(t *testing.T, e *env, a *actor, envID string, p piggybankv1.LimitPeriod, days int32, amount int64) *piggybankv1.LimitUsage {
	t.Helper()
	return must(e.Limit.SetLimit(a.ctx(), &piggybankv1.SetLimitRequest{
		EnvelopeId: envID, Period: p, RollingDays: days, AmountMinor: amount,
	})).GetUsage()
}

// fixedNow is Wednesday 2026-03-11. Expenses: Sat 02-28 700, Sun 03-08 1000, Mon 03-09 2000, Wed 03-11 500.
func limitFixture(t *testing.T, weekStart int16) (*env, *actor, account) {
	t.Helper()
	e := newEnv(t)
	e.clk.Set(fixedNow)
	a := e.actor(testdb.WithWeekStart(weekStart))
	acc := a.account("Main", "EUR", "Food", "Fun")
	food := acc.Env["Food"]
	a.expense("2026-02-28", "feb", line(food, 700))
	a.expense("2026-03-08", "sun", line(food, 1000))
	a.expense("2026-03-09", "mon", line(food, 2000))
	a.expense("2026-03-11", "wed", line(food, 500), line(acc.Env["Fun"], 9999)) // Fun must not count for Food
	// Transfers and adjustments do not count as spending.
	a.deposit(acc.ID, 100_000, "2026-03-10", ratio(food, 1))
	must(e.Envelope.CreateAdjustment(a.ctx(), &piggybankv1.CreateAdjustmentRequest{EnvelopeId: food, AmountMinor: -5000, Note: "x", OccurredOn: "2026-03-10"}))
	return e, a, acc
}

func TestLimitUsageWeekMondayStart(t *testing.T) {
	e, a, acc := limitFixture(t, 1)
	u := setLimit(t, e, a, acc.Env["Food"], piggybankv1.LimitPeriod_LIMIT_PERIOD_WEEK, 0, 10_000)
	if u.GetSpent().GetAmountMinor() != 2500 || u.GetStartOn() != "2026-03-09" || u.GetEndOn() != "2026-03-15" || u.GetLimit().GetAmountMinor() != 10_000 || u.GetAccountId() != acc.ID || u.GetSpent().GetCurrencyCode() != "EUR" {
		t.Fatalf("usage = %v", u)
	}
}

func TestLimitUsageWeekSundayStart(t *testing.T) {
	e, a, acc := limitFixture(t, 0)
	u := setLimit(t, e, a, acc.Env["Food"], piggybankv1.LimitPeriod_LIMIT_PERIOD_WEEK, 0, 10_000)
	if u.GetSpent().GetAmountMinor() != 3500 || u.GetStartOn() != "2026-03-08" || u.GetEndOn() != "2026-03-14" {
		t.Fatalf("usage = %v", u)
	}
}

func TestLimitUsageMonthYearRolling(t *testing.T) {
	e, a, acc := limitFixture(t, 1)
	food := acc.Env["Food"]
	month := setLimit(t, e, a, food, piggybankv1.LimitPeriod_LIMIT_PERIOD_MONTH, 0, 3000)
	year := setLimit(t, e, a, food, piggybankv1.LimitPeriod_LIMIT_PERIOD_YEAR, 0, 99_999)
	roll := setLimit(t, e, a, food, piggybankv1.LimitPeriod_LIMIT_PERIOD_ROLLING_DAYS, 3, 5000)
	if month.GetSpent().GetAmountMinor() != 3500 || month.GetStartOn() != "2026-03-01" || month.GetEndOn() != "2026-03-31" {
		t.Fatalf("month = %v", month)
	}
	if year.GetSpent().GetAmountMinor() != 4200 || year.GetStartOn() != "2026-01-01" || year.GetEndOn() != "2026-12-31" {
		t.Fatalf("year = %v", year)
	}
	// Rolling 3 days: 03-09..03-11.
	if roll.GetSpent().GetAmountMinor() != 2500 || roll.GetRollingDays() != 3 || roll.GetStartOn() != "2026-03-09" || roll.GetEndOn() != "2026-03-11" {
		t.Fatalf("rolling = %v", roll)
	}

	all := must(e.Limit.ListLimitUsage(a.ctx(), &piggybankv1.ListLimitUsageRequest{})).GetUsages()
	if len(all) != 3 {
		t.Fatalf("usages = %v", all)
	}
	filtered := must(e.Limit.ListLimitUsage(a.ctx(), &piggybankv1.ListLimitUsageRequest{AccountId: acc.ID})).GetUsages()
	if len(filtered) != 3 {
		t.Fatalf("filtered = %v", filtered)
	}

	// SetLimit again replaces the amount (upsert), it does not add a second limit.
	again := setLimit(t, e, a, food, piggybankv1.LimitPeriod_LIMIT_PERIOD_MONTH, 0, 9000)
	if again.GetLimitId() != month.GetLimitId() || again.GetLimit().GetAmountMinor() != 9000 {
		t.Fatalf("upsert = %v", again)
	}
	if n := len(must(e.Limit.ListLimitUsage(a.ctx(), &piggybankv1.ListLimitUsageRequest{})).GetUsages()); n != 3 {
		t.Fatalf("usages after upsert = %d", n)
	}
	// Another rolling_days value is a separate limit.
	setLimit(t, e, a, food, piggybankv1.LimitPeriod_LIMIT_PERIOD_ROLLING_DAYS, 7, 5000)
	if n := len(must(e.Limit.ListLimitUsage(a.ctx(), &piggybankv1.ListLimitUsageRequest{})).GetUsages()); n != 4 {
		t.Fatalf("usages = %d", n)
	}

	if _, err := e.Limit.DeleteLimit(a.ctx(), &piggybankv1.DeleteLimitRequest{LimitId: month.GetLimitId()}); err != nil {
		t.Fatal(err)
	}
	_, err := e.Limit.DeleteLimit(a.ctx(), &piggybankv1.DeleteLimitRequest{LimitId: month.GetLimitId()})
	wantCode(t, err, connect.CodeNotFound)
}

func TestLimitUsesUserTimeZone(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(fixedNow.Add(13 * time.Hour)) // 23:00 UTC on 03-11 is 00:00 on 03-12 in Belgrade (UTC+1)
	a := e.actor(testdb.WithTimezone("Europe/Belgrade"))
	acc := a.account("Main", "EUR", "Food")
	u := setLimit(t, e, a, acc.Env["Food"], piggybankv1.LimitPeriod_LIMIT_PERIOD_ROLLING_DAYS, 1, 100)
	if u.GetStartOn() != "2026-03-12" || u.GetEndOn() != "2026-03-12" {
		t.Fatalf("usage = %v", u)
	}
}

func TestSetLimitValidation(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Main", "EUR", "Food")
	food := acc.Env["Food"]
	set := func(p piggybankv1.LimitPeriod, days int32, amount int64) error {
		_, err := e.Limit.SetLimit(a.ctx(), &piggybankv1.SetLimitRequest{EnvelopeId: food, Period: p, RollingDays: days, AmountMinor: amount})
		return err
	}
	wantInvalid(t, set(piggybankv1.LimitPeriod_LIMIT_PERIOD_UNSPECIFIED, 0, 100), "period")
	wantInvalid(t, set(piggybankv1.LimitPeriod_LIMIT_PERIOD_WEEK, 3, 100), "rolling_days")
	wantInvalid(t, set(piggybankv1.LimitPeriod_LIMIT_PERIOD_ROLLING_DAYS, 0, 100), "rolling_days")
	wantInvalid(t, set(piggybankv1.LimitPeriod_LIMIT_PERIOD_ROLLING_DAYS, 367, 100), "rolling_days")
	wantInvalid(t, set(piggybankv1.LimitPeriod_LIMIT_PERIOD_MONTH, 0, 0), "amount_minor")
	if err := set(piggybankv1.LimitPeriod_LIMIT_PERIOD_ROLLING_DAYS, 366, 100); err != nil {
		t.Fatal(err)
	}
}

func TestCheckLimits(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(fixedNow)
	a := e.actor()
	acc := a.account("Main", "EUR", "Food", "Fun")
	food, fun := acc.Env["Food"], acc.Env["Fun"]
	a.expense("2026-02-20", "feb", line(food, 700))
	a.expense("2026-03-03", "early", line(food, 3000))
	own := a.expense("2026-03-11", "own", line(food, 500))
	setLimit(t, e, a, food, piggybankv1.LimitPeriod_LIMIT_PERIOD_MONTH, 0, 4000)
	setLimit(t, e, a, food, piggybankv1.LimitPeriod_LIMIT_PERIOD_ROLLING_DAYS, 2, 1000)
	setLimit(t, e, a, fun, piggybankv1.LimitPeriod_LIMIT_PERIOD_WEEK, 0, 100)

	check := func(on, excl string, lines ...*piggybankv1.ExpenseLine) []*piggybankv1.LimitWarning {
		t.Helper()
		return must(e.Expense.CheckLimits(a.ctx(), &piggybankv1.CheckLimitsRequest{OccurredOn: on, ExpenseId: excl, Lines: lines})).GetWarnings()
	}

	// Month spent 3500. Draft 400 -> 3900: no month warning. Rolling-2 spent 500 + 400: no warning.
	if w := check("2026-03-11", "", line(food, 400)); len(w) != 0 {
		t.Fatalf("warnings = %v", w)
	}
	// Draft 600 -> month 4100 > 4000 warns. Rolling 500+600 = 1100 > 1000 warns too.
	w := check("2026-03-11", "", line(food, 600))
	if len(w) != 2 {
		t.Fatalf("warnings = %v", w)
	}
	var month, roll *piggybankv1.LimitWarning
	for _, x := range w {
		if x.GetPeriod() == piggybankv1.LimitPeriod_LIMIT_PERIOD_MONTH {
			month = x
		} else {
			roll = x
		}
	}
	if month == nil || roll == nil || month.GetLimitMinor() != 4000 || month.GetSpentAfterMinor() != 4100 || month.GetEnvelopeId() != food || month.GetCurrencyCode() != "EUR" ||
		roll.GetRollingDays() != 2 || roll.GetSpentAfterMinor() != 1100 || month.GetLimitId() == "" {
		t.Fatalf("month = %v, roll = %v", month, roll)
	}
	// Exactly at the limit is no warning (spent-after must be above it).
	if w := check("2026-03-11", "", line(food, 500)); len(w) != 0 { // 3500+500 = 4000 and 500+500 = 1000
		t.Fatalf("at limit: %v", w)
	}

	// Edit mode: the stored 500 of the expense is left out. Draft 900: 3000 + 900 = 3900.
	if w := check("2026-03-11", own.GetId(), line(food, 900)); len(w) != 0 {
		t.Fatalf("edit mode warnings = %v", w)
	}
	if w := check("2026-03-11", "", line(food, 900)); len(w) == 0 {
		t.Fatal("without expense_id the stored amount must count")
	}

	// The period is the one of the draft date: February has 700 spent, month limit 4000.
	monthOnly := func(w []*piggybankv1.LimitWarning) (out []*piggybankv1.LimitWarning) {
		for _, x := range w {
			if x.GetPeriod() == piggybankv1.LimitPeriod_LIMIT_PERIOD_MONTH {
				out = append(out, x)
			}
		}
		return out
	}
	if w := monthOnly(check("2026-02-25", "", line(food, 3000))); len(w) != 0 {
		t.Fatalf("february = %v", w)
	}
	if w := monthOnly(check("2026-02-25", "", line(food, 3400))); len(w) != 1 || w[0].GetSpentAfterMinor() != 4100 {
		t.Fatalf("february = %v", w)
	}

	// Duplicate draft lines of one envelope add up. Ignored lines: zero amount, unknown envelope.
	if w := monthOnly(check("2026-03-11", "", line(food, 300), line(food, 300), line(food, 0), line(uuid.NewString(), 5), line("bad", 5))); len(w) != 1 || w[0].GetSpentAfterMinor() != 4100 {
		t.Fatalf("summed warnings = %v", w)
	}
	// Fun has a week limit of 100.
	if w := check("2026-03-11", "", line(fun, 101)); len(w) != 1 || w[0].GetEnvelopeId() != fun {
		t.Fatalf("fun = %v", w)
	}
	// Submitting is never blocked by a limit.
	a.expense("2026-03-11", "over", line(fun, 5000))
}
