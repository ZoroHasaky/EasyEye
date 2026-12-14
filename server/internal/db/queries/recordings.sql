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

-- Finished files older than their camera's retention (docs/03 section 6.1). Deleted cameras keep their last setting.
-- name: ListExpiredRecordings :many
SELECT r.id, r.path FROM recording_segments r JOIN cameras c ON c.id = r.camera_id
WHERE r.status IN ('complete', 'damaged') AND r.end_ms < sqlc.arg(now_ms) - c.retention_days * 86400000
ORDER BY r.start_ms LIMIT sqlc.arg(max_rows);

-- Oldest finished files across all cameras (disk watermark, docs/03 section 6.2).
-- name: ListOldestRecordings :many
SELECT id, path, size_bytes, start_ms FROM recording_segments
WHERE status IN ('complete', 'damaged') ORDER BY start_ms LIMIT sqlc.arg(max_rows);

-- Oldest finished files of one camera (recordings limit, docs/03 section 6.4).
-- name: ListOldestCameraRecordings :many
SELECT id, path, size_bytes, start_ms FROM recording_segments
WHERE camera_id = sqlc.arg(camera_id) AND status IN ('complete', 'damaged') ORDER BY start_ms LIMIT sqlc.arg(max_rows);

-- Recordings size of cameras with a limit. Deleted cameras keep their last setting.
-- name: ListLimitedCameraUsage :many
SELECT c.id AS camera_id, c.recordings_limit_bytes AS limit_bytes, CAST(SUM(r.size_bytes) AS INTEGER) AS bytes
FROM cameras c JOIN recording_segments r ON r.camera_id = c.id
WHERE c.recordings_limit_bytes > 0 AND r.status != 'deleting'
GROUP BY c.id;

-- name: TotalRecordingBytes :one
SELECT CAST(COALESCE(SUM(size_bytes), 0) AS INTEGER) FROM recording_segments WHERE status != 'deleting';

-- name: ListDeletingRecordings :many
SELECT id, path FROM recording_segments WHERE status = 'deleting';

-- name: MarkRecordingDeleting :execrows
UPDATE recording_segments SET status = 'deleting', updated_at = ? WHERE id = ? AND status IN ('complete', 'damaged');

-- name: RecordingUsage :many
SELECT camera_id, CAST(SUM(size_bytes) AS INTEGER) AS bytes, CAST(MIN(start_ms) AS INTEGER) AS oldest_ms,
       CAST(SUM(CASE WHEN start_ms >= sqlc.arg(since_ms) THEN size_bytes ELSE 0 END) AS INTEGER) AS recent_bytes,
       CAST(SUM(CASE WHEN start_ms >= sqlc.arg(since_ms) THEN end_ms - start_ms ELSE 0 END) AS INTEGER) AS recent_ms
FROM recording_segments WHERE status != 'deleting' GROUP BY camera_id;

-- name: ReopenRecording :exec
UPDATE recording_segments SET status = 'recording', cut_index = NULL, updated_at = ? WHERE id = ?;
