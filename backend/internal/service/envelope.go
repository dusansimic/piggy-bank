package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
	"github.com/dusansimic/piggy-bank/backend/internal/money"
)

// colorPattern is the shape of a palette token (the palette itself lives in the frontend).
var colorPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// EnvelopeService implements piggybankv1connect.EnvelopeServiceHandler.
type EnvelopeService struct {
	piggybankv1connect.UnimplementedEnvelopeServiceHandler

	store *db.Store
	clock Clock
}

// NewEnvelopeService returns the EnvelopeService.
func NewEnvelopeService(store *db.Store, clock Clock) *EnvelopeService {
	return &EnvelopeService{store: store, clock: clock}
}

func parseColor(s string) (string, error) {
	if s == "" {
		return defaultColor, nil
	}
	if len(s) > maxColorLen || !colorPattern.MatchString(s) {
		return "", InvalidArgument("color", "must be a palette token such as \"slate\"")
	}
	return s, nil
}

// envelopeView reads one envelope and its balance.
func envelopeView(ctx context.Context, q *sqlc.Queries, userID, envelopeID uuid.UUID) (*piggybankv1.Envelope, error) {
	e, err := q.GetEnvelope(ctx, sqlc.GetEnvelopeParams{ID: envelopeID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, NotFound("envelope")
	}
	if err != nil {
		return nil, err
	}
	bal, err := q.GetEnvelopeBalance(ctx, sqlc.GetEnvelopeBalanceParams{EnvelopeID: envelopeID, UserID: userID})
	if err != nil {
		return nil, err
	}
	return &piggybankv1.Envelope{
		Id: e.Envelope.ID.String(), AccountId: e.Envelope.AccountID.String(), Name: e.Envelope.Name, Color: e.Envelope.Color,
		SortOrder: e.Envelope.SortOrder, Archived: e.Envelope.ArchivedAt.Valid,
		Balance: &piggybankv1.Money{AmountMinor: bal, CurrencyCode: e.CurrencyCode},
	}, nil
}

// CreateEnvelope adds an envelope to an account. It is placed last.
func (s *EnvelopeService) CreateEnvelope(ctx context.Context, req *piggybankv1.CreateEnvelopeRequest) (*piggybankv1.CreateEnvelopeResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	accID, err := parseUUID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	name, err := requireText("name", req.GetName(), maxNameLen)
	if err != nil {
		return nil, err
	}
	color, err := parseColor(req.GetColor())
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.Envelope
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		if _, err := accountForWrite(ctx, q, user.ID, accID); err != nil {
			return err
		}
		existing, err := q.ListEnvelopesByAccount(ctx, sqlc.ListEnvelopesByAccountParams{AccountID: accID, UserID: user.ID, IncludeArchived: true})
		if err != nil {
			return err
		}
		var next int32
		for _, e := range existing {
			next = max(next, e.SortOrder)
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		env, err := q.CreateEnvelope(ctx, sqlc.CreateEnvelopeParams{ID: id, AccountID: accID, UserID: user.ID, Name: name, Color: color, SortOrder: next + 1})
		if isUniqueViolation(err, envelopeNameKey) {
			return InvalidArgument("name", "an envelope with this name already exists in the account")
		}
		if err != nil {
			return err
		}
		out, err = envelopeView(ctx, q, user.ID, env.ID)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.CreateEnvelopeResponse{Envelope: out}, nil
}

// UpdateEnvelope changes name and color.
func (s *EnvelopeService) UpdateEnvelope(ctx context.Context, req *piggybankv1.UpdateEnvelopeRequest) (*piggybankv1.UpdateEnvelopeResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("envelope_id", req.GetEnvelopeId())
	if err != nil {
		return nil, err
	}
	name, err := requireText("name", req.GetName(), maxNameLen)
	if err != nil {
		return nil, err
	}
	color, err := parseColor(req.GetColor())
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.Envelope
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		_, err := q.UpdateEnvelope(ctx, sqlc.UpdateEnvelopeParams{ID: id, UserID: user.ID, Name: name, Color: color})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("envelope")
		}
		if isUniqueViolation(err, envelopeNameKey) {
			return InvalidArgument("name", "an envelope with this name already exists in the account")
		}
		if err != nil {
			return err
		}
		out, err = envelopeView(ctx, q, user.ID, id)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.UpdateEnvelopeResponse{Envelope: out}, nil
}

// ReorderEnvelopes sets sort_order from the order of the given IDs. Every active envelope of
// the account must be in the list. Archived envelopes may be left out: they go last.
func (s *EnvelopeService) ReorderEnvelopes(ctx context.Context, req *piggybankv1.ReorderEnvelopesRequest) (*piggybankv1.ReorderEnvelopesResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	accID, err := parseUUID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	if len(req.GetEnvelopeIds()) > 1000 {
		return nil, InvalidArgument("envelope_ids", "has too many ids")
	}
	ids := make([]uuid.UUID, len(req.GetEnvelopeIds()))
	for i, s := range req.GetEnvelopeIds() {
		if ids[i], err = parseUUID(fmt.Sprintf("envelope_ids[%d]", i), s); err != nil {
			return nil, err
		}
	}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		if _, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: accID, UserID: user.ID}); errors.Is(err, pgx.ErrNoRows) {
			return NotFound("account")
		} else if err != nil {
			return err
		}
		all, err := q.ListEnvelopesByAccount(ctx, sqlc.ListEnvelopesByAccountParams{AccountID: accID, UserID: user.ID, IncludeArchived: true})
		if err != nil {
			return err
		}
		inAccount := make(map[uuid.UUID]sqlc.Envelope, len(all))
		for _, e := range all {
			inAccount[e.ID] = e
		}
		seen := make(map[uuid.UUID]struct{}, len(ids))
		for i, id := range ids {
			f := fmt.Sprintf("envelope_ids[%d]", i)
			if _, ok := inAccount[id]; !ok {
				return notFoundField(f, "envelope")
			}
			if _, dup := seen[id]; dup {
				return InvalidArgument(f, "envelope is listed more than once")
			}
			seen[id] = struct{}{}
		}
		for _, e := range all { // the rest: archived ones go last, active ones are an error
			if _, ok := seen[e.ID]; ok {
				continue
			}
			if !e.ArchivedAt.Valid {
				return InvalidArgument("envelope_ids", "must list every active envelope of the account")
			}
			ids = append(ids, e.ID)
		}
		_, err = q.ReorderEnvelopes(ctx, sqlc.ReorderEnvelopesParams{AccountID: accID, UserID: user.ID, Ids: ids})
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.ReorderEnvelopesResponse{}, nil
}

// ArchiveEnvelope archives an envelope with balance 0 and no active recurring expense, and
// removes it from split presets (rule 7.5).
func (s *EnvelopeService) ArchiveEnvelope(ctx context.Context, req *piggybankv1.ArchiveEnvelopeRequest) (*piggybankv1.ArchiveEnvelopeResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("envelope_id", req.GetEnvelopeId())
	if err != nil {
		return nil, err
	}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		e, err := q.GetEnvelope(ctx, sqlc.GetEnvelopeParams{ID: id, UserID: user.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("envelope")
		}
		if err != nil {
			return err
		}
		if e.Envelope.ArchivedAt.Valid {
			return nil
		}
		bal, err := q.GetEnvelopeBalance(ctx, sqlc.GetEnvelopeBalanceParams{EnvelopeID: id, UserID: user.ID})
		if err != nil {
			return err
		}
		active, err := q.CountActiveRecurringForEnvelope(ctx, sqlc.CountActiveRecurringForEnvelopeParams{EnvelopeID: id, UserID: user.ID})
		if err != nil {
			return err
		}
		if bal != 0 || active > 0 {
			cur, err := currencyOf(ctx, q, e.CurrencyCode)
			if err != nil {
				return err
			}
			return FailedPrecondition(archiveReason(e.Envelope.Name, bal, active, cur))
		}
		if _, err := q.SetEnvelopeArchived(ctx, sqlc.SetEnvelopeArchivedParams{Archived: true, ID: id, UserID: user.ID}); err != nil {
			return err
		}
		return q.DeletePresetItemsByEnvelope(ctx, sqlc.DeletePresetItemsByEnvelopeParams{EnvelopeID: id, UserID: user.ID})
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.ArchiveEnvelopeResponse{}, nil
}

// DeleteEnvelope hard deletes an envelope that has no ledger entries.
func (s *EnvelopeService) DeleteEnvelope(ctx context.Context, req *piggybankv1.DeleteEnvelopeRequest) (*piggybankv1.DeleteEnvelopeResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("envelope_id", req.GetEnvelopeId())
	if err != nil {
		return nil, err
	}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		if _, err := q.GetEnvelope(ctx, sqlc.GetEnvelopeParams{ID: id, UserID: user.ID}); errors.Is(err, pgx.ErrNoRows) {
			return NotFound("envelope")
		} else if err != nil {
			return err
		}
		has, err := q.EnvelopeHasEntries(ctx, sqlc.EnvelopeHasEntriesParams{ID: id, UserID: user.ID})
		if err != nil {
			return err
		}
		if has {
			return FailedPrecondition("envelope has ledger entries: archive it instead")
		}
		_, err = q.DeleteEnvelope(ctx, sqlc.DeleteEnvelopeParams{ID: id, UserID: user.ID})
		if isForeignKeyViolation(err) {
			return FailedPrecondition("envelope is used by a recurring expense: change or delete it first")
		}
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.DeleteEnvelopeResponse{}, nil
}

// writableEnvelope loads an envelope that accepts new money movements.
func writableEnvelope(ctx context.Context, q *sqlc.Queries, userID uuid.UUID, field, id string) (sqlc.GetEnvelopeRow, error) {
	eid, err := parseUUID(field, id)
	if err != nil {
		return sqlc.GetEnvelopeRow{}, err
	}
	e, err := q.GetEnvelope(ctx, sqlc.GetEnvelopeParams{ID: eid, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.GetEnvelopeRow{}, notFoundField(field, "envelope")
	}
	if err != nil {
		return sqlc.GetEnvelopeRow{}, err
	}
	if e.Envelope.ArchivedAt.Valid {
		return sqlc.GetEnvelopeRow{}, InvalidArgument(field, "envelope is archived")
	}
	return e, nil
}

// CreateTransfer moves money between two envelopes of the same account.
func (s *EnvelopeService) CreateTransfer(ctx context.Context, req *piggybankv1.CreateTransferRequest) (*piggybankv1.CreateTransferResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetFromEnvelopeId() != "" && req.GetFromEnvelopeId() == req.GetToEnvelopeId() {
		return nil, InvalidArgument("to_envelope_id", "must differ from from_envelope_id")
	}
	if err := checkPositiveAmount("amount_minor", req.GetAmountMinor()); err != nil {
		return nil, err
	}
	on, err := dateOrDefault("occurred_on", req.GetOccurredOn(), userToday(user, s.clock))
	if err != nil {
		return nil, err
	}
	note, err := optionalText("note", req.GetNote(), maxNoteLen)
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.Transfer
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		from, err := writableEnvelope(ctx, q, user.ID, "from_envelope_id", req.GetFromEnvelopeId())
		if err != nil {
			return err
		}
		to, err := writableEnvelope(ctx, q, user.ID, "to_envelope_id", req.GetToEnvelopeId())
		if err != nil {
			return err
		}
		if from.Envelope.AccountID != to.Envelope.AccountID {
			return InvalidArgument("to_envelope_id", "must be in the same account as from_envelope_id")
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		t, err := q.CreateTransfer(ctx, sqlc.CreateTransferParams{
			ID: id, FromEnvelopeID: from.Envelope.ID, ToEnvelopeID: to.Envelope.ID, AmountMinor: req.GetAmountMinor(),
			OccurredOn: pgDate(on), Note: note, AccountID: from.Envelope.AccountID, UserID: user.ID,
		})
		if err != nil {
			return err
		}
		for i, leg := range []struct {
			envelope uuid.UUID
			amount   int64
		}{{from.Envelope.ID, -req.GetAmountMinor()}, {to.Envelope.ID, req.GetAmountMinor()}} {
			entryID, err := uuid.NewV7()
			if err != nil {
				return err
			}
			n, err := q.InsertTransferEntry(ctx, sqlc.InsertTransferEntryParams{
				ID: entryID, AmountMinor: leg.amount, Position: int32(i), EnvelopeID: leg.envelope, TransferID: t.ID, UserID: user.ID, //nolint:gosec // 0 or 1
			})
			if err != nil {
				return err
			}
			if n != 1 {
				return NotFound("envelope")
			}
		}
		out = &piggybankv1.Transfer{
			Id: t.ID.String(), AccountId: t.AccountID.String(), FromEnvelopeId: t.FromEnvelopeID.String(), ToEnvelopeId: t.ToEnvelopeID.String(),
			Amount:     &piggybankv1.Money{AmountMinor: t.AmountMinor, CurrencyCode: from.CurrencyCode},
			OccurredOn: dateString(t.OccurredOn), Note: t.Note,
		}
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.CreateTransferResponse{Transfer: out}, nil
}

// DeleteTransfer deletes a transfer and its two ledger entries.
func (s *EnvelopeService) DeleteTransfer(ctx context.Context, req *piggybankv1.DeleteTransferRequest) (*piggybankv1.DeleteTransferResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("transfer_id", req.GetTransferId())
	if err != nil {
		return nil, err
	}
	n, err := s.store.DeleteTransfer(ctx, sqlc.DeleteTransferParams{ID: id, UserID: user.ID})
	if err != nil {
		return nil, MapError(err)
	}
	if n == 0 {
		return nil, NotFound("transfer")
	}
	return &piggybankv1.DeleteTransferResponse{}, nil
}

// CreateAdjustment writes a signed correction on one envelope. A note is required.
func (s *EnvelopeService) CreateAdjustment(ctx context.Context, req *piggybankv1.CreateAdjustmentRequest) (*piggybankv1.CreateAdjustmentResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	amount := req.GetAmountMinor()
	if amount == 0 {
		return nil, InvalidArgument("amount_minor", "must not be 0")
	}
	if err := money.CheckAmount(amount); err != nil {
		return nil, InvalidArgumentf("amount_minor", "must be between -%d and %d", money.MaxAmount, money.MaxAmount)
	}
	note, err := requireText("note", req.GetNote(), maxAdjustNoteLen)
	if err != nil {
		return nil, err
	}
	on, err := dateOrDefault("occurred_on", req.GetOccurredOn(), userToday(user, s.clock))
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.Adjustment
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		e, err := writableEnvelope(ctx, q, user.ID, "envelope_id", req.GetEnvelopeId())
		if err != nil {
			return err
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		le, err := q.InsertAdjustment(ctx, sqlc.InsertAdjustmentParams{
			ID: id, OccurredOn: pgDate(on), AmountMinor: amount, Note: note, EnvelopeID: e.Envelope.ID, UserID: user.ID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("envelope")
		}
		if err != nil {
			return err
		}
		out = &piggybankv1.Adjustment{
			Id: le.ID.String(), AccountId: le.AccountID.String(), EnvelopeId: le.EnvelopeID.String(),
			Amount:     &piggybankv1.Money{AmountMinor: le.AmountMinor, CurrencyCode: e.CurrencyCode},
			OccurredOn: dateString(le.OccurredOn), Note: le.Note,
		}
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.CreateAdjustmentResponse{Adjustment: out}, nil
}

// DeleteAdjustment deletes an adjustment by its ledger entry id.
func (s *EnvelopeService) DeleteAdjustment(ctx context.Context, req *piggybankv1.DeleteAdjustmentRequest) (*piggybankv1.DeleteAdjustmentResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("adjustment_id", req.GetAdjustmentId())
	if err != nil {
		return nil, err
	}
	n, err := s.store.DeleteAdjustment(ctx, sqlc.DeleteAdjustmentParams{ID: id, UserID: user.ID})
	if err != nil {
		return nil, MapError(err)
	}
	if n == 0 {
		return nil, NotFound("adjustment")
	}
	return &piggybankv1.DeleteAdjustmentResponse{}, nil
}
