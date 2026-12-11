-- name: CreateAccount :one
INSERT INTO accounts (id, user_id, name, kind, currency_code, sort_order)
VALUES (@id, @user_id, @name, @kind, @currency_code, @sort_order)
RETURNING *;

-- name: GetAccount :one
SELECT * FROM accounts WHERE id = @id AND user_id = @user_id;

-- name: ListAccounts :many
SELECT * FROM accounts
WHERE user_id = @user_id AND (@include_archived::boolean OR archived_at IS NULL)
ORDER BY sort_order, name;

-- name: UpdateAccount :one
UPDATE accounts SET name = @name, kind = @kind, sort_order = @sort_order
WHERE id = @id AND user_id = @user_id
RETURNING *;

-- name: SetAccountCurrency :execrows
-- Currency may change only while the account has no ledger entry (rule 7.1).
UPDATE accounts SET currency_code = @currency_code
WHERE accounts.id = @id AND accounts.user_id = @user_id
  AND NOT EXISTS (SELECT 1 FROM ledger_entries le WHERE le.account_id = accounts.id);

-- name: SetAccountArchived :execrows
UPDATE accounts
SET archived_at = CASE WHEN @archived::boolean THEN now() ELSE NULL END
WHERE id = @id AND user_id = @user_id;

-- name: AccountHasEntries :one
SELECT EXISTS (
  SELECT 1 FROM ledger_entries le
  JOIN accounts a ON a.id = le.account_id
  WHERE le.account_id = @id AND a.user_id = @user_id
);

-- name: DeleteAccount :execrows
-- Only call after AccountHasEntries = false. ledger_entries FK is RESTRICT, so Postgres also refuses.
DELETE FROM accounts WHERE id = @id AND user_id = @user_id;

-- name: ListAccountArchiveBlockers :many
-- Active envelopes of the account that stop an archive: balance <> 0 or an unfinished recurring rule uses it.
SELECT e.id AS envelope_id, e.name AS envelope_name,
       COALESCE(b.balance, 0)::bigint AS balance_minor,
       COALESCE(r.active_rules, 0)::bigint AS active_recurring
FROM envelopes e
JOIN accounts a ON a.id = e.account_id
LEFT JOIN LATERAL (
  SELECT SUM(le.amount_minor) AS balance FROM ledger_entries le WHERE le.envelope_id = e.id
) b ON true
LEFT JOIN LATERAL (
  SELECT count(*) AS active_rules
  FROM recurring_expense_lines rl
  JOIN recurring_expenses re ON re.id = rl.recurring_expense_id
  WHERE rl.envelope_id = e.id AND re.next_run_on IS NOT NULL
) r ON true
WHERE e.account_id = @id AND a.user_id = @user_id AND e.archived_at IS NULL
  AND (COALESCE(b.balance, 0) <> 0 OR COALESCE(r.active_rules, 0) > 0)
ORDER BY e.sort_order, e.name;
