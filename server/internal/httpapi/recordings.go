package httpapi

import (
	"context"
	"errors"
	"slices"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"easyeye/internal/apierr"
	"easyeye/internal/auth"
	"easyeye/internal/authz"
	"easyeye/internal/camera"
	"easyeye/internal/db"
	"easyeye/internal/db/store"
	"easyeye/internal/recording"
)

// maxTimelineSpan 限制一次时间轴查询的范围。客户端最多显示 24 小时，留出跨时区和预加载的余量。
const maxTimelineSpan = 48 * time.Hour

// maxDeleteIDs 限制一次删除的录像文件数。一天约 96 个文件，跨天选择也够用。
const maxDeleteIDs = 500

// canPlayback 检查 playback 权限。没有权限按摄像头不存在处理（docs/04 §5）。
// 已删除的摄像头留下的录像不能回放，只能删除（docs/03 §6.5），这里只查现有的摄像头。
func (s *Server) canPlayback(ctx context.Context, id int64) error {
	if !s.authz.Can(principal(ctx).User, authz.Playback, id) {
		return camera.ErrNotFound
	}
	_, err := s.cameras.Get(ctx, id)
	return err
}

func (s *Server) GetTimeline(ctx context.Context, req GetTimelineRequestObject) (GetTimelineResponseObject, error) {
	from, to := req.Params.From, req.Params.To
	if !to.After(from) || to.Sub(from) > maxTimelineSpan {
		return nil, apierr.BadRequest("to must be after from and at most 48 hours later")
	}
	if err := s.canPlayback(ctx, req.Id); err != nil {
		return nil, err
	}
	ranges, err := recording.Timeline(ctx, s.db.Queries(), req.Id, from, to)
	if err != nil {
		return nil, err
	}
	events, err := s.db.Queries().ListMotionEvents(ctx, store.ListMotionEventsParams{
		CameraID: req.Id, FromMs: from.UnixMilli(), ToMs: to.UnixMilli(),
	})
	if err != nil {
		return nil, err
	}
	out := Timeline{From: from, To: to, Recordings: make([]TimeRange, len(ranges)), MotionEvents: make([]MotionEvent, len(events))}
	loc := from.Location()
	for i, r := range ranges {
		out.Recordings[i] = TimeRange{Start: r.Start.In(loc), End: r.End.In(loc)}
	}
	now := time.Now()
	for i, e := range events {
		out.MotionEvents[i] = toMotionEvent(e, loc, now)
	}
	return GetTimeline200JSONResponse(out), nil
}

// toMotionEvent 转换为接口格式。进行中的片段以 now 作为结束时间。
func toMotionEvent(e store.MotionEvent, loc *time.Location, now time.Time) MotionEvent {
	start := time.UnixMilli(e.StartMs)
	end, ongoing := now, !e.EndMs.Valid
	if !ongoing {
		end = time.UnixMilli(e.EndMs.Int64)
	}
	if end.Before(start) { // 服务器时间被往回调过
		end = start
	}
	return MotionEvent{
		Id: e.ID, Start: start.In(loc), End: end.In(loc),
		Peak: float32(e.PeakScore), Ongoing: ongoing,
	}
}

func (s *Server) ListMotionEvents(ctx context.Context, req ListMotionEventsRequestObject) (ListMotionEventsResponseObject, error) {
	if err := s.canPlayback(ctx, req.Id); err != nil {
		return nil, err
	}
	limit := 1
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	if limit < 1 || limit > 100 {
		return nil, apierr.BadRequest("limit must be 1-100")
	}
	at := req.Params.At
	var (
		rows []store.MotionEvent
		err  error
	)
	switch req.Params.Direction {
	case ListMotionEventsParamsDirectionForward:
		rows, err = s.db.Queries().MotionEventsAfter(ctx, store.MotionEventsAfterParams{CameraID: req.Id, AtMs: at.UnixMilli(), MaxRows: int64(limit)})
	case ListMotionEventsParamsDirectionBackward:
		rows, err = s.db.Queries().MotionEventsBefore(ctx, store.MotionEventsBeforeParams{CameraID: req.Id, AtMs: at.UnixMilli(), MaxRows: int64(limit)})
	default:
		return nil, apierr.BadRequest("direction must be forward or backward")
	}
	if err != nil {
		return nil, err
	}
	out := make(ListMotionEvents200JSONResponse, len(rows))
	now := time.Now()
	for i, e := range rows {
		out[i] = toMotionEvent(e, at.Location(), now)
	}
	return out, nil
}

func (s *Server) GetCalendar(ctx context.Context, req GetCalendarRequestObject) (GetCalendarResponseObject, error) {
	if err := s.canPlayback(ctx, req.Id); err != nil {
		return nil, err
	}
	tz, loc, err := s.homeTimezone(ctx)
	if err != nil {
		return nil, err
	}
	month, err := time.ParseInLocation("2006-01", req.Params.Month, loc)
	if err != nil {
		return nil, apierr.BadRequest("month must look like 2026-12")
	}
	days, err := recording.Calendar(ctx, s.db.Queries(), req.Id, month)
	if err != nil {
		return nil, err
	}
	out := Calendar{Month: req.Params.Month, Timezone: tz, Days: make([]openapi_types.Date, len(days))}
	for i, d := range days {
		t, _ := time.Parse("2006-01-02", d)
		out.Days[i] = openapi_types.Date{Time: t}
	}
	return GetCalendar200JSONResponse(out), nil
}

// ListRecordings 列出录像文件，供管理员选择要删除的录像（docs/03 §6.5）。时间不裁剪，使用 from 的时区偏移。
func (s *Server) ListRecordings(ctx context.Context, req ListRecordingsRequestObject) (ListRecordingsResponseObject, error) {
	from, to := req.Params.From, req.Params.To
	if !to.After(from) || to.Sub(from) > maxTimelineSpan {
		return nil, apierr.BadRequest("to must be after from and at most 48 hours later")
	}
	if _, err := s.cameras.Get(ctx, req.Id); err != nil {
		return nil, err
	}
	rows, err := s.db.Queries().ListCameraRecordingFiles(ctx, store.ListCameraRecordingFilesParams{
		CameraID: req.Id, FromMs: from.UnixMilli(), ToMs: to.UnixMilli(),
	})
	if err != nil {
		return nil, err
	}
	loc := from.Location()
	out := make(ListRecordings200JSONResponse, len(rows))
	for i, r := range rows {
		out[i] = RecordingFile{
			Id: r.ID, Start: time.UnixMilli(r.StartMs).In(loc), End: time.UnixMilli(r.EndMs).In(loc),
			SizeBytes: r.SizeBytes, Status: RecordingFileStatus(r.Status),
		}
	}
	return out, nil
}

// DeleteRecordings 删除一台摄像头的指定录像文件（docs/03 §6.5）。
func (s *Server) DeleteRecordings(ctx context.Context, req DeleteRecordingsRequestObject) (DeleteRecordingsResponseObject, error) {
	ids := req.Body.Ids
	if len(ids) == 0 || len(ids) > maxDeleteIDs {
		return nil, apierr.BadRequest("ids must list 1-500 recordings").WithDetails(map[string]any{"field": "ids"})
	}
	if s.storage == nil {
		return nil, apierr.Internal(errors.New("storage manager not configured"))
	}
	if _, err := s.cameras.Get(ctx, req.Id); err != nil {
		return nil, err
	}
	d, err := s.storage.DeleteFiles(ctx, req.Id, ids)
	s.logDeleted(ctx, "recordings deleted", d, "camera", req.Id)
	if err != nil {
		return nil, err
	}
	return DeleteRecordings200JSONResponse(deleteResult(d)), nil
}

// ClearRecordings 删除摄像头已录完的全部录像，以及已删除的摄像头留下的录像（docs/03 §6.5）。
// 有不存在的摄像头时整个请求返回 404，不删除任何录像。
func (s *Server) ClearRecordings(ctx context.Context, req ClearRecordingsRequestObject) (ClearRecordingsResponseObject, error) {
	var ids []int64
	if req.Body.CameraIds != nil {
		ids = slices.Compact(slices.Sorted(slices.Values(*req.Body.CameraIds)))
	}
	deleted := req.Body.DeletedCameras != nil && *req.Body.DeletedCameras
	if len(ids) == 0 && !deleted {
		return nil, apierr.BadRequest("cameraIds or deletedCameras is required")
	}
	if s.storage == nil {
		return nil, apierr.Internal(errors.New("storage manager not configured"))
	}
	for _, id := range ids {
		if _, err := s.cameras.Get(ctx, id); err != nil {
			return nil, err
		}
	}
	d, err := s.storage.ClearCameras(ctx, ids, deleted)
	s.logDeleted(ctx, "recordings cleared", d, "cameras", ids, "deletedCameras", deleted)
	if err != nil {
		return nil, err
	}
	return ClearRecordings200JSONResponse(deleteResult(d)), nil
}

func deleteResult(d recording.Deleted) RecordingDeleteResult {
	return RecordingDeleteResult{Files: d.Files, Bytes: d.Bytes, Skipped: d.Skipped}
}

// logDeleted 记录谁删除了多少录像。审计日志表在 P1 加入（docs/03 §10），在那之前只写日志。
func (s *Server) logDeleted(ctx context.Context, msg string, d recording.Deleted, args ...any) {
	s.log.Info(msg, append(args, "files", d.Files, "bytes", d.Bytes, "skipped", d.Skipped, "by", principal(ctx).User.Username)...)
}

// homeTimezone 返回初始化时设置的家庭时区。
func (s *Server) homeTimezone(ctx context.Context) (string, *time.Location, error) {
	var tz string
	if err := s.db.GetSetting(ctx, auth.SettingTimezone, &tz); err != nil && !errors.Is(err, db.ErrNotFound) {
		return "", nil, err
	}
	if tz == "" {
		tz = s.defaultTimezone
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return "", nil, apierr.Internal(err)
	}
	return tz, loc, nil
}
