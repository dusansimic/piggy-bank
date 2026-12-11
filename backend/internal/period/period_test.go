package period_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/dusansimic/piggy-bank/backend/internal/period"
)

func d(s string) period.Date {
	v, err := period.ParseDate(s)
	if err != nil {
		panic(err)
	}
	return v
}

func TestRange(t *testing.T) {
	tests := []struct {
		name       string
		kind       period.Kind
		today      string
		ws         time.Weekday
		rolling    int
		start, end string
	}{
		// 2026-12-11 is a Friday.
		{"week monday", period.Week, "2026-12-11", time.Monday, 0, "2026-12-07", "2026-12-14"},
		{"week sunday", period.Week, "2026-12-11", time.Sunday, 0, "2026-12-06", "2026-12-13"},
		{"week monday on monday", period.Week, "2026-12-07", time.Monday, 0, "2026-12-07", "2026-12-14"},
		{"week monday on sunday", period.Week, "2026-12-13", time.Monday, 0, "2026-12-07", "2026-12-14"},
		{"week sunday on sunday", period.Week, "2026-12-06", time.Sunday, 0, "2026-12-06", "2026-12-13"},
		{"week across year", period.Week, "2027-01-01", time.Monday, 0, "2026-12-28", "2027-01-04"},
		{"month", period.Month, "2026-02-15", time.Monday, 0, "2026-02-01", "2026-03-01"},
		{"month december", period.Month, "2026-12-31", time.Monday, 0, "2026-12-01", "2027-01-01"},
		{"month first day", period.Month, "2026-01-01", time.Monday, 0, "2026-01-01", "2026-02-01"},
		{"year", period.Year, "2028-02-29", time.Monday, 0, "2028-01-01", "2029-01-01"},
		{"year last day", period.Year, "2026-12-31", time.Monday, 0, "2026-01-01", "2027-01-01"},
		{"rolling 1", period.RollingDays, "2026-03-01", time.Monday, 1, "2026-03-01", "2026-03-02"},
		{"rolling 30", period.RollingDays, "2026-03-01", time.Monday, 30, "2026-01-31", "2026-03-02"},
	}
	for _, tt := range tests {
		s, e, err := period.Range(tt.kind, d(tt.today), tt.ws, tt.rolling)
		if err != nil || s != d(tt.start) || e != d(tt.end) {
			t.Errorf("%s: got %v..%v, %v; want %s..%s", tt.name, s, e, err, tt.start, tt.end)
		}
	}
}

func TestRangeInvalid(t *testing.T) {
	if _, _, err := period.Range(period.RollingDays, d("2026-01-01"), time.Monday, 0); err == nil {
		t.Error("rolling 0 should fail")
	}
	if _, _, err := period.Range("decade", d("2026-01-01"), time.Monday, 0); err == nil {
		t.Error("unknown kind should fail")
	}
}

func TestToday(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)
	bel, err := time.LoadLocation("Europe/Belgrade")
	if err != nil {
		t.Skip("no tzdata")
	}
	if got := period.Today(now, bel); got != d("2027-01-01") {
		t.Errorf("Belgrade = %v", got)
	}
	if got := period.Today(now, nil); got != d("2026-12-31") {
		t.Errorf("nil tz = %v", got)
	}
}

func TestDate(t *testing.T) {
	for _, bad := range []string{"", "2026-1-01", "2026-02-30", "26-01-01", "2026/01/01", "abcdefghij"} {
		if _, err := period.ParseDate(bad); err == nil {
			t.Errorf("ParseDate(%q) should fail", bad)
		}
	}
	a, b := d("2026-02-28"), d("2026-03-01")
	if a.AddDays(1) != d("2026-03-01") || b.AddDays(-1) != a {
		t.Error("AddDays")
	}
	if !a.Before(b) || !b.After(a) || a.Compare(a) != 0 || b.Compare(a) != 1 ||
		d("2025-12-31").Compare(a) != -1 || d("2026-02-27").Compare(a) != -1 || d("2026-04-01").Compare(a) != 1 {
		t.Error("compare")
	}
	if a.String() != "2026-02-28" || a.Weekday() != time.Saturday {
		t.Error("string/weekday")
	}
	valid := []period.Date{{2026, 1, 1}}
	for _, v := range valid {
		if !v.IsValid() {
			t.Error(v)
		}
	}
	for _, v := range []period.Date{{}, {2026, 13, 1}, {2026, 2, 29}, {10000, 1, 1}, {2026, 1, 0}, {2026, 0, 1}} {
		if v.IsValid() {
			t.Errorf("%v should be invalid", v)
		}
	}
	if !(period.Date{Year: 2028, Month: 2, Day: 29}).IsValid() || period.NewDate(2026, 1, 2) != d("2026-01-02") {
		t.Error("leap/new")
	}
	var x struct{ D period.Date }
	if err := json.Unmarshal([]byte(`{"D":"2026-05-06"}`), &x); err != nil || x.D != d("2026-05-06") {
		t.Errorf("unmarshal %v %v", x, err)
	}
	out, _ := json.Marshal(x)
	if string(out) != `{"D":"2026-05-06"}` {
		t.Errorf("marshal %s", out)
	}
	if json.Unmarshal([]byte(`{"D":"nope"}`), &x) == nil {
		t.Error("bad json")
	}
}
