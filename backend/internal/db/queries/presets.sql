-- name: CreateSplitPreset :one
INSERT INTO split_presets (id, account_id, name, is_default)
SELECT @id, a.id, @name, @is_default
FROM accounts a
WHERE a.id = @account_id AND a.user_id = @user_id
RETURNING *;

-- name: GetSplitPreset :one
SELECT p.* FROM split_presets p
JOIN accounts a ON a.id = p.account_id
WHERE p.id = @id AND a.user_id = @user_id;

-- name: ListSplitPresets :many
-- account_id is an optional filter.
SELECT p.* FROM split_presets p
JOIN accounts a ON a.id = p.account_id
WHERE a.user_id = @user_id AND (sqlc.narg(account_id)::uuid IS NULL OR p.account_id = sqlc.narg(account_id))
ORDER BY a.sort_order, p.name;

-- name: UpdateSplitPreset :one
UPDATE split_presets p SET name = @name
FROM accounts a
WHERE p.id = @id AND a.id = p.account_id AND a.user_id = @user_id
RETURNING p.*;

-- name: ClearDefaultPresets :exec
-- Call before setting a new default (partial unique index allows one per account).
UPDATE split_presets SET is_default = false WHERE account_id = @account_id AND is_default;

-- name: SetPresetDefault :execrows
UPDATE split_presets p SET is_default = @is_default
FROM accounts a
WHERE p.id = @id AND a.id = p.account_id AND a.user_id = @user_id;

-- name: DeleteSplitPreset :execrows
DELETE FROM split_presets p USING accounts a
WHERE p.id = @id AND a.id = p.account_id AND a.user_id = @user_id;

-- name: InsertPresetItem :execrows
-- Envelope must belong to the preset's account (and so to the user).
INSERT INTO split_preset_items (preset_id, envelope_id, mode, value, position)
SELECT p.id, e.id, @mode, @value, @position
FROM split_presets p
JOIN accounts a ON a.id = p.account_id
JOIN envelopes e ON e.account_id = p.account_id
WHERE p.id = @preset_id AND a.user_id = @user_id AND e.id = @envelope_id;

-- name: DeletePresetItems :exec
DELETE FROM split_preset_items i USING split_presets p, accounts a
WHERE i.preset_id = @preset_id AND p.id = i.preset_id AND a.id = p.account_id AND a.user_id = @user_id;

-- name: DeletePresetItemsByEnvelope :exec
-- Called when an envelope is archived (archive removes it from presets).
DELETE FROM split_preset_items i USING envelopes e, accounts a
WHERE i.envelope_id = @envelope_id AND e.id = i.envelope_id AND a.id = e.account_id AND a.user_id = @user_id;

-- name: ListPresetItems :many
-- Items of all presets of the user (optional account filter), ordered for grouping by preset_id.
SELECT i.preset_id, i.envelope_id, i.mode, i.value, i.position, e.name AS envelope_name, e.archived_at
FROM split_preset_items i
JOIN split_presets p ON p.id = i.preset_id
JOIN accounts a ON a.id = p.account_id
JOIN envelopes e ON e.id = i.envelope_id
WHERE a.user_id = @user_id AND (sqlc.narg(account_id)::uuid IS NULL OR p.account_id = sqlc.narg(account_id))
ORDER BY i.preset_id, i.position;
