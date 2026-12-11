//go:build integration

package service_test

import (
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"

	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
)

func TestListCurrencies(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	res := must(e.Currency.ListCurrencies(a.ctx(), &piggybankv1.ListCurrenciesRequest{}))
	got := map[string]int32{}
	for _, c := range res.GetCurrencies() {
		got[c.GetCode()] = c.GetMinorUnits()
	}
	if got["EUR"] != 2 || got["RSD"] != 2 || got["JPY"] != 0 {
		t.Fatalf("currencies = %v", got)
	}
	// Needs a session.
	_, err := e.Currency.ListCurrencies(t.Context(), &piggybankv1.ListCurrenciesRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
}

func TestCreateAccountWithOpeningBalance(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	ctx := a.ctx()
	res := must(e.Account.CreateAccount(ctx, &piggybankv1.CreateAccountRequest{
		Name: "Main", Kind: piggybankv1.AccountKind_ACCOUNT_KIND_DEBIT, CurrencyCode: "EUR",
		EnvelopeNames:       []string{"Rent", "Food", "Fun"},
		OpeningBalanceMinor: 100_000,
		OpeningItems: []*piggybankv1.OpeningAllocationItem{
			{EnvelopeIndex: 0, Rule: &piggybankv1.OpeningAllocationItem_FixedMinor{FixedMinor: 40_000}},
			{EnvelopeIndex: 1, Rule: &piggybankv1.OpeningAllocationItem_RatioWeight{RatioWeight: 2}},
			{EnvelopeIndex: 2, Rule: &piggybankv1.OpeningAllocationItem_RatioWeight{RatioWeight: 1}},
		},
		OpeningOn: "2026-01-01",
	}))
	acc := res.GetAccount()
	got := map[string]int64{}
	for _, en := range acc.GetEnvelopes() {
		got[en.GetName()] = en.GetBalance().GetAmountMinor()
	}
	if got["Rent"] != 40_000 || got["Food"] != 40_000 || got["Fun"] != 20_000 || acc.GetBalance().GetAmountMinor() != 100_000 || acc.GetKind() != piggybankv1.AccountKind_ACCOUNT_KIND_DEBIT {
		t.Fatalf("account = %v", acc)
	}
	// The opening balance is a normal deposit.
	deps := must(e.Deposit.ListDeposits(ctx, &piggybankv1.ListDepositsRequest{AccountId: acc.GetId()}))
	if len(deps.GetDeposits()) != 1 || deps.GetDeposits()[0].GetOccurredOn() != "2026-01-01" || len(deps.GetDeposits()[0].GetLines()) != 3 {
		t.Fatalf("deposits = %v", deps.GetDeposits())
	}
	// One envelope and no items: it gets everything.
	one := must(e.Account.CreateAccount(ctx, &piggybankv1.CreateAccountRequest{
		Name: "Cash", Kind: piggybankv1.AccountKind_ACCOUNT_KIND_CASH, CurrencyCode: "JPY", EnvelopeNames: []string{"Wallet"}, OpeningBalanceMinor: 5000,
	})).GetAccount()
	if one.GetBalance().GetAmountMinor() != 5000 || one.GetEnvelopes()[0].GetBalance().GetCurrencyCode() != "JPY" {
		t.Fatalf("one = %v", one)
	}
}

func TestCreateAccountValidationAndRollback(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	ctx := a.ctx()
	kind := piggybankv1.AccountKind_ACCOUNT_KIND_CASH
	create := func(req *piggybankv1.CreateAccountRequest) error {
		if req.Name == "" {
			req.Name = "Acc"
		}
		req.Kind, req.CurrencyCode = kind, req.GetCurrencyCode()
		if req.CurrencyCode == "" {
			req.CurrencyCode = "EUR"
		}
		_, err := e.Account.CreateAccount(ctx, req)
		return err
	}
	ratioItem := func(i int32) *piggybankv1.OpeningAllocationItem {
		return &piggybankv1.OpeningAllocationItem{EnvelopeIndex: i, Rule: &piggybankv1.OpeningAllocationItem_RatioWeight{RatioWeight: 1}}
	}
	wantInvalid(t, create(&piggybankv1.CreateAccountRequest{Name: " "}), "name")
	wantInvalid(t, create(&piggybankv1.CreateAccountRequest{CurrencyCode: "ZZZ"}), "currency_code")
	wantInvalid(t, create(&piggybankv1.CreateAccountRequest{EnvelopeNames: []string{"A", "A"}}), "envelope_names[1]")
	wantInvalid(t, create(&piggybankv1.CreateAccountRequest{OpeningBalanceMinor: 100}), "opening_balance_minor")
	wantInvalid(t, create(&piggybankv1.CreateAccountRequest{EnvelopeNames: []string{"A", "B"}, OpeningBalanceMinor: 100}), "opening_items")
	wantInvalid(t, create(&piggybankv1.CreateAccountRequest{EnvelopeNames: []string{"A"}, OpeningBalanceMinor: 100, OpeningItems: []*piggybankv1.OpeningAllocationItem{ratioItem(3)}}), "opening_items[0].envelope_index")
	wantInvalid(t, create(&piggybankv1.CreateAccountRequest{EnvelopeNames: []string{"A", "B"}, OpeningBalanceMinor: 100, OpeningItems: []*piggybankv1.OpeningAllocationItem{
		{EnvelopeIndex: 0, Rule: &piggybankv1.OpeningAllocationItem_FixedMinor{FixedMinor: 500}}, ratioItem(1),
	}}), "fixed amounts exceed total")
	req := &piggybankv1.CreateAccountRequest{Name: "Unique", EnvelopeNames: []string{"A"}}
	if err := create(req); err != nil {
		t.Fatal(err)
	}
	wantInvalid(t, create(&piggybankv1.CreateAccountRequest{Name: "Unique"}), "name")
	_, err := e.Account.CreateAccount(ctx, &piggybankv1.CreateAccountRequest{Name: "k", CurrencyCode: "EUR"})
	wantInvalid(t, err, "kind")

	// The failed opening deposit rolled back the account too: only "Unique" exists.
	list := must(e.Account.ListAccounts(ctx, &piggybankv1.ListAccountsRequest{}))
	if len(list.GetAccounts()) != 1 || list.GetAccounts()[0].GetName() != "Unique" {
		t.Fatalf("accounts = %v", list.GetAccounts())
	}
}

func TestAccountCurrencyChangeBlockedAfterEntries(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	ctx := a.ctx()
	acc := a.account("Main", "EUR", "Food")
	update := func(cur string) error {
		_, err := e.Account.UpdateAccount(ctx, &piggybankv1.UpdateAccountRequest{
			AccountId: acc.ID, Name: "Main", Kind: piggybankv1.AccountKind_ACCOUNT_KIND_CASH, CurrencyCode: cur,
		})
		return err
	}
	if err := update("USD"); err != nil {
		t.Fatalf("change without entries: %v", err)
	}
	got := must(e.Account.GetAccount(ctx, &piggybankv1.GetAccountRequest{AccountId: acc.ID})).GetAccount()
	if got.GetCurrencyCode() != "USD" || got.GetEnvelopes()[0].GetBalance().GetCurrencyCode() != "USD" {
		t.Fatalf("account = %v", got)
	}
	wantInvalid(t, update("ZZZ"), "currency_code")
	a.deposit(acc.ID, 100, "", ratio(acc.Env["Food"], 1))
	wantCode(t, update("RSD"), connect.CodeFailedPrecondition)
	if err := update("USD"); err != nil { // same currency is fine
		t.Fatal(err)
	}
	if err := update(""); err != nil { // empty keeps it
		t.Fatal(err)
	}
	// Rename and sort order work with entries.
	res := must(e.Account.UpdateAccount(ctx, &piggybankv1.UpdateAccountRequest{
		AccountId: acc.ID, Name: "Renamed", Kind: piggybankv1.AccountKind_ACCOUNT_KIND_SAVINGS, SortOrder: 7,
	}))
	if res.GetAccount().GetName() != "Renamed" || res.GetAccount().GetSortOrder() != 7 || res.GetAccount().GetKind() != piggybankv1.AccountKind_ACCOUNT_KIND_SAVINGS {
		t.Fatalf("updated = %v", res.GetAccount())
	}
}

func TestAccountArchiveAndDelete(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	ctx := a.ctx()
	used := a.account("Used", "EUR", "Food", "Fun")
	empty := a.account("Empty", "EUR", "Food")
	a.deposit(used.ID, 100, "", ratio(used.Env["Food"], 1))

	// Delete: only without entries.
	_, err := e.Account.DeleteAccount(ctx, &piggybankv1.DeleteAccountRequest{AccountId: used.ID})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if _, err := e.Account.DeleteAccount(ctx, &piggybankv1.DeleteAccountRequest{AccountId: empty.ID}); err != nil {
		t.Fatal(err)
	}
	_, err = e.Account.GetAccount(ctx, &piggybankv1.GetAccountRequest{AccountId: empty.ID})
	wantCode(t, err, connect.CodeNotFound)

	// Archive: an envelope with a balance blocks it.
	_, err = e.Account.ArchiveAccount(ctx, &piggybankv1.ArchiveAccountRequest{AccountId: used.ID})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if want := "Food"; !contains(err.Error(), want) || !contains(err.Error(), "1.00") {
		t.Fatalf("reason = %v", err)
	}
	// An active recurring rule blocks it too (balance is 0 on Fun).
	a.expense("2026-03-01", "all", line(used.Env["Food"], 100))
	e.insertRecurring(a.user.ID, used.Env["Fun"], "2026-04-01")
	_, err = e.Account.ArchiveAccount(ctx, &piggybankv1.ArchiveAccountRequest{AccountId: used.ID})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if !contains(err.Error(), "recurring") {
		t.Fatalf("reason = %v", err)
	}
	if _, err := e.store.Pool().Exec(ctx, "DELETE FROM recurring_expenses"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Account.ArchiveAccount(ctx, &piggybankv1.ArchiveAccountRequest{AccountId: used.ID}); err != nil {
		t.Fatal(err)
	}

	// Hidden from the default list, shown with include_archived; envelopes are archived too.
	if n := len(must(e.Account.ListAccounts(ctx, &piggybankv1.ListAccountsRequest{})).GetAccounts()); n != 0 {
		t.Fatalf("accounts = %d", n)
	}
	all := must(e.Account.ListAccounts(ctx, &piggybankv1.ListAccountsRequest{IncludeArchived: true})).GetAccounts()
	if len(all) != 1 || !all[0].GetArchived() || len(all[0].GetEnvelopes()) != 2 || !all[0].GetEnvelopes()[0].GetArchived() {
		t.Fatalf("archived accounts = %v", all)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func TestEnvelopeLifecycle(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	ctx := a.ctx()
	acc := a.account("Main", "EUR", "Food", "Fun")

	created := must(e.Envelope.CreateEnvelope(ctx, &piggybankv1.CreateEnvelopeRequest{AccountId: acc.ID, Name: "Savings", Color: "emerald"})).GetEnvelope()
	if created.GetSortOrder() != 3 || created.GetColor() != "emerald" || created.GetBalance().GetCurrencyCode() != "EUR" {
		t.Fatalf("created = %v", created)
	}
	def := must(e.Envelope.CreateEnvelope(ctx, &piggybankv1.CreateEnvelopeRequest{AccountId: acc.ID, Name: "Other"})).GetEnvelope()
	if def.GetColor() != "slate" {
		t.Fatalf("default color = %q", def.GetColor())
	}
	_, err := e.Envelope.CreateEnvelope(ctx, &piggybankv1.CreateEnvelopeRequest{AccountId: acc.ID, Name: "Food"})
	wantInvalid(t, err, "name")
	_, err = e.Envelope.CreateEnvelope(ctx, &piggybankv1.CreateEnvelopeRequest{AccountId: acc.ID, Name: "x", Color: "Not A Color"})
	wantInvalid(t, err, "color")

	upd := must(e.Envelope.UpdateEnvelope(ctx, &piggybankv1.UpdateEnvelopeRequest{EnvelopeId: created.GetId(), Name: "Safe", Color: "rose"})).GetEnvelope()
	if upd.GetName() != "Safe" || upd.GetColor() != "rose" {
		t.Fatalf("updated = %v", upd)
	}
	_, err = e.Envelope.UpdateEnvelope(ctx, &piggybankv1.UpdateEnvelopeRequest{EnvelopeId: created.GetId(), Name: "Food"})
	wantInvalid(t, err, "name")

	// Reorder: reverse. All active envelopes must be listed.
	ids := []string{def.GetId(), created.GetId(), acc.Env["Fun"], acc.Env["Food"]}
	if _, err := e.Envelope.ReorderEnvelopes(ctx, &piggybankv1.ReorderEnvelopesRequest{AccountId: acc.ID, EnvelopeIds: ids}); err != nil {
		t.Fatal(err)
	}
	got := must(e.Account.GetAccount(ctx, &piggybankv1.GetAccountRequest{AccountId: acc.ID})).GetAccount()
	var order []string
	for _, en := range got.GetEnvelopes() {
		order = append(order, en.GetId())
	}
	if !slices.Equal(order, ids) {
		t.Fatalf("order = %v, want %v", order, ids)
	}
	_, err = e.Envelope.ReorderEnvelopes(ctx, &piggybankv1.ReorderEnvelopesRequest{AccountId: acc.ID, EnvelopeIds: ids[:2]})
	wantInvalid(t, err, "envelope_ids")
	_, err = e.Envelope.ReorderEnvelopes(ctx, &piggybankv1.ReorderEnvelopesRequest{AccountId: acc.ID, EnvelopeIds: []string{ids[0], ids[0], ids[1], ids[2], ids[3]}})
	wantInvalid(t, err, "envelope_ids[1]")

	// Delete: only without entries.
	a.deposit(acc.ID, 100, "", ratio(acc.Env["Food"], 1))
	_, err = e.Envelope.DeleteEnvelope(ctx, &piggybankv1.DeleteEnvelopeRequest{EnvelopeId: acc.Env["Food"]})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if _, err := e.Envelope.DeleteEnvelope(ctx, &piggybankv1.DeleteEnvelopeRequest{EnvelopeId: def.GetId()}); err != nil {
		t.Fatal(err)
	}
	_, err = e.Envelope.DeleteEnvelope(ctx, &piggybankv1.DeleteEnvelopeRequest{EnvelopeId: def.GetId()})
	wantCode(t, err, connect.CodeNotFound)
}

func TestEnvelopeArchiveRules(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	ctx := a.ctx()
	acc := a.account("Main", "EUR", "Food", "Fun")
	a.deposit(acc.ID, 1000, "", ratio(acc.Env["Food"], 1))
	preset := must(e.Preset.CreateSplitPreset(ctx, &piggybankv1.CreateSplitPresetRequest{
		AccountId: acc.ID, Name: "Split", Items: []*piggybankv1.AllocationItem{ratio(acc.Env["Food"], 1), ratio(acc.Env["Fun"], 1)},
	})).GetPreset()

	archive := func(id string) error {
		_, err := e.Envelope.ArchiveEnvelope(ctx, &piggybankv1.ArchiveEnvelopeRequest{EnvelopeId: id})
		return err
	}
	// Balance != 0.
	err := archive(acc.Env["Food"])
	wantCode(t, err, connect.CodeFailedPrecondition)
	if !contains(err.Error(), "balance") {
		t.Fatalf("reason = %v", err)
	}
	// Move the money away with a transfer, then archive.
	must(e.Envelope.CreateTransfer(ctx, &piggybankv1.CreateTransferRequest{FromEnvelopeId: acc.Env["Food"], ToEnvelopeId: acc.Env["Fun"], AmountMinor: 1000}))
	// Active recurring rule.
	ruleID := e.insertRecurring(a.user.ID, acc.Env["Food"], "2026-04-01")
	err = archive(acc.Env["Food"])
	wantCode(t, err, connect.CodeFailedPrecondition)
	if !contains(err.Error(), "recurring") {
		t.Fatalf("reason = %v", err)
	}
	// A finished rule (next_run_on NULL) does not block.
	if _, err := e.store.Pool().Exec(ctx, "UPDATE recurring_expenses SET next_run_on = NULL WHERE id = $1", ruleID); err != nil {
		t.Fatal(err)
	}
	if err := archive(acc.Env["Food"]); err != nil {
		t.Fatal(err)
	}
	if err := archive(acc.Env["Food"]); err != nil { // idempotent
		t.Fatal(err)
	}
	// It is removed from the presets.
	list := must(e.Preset.ListSplitPresets(ctx, &piggybankv1.ListSplitPresetsRequest{AccountId: acc.ID})).GetPresets()
	if len(list) != 1 || list[0].GetId() != preset.GetId() || len(list[0].GetItems()) != 1 || list[0].GetItems()[0].GetEnvelopeId() != acc.Env["Fun"] {
		t.Fatalf("presets = %v", list)
	}
	// Archived envelopes refuse new money and expenses.
	_, err = e.Expense.CreateExpense(ctx, &piggybankv1.CreateExpenseRequest{Description: "x", Lines: []*piggybankv1.ExpenseLine{line(acc.Env["Food"], 1)}})
	wantInvalid(t, err, "archived")
	_, err = e.Envelope.CreateAdjustment(ctx, &piggybankv1.CreateAdjustmentRequest{EnvelopeId: acc.Env["Food"], AmountMinor: 1, Note: "x"})
	wantInvalid(t, err, "archived")
}

func TestTransfers(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	ctx := a.ctx()
	eur := a.account("Euro", "EUR", "Food", "Fun")
	rsd := a.account("Dinar", "RSD", "Rent")
	a.deposit(eur.ID, 1000, "", ratio(eur.Env["Food"], 1))

	tr := must(e.Envelope.CreateTransfer(ctx, &piggybankv1.CreateTransferRequest{
		FromEnvelopeId: eur.Env["Food"], ToEnvelopeId: eur.Env["Fun"], AmountMinor: 300, OccurredOn: "2026-03-02", Note: "n",
	})).GetTransfer()
	if tr.GetAccountId() != eur.ID || tr.GetAmount().GetAmountMinor() != 300 || tr.GetAmount().GetCurrencyCode() != "EUR" || tr.GetOccurredOn() != "2026-03-02" {
		t.Fatalf("transfer = %v", tr)
	}
	bal, total := a.balances(eur.ID)
	if bal["Food"] != 700 || bal["Fun"] != 300 || total != 1000 { // a transfer does not change the account balance
		t.Fatalf("balances = %v total %d", bal, total)
	}
	// Transfers do not count as spending.
	act := must(e.Account.ListActivity(ctx, &piggybankv1.ListActivityRequest{EnvelopeId: eur.Env["Fun"]}))
	if len(act.GetEntries()) != 1 || act.GetEntries()[0].GetKind() != piggybankv1.EntryKind_ENTRY_KIND_TRANSFER || act.GetEntries()[0].GetTransferId() != tr.GetId() || act.GetEntries()[0].GetNote() != "n" {
		t.Fatalf("activity = %v", act.GetEntries())
	}

	// Across accounts: rejected, nothing written.
	_, err := e.Envelope.CreateTransfer(ctx, &piggybankv1.CreateTransferRequest{FromEnvelopeId: eur.Env["Food"], ToEnvelopeId: rsd.Env["Rent"], AmountMinor: 100})
	wantInvalid(t, err, "to_envelope_id")
	a.wantBalance(eur.ID, "Food", 700)
	a.wantBalance(rsd.ID, "Rent", 0)
	// Same envelope, bad amounts.
	_, err = e.Envelope.CreateTransfer(ctx, &piggybankv1.CreateTransferRequest{FromEnvelopeId: eur.Env["Food"], ToEnvelopeId: eur.Env["Food"], AmountMinor: 100})
	wantInvalid(t, err, "to_envelope_id")
	_, err = e.Envelope.CreateTransfer(ctx, &piggybankv1.CreateTransferRequest{FromEnvelopeId: eur.Env["Food"], ToEnvelopeId: eur.Env["Fun"], AmountMinor: 0})
	wantInvalid(t, err, "amount_minor")
	// Overdraft is allowed (rule 7.3: balances can go negative).
	must(e.Envelope.CreateTransfer(ctx, &piggybankv1.CreateTransferRequest{FromEnvelopeId: eur.Env["Fun"], ToEnvelopeId: eur.Env["Food"], AmountMinor: 5000}))
	a.wantBalance(eur.ID, "Fun", 300-5000)

	if _, err := e.Envelope.DeleteTransfer(ctx, &piggybankv1.DeleteTransferRequest{TransferId: tr.GetId()}); err != nil {
		t.Fatal(err)
	}
	a.wantBalance(eur.ID, "Food", 1000+5000)
	_, err = e.Envelope.DeleteTransfer(ctx, &piggybankv1.DeleteTransferRequest{TransferId: tr.GetId()})
	wantCode(t, err, connect.CodeNotFound)
}

func TestAdjustments(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	ctx := a.ctx()
	acc := a.account("Cash", "EUR", "Wallet")

	adj := must(e.Envelope.CreateAdjustment(ctx, &piggybankv1.CreateAdjustmentRequest{EnvelopeId: acc.Env["Wallet"], AmountMinor: 1500, Note: "found money", OccurredOn: "2026-03-01"})).GetAdjustment()
	if adj.GetAmount().GetAmountMinor() != 1500 || adj.GetNote() != "found money" || adj.GetAccountId() != acc.ID {
		t.Fatalf("adjustment = %v", adj)
	}
	a.wantBalance(acc.ID, "Wallet", 1500)
	must(e.Envelope.CreateAdjustment(ctx, &piggybankv1.CreateAdjustmentRequest{EnvelopeId: acc.Env["Wallet"], AmountMinor: -2000, Note: "lost"}))
	a.wantBalance(acc.ID, "Wallet", -500)

	_, err := e.Envelope.CreateAdjustment(ctx, &piggybankv1.CreateAdjustmentRequest{EnvelopeId: acc.Env["Wallet"], AmountMinor: 5})
	wantInvalid(t, err, "note")
	_, err = e.Envelope.CreateAdjustment(ctx, &piggybankv1.CreateAdjustmentRequest{EnvelopeId: acc.Env["Wallet"], AmountMinor: 0, Note: "x"})
	wantInvalid(t, err, "amount_minor")
	_, err = e.Envelope.CreateAdjustment(ctx, &piggybankv1.CreateAdjustmentRequest{EnvelopeId: acc.Env["Wallet"], AmountMinor: -1_000_000_000_001, Note: "x"})
	wantInvalid(t, err, "amount_minor")

	if _, err := e.Envelope.DeleteAdjustment(ctx, &piggybankv1.DeleteAdjustmentRequest{AdjustmentId: adj.GetId()}); err != nil {
		t.Fatal(err)
	}
	a.wantBalance(acc.ID, "Wallet", -2000)
	_, err = e.Envelope.DeleteAdjustment(ctx, &piggybankv1.DeleteAdjustmentRequest{AdjustmentId: adj.GetId()})
	wantCode(t, err, connect.CodeNotFound)
}

func TestListAccountsBalances(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	one := a.account("One", "EUR", "A", "B")
	two := a.account("Two", "RSD", "C")
	a.deposit(one.ID, 300, "", ratio(one.Env["A"], 2), ratio(one.Env["B"], 1))
	a.deposit(two.ID, 70, "", ratio(two.Env["C"], 1))
	list := must(e.Account.ListAccounts(a.ctx(), &piggybankv1.ListAccountsRequest{})).GetAccounts()
	if len(list) != 2 || list[0].GetName() != "One" || list[0].GetBalance().GetAmountMinor() != 300 || list[1].GetBalance().GetAmountMinor() != 70 || list[1].GetBalance().GetCurrencyCode() != "RSD" {
		t.Fatalf("accounts = %v", list)
	}
	if len(list[0].GetEnvelopes()) != 2 || list[0].GetEnvelopes()[0].GetBalance().GetAmountMinor() != 200 {
		t.Fatalf("envelopes = %v", list[0].GetEnvelopes())
	}
}
