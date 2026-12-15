-- Keep this file ASCII-only: sqlc v1.31 miscomputes query offsets when comments contain multi-byte characters.
-- Do not mix ? and sqlc.arg() in one statement.

-- name: ListCameras :many
SELECT * FROM cameras WHERE deleted_at IS NULL ORDER BY sort, id;

-- name: GetCamera :one
SELECT * FROM cameras WHERE id = ? AND deleted_at IS NULL;

-- name: MaxCameraSort :one
SELECT CAST(COALESCE(MAX(sort), -1) AS INTEGER) FROM cameras WHERE deleted_at IS NULL;

-- The password is encrypted with the camera id as associated data, so it is set by SetCameraPassword after insert.
-- name: CreateCamera :one
INSERT INTO cameras (name, room_id, sort, enabled, main_url, sub_url, username, onvif_port, brand, model, record_enabled,
                     record_audio, retention_days, recordings_limit_bytes, motion_enabled, motion_sensitivity, stream_info, created_at,
                     updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: UpdateCamera :exec
UPDATE cameras
SET name = ?, room_id = ?, enabled = ?, main_url = ?, sub_url = ?, username = ?, onvif_port = ?, brand = ?, model = ?, record_enabled = ?,
    record_audio = ?, retention_days = ?, recordings_limit_bytes = ?, motion_enabled = ?, motion_sensitivity = ?, stream_info = ?, updated_at = ?
WHERE id = ? AND deleted_at IS NULL;

-- name: SetCameraPassword :exec
UPDATE cameras SET password_enc = ?, updated_at = ? WHERE id = ?;

-- name: SetCameraSort :exec
UPDATE cameras SET sort = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL;

-- purge_recordings = 1: its recordings are deleted too (docs/03 section 6.5).
-- name: DeleteCamera :execrows
UPDATE cameras SET deleted_at = ?, purge_recordings = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL;

-- name: SetCameraMotionMasks :execrows
UPDATE cameras SET motion_masks = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL;
