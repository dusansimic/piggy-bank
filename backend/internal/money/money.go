// Package money handles amounts stored as integer minor units (cents, para).
// It never uses floating point numbers.
package money

import (
	"errors"
	"fmt"
	"strings"
)

const (
	// MaxAmount is the largest allowed absolute amount, in minor units.
	MaxAmount int64 = 1_000_000_000_000
	// MaxWeight is the largest allowed ratio weight.
	MaxWeight int64 = 1_000_000
	// MaxMinorUnits is the largest supported currency exponent.
	MaxMinorUnits = 9
)

var (
	// ErrSyntax means the text is not a valid decimal number.
	ErrSyntax = errors.New("money: invalid number")
	// ErrTooManyDecimals means the text has more decimals than the currency allows.
	ErrTooManyDecimals = errors.New("money: too many decimal places")
	// ErrOutOfRange means the absolute amount is larger than MaxAmount.
	ErrOutOfRange = errors.New("money: amount out of range")
	// ErrMinorUnits means the currency exponent is not supported.
	ErrMinorUnits = errors.New("money: unsupported minor units")
)

// Currency describes the code and exponent (number of decimals) of a currency.
type Currency struct {
	Code       string
	MinorUnits int
}

// Parse converts text to minor units using the currency exponent.
func (c Currency) Parse(s string) (int64, error) { return Parse(s, c.MinorUnits) }

// Format converts minor units to plain text using the currency exponent.
func (c Currency) Format(amount int64) string { return Format(amount, c.MinorUnits) }

// CheckAmount returns ErrOutOfRange when |amount| is larger than MaxAmount.
func CheckAmount(amount int64) error {
	if amount > MaxAmount || amount < -MaxAmount {
		return ErrOutOfRange
	}
	return nil
}

// Parse converts a decimal string to minor units. It accepts "," or "." as
// the decimal mark and an optional leading "+" or "-". It does not accept
// thousands separators, exponents or spaces inside the number.
func Parse(s string, minorUnits int) (int64, error) {
	if minorUnits < 0 || minorUnits > MaxMinorUnits {
		return 0, ErrMinorUnits
	}
	s = strings.TrimSpace(s)
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	intPart, fracPart := s, ""
	if i := strings.IndexAny(s, ".,"); i >= 0 {
		intPart, fracPart = s[:i], s[i+1:]
		if fracPart == "" {
			return 0, ErrSyntax
		}
	}
	if intPart == "" || !digitsOnly(intPart) || !digitsOnly(fracPart) {
		return 0, ErrSyntax
	}
	if len(fracPart) > minorUnits {
		return 0, ErrTooManyDecimals
	}
	fracPart += strings.Repeat("0", minorUnits-len(fracPart))

	var v int64
	for _, r := range intPart + fracPart {
		v = v*10 + int64(r-'0')
		if v > MaxAmount {
			return 0, ErrOutOfRange
		}
	}
	if neg {
		v = -v
	}
	return v, nil
}

func digitsOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// Format converts minor units to plain text, for example 1234 with 2 minor
// units gives "12.34". It uses "." and has no grouping. Negative amounts get
// a leading "-".
func Format(amount int64, minorUnits int) string {
	u := uint64(amount) //nolint:gosec // two-complement trick handles MinInt64
	sign := ""
	if amount < 0 {
		u = -u
		sign = "-"
	}
	if minorUnits <= 0 {
		return fmt.Sprintf("%s%d", sign, u)
	}
	digits := fmt.Sprintf("%d", u)
	if len(digits) <= minorUnits {
		digits = strings.Repeat("0", minorUnits-len(digits)+1) + digits
	}
	cut := len(digits) - minorUnits
	return sign + digits[:cut] + "." + digits[cut:]
}
