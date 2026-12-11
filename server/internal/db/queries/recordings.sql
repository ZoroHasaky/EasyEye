-- Keep this file ASCII-only (see cameras.sql).

-- name: CreateRecording :one
INSERT INTO recording_segments (camera_id, path, start_ms, end_ms, size_bytes, status, init_hash, cut_index, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: UpdateRecordingProgress :exec
UPDATE recording_segments SET end_ms = ?, size_bytes = ?, init_hash = ?, updated_at = ? WHERE id = ?;

-- name: FinishRecording :exec
UPDATE recording_segments
SET end_ms = ?, size_bytes = ?, status = ?, init_hash = ?, cut_index = ?, updated_at = ?
WHERE id = ?;

-- name: GetRecordingByPath :one
SELECT * FROM recording_segments WHERE path = ?;

-- name: ListRecordingFiles :many
SELECT id, path, status FROM recording_segments;

-- name: DeleteRecording :exec
DELETE FROM recording_segments WHERE id = ?;

-- Files of one camera overlapping [from, to), oldest first.
-- name: ListRecordingRanges :many
SELECT start_ms, end_ms FROM recording_segments
WHERE camera_id = sqlc.arg(camera_id) AND status IN ('recording', 'complete')
  AND start_ms < sqlc.arg(to_ms) AND end_ms > sqlc.arg(from_ms)
ORDER BY start_ms;

-- name: GetRecording :one
SELECT * FROM recording_segments WHERE id = ?;

-- Latest playable file of a camera starting at or before at_ms.
-- name: LastRecordingBefore :one
SELECT * FROM recording_segments
WHERE camera_id = sqlc.arg(camera_id) AND status IN ('recording', 'complete') AND start_ms <= sqlc.arg(at_ms)
ORDER BY start_ms DESC LIMIT 1;

-- First playable file of a camera starting after at_ms.
-- name: FirstRecordingAfter :one
SELECT * FROM recording_segments
WHERE camera_id = sqlc.arg(camera_id) AND status IN ('recording', 'complete') AND start_ms > sqlc.arg(at_ms)
ORDER BY start_ms LIMIT 1;

-- Playable files of a camera starting in [from_ms, to_ms), oldest first.
-- name: ListRecordingsFrom :many
SELECT * FROM recording_segments
WHERE camera_id = sqlc.arg(camera_id) AND status IN ('recording', 'complete')
  AND start_ms >= sqlc.arg(from_ms) AND start_ms < sqlc.arg(to_ms)
ORDER BY start_ms;
