-- Keep this file ASCII-only (see cameras.sql).

-- name: CreateMotionEvent :one
INSERT INTO motion_events (camera_id, start_ms, peak_score) VALUES (?, ?, ?) RETURNING id;

-- name: FinishMotionEvent :exec
UPDATE motion_events SET end_ms = ?, peak_score = ? WHERE id = ?;

-- Events left open by a crash end where they started.
-- name: CloseOpenMotionEvents :execrows
UPDATE motion_events SET end_ms = start_ms WHERE end_ms IS NULL;

-- Events of one camera overlapping [from, to), oldest first. Open events are still going on.
-- name: ListMotionEvents :many
SELECT * FROM motion_events
WHERE camera_id = sqlc.arg(camera_id) AND start_ms < sqlc.arg(to_ms)
  AND (end_ms IS NULL OR end_ms >= CAST(sqlc.arg(from_ms) AS INTEGER))
ORDER BY start_ms;

-- Events older than the camera's retention (docs/03 section 6.1), same rule as recordings.
-- name: DeleteExpiredMotionEvents :execrows
DELETE FROM motion_events
WHERE end_ms IS NOT NULL AND end_ms < sqlc.arg(now_ms) - (SELECT c.retention_days FROM cameras c WHERE c.id = motion_events.camera_id) * 86400000;

-- The next three trim events to recordings deleted by the user (docs/03 section 6.5): [from_ms, to_ms] is the deleted span.
-- Events inside it are deleted.
-- name: DeleteMotionEventsWithin :execrows
DELETE FROM motion_events
WHERE camera_id = sqlc.arg(camera_id) AND end_ms IS NOT NULL
  AND start_ms >= sqlc.arg(from_ms) AND end_ms <= CAST(sqlc.arg(to_ms) AS INTEGER);

-- Events starting before it and ending inside it end where it starts.
-- name: TrimMotionEventsEnd :execrows
UPDATE motion_events SET end_ms = CAST(sqlc.arg(from_ms) AS INTEGER)
WHERE camera_id = sqlc.arg(camera_id) AND end_ms IS NOT NULL
  AND start_ms < sqlc.arg(from_ms) AND end_ms > sqlc.arg(from_ms) AND end_ms <= CAST(sqlc.arg(to_ms) AS INTEGER);

-- Events starting inside it and ending after it (or still going on) start where it ends.
-- name: TrimMotionEventsStart :execrows
UPDATE motion_events SET start_ms = sqlc.arg(to_ms)
WHERE camera_id = sqlc.arg(camera_id)
  AND start_ms >= sqlc.arg(from_ms) AND start_ms < sqlc.arg(to_ms) AND (end_ms IS NULL OR end_ms > sqlc.arg(to_ms));

-- Events starting before it and ending after it (or still going on) are split: the part before becomes a new event.
-- name: ListMotionEventsCovering :many
SELECT * FROM motion_events
WHERE camera_id = sqlc.arg(camera_id) AND start_ms < sqlc.arg(from_ms)
  AND (end_ms IS NULL OR end_ms > CAST(sqlc.arg(to_ms) AS INTEGER));

-- name: CreateFinishedMotionEvent :exec
INSERT INTO motion_events (camera_id, start_ms, end_ms, peak_score) VALUES (?, ?, ?, ?);

-- name: SetMotionEventStart :exec
UPDATE motion_events SET start_ms = ? WHERE id = ?;

-- Events of deleted cameras whose recordings are to be deleted.
-- name: DeletePurgedMotionEvents :execrows
DELETE FROM motion_events
WHERE camera_id IN (SELECT id FROM cameras WHERE deleted_at IS NOT NULL AND purge_recordings = 1);

-- Events of one camera starting after at_ms, oldest first (next motion).
-- name: MotionEventsAfter :many
SELECT * FROM motion_events WHERE camera_id = sqlc.arg(camera_id) AND start_ms > sqlc.arg(at_ms)
ORDER BY start_ms LIMIT sqlc.arg(max_rows);

-- Events of one camera starting before at_ms, newest first (previous motion).
-- name: MotionEventsBefore :many
SELECT * FROM motion_events WHERE camera_id = sqlc.arg(camera_id) AND start_ms < sqlc.arg(at_ms)
ORDER BY start_ms DESC LIMIT sqlc.arg(max_rows);
