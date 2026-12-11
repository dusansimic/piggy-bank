-- name: UpsertLimit :one
-- Ownership check inside the insert. One limit per envelope, period and day count.
INSERT INTO envelope_limits (id, envelope_id, period, rolling_days, amount_minor)
SELECT @id::uuid, e.id, @limit_period::limit_period, sqlc.narg(days)::int, @amount_minor::bigint
FROM envelopes e
JOIN accounts a ON a.id = e.account_id
WHERE e.id = @envelope_id AND a.user_id = @user_id
ON CONFLICT ON CONSTRAINT envelope_limits_envelope_id_period_rolling_days_key DO UPDATE SET amount_minor = EXCLUDED.amount_minor
RETURNING id, envelope_id, period, rolling_days, amount_minor, created_at;

-- name: GetLimit :one
SELECT l.id, l.envelope_id, l.period, l.rolling_days, l.amount_minor, l.created_at FROM envelope_limits l
JOIN envelopes e ON e.id = l.envelope_id
JOIN accounts a ON a.id = e.account_id
WHERE l.id = @id AND a.user_id = @user_id;

-- name: DeleteLimit :execrows
DELETE FROM envelope_limits l USING envelopes e, accounts a
WHERE l.id = @id AND e.id = l.envelope_id AND a.id = e.account_id AND a.user_id = @user_id;

-- name: ListLimitUsage :many
-- One round trip for all limits of the user. today comes from the user time zone (or the draft
-- expense date for "what if" checks); week_start is 0=Sun..6=Sat. account_id and envelope_ids
-- are optional filters. Archived envelopes are skipped.
WITH bounds AS (
  SELECT l.id, l.envelope_id, l.period, l.rolling_days, l.amount_minor,
    (CASE l.period
      WHEN 'week'  THEN sqlc.arg(today)::date - ((EXTRACT(DOW FROM sqlc.arg(today)::date)::int - sqlc.arg(week_start)::int + 7) % 7)
      WHEN 'month' THEN date_trunc('month', sqlc.arg(today)::date)::date
      WHEN 'year'  THEN date_trunc('year',  sqlc.arg(today)::date)::date
      ELSE sqlc.arg(today)::date - (l.rolling_days - 1)
    END)::date AS start_on
  FROM envelope_limits l
  JOIN envelopes e ON e.id = l.envelope_id
  JOIN accounts  a ON a.id = e.account_id
  WHERE a.user_id = @user_id AND e.archived_at IS NULL
    AND (sqlc.narg(account_id)::uuid IS NULL OR e.account_id = sqlc.narg(account_id))
    AND (sqlc.narg(envelope_ids)::uuid[] IS NULL OR e.id = ANY(sqlc.narg(envelope_ids)::uuid[]))
)
SELECT b.id, b.envelope_id, b.period, b.rolling_days, b.amount_minor, b.start_on,
       (CASE b.period
         WHEN 'week'  THEN b.start_on + 7
         WHEN 'month' THEN (b.start_on + interval '1 month')::date
         WHEN 'year'  THEN (b.start_on + interval '1 year')::date
         ELSE sqlc.arg(today)::date + 1
       END)::date AS end_on,
       COALESCE(-s.spent, 0)::bigint AS spent_minor
FROM bounds b
LEFT JOIN LATERAL (
  SELECT SUM(le.amount_minor) AS spent
  FROM ledger_entries le
  WHERE le.kind = 'expense'                       -- partial index ledger_envelope_spend
    AND le.envelope_id = b.envelope_id
    AND le.occurred_on >= b.start_on
    AND le.occurred_on <  CASE b.period WHEN 'week' THEN b.start_on + 7
                              WHEN 'month' THEN (b.start_on + interval '1 month')::date
                              WHEN 'year' THEN (b.start_on + interval '1 year')::date
                              ELSE sqlc.arg(today)::date + 1 END
) s ON true
ORDER BY b.envelope_id, b.period, b.rolling_days;
