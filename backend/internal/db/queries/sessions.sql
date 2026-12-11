-- name: CreateSession :one
INSERT INTO sessions (id, user_id, expires_at, user_agent, ip)
VALUES (@id, @user_id, @expires_at, @user_agent, sqlc.narg(ip))
RETURNING *;

-- name: GetSessionWithUser :one
-- Auth interceptor lookup. Expired sessions are not returned.
SELECT sqlc.embed(sessions), sqlc.embed(users)
FROM sessions
JOIN users ON users.id = sessions.user_id
WHERE sessions.id = @id AND sessions.expires_at > @now;

-- name: TouchSession :execrows
UPDATE sessions SET last_seen_at = @now, expires_at = @expires_at WHERE id = @id;

-- name: DeleteSession :execrows
DELETE FROM sessions WHERE id = @id;

-- name: DeleteSessionForUser :execrows
DELETE FROM sessions WHERE id = @id AND user_id = @user_id;

-- name: DeleteSessionsByUser :execrows
DELETE FROM sessions WHERE user_id = @user_id;

-- name: DeleteOtherSessionsByUser :execrows
DELETE FROM sessions WHERE user_id = @user_id AND id <> @keep_id;

-- name: ListSessionsByUser :many
SELECT * FROM sessions WHERE user_id = @user_id ORDER BY created_at DESC, id;

-- name: ListSessions :many
-- Admin list. user_id is an optional filter.
SELECT sqlc.embed(sessions), users.username
FROM sessions
JOIN users ON users.id = sessions.user_id
WHERE (sqlc.narg(user_id)::uuid IS NULL OR sessions.user_id = sqlc.narg(user_id))
ORDER BY sessions.created_at DESC, sessions.id
LIMIT @page_size OFFSET @page_offset;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at <= @now;
