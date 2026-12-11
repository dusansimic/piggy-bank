-- name: CreateDeposit :one
INSERT INTO deposits (id, account_id, occurred_on, amount_minor, note, rule)
SELECT @id, a.id, @occurred_on, @amount_minor, @note, @rule
FROM accounts a
WHERE a.id = @account_id AND a.user_id = @user_id
RETURNING *;

-- name: GetDeposit :one
SELECT d.* FROM deposits d
JOIN accounts a ON a.id = d.account_id
WHERE d.id = @id AND a.user_id = @user_id;

-- name: GetLastDeposit :one
-- "Repeat last" helper: newest deposit of an account.
SELECT d.* FROM deposits d
JOIN accounts a ON a.id = d.account_id
WHERE d.account_id = @account_id AND a.user_id = @user_id
ORDER BY d.occurred_on DESC, d.id DESC
LIMIT 1;

-- name: ListDeposits :many
-- Keyset pagination: pass the last row's (occurred_on, id) as cursor_*; both NULL for the first page.
SELECT d.* FROM deposits d
JOIN accounts a ON a.id = d.account_id
WHERE a.user_id = @user_id
  AND (sqlc.narg(account_id)::uuid IS NULL OR d.account_id = sqlc.narg(account_id))
  AND (sqlc.narg(cursor_date)::date IS NULL
       OR (d.occurred_on, d.id) < (sqlc.narg(cursor_date)::date, sqlc.narg(cursor_id)::uuid))
ORDER BY d.occurred_on DESC, d.id DESC
LIMIT @page_size;

-- name: UpdateDeposit :one
-- Caller then replaces the ledger entries (DeleteLedgerByDeposit + InsertDepositEntry).
UPDATE deposits d SET occurred_on = @occurred_on, amount_minor = @amount_minor, note = @note, rule = @rule
FROM accounts a
WHERE d.id = @id AND a.id = d.account_id AND a.user_id = @user_id
RETURNING d.*;

-- name: DeleteDeposit :execrows
-- Ledger entries go with it (ON DELETE CASCADE).
DELETE FROM deposits d USING accounts a
WHERE d.id = @id AND a.id = d.account_id AND a.user_id = @user_id;

-- name: ListDepositLines :many
-- Written ledger lines of the given deposits (zero allocations are not written), in item order.
SELECT le.deposit_id, le.envelope_id, le.amount_minor, le.position
FROM ledger_entries le
JOIN accounts a ON a.id = le.account_id
WHERE le.kind = 'deposit' AND le.deposit_id = ANY(@deposit_ids::uuid[]) AND a.user_id = @user_id
ORDER BY le.deposit_id, le.position;
