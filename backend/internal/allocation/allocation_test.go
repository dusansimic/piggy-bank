package allocation_test

import (
	"errors"
	"math/rand"
	"reflect"
	"testing"
	"testing/quick"

	"github.com/dusansimic/piggy-bank/backend/internal/allocation"
	"github.com/dusansimic/piggy-bank/backend/internal/money"
)

type item = allocation.Item[string]

func amounts(t *testing.T, total int64, items []item) []int64 {
	t.Helper()
	lines, err := allocation.Allocate(total, items)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := make([]int64, len(lines))
	for i, l := range lines {
		if l.EnvelopeID != items[i].EnvelopeID {
			t.Fatalf("line %d key %q", i, l.EnvelopeID)
		}
		out[i] = l.Amount
	}
	return out
}

func TestAllocate(t *testing.T) {
	tests := []struct {
		name  string
		total int64
		items []item
		want  []int64
	}{
		{"example A", 10_000_000, []item{
			{"rent", 4_000_000, 0, 0}, {"food", 0, 5000, 1}, {"fun", 0, 3000, 2}, {"sav", 0, 2000, 3},
		}, []int64{4_000_000, 3_000_000, 1_800_000, 1_200_000}},
		{
			"example B", 10_000,
			[]item{{"a", 0, 1, 0}, {"b", 0, 1, 1}, {"c", 0, 1, 2}},
			[]int64{3334, 3333, 3333},
		},
		{"fixed only exact", 1000, []item{{"a", 400, 0, 0}, {"b", 600, 0, 1}}, []int64{400, 600}},
		{"ratio only", 1000, []item{{"a", 0, 1, 0}, {"b", 0, 3, 1}}, []int64{250, 750}},
		{"weights not 10000", 100, []item{{"a", 0, 1, 0}, {"b", 0, 1, 1}, {"c", 0, 2, 2}}, []int64{25, 25, 50}},
		{
			"tie lower position wins", 100,
			[]item{{"a", 0, 1, 2}, {"b", 0, 1, 0}, {"c", 0, 1, 1}},
			[]int64{33, 34, 33},
		},
		{"larger remainder wins over position", 10, []item{{"a", 0, 1, 0}, {"b", 0, 2, 1}}, []int64{3, 7}},
		{"fixed fills total with ratio gets zero", 500, []item{{"a", 500, 0, 0}, {"b", 0, 1, 1}}, []int64{500, 0}},
		{"zero lines kept", 1, []item{{"a", 0, 1, 0}, {"b", 0, 1, 1}, {"c", 0, 1, 2}}, []int64{1, 0, 0}},
		{
			"max values", money.MaxAmount,
			[]item{{"a", 0, money.MaxWeight, 0}, {"b", 0, money.MaxWeight - 1, 1}},
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := amounts(t, tt.total, tt.items)
			if tt.want == nil {
				var sum int64
				for _, v := range got {
					sum += v
				}
				if sum != tt.total {
					t.Fatalf("sum %d", sum)
				}
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v want %v", got, tt.want)
			}
		})
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name  string
		total int64
		items []item
		is    error
	}{
		{"no items", 100, nil, allocation.ErrNoItems},
		{"zero total", 0, []item{{"a", 0, 1, 0}}, allocation.ErrInvalidValue},
		{"negative total", -5, []item{{"a", 0, 1, 0}}, allocation.ErrInvalidValue},
		{"total too large", money.MaxAmount + 1, []item{{"a", 0, 1, 0}}, allocation.ErrAmountOutOfRange},
		{"fixed exceeds", 100, []item{{"a", 60, 0, 0}, {"b", 41, 0, 1}}, allocation.ErrFixedExceedsTotal},
		{"fixed alone exceeds", 100, []item{{"a", 101, 0, 0}}, allocation.ErrFixedExceedsTotal},
		{"duplicate", 100, []item{{"a", 0, 1, 0}, {"a", 0, 1, 1}}, allocation.ErrDuplicateEnvelope},
		{"both set", 100, []item{{"a", 10, 1, 0}}, allocation.ErrInvalidValue},
		{"none set", 100, []item{{"a", 0, 0, 0}}, allocation.ErrInvalidValue},
		{"negative fixed", 100, []item{{"a", -1, 0, 0}}, allocation.ErrInvalidValue},
		{"negative weight", 100, []item{{"a", 0, -1, 0}}, allocation.ErrInvalidValue},
		{"fixed too large", 100, []item{{"a", money.MaxAmount + 1, 0, 0}}, allocation.ErrAmountOutOfRange},
		{"weight too large", 100, []item{{"a", 0, money.MaxWeight + 1, 0}}, allocation.ErrWeightOutOfRange},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := allocation.Allocate(tt.total, tt.items)
			if !errors.Is(err, tt.is) {
				t.Errorf("got %v want %v", err, tt.is)
			}
		})
	}
}

func TestUnallocatedRemainder(t *testing.T) {
	_, err := allocation.Allocate(1000, []item{{"a", 400, 0, 0}})
	var ur allocation.ErrUnallocatedRemainder
	if !errors.As(err, &ur) || ur.Remainder != 600 || ur.Error() == "" {
		t.Errorf("got %v", err)
	}
}

func TestWeightSumOverflowGuard(t *testing.T) {
	// Many max weights cannot overflow because count is small; check large sum works.
	items := make([]item, 50)
	for i := range items {
		items[i] = item{string(rune('A' + i)), 0, money.MaxWeight, i}
	}
	got := amounts(t, 1_000_000, items)
	var sum int64
	for _, v := range got {
		sum += v
	}
	if sum != 1_000_000 {
		t.Errorf("sum %d", sum)
	}
}

func TestProperties(t *testing.T) {
	cfg := &quick.Config{MaxCount: 2000}
	prop := func(seed int64, rawTotal uint64, n uint8) bool {
		r := rand.New(rand.NewSource(seed)) //nolint:gosec // deterministic test data
		total := int64(rawTotal%uint64(money.MaxAmount)) + 1
		count := int(n%12) + 1
		items := make([]allocation.Item[int], count)
		var fixed, weights int64
		for i := range items {
			items[i].EnvelopeID = i
			items[i].Position = r.Intn(5) // many position ties are fine
			if r.Intn(3) == 0 && fixed < total/2 {
				items[i].Fixed = r.Int63n(total/2/int64(count)+1) + 1
				fixed += items[i].Fixed
			} else {
				items[i].RatioWeight = r.Int63n(money.MaxWeight) + 1
				weights += items[i].RatioWeight
			}
		}
		if weights == 0 {
			items[0] = allocation.Item[int]{EnvelopeID: 0, RatioWeight: 1}
			weights = 1
			fixed = 0
			for _, it := range items {
				fixed += it.Fixed
			}
		}
		lines, err := allocation.Allocate(total, items)
		if err != nil {
			return false
		}
		again, _ := allocation.Allocate(total, items)
		if !reflect.DeepEqual(lines, again) {
			return false
		}
		rest := total - fixed
		var sum int64
		for i, l := range lines {
			sum += l.Amount
			if items[i].Fixed > 0 {
				if l.Amount != items[i].Fixed {
					return false
				}
				continue
			}
			// exact share = rest*w/weights; |amount - exact| < 1
			num := rest * items[i].RatioWeight
			lo := num / weights
			if l.Amount != lo && l.Amount != lo+1 {
				return false
			}
		}
		return sum == total
	}
	if err := quick.Check(prop, cfg); err != nil {
		t.Error(err)
	}
}
