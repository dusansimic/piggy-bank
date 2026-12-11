package money_test

import (
	"errors"
	"testing"

	"github.com/dusansimic/piggy-bank/backend/internal/money"
)

func TestParse(t *testing.T) {
	tests := []struct {
		in   string
		mu   int
		want int64
		err  error
	}{
		{"12.34", 2, 1234, nil},
		{"12,34", 2, 1234, nil},
		{"12", 2, 1200, nil},
		{"12.3", 2, 1230, nil},
		{"0.05", 2, 5, nil},
		{" 7.50 ", 2, 750, nil},
		{"-12.34", 2, -1234, nil},
		{"+12.34", 2, 1234, nil},
		{"-0", 2, 0, nil},
		{"500", 0, 500, nil},
		{"1.234", 3, 1234, nil},
		{"-0,001", 3, -1, nil},
		{"10000000000.00", 2, 1_000_000_000_000, nil},
		{"10000000000.01", 2, 0, money.ErrOutOfRange},
		{"99999999999999999999", 0, 0, money.ErrOutOfRange},
		{"1.234", 2, 0, money.ErrTooManyDecimals},
		{"1.5", 0, 0, money.ErrTooManyDecimals},
		{"", 2, 0, money.ErrSyntax},
		{"-", 2, 0, money.ErrSyntax},
		{"abc", 2, 0, money.ErrSyntax},
		{"1.2.3", 2, 0, money.ErrSyntax},
		{"1,2,3", 2, 0, money.ErrSyntax},
		{"1 000", 2, 0, money.ErrSyntax},
		{"1e3", 2, 0, money.ErrSyntax},
		{"12.", 2, 0, money.ErrSyntax},
		{".5", 2, 0, money.ErrSyntax},
		{"--1", 2, 0, money.ErrSyntax},
		{"1", -1, 0, money.ErrMinorUnits},
		{"1", 10, 0, money.ErrMinorUnits},
	}
	for _, tt := range tests {
		got, err := money.Parse(tt.in, tt.mu)
		if !errors.Is(err, tt.err) || got != tt.want {
			t.Errorf("Parse(%q,%d) = %d, %v; want %d, %v", tt.in, tt.mu, got, err, tt.want, tt.err)
		}
	}
}

func TestFormat(t *testing.T) {
	tests := []struct {
		in   int64
		mu   int
		want string
	}{
		{1234, 2, "12.34"},
		{5, 2, "0.05"},
		{0, 2, "0.00"},
		{-1234, 2, "-12.34"},
		{-5, 2, "-0.05"},
		{500, 0, "500"},
		{-500, 0, "-500"},
		{1234, 3, "1.234"},
		{-1, 3, "-0.001"},
		{1_000_000_000_000, 2, "10000000000.00"},
		{-1 << 63, 0, "-9223372036854775808"},
	}
	for _, tt := range tests {
		if got := money.Format(tt.in, tt.mu); got != tt.want {
			t.Errorf("Format(%d,%d) = %q; want %q", tt.in, tt.mu, got, tt.want)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	for _, mu := range []int{0, 2, 3} {
		for _, v := range []int64{0, 1, -1, 99, 100, 123456789, -987654321, money.MaxAmount, -money.MaxAmount} {
			got, err := money.Parse(money.Format(v, mu), mu)
			if err != nil || got != v {
				t.Errorf("round trip %d/%d = %d, %v", v, mu, got, err)
			}
		}
	}
}

func TestCurrencyAndCheck(t *testing.T) {
	kwd := money.Currency{Code: "KWD", MinorUnits: 3}
	v, err := kwd.Parse("1,5")
	if err != nil || v != 1500 || kwd.Format(v) != "1.500" {
		t.Errorf("KWD = %d, %v, %q", v, err, kwd.Format(v))
	}
	if money.CheckAmount(money.MaxAmount) != nil || money.CheckAmount(-money.MaxAmount) != nil {
		t.Error("max amount should pass")
	}
	if !errors.Is(money.CheckAmount(money.MaxAmount+1), money.ErrOutOfRange) ||
		!errors.Is(money.CheckAmount(-money.MaxAmount-1), money.ErrOutOfRange) {
		t.Error("over max should fail")
	}
}
