//go:build integration

package service_test

import (
	"slices"
	"testing"

	"connectrpc.com/connect/v2"

	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
)

func amounts(lines []*piggybankv1.AllocationResultLine) []int64 {
	out := make([]int64, len(lines))
	for i, l := range lines {
		out[i] = l.GetAmountMinor()
	}
	return out
}

// Plan example A: RSD 100 000.00, Rent fixed 40 000, Food 50 %, Fun 30 %, Savings 20 %.
func TestDepositExampleA(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Main", "RSD", "Rent", "Food", "Fun", "Savings")
	items := []*piggybankv1.AllocationItem{
		fixed(acc.Env["Rent"], 4_000_000), ratio(acc.Env["Food"], 5000), ratio(acc.Env["Fun"], 3000), ratio(acc.Env["Savings"], 2000),
	}

	prev := must(e.Deposit.PreviewAllocation(a.ctx(), &piggybankv1.PreviewAllocationRequest{
		AccountId: acc.ID, AmountMinor: 10_000_000, Items: items,
	}))
	want := []int64{4_000_000, 3_000_000, 1_800_000, 1_200_000}
	if got := amounts(prev.GetLines()); !slices.Equal(got, want) {
		t.Fatalf("preview = %v, want %v", got, want)
	}
	if prev.GetFixedTotalMinor() != 4_000_000 || prev.GetRemainderMinor() != 6_000_000 || prev.GetUnallocatedMinor() != 0 || prev.GetCurrencyCode() != "RSD" {
		t.Fatalf("preview totals: %v", prev)
	}
	// Preview writes nothing.
	if _, total := a.balances(acc.ID); total != 0 {
		t.Fatalf("balance after preview = %d", total)
	}

	dep := a.deposit(acc.ID, 10_000_000, "2026-03-01", items...)
	if got := amounts(dep.GetLines()); !slices.Equal(got, want) {
		t.Fatalf("saved lines = %v, want preview %v", got, want)
	}
	for i, l := range dep.GetLines() {
		if l.GetEnvelopeId() != prev.GetLines()[i].GetEnvelopeId() {
			t.Fatalf("line %d envelope differs from preview", i)
		}
	}
	bal, total := a.balances(acc.ID)
	if bal["Rent"] != 4_000_000 || bal["Food"] != 3_000_000 || bal["Fun"] != 1_800_000 || bal["Savings"] != 1_200_000 || total != 10_000_000 {
		t.Fatalf("balances = %v total %d", bal, total)
	}
	if dep.GetAmount().GetCurrencyCode() != "RSD" || dep.GetOccurredOn() != "2026-03-01" || len(dep.GetItems()) != 4 {
		t.Fatalf("deposit = %v", dep)
	}

	// The rule is stored as entered; GetDeposit gives the same deposit.
	got := must(e.Deposit.GetDeposit(a.ctx(), &piggybankv1.GetDepositRequest{DepositId: dep.GetId()})).GetDeposit()
	if got.GetItems()[0].GetFixedMinor() != 4_000_000 || got.GetItems()[1].GetRatioWeight() != 5000 || !slices.Equal(amounts(got.GetLines()), want) {
		t.Fatalf("GetDeposit = %v", got)
	}

	// Activity shows 4 deposit entries.
	act := must(e.Account.ListActivity(a.ctx(), &piggybankv1.ListActivityRequest{AccountId: acc.ID}))
	if len(act.GetEntries()) != 4 || act.GetEntries()[0].GetKind() != piggybankv1.EntryKind_ENTRY_KIND_DEPOSIT || act.GetEntries()[0].GetDepositId() != dep.GetId() {
		t.Fatalf("activity = %v", act.GetEntries())
	}

	// Update replaces the lines: a plain 1:1 split of 2 000.00.
	upd := must(e.Deposit.UpdateDeposit(a.ctx(), &piggybankv1.UpdateDepositRequest{
		DepositId: dep.GetId(), OccurredOn: "2026-03-02", AmountMinor: 200_000, Note: "fixed",
		Items: []*piggybankv1.AllocationItem{ratio(acc.Env["Food"], 1), ratio(acc.Env["Fun"], 1)},
	})).GetDeposit()
	if !slices.Equal(amounts(upd.GetLines()), []int64{100_000, 100_000}) || upd.GetNote() != "fixed" {
		t.Fatalf("updated = %v", upd)
	}
	bal, total = a.balances(acc.ID)
	if bal["Rent"] != 0 || bal["Food"] != 100_000 || bal["Fun"] != 100_000 || total != 200_000 {
		t.Fatalf("balances after update = %v total %d", bal, total)
	}

	if _, err := e.Deposit.DeleteDeposit(a.ctx(), &piggybankv1.DeleteDepositRequest{DepositId: dep.GetId()}); err != nil {
		t.Fatal(err)
	}
	if _, total := a.balances(acc.ID); total != 0 {
		t.Fatalf("balance after delete = %d", total)
	}
	_, err := e.Deposit.GetDeposit(a.ctx(), &piggybankv1.GetDepositRequest{DepositId: dep.GetId()})
	wantCode(t, err, connect.CodeNotFound)
}

// Plan example B: 100.00 EUR with weights 1:1:1 gives 33.34 / 33.33 / 33.33.
func TestDepositExampleBRounding(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "A", "B", "C")
	dep := a.deposit(acc.ID, 10_000, "", ratio(acc.Env["A"], 1), ratio(acc.Env["B"], 1), ratio(acc.Env["C"], 1))
	if got := amounts(dep.GetLines()); !slices.Equal(got, []int64{3334, 3333, 3333}) {
		t.Fatalf("lines = %v", got)
	}
	if want := e.clk.Now().UTC().Format("2006-01-02"); dep.GetOccurredOn() != want {
		t.Fatalf("default date = %q, want today %q", dep.GetOccurredOn(), want)
	}
}

func TestDepositZeroLinesDroppedInLedgerKeptInPreview(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "A", "B", "C")
	items := []*piggybankv1.AllocationItem{ratio(acc.Env["A"], 1), ratio(acc.Env["B"], 1), ratio(acc.Env["C"], 1)}
	prev := must(e.Deposit.PreviewAllocation(a.ctx(), &piggybankv1.PreviewAllocationRequest{AccountId: acc.ID, AmountMinor: 1, Items: items}))
	if got := amounts(prev.GetLines()); !slices.Equal(got, []int64{1, 0, 0}) {
		t.Fatalf("preview = %v", got)
	}
	dep := a.deposit(acc.ID, 1, "2026-01-01", items...)
	if len(dep.GetLines()) != 1 || dep.GetLines()[0].GetAmountMinor() != 1 {
		t.Fatalf("saved lines = %v", dep.GetLines())
	}
	act := must(e.Account.ListActivity(a.ctx(), &piggybankv1.ListActivityRequest{AccountId: acc.ID}))
	if len(act.GetEntries()) != 1 {
		t.Fatalf("activity entries = %d", len(act.GetEntries()))
	}
}

func TestDepositPreviewNeverFailsOnRemainder(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "A", "B")
	ctx := a.ctx()

	// Fixed items exceed the total: negative remainder, no error.
	p := must(e.Deposit.PreviewAllocation(ctx, &piggybankv1.PreviewAllocationRequest{
		AccountId: acc.ID, AmountMinor: 1000, Items: []*piggybankv1.AllocationItem{fixed(acc.Env["A"], 1500), ratio(acc.Env["B"], 1)},
	}))
	if p.GetRemainderMinor() != -500 || p.GetFixedTotalMinor() != 1500 || !slices.Equal(amounts(p.GetLines()), []int64{1500, 0}) {
		t.Fatalf("over-allocated preview = %v", p)
	}
	// No ratio item: part of the total is unallocated.
	p = must(e.Deposit.PreviewAllocation(ctx, &piggybankv1.PreviewAllocationRequest{
		AccountId: acc.ID, AmountMinor: 1000, Items: []*piggybankv1.AllocationItem{fixed(acc.Env["A"], 400)},
	}))
	if p.GetUnallocatedMinor() != 600 || p.GetRemainderMinor() != 600 {
		t.Fatalf("unallocated preview = %v", p)
	}
	// No items at all: everything is unallocated.
	p = must(e.Deposit.PreviewAllocation(ctx, &piggybankv1.PreviewAllocationRequest{AccountId: acc.ID, AmountMinor: 1000}))
	if p.GetUnallocatedMinor() != 1000 || len(p.GetLines()) != 0 {
		t.Fatalf("empty preview = %v", p)
	}
	// Bad input is still an error with the field path.
	_, err := e.Deposit.PreviewAllocation(ctx, &piggybankv1.PreviewAllocationRequest{AccountId: acc.ID, AmountMinor: 0})
	wantInvalid(t, err, "amount_minor")
	_, err = e.Deposit.PreviewAllocation(ctx, &piggybankv1.PreviewAllocationRequest{
		AccountId: acc.ID, AmountMinor: 100, Items: []*piggybankv1.AllocationItem{ratio(acc.Env["A"], 1), ratio(acc.Env["A"], 2)},
	})
	wantInvalid(t, err, "items[1].envelope_id")
}

func TestDepositValidation(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "A", "B")
	ctx := a.ctx()
	create := func(amount int64, on string, items ...*piggybankv1.AllocationItem) error {
		_, err := e.Deposit.CreateDeposit(ctx, &piggybankv1.CreateDepositRequest{AccountId: acc.ID, AmountMinor: amount, OccurredOn: on, Items: items})
		return err
	}

	wantInvalid(t, create(1000, "", fixed(acc.Env["A"], 2000)), "fixed amounts exceed total")
	wantInvalid(t, create(1000, "", fixed(acc.Env["A"], 400)), "unallocated remainder")
	wantInvalid(t, create(1000, ""), "items")
	wantInvalid(t, create(0, "", ratio(acc.Env["A"], 1)), "amount_minor")
	wantInvalid(t, create(1000, "11.03.2026", ratio(acc.Env["A"], 1)), "occurred_on")
	wantInvalid(t, create(1000, "", &piggybankv1.AllocationItem{EnvelopeId: acc.Env["A"]}), "items[0]")
	wantInvalid(t, create(1000, "", ratio(acc.Env["A"], 0)), "items[0].ratio_weight")
	wantInvalid(t, create(1000, "", ratio(acc.Env["A"], 1_000_001)), "items[0].ratio_weight")
	wantInvalid(t, create(1_000_000_000_001, "", ratio(acc.Env["A"], 1)), "amount_minor")
	wantInvalid(t, create(1000, "", ratio(acc.Env["A"], 1), fixed(acc.Env["A"], 5)), "items[1].envelope_id")
	wantInvalid(t, create(1000, "", ratio(acc.Env["A"], 1), ratio("not-a-uuid", 1)), "items[1].envelope_id")
}

func TestDepositEnvelopeRules(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "A", "B")
	other := a.account("Other", "EUR", "X")
	ctx := a.ctx()

	// Envelope of another account of the same user.
	_, err := e.Deposit.CreateDeposit(ctx, &piggybankv1.CreateDepositRequest{AccountId: acc.ID, AmountMinor: 1000, Items: []*piggybankv1.AllocationItem{ratio(other.Env["X"], 1)}})
	wantInvalid(t, err, "items[0].envelope_id")

	// Archived envelope.
	if _, err := e.Envelope.ArchiveEnvelope(ctx, &piggybankv1.ArchiveEnvelopeRequest{EnvelopeId: acc.Env["B"]}); err != nil {
		t.Fatal(err)
	}
	_, err = e.Deposit.CreateDeposit(ctx, &piggybankv1.CreateDepositRequest{AccountId: acc.ID, AmountMinor: 1000, Items: []*piggybankv1.AllocationItem{ratio(acc.Env["B"], 1)}})
	wantInvalid(t, err, "archived")

	// Archived account.
	if _, err := e.Account.ArchiveAccount(ctx, &piggybankv1.ArchiveAccountRequest{AccountId: other.ID}); err != nil {
		t.Fatal(err)
	}
	_, err = e.Deposit.CreateDeposit(ctx, &piggybankv1.CreateDepositRequest{AccountId: other.ID, AmountMinor: 1000, Items: []*piggybankv1.AllocationItem{ratio(other.Env["X"], 1)}})
	wantCode(t, err, connect.CodeFailedPrecondition)

	// Nothing was written by the failed calls.
	if _, total := a.balances(acc.ID); total != 0 {
		t.Fatalf("balance = %d", total)
	}
	list := must(e.Deposit.ListDeposits(ctx, &piggybankv1.ListDepositsRequest{AccountId: acc.ID}))
	if len(list.GetDeposits()) != 0 {
		t.Fatalf("deposits = %v", list.GetDeposits())
	}
}

func TestListDepositsPagination(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	acc := a.account("Euro", "EUR", "A")
	for i := 1; i <= 5; i++ {
		a.deposit(acc.ID, int64(i)*100, sprintDate(2026, 1, i), ratio(acc.Env["A"], 1))
	}
	var seen []int64
	token := ""
	pages := 0
	for {
		res := must(e.Deposit.ListDeposits(a.ctx(), &piggybankv1.ListDepositsRequest{AccountId: acc.ID, PageSize: 2, PageToken: token}))
		pages++
		for _, d := range res.GetDeposits() {
			seen = append(seen, d.GetAmount().GetAmountMinor())
			if len(d.GetLines()) != 1 {
				t.Fatalf("deposit lines = %v", d.GetLines())
			}
		}
		if token = res.GetNextPageToken(); token == "" {
			break
		}
	}
	if pages != 3 || !slices.Equal(seen, []int64{500, 400, 300, 200, 100}) {
		t.Fatalf("pages %d, seen %v", pages, seen)
	}
}
