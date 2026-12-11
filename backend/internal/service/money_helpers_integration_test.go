//go:build integration

package service_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/testdb"
)

// actor is a logged-in user of an env.
type actor struct {
	t     *testing.T
	e     *env
	user  sqlc.User
	token string
}

// fixedNow is a Wednesday. Tests that depend on "today" set the clock to it before login.
var fixedNow = time.Date(2026, 3, 11, 10, 0, 0, 0, time.UTC)

func (e *env) actor(opts ...testdb.UserOption) *actor {
	e.t.Helper()
	u := e.user(opts...)
	return &actor{t: e.t, e: e, user: u, token: e.mustLogin(u).Token}
}

func (a *actor) ctx() context.Context {
	c, _ := as(a.token)
	return c
}

// must returns v or panics (the test fails with the stack of the call). It lets a call be
// passed directly: must(client.Method(ctx, req)).
func must[T any](v T, err error) T {
	if err != nil {
		panic(fmt.Sprintf("unexpected error: %v", err))
	}
	return v
}

func fixed(envID string, amount int64) *piggybankv1.AllocationItem {
	return &piggybankv1.AllocationItem{EnvelopeId: envID, Rule: &piggybankv1.AllocationItem_FixedMinor{FixedMinor: amount}}
}

func ratio(envID string, weight uint32) *piggybankv1.AllocationItem {
	return &piggybankv1.AllocationItem{EnvelopeId: envID, Rule: &piggybankv1.AllocationItem_RatioWeight{RatioWeight: weight}}
}

func line(envID string, amount int64) *piggybankv1.ExpenseLine {
	return &piggybankv1.ExpenseLine{EnvelopeId: envID, AmountMinor: amount}
}

// account is a created account with its envelope IDs by name.
type account struct {
	ID  string
	Env map[string]string
	Raw *piggybankv1.Account
}

func (a *actor) account(name, currency string, envelopes ...string) account {
	a.t.Helper()
	res := must(a.e.Account.CreateAccount(a.ctx(), &piggybankv1.CreateAccountRequest{
		Name: name, Kind: piggybankv1.AccountKind_ACCOUNT_KIND_CASH, CurrencyCode: currency, EnvelopeNames: envelopes,
	}))
	acc := account{ID: res.GetAccount().GetId(), Env: map[string]string{}, Raw: res.GetAccount()}
	for _, e := range res.GetAccount().GetEnvelopes() {
		acc.Env[e.GetName()] = e.GetId()
	}
	return acc
}

func (a *actor) deposit(accID string, amount int64, on string, items ...*piggybankv1.AllocationItem) *piggybankv1.Deposit {
	a.t.Helper()
	return must(a.e.Deposit.CreateDeposit(a.ctx(), &piggybankv1.CreateDepositRequest{
		AccountId: accID, AmountMinor: amount, OccurredOn: on, Items: items,
	})).GetDeposit()
}

func (a *actor) expense(on, desc string, lines ...*piggybankv1.ExpenseLine) *piggybankv1.Expense {
	a.t.Helper()
	return must(a.e.Expense.CreateExpense(a.ctx(), &piggybankv1.CreateExpenseRequest{
		OccurredOn: on, Description: desc, Lines: lines,
	})).GetExpense()
}

// balances returns envelope balances by name and the account balance.
func (a *actor) balances(accID string) (map[string]int64, int64) {
	a.t.Helper()
	acc := must(a.e.Account.GetAccount(a.ctx(), &piggybankv1.GetAccountRequest{AccountId: accID})).GetAccount()
	out := map[string]int64{}
	for _, e := range acc.GetEnvelopes() {
		out[e.GetName()] = e.GetBalance().GetAmountMinor()
	}
	return out, acc.GetBalance().GetAmountMinor()
}

func (a *actor) wantBalance(accID, envName string, want int64) {
	a.t.Helper()
	got, _ := a.balances(accID)
	if got[envName] != want {
		a.t.Fatalf("balance of %s = %d, want %d (all: %v)", envName, got[envName], want, got)
	}
}

// wantInvalid checks the code and that the message contains the field path.
func wantInvalid(t *testing.T, err error, fieldPart string) {
	t.Helper()
	wantCode(t, err, connect.CodeInvalidArgument)
	if !strings.Contains(err.Error(), fieldPart) {
		t.Fatalf("error %q does not mention %q", err, fieldPart)
	}
}

func sprintDate(year, month, day int) string { return fmt.Sprintf("%04d-%02d-%02d", year, month, day) }
