package service

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
)

const presetNameKey = "split_presets_account_id_name_key"

// SplitPresetService implements piggybankv1connect.SplitPresetServiceHandler.
type SplitPresetService struct {
	piggybankv1connect.UnimplementedSplitPresetServiceHandler

	store *db.Store
}

// NewSplitPresetService returns the SplitPresetService.
func NewSplitPresetService(store *db.Store) *SplitPresetService {
	return &SplitPresetService{store: store}
}

func presetItemToProto(r sqlc.ListPresetItemsRow) *piggybankv1.AllocationItem {
	it := &piggybankv1.AllocationItem{EnvelopeId: r.EnvelopeID.String()}
	if r.Mode == sqlc.SplitModeFixed {
		it.Rule = &piggybankv1.AllocationItem_FixedMinor{FixedMinor: r.Value}
	} else {
		it.Rule = &piggybankv1.AllocationItem_RatioWeight{RatioWeight: uint32(r.Value)} //nolint:gosec // <= MaxWeight by CHECK in Go
	}
	return it
}

func presetToProto(p sqlc.SplitPreset, items []sqlc.ListPresetItemsRow) *piggybankv1.SplitPreset {
	out := &piggybankv1.SplitPreset{Id: p.ID.String(), AccountId: p.AccountID.String(), Name: p.Name, IsDefault: p.IsDefault, Items: []*piggybankv1.AllocationItem{}}
	for _, r := range items {
		out.Items = append(out.Items, presetItemToProto(r))
	}
	return out
}

// loadPresets reads presets (all of the account) with items in one pass.
func loadPresets(ctx context.Context, q *sqlc.Queries, userID, accountID uuid.UUID) ([]*piggybankv1.SplitPreset, error) {
	acc := uuid.NullUUID{UUID: accountID, Valid: true}
	presets, err := q.ListSplitPresets(ctx, sqlc.ListSplitPresetsParams{UserID: userID, AccountID: acc})
	if err != nil {
		return nil, err
	}
	items, err := q.ListPresetItems(ctx, sqlc.ListPresetItemsParams{UserID: userID, AccountID: acc})
	if err != nil {
		return nil, err
	}
	byPreset := map[uuid.UUID][]sqlc.ListPresetItemsRow{}
	for _, it := range items {
		byPreset[it.PresetID] = append(byPreset[it.PresetID], it)
	}
	out := make([]*piggybankv1.SplitPreset, len(presets))
	for i, p := range presets {
		out[i] = presetToProto(p, byPreset[p.ID])
	}
	return out, nil
}

func insertPresetItems(ctx context.Context, q *sqlc.Queries, userID, presetID uuid.UUID, items []allocItem) error {
	for i, it := range items {
		p := sqlc.InsertPresetItemParams{Mode: sqlc.SplitModeRatio, Value: it.Weight, Position: int32(i), PresetID: presetID, UserID: userID, EnvelopeID: it.EnvelopeID} //nolint:gosec // i < 100
		if it.Fixed > 0 {
			p.Mode, p.Value = sqlc.SplitModeFixed, it.Fixed
		}
		n, err := q.InsertPresetItem(ctx, p)
		if err != nil {
			return err
		}
		if n != 1 {
			return NotFound("envelope")
		}
	}
	return nil
}

// ListSplitPresets returns all presets of an account.
func (s *SplitPresetService) ListSplitPresets(ctx context.Context, req *piggybankv1.ListSplitPresetsRequest) (*piggybankv1.ListSplitPresetsResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	accID, err := parseUUID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	res := &piggybankv1.ListSplitPresetsResponse{}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		if _, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: accID, UserID: user.ID}); errors.Is(err, pgx.ErrNoRows) {
			return NotFound("account")
		} else if err != nil {
			return err
		}
		res.Presets, err = loadPresets(ctx, q, user.ID, accID)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	if res.Presets == nil {
		res.Presets = []*piggybankv1.SplitPreset{}
	}
	return res, nil
}

// CreateSplitPreset creates a preset. Setting is_default clears the flag of the others.
func (s *SplitPresetService) CreateSplitPreset(ctx context.Context, req *piggybankv1.CreateSplitPresetRequest) (*piggybankv1.CreateSplitPresetResponse, error) {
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
	var out *piggybankv1.SplitPreset
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		if _, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: accID, UserID: user.ID}); errors.Is(err, pgx.ErrNoRows) {
			return NotFound("account")
		} else if err != nil {
			return err
		}
		items, err := resolveAllocItems(ctx, q, user.ID, accID, req.GetItems(), false)
		if err != nil {
			return err
		}
		if req.GetIsDefault() {
			if err := q.ClearDefaultPresets(ctx, accID); err != nil {
				return err
			}
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		p, err := q.CreateSplitPreset(ctx, sqlc.CreateSplitPresetParams{ID: id, Name: name, IsDefault: req.GetIsDefault(), AccountID: accID, UserID: user.ID})
		if isUniqueViolation(err, presetNameKey) {
			return InvalidArgument("name", "a preset with this name already exists in the account")
		}
		if err != nil {
			return err
		}
		if err := insertPresetItems(ctx, q, user.ID, p.ID, items); err != nil {
			return err
		}
		out, err = readPreset(ctx, q, user.ID, p)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.CreateSplitPresetResponse{Preset: out}, nil
}

func readPreset(ctx context.Context, q *sqlc.Queries, userID uuid.UUID, p sqlc.SplitPreset) (*piggybankv1.SplitPreset, error) {
	all, err := loadPresets(ctx, q, userID, p.AccountID)
	if err != nil {
		return nil, err
	}
	for _, v := range all {
		if v.Id == p.ID.String() {
			return v, nil
		}
	}
	return nil, pgx.ErrNoRows
}

// UpdateSplitPreset replaces name, default flag and items.
func (s *SplitPresetService) UpdateSplitPreset(ctx context.Context, req *piggybankv1.UpdateSplitPresetRequest) (*piggybankv1.UpdateSplitPresetResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("preset_id", req.GetPresetId())
	if err != nil {
		return nil, err
	}
	name, err := requireText("name", req.GetName(), maxNameLen)
	if err != nil {
		return nil, err
	}
	var out *piggybankv1.SplitPreset
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		old, err := q.GetSplitPreset(ctx, sqlc.GetSplitPresetParams{ID: id, UserID: user.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("preset")
		}
		if err != nil {
			return err
		}
		items, err := resolveAllocItems(ctx, q, user.ID, old.AccountID, req.GetItems(), false)
		if err != nil {
			return err
		}
		if req.GetIsDefault() {
			if err := q.ClearDefaultPresets(ctx, old.AccountID); err != nil {
				return err
			}
		}
		p, err := q.UpdateSplitPreset(ctx, sqlc.UpdateSplitPresetParams{Name: name, ID: id, UserID: user.ID})
		if isUniqueViolation(err, presetNameKey) {
			return InvalidArgument("name", "a preset with this name already exists in the account")
		}
		if err != nil {
			return err
		}
		if _, err := q.SetPresetDefault(ctx, sqlc.SetPresetDefaultParams{IsDefault: req.GetIsDefault(), ID: id, UserID: user.ID}); err != nil {
			return err
		}
		p.IsDefault = req.GetIsDefault()
		if err := q.DeletePresetItems(ctx, sqlc.DeletePresetItemsParams{PresetID: id, UserID: user.ID}); err != nil {
			return err
		}
		if err := insertPresetItems(ctx, q, user.ID, id, items); err != nil {
			return err
		}
		out, err = readPreset(ctx, q, user.ID, p)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.UpdateSplitPresetResponse{Preset: out}, nil
}

// DeleteSplitPreset deletes a preset.
func (s *SplitPresetService) DeleteSplitPreset(ctx context.Context, req *piggybankv1.DeleteSplitPresetRequest) (*piggybankv1.DeleteSplitPresetResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("preset_id", req.GetPresetId())
	if err != nil {
		return nil, err
	}
	n, err := s.store.DeleteSplitPreset(ctx, sqlc.DeleteSplitPresetParams{ID: id, UserID: user.ID})
	if err != nil {
		return nil, MapError(err)
	}
	if n == 0 {
		return nil, NotFound("preset")
	}
	return &piggybankv1.DeleteSplitPresetResponse{}, nil
}
