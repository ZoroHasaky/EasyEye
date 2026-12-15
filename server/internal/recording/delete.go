package recording

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"

	"easyeye/internal/db/store"
)

// Deleted 是一次手动删除的结果（docs/03 §6.5）。
type Deleted struct {
	Files int
	Bytes int64
	// Skipped 是没有删除的文件数：正在写入、已经不存在，或者不属于指定的摄像头
	Skipped int
}

// span 是被删录像的时间段（毫秒）。
type span struct{ start, end int64 }

// DeleteFiles 删除摄像头 cameraID 的指定录像文件（docs/03 §6.5）。和自动清理一样按整个文件删除，
// 正在写入的文件不删；落在被删录像时间内的移动片段一并删除。
func (s *Storage) DeleteFiles(ctx context.Context, cameraID int64, ids []int64) (Deleted, error) {
	var out Deleted
	var spans []span
	for _, id := range slices.Compact(slices.Sorted(slices.Values(ids))) {
		r, err := s.db.Queries().GetRecording(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			out.Skipped++
			continue
		}
		if err != nil {
			return out, err
		}
		if r.CameraID != cameraID || !s.remove(ctx, r.ID, r.Path) {
			out.Skipped++
			continue
		}
		out.Files++
		out.Bytes += max(0, r.SizeBytes)
		spans = append(spans, span{r.StartMs, r.EndMs})
	}
	if err := s.trimMotion(ctx, cameraID, spans); err != nil {
		return out, err
	}
	s.afterDelete(ctx, out)
	return out, nil
}

// ClearCameras 删除 cameraIDs 中各摄像头已录完的全部录像，正在写入的文件计入 Skipped（docs/03 §6.5）。
// deletedCameras 为 true 时，还删除所有已删除的摄像头留下的录像，并记下它们的录像都要删（见 PurgeDeleted）。
func (s *Storage) ClearCameras(ctx context.Context, cameraIDs []int64, deletedCameras bool) (Deleted, error) {
	var out Deleted
	q := s.db.Queries()
	for _, cam := range cameraIDs {
		var spans []span
		for ctx.Err() == nil {
			rows, err := q.ListOldestCameraRecordings(ctx, store.ListOldestCameraRecordingsParams{CameraID: cam, MaxRows: deleteBatch})
			if err != nil {
				return out, err
			}
			n := 0
			for _, r := range rows {
				if s.remove(ctx, r.ID, r.Path) {
					n++
					out.Files++
					out.Bytes += max(0, r.SizeBytes)
					spans = append(spans, span{r.StartMs, r.EndMs})
				}
			}
			if len(rows) < deleteBatch || n == 0 {
				break
			}
		}
		if err := s.trimMotion(ctx, cam, spans); err != nil {
			return out, err
		}
		live, err := q.CountRecordingsInProgress(ctx, cam)
		if err != nil {
			return out, err
		}
		out.Skipped += int(live)
	}
	if deletedCameras {
		if _, err := q.MarkDeletedCamerasPurge(ctx, s.now().UnixMilli()); err != nil {
			return out, err
		}
		d, err := s.purge(ctx)
		out.Files += d.Files
		out.Bytes += d.Bytes
		if err != nil {
			return out, err
		}
	}
	s.afterDelete(ctx, out)
	return out, ctx.Err()
}

// PurgeDeleted 删除标记了录像都要删的已删除摄像头留下的录像和移动片段（docs/03 §6.5）。
// 删除摄像头时正在写入的文件几秒后才录完，ApplyRetention 每次也调用这里，把它删掉。
func (s *Storage) PurgeDeleted(ctx context.Context) (Deleted, error) {
	out, err := s.purge(ctx)
	s.afterDelete(ctx, out)
	return out, err
}

func (s *Storage) purge(ctx context.Context) (Deleted, error) {
	var out Deleted
	q := s.db.Queries()
	for ctx.Err() == nil {
		rows, err := q.ListPurgedRecordings(ctx, deleteBatch)
		if err != nil {
			return out, err
		}
		n := 0
		for _, r := range rows {
			if s.remove(ctx, r.ID, r.Path) {
				n++
				out.Files++
				out.Bytes += max(0, r.SizeBytes)
			}
		}
		if len(rows) < deleteBatch || n == 0 {
			break
		}
	}
	if _, err := q.DeletePurgedMotionEvents(ctx); err != nil {
		return out, err
	}
	return out, ctx.Err()
}

// afterDelete 在删除了录像后立即检查一次空间：因空间不足暂停的录像可以马上恢复。
func (s *Storage) afterDelete(ctx context.Context, d Deleted) {
	if d.Files > 0 {
		s.CheckWatermark(ctx)
	}
}

// trimMotion 删除落在被删录像时间内的移动片段，跨过边界的（包括还在进行中的）截掉被删的部分，
// 两头都超出的拆成前后两段。相邻间隔不超过 MergeGap 的录像按一段处理，和时间轴一致。
func (s *Storage) trimMotion(ctx context.Context, cameraID int64, spans []span) error {
	if len(spans) == 0 {
		return nil
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	merged := []span{spans[0]}
	for _, sp := range spans[1:] {
		if last := &merged[len(merged)-1]; sp.start <= last.end+MergeGap.Milliseconds() {
			last.end = max(last.end, sp.end)
		} else {
			merged = append(merged, sp)
		}
	}
	return s.db.Tx(ctx, func(q *store.Queries) error {
		for _, sp := range merged {
			if err := splitMotion(ctx, q, cameraID, sp); err != nil {
				return err
			}
			if _, err := q.DeleteMotionEventsWithin(ctx, store.DeleteMotionEventsWithinParams{CameraID: cameraID, FromMs: sp.start, ToMs: sp.end}); err != nil {
				return err
			}
			if _, err := q.TrimMotionEventsEnd(ctx, store.TrimMotionEventsEndParams{CameraID: cameraID, FromMs: sp.start, ToMs: sp.end}); err != nil {
				return err
			}
			if _, err := q.TrimMotionEventsStart(ctx, store.TrimMotionEventsStartParams{CameraID: cameraID, FromMs: sp.start, ToMs: sp.end}); err != nil {
				return err
			}
		}
		return nil
	})
}

// splitMotion 把两头都超出被删时间段的移动片段拆开：前一段成为新的片段，原来的从被删的时间段之后开始。
// 原来的片段可能还在进行中，移动侦测之后按 ID 更新它的结束时间，所以保留它的 ID 给后一段。
func splitMotion(ctx context.Context, q *store.Queries, cameraID int64, sp span) error {
	events, err := q.ListMotionEventsCovering(ctx, store.ListMotionEventsCoveringParams{CameraID: cameraID, FromMs: sp.start, ToMs: sp.end})
	if err != nil {
		return err
	}
	for _, e := range events {
		if err := q.CreateFinishedMotionEvent(ctx, store.CreateFinishedMotionEventParams{
			CameraID: cameraID, StartMs: e.StartMs, EndMs: sql.NullInt64{Int64: sp.start, Valid: true}, PeakScore: e.PeakScore,
		}); err != nil {
			return err
		}
		if err := q.SetMotionEventStart(ctx, store.SetMotionEventStartParams{StartMs: sp.end, ID: e.ID}); err != nil {
			return err
		}
	}
	return nil
}
