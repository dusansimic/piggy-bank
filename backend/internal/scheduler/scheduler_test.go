package scheduler

import (
	"errors"
	"testing"

	"connectrpc.com/connect/v2"

	"github.com/dusansimic/piggy-bank/backend/internal/period"
)

func TestErrorText(t *testing.T) {
	on := period.NewDate(2026, 3, 31)
	api := &occurrenceError{on: on, err: connect.NewError(connect.CodeInvalidArgument, "lines[0].envelope_id: envelope is archived")}
	if got, want := errorText(api), "Could not create the expense for 2026-03-31: lines[0].envelope_id: envelope is archived"; got != want {
		t.Errorf("got %q", got)
	}
	internal := &occurrenceError{on: on, err: errors.New("pq: syntax error at SELECT secret")}
	if got, want := errorText(internal), "Could not create the expense for 2026-03-31: internal error"; got != want {
		t.Errorf("got %q", got)
	}
	if got := errorText(errors.New("x")); got != "Could not create the expense: internal error" {
		t.Errorf("got %q", got)
	}
}
