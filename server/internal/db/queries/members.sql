-- Keep this file ASCII-only (see cameras.sql).

-- name: ListUsers :many
SELECT * FROM users ORDER BY role, id;

-- name: UpdateUser :exec
UPDATE users SET display_name = ?, role = ?, disabled = ?, updated_at = ? WHERE id = ?;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = ?;

-- name: ListUserPermissions :many
SELECT * FROM user_camera_permissions WHERE user_id = ?;

-- name: ListAllPermissions :many
SELECT * FROM user_camera_permissions;

-- name: DeleteUserPermissions :exec
DELETE FROM user_camera_permissions WHERE user_id = ?;

-- name: AddUserPermission :exec
INSERT INTO user_camera_permissions (user_id, camera_id, can_live, can_playback) VALUES (?, ?, ?, ?);

-- name: ListUserSessions :many
SELECT * FROM sessions WHERE user_id = sqlc.arg(user_id) AND expires_at > sqlc.arg(now) ORDER BY last_seen_at DESC;

-- name: DeleteUserSession :execrows
DELETE FROM sessions WHERE id = ? AND user_id = ?;

-- name: DeleteOtherSessions :many
DELETE FROM sessions WHERE user_id = ? AND id != ? RETURNING id;

-- name: CreateInvite :one
INSERT INTO invites (code_hash, created_by, permissions, expires_at, created_at) VALUES (?, ?, ?, ?, ?) RETURNING id;

-- name: ListInvites :many
SELECT invites.*, COALESCE(users.username, '') AS used_by_name
FROM invites LEFT JOIN users ON users.id = invites.used_by
ORDER BY invites.created_at DESC;

-- name: GetInviteByCode :one
SELECT * FROM invites WHERE code_hash = ?;

-- Marks the invite used only if it is still valid, so two registrations cannot share one code.
-- name: UseInvite :execrows
UPDATE invites SET used_at = CAST(sqlc.arg(now) AS INTEGER), used_by = sqlc.arg(used_by)
WHERE id = sqlc.arg(id) AND used_at IS NULL AND expires_at > sqlc.arg(now);

-- name: DeleteUnusedInvite :execrows
DELETE FROM invites WHERE id = ? AND used_at IS NULL;

-- Used invites stay for 30 days so the admin can see who joined; unused ones go once expired for 7 days.
-- name: DeleteOldInvites :execrows
DELETE FROM invites WHERE (used_at IS NOT NULL AND used_at < CAST(sqlc.arg(used_before) AS INTEGER))
   OR (used_at IS NULL AND expires_at < sqlc.arg(expired_before));
