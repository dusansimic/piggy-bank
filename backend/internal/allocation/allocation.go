// Package allocation splits a deposit total over envelopes. Fixed amounts are
// taken first. The remainder is split by ratio weights with the largest
// remainder method, so the sum is always exact and the result is deterministic.
package allocation

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/dusansimic/piggy-bank/backend/internal/money"
)

var (
	// ErrNoItems means the item list is empty.
	ErrNoItems = errors.New("allocation: no items")
	// ErrInvalidValue means total or an item value is not valid. An item must
	// have exactly one of Fixed > 0 or RatioWeight > 0, and the total must be > 0.
	ErrInvalidValue = errors.New("allocation: invalid value")
	// ErrAmountOutOfRange means an amount is larger than money.MaxAmount.
	ErrAmountOutOfRange = errors.New("allocation: amount out of range")
	// ErrWeightOutOfRange means a weight is larger than money.MaxWeight.
	ErrWeightOutOfRange = errors.New("allocation: weight out of range")
	// ErrDuplicateEnvelope means one envelope key appears more than once.
	ErrDuplicateEnvelope = errors.New("allocation: duplicate envelope")
	// ErrFixedExceedsTotal means the fixed amounts are larger than the total.
	ErrFixedExceedsTotal = errors.New("allocation: fixed amounts exceed total")
)

// ErrUnallocatedRemainder means there are no ratio items but part of the
// total is not allocated.
type ErrUnallocatedRemainder struct {
	// Remainder is the unallocated amount in minor units.
	Remainder int64
}

// Error implements error.
func (e ErrUnallocatedRemainder) Error() string {
	return fmt.Sprintf("allocation: unallocated remainder %d", e.Remainder)
}

// Item is one allocation input. Set Fixed for a fixed amount or RatioWeight
// for a ratio share; exactly one must be positive. Position is the order in
// the user interface and breaks ties (lower first).
type Item[K comparable] struct {
	EnvelopeID  K
	Fixed       int64
	RatioWeight int64
	Position    int
}

// Line is one allocation result. Amount can be 0; the caller drops zero lines.
type Line[K comparable] struct {
	EnvelopeID K
	Amount     int64
}

// Allocate splits total (minor units) over items. The result has one line per
// item in input order.
func Allocate[K comparable](total int64, items []Item[K]) ([]Line[K], error) {
	if len(items) == 0 {
		return nil, ErrNoItems
	}
	if total <= 0 {
		return nil, ErrInvalidValue
	}
	if total > money.MaxAmount {
		return nil, ErrAmountOutOfRange
	}

	seen := make(map[K]struct{}, len(items))
	var fixed, weights int64
	ratioCount := 0
	for _, it := range items {
		if _, dup := seen[it.EnvelopeID]; dup {
			return nil, ErrDuplicateEnvelope
		}
		seen[it.EnvelopeID] = struct{}{}

		if it.Fixed < 0 || it.RatioWeight < 0 || (it.Fixed > 0) == (it.RatioWeight > 0) {
			return nil, ErrInvalidValue
		}
		if it.Fixed > money.MaxAmount {
			return nil, ErrAmountOutOfRange
		}
		if it.RatioWeight > money.MaxWeight {
			return nil, ErrWeightOutOfRange
		}
		if it.Fixed > 0 {
			if fixed > total-it.Fixed { // also guards overflow
				return nil, ErrFixedExceedsTotal
			}
			fixed += it.Fixed
		} else {
			if weights > math.MaxInt64-it.RatioWeight {
				return nil, ErrWeightOutOfRange
			}
			weights += it.RatioWeight
			ratioCount++
		}
	}

	rest := total - fixed
	if ratioCount == 0 {
		if rest != 0 {
			return nil, ErrUnallocatedRemainder{Remainder: rest}
		}
		return linesOf(items, nil), nil
	}

	type share struct {
		idx int
		rem int64
	}
	base := make([]int64, len(items))
	shares := make([]share, 0, ratioCount)
	var given int64
	for i, it := range items {
		if it.RatioWeight == 0 {
			continue
		}
		// rest <= 1e12 and weight <= 1e6, so the product fits in int64.
		p := rest * it.RatioWeight
		base[i] = p / weights
		given += base[i]
		shares = append(shares, share{i, p % weights})
	}

	sort.SliceStable(shares, func(a, b int) bool {
		if shares[a].rem != shares[b].rem {
			return shares[a].rem > shares[b].rem
		}
		return items[shares[a].idx].Position < items[shares[b].idx].Position
	})
	for k := int64(0); k < rest-given; k++ {
		base[shares[k].idx]++
	}
	return linesOf(items, base), nil
}

func linesOf[K comparable](items []Item[K], ratio []int64) []Line[K] {
	out := make([]Line[K], len(items))
	for i, it := range items {
		amt := it.Fixed
		if ratio != nil && it.RatioWeight > 0 {
			amt = ratio[i]
		}
		out[i] = Line[K]{EnvelopeID: it.EnvelopeID, Amount: amt}
	}
	return out
}
