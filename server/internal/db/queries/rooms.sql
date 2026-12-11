-- Keep this file ASCII-only (see cameras.sql).

-- name: ListRooms :many
SELECT * FROM rooms ORDER BY sort, id;

-- name: GetRoom :one
SELECT * FROM rooms WHERE id = ?;

-- name: MaxRoomSort :one
SELECT CAST(COALESCE(MAX(sort), -1) AS INTEGER) FROM rooms;

-- name: CreateRoom :one
INSERT INTO rooms (name, sort, created_at, updated_at) VALUES (?, ?, ?, ?) RETURNING id;

-- name: RenameRoom :execrows
UPDATE rooms SET name = ?, updated_at = ? WHERE id = ?;

-- name: SetRoomSort :exec
UPDATE rooms SET sort = ?, updated_at = ? WHERE id = ?;

-- name: DeleteRoom :execrows
DELETE FROM rooms WHERE id = ?;
