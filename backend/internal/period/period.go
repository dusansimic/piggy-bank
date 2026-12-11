package period

import (
	"errors"
	"time"
)

// Kind is the kind of a limit period.
type Kind string

// Limit period kinds.
const (
	Week        Kind = "week"
	Month       Kind = "month"
	Year        Kind = "year"
	RollingDays Kind = "rolling_days"
)

// ErrInvalid means the period kind or its rolling day count is invalid.
var ErrInvalid = errors.New("period: invalid kind or rolling days")

// Range returns the period that contains today as [start, endExclusive).
// Week starts on weekStart. Month and year are calendar periods.
// RollingDays covers the last rollingDays days up to and including today.
// rollingDays is used only for RollingDays and must be at least 1.
func Range(kind Kind, today Date, weekStart time.Weekday, rollingDays int) (start, endExclusive Date, err error) {
	switch kind {
	case Week:
		back := (int(today.Weekday()) - int(weekStart) + 7) % 7
		start = today.AddDays(-back)
		return start, start.AddDays(7), nil
	case Month:
		return Date{today.Year, today.Month, 1}, Date{today.Year, today.Month + 1, 1}.normalize(), nil
	case Year:
		return Date{today.Year, time.January, 1}, Date{today.Year + 1, time.January, 1}, nil
	case RollingDays:
		if rollingDays < 1 {
			return Date{}, Date{}, ErrInvalid
		}
		endExclusive = today.AddDays(1)
		return endExclusive.AddDays(-rollingDays), endExclusive, nil
	}
	return Date{}, Date{}, ErrInvalid
}

func (d Date) normalize() Date { return FromTime(d.Time()) }
