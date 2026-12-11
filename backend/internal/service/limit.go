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
	"github.com/dusansimic/piggy-bank/backend/internal/period"
)

// LimitService implements piggybankv1connect.LimitServiceHandler.
type LimitService struct {
	piggybankv1connect.UnimplementedLimitServiceHandler

	store *db.Store
	clock Clock
}

// NewLimitService returns the LimitService.
func NewLimitService(store *db.Store, clock Clock) *LimitService {
	return &LimitService{store: store, clock: clock}
}

func limitPeriodFromProto(p piggybankv1.LimitPeriod) (sqlc.LimitPeriod, bool) {
	switch p {
	case piggybankv1.LimitPeriod_LIMIT_PERIOD_WEEK:
		return sqlc.LimitPeriodWeek, true
	case piggybankv1.LimitPeriod_LIMIT_PERIOD_MONTH:
		return sqlc.LimitPeriodMonth, true
	case piggybankv1.LimitPeriod_LIMIT_PERIOD_YEAR:
		return sqlc.LimitPeriodYear, true
	case piggybankv1.LimitPeriod_LIMIT_PERIOD_ROLLING_DAYS:
		return sqlc.LimitPeriodRollingDays, true
	}
	return "", false
}

func limitPeriodToProto(p sqlc.LimitPeriod) piggybankv1.LimitPeriod {
	switch p {
	case sqlc.LimitPeriodWeek:
		return piggybankv1.LimitPeriod_LIMIT_PERIOD_WEEK
	case sqlc.LimitPeriodMonth:
		return piggybankv1.LimitPeriod_LIMIT_PERIOD_MONTH
	case sqlc.LimitPeriodYear:
		return piggybankv1.LimitPeriod_LIMIT_PERIOD_YEAR
	case sqlc.LimitPeriodRollingDays:
		return piggybankv1.LimitPeriod_LIMIT_PERIOD_ROLLING_DAYS
	}
	return piggybankv1.LimitPeriod_LIMIT_PERIOD_UNSPECIFIED
}

// weekStartOf is the first day of the week of the user as the 0=Sunday..6=Saturday number
// that the usage query takes.
func weekStartOf(u sqlc.User) int32 { return int32(u.WeekStart) % 7 }

// limitUsageViews converts usage rows. The end date of the query is exclusive: the API sends
// it inclusive. One query reads account and currency of all envelopes.
func limitUsageViews(ctx context.Context, q *sqlc.Queries, userID uuid.UUID, rows []sqlc.ListLimitUsageRow) ([]*piggybankv1.LimitUsage, error) {
	out := make([]*piggybankv1.LimitUsage, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.EnvelopeID
	}
	envs, err := q.ListEnvelopesByIDs(ctx, sqlc.ListEnvelopesByIDsParams{Ids: ids, UserID: userID})
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]sqlc.ListEnvelopesByIDsRow, len(envs))
	for _, e := range envs {
		byID[e.ID] = e
	}
	for _, r := range rows {
		e := byID[r.EnvelopeID]
		u := &piggybankv1.LimitUsage{
			LimitId: r.ID.String(), EnvelopeId: r.EnvelopeID.String(), AccountId: e.AccountID.String(),
			Period:  limitPeriodToProto(r.Period),
			Limit:   &piggybankv1.Money{AmountMinor: r.AmountMinor, CurrencyCode: e.CurrencyCode},
			Spent:   &piggybankv1.Money{AmountMinor: r.SpentMinor, CurrencyCode: e.CurrencyCode},
			StartOn: dateString(r.StartOn),
			EndOn:   period.FromTime(r.EndOn.Time).AddDays(-1).String(),
		}
		if r.RollingDays.Valid {
			u.RollingDays = r.RollingDays.Int32
		}
		out = append(out, u)
	}
	return out, nil
}

// SetLimit creates or replaces the limit of one envelope for one period kind.
func (s *LimitService) SetLimit(ctx context.Context, req *piggybankv1.SetLimitRequest) (*piggybankv1.SetLimitResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	envID, err := parseUUID("envelope_id", req.GetEnvelopeId())
	if err != nil {
		return nil, err
	}
	kind, ok := limitPeriodFromProto(req.GetPeriod())
	if !ok {
		return nil, InvalidArgument("period", "must be set to a valid period")
	}
	days := pgtype.Int4{}
	if kind == sqlc.LimitPeriodRollingDays {
		if req.GetRollingDays() < 1 || req.GetRollingDays() > 366 {
			return nil, InvalidArgument("rolling_days", "must be between 1 and 366")
		}
		days = pgtype.Int4{Int32: req.GetRollingDays(), Valid: true}
	} else if req.GetRollingDays() != 0 {
		return nil, InvalidArgument("rolling_days", "must be 0 unless the period is rolling days")
	}
	if err := checkPositiveAmount("amount_minor", req.GetAmountMinor()); err != nil {
		return nil, err
	}

	var out *piggybankv1.LimitUsage
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		e, err := q.GetEnvelope(ctx, sqlc.GetEnvelopeParams{ID: envID, UserID: user.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("envelope")
		}
		if err != nil {
			return err
		}
		if e.Envelope.ArchivedAt.Valid {
			return InvalidArgument("envelope_id", "envelope is archived")
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		l, err := q.UpsertLimit(ctx, sqlc.UpsertLimitParams{
			ID: id, LimitPeriod: kind, Days: days, AmountMinor: req.GetAmountMinor(), EnvelopeID: envID, UserID: user.ID,
		})
		if err != nil {
			return err
		}
		rows, err := q.ListLimitUsage(ctx, sqlc.ListLimitUsageParams{
			Today: pgDate(userToday(user, s.clock)), WeekStart: weekStartOf(user), UserID: user.ID,
			EnvelopeIds: []uuid.UUID{envID},
		})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.ID != l.ID {
				continue
			}
			views, err := limitUsageViews(ctx, q, user.ID, []sqlc.ListLimitUsageRow{r})
			if err != nil {
				return err
			}
			out = views[0]
			return nil
		}
		return NotFound("limit")
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.SetLimitResponse{Usage: out}, nil
}

// DeleteLimit deletes a limit.
func (s *LimitService) DeleteLimit(ctx context.Context, req *piggybankv1.DeleteLimitRequest) (*piggybankv1.DeleteLimitResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("limit_id", req.GetLimitId())
	if err != nil {
		return nil, err
	}
	n, err := s.store.DeleteLimit(ctx, sqlc.DeleteLimitParams{ID: id, UserID: user.ID})
	if err != nil {
		return nil, MapError(err)
	}
	if n == 0 {
		return nil, NotFound("limit")
	}
	return &piggybankv1.DeleteLimitResponse{}, nil
}

// ListLimitUsage returns limits with spending in the current period. Today comes from the
// time zone of the user.
func (s *LimitService) ListLimitUsage(ctx context.Context, req *piggybankv1.ListLimitUsageRequest) (*piggybankv1.ListLimitUsageResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	accID, err := optionalUUID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	res := &piggybankv1.ListLimitUsageResponse{}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		if accID.Valid {
			if _, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: accID.UUID, UserID: user.ID}); errors.Is(err, pgx.ErrNoRows) {
				return NotFound("account")
			} else if err != nil {
				return err
			}
		}
		rows, err := q.ListLimitUsage(ctx, sqlc.ListLimitUsageParams{
			Today: pgDate(userToday(user, s.clock)), WeekStart: weekStartOf(user), UserID: user.ID, AccountID: accID,
		})
		if err != nil {
			return err
		}
		res.Usages, err = limitUsageViews(ctx, q, user.ID, rows)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return res, nil
}
