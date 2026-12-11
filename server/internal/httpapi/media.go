package httpapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"easyeye/internal/apierr"
	"easyeye/internal/auth"
	"easyeye/internal/authz"
	"easyeye/internal/camera"
	"easyeye/internal/engine"
	"easyeye/internal/media"
)

var (
	errCameraOffline    = apierr.New(http.StatusNotFound, "camera_offline", "camera is disabled, offline or has no such stream")
	errSessionNotFound  = apierr.NotFound("media session not found or expired")
	errMediaUnavailable = apierr.New(http.StatusBadGateway, "media_unavailable", "media engine unavailable")
)

// mediaRoutes 注册媒体代理接口（docs/03 §8）。它们的请求和响应不是 JSON，不由 oapi-codegen 生成，
// 但和其他接口一样登记在 operationAccess 中，经过 checkAccess。
func (s *Server) mediaRoutes(r chi.Router, writeErr func(http.ResponseWriter, *http.Request, error)) {
	route := func(method, pattern, operationID string, h http.HandlerFunc) {
		r.Method(method, pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, err := s.checkAccess(r.Context(), w, r, operationID)
			if err != nil {
				writeErr(w, r, err)
				return
			}
			h(w, r.WithContext(ctx))
		}))
	}
	// 回放只读录像文件，不需要媒体引擎
	s.vodRoutes(route, writeErr)
	s.wsRoutes(route, writeErr)
	// 先检查权限再检查媒体引擎：没有权限的请求一律 404，不透露摄像头是否存在（docs/04 §5）
	handle := func(method, pattern, operationID string, h http.HandlerFunc) {
		route(method, pattern, operationID, func(w http.ResponseWriter, r *http.Request) {
			if chi.URLParam(r, "id") != "" {
				id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
				if err != nil {
					writeErr(w, r, apierr.BadRequest("invalid camera id"))
					return
				}
				if err := s.canLive(r.Context(), id); err != nil {
					writeErr(w, r, err)
					return
				}
			}
			if s.engine == nil {
				writeErr(w, r, errMediaUnavailable)
				return
			}
			h(w, r)
		})
	}
	proxyErr := func(w http.ResponseWriter, r *http.Request, err error) {
		switch err {
		case media.ErrOffline:
			err = errCameraOffline
		case media.ErrNotFound:
			err = errSessionNotFound
		case media.ErrBadRequest:
			err = apierr.BadRequest("bad media request")
		case media.ErrTooLarge:
			err = apierr.New(http.StatusRequestEntityTooLarge, apierr.CodePayloadTooLarge, "sdp too large")
		default:
			err = errMediaUnavailable
		}
		writeErr(w, r, err)
	}
	if s.engine != nil {
		s.engine.Proxy().Error = proxyErr
	}

	handle(http.MethodPost, "/media/cameras/{id}/{stream}/whep", "CreateWhepSession", func(w http.ResponseWriter, r *http.Request) {
		path, err := s.livePath(r)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		s.engine.Proxy().WHEP(w, r, mediaOwner(principal(r.Context())), path)
	})
	session := func(w http.ResponseWriter, r *http.Request) {
		s.engine.Proxy().WHEPSession(w, r, mediaOwner(principal(r.Context())), chi.URLParam(r, "sid"))
	}
	handle(http.MethodPatch, "/media/whep/{sid}", "UpdateWhepSession", session)
	handle(http.MethodDelete, "/media/whep/{sid}", "DeleteWhepSession", session)
	handle(http.MethodGet, "/media/cameras/{id}/{stream}/hls/*", "GetLiveHls", func(w http.ResponseWriter, r *http.Request) {
		path, err := s.livePath(r)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		s.engine.Proxy().HLS(w, r, path, chi.URLParam(r, "*"))
	})
}

// livePath 校验 live 权限，返回 MediaMTX 中的路径。没有权限和不存在的摄像头都返回 404（docs/04 §5）。
func (s *Server) livePath(r *http.Request) (string, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		return "", apierr.BadRequest("invalid camera id")
	}
	stream := chi.URLParam(r, "stream")
	if stream != "main" && stream != "sub" {
		return "", apierr.BadRequest("stream must be main or sub")
	}
	if err := s.canLive(r.Context(), id); err != nil {
		return "", err
	}
	path, ok := s.engine.StreamPath(id, stream)
	if !ok {
		return "", errCameraOffline
	}
	return path, nil
}

func (s *Server) canLive(ctx context.Context, id int64) error {
	if !s.authz.Can(principal(ctx).User, authz.Live, id) {
		return camera.ErrNotFound
	}
	_, err := s.cameras.Get(ctx, id)
	return err
}

// mediaOwner 是 WHEP 会话的所属方。按登录会话区分：注销一台设备只关闭这台设备的预览。
func mediaOwner(p *auth.Principal) string { return sessionOwner(p.Session.ID) }

func sessionOwner(sessionID int64) string { return "session:" + strconv.FormatInt(sessionID, 10) }

// closeMediaSessions 在注销时关闭该会话的 WebRTC 预览（docs/03 §8.1）。
func (s *Server) closeMediaSessions(p *auth.Principal) {
	if s.engine == nil {
		return
	}
	if n := s.engine.Proxy().CloseOwner(mediaOwner(p)); n > 0 {
		s.log.Info("whep sessions closed on logout", "user", p.User.Username, "count", n)
	}
}

func (s *Server) GetCameraSnapshot(ctx context.Context, req GetCameraSnapshotRequestObject) (GetCameraSnapshotResponseObject, error) {
	if err := s.canLive(ctx, req.Id); err != nil {
		return nil, err
	}
	if s.engine == nil {
		return nil, errMediaUnavailable
	}
	fresh := req.Params.Fresh != nil && *req.Params.Fresh
	jpeg, err := s.engine.Snapshot(ctx, req.Id, fresh)
	if errors.Is(err, engine.ErrStreamUnavailable) {
		return nil, errCameraOffline
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s.log.Warn("snapshot", "camera", req.Id, "err", err)
		return nil, errCameraOffline
	}
	return GetCameraSnapshot200ImagejpegResponse{Body: bytes.NewReader(jpeg), ContentLength: int64(len(jpeg))}, nil
}
