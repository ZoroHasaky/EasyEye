package httpapi

import (
	"context"
	"errors"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"easyeye/internal/apierr"
	"easyeye/internal/auth"
	"easyeye/internal/authz"
	"easyeye/internal/camera"
	"easyeye/internal/db"
	"easyeye/internal/recording"
)

// maxTimelineSpan 限制一次时间轴查询的范围。客户端最多显示 24 小时，留出跨时区和预加载的余量。
const maxTimelineSpan = 48 * time.Hour

// canPlayback 检查 playback 权限。没有权限按摄像头不存在处理（docs/04 §5）。
// 已删除的摄像头的录像在“已删除的摄像头”中回放，接口在 M1-S7 加入，这里只查现有的摄像头。
func (s *Server) canPlayback(ctx context.Context, id int64) error {
	if !authz.Can(principal(ctx).User, authz.Playback, id) {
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
	out := Timeline{From: from, To: to, Recordings: make([]TimeRange, len(ranges)), MotionEvents: []TimeRange{}}
	loc := from.Location()
	for i, r := range ranges {
		out.Recordings[i] = TimeRange{Start: r.Start.In(loc), End: r.End.In(loc)}
	}
	return GetTimeline200JSONResponse(out), nil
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
