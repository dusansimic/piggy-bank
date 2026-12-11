package service

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
	"github.com/dusansimic/piggy-bank/backend/internal/money"
)

const maxSearchTextLen = 200

// ExpenseService implements piggybankv1connect.ExpenseServiceHandler.
type ExpenseService struct {
	piggybankv1connect.UnimplementedExpenseServiceHandler

	store *db.Store
	clock Clock
}

// NewExpenseService returns the ExpenseService.
func NewExpenseService(store *db.Store, clock Clock) *ExpenseService {
	return &ExpenseService{store: store, clock: clock}
}

// CreateExpense writes an expense and its ledger entries in one transaction. Limits never block it.
func (s *ExpenseService) CreateExpense(ctx context.Context, req *piggybankv1.CreateExpenseRequest) (*piggybankv1.CreateExpenseResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	in, err := s.expenseInput(user, req.GetOccurredOn(), req.GetDescription(), req.GetNote(), req.GetLines())
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.Expense
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		exp, lines, err := CreateExpenseTx(ctx, q, user.ID, in)
		if err != nil {
			return err
		}
		out = expenseToProto(exp, lines)
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.CreateExpenseResponse{Expense: out}, nil
}

func (s *ExpenseService) expenseInput(user sqlc.User, on, description, note string, lines []*piggybankv1.ExpenseLine) (ExpenseInput, error) {
	date, err := dateOrDefault("occurred_on", on, userToday(user, s.clock))
	if err != nil {
		return ExpenseInput{}, err
	}
	li, err := linesFromProto(lines)
	if err != nil {
		return ExpenseInput{}, err
	}
	return ExpenseInput{OccurredOn: date, Description: description, Note: note, Lines: li}, nil
}

// UpdateExpense replaces date, text and all lines in one transaction.
func (s *ExpenseService) UpdateExpense(ctx context.Context, req *piggybankv1.UpdateExpenseRequest) (*piggybankv1.UpdateExpenseResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("expense_id", req.GetExpenseId())
	if err != nil {
		return nil, err
	}
	in, err := s.expenseInput(user, req.GetOccurredOn(), req.GetDescription(), req.GetNote(), req.GetLines())
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.Expense
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		exp, lines, err := updateExpenseTx(ctx, q, user.ID, id, in)
		if err != nil {
			return err
		}
		out = expenseToProto(exp, lines)
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.UpdateExpenseResponse{Expense: out}, nil
}

// DeleteExpense deletes an expense and its ledger entries.
func (s *ExpenseService) DeleteExpense(ctx context.Context, req *piggybankv1.DeleteExpenseRequest) (*piggybankv1.DeleteExpenseResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("expense_id", req.GetExpenseId())
	if err != nil {
		return nil, err
	}
	n, err := s.store.DeleteExpense(ctx, sqlc.DeleteExpenseParams{ID: id, UserID: user.ID})
	if err != nil {
		return nil, MapError(err)
	}
	if n == 0 {
		return nil, NotFound("expense")
	}
	return &piggybankv1.DeleteExpenseResponse{}, nil
}

// GetExpense returns one expense.
func (s *ExpenseService) GetExpense(ctx context.Context, req *piggybankv1.GetExpenseRequest) (*piggybankv1.GetExpenseResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("expense_id", req.GetExpenseId())
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.Expense
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		exp, err := q.GetExpense(ctx, sqlc.GetExpenseParams{ID: id, UserID: user.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("expense")
		}
		if err != nil {
			return err
		}
		lines, err := q.ListExpenseLines(ctx, sqlc.ListExpenseLinesParams{ExpenseIds: []uuid.UUID{id}, UserID: user.ID})
		if err != nil {
			return err
		}
		out = expenseToProto(exp, lines)
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.GetExpenseResponse{Expense: out}, nil
}

// ListExpenses returns expenses newest first (date, then id), in pages.
func (s *ExpenseService) ListExpenses(ctx context.Context, req *piggybankv1.ListExpensesRequest) (*piggybankv1.ListExpensesResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	from, to, err := dateRange("from_on", req.GetFromOn(), "to_on", req.GetToOn())
	if err != nil {
		return nil, err
	}
	accID, err := optionalUUID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	envID, err := optionalUUID("envelope_id", req.GetEnvelopeId())
	if err != nil {
		return nil, err
	}
	text, err := optionalText("text", req.GetText(), maxSearchTextLen)
	if err != nil {
		return nil, err
	}
	size, err := pageSize(req.GetPageSize())
	if err != nil {
		return nil, err
	}
	cur, err := decodePageToken(req.GetPageToken())
	if err != nil {
		return nil, err
	}

	res := &piggybankv1.ListExpensesResponse{Expenses: []*piggybankv1.Expense{}}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		if accID.Valid {
			if _, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: accID.UUID, UserID: user.ID}); errors.Is(err, pgx.ErrNoRows) {
				return NotFound("account")
			} else if err != nil {
				return err
			}
		}
		if envID.Valid {
			if _, err := q.GetEnvelope(ctx, sqlc.GetEnvelopeParams{ID: envID.UUID, UserID: user.ID}); errors.Is(err, pgx.ErrNoRows) {
				return NotFound("envelope")
			} else if err != nil {
				return err
			}
		}
		rows, err := q.ListExpenses(ctx, sqlc.ListExpensesParams{
			UserID: user.ID, FromDate: from, ToDate: to, AccountID: accID, EnvelopeID: envID,
			TextQuery:  pgtype.Text{String: text, Valid: text != ""},
			CursorDate: cur.Date, CursorID: cur.ID, PageSize: size + 1,
		})
		if err != nil {
			return err
		}
		if len(rows) > int(size) {
			rows = rows[:size]
			last := rows[len(rows)-1]
			res.NextPageToken = encodePageToken(last.OccurredOn, last.ID)
		}
		if len(rows) == 0 {
			return nil
		}
		ids := make([]uuid.UUID, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		lineRows, err := q.ListExpenseLines(ctx, sqlc.ListExpenseLinesParams{ExpenseIds: ids, UserID: user.ID})
		if err != nil {
			return err
		}
		byExpense := groupExpenseLines(lineRows)
		for _, r := range rows {
			res.Expenses = append(res.Expenses, expenseToProto(r, byExpense[r.ID]))
		}
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return res, nil
}

// CheckLimits returns a warning for each limit that the draft lines push over its amount.
// The period is the one that contains the date of the draft (not today). Lines with amount <= 0
// and unknown envelopes are ignored. With expense_id, the stored lines of that expense are
// left out of the spent sums (edit mode).
func (s *ExpenseService) CheckLimits(ctx context.Context, req *piggybankv1.CheckLimitsRequest) (*piggybankv1.CheckLimitsResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	on, err := dateOrDefault("occurred_on", req.GetOccurredOn(), userToday(user, s.clock))
	if err != nil {
		return nil, err
	}
	excl, err := optionalUUID("expense_id", req.GetExpenseId())
	if err != nil {
		return nil, err
	}
	if len(req.GetLines()) > maxExpenseLines {
		return nil, InvalidArgumentf("lines", "must have at most %d lines", maxExpenseLines)
	}
	draft := draftAmounts(req.GetLines())
	res := &piggybankv1.CheckLimitsResponse{Warnings: []*piggybankv1.LimitWarning{}}
	if len(draft) == 0 {
		return res, nil
	}
	ids := make([]uuid.UUID, 0, len(draft))
	for id := range draft {
		ids = append(ids, id)
	}

	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		var own map[uuid.UUID]int64 // stored amounts of the edited expense
		var ownDate pgtype.Date
		if excl.Valid {
			exp, err := q.GetExpense(ctx, sqlc.GetExpenseParams{ID: excl.UUID, UserID: user.ID})
			if errors.Is(err, pgx.ErrNoRows) {
				return NotFound("expense")
			}
			if err != nil {
				return err
			}
			ownDate = exp.OccurredOn
			lines, err := q.ListExpenseLines(ctx, sqlc.ListExpenseLinesParams{ExpenseIds: []uuid.UUID{excl.UUID}, UserID: user.ID})
			if err != nil {
				return err
			}
			own = make(map[uuid.UUID]int64, len(lines))
			for _, l := range lines {
				own[l.EnvelopeID] = l.AmountMinor
			}
		}
		rows, err := q.ListLimitUsage(ctx, sqlc.ListLimitUsageParams{
			Today: pgDate(on), WeekStart: weekStartOf(user), UserID: user.ID, EnvelopeIds: ids,
		})
		if err != nil {
			return err
		}
		views, err := limitUsageViews(ctx, q, user.ID, rows)
		if err != nil {
			return err
		}
		for i, r := range rows {
			spent := r.SpentMinor
			if amt, ok := own[r.EnvelopeID]; ok && inRange(ownDate, r.StartOn, r.EndOn) {
				spent -= amt
			}
			after := spent + draft[r.EnvelopeID]
			if after <= r.AmountMinor {
				continue
			}
			w := &piggybankv1.LimitWarning{
				EnvelopeId: r.EnvelopeID.String(), LimitId: r.ID.String(), Period: limitPeriodToProto(r.Period),
				LimitMinor: r.AmountMinor, SpentAfterMinor: after, CurrencyCode: views[i].GetLimit().GetCurrencyCode(),
			}
			if r.RollingDays.Valid {
				w.RollingDays = r.RollingDays.Int32
			}
			res.Warnings = append(res.Warnings, w)
		}
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return res, nil
}

// inRange reports whether start <= d < end.
func inRange(d, start, end pgtype.Date) bool {
	return d.Valid && !d.Time.Before(start.Time) && d.Time.Before(end.Time)
}

// draftAmounts sums the usable draft lines per envelope. Bad IDs and amounts outside
// 1..MaxAmount are ignored.
func draftAmounts(lines []*piggybankv1.ExpenseLine) map[uuid.UUID]int64 {
	out := map[uuid.UUID]int64{}
	for _, l := range lines {
		id, err := uuid.Parse(l.GetEnvelopeId())
		if err != nil || l.GetAmountMinor() <= 0 || money.CheckAmount(l.GetAmountMinor()) != nil {
			continue
		}
		out[id] += l.GetAmountMinor()
	}
	return out
}
