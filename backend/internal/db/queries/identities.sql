-- name: CreateIdentity :one
INSERT INTO user_identities (id, user_id, provider, provider_user_id, email, last_login_at)
VALUES (@id, @user_id, @provider, sqlc.narg(provider_user_id), sqlc.narg(email), sqlc.narg(last_login_at))
RETURNING *;

-- name: GetIdentityByProviderUser :one
SELECT * FROM user_identities
WHERE provider = @provider AND provider_user_id = @provider_user_id;

-- name: GetInviteByEmail :one
-- Pending invite: identity with an email and no provider user id yet (partial unique index).
SELECT * FROM user_identities
WHERE provider = @provider AND email = @email AND provider_user_id IS NULL;

-- name: ClaimInvite :one
-- Fills provider_user_id of an invite. No row when someone claimed it first.
UPDATE user_identities
SET provider_user_id = @provider_user_id, last_login_at = @now::timestamptz
WHERE id = @id AND provider_user_id IS NULL
RETURNING *;

-- name: TouchIdentityLogin :execrows
UPDATE user_identities SET last_login_at = @now::timestamptz WHERE id = @id;

-- name: ListIdentitiesByUser :many
SELECT * FROM user_identities WHERE user_id = @user_id ORDER BY created_at, id;

-- name: GetIdentityByUserProvider :one
SELECT * FROM user_identities WHERE user_id = @user_id AND provider = @provider;

-- name: CountIdentitiesByUser :one
SELECT count(*)::bigint FROM user_identities WHERE user_id = @user_id;

-- name: DeleteIdentity :execrows
DELETE FROM user_identities WHERE id = @id AND user_id = @user_id;
