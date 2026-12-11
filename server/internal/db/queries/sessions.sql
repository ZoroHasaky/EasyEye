-- Keep this file ASCII-only: sqlc v1.31 miscomputes query offsets when comments contain multi-byte characters.
-- Do not mix ? and sqlc.arg() in one statement; statements that need named args use sqlc.arg() only.

-- name: CreateSession :one
INSERT INTO sessions (user_id, client_type, device_name, access_hash, access_expires_at, refresh_hash,
                      remember, ip, last_seen_at, expires_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- Valid session and user for an access token. Disabled users count as logged out.
-- name: GetSessionByAccess :one
SELECT sqlc.embed(sessions), sqlc.embed(users)
FROM sessions JOIN users ON users.id = sessions.user_id
WHERE sessions.access_hash = sqlc.arg(access_hash)
  AND sessions.access_expires_at > sqlc.arg(now)
  AND sessions.expires_at > sqlc.arg(now)
  AND users.disabled = 0;

-- name: GetSessionByRefresh :one
SELECT * FROM sessions WHERE refresh_hash = sqlc.arg(refresh_hash) AND expires_at > sqlc.arg(now);

-- name: GetSessionByPrevRefresh :one
SELECT * FROM sessions WHERE prev_refresh_hash = sqlc.arg(prev_refresh_hash) AND expires_at > sqlc.arg(now);

-- Records last activity. Web sessions also slide their expiry (access_expires_at equals expires_at).
-- name: TouchSession :exec
UPDATE sessions
SET last_seen_at = sqlc.arg(last_seen_at),
    ip = sqlc.arg(ip),
    expires_at = sqlc.arg(expires_at),
    access_expires_at = CASE WHEN client_type = 'web' THEN sqlc.arg(expires_at) ELSE access_expires_at END
WHERE id = sqlc.arg(id);

-- name: RotateSession :exec
UPDATE sessions
SET access_hash = ?, access_expires_at = ?, refresh_hash = ?, prev_refresh_hash = ?, rotated_at = ?,
    expires_at = ?, last_seen_at = ?, ip = ?
WHERE id = ?;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE id = ?;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = ?;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at <= ?;
