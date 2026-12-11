package recording

import (
	"context"
	"time"

	"easyeye/internal/db/store"
)

// MergeGap 是时间轴上合并相邻录像的最大间隔（docs/03 §4.4），与回放窗口允许的空隙一致。
const MergeGap = 2 * time.Second

// Range 是一段连续的录像。
type Range struct{ Start, End time.Time }

// Timeline 返回摄像头在 [from, to) 内有录像的时间段，相邻间隔不超过 MergeGap 的合并，结果裁剪到 [from, to)。
func Timeline(ctx context.Context, q *store.Queries, cameraID int64, from, to time.Time) ([]Range, error) {
	// 多查 MergeGap，范围边界外紧挨着的录像也参与合并，裁剪后边界处不会多出一段空隙
	rows, err := q.ListRecordingRanges(ctx, store.ListRecordingRangesParams{
		CameraID: cameraID, FromMs: from.Add(-MergeGap).UnixMilli(), ToMs: to.Add(MergeGap).UnixMilli(),
	})
	if err != nil {
		return nil, err
	}
	out := []Range{}
	for _, r := range rows {
		start, end := time.UnixMilli(r.StartMs), time.UnixMilli(r.EndMs)
		if n := len(out); n > 0 && start.Sub(out[n-1].End) <= MergeGap {
			if end.After(out[n-1].End) {
				out[n-1].End = end
			}
			continue
		}
		out = append(out, Range{start, end})
	}
	clipped := out[:0]
	for _, r := range out {
		if r.Start.Before(from) {
			r.Start = from
		}
		if r.End.After(to) {
			r.End = to
		}
		if r.End.After(r.Start) {
			clipped = append(clipped, r)
		}
	}
	return clipped, nil
}

// Calendar 返回 month（该月第一天 0 点，家庭时区）这个月中有录像的日期，格式为 YYYY-MM-DD。
func Calendar(ctx context.Context, q *store.Queries, cameraID int64, month time.Time) ([]string, error) {
	loc := month.Location()
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, loc)
	next := first.AddDate(0, 1, 0)
	ranges, err := Timeline(ctx, q, cameraID, first, next)
	if err != nil {
		return nil, err
	}
	days := []string{}
	seen := map[string]bool{}
	for _, r := range ranges {
		// 按天逐日标记录像覆盖到的日期；跨天的录像两天都算
		for d := time.Date(r.Start.In(loc).Year(), r.Start.In(loc).Month(), r.Start.In(loc).Day(), 0, 0, 0, 0, loc); d.Before(r.End); d = d.AddDate(0, 0, 1) {
			if k := d.Format("2006-01-02"); !seen[k] && d.Before(next) {
				seen[k] = true
				days = append(days, k)
			}
		}
	}
	return days, nil
}
