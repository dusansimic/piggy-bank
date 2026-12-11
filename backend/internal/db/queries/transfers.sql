-- name: CreateTransfer :one
-- Ownership check inside the insert. Composite FKs force both envelopes into the account.
INSERT INTO transfers (id, account_id, from_envelope_id, to_envelope_id, amount_minor, occurred_on, note)
SELECT @id::uuid, a.id, @from_envelope_id::uuid, @to_envelope_id::uuid, @amount_minor::bigint, @occurred_on::date, @note::text
FROM accounts a
WHERE a.id = @account_id AND a.user_id = @user_id
RETURNING *;

-- name: GetTransfer :one
SELECT t.* FROM transfers t
JOIN accounts a ON a.id = t.account_id
WHERE t.id = @id AND a.user_id = @user_id;

-- name: DeleteTransfer :execrows
-- Ledger entries go with it (ON DELETE CASCADE).
DELETE FROM transfers t USING accounts a
WHERE t.id = @id AND a.id = t.account_id AND a.user_id = @user_id;
