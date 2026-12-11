-- name: CreateExpense :one
INSERT INTO expenses (id, user_id, occurred_on, description, note)
VALUES (@id, @user_id, @occurred_on, @description, @note)
RETURNING *;

-- name: CreateGeneratedExpense :one
-- Scheduler insert. No row returned when (recurring_expense_id, occurrence_on) already exists.
INSERT INTO expenses (id, user_id, occurred_on, description, note, recurring_expense_id, occurrence_on)
VALUES (@id, @user_id, @occurred_on, @description, @note, @recurring_expense_id, @occurrence_on)
ON CONFLICT (recurring_expense_id, occurrence_on) DO NOTHING
RETURNING *;

-- name: GetExpense :one
SELECT * FROM expenses WHERE id = @id AND user_id = @user_id;

-- name: UpdateExpense :one
-- Caller then replaces the lines (DeleteLedgerByExpense + InsertExpenseEntry).
UPDATE expenses
SET occurred_on = @occurred_on, description = @description, note = @note, updated_at = now()
WHERE id = @id AND user_id = @user_id
RETURNING *;

-- name: DeleteExpense :execrows
-- Ledger lines go with it (ON DELETE CASCADE).
DELETE FROM expenses WHERE id = @id AND user_id = @user_id;

-- name: ListExpenseLines :many
-- Lines of the given expenses (one or many) with envelope and currency info. Amounts are positive.
SELECT le.id, le.expense_id, le.envelope_id, le.account_id, (-le.amount_minor)::bigint AS amount_minor,
       le.position, e.name AS envelope_name, e.color AS envelope_color, a.currency_code
FROM ledger_entries le
JOIN envelopes e ON e.id = le.envelope_id
JOIN accounts a ON a.id = le.account_id
WHERE le.kind = 'expense' AND le.expense_id = ANY(@expense_ids::uuid[]) AND a.user_id = @user_id
ORDER BY le.expense_id, le.position;

-- name: ListExpenses :many
-- Filters are optional. Keyset pagination: cursor_* is the last row's (occurred_on, id); NULL for the first page.
-- text_query is a case-insensitive substring match on description and note.
SELECT x.* FROM expenses x
WHERE x.user_id = @user_id
  AND (sqlc.narg(from_date)::date IS NULL OR x.occurred_on >= sqlc.narg(from_date)::date)
  AND (sqlc.narg(to_date)::date IS NULL OR x.occurred_on <= sqlc.narg(to_date)::date)
  AND (sqlc.narg(account_id)::uuid IS NULL OR EXISTS (
        SELECT 1 FROM ledger_entries le
        WHERE le.expense_id = x.id AND le.kind = 'expense' AND le.account_id = sqlc.narg(account_id)))
  AND (sqlc.narg(envelope_id)::uuid IS NULL OR EXISTS (
        SELECT 1 FROM ledger_entries le
        WHERE le.expense_id = x.id AND le.kind = 'expense' AND le.envelope_id = sqlc.narg(envelope_id)))
  AND (sqlc.narg(text_query)::text IS NULL
       OR strpos(lower(x.description), lower(sqlc.narg(text_query)::text)) > 0
       OR strpos(lower(x.note), lower(sqlc.narg(text_query)::text)) > 0)
  AND (sqlc.narg(cursor_date)::date IS NULL
       OR (x.occurred_on, x.id) < (sqlc.narg(cursor_date)::date, sqlc.narg(cursor_id)::uuid))
ORDER BY x.occurred_on DESC, x.id DESC
LIMIT @page_size;
