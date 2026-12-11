// Package recurrence computes anchored recurring dates. Occurrence n is
// always calculated from the start date, never from the previous occurrence.
// Monthly and yearly rules clamp to the last day of the month.
package recurrence

import (
	"errors"
	"time"

	"github.com/dusansimic/piggy-bank/backend/internal/period"
)

// Date is the civil date type used by all piggy-bank packages.
type Date = period.Date

// Freq is the frequency of a rule.
type Freq string

// Frequencies.
const (
	Daily   Freq = "daily"
	Weekly  Freq = "weekly"
	Monthly Freq = "monthly"
	Yearly  Freq = "yearly"
)

const (
	// MaxInterval is the largest allowed interval.
	MaxInterval = 365
	// DefaultMaxCatchUp is the cap of occurrences created per run per rule.
	DefaultMaxCatchUp = 400
	// MaxUpcoming is the cap of dates returned by Upcoming.
	MaxUpcoming = 1000
)

// Validation errors.
var (
	ErrInvalidFreq     = errors.New("recurrence: invalid frequency")
	ErrInvalidInterval = errors.New("recurrence: interval must be 1..365")
	ErrInvalidStart    = errors.New("recurrence: invalid start date")
	ErrInvalidEnd      = errors.New("recurrence: invalid end date or end before start")
)

// Rule is a recurrence rule. End is inclusive; nil means no end.
type Rule struct {
	Freq     Freq
	Interval int
	Start    Date
	End      *Date
}

// Validate checks the rule fields.
func (r Rule) Validate() error {
	switch r.Freq {
	case Daily, Weekly, Monthly, Yearly:
	default:
		return ErrInvalidFreq
	}
	if r.Interval < 1 || r.Interval > MaxInterval {
		return ErrInvalidInterval
	}
	if !r.Start.IsValid() {
		return ErrInvalidStart
	}
	if r.End != nil && (!r.End.IsValid() || r.End.Before(r.Start)) {
		return ErrInvalidEnd
	}
	return nil
}

// Occurrence returns occurrence n (n >= 0) of a valid rule. It ignores End.
func Occurrence(r Rule, n int) Date {
	step := n * r.Interval
	switch r.Freq {
	case Daily:
		return r.Start.AddDays(step)
	case Weekly:
		return r.Start.AddDays(step * 7)
	case Yearly:
		step *= 12
	}
	total := int(r.Start.Month) - 1 + step
	year := r.Start.Year + total/12
	month := time.Month(total%12 + 1)
	return Date{Year: year, Month: month, Day: min(r.Start.Day, period.DaysIn(year, month))}
}

// NextRunOn returns occurrence idx, or nil when it is after End.
func NextRunOn(r Rule, idx int) *Date {
	d := Occurrence(r, max(idx, 0))
	if r.End != nil && d.After(*r.End) {
		return nil
	}
	return &d
}

// FirstIndexOnOrAfter returns the smallest n >= 0 with Occurrence(n) >= d.
// It ignores End; use NextRunOn to check it.
func FirstIndexOnOrAfter(r Rule, d Date) int {
	if !r.Start.Before(d) {
		return 0
	}
	var n int
	switch r.Freq {
	case Daily:
		n = daysBetween(r.Start, d) / r.Interval
	case Weekly:
		n = daysBetween(r.Start, d) / (7 * r.Interval)
	case Monthly:
		n = monthsBetween(r.Start, d) / r.Interval
	case Yearly:
		n = monthsBetween(r.Start, d) / (12 * r.Interval)
	}
	// The estimate is at most a few steps away; occurrences grow monotonically.
	for n > 0 && !Occurrence(r, n-1).Before(d) {
		n--
	}
	for Occurrence(r, n).Before(d) {
		n++
	}
	return n
}

func daysBetween(a, b Date) int {
	return int(b.Time().Sub(a.Time()) / (24 * time.Hour))
}

func monthsBetween(a, b Date) int {
	return (b.Year-a.Year)*12 + int(b.Month) - int(a.Month)
}

// Due returns all occurrences with date <= today, starting at index nextIndex
// and capped at limit (limit <= 0 returns none). It also returns the new next
// index and the next run date (nil when past End). Callers must Validate the
// rule first.
func Due(r Rule, nextIndex int, today Date, limit int) (dates []Date, newNextIndex int, nextRunOn *Date) {
	idx := nextIndex
	if idx < 0 {
		idx = 0
	}
	for len(dates) < limit {
		d := Occurrence(r, idx)
		if d.After(today) || (r.End != nil && d.After(*r.End)) {
			break
		}
		dates = append(dates, d)
		idx++
	}
	return dates, idx, NextRunOn(r, idx)
}

// Upcoming returns occurrences with index >= nextIndex and from <= date <= to,
// not after End, up to MaxUpcoming dates.
func Upcoming(r Rule, nextIndex int, from, to Date) []Date {
	idx := max(nextIndex, FirstIndexOnOrAfter(r, from), 0)
	var out []Date
	for len(out) < MaxUpcoming {
		d := Occurrence(r, idx)
		if d.After(to) || (r.End != nil && d.After(*r.End)) {
			break
		}
		out = append(out, d)
		idx++
	}
	return out
}
