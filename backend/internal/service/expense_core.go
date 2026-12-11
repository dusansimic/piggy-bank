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

	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/period"
)

// ErrExpenseExists is returned by CreateExpenseTx when a generated expense for the same
// (recurring rule, occurrence date) already exists. The scheduler treats it as "already done".
var ErrExpenseExists = errors.New("expense for this occurrence already exists")

// ExpenseLineInput is one line of an expense: an envelope and a positive amount in minor units
// of the currency of the envelope's account.
type ExpenseLineInput struct {
	EnvelopeID  uuid.UUID
	AmountMinor int64
}

// ExpenseInput is the validated-by-CreateExpenseTx input of a new expense.
type ExpenseInput struct {
	OccurredOn  period.Date
	Description string
	Note        string
	Lines       []ExpenseLineInput
	// Set both for an expense that a recurring rule generates (scheduler). Then a duplicate
	// (rule, occurrence) gives ErrExpenseExists and nothing is written.
	RecurringExpenseID uuid.NullUUID
	OccurrenceOn       pgtype.Date
}

// CreateExpenseTx validates the input and writes the expense and its ledger entries with q.
// Run it inside a transaction (db.Store.InTx): all writes must commit or roll back together.
// Errors are *connect.Error values (InvalidArgument / NotFound) with the line index in the
// message, or ErrExpenseExists. The scheduler (P6) uses the same function as CreateExpense,
// so both apply the same rules.
func CreateExpenseTx(ctx context.Context, q *sqlc.Queries, userID uuid.UUID, in ExpenseInput) (sqlc.Expense, []sqlc.ListExpenseLinesRow, error) {
	desc, err := requireText("description", in.Description, maxDescriptionLen)
	if err != nil {
		return sqlc.Expense{}, nil, err
	}
	note, err := optionalText("note", in.Note, maxNoteLen)
	if err != nil {
		return sqlc.Expense{}, nil, err
	}
	if err := validateExpenseLines(ctx, q, userID, in.Lines, nil); err != nil {
		return sqlc.Expense{}, nil, err
	}

	id, err := uuid.NewV7()
	if err != nil {
		return sqlc.Expense{}, nil, fmt.Errorf("new expense id: %w", err)
	}
	var exp sqlc.Expense
	if in.RecurringExpenseID.Valid {
		exp, err = q.CreateGeneratedExpense(ctx, sqlc.CreateGeneratedExpenseParams{
			ID: id, UserID: userID, OccurredOn: pgDate(in.OccurredOn), Description: desc, Note: note,
			RecurringExpenseID: in.RecurringExpenseID, OccurrenceOn: in.OccurrenceOn,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Expense{}, nil, ErrExpenseExists
		}
	} else {
		exp, err = q.CreateExpense(ctx, sqlc.CreateExpenseParams{
			ID: id, UserID: userID, OccurredOn: pgDate(in.OccurredOn), Description: desc, Note: note,
		})
	}
	if err != nil {
		return sqlc.Expense{}, nil, fmt.Errorf("insert expense: %w", err)
	}
	if err := insertExpenseLines(ctx, q, userID, exp.ID, in.Lines, nil); err != nil {
		return sqlc.Expense{}, nil, err
	}
	lines, err := q.ListExpenseLines(ctx, sqlc.ListExpenseLinesParams{ExpenseIds: []uuid.UUID{exp.ID}, UserID: userID})
	if err != nil {
		return sqlc.Expense{}, nil, fmt.Errorf("read expense lines: %w", err)
	}
	return exp, lines, nil
}

// updateExpenseTx replaces date, text and all lines of an expense (rule 7.4).
func updateExpenseTx(ctx context.Context, q *sqlc.Queries, userID, expenseID uuid.UUID, in ExpenseInput) (sqlc.Expense, []sqlc.ListExpenseLinesRow, error) {
	desc, err := requireText("description", in.Description, maxDescriptionLen)
	if err != nil {
		return sqlc.Expense{}, nil, err
	}
	note, err := optionalText("note", in.Note, maxNoteLen)
	if err != nil {
		return sqlc.Expense{}, nil, err
	}
	// Row lock first: concurrent updates of one expense run one after the other.
	exp, err := q.UpdateExpense(ctx, sqlc.UpdateExpenseParams{
		ID: expenseID, UserID: userID, OccurredOn: pgDate(in.OccurredOn), Description: desc, Note: note,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.Expense{}, nil, NotFound("expense")
	}
	if err != nil {
		return sqlc.Expense{}, nil, fmt.Errorf("update expense: %w", err)
	}
	// A line may keep an envelope that is archived now, when the expense already used it.
	old, err := q.ListExpenseLines(ctx, sqlc.ListExpenseLinesParams{ExpenseIds: []uuid.UUID{exp.ID}, UserID: userID})
	if err != nil {
		return sqlc.Expense{}, nil, fmt.Errorf("read old expense lines: %w", err)
	}
	keep := make(map[uuid.UUID]struct{}, len(old))
	for _, l := range old {
		keep[l.EnvelopeID] = struct{}{}
	}
	if err := validateExpenseLines(ctx, q, userID, in.Lines, keep); err != nil {
		return sqlc.Expense{}, nil, err
	}
	if err := q.DeleteLedgerByExpense(ctx, exp.ID); err != nil {
		return sqlc.Expense{}, nil, fmt.Errorf("delete expense lines: %w", err)
	}
	if err := insertExpenseLines(ctx, q, userID, exp.ID, in.Lines, keep); err != nil {
		return sqlc.Expense{}, nil, err
	}
	lines, err := q.ListExpenseLines(ctx, sqlc.ListExpenseLinesParams{ExpenseIds: []uuid.UUID{exp.ID}, UserID: userID})
	if err != nil {
		return sqlc.Expense{}, nil, fmt.Errorf("read expense lines: %w", err)
	}
	return exp, lines, nil
}

// validateExpenseLines checks the rules of section 7.4. The message of every error names the
// line (for example "lines[2].envelope_id"). Archived envelopes are refused, except those in
// allowArchived (the envelopes the expense already had).
func validateExpenseLines(ctx context.Context, q *sqlc.Queries, userID uuid.UUID, lines []ExpenseLineInput, allowArchived map[uuid.UUID]struct{}) error {
	if len(lines) < 1 || len(lines) > maxExpenseLines {
		return InvalidArgumentf("lines", "must have between 1 and %d lines", maxExpenseLines)
	}
	seen := make(map[uuid.UUID]struct{}, len(lines))
	ids := make([]uuid.UUID, 0, len(lines))
	for i, l := range lines {
		if err := checkPositiveAmount(fmt.Sprintf("lines[%d].amount_minor", i), l.AmountMinor); err != nil {
			return err
		}
		if _, dup := seen[l.EnvelopeID]; dup {
			return InvalidArgument(fmt.Sprintf("lines[%d].envelope_id", i), "envelope is used by more than one line")
		}
		seen[l.EnvelopeID] = struct{}{}
		ids = append(ids, l.EnvelopeID)
	}
	rows, err := q.ListEnvelopesByIDs(ctx, sqlc.ListEnvelopesByIDsParams{Ids: ids, UserID: userID})
	if err != nil {
		return fmt.Errorf("read envelopes: %w", err)
	}
	byID := make(map[uuid.UUID]sqlc.ListEnvelopesByIDsRow, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	for i, l := range lines {
		e, ok := byID[l.EnvelopeID]
		if !ok {
			return notFoundField(fmt.Sprintf("lines[%d].envelope_id", i), "envelope")
		}
		if _, keep := allowArchived[l.EnvelopeID]; e.ArchivedAt.Valid && !keep {
			return InvalidArgument(fmt.Sprintf("lines[%d].envelope_id", i), "envelope is archived")
		}
	}
	return nil
}

func insertExpenseLines(ctx context.Context, q *sqlc.Queries, userID, expenseID uuid.UUID, lines []ExpenseLineInput, allowArchived map[uuid.UUID]struct{}) error {
	allowed := make([]uuid.UUID, 0, len(allowArchived))
	for id := range allowArchived {
		allowed = append(allowed, id)
	}
	for i, l := range lines {
		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("new entry id: %w", err)
		}
		n, err := q.InsertExpenseEntry(ctx, sqlc.InsertExpenseEntryParams{
			ID: id, AmountMinor: l.AmountMinor, Position: int32(i), //nolint:gosec // i < 50
			EnvelopeID: l.EnvelopeID, ExpenseID: expenseID, UserID: userID, AllowArchived: allowed,
		})
		if err != nil {
			return fmt.Errorf("insert expense entry: %w", err)
		}
		if n != 1 {
			return notFoundField(fmt.Sprintf("lines[%d].envelope_id", i), "envelope")
		}
	}
	return nil
}

// expenseToProto converts an expense with its lines (ordered by position). Subtotals are
// positive, one per currency, ordered by currency code.
func expenseToProto(e sqlc.Expense, lines []sqlc.ListExpenseLinesRow) *piggybankv1.Expense {
	out := &piggybankv1.Expense{
		Id:          e.ID.String(),
		OccurredOn:  dateString(e.OccurredOn),
		Description: e.Description,
		Note:        e.Note,
		CreatedAt:   timestamppb.New(e.CreatedAt),
		UpdatedAt:   timestamppb.New(e.UpdatedAt),
	}
	if e.RecurringExpenseID.Valid {
		out.RecurringExpenseId = e.RecurringExpenseID.UUID.String()
		out.OccurrenceOn = dateString(e.OccurrenceOn)
	}
	sums := map[string]int64{}
	for _, l := range lines {
		out.Lines = append(out.Lines, &piggybankv1.ExpenseLineDetail{
			EnvelopeId: l.EnvelopeID.String(),
			AccountId:  l.AccountID.String(),
			Amount:     &piggybankv1.Money{AmountMinor: l.AmountMinor, CurrencyCode: l.CurrencyCode},
		})
		sums[l.CurrencyCode] += l.AmountMinor
	}
	out.Subtotals = subtotals(sums)
	return out
}

func subtotals(sums map[string]int64) []*piggybankv1.Money {
	codes := make([]string, 0, len(sums))
	for c := range sums {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	out := make([]*piggybankv1.Money, 0, len(codes))
	for _, c := range codes {
		out = append(out, &piggybankv1.Money{AmountMinor: sums[c], CurrencyCode: c})
	}
	return out
}

// groupExpenseLines groups lines by expense id, keeping the position order of the query.
func groupExpenseLines(rows []sqlc.ListExpenseLinesRow) map[uuid.UUID][]sqlc.ListExpenseLinesRow {
	m := make(map[uuid.UUID][]sqlc.ListExpenseLinesRow)
	for _, r := range rows {
		m[r.ExpenseID.UUID] = append(m[r.ExpenseID.UUID], r)
	}
	return m
}

func linesFromProto(lines []*piggybankv1.ExpenseLine) ([]ExpenseLineInput, error) {
	if len(lines) > maxExpenseLines {
		return nil, InvalidArgumentf("lines", "must have between 1 and %d lines", maxExpenseLines)
	}
	out := make([]ExpenseLineInput, len(lines))
	for i, l := range lines {
		id, err := parseUUID(fmt.Sprintf("lines[%d].envelope_id", i), l.GetEnvelopeId())
		if err != nil {
			return nil, err
		}
		out[i] = ExpenseLineInput{EnvelopeID: id, AmountMinor: l.GetAmountMinor()}
	}
	return out, nil
}
