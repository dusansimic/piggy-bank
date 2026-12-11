-- name: CreateEnvelope :one
-- Ownership check inside the insert: no row (pgx.ErrNoRows) when the account is not the user's.
INSERT INTO envelopes (id, account_id, name, color, sort_order)
SELECT @id, a.id, @name, @color, @sort_order
FROM accounts a
WHERE a.id = @account_id AND a.user_id = @user_id
RETURNING *;

-- name: GetEnvelope :one
SELECT sqlc.embed(e), a.currency_code, a.user_id
FROM envelopes e
JOIN accounts a ON a.id = e.account_id
WHERE e.id = @id AND a.user_id = @user_id;

-- name: ListEnvelopesByAccount :many
SELECT e.* FROM envelopes e
JOIN accounts a ON a.id = e.account_id
WHERE e.account_id = @account_id AND a.user_id = @user_id
  AND (@include_archived::boolean OR e.archived_at IS NULL)
ORDER BY e.sort_order, e.name;

-- name: ListEnvelopesByIDs :many
-- Validates expense/deposit lines: returns only envelopes of the user. Compare lengths in Go.
SELECT e.id, e.account_id, e.name, e.archived_at, a.currency_code
FROM envelopes e
JOIN accounts a ON a.id = e.account_id
WHERE e.id = ANY(@ids::uuid[]) AND a.user_id = @user_id;

-- name: UpdateEnvelope :one
UPDATE envelopes e SET name = @name, color = @color
FROM accounts a
WHERE e.id = @id AND a.id = e.account_id AND a.user_id = @user_id
RETURNING e.*;

-- name: ReorderEnvelopes :execrows
-- sort_order = 1-based position in ids.
UPDATE envelopes e SET sort_order = v.ord::int
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS v(id, ord), accounts a
WHERE e.id = v.id AND e.account_id = @account_id
  AND a.id = e.account_id AND a.user_id = @user_id;

-- name: SetEnvelopeArchived :execrows
UPDATE envelopes e
SET archived_at = CASE WHEN @archived::boolean THEN now() ELSE NULL END
FROM accounts a
WHERE e.id = @id AND a.id = e.account_id AND a.user_id = @user_id;

-- name: CountActiveRecurringForEnvelope :one
-- Unfinished rules (next_run_on IS NOT NULL, paused ones included) that use the envelope.
SELECT count(*)::bigint
FROM recurring_expense_lines rl
JOIN recurring_expenses re ON re.id = rl.recurring_expense_id
WHERE rl.envelope_id = @envelope_id AND re.user_id = @user_id AND re.next_run_on IS NOT NULL;

-- name: EnvelopeHasEntries :one
SELECT EXISTS (
  SELECT 1 FROM ledger_entries le
  JOIN accounts a ON a.id = le.account_id
  WHERE le.envelope_id = @id AND a.user_id = @user_id
);

-- name: DeleteEnvelope :execrows
-- Only call after EnvelopeHasEntries = false. FK RESTRICT protects anyway.
DELETE FROM envelopes e USING accounts a
WHERE e.id = @id AND a.id = e.account_id AND a.user_id = @user_id;
