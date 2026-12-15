package httpapi

import (
	"context"
	"errors"
	"time"

	"easyeye/internal/apierr"
	"easyeye/internal/authz"
	"easyeye/internal/camera"
	"easyeye/internal/db/store"
	"easyeye/internal/motion"
)

// toCamera 转换为接口格式。地址和账号只返回给管理员（docs/04 §5）。
func (s *Server) toCamera(c store.Camera, admin bool) Camera {
	out := Camera{
		Id: c.ID, Name: c.Name, RoomId: c.RoomID.Int64, Sort: int(c.Sort), Enabled: c.Enabled == 1,
		RecordEnabled: c.RecordEnabled == 1, RecordAudio: c.RecordAudio == 1, RetentionDays: int(c.RetentionDays),
		RecordingsLimitBytes: c.RecordingsLimitBytes, MotionEnabled: c.MotionEnabled == 1, MotionSensitivity: int(c.MotionSensitivity),
		MotionMasks: toMasks(motion.ParseMasks(c.MotionMasks)),
		StreamInfo:  toCameraStreamInfo(camera.ParseStoredInfo(c.StreamInfo)),
	}
	if admin {
		hasPassword := len(c.PasswordEnc) > 0
		out.MainUrl, out.SubUrl, out.Username, out.HasPassword = &c.MainUrl, &c.SubUrl, &c.Username, &hasPassword
		port := int(c.OnvifPort.Int64)
		out.OnvifPort, out.Brand, out.Model = &port, &c.Brand, &c.Model
	}
	if s.engine != nil {
		if st, ok := s.engine.CameraStatus(c.ID); ok {
			out.Status = &CameraStatus{Online: st.Online, SubOnline: st.SubOnline, Recording: st.Recording,
				BitrateKbps: st.BitrateKbps, Viewers: st.Viewers}
		}
	}
	return out
}

func toCameraStreamInfo(s camera.StoredInfo) CameraStreamInfo {
	out := CameraStreamInfo{Main: toStreamInfo(s.Main), Sub: toStreamInfo(s.Sub)}
	if s.ProbedAt != 0 {
		t := time.UnixMilli(s.ProbedAt).UTC()
		out.ProbedAt = &t
	}
	return out
}

func toStreamInfo(s *camera.StreamInfo) *StreamInfo {
	if s == nil {
		return nil
	}
	out := &StreamInfo{}
	if v := s.Video; v != nil {
		out.Video = &VideoInfo{
			Codec: VideoInfoCodec(v.Codec), Width: v.Width, Height: v.Height, Fps: float32(v.FPS),
			KeyframeInterval: float32(v.KeyframeInterval), BFrames: v.BFrames,
		}
		if v.KeyframeIntervalIsMin {
			out.Video.KeyframeIntervalIsMin = &v.KeyframeIntervalIsMin
		}
	}
	if a := s.Audio; a != nil {
		out.Audio = &AudioInfo{Codec: a.Codec, SampleRate: a.SampleRate, Channels: a.Channels}
	}
	return out
}

func toMasks(in []motion.Polygon) []MotionMask {
	out := make([]MotionMask, len(in))
	for i, p := range in {
		out[i] = make(MotionMask, len(p))
		for j, pt := range p {
			out[i][j] = MaskPoint{X: float32(pt.X), Y: float32(pt.Y)}
		}
	}
	return out
}

func (s *Server) SetMotionMasks(ctx context.Context, req SetMotionMasksRequestObject) (SetMotionMasksResponseObject, error) {
	if req.Body == nil {
		return nil, apierr.BadRequest("request body is required")
	}
	masks := make([]motion.Polygon, len(req.Body.Masks))
	for i, m := range req.Body.Masks {
		masks[i] = make(motion.Polygon, len(m))
		for j, pt := range m {
			masks[i][j] = motion.Point{X: float64(pt.X), Y: float64(pt.Y)}
		}
	}
	c, err := s.cameras.SetMotionMasks(ctx, req.Id, masks)
	if err != nil {
		return nil, err
	}
	return SetMotionMasks200JSONResponse(s.toCamera(c, true)), nil
}

func toRoom(r store.Room) Room { return Room{Id: r.ID, Name: r.Name, Sort: int(r.Sort)} }

func toInput(in *CameraInput) camera.Input {
	if in == nil {
		return camera.Input{}
	}
	return camera.Input{
		Name: in.Name, RoomID: in.RoomId, MainURL: in.MainUrl, SubURL: in.SubUrl, Username: in.Username,
		Password: in.Password, Enabled: in.Enabled, RecordEnabled: in.RecordEnabled, RecordAudio: in.RecordAudio,
		RetentionDays: in.RetentionDays, RecordingsLimit: in.RecordingsLimitBytes, MotionEnabled: in.MotionEnabled, MotionSensitivity: in.MotionSensitivity,
		OnvifPort: in.OnvifPort, Brand: in.Brand, Model: in.Model,
	}
}

func (s *Server) ListCameras(ctx context.Context, _ ListCamerasRequestObject) (ListCamerasResponseObject, error) {
	u := principal(ctx).User
	list, err := s.cameras.List(ctx)
	if err != nil {
		return nil, err
	}
	out := ListCameras200JSONResponse{}
	for _, c := range list {
		if s.authz.Can(u, authz.View, c.ID) {
			out = append(out, s.toCamera(c, authz.IsAdmin(u)))
		}
	}
	return out, nil
}

func (s *Server) GetCamera(ctx context.Context, req GetCameraRequestObject) (GetCameraResponseObject, error) {
	u := principal(ctx).User
	// 没有权限的摄像头按不存在处理，避免泄露摄像头是否存在（docs/04 §5）
	if !s.authz.Can(u, authz.View, req.Id) {
		return nil, camera.ErrNotFound
	}
	c, err := s.cameras.Get(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return GetCamera200JSONResponse(s.toCamera(c, authz.IsAdmin(u))), nil
}

func (s *Server) CreateCamera(ctx context.Context, req CreateCameraRequestObject) (CreateCameraResponseObject, error) {
	c, err := s.cameras.Create(ctx, toInput(req.Body))
	if err != nil {
		return nil, err
	}
	s.log.Info("camera added", "camera", c.ID, "name", c.Name, "by", principal(ctx).User.Username)
	return CreateCamera201JSONResponse(s.toCamera(c, true)), nil
}

func (s *Server) UpdateCamera(ctx context.Context, req UpdateCameraRequestObject) (UpdateCameraResponseObject, error) {
	c, err := s.cameras.Update(ctx, req.Id, toInput(req.Body))
	if err != nil {
		return nil, err
	}
	return UpdateCamera200JSONResponse(s.toCamera(c, true)), nil
}

// DeleteCamera 删除摄像头。deleteRecordings 为 true 时同时删除它的录像；删除时正在写入的文件录完后，
// 在下一次清理中删除（docs/03 §6.5）。
func (s *Server) DeleteCamera(ctx context.Context, req DeleteCameraRequestObject) (DeleteCameraResponseObject, error) {
	purge := req.Params.DeleteRecordings != nil && *req.Params.DeleteRecordings
	if purge && s.storage == nil {
		return nil, apierr.Internal(errors.New("storage manager not configured"))
	}
	if err := s.cameras.Delete(ctx, req.Id, purge); err != nil {
		return nil, err
	}
	s.log.Info("camera deleted", "camera", req.Id, "deleteRecordings", purge, "by", principal(ctx).User.Username)
	if purge {
		// 摄像头已经删除；出错时标记还在，下一次清理时重试，所以仍然返回成功
		d, err := s.storage.PurgeDeleted(ctx)
		s.logDeleted(ctx, "recordings deleted with the camera", d, "camera", req.Id)
		if err != nil {
			s.log.Warn("delete recordings of the deleted camera", "camera", req.Id, "err", err)
		}
	}
	return DeleteCamera204Response{}, nil
}

func (s *Server) ReorderCameras(ctx context.Context, req ReorderCamerasRequestObject) (ReorderCamerasResponseObject, error) {
	if err := s.cameras.Reorder(ctx, req.Body.Ids); err != nil {
		return nil, err
	}
	return ReorderCameras204Response{}, nil
}

func (s *Server) ProbeCamera(ctx context.Context, req ProbeCameraRequestObject) (ProbeCameraResponseObject, error) {
	b := req.Body
	in := camera.ProbeInput{MainURL: b.MainUrl, SubURL: deref(b.SubUrl), Username: b.Username, Password: b.Password, CameraID: deref(b.CameraId)}
	res, err := s.cameras.Probe(ctx, in)
	if err != nil {
		return nil, err
	}
	out := ProbeCamera200JSONResponse{Main: s.toStreamProbe(ctx, res.Main), Hints: []ProbeResultHints{}}
	if res.Sub != nil {
		sub := s.toStreamProbe(ctx, *res.Sub)
		out.Sub = &sub
	}
	for _, h := range res.Hints {
		out.Hints = append(out.Hints, ProbeResultHints(h))
	}
	return out, nil
}

func (s *Server) toStreamProbe(ctx context.Context, p camera.StreamProbe) StreamProbe {
	if p.Err == nil {
		return StreamProbe{Ok: true, Info: toStreamInfo(&p.Info)}
	}
	e := apierr.From(p.Err)
	out := StreamProbe{Ok: false, Error: &ErrorBody{Code: e.Code, Message: e.Message}}
	if len(e.Details) > 0 {
		d := e.Details
		out.Error.Details = &d
	}
	// 账号密码错误、地址不通是用户的设置问题；其他错误记日志，便于排查兼容性
	if e.Code == apierr.CodeInternal || e.Code == "camera_protocol_error" {
		s.log.WarnContext(ctx, "camera probe failed", "err", p.Err)
	}
	if p.Info.Audio != nil || p.Info.Video != nil {
		out.Info = toStreamInfo(&p.Info)
	}
	return out
}

func (s *Server) ListRooms(ctx context.Context, _ ListRoomsRequestObject) (ListRoomsResponseObject, error) {
	rooms, err := s.cameras.ListRooms(ctx)
	if err != nil {
		return nil, err
	}
	out := ListRooms200JSONResponse{}
	for _, r := range rooms {
		out = append(out, toRoom(r))
	}
	return out, nil
}

func (s *Server) CreateRoom(ctx context.Context, req CreateRoomRequestObject) (CreateRoomResponseObject, error) {
	r, err := s.cameras.CreateRoom(ctx, req.Body.Name)
	if err != nil {
		return nil, err
	}
	return CreateRoom201JSONResponse(toRoom(r)), nil
}

func (s *Server) UpdateRoom(ctx context.Context, req UpdateRoomRequestObject) (UpdateRoomResponseObject, error) {
	r, err := s.cameras.RenameRoom(ctx, req.Id, req.Body.Name)
	if err != nil {
		return nil, err
	}
	return UpdateRoom200JSONResponse(toRoom(r)), nil
}

func (s *Server) DeleteRoom(ctx context.Context, req DeleteRoomRequestObject) (DeleteRoomResponseObject, error) {
	if err := s.cameras.DeleteRoom(ctx, req.Id); err != nil {
		return nil, err
	}
	return DeleteRoom204Response{}, nil
}

func (s *Server) ReorderRooms(ctx context.Context, req ReorderRoomsRequestObject) (ReorderRoomsResponseObject, error) {
	if err := s.cameras.ReorderRooms(ctx, req.Body.Ids); err != nil {
		return nil, err
	}
	return ReorderRooms204Response{}, nil
}

func (s *Server) DiscoverOnvif(ctx context.Context, _ DiscoverOnvifRequestObject) (DiscoverOnvifResponseObject, error) {
	found, err := s.cameras.DiscoverOnvif(ctx)
	if err != nil {
		return nil, err
	}
	out := make(DiscoverOnvif200JSONResponse, len(found))
	for i, d := range found {
		out[i] = DiscoveredCamera{Host: d.Host, Port: d.Port, Name: d.Name, Model: d.Model, Added: d.Added}
	}
	return out, nil
}

func (s *Server) ProbeOnvif(ctx context.Context, req ProbeOnvifRequestObject) (ProbeOnvifResponseObject, error) {
	if req.Body == nil {
		return nil, apierr.BadRequest("request body is required")
	}
	b := req.Body
	res, err := s.cameras.ProbeOnvif(ctx, camera.OnvifInput{Host: b.Host, Port: deref(b.Port), Username: deref(b.Username), Password: deref(b.Password)})
	if err != nil {
		return nil, err
	}
	conv := func(st camera.OnvifStream) OnvifStream {
		return OnvifStream{Url: st.URL, Codec: OnvifStreamCodec(st.Codec), Width: st.Width, Height: st.Height, Fps: float32(st.FPS), Profile: st.Profile}
	}
	out := ProbeOnvif200JSONResponse{
		Port: res.Port, Manufacturer: res.Manufacturer, Model: res.Model, Firmware: res.Firmware,
		Main: conv(res.Main), Streams: make([]OnvifStream, len(res.Streams)),
	}
	if res.Brand != "" {
		out.Brand = &res.Brand
	}
	if res.Sub != nil {
		sub := conv(*res.Sub)
		out.Sub = &sub
	}
	for i, st := range res.Streams {
		out.Streams[i] = conv(st)
	}
	return out, nil
}

func (s *Server) ListBrands(context.Context, ListBrandsRequestObject) (ListBrandsResponseObject, error) {
	list := camera.Brands()
	out := make(ListBrands200JSONResponse, len(list))
	for i, b := range list {
		out[i] = Brand{Id: b.ID, Name: b.Name, Main: b.Main, Sub: opt(b.Sub), Username: opt(b.Username),
			PasswordHint: opt(b.PasswordHint), Note: opt(b.Note)}
		if b.OnvifPort != 0 {
			out[i].OnvifPort = &b.OnvifPort
		}
	}
	return out, nil
}

// opt 把空字符串转为不返回的字段。
func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
