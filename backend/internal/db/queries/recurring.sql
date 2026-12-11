-- name: CreateRecurring :one
INSERT INTO recurring_expenses (id, user_id, description, note, freq, interval_n, start_on, end_on, next_index, next_run_on)
VALUES (@id, @user_id, @description, @note, @freq, @interval_n, @start_on, sqlc.narg(end_on),
        @next_index, sqlc.narg(next_run_on))
RETURNING *;

-- name: GetRecurring :one
SELECT * FROM recurring_expenses WHERE id = @id AND user_id = @user_id;

-- name: LockRecurring :one
-- Row lock for edits, skip and resume.
SELECT r.* FROM recurring_expenses r WHERE r.id = @id AND r.user_id = @user_id FOR UPDATE OF r;

-- name: ListRecurring :many
SELECT * FROM recurring_expenses WHERE user_id = @user_id ORDER BY created_at DESC, id DESC;

-- name: UpdateRecurring :one
UPDATE recurring_expenses
SET description = @description, note = @note, freq = @freq, interval_n = @interval_n,
    start_on = @start_on, end_on = sqlc.narg(end_on), next_index = @next_index,
    next_run_on = sqlc.narg(next_run_on), last_error = NULL, updated_at = now()
WHERE id = @id AND user_id = @user_id
RETURNING *;

-- name: SetRecurringPaused :one
UPDATE recurring_expenses
SET paused = @paused, next_index = @next_index, next_run_on = sqlc.narg(next_run_on), updated_at = now()
WHERE id = @id AND user_id = @user_id
RETURNING *;

-- name: SetRecurringSchedule :execrows
-- Scheduler / skip-next: new position. Clears last_error.
UPDATE recurring_expenses
SET next_index = @next_index, next_run_on = sqlc.narg(next_run_on), last_error = NULL, updated_at = now()
WHERE id = @id;

-- name: SetRecurringError :execrows
UPDATE recurring_expenses SET last_error = @last_error, updated_at = now() WHERE id = @id;

-- name: DeleteRecurring :execrows
-- Generated expenses stay; their link is nulled (ON DELETE SET NULL on both columns).
DELETE FROM recurring_expenses WHERE id = @id AND user_id = @user_id;

-- name: InsertRecurringLine :execrows
-- Envelope must be the user's and not archived.
INSERT INTO recurring_expense_lines (recurring_expense_id, envelope_id, amount_minor, position)
SELECT r.id, e.id, @amount_minor::bigint, @position::int
FROM recurring_expenses r
JOIN envelopes e ON e.id = @envelope_id
JOIN accounts a ON a.id = e.account_id AND a.user_id = r.user_id
WHERE r.id = @recurring_expense_id AND r.user_id = @user_id AND e.archived_at IS NULL;

-- name: DeleteRecurringLines :exec
DELETE FROM recurring_expense_lines l USING recurring_expenses r
WHERE l.recurring_expense_id = @recurring_expense_id AND r.id = l.recurring_expense_id AND r.user_id = @user_id;

-- name: ListRecurringLines :many
-- Lines of the given rules with envelope and currency info.
SELECT l.recurring_expense_id, l.envelope_id, l.amount_minor, l.position,
       e.name AS envelope_name, e.archived_at AS envelope_archived_at, a.id AS account_id, a.currency_code
FROM recurring_expense_lines l
JOIN envelopes e ON e.id = l.envelope_id
JOIN accounts a ON a.id = e.account_id
WHERE l.recurring_expense_id = ANY(@recurring_expense_ids::uuid[]) AND a.user_id = @user_id
ORDER BY l.recurring_expense_id, l.position;

-- name: ListRecurringLinesForScheduler :many
-- Scheduler variant: no user filter (the rule rows were locked by LockDueRecurring).
SELECT l.recurring_expense_id, l.envelope_id, l.amount_minor, l.position
FROM recurring_expense_lines l
WHERE l.recurring_expense_id = @recurring_expense_id
ORDER BY l.position;

-- name: LockDueRecurring :many
-- Scheduler. Due = next_run_on <= today in the owner's time zone. SKIP LOCKED makes several
-- server instances safe. now is the clock (injectable in tests). exclude_ids holds the rules the
-- current scheduler tick already handled (also failed ones): each rule runs at most once per tick,
-- so a batch loop always ends.
SELECT r.*, u.timezone
FROM recurring_expenses r
JOIN users u ON u.id = r.user_id
WHERE NOT r.paused
  AND r.next_run_on IS NOT NULL
  AND r.next_run_on <= timezone(u.timezone, sqlc.arg(now)::timestamptz)::date
  AND NOT (r.id = ANY(COALESCE(@exclude_ids::uuid[], '{}'::uuid[])))
ORDER BY r.next_run_on
LIMIT @batch_size
FOR UPDATE OF r SKIP LOCKED;
