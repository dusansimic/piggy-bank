//go:build integration

package service_test

import (
	"testing"

	"connectrpc.com/connect/v2"

	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
)

func defaults(presets []*piggybankv1.SplitPreset) (names []string) {
	for _, p := range presets {
		if p.GetIsDefault() {
			names = append(names, p.GetName())
		}
	}
	return names
}

func TestSplitPresetDefaultUniqueness(t *testing.T) {
	e := newEnv(t)
	a := e.actor()
	ctx := a.ctx()
	acc := a.account("Main", "EUR", "Rent", "Food")
	other := a.account("Other", "EUR", "X")
	items := []*piggybankv1.AllocationItem{fixed(acc.Env["Rent"], 40_000), ratio(acc.Env["Food"], 1)}

	create := func(name string, def bool) (*piggybankv1.SplitPreset, error) {
		res, err := e.Preset.CreateSplitPreset(ctx, &piggybankv1.CreateSplitPresetRequest{AccountId: acc.ID, Name: name, IsDefault: def, Items: items})
		return res.GetPreset(), err
	}
	list := func() []*piggybankv1.SplitPreset {
		return must(e.Preset.ListSplitPresets(ctx, &piggybankv1.ListSplitPresetsRequest{AccountId: acc.ID})).GetPresets()
	}

	first := must(e.Preset.CreateSplitPreset(ctx, &piggybankv1.CreateSplitPresetRequest{AccountId: acc.ID, Name: "Salary", IsDefault: true, Items: items})).GetPreset()
	if !first.GetIsDefault() || len(first.GetItems()) != 2 || first.GetItems()[0].GetFixedMinor() != 40_000 || first.GetItems()[1].GetRatioWeight() != 1 {
		t.Fatalf("first = %v", first)
	}
	second, err := create("Bonus", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := defaults(list()); len(got) != 1 || got[0] != "Bonus" {
		t.Fatalf("defaults after create = %v", got)
	}
	// A default in another account does not clear this one.
	must(e.Preset.CreateSplitPreset(ctx, &piggybankv1.CreateSplitPresetRequest{
		AccountId: other.ID, Name: "Salary", IsDefault: true, Items: []*piggybankv1.AllocationItem{ratio(other.Env["X"], 1)},
	}))
	if got := defaults(list()); len(got) != 1 {
		t.Fatalf("defaults = %v", got)
	}
	// Update: make the first one the default again, with new items and a new name.
	upd := must(e.Preset.UpdateSplitPreset(ctx, &piggybankv1.UpdateSplitPresetRequest{
		PresetId: first.GetId(), Name: "Salary v2", IsDefault: true, Items: []*piggybankv1.AllocationItem{ratio(acc.Env["Food"], 3)},
	})).GetPreset()
	if upd.GetName() != "Salary v2" || !upd.GetIsDefault() || len(upd.GetItems()) != 1 || upd.GetItems()[0].GetRatioWeight() != 3 {
		t.Fatalf("updated = %v", upd)
	}
	if got := defaults(list()); len(got) != 1 || got[0] != "Salary v2" {
		t.Fatalf("defaults after update = %v", got)
	}
	// Update without default clears only its own flag.
	must(e.Preset.UpdateSplitPreset(ctx, &piggybankv1.UpdateSplitPresetRequest{PresetId: first.GetId(), Name: "Salary v2", Items: items}))
	if got := defaults(list()); len(got) != 0 {
		t.Fatalf("defaults = %v", got)
	}

	// Name unique per account.
	_, err = create("Bonus", false)
	wantInvalid(t, err, "name")
	// Items validated like allocation items.
	bad := func(items ...*piggybankv1.AllocationItem) error {
		_, err := e.Preset.CreateSplitPreset(ctx, &piggybankv1.CreateSplitPresetRequest{AccountId: acc.ID, Name: "bad", Items: items})
		return err
	}
	wantInvalid(t, bad(), "items")
	wantInvalid(t, bad(ratio(other.Env["X"], 1)), "items[0].envelope_id")
	wantInvalid(t, bad(ratio(acc.Env["Food"], 1), ratio(acc.Env["Food"], 2)), "items[1].envelope_id")
	wantInvalid(t, bad(fixed(acc.Env["Food"], 0)), "items[0]")
	// A failed create must not leave a preset or clear the default.
	must(e.Preset.UpdateSplitPreset(ctx, &piggybankv1.UpdateSplitPresetRequest{PresetId: second.GetId(), Name: "Bonus", IsDefault: true, Items: items}))
	_, err = e.Preset.CreateSplitPreset(ctx, &piggybankv1.CreateSplitPresetRequest{AccountId: acc.ID, Name: "bad", IsDefault: true})
	wantInvalid(t, err, "items")
	if got := defaults(list()); len(got) != 1 || got[0] != "Bonus" || len(list()) != 2 {
		t.Fatalf("after failed create: defaults %v, presets %d", got, len(list()))
	}

	if _, err := e.Preset.DeleteSplitPreset(ctx, &piggybankv1.DeleteSplitPresetRequest{PresetId: second.GetId()}); err != nil {
		t.Fatal(err)
	}
	_, err = e.Preset.DeleteSplitPreset(ctx, &piggybankv1.DeleteSplitPresetRequest{PresetId: second.GetId()})
	wantCode(t, err, connect.CodeNotFound)
}
