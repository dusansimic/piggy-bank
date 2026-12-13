-- name: ListAuthProviderRows :many
SELECT * FROM auth_providers ORDER BY name;

-- name: GetAuthProviderRow :one
SELECT * FROM auth_providers WHERE name = @name;

-- name: CreateAuthProviderRow :one
INSERT INTO auth_providers (
  name, kind, display_name, issuer, client_id, client_secret_enc, scopes, trust_email, enabled
) VALUES (
  @name, @kind, @display_name, sqlc.narg(issuer), @client_id, @client_secret_enc, @scopes, @trust_email, @enabled
)
RETURNING *;

-- name: UpdateAuthProviderRow :one
-- Name and kind do not change. A NULL secret keeps the stored one.
UPDATE auth_providers
SET display_name = @display_name,
    issuer = sqlc.narg(issuer),
    client_id = @client_id,
    client_secret_enc = coalesce(sqlc.narg(client_secret_enc), client_secret_enc),
    scopes = @scopes,
    trust_email = @trust_email,
    enabled = @enabled,
    updated_at = now()
WHERE name = @name
RETURNING *;

-- name: DeleteAuthProviderRow :execrows
DELETE FROM auth_providers WHERE name = @name;
