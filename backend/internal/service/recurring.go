package service

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
	"github.com/dusansimic/piggy-bank/backend/internal/period"
	"github.com/dusansimic/piggy-bank/backend/internal/recurrence"
)

const maxUpcomingDays = 90

// RecurringExpenseService implements piggybankv1connect.RecurringExpenseServiceHandler.
type RecurringExpenseService struct {
	piggybankv1connect.UnimplementedRecurringExpenseServiceHandler

	store *db.Store
	clock Clock
}

// NewRecurringExpenseService returns the RecurringExpenseService.
func NewRecurringExpenseService(store *db.Store, clock Clock) *RecurringExpenseService {
	return &RecurringExpenseService{store: store, clock: clock}
}

// RuleOf builds the recurrence rule of the stored schedule fields.
func RuleOf(freq sqlc.RecurFreq, interval int32, start, end pgtype.Date) recurrence.Rule {
	r := recurrence.Rule{
		Freq:     recurrence.Freq(freq),
		Interval: int(interval),
		Start:    period.FromTime(start.Time),
	}
	if end.Valid {
		e := period.FromTime(end.Time)
		r.End = &e
	}
	return r
}

func ruleOfRow(r sqlc.RecurringExpense) recurrence.Rule {
	return RuleOf(r.Freq, r.IntervalN, r.StartOn, r.EndOn)
}

func pgDatePtr(d *period.Date) pgtype.Date {
	if d == nil {
		return pgtype.Date{}
	}
	return pgDate(*d)
}

// recurringInput is a validated request body of Create / Update.
type recurringInput struct {
	description string
	note        string
	rule        recurrence.Rule
	lines       []ExpenseLineInput
}

func parseRecurringInput(desc, note string, freq piggybankv1.RecurFreq, interval int32, startOn, endOn string, lines []*piggybankv1.ExpenseLine) (recurringInput, error) {
	var in recurringInput
	var err error
	if in.description, err = requireText("description", desc, maxDescriptionLen); err != nil {
		return in, err
	}
	if in.note, err = optionalText("note", note, maxNoteLen); err != nil {
		return in, err
	}
	switch freq {
	case piggybankv1.RecurFreq_RECUR_FREQ_DAILY:
		in.rule.Freq = recurrence.Daily
	case piggybankv1.RecurFreq_RECUR_FREQ_WEEKLY:
		in.rule.Freq = recurrence.Weekly
	case piggybankv1.RecurFreq_RECUR_FREQ_MONTHLY:
		in.rule.Freq = recurrence.Monthly
	case piggybankv1.RecurFreq_RECUR_FREQ_YEARLY:
		in.rule.Freq = recurrence.Yearly
	default:
		return in, InvalidArgument("freq", "must be daily, weekly, monthly or yearly")
	}
	if interval < 1 || interval > recurrence.MaxInterval {
		return in, InvalidArgumentf("interval", "must be between 1 and %d", recurrence.MaxInterval)
	}
	in.rule.Interval = int(interval)
	if in.rule.Start, err = parseDate("start_on", startOn); err != nil {
		return in, err
	}
	if endOn != "" {
		end, err := parseDate("end_on", endOn)
		if err != nil {
			return in, err
		}
		if end.Before(in.rule.Start) {
			return in, InvalidArgument("end_on", "must not be before start_on")
		}
		in.rule.End = &end
	}
	if err := in.rule.Validate(); err != nil {
		return in, InvalidArgument("schedule", err.Error())
	}
	in.lines, err = linesFromProto(lines)
	return in, err
}

// CreateRecurringExpense creates a rule. next_index starts at 0, so a start date in the past
// makes the scheduler create the missed occurrences (catch-up).
func (s *RecurringExpenseService) CreateRecurringExpense(ctx context.Context, req *piggybankv1.CreateRecurringExpenseRequest) (*piggybankv1.CreateRecurringExpenseResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	in, err := parseRecurringInput(req.GetDescription(), req.GetNote(), req.GetFreq(), req.GetInterval(), req.GetStartOn(), req.GetEndOn(), req.GetLines())
	if err != nil {
		return nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return nil, MapError(err)
	}
	var out *piggybankv1.RecurringExpense
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		if err := validateExpenseLines(ctx, q, user.ID, in.lines, nil); err != nil {
			return err
		}
		row, err := q.CreateRecurring(ctx, sqlc.CreateRecurringParams{
			ID: id, UserID: user.ID, Description: in.description, Note: in.note,
			Freq: sqlc.RecurFreq(in.rule.Freq), IntervalN: int32(in.rule.Interval), //nolint:gosec // 1..365
			StartOn: pgDate(in.rule.Start), EndOn: pgDatePtr(in.rule.End),
			NextIndex: 0, NextRunOn: pgDatePtr(recurrence.NextRunOn(in.rule, 0)),
		})
		if err != nil {
			return err
		}
		if err := insertRecurringLines(ctx, q, user.ID, row.ID, in.lines); err != nil {
			return err
		}
		out, err = recurringView(ctx, q, user.ID, row)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.CreateRecurringExpenseResponse{RecurringExpense: out}, nil
}

// UpdateRecurringExpense replaces text, lines and schedule. If a schedule field changes, the next
// occurrence is the first one on or after max(start_on, today): no catch-up. If only end_on
// changes, the position stays and only next_run_on is recomputed.
func (s *RecurringExpenseService) UpdateRecurringExpense(ctx context.Context, req *piggybankv1.UpdateRecurringExpenseRequest) (*piggybankv1.UpdateRecurringExpenseResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("recurring_expense_id", req.GetRecurringExpenseId())
	if err != nil {
		return nil, err
	}
	in, err := parseRecurringInput(req.GetDescription(), req.GetNote(), req.GetFreq(), req.GetInterval(), req.GetStartOn(), req.GetEndOn(), req.GetLines())
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.RecurringExpense
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		cur, err := lockRecurring(ctx, q, user.ID, id)
		if err != nil {
			return err
		}
		if err := validateExpenseLines(ctx, q, user.ID, in.lines, nil); err != nil {
			return err
		}
		old := ruleOfRow(cur)
		idx := int(cur.NextIndex)
		// If only the end moved, the position stays (missed occurrences stay due).
		if old.Freq != in.rule.Freq || old.Interval != in.rule.Interval || old.Start != in.rule.Start {
			idx = recurrence.FirstIndexOnOrAfter(in.rule, maxDate(in.rule.Start, userToday(user, s.clock)))
		}
		row, err := q.UpdateRecurring(ctx, sqlc.UpdateRecurringParams{
			ID: id, UserID: user.ID, Description: in.description, Note: in.note,
			Freq: sqlc.RecurFreq(in.rule.Freq), IntervalN: int32(in.rule.Interval), //nolint:gosec // 1..365
			StartOn: pgDate(in.rule.Start), EndOn: pgDatePtr(in.rule.End),
			NextIndex: int32(idx), NextRunOn: pgDatePtr(recurrence.NextRunOn(in.rule, idx)), //nolint:gosec // small
		})
		if err != nil {
			return err
		}
		if err := q.DeleteRecurringLines(ctx, sqlc.DeleteRecurringLinesParams{RecurringExpenseID: id, UserID: user.ID}); err != nil {
			return err
		}
		if err := insertRecurringLines(ctx, q, user.ID, id, in.lines); err != nil {
			return err
		}
		out, err = recurringView(ctx, q, user.ID, row)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.UpdateRecurringExpenseResponse{RecurringExpense: out}, nil
}

func maxDate(a, b period.Date) period.Date {
	if a.After(b) {
		return a
	}
	return b
}

// DeleteRecurringExpense deletes a rule. Generated expenses stay (their link is set to NULL).
func (s *RecurringExpenseService) DeleteRecurringExpense(ctx context.Context, req *piggybankv1.DeleteRecurringExpenseRequest) (*piggybankv1.DeleteRecurringExpenseResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("recurring_expense_id", req.GetRecurringExpenseId())
	if err != nil {
		return nil, err
	}
	n, err := s.store.DeleteRecurring(ctx, sqlc.DeleteRecurringParams{ID: id, UserID: user.ID})
	if err != nil {
		return nil, MapError(err)
	}
	if n == 0 {
		return nil, NotFound("recurring expense")
	}
	return &piggybankv1.DeleteRecurringExpenseResponse{}, nil
}

// GetRecurringExpense returns one rule.
func (s *RecurringExpenseService) GetRecurringExpense(ctx context.Context, req *piggybankv1.GetRecurringExpenseRequest) (*piggybankv1.GetRecurringExpenseResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("recurring_expense_id", req.GetRecurringExpenseId())
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.RecurringExpense
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		row, err := q.GetRecurring(ctx, sqlc.GetRecurringParams{ID: id, UserID: user.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("recurring expense")
		}
		if err != nil {
			return err
		}
		out, err = recurringView(ctx, q, user.ID, row)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.GetRecurringExpenseResponse{RecurringExpense: out}, nil
}

// ListRecurringExpenses returns all rules of the user, newest first.
func (s *RecurringExpenseService) ListRecurringExpenses(ctx context.Context, _ *piggybankv1.ListRecurringExpensesRequest) (*piggybankv1.ListRecurringExpensesResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	res := &piggybankv1.ListRecurringExpensesResponse{}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		rows, lines, err := listRecurringWithLines(ctx, q, user.ID)
		if err != nil {
			return err
		}
		res.RecurringExpenses = make([]*piggybankv1.RecurringExpense, 0, len(rows))
		for _, r := range rows {
			res.RecurringExpenses = append(res.RecurringExpenses, recurringToProto(r, lines[r.ID]))
		}
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return res, nil
}

// SetPaused pauses or resumes a rule. Resume moves the schedule to the first occurrence on or
// after today: occurrences missed during the pause are not created.
func (s *RecurringExpenseService) SetPaused(ctx context.Context, req *piggybankv1.SetPausedRequest) (*piggybankv1.SetPausedResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("recurring_expense_id", req.GetRecurringExpenseId())
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.RecurringExpense
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		cur, err := lockRecurring(ctx, q, user.ID, id)
		if err != nil {
			return err
		}
		idx, next := cur.NextIndex, cur.NextRunOn
		if cur.Paused && !req.GetPaused() {
			rule := ruleOfRow(cur)
			i := recurrence.FirstIndexOnOrAfter(rule, userToday(user, s.clock))
			idx, next = int32(i), pgDatePtr(recurrence.NextRunOn(rule, i)) //nolint:gosec // small
		}
		row, err := q.SetRecurringPaused(ctx, sqlc.SetRecurringPausedParams{
			ID: id, UserID: user.ID, Paused: req.GetPaused(), NextIndex: idx, NextRunOn: next,
		})
		if err != nil {
			return err
		}
		out, err = recurringView(ctx, q, user.ID, row)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.SetPausedResponse{RecurringExpense: out}, nil
}

// SkipNext advances the schedule by one occurrence without creating an expense.
func (s *RecurringExpenseService) SkipNext(ctx context.Context, req *piggybankv1.SkipNextRequest) (*piggybankv1.SkipNextResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("recurring_expense_id", req.GetRecurringExpenseId())
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.RecurringExpense
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		cur, err := lockRecurring(ctx, q, user.ID, id)
		if err != nil {
			return err
		}
		if !cur.NextRunOn.Valid {
			return FailedPrecondition("the schedule is finished")
		}
		i := int(cur.NextIndex) + 1
		if _, err := q.SetRecurringSchedule(ctx, sqlc.SetRecurringScheduleParams{
			ID: id, NextIndex: int32(i), NextRunOn: pgDatePtr(recurrence.NextRunOn(ruleOfRow(cur), i)), //nolint:gosec // small
		}); err != nil {
			return err
		}
		row, err := q.GetRecurring(ctx, sqlc.GetRecurringParams{ID: id, UserID: user.ID})
		if err != nil {
			return err
		}
		out, err = recurringView(ctx, q, user.ID, row)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.SkipNextResponse{RecurringExpense: out}, nil
}

// ListUpcoming returns the occurrences from today to today+days (user time zone) of all active
// rules, ordered by date. Occurrences are computed in Go; nothing is stored.
func (s *RecurringExpenseService) ListUpcoming(ctx context.Context, req *piggybankv1.ListUpcomingRequest) (*piggybankv1.ListUpcomingResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	days := req.GetDays()
	if days < 1 || days > maxUpcomingDays {
		return nil, InvalidArgumentf("days", "must be between 1 and %d", maxUpcomingDays)
	}
	today := userToday(user, s.clock)
	to := today.AddDays(int(days))
	res := &piggybankv1.ListUpcomingResponse{}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		rows, lines, err := listRecurringWithLines(ctx, q, user.ID)
		if err != nil {
			return err
		}
		type occ struct {
			on   period.Date
			rule sqlc.RecurringExpense
		}
		var occs []occ
		for _, r := range rows {
			if r.Paused || !r.NextRunOn.Valid {
				continue
			}
			for _, d := range recurrence.Upcoming(ruleOfRow(r), int(r.NextIndex), today, to) {
				occs = append(occs, occ{d, r})
			}
		}
		sort.SliceStable(occs, func(i, j int) bool {
			if c := occs[i].on.Compare(occs[j].on); c != 0 {
				return c < 0
			}
			if occs[i].rule.Description != occs[j].rule.Description {
				return occs[i].rule.Description < occs[j].rule.Description
			}
			return occs[i].rule.ID.String() < occs[j].rule.ID.String()
		})
		res.Occurrences = make([]*piggybankv1.UpcomingOccurrence, 0, len(occs))
		for _, o := range occs {
			details, subs := recurringLineDetails(lines[o.rule.ID])
			res.Occurrences = append(res.Occurrences, &piggybankv1.UpcomingOccurrence{
				RecurringExpenseId: o.rule.ID.String(), OccursOn: o.on.String(), Description: o.rule.Description,
				Lines: details, Subtotals: subs,
			})
		}
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return res, nil
}

func lockRecurring(ctx context.Context, q *sqlc.Queries, userID, id uuid.UUID) (sqlc.RecurringExpense, error) {
	row, err := q.LockRecurring(ctx, sqlc.LockRecurringParams{ID: id, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.RecurringExpense{}, NotFound("recurring expense")
	}
	return row, err
}

func insertRecurringLines(ctx context.Context, q *sqlc.Queries, userID, ruleID uuid.UUID, lines []ExpenseLineInput) error {
	for i, l := range lines {
		n, err := q.InsertRecurringLine(ctx, sqlc.InsertRecurringLineParams{
			RecurringExpenseID: ruleID, UserID: userID, EnvelopeID: l.EnvelopeID,
			AmountMinor: l.AmountMinor, Position: int32(i), //nolint:gosec // i < 50
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return notFoundField(fmt.Sprintf("lines[%d].envelope_id", i), "envelope")
		}
	}
	return nil
}

func listRecurringWithLines(ctx context.Context, q *sqlc.Queries, userID uuid.UUID) ([]sqlc.RecurringExpense, map[uuid.UUID][]sqlc.ListRecurringLinesRow, error) {
	rows, err := q.ListRecurring(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	lines, err := q.ListRecurringLines(ctx, sqlc.ListRecurringLinesParams{RecurringExpenseIds: ids, UserID: userID})
	if err != nil {
		return nil, nil, err
	}
	by := make(map[uuid.UUID][]sqlc.ListRecurringLinesRow, len(rows))
	for _, l := range lines {
		by[l.RecurringExpenseID] = append(by[l.RecurringExpenseID], l)
	}
	return rows, by, nil
}

func recurringView(ctx context.Context, q *sqlc.Queries, userID uuid.UUID, row sqlc.RecurringExpense) (*piggybankv1.RecurringExpense, error) {
	lines, err := q.ListRecurringLines(ctx, sqlc.ListRecurringLinesParams{RecurringExpenseIds: []uuid.UUID{row.ID}, UserID: userID})
	if err != nil {
		return nil, err
	}
	return recurringToProto(row, lines), nil
}

func recurringLineDetails(lines []sqlc.ListRecurringLinesRow) ([]*piggybankv1.ExpenseLineDetail, []*piggybankv1.Money) {
	details := make([]*piggybankv1.ExpenseLineDetail, 0, len(lines))
	sums := map[string]int64{}
	for _, l := range lines {
		details = append(details, &piggybankv1.ExpenseLineDetail{
			EnvelopeId: l.EnvelopeID.String(), AccountId: l.AccountID.String(),
			Amount: &piggybankv1.Money{AmountMinor: l.AmountMinor, CurrencyCode: l.CurrencyCode},
		})
		sums[l.CurrencyCode] += l.AmountMinor
	}
	return details, subtotals(sums)
}

func recurringToProto(r sqlc.RecurringExpense, lines []sqlc.ListRecurringLinesRow) *piggybankv1.RecurringExpense {
	details, _ := recurringLineDetails(lines)
	out := &piggybankv1.RecurringExpense{
		Id: r.ID.String(), Description: r.Description, Note: r.Note,
		Interval: r.IntervalN, StartOn: dateString(r.StartOn), EndOn: dateString(r.EndOn),
		Paused: r.Paused, NextRunOn: dateString(r.NextRunOn), Lines: details,
		CreatedAt: timestamppb.New(r.CreatedAt), UpdatedAt: timestamppb.New(r.UpdatedAt),
	}
	if r.LastError.Valid {
		out.LastError = r.LastError.String
	}
	switch r.Freq {
	case sqlc.RecurFreqDaily:
		out.Freq = piggybankv1.RecurFreq_RECUR_FREQ_DAILY
	case sqlc.RecurFreqWeekly:
		out.Freq = piggybankv1.RecurFreq_RECUR_FREQ_WEEKLY
	case sqlc.RecurFreqMonthly:
		out.Freq = piggybankv1.RecurFreq_RECUR_FREQ_MONTHLY
	case sqlc.RecurFreqYearly:
		out.Freq = piggybankv1.RecurFreq_RECUR_FREQ_YEARLY
	}
	return out
}
