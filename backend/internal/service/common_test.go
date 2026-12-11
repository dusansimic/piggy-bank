package service_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/dusansimic/piggy-bank/backend/internal/service"
)

func TestMapError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want connect.Code
	}{
		{"connect error kept", service.NotFound("account"), connect.CodeNotFound},
		{"wrapped connect error", fmt.Errorf("x: %w", service.PermissionDenied("no")), connect.CodePermissionDenied},
		{"no rows", fmt.Errorf("get: %w", pgx.ErrNoRows), connect.CodeNotFound},
		{"unique", &pgconn.PgError{Code: "23505"}, connect.CodeAlreadyExists},
		{"foreign key", &pgconn.PgError{Code: "23503"}, connect.CodeFailedPrecondition},
		{"check", &pgconn.PgError{Code: "23514"}, connect.CodeInvalidArgument},
		{"serialization", &pgconn.PgError{Code: "40001"}, connect.CodeAborted},
		{"canceled", context.Canceled, connect.CodeCanceled},
		{"deadline", context.DeadlineExceeded, connect.CodeDeadlineExceeded},
		{"other", errors.New("boom: secret detail"), connect.CodeInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := service.MapError(tt.err)
			if connect.CodeOf(got) != tt.want {
				t.Fatalf("code = %v, want %v", connect.CodeOf(got), tt.want)
			}
			if tt.want == connect.CodeInternal {
				cerr, _ := errors.AsType[*connect.Error](got)
				if cerr.Message() != "internal error" {
					t.Fatalf("internal message leaks detail: %q", cerr.Message())
				}
				if !errors.Is(got, tt.err) {
					t.Fatal("cause must stay available for logging")
				}
			}
		})
	}
	if service.MapError(nil) != nil {
		t.Fatal("MapError(nil) must be nil")
	}
}

func TestInvalidArgumentHasFieldPath(t *testing.T) {
	err := service.InvalidArgument("lines[2].amount_minor", "must be greater than 0")
	if err.Code() != connect.CodeInvalidArgument || err.Message() != "lines[2].amount_minor: must be greater than 0" {
		t.Fatalf("got %v %q", err.Code(), err.Message())
	}
}

func TestValidateTimezone(t *testing.T) {
	for tz, ok := range map[string]bool{
		"Europe/Belgrade": true, "UTC": true, "America/New_York": true,
		"": false, "Local": false, "Mars/Olympus": false, "../etc/passwd": false,
	} {
		if err := service.ValidateTimezone(tz); (err == nil) != ok {
			t.Errorf("ValidateTimezone(%q) = %v, want ok=%v", tz, err, ok)
		}
	}
}
