package service

import (
	"context"

	"github.com/dusansimic/piggy-bank/backend/internal/db"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
)

// CurrencyService implements piggybankv1connect.CurrencyServiceHandler.
type CurrencyService struct {
	piggybankv1connect.UnimplementedCurrencyServiceHandler

	store *db.Store
}

// NewCurrencyService returns the CurrencyService.
func NewCurrencyService(store *db.Store) *CurrencyService { return &CurrencyService{store: store} }

// ListCurrencies returns all currencies ordered by code.
func (s *CurrencyService) ListCurrencies(ctx context.Context, _ *piggybankv1.ListCurrenciesRequest) (*piggybankv1.ListCurrenciesResponse, error) {
	rows, err := s.store.ListCurrencies(ctx)
	if err != nil {
		return nil, MapError(err)
	}
	res := &piggybankv1.ListCurrenciesResponse{Currencies: make([]*piggybankv1.Currency, len(rows))}
	for i, c := range rows {
		res.Currencies[i] = &piggybankv1.Currency{Code: c.Code, Name: c.Name, MinorUnits: int32(c.MinorUnits)}
	}
	return res, nil
}
