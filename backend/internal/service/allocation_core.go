package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/dusansimic/piggy-bank/backend/internal/allocation"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/money"
)

// allocItem is one validated allocation item. Exactly one of Fixed and Weight is > 0.
type allocItem struct {
	EnvelopeID uuid.UUID
	Fixed      int64
	Weight     int64
}

// ruleItem is the JSON form of an allocation item in deposits.rule ("as entered").
type ruleItem struct {
	EnvelopeID string `json:"envelope_id"`
	Mode       string `json:"mode"` // "fixed" or "ratio"
	Value      int64  `json:"value"`
}

func marshalRule(items []allocItem) ([]byte, error) {
	out := make([]ruleItem, len(items))
	for i, it := range items {
		out[i] = ruleItem{EnvelopeID: it.EnvelopeID.String(), Mode: "ratio", Value: it.Weight}
		if it.Fixed > 0 {
			out[i].Mode, out[i].Value = "fixed", it.Fixed
		}
	}
	return json.Marshal(out)
}

// ruleToProto converts the stored rule to API items. A rule that cannot be read gives no items.
func ruleToProto(rule []byte) []*piggybankv1.AllocationItem {
	var items []ruleItem
	if err := json.Unmarshal(rule, &items); err != nil {
		return nil
	}
	out := make([]*piggybankv1.AllocationItem, 0, len(items))
	for _, it := range items {
		a := &piggybankv1.AllocationItem{EnvelopeId: it.EnvelopeID}
		switch it.Mode {
		case "fixed":
			a.Rule = &piggybankv1.AllocationItem_FixedMinor{FixedMinor: it.Value}
		case "ratio":
			a.Rule = &piggybankv1.AllocationItem_RatioWeight{RatioWeight: uint32(it.Value)} //nolint:gosec // <= MaxWeight
		default:
			continue
		}
		out = append(out, a)
	}
	return out
}

// itemRule is the rule of one item, before the envelope is known (also used by the opening
// balance of CreateAccount, where envelopes are given by index).
type itemRule struct {
	Fixed  int64
	Weight int64
	Set    bool // false when the oneof is empty
}

func ruleOf(it *piggybankv1.AllocationItem) itemRule {
	switch r := it.GetRule().(type) {
	case *piggybankv1.AllocationItem_FixedMinor:
		return itemRule{Fixed: r.FixedMinor, Set: true}
	case *piggybankv1.AllocationItem_RatioWeight:
		return itemRule{Weight: int64(r.RatioWeight), Set: true}
	}
	return itemRule{}
}

// checkRule validates the value of one item rule.
func checkRule(field string, r itemRule) error {
	switch {
	case !r.Set:
		return InvalidArgument(field, "set fixed_minor or ratio_weight")
	case r.Fixed != 0:
		return checkPositiveAmount(field+".fixed_minor", r.Fixed)
	case r.Weight < 1 || r.Weight > money.MaxWeight:
		return InvalidArgumentf(field+".ratio_weight", "must be between 1 and %d", money.MaxWeight)
	}
	return nil
}

// resolveAllocItems validates API items for an account (rules 7.2 and 7.5): 1..maxAllocItems
// items (0 allowed when allowEmpty), valid values, each envelope once, every envelope in the
// account and not archived. Envelopes of other users are NotFound. fieldPrefix is "items".
func resolveAllocItems(ctx context.Context, q *sqlc.Queries, userID, accountID uuid.UUID, items []*piggybankv1.AllocationItem, allowEmpty bool) ([]allocItem, error) {
	if len(items) > maxAllocItems || (len(items) == 0 && !allowEmpty) {
		return nil, InvalidArgumentf("items", "must have between 1 and %d items", maxAllocItems)
	}
	out := make([]allocItem, len(items))
	ids := make([]uuid.UUID, len(items))
	seen := make(map[uuid.UUID]struct{}, len(items))
	for i, it := range items {
		f := fmt.Sprintf("items[%d]", i)
		id, err := parseUUID(f+".envelope_id", it.GetEnvelopeId())
		if err != nil {
			return nil, err
		}
		r := ruleOf(it)
		if err := checkRule(f, r); err != nil {
			return nil, err
		}
		if _, dup := seen[id]; dup {
			return nil, InvalidArgument(f+".envelope_id", "envelope is used by more than one item")
		}
		seen[id] = struct{}{}
		out[i] = allocItem{EnvelopeID: id, Fixed: r.Fixed, Weight: r.Weight}
		ids[i] = id
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.ListEnvelopesByIDs(ctx, sqlc.ListEnvelopesByIDsParams{Ids: ids, UserID: userID})
	if err != nil {
		return nil, fmt.Errorf("read envelopes: %w", err)
	}
	byID := make(map[uuid.UUID]sqlc.ListEnvelopesByIDsRow, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	for i, it := range out {
		f := fmt.Sprintf("items[%d].envelope_id", i)
		e, ok := byID[it.EnvelopeID]
		switch {
		case !ok:
			return nil, notFoundField(f, "envelope")
		case e.AccountID != accountID:
			return nil, InvalidArgument(f, "envelope is not in this account")
		case e.ArchivedAt.Valid:
			return nil, InvalidArgument(f, "envelope is archived")
		}
	}
	return out, nil
}

// runAllocation calls the allocation engine and maps its errors to InvalidArgument. cur is used
// to show remainders in the currency of the account.
func runAllocation(total int64, items []allocItem, cur money.Currency) ([]allocation.Line[uuid.UUID], error) {
	in := make([]allocation.Item[uuid.UUID], len(items))
	for i, it := range items {
		in[i] = allocation.Item[uuid.UUID]{EnvelopeID: it.EnvelopeID, Fixed: it.Fixed, RatioWeight: it.Weight, Position: i}
	}
	lines, err := allocation.Allocate(total, in)
	if err == nil {
		return lines, nil
	}
	return nil, mapAllocationError(err, cur)
}

func mapAllocationError(err error, cur money.Currency) error {
	var rem allocation.ErrUnallocatedRemainder
	switch {
	case errors.As(err, &rem):
		return InvalidArgumentf("items", "unallocated remainder %s %s: add a ratio item or change the amounts", cur.Format(rem.Remainder), cur.Code)
	case errors.Is(err, allocation.ErrFixedExceedsTotal):
		return InvalidArgument("items", "fixed amounts exceed total")
	case errors.Is(err, allocation.ErrNoItems):
		return InvalidArgument("items", "at least one item is required")
	case errors.Is(err, allocation.ErrDuplicateEnvelope):
		return InvalidArgument("items", "an envelope is used by more than one item")
	case errors.Is(err, allocation.ErrAmountOutOfRange):
		return InvalidArgument("amount_minor", "amount is out of range")
	case errors.Is(err, allocation.ErrWeightOutOfRange):
		return InvalidArgument("items", "ratio weights are out of range")
	case errors.Is(err, allocation.ErrInvalidValue):
		return InvalidArgument("items", "invalid amount or weight")
	}
	return fmt.Errorf("allocate: %w", err)
}

// currencyOf loads the currency of an account for money formatting.
func currencyOf(ctx context.Context, q *sqlc.Queries, code string) (money.Currency, error) {
	c, err := q.GetCurrency(ctx, code)
	if err != nil {
		return money.Currency{}, fmt.Errorf("read currency %s: %w", code, err)
	}
	return money.Currency{Code: c.Code, MinorUnits: int(c.MinorUnits)}, nil
}

// writeDepositLines inserts the non-zero lines of an allocation as ledger entries of the
// deposit. Position is the index of the item, so the lines keep the order of the items.
func writeDepositLines(ctx context.Context, q *sqlc.Queries, userID, depositID uuid.UUID, lines []allocation.Line[uuid.UUID]) error {
	for i, l := range lines {
		if l.Amount == 0 {
			continue
		}
		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("new entry id: %w", err)
		}
		n, err := q.InsertDepositEntry(ctx, sqlc.InsertDepositEntryParams{
			ID: id, AmountMinor: l.Amount, Position: int32(i), //nolint:gosec // i < 100
			EnvelopeID: l.EnvelopeID, DepositID: depositID, UserID: userID,
		})
		if err != nil {
			return fmt.Errorf("insert deposit entry: %w", err)
		}
		if n != 1 {
			return notFoundField(fmt.Sprintf("items[%d].envelope_id", i), "envelope")
		}
	}
	return nil
}

// previewLines gives the lines of a preview. It never fails on remainder: over-allocated or
// unallocated totals give fixed lines as entered and 0 for ratio items when they cannot be shared.
// It returns the lines, the sum of fixed items and the unallocated part of the total.
func previewLines(total int64, items []allocItem, cur money.Currency) (lines []allocation.Line[uuid.UUID], fixed, unallocated int64, err error) {
	ratio := 0
	for _, it := range items {
		fixed += it.Fixed
		if it.Weight > 0 {
			ratio++
		}
	}
	if fixed > total || ratio == 0 {
		lines = make([]allocation.Line[uuid.UUID], len(items))
		for i, it := range items {
			lines[i] = allocation.Line[uuid.UUID]{EnvelopeID: it.EnvelopeID, Amount: it.Fixed}
		}
		return lines, fixed, max(total-fixed, 0), nil
	}
	lines, err = runAllocation(total, items, cur)
	return lines, fixed, 0, err
}
