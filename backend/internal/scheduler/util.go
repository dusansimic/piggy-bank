package scheduler

import (
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/dusansimic/piggy-bank/backend/internal/period"
)

func pgDate(d period.Date) pgtype.Date { return pgtype.Date{Time: d.Time(), Valid: true} }

func pgDatePtr(d *period.Date) pgtype.Date {
	if d == nil {
		return pgtype.Date{}
	}
	return pgDate(*d)
}

func pgText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }
