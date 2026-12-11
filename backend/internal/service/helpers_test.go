package service

import (
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/allocation"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/money"
	"github.com/dusansimic/piggy-bank/backend/internal/period"
)

func code(err error) connect.Code { return connect.CodeOf(err) }

func TestPageTokenRoundTrip(t *testing.T) {
	id := uuid.MustParse("0197e1c0-0000-7000-8000-000000000001")
	d := pgDate(period.NewDate(2026, 3, 11))
	tok := encodePageToken(d, id)
	if _, err := base64.RawURLEncoding.DecodeString(tok); err != nil {
		t.Fatalf("token is not base64url: %v", err)
	}
	cur, err := decodePageToken(tok)
	if err != nil || dateString(cur.Date) != "2026-03-11" || cur.ID.UUID != id || !cur.ID.Valid {
		t.Fatalf("decoded = %+v, %v", cur, err)
	}
	empty, err := decodePageToken("")
	if err != nil || empty.Date.Valid || empty.ID.Valid {
		t.Fatalf("empty token = %+v, %v", empty, err)
	}
}

func TestPageTokenRejectsGarbage(t *testing.T) {
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for _, tok := range []string{
		"!!!", "abc", enc("no-separator"), enc("2026-13-01|" + uuid.NewString()), enc("2026-03-11|nope"),
		enc("|"), enc("2026-03-11|"),
	} {
		_, err := decodePageToken(tok)
		if code(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "page_token") {
			t.Errorf("decodePageToken(%q) = %v", tok, err)
		}
	}
}

func TestPageSize(t *testing.T) {
	for in, want := range map[int32]int32{0: 50, 1: 1, 200: 200} {
		if got, err := pageSize(in); err != nil || got != want {
			t.Errorf("pageSize(%d) = %d, %v", in, got, err)
		}
	}
	for _, in := range []int32{-1, 201} {
		if _, err := pageSize(in); code(err) != connect.CodeInvalidArgument {
			t.Errorf("pageSize(%d) = %v", in, err)
		}
	}
}

func TestParseDate(t *testing.T) {
	if d, err := parseDate("f", "2028-02-29"); err != nil || d.String() != "2028-02-29" {
		t.Fatalf("leap day: %v %v", d, err)
	}
	for _, s := range []string{"", "2026-02-29", "2026-1-1", "26-01-01", "2026/01/01", " 2026-01-01", "0000-01-01"} {
		err := func() error { _, err := parseDate("occurred_on", s); return err }()
		if code(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "occurred_on") {
			t.Errorf("parseDate(%q) = %v", s, err)
		}
	}
	def := period.NewDate(2026, 5, 5)
	if d, err := dateOrDefault("f", "", def); err != nil || d != def {
		t.Fatalf("default = %v %v", d, err)
	}
	if _, _, err := dateRange("from_on", "2026-03-05", "to_on", "2026-03-01"); code(err) != connect.CodeInvalidArgument {
		t.Fatalf("reversed range = %v", err)
	}
	f, to, err := dateRange("from_on", "", "to_on", "2026-03-01")
	if err != nil || f.Valid || !to.Valid {
		t.Fatalf("open range = %v %v %v", f, to, err)
	}
	if dateString(pgtype.Date{}) != "" {
		t.Fatal("NULL date must give an empty string")
	}
}

func TestTextValidation(t *testing.T) {
	if v, err := requireText("name", "  Food  ", 100); err != nil || v != "Food" {
		t.Fatalf("trim = %q %v", v, err)
	}
	if _, err := requireText("name", "   ", 100); code(err) != connect.CodeInvalidArgument {
		t.Fatalf("blank = %v", err)
	}
	// Length counts characters, not bytes.
	if _, err := requireText("name", strings.Repeat("č", 100), 100); err != nil {
		t.Fatalf("100 runes = %v", err)
	}
	if _, err := requireText("name", strings.Repeat("č", 101), 100); code(err) != connect.CodeInvalidArgument {
		t.Fatalf("101 runes = %v", err)
	}
	if v, err := optionalText("note", "", 10); err != nil || v != "" {
		t.Fatalf("optional empty = %q %v", v, err)
	}
	if _, err := optionalText("note", strings.Repeat("x", 11), 10); code(err) != connect.CodeInvalidArgument {
		t.Fatalf("optional long = %v", err)
	}
}

func TestAmountValidation(t *testing.T) {
	for _, ok := range []int64{1, money.MaxAmount} {
		if err := checkPositiveAmount("a", ok); err != nil {
			t.Errorf("%d: %v", ok, err)
		}
	}
	for _, bad := range []int64{0, -1, money.MaxAmount + 1} {
		if err := checkPositiveAmount("a", bad); code(err) != connect.CodeInvalidArgument {
			t.Errorf("%d: %v", bad, err)
		}
	}
}

func TestParseUUIDFields(t *testing.T) {
	if _, err := parseUUID("account_id", "nope"); code(err) != connect.CodeInvalidArgument || !strings.HasPrefix(err.Error(), "invalid_argument: account_id") {
		t.Fatalf("bad uuid = %v", err)
	}
	if v, err := optionalUUID("x", ""); err != nil || v.Valid {
		t.Fatalf("optional empty = %v %v", v, err)
	}
	if v, err := optionalUUID("x", uuid.NewString()); err != nil || !v.Valid {
		t.Fatalf("optional set = %v %v", v, err)
	}
}

func TestUniqueViolationMatching(t *testing.T) {
	err := &pgconn.PgError{Code: "23505", ConstraintName: accountNameKey}
	if !isUniqueViolation(err, accountNameKey) || isUniqueViolation(err, envelopeNameKey) || isUniqueViolation(nil, accountNameKey) {
		t.Fatal("isUniqueViolation")
	}
	if !isForeignKeyViolation(&pgconn.PgError{Code: "23503"}) || isForeignKeyViolation(err) {
		t.Fatal("isForeignKeyViolation")
	}
}

func TestRuleRoundTrip(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	raw, err := marshalRule([]allocItem{{EnvelopeID: a, Fixed: 4000}, {EnvelopeID: b, Weight: 2500}})
	if err != nil {
		t.Fatal(err)
	}
	items := ruleToProto(raw)
	if len(items) != 2 || items[0].GetEnvelopeId() != a.String() || items[0].GetFixedMinor() != 4000 || items[1].GetRatioWeight() != 2500 {
		t.Fatalf("items = %v", items)
	}
	if got := ruleToProto([]byte("not json")); got != nil {
		t.Fatalf("bad rule = %v", got)
	}
}

func TestCheckRule(t *testing.T) {
	ok := []itemRule{{Fixed: 1, Set: true}, {Fixed: money.MaxAmount, Set: true}, {Weight: 1, Set: true}, {Weight: money.MaxWeight, Set: true}}
	for _, r := range ok {
		if err := checkRule("items[0]", r); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	bad := []itemRule{{}, {Fixed: -1, Set: true}, {Fixed: money.MaxAmount + 1, Set: true}, {Weight: 0, Set: true}, {Weight: money.MaxWeight + 1, Set: true}}
	for _, r := range bad {
		err := checkRule("items[3]", r)
		if code(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "items[3]") {
			t.Errorf("%+v: %v", r, err)
		}
	}
	if r := ruleOf(&piggybankv1.AllocationItem{}); r.Set {
		t.Error("empty oneof must not be set")
	}
}

func TestPreviewLines(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	cur := money.Currency{Code: "EUR", MinorUnits: 2}
	amts := func(l []allocation.Line[uuid.UUID]) []int64 {
		out := make([]int64, len(l))
		for i, x := range l {
			out[i] = x.Amount
		}
		return out
	}
	eq := slices.Equal[[]int64]

	lines, fixed, un, err := previewLines(1000, []allocItem{{EnvelopeID: a, Fixed: 400}, {EnvelopeID: b, Weight: 1}, {EnvelopeID: c, Weight: 1}}, cur)
	if err != nil || fixed != 400 || un != 0 || !eq(amts(lines), []int64{400, 300, 300}) {
		t.Fatalf("normal: %v %d %d %v", amts(lines), fixed, un, err)
	}
	lines, fixed, un, err = previewLines(1000, []allocItem{{EnvelopeID: a, Fixed: 1500}, {EnvelopeID: b, Weight: 1}}, cur)
	if err != nil || fixed != 1500 || un != 0 || !eq(amts(lines), []int64{1500, 0}) {
		t.Fatalf("over: %v %d %d %v", amts(lines), fixed, un, err)
	}
	lines, fixed, un, err = previewLines(1000, []allocItem{{EnvelopeID: a, Fixed: 400}}, cur)
	if err != nil || fixed != 400 || un != 600 || !eq(amts(lines), []int64{400}) {
		t.Fatalf("no ratio: %v %d %d %v", amts(lines), fixed, un, err)
	}
	if lines, _, un, err = previewLines(1000, nil, cur); err != nil || len(lines) != 0 || un != 1000 {
		t.Fatalf("empty: %v %d %v", lines, un, err)
	}
}

func TestMapAllocationError(t *testing.T) {
	cur := money.Currency{Code: "RSD", MinorUnits: 2}
	cases := map[string]error{
		"unallocated remainder 6.00 RSD": allocation.ErrUnallocatedRemainder{Remainder: 600},
		"fixed amounts exceed total":     allocation.ErrFixedExceedsTotal,
		"at least one item":              allocation.ErrNoItems,
		"more than one item":             allocation.ErrDuplicateEnvelope,
		"out of range":                   allocation.ErrAmountOutOfRange,
		"weights":                        allocation.ErrWeightOutOfRange,
		"invalid amount or weight":       allocation.ErrInvalidValue,
	}
	for want, in := range cases {
		err := mapAllocationError(in, cur)
		if code(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), want) {
			t.Errorf("%v -> %v, want %q", in, err, want)
		}
	}
	if err := mapAllocationError(errors.New("boom"), cur); code(err) == connect.CodeInvalidArgument {
		t.Errorf("unknown errors must not become InvalidArgument: %v", err)
	}
}

func TestSubtotalsAndExpenseConversion(t *testing.T) {
	e1, e2, e3 := uuid.New(), uuid.New(), uuid.New()
	acc1, acc2 := uuid.New(), uuid.New()
	exp := sqlc.Expense{ID: uuid.New(), OccurredOn: pgDate(period.NewDate(2026, 3, 1)), Description: "d"}
	lines := []sqlc.ListExpenseLinesRow{
		{EnvelopeID: e1, AccountID: acc1, AmountMinor: 1250, CurrencyCode: "RSD"},
		{EnvelopeID: e2, AccountID: acc1, AmountMinor: 500, CurrencyCode: "RSD"},
		{EnvelopeID: e3, AccountID: acc2, AmountMinor: 99, CurrencyCode: "EUR"},
	}
	out := expenseToProto(exp, lines)
	subs := out.GetSubtotals()
	if len(subs) != 2 || subs[0].GetCurrencyCode() != "EUR" || subs[0].GetAmountMinor() != 99 || subs[1].GetCurrencyCode() != "RSD" || subs[1].GetAmountMinor() != 1750 {
		t.Fatalf("subtotals = %v", subs)
	}
	if out.GetRecurringExpenseId() != "" || out.GetOccurrenceOn() != "" || len(out.GetLines()) != 3 || out.GetLines()[0].GetEnvelopeId() != e1.String() {
		t.Fatalf("expense = %v", out)
	}
	exp.RecurringExpenseID = uuid.NullUUID{UUID: acc1, Valid: true}
	exp.OccurrenceOn = pgDate(period.NewDate(2026, 3, 1))
	if out := expenseToProto(exp, nil); out.GetRecurringExpenseId() != acc1.String() || out.GetOccurrenceOn() != "2026-03-01" || len(out.GetSubtotals()) != 0 {
		t.Fatalf("recurring expense = %v", out)
	}
	grouped := groupExpenseLines([]sqlc.ListExpenseLinesRow{{ExpenseID: uuid.NullUUID{UUID: e1, Valid: true}, Position: 0}, {ExpenseID: uuid.NullUUID{UUID: e1, Valid: true}, Position: 1}, {ExpenseID: uuid.NullUUID{UUID: e2, Valid: true}}})
	if len(grouped[e1]) != 2 || len(grouped[e2]) != 1 {
		t.Fatalf("grouped = %v", grouped)
	}
}

func TestDraftAmounts(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	got := draftAmounts([]*piggybankv1.ExpenseLine{
		{EnvelopeId: a.String(), AmountMinor: 100},
		{EnvelopeId: a.String(), AmountMinor: 50},
		{EnvelopeId: b.String(), AmountMinor: 0},
		{EnvelopeId: b.String(), AmountMinor: -5},
		{EnvelopeId: "bad", AmountMinor: 5},
		{EnvelopeId: b.String(), AmountMinor: money.MaxAmount + 1},
	})
	if len(got) != 1 || got[a] != 150 {
		t.Fatalf("draft = %v", got)
	}
}

func TestInRange(t *testing.T) {
	d := func(day int) pgtype.Date { return pgDate(period.NewDate(2026, 3, day)) }
	if !inRange(d(5), d(5), d(8)) || !inRange(d(7), d(5), d(8)) || inRange(d(8), d(5), d(8)) || inRange(d(4), d(5), d(8)) || inRange(pgtype.Date{}, d(5), d(8)) {
		t.Fatal("inRange")
	}
}

func TestArchiveReason(t *testing.T) {
	cur := money.Currency{Code: "EUR", MinorUnits: 2}
	if got := archiveReason("Food", -1250, 0, cur); !strings.Contains(got, `"Food"`) || !strings.Contains(got, "-12.50 EUR") {
		t.Fatal(got)
	}
	if got := archiveReason("Food", 0, 2, cur); !strings.Contains(got, "2 active recurring") {
		t.Fatal(got)
	}
}

func TestValidateEnvelopeNames(t *testing.T) {
	if got, err := validateEnvelopeNames([]string{" A ", "B"}); err != nil || got[0] != "A" {
		t.Fatalf("names = %v %v", got, err)
	}
	if _, err := validateEnvelopeNames([]string{"A", "B", "A"}); code(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "envelope_names[2]") {
		t.Fatalf("dup = %v", err)
	}
	if _, err := validateEnvelopeNames(make([]string, maxOpeningNames+1)); code(err) != connect.CodeInvalidArgument {
		t.Fatalf("too many = %v", err)
	}
}

func TestParseColor(t *testing.T) {
	if c, err := parseColor(""); err != nil || c != "slate" {
		t.Fatalf("default = %q %v", c, err)
	}
	for _, bad := range []string{"Red", "a b", "1x", strings.Repeat("a", 33)} {
		if _, err := parseColor(bad); code(err) != connect.CodeInvalidArgument {
			t.Errorf("parseColor(%q) = %v", bad, err)
		}
	}
}
