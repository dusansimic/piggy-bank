// Package service holds the Connect service handlers.
package service

import (
	"context"

	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
)

// HealthService is the placeholder service from phase P0. It is removed in P3.
type HealthService struct {
	piggybankv1connect.UnimplementedHealthServiceHandler
}

// Check always reports "ok".
func (HealthService) Check(context.Context, *piggybankv1.CheckRequest) (*piggybankv1.CheckResponse, error) {
	return &piggybankv1.CheckResponse{Status: "ok"}, nil
}
