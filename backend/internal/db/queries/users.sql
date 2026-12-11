-- name: CreateUser :one
INSERT INTO users (id, username, password_hash, role, timezone, week_start)
VALUES (@id, @username, sqlc.narg(password_hash), @role, @timezone, @week_start)
RETURNING *;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = @id;

-- name: GetUserByUsername :one
SELECT * FROM users WHERE username = @username;

-- name: ListUsers :many
SELECT * FROM users ORDER BY username;

-- name: CountUsers :one
SELECT count(*)::bigint FROM users;

-- name: SetUserPassword :execrows
UPDATE users SET password_hash = @password_hash WHERE id = @id;

-- name: UpdateUserSettings :one
UPDATE users SET timezone = @timezone, week_start = @week_start WHERE id = @id
RETURNING *;

-- name: SetUserRole :execrows
UPDATE users SET role = @role WHERE id = @id;

-- name: DeleteUser :execrows
DELETE FROM users WHERE id = @id;
