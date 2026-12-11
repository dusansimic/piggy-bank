package service

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/dusansimic/piggy-bank/backend/internal/allocation"
	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
	"github.com/dusansimic/piggy-bank/backend/internal/money"
	"github.com/dusansimic/piggy-bank/backend/internal/period"
)

// DepositService implements piggybankv1connect.DepositServiceHandler.
type DepositService struct {
	piggybankv1connect.UnimplementedDepositServiceHandler

	store *db.Store
	clock Clock
}

// NewDepositService returns the DepositService.
func NewDepositService(store *db.Store, clock Clock) *DepositService {
	return &DepositService{store: store, clock: clock}
}

// accountForWrite loads an account of the user that accepts new money. NotFound for foreign
// IDs, FailedPrecondition for archived accounts.
func accountForWrite(ctx context.Context, q *sqlc.Queries, userID, accountID uuid.UUID) (sqlc.Account, error) {
	a, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: accountID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.Account{}, NotFound("account")
	}
	if err != nil {
		return sqlc.Account{}, err
	}
	if a.ArchivedAt.Valid {
		return sqlc.Account{}, FailedPrecondition("account is archived")
	}
	return a, nil
}

// writeDeposit allocates the amount, inserts the deposit row and its non-zero ledger lines.
func writeDeposit(ctx context.Context, q *sqlc.Queries, userID, accountID uuid.UUID, on period.Date, amount int64, note string, items []allocItem, cur money.Currency) (sqlc.Deposit, []allocation.Line[uuid.UUID], error) {
	lines, err := runAllocation(amount, items, cur)
	if err != nil {
		return sqlc.Deposit{}, nil, err
	}
	rule, err := marshalRule(items)
	if err != nil {
		return sqlc.Deposit{}, nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return sqlc.Deposit{}, nil, err
	}
	dep, err := q.CreateDeposit(ctx, sqlc.CreateDepositParams{
		ID: id, OccurredOn: pgDate(on), AmountMinor: amount, Note: note, Rule: rule, AccountID: accountID, UserID: userID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.Deposit{}, nil, NotFound("account")
	}
	if err != nil {
		return sqlc.Deposit{}, nil, err
	}
	if err := writeDepositLines(ctx, q, userID, dep.ID, lines); err != nil {
		return sqlc.Deposit{}, nil, err
	}
	return dep, lines, nil
}

func depositToProto(d sqlc.Deposit, currency string, lines []*piggybankv1.AllocationResultLine) *piggybankv1.Deposit {
	return &piggybankv1.Deposit{
		Id: d.ID.String(), AccountId: d.AccountID.String(), OccurredOn: dateString(d.OccurredOn),
		Amount: &piggybankv1.Money{AmountMinor: d.AmountMinor, CurrencyCode: currency},
		Note:   d.Note, Items: ruleToProto(d.Rule), Lines: lines, CreatedAt: timestamppb.New(d.CreatedAt),
	}
}

func resultLines(lines []allocation.Line[uuid.UUID]) []*piggybankv1.AllocationResultLine {
	out := make([]*piggybankv1.AllocationResultLine, 0, len(lines))
	for _, l := range lines {
		if l.Amount == 0 {
			continue
		}
		out = append(out, &piggybankv1.AllocationResultLine{EnvelopeId: l.EnvelopeID.String(), AmountMinor: l.Amount})
	}
	return out
}

// PreviewAllocation computes an allocation without writing. Zero lines are included. It does
// not fail on a remainder: the response says what is left or over.
func (s *DepositService) PreviewAllocation(ctx context.Context, req *piggybankv1.PreviewAllocationRequest) (*piggybankv1.PreviewAllocationResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	accID, err := parseUUID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	if err := checkPositiveAmount("amount_minor", req.GetAmountMinor()); err != nil {
		return nil, err
	}
	res := &piggybankv1.PreviewAllocationResponse{}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		acc, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: accID, UserID: user.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("account")
		}
		if err != nil {
			return err
		}
		items, err := resolveAllocItems(ctx, q, user.ID, accID, req.GetItems(), true)
		if err != nil {
			return err
		}
		cur, err := currencyOf(ctx, q, acc.CurrencyCode)
		if err != nil {
			return err
		}
		lines, fixed, unallocated, err := previewLines(req.GetAmountMinor(), items, cur)
		if err != nil {
			return err
		}
		res.Lines = make([]*piggybankv1.AllocationResultLine, len(lines))
		for i, l := range lines {
			res.Lines[i] = &piggybankv1.AllocationResultLine{EnvelopeId: l.EnvelopeID.String(), AmountMinor: l.Amount}
		}
		res.FixedTotalMinor = fixed
		res.RemainderMinor = req.GetAmountMinor() - fixed
		res.UnallocatedMinor = unallocated
		res.CurrencyCode = acc.CurrencyCode
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return res, nil
}

// CreateDeposit writes a deposit, its allocation rule and the non-zero ledger lines.
func (s *DepositService) CreateDeposit(ctx context.Context, req *piggybankv1.CreateDepositRequest) (*piggybankv1.CreateDepositResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	accID, err := parseUUID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	on, err := dateOrDefault("occurred_on", req.GetOccurredOn(), userToday(user, s.clock))
	if err != nil {
		return nil, err
	}
	if err := checkPositiveAmount("amount_minor", req.GetAmountMinor()); err != nil {
		return nil, err
	}
	note, err := optionalText("note", req.GetNote(), maxNoteLen)
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.Deposit
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		acc, err := accountForWrite(ctx, q, user.ID, accID)
		if err != nil {
			return err
		}
		items, err := resolveAllocItems(ctx, q, user.ID, accID, req.GetItems(), false)
		if err != nil {
			return err
		}
		cur, err := currencyOf(ctx, q, acc.CurrencyCode)
		if err != nil {
			return err
		}
		dep, lines, err := writeDeposit(ctx, q, user.ID, accID, on, req.GetAmountMinor(), note, items, cur)
		if err != nil {
			return err
		}
		out = depositToProto(dep, acc.CurrencyCode, resultLines(lines))
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.CreateDepositResponse{Deposit: out}, nil
}

// UpdateDeposit replaces date, amount, note and allocation of a deposit.
func (s *DepositService) UpdateDeposit(ctx context.Context, req *piggybankv1.UpdateDepositRequest) (*piggybankv1.UpdateDepositResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("deposit_id", req.GetDepositId())
	if err != nil {
		return nil, err
	}
	on, err := dateOrDefault("occurred_on", req.GetOccurredOn(), userToday(user, s.clock))
	if err != nil {
		return nil, err
	}
	if err := checkPositiveAmount("amount_minor", req.GetAmountMinor()); err != nil {
		return nil, err
	}
	note, err := optionalText("note", req.GetNote(), maxNoteLen)
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.Deposit
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		old, err := q.GetDeposit(ctx, sqlc.GetDepositParams{ID: id, UserID: user.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("deposit")
		}
		if err != nil {
			return err
		}
		acc, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: old.AccountID, UserID: user.ID})
		if err != nil {
			return err
		}
		items, err := resolveAllocItems(ctx, q, user.ID, acc.ID, req.GetItems(), false)
		if err != nil {
			return err
		}
		cur, err := currencyOf(ctx, q, acc.CurrencyCode)
		if err != nil {
			return err
		}
		lines, err := runAllocation(req.GetAmountMinor(), items, cur)
		if err != nil {
			return err
		}
		rule, err := marshalRule(items)
		if err != nil {
			return err
		}
		// The row update comes first: it locks the deposit, and the ledger rows copy its date.
		dep, err := q.UpdateDeposit(ctx, sqlc.UpdateDepositParams{
			ID: id, UserID: user.ID, OccurredOn: pgDate(on), AmountMinor: req.GetAmountMinor(), Note: note, Rule: rule,
		})
		if err != nil {
			return err
		}
		if err := q.DeleteLedgerByDeposit(ctx, dep.ID); err != nil {
			return err
		}
		if err := writeDepositLines(ctx, q, user.ID, dep.ID, lines); err != nil {
			return err
		}
		out = depositToProto(dep, acc.CurrencyCode, resultLines(lines))
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.UpdateDepositResponse{Deposit: out}, nil
}

// DeleteDeposit deletes a deposit and its ledger entries.
func (s *DepositService) DeleteDeposit(ctx context.Context, req *piggybankv1.DeleteDepositRequest) (*piggybankv1.DeleteDepositResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("deposit_id", req.GetDepositId())
	if err != nil {
		return nil, err
	}
	n, err := s.store.DeleteDeposit(ctx, sqlc.DeleteDepositParams{ID: id, UserID: user.ID})
	if err != nil {
		return nil, MapError(err)
	}
	if n == 0 {
		return nil, NotFound("deposit")
	}
	return &piggybankv1.DeleteDepositResponse{}, nil
}

// GetDeposit returns one deposit with its written lines.
func (s *DepositService) GetDeposit(ctx context.Context, req *piggybankv1.GetDepositRequest) (*piggybankv1.GetDepositResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("deposit_id", req.GetDepositId())
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.Deposit
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		d, err := q.GetDeposit(ctx, sqlc.GetDepositParams{ID: id, UserID: user.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("deposit")
		}
		if err != nil {
			return err
		}
		views, err := depositViews(ctx, q, user.ID, []sqlc.Deposit{d})
		if err != nil {
			return err
		}
		out = views[0]
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.GetDepositResponse{Deposit: out}, nil
}

// ListDeposits returns the deposits of an account, newest first, in pages.
func (s *DepositService) ListDeposits(ctx context.Context, req *piggybankv1.ListDepositsRequest) (*piggybankv1.ListDepositsResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	accID, err := parseUUID("account_id", req.GetAccountId())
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
	res := &piggybankv1.ListDepositsResponse{Deposits: []*piggybankv1.Deposit{}}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		if _, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: accID, UserID: user.ID}); errors.Is(err, pgx.ErrNoRows) {
			return NotFound("account")
		} else if err != nil {
			return err
		}
		rows, err := q.ListDeposits(ctx, sqlc.ListDepositsParams{
			UserID: user.ID, AccountID: uuid.NullUUID{UUID: accID, Valid: true},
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
		out, err := depositViews(ctx, q, user.ID, rows)
		if err != nil {
			return err
		}
		res.Deposits = out
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return res, nil
}

// depositViews converts deposits and adds their written lines (one query for all).
func depositViews(ctx context.Context, q *sqlc.Queries, userID uuid.UUID, deps []sqlc.Deposit) ([]*piggybankv1.Deposit, error) {
	out := make([]*piggybankv1.Deposit, 0, len(deps))
	if len(deps) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(deps))
	accIDs := map[uuid.UUID]struct{}{}
	for i, d := range deps {
		ids[i] = d.ID
		accIDs[d.AccountID] = struct{}{}
	}
	rows, err := q.ListDepositLines(ctx, sqlc.ListDepositLinesParams{DepositIds: ids, UserID: userID})
	if err != nil {
		return nil, err
	}
	byDeposit := map[uuid.UUID][]*piggybankv1.AllocationResultLine{}
	for _, r := range rows {
		byDeposit[r.DepositID.UUID] = append(byDeposit[r.DepositID.UUID],
			&piggybankv1.AllocationResultLine{EnvelopeId: r.EnvelopeID.String(), AmountMinor: r.AmountMinor})
	}
	currency := map[uuid.UUID]string{}
	for id := range accIDs {
		a, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: id, UserID: userID})
		if err != nil {
			return nil, err
		}
		currency[id] = a.CurrencyCode
	}
	for _, d := range deps {
		lines := byDeposit[d.ID]
		if lines == nil {
			lines = []*piggybankv1.AllocationResultLine{}
		}
		out = append(out, depositToProto(d, currency[d.AccountID], lines))
	}
	return out, nil
}
