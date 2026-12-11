package recurrence_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dusansimic/piggy-bank/backend/internal/period"
	"github.com/dusansimic/piggy-bank/backend/internal/recurrence"
)

type date = period.Date

func d(s string) date {
	v, err := period.ParseDate(s)
	if err != nil {
		panic(err)
	}
	return v
}

func ptr(s string) *date { v := d(s); return &v }

type tcase struct {
	Name     string   `json:"name"`
	Freq     string   `json:"freq"`
	Interval int      `json:"interval"`
	Start    date     `json:"start"`
	End      *date    `json:"end"`
	Count    int      `json:"count"`
	Expected []string `json:"expected"`
}

func repoFile(t *testing.T, rel string) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		p := filepath.Join(dir, rel)
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("%s not found", rel)
		}
		dir = parent
	}
}

func TestSharedCases(t *testing.T) {
	raw, err := os.ReadFile(repoFile(t, "testdata/recurrence_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []tcase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 12 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			r := recurrence.Rule{Freq: recurrence.Freq(c.Freq), Interval: c.Interval, Start: c.Start, End: c.End}
			if err := r.Validate(); err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for i := 0; i < c.Count; i++ {
				o := recurrence.NextRunOn(r, i)
				if o == nil {
					break
				}
				got = append(got, o.String())
			}
			if !reflect.DeepEqual(got, c.Expected) {
				t.Errorf("got %v want %v", got, c.Expected)
			}
			// Index lookup agrees with the table.
			for i, s := range c.Expected {
				if idx := recurrence.FirstIndexOnOrAfter(r, d(s)); idx != i {
					t.Errorf("FirstIndexOnOrAfter(%s) = %d want %d", s, idx, i)
				}
			}
		})
	}
}

func TestValidate(t *testing.T) {
	ok := recurrence.Rule{Freq: recurrence.Monthly, Interval: 1, Start: d("2026-01-31")}
	tests := []struct {
		name string
		mod  func(r *recurrence.Rule)
		err  error
	}{
		{"ok", func(*recurrence.Rule) {}, nil},
		{"freq", func(r *recurrence.Rule) { r.Freq = "hourly" }, recurrence.ErrInvalidFreq},
		{"interval 0", func(r *recurrence.Rule) { r.Interval = 0 }, recurrence.ErrInvalidInterval},
		{"interval 366", func(r *recurrence.Rule) { r.Interval = 366 }, recurrence.ErrInvalidInterval},
		{"interval 365", func(r *recurrence.Rule) { r.Interval = 365 }, nil},
		{"start", func(r *recurrence.Rule) { r.Start = date{} }, recurrence.ErrInvalidStart},
		{"end before", func(r *recurrence.Rule) { r.End = ptr("2026-01-30") }, recurrence.ErrInvalidEnd},
		{"end invalid", func(r *recurrence.Rule) { r.End = &date{} }, recurrence.ErrInvalidEnd},
		{"end same day", func(r *recurrence.Rule) { r.End = ptr("2026-01-31") }, nil},
	}
	for _, tt := range tests {
		r := ok
		tt.mod(&r)
		if err := r.Validate(); !errors.Is(err, tt.err) {
			t.Errorf("%s: %v want %v", tt.name, err, tt.err)
		}
	}
}

func TestDue(t *testing.T) {
	daily := recurrence.Rule{Freq: recurrence.Daily, Interval: 1, Start: d("2026-01-01")}

	got, next, run := recurrence.Due(daily, 0, d("2026-01-03"), 400)
	if !reflect.DeepEqual(got, []date{d("2026-01-01"), d("2026-01-02"), d("2026-01-03")}) || next != 3 || *run != d("2026-01-04") {
		t.Errorf("catch up: %v %d %v", got, next, run)
	}

	got, next, run = recurrence.Due(daily, 3, d("2026-01-03"), 400)
	if len(got) != 0 || next != 3 || *run != d("2026-01-04") {
		t.Errorf("not due: %v %d %v", got, next, run)
	}

	got, next, run = recurrence.Due(daily, 0, d("2030-01-01"), 400)
	if len(got) != 400 || next != 400 || *run != daily.Start.AddDays(400) {
		t.Errorf("cap: %d %d %v", len(got), next, run)
	}

	got, next, _ = recurrence.Due(daily, 0, d("2030-01-01"), 0)
	if len(got) != 0 || next != 0 {
		t.Errorf("limit 0: %v %d", got, next)
	}

	got, next, _ = recurrence.Due(daily, -5, d("2026-01-01"), 10)
	if len(got) != 1 || next != 1 {
		t.Errorf("negative index: %v %d", got, next)
	}

	ended := daily
	ended.End = ptr("2026-01-02")
	got, next, run = recurrence.Due(ended, 0, d("2026-02-01"), 400)
	if len(got) != 2 || next != 2 || run != nil {
		t.Errorf("end: %v %d %v", got, next, run)
	}
}

func TestUpcoming(t *testing.T) {
	r := recurrence.Rule{Freq: recurrence.Weekly, Interval: 2, Start: d("2026-03-01")}
	got := recurrence.Upcoming(r, 0, d("2026-03-10"), d("2026-04-30"))
	want := []date{d("2026-03-15"), d("2026-03-29"), d("2026-04-12"), d("2026-04-26")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	// nextIndex later than the first index in range wins.
	got = recurrence.Upcoming(r, 3, d("2026-03-01"), d("2026-04-30"))
	if !reflect.DeepEqual(got, want[2:]) {
		t.Errorf("nextIndex: %v", got)
	}
	r.End = ptr("2026-03-29")
	got = recurrence.Upcoming(r, 0, d("2026-03-01"), d("2026-12-31"))
	if len(got) != 3 {
		t.Errorf("end: %v", got)
	}
	daily := recurrence.Rule{Freq: recurrence.Daily, Interval: 1, Start: d("2026-01-01")}
	if n := len(recurrence.Upcoming(daily, 0, d("2026-01-01"), d("2040-01-01"))); n != recurrence.MaxUpcoming {
		t.Errorf("cap: %d", n)
	}
}

func TestFirstIndexProperty(t *testing.T) {
	rules := []recurrence.Rule{
		{Freq: recurrence.Daily, Interval: 3, Start: d("2026-02-25")},
		{Freq: recurrence.Weekly, Interval: 2, Start: d("2026-03-01")},
		{Freq: recurrence.Monthly, Interval: 1, Start: d("2027-01-31")},
		{Freq: recurrence.Monthly, Interval: 5, Start: d("2026-08-30")},
		{Freq: recurrence.Yearly, Interval: 1, Start: d("2024-02-29")},
		{Freq: recurrence.Yearly, Interval: 3, Start: d("2025-12-31")},
	}
	for _, r := range rules {
		for day := d("2020-01-01"); day.Before(d("2036-01-01")); day = day.AddDays(7) {
			n := recurrence.FirstIndexOnOrAfter(r, day)
			if recurrence.Occurrence(r, n).Before(day) || (n > 0 && !recurrence.Occurrence(r, n-1).Before(day)) {
				t.Fatalf("%v %v: index %d wrong", r, day, n)
			}
		}
	}
}
