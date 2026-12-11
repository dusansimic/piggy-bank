-- Ledger entries are the single source of truth for balances (plan section 8/9).
-- Insert queries derive account_id and occurred_on from the envelope and the parent row, and check
-- ownership. 0 rows affected = envelope/parent not found, not the user's, or (expense) archived.

-- name: InsertDepositEntry :execrows
INSERT INTO ledger_entries (id, kind, account_id, envelope_id, occurred_on, amount_minor, position, deposit_id)
SELECT @id::uuid, 'deposit', e.account_id, e.id, d.occurred_on, @amount_minor::bigint, @position::int, d.id
FROM envelopes e
JOIN accounts a ON a.id = e.account_id
JOIN deposits d ON d.account_id = e.account_id
WHERE e.id = @envelope_id AND d.id = @deposit_id AND a.user_id = @user_id;

-- name: InsertExpenseEntry :execrows
-- amount_minor is positive; the stored value is negative. Archived envelopes are refused,
-- except those in allow_archived (the envelopes an expense already had before an update).
INSERT INTO ledger_entries (id, kind, account_id, envelope_id, occurred_on, amount_minor, position, expense_id)
SELECT @id::uuid, 'expense', e.account_id, e.id, x.occurred_on, (-(@amount_minor::bigint)), @position::int, x.id
FROM envelopes e
JOIN accounts a ON a.id = e.account_id
JOIN expenses x ON x.user_id = a.user_id
WHERE e.id = @envelope_id AND x.id = @expense_id AND a.user_id = @user_id
  AND (e.archived_at IS NULL OR e.id = ANY(@allow_archived::uuid[]));

-- name: InsertTransferEntry :execrows
-- amount_minor is signed: negative for the source envelope, positive for the target.
INSERT INTO ledger_entries (id, kind, account_id, envelope_id, occurred_on, amount_minor, position, transfer_id)
SELECT @id::uuid, 'transfer', e.account_id, e.id, t.occurred_on, @amount_minor::bigint, @position::int, t.id
FROM envelopes e
JOIN accounts a ON a.id = e.account_id
JOIN transfers t ON t.account_id = e.account_id
WHERE e.id = @envelope_id AND t.id = @transfer_id AND a.user_id = @user_id;

-- name: InsertAdjustment :one
-- Signed amount, note required (checked in Go). No row when the envelope is not the user's.
INSERT INTO ledger_entries (id, kind, account_id, envelope_id, occurred_on, amount_minor, note)
SELECT @id::uuid, 'adjustment', e.account_id, e.id, @occurred_on::date, @amount_minor::bigint, @note::text
FROM envelopes e
JOIN accounts a ON a.id = e.account_id
WHERE e.id = @envelope_id AND a.user_id = @user_id
RETURNING *;

-- name: GetAdjustment :one
SELECT le.* FROM ledger_entries le
JOIN accounts a ON a.id = le.account_id
WHERE le.id = @id AND le.kind = 'adjustment' AND a.user_id = @user_id;

-- name: DeleteAdjustment :execrows
DELETE FROM ledger_entries le USING accounts a
WHERE le.id = @id AND le.kind = 'adjustment' AND a.id = le.account_id AND a.user_id = @user_id;

-- name: DeleteLedgerByDeposit :exec
DELETE FROM ledger_entries WHERE deposit_id = @deposit_id::uuid;

-- name: DeleteLedgerByExpense :exec
DELETE FROM ledger_entries WHERE expense_id = @expense_id::uuid;

-- name: DeleteLedgerByTransfer :exec
DELETE FROM ledger_entries WHERE transfer_id = @transfer_id::uuid;

-- name: ListEnvelopeBalances :many
-- Dashboard and account page. Index-only scan on ledger_envelope_balance.
-- account_id is an optional filter.
SELECT e.id, e.account_id, e.name, e.color, e.sort_order, e.archived_at,
       COALESCE(b.balance, 0)::bigint AS balance_minor
FROM envelopes e
JOIN accounts a ON a.id = e.account_id
LEFT JOIN LATERAL (
  SELECT SUM(le.amount_minor) AS balance
  FROM ledger_entries le
  WHERE le.envelope_id = e.id
) b ON true
WHERE a.user_id = @user_id
  AND (sqlc.narg(account_id)::uuid IS NULL OR e.account_id = sqlc.narg(account_id))
  AND (@include_archived::boolean OR e.archived_at IS NULL)
ORDER BY a.sort_order, e.sort_order, e.name;

-- name: GetEnvelopeBalance :one
SELECT COALESCE(SUM(le.amount_minor), 0)::bigint AS balance_minor
FROM ledger_entries le
JOIN envelopes e ON e.id = le.envelope_id
JOIN accounts a ON a.id = e.account_id
WHERE le.envelope_id = @envelope_id AND a.user_id = @user_id;

-- name: ListAccountBalances :many
-- Account balance = sum of its envelope balances (including archived envelopes).
SELECT a.id AS account_id, COALESCE(SUM(b.balance), 0)::bigint AS balance_minor
FROM accounts a
LEFT JOIN envelopes e ON e.account_id = a.id
LEFT JOIN LATERAL (
  SELECT SUM(le.amount_minor) AS balance FROM ledger_entries le WHERE le.envelope_id = e.id
) b ON true
WHERE a.user_id = @user_id
GROUP BY a.id;

-- name: ListActivity :many
-- Activity feed: one row per ledger entry, newest first. Filters are optional.
-- Keyset pagination: cursor_* is the last row's (occurred_on, id); NULL for the first page.
SELECT le.id, le.kind, le.account_id, le.envelope_id, le.occurred_on, le.amount_minor, le.position,
       le.deposit_id, le.expense_id, le.transfer_id, le.created_at,
       e.name AS envelope_name, a.currency_code,
       x.description AS expense_description,
       COALESCE(d.note, t.note, le.note, '')::text AS note
FROM ledger_entries le
JOIN accounts a ON a.id = le.account_id
JOIN envelopes e ON e.id = le.envelope_id
LEFT JOIN expenses x ON x.id = le.expense_id
LEFT JOIN deposits d ON d.id = le.deposit_id
LEFT JOIN transfers t ON t.id = le.transfer_id
WHERE a.user_id = @user_id
  AND (sqlc.narg(account_id)::uuid IS NULL OR le.account_id = sqlc.narg(account_id))
  AND (sqlc.narg(envelope_id)::uuid IS NULL OR le.envelope_id = sqlc.narg(envelope_id))
  AND (sqlc.narg(from_date)::date IS NULL OR le.occurred_on >= sqlc.narg(from_date)::date)
  AND (sqlc.narg(to_date)::date IS NULL OR le.occurred_on <= sqlc.narg(to_date)::date)
  AND (sqlc.narg(cursor_date)::date IS NULL
       OR (le.occurred_on, le.id) < (sqlc.narg(cursor_date)::date, sqlc.narg(cursor_id)::uuid))
ORDER BY le.occurred_on DESC, le.id DESC
LIMIT @page_size;
