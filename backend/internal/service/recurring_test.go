package service

import (
	"strings"
	"testing"

	"connectrpc.com/connect/v2"

	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/period"
	"github.com/dusansimic/piggy-bank/backend/internal/recurrence"
)

func TestParseRecurringInput(t *testing.T) {
	ok, err := parseRecurringInput(" Rent ", "", piggybankv1.RecurFreq_RECUR_FREQ_MONTHLY, 2, "2026-01-31", "2026-12-31", nil)
	if err != nil || ok.description != "Rent" || ok.rule.Freq != recurrence.Monthly || ok.rule.Interval != 2 ||
		ok.rule.Start != period.NewDate(2026, 1, 31) || ok.rule.End == nil {
		t.Fatalf("ok = %+v, %v", ok, err)
	}
	bad := []struct {
		name  string
		freq  piggybankv1.RecurFreq
		n     int32
		start string
		end   string
	}{
		{"freq", piggybankv1.RecurFreq_RECUR_FREQ_UNSPECIFIED, 1, "2026-01-01", ""},
		{"interval", piggybankv1.RecurFreq_RECUR_FREQ_DAILY, 0, "2026-01-01", ""},
		{"interval", piggybankv1.RecurFreq_RECUR_FREQ_DAILY, 366, "2026-01-01", ""},
		{"start_on", piggybankv1.RecurFreq_RECUR_FREQ_DAILY, 1, "", ""},
		{"end_on", piggybankv1.RecurFreq_RECUR_FREQ_DAILY, 1, "2026-01-02", "2026-01-01"},
		{"end_on", piggybankv1.RecurFreq_RECUR_FREQ_DAILY, 1, "2026-01-02", "nope"},
	}
	for _, c := range bad {
		_, err := parseRecurringInput("x", "", c.freq, c.n, c.start, c.end, nil)
		if code(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), c.name) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}
