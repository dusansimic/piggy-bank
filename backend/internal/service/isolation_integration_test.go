//go:build integration

package service_test

import (
	"context"
	"testing"

	"connectrpc.com/connect/v2"

	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
)

// User B must not read or use any ID of user A: every service answers NotFound.
func TestUserCannotUseForeignIDs(t *testing.T) {
	e := newEnv(t)
	e.clk.Set(fixedNow)
	a := e.actor()
	b := e.actor()

	acc := a.account("Main", "EUR", "Food", "Fun")
	food, fun := acc.Env["Food"], acc.Env["Fun"]
	dep := a.deposit(acc.ID, 1000, "2026-03-01", ratio(food, 1))
	exp := a.expense("2026-03-02", "lunch", line(food, 10))
	tr := must(e.Envelope.CreateTransfer(a.ctx(), &piggybankv1.CreateTransferRequest{FromEnvelopeId: food, ToEnvelopeId: fun, AmountMinor: 5})).GetTransfer()
	adj := must(e.Envelope.CreateAdjustment(a.ctx(), &piggybankv1.CreateAdjustmentRequest{EnvelopeId: food, AmountMinor: 1, Note: "n"})).GetAdjustment()
	preset := must(e.Preset.CreateSplitPreset(a.ctx(), &piggybankv1.CreateSplitPresetRequest{AccountId: acc.ID, Name: "p", Items: []*piggybankv1.AllocationItem{ratio(food, 1)}})).GetPreset()
	limit := setLimit(t, e, a, food, piggybankv1.LimitPeriod_LIMIT_PERIOD_MONTH, 0, 1000)

	bAcc := b.account("Mine", "EUR", "Own")
	own := bAcc.Env["Own"]
	ctx := b.ctx()

	calls := map[string]func() error{
		"GetAccount": func() error {
			_, err := e.Account.GetAccount(ctx, &piggybankv1.GetAccountRequest{AccountId: acc.ID})
			return err
		},
		"UpdateAccount": func() error {
			_, err := e.Account.UpdateAccount(ctx, &piggybankv1.UpdateAccountRequest{AccountId: acc.ID, Name: "x", Kind: piggybankv1.AccountKind_ACCOUNT_KIND_CASH})
			return err
		},
		"ArchiveAccount": func() error {
			_, err := e.Account.ArchiveAccount(ctx, &piggybankv1.ArchiveAccountRequest{AccountId: acc.ID})
			return err
		},
		"DeleteAccount": func() error {
			_, err := e.Account.DeleteAccount(ctx, &piggybankv1.DeleteAccountRequest{AccountId: acc.ID})
			return err
		},
		"ListActivity/account": func() error {
			_, err := e.Account.ListActivity(ctx, &piggybankv1.ListActivityRequest{AccountId: acc.ID})
			return err
		},
		"ListActivity/envelope": func() error {
			_, err := e.Account.ListActivity(ctx, &piggybankv1.ListActivityRequest{EnvelopeId: food})
			return err
		},
		"CreateEnvelope": func() error {
			_, err := e.Envelope.CreateEnvelope(ctx, &piggybankv1.CreateEnvelopeRequest{AccountId: acc.ID, Name: "x"})
			return err
		},
		"UpdateEnvelope": func() error {
			_, err := e.Envelope.UpdateEnvelope(ctx, &piggybankv1.UpdateEnvelopeRequest{EnvelopeId: food, Name: "x"})
			return err
		},
		"ReorderEnvelopes": func() error {
			_, err := e.Envelope.ReorderEnvelopes(ctx, &piggybankv1.ReorderEnvelopesRequest{AccountId: acc.ID, EnvelopeIds: []string{food, fun}})
			return err
		},
		"ArchiveEnvelope": func() error {
			_, err := e.Envelope.ArchiveEnvelope(ctx, &piggybankv1.ArchiveEnvelopeRequest{EnvelopeId: fun})
			return err
		},
		"DeleteEnvelope": func() error {
			_, err := e.Envelope.DeleteEnvelope(ctx, &piggybankv1.DeleteEnvelopeRequest{EnvelopeId: fun})
			return err
		},
		"CreateTransfer/from": func() error {
			_, err := e.Envelope.CreateTransfer(ctx, &piggybankv1.CreateTransferRequest{FromEnvelopeId: food, ToEnvelopeId: own, AmountMinor: 1})
			return err
		},
		"CreateTransfer/to": func() error {
			_, err := e.Envelope.CreateTransfer(ctx, &piggybankv1.CreateTransferRequest{FromEnvelopeId: own, ToEnvelopeId: food, AmountMinor: 1})
			return err
		},
		"DeleteTransfer": func() error {
			_, err := e.Envelope.DeleteTransfer(ctx, &piggybankv1.DeleteTransferRequest{TransferId: tr.GetId()})
			return err
		},
		"CreateAdjustment": func() error {
			_, err := e.Envelope.CreateAdjustment(ctx, &piggybankv1.CreateAdjustmentRequest{EnvelopeId: food, AmountMinor: 1, Note: "x"})
			return err
		},
		"DeleteAdjustment": func() error {
			_, err := e.Envelope.DeleteAdjustment(ctx, &piggybankv1.DeleteAdjustmentRequest{AdjustmentId: adj.GetId()})
			return err
		},
		"PreviewAllocation": func() error {
			_, err := e.Deposit.PreviewAllocation(ctx, &piggybankv1.PreviewAllocationRequest{AccountId: acc.ID, AmountMinor: 100, Items: []*piggybankv1.AllocationItem{ratio(food, 1)}})
			return err
		},
		"CreateDeposit/account": func() error {
			_, err := e.Deposit.CreateDeposit(ctx, &piggybankv1.CreateDepositRequest{AccountId: acc.ID, AmountMinor: 100, Items: []*piggybankv1.AllocationItem{ratio(food, 1)}})
			return err
		},
		"CreateDeposit/envelope": func() error {
			_, err := e.Deposit.CreateDeposit(ctx, &piggybankv1.CreateDepositRequest{AccountId: bAcc.ID, AmountMinor: 100, Items: []*piggybankv1.AllocationItem{ratio(food, 1)}})
			return err
		},
		"UpdateDeposit": func() error {
			_, err := e.Deposit.UpdateDeposit(ctx, &piggybankv1.UpdateDepositRequest{DepositId: dep.GetId(), AmountMinor: 100, Items: []*piggybankv1.AllocationItem{ratio(food, 1)}})
			return err
		},
		"DeleteDeposit": func() error {
			_, err := e.Deposit.DeleteDeposit(ctx, &piggybankv1.DeleteDepositRequest{DepositId: dep.GetId()})
			return err
		},
		"GetDeposit": func() error {
			_, err := e.Deposit.GetDeposit(ctx, &piggybankv1.GetDepositRequest{DepositId: dep.GetId()})
			return err
		},
		"ListDeposits": func() error {
			_, err := e.Deposit.ListDeposits(ctx, &piggybankv1.ListDepositsRequest{AccountId: acc.ID})
			return err
		},
		"ListSplitPresets": func() error {
			_, err := e.Preset.ListSplitPresets(ctx, &piggybankv1.ListSplitPresetsRequest{AccountId: acc.ID})
			return err
		},
		"CreateSplitPreset/account": func() error {
			_, err := e.Preset.CreateSplitPreset(ctx, &piggybankv1.CreateSplitPresetRequest{AccountId: acc.ID, Name: "x", Items: []*piggybankv1.AllocationItem{ratio(food, 1)}})
			return err
		},
		"CreateSplitPreset/envelope": func() error {
			_, err := e.Preset.CreateSplitPreset(ctx, &piggybankv1.CreateSplitPresetRequest{AccountId: bAcc.ID, Name: "x", Items: []*piggybankv1.AllocationItem{ratio(food, 1)}})
			return err
		},
		"UpdateSplitPreset": func() error {
			_, err := e.Preset.UpdateSplitPreset(ctx, &piggybankv1.UpdateSplitPresetRequest{PresetId: preset.GetId(), Name: "x", Items: []*piggybankv1.AllocationItem{ratio(food, 1)}})
			return err
		},
		"DeleteSplitPreset": func() error {
			_, err := e.Preset.DeleteSplitPreset(ctx, &piggybankv1.DeleteSplitPresetRequest{PresetId: preset.GetId()})
			return err
		},
		"CreateExpense": func() error {
			_, err := e.Expense.CreateExpense(ctx, &piggybankv1.CreateExpenseRequest{Description: "x", Lines: []*piggybankv1.ExpenseLine{line(own, 1), line(food, 1)}})
			return err
		},
		"UpdateExpense": func() error {
			_, err := e.Expense.UpdateExpense(ctx, &piggybankv1.UpdateExpenseRequest{ExpenseId: exp.GetId(), Description: "x", Lines: []*piggybankv1.ExpenseLine{line(own, 1)}})
			return err
		},
		"DeleteExpense": func() error {
			_, err := e.Expense.DeleteExpense(ctx, &piggybankv1.DeleteExpenseRequest{ExpenseId: exp.GetId()})
			return err
		},
		"GetExpense": func() error {
			_, err := e.Expense.GetExpense(ctx, &piggybankv1.GetExpenseRequest{ExpenseId: exp.GetId()})
			return err
		},
		"ListExpenses/account": func() error {
			_, err := e.Expense.ListExpenses(ctx, &piggybankv1.ListExpensesRequest{AccountId: acc.ID})
			return err
		},
		"ListExpenses/envelope": func() error {
			_, err := e.Expense.ListExpenses(ctx, &piggybankv1.ListExpensesRequest{EnvelopeId: food})
			return err
		},
		"CheckLimits/expense": func() error {
			_, err := e.Expense.CheckLimits(ctx, &piggybankv1.CheckLimitsRequest{ExpenseId: exp.GetId(), Lines: []*piggybankv1.ExpenseLine{line(own, 1)}})
			return err
		},
		"SetLimit": func() error {
			_, err := e.Limit.SetLimit(ctx, &piggybankv1.SetLimitRequest{EnvelopeId: food, Period: piggybankv1.LimitPeriod_LIMIT_PERIOD_WEEK, AmountMinor: 1})
			return err
		},
		"DeleteLimit": func() error {
			_, err := e.Limit.DeleteLimit(ctx, &piggybankv1.DeleteLimitRequest{LimitId: limit.GetLimitId()})
			return err
		},
		"ListLimitUsage": func() error {
			_, err := e.Limit.ListLimitUsage(ctx, &piggybankv1.ListLimitUsageRequest{AccountId: acc.ID})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) { wantCode(t, call(), connect.CodeNotFound) })
	}

	// B sees nothing of A in lists, and the failed calls changed nothing for A.
	if n := len(must(e.Account.ListAccounts(ctx, &piggybankv1.ListAccountsRequest{IncludeArchived: true})).GetAccounts()); n != 1 {
		t.Fatalf("B accounts = %d", n)
	}
	if n := len(must(e.Expense.ListExpenses(ctx, &piggybankv1.ListExpensesRequest{})).GetExpenses()); n != 0 {
		t.Fatalf("B expenses = %d", n)
	}
	if n := len(must(e.Limit.ListLimitUsage(ctx, &piggybankv1.ListLimitUsageRequest{})).GetUsages()); n != 0 {
		t.Fatalf("B limits = %d", n)
	}
	got, total := a.balances(acc.ID)
	if got["Food"] != 1000-10-5+1 || got["Fun"] != 5 || total != 1000-10+1 {
		t.Fatalf("A balances changed: %v total %d", got, total)
	}
	if _, err := e.Expense.GetExpense(a.ctx(), &piggybankv1.GetExpenseRequest{ExpenseId: exp.GetId()}); err != nil {
		t.Fatalf("A lost expense: %v", err)
	}
}

func TestServicesNeedSession(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, err := e.Account.ListAccounts(ctx, &piggybankv1.ListAccountsRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
	_, err = e.Expense.ListExpenses(ctx, &piggybankv1.ListExpensesRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
	_, err = e.Limit.ListLimitUsage(ctx, &piggybankv1.ListLimitUsageRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
}
