package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"easyeye/internal/auth"
	"easyeye/internal/authz"
	"easyeye/internal/db"
	"easyeye/internal/db/store"
	"easyeye/internal/engine"
	"easyeye/internal/httpx"
)

// 家庭成员、邀请和设备管理（docs/04 §4.3、§4.4，M2-S4）。

func (s *Server) toMember(ctx context.Context, u store.User) (Member, error) {
	m := Member{
		Id: u.ID, Username: u.Username, DisplayName: u.DisplayName, Role: MemberRole(u.Role), Disabled: u.Disabled == 1,
		CreatedAt: time.UnixMilli(u.CreatedAt).UTC(), Permissions: []CameraPermission{},
	}
	if u.Role == "admin" {
		return m, nil
	}
	perms, err := s.auth.Permissions(ctx, u.ID)
	if err != nil {
		return Member{}, err
	}
	for _, p := range perms {
		m.Permissions = append(m.Permissions, CameraPermission{CameraId: p.CameraID, Live: p.Live, Playback: p.Playback})
	}
	return m, nil
}

func fromPermissions(in []CameraPermission) []auth.Permission {
	out := make([]auth.Permission, len(in))
	for i, p := range in {
		out[i] = auth.Permission{CameraID: p.CameraId, Live: p.Live, Playback: p.Playback}
	}
	return out
}

func toPermissions(in []auth.Permission) []CameraPermission {
	out := make([]CameraPermission, len(in))
	for i, p := range in {
		out[i] = CameraPermission{CameraId: p.CameraID, Live: p.Live, Playback: p.Playback}
	}
	return out
}

// cameraExists 用于校验权限和邀请中的摄像头。
func (s *Server) cameraExists(ctx context.Context, id int64) bool {
	_, err := s.cameras.Get(ctx, id)
	return err == nil
}

func (s *Server) ListUsers(ctx context.Context, _ ListUsersRequestObject) (ListUsersResponseObject, error) {
	users, err := s.auth.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make(ListUsers200JSONResponse, 0, len(users))
	for _, u := range users {
		m, err := s.toMember(ctx, u)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (s *Server) CreateUser(ctx context.Context, req CreateUserRequestObject) (CreateUserResponseObject, error) {
	b := req.Body
	in := auth.UserInput{Username: b.Username, DisplayName: b.DisplayName, Password: b.Password}
	if b.Role != nil {
		r := string(*b.Role)
		in.Role = &r
	}
	var perms []CameraPermission
	if b.Permissions != nil {
		perms = *b.Permissions
	}
	u, err := s.auth.CreateUser(ctx, in, fromPermissions(perms), s.cameraExists)
	if err != nil {
		return nil, err
	}
	m, err := s.toMember(ctx, u)
	if err != nil {
		return nil, err
	}
	return CreateUser201JSONResponse(m), nil
}

func (s *Server) UpdateUser(ctx context.Context, req UpdateUserRequestObject) (UpdateUserResponseObject, error) {
	b := req.Body
	in := auth.UserInput{DisplayName: b.DisplayName, Disabled: b.Disabled, Password: deref(b.Password)}
	if b.Role != nil {
		r := string(*b.Role)
		in.Role = &r
	}
	u, err := s.auth.UpdateUser(ctx, req.Id, in)
	if err != nil {
		return nil, err
	}
	m, err := s.toMember(ctx, u)
	if err != nil {
		return nil, err
	}
	return UpdateUser200JSONResponse(m), nil
}

func (s *Server) DeleteUser(ctx context.Context, req DeleteUserRequestObject) (DeleteUserResponseObject, error) {
	if err := s.auth.DeleteUser(ctx, req.Id); err != nil {
		return nil, err
	}
	return DeleteUser204Response{}, nil
}

func (s *Server) SetUserPermissions(ctx context.Context, req SetUserPermissionsRequestObject) (SetUserPermissionsResponseObject, error) {
	if err := s.auth.SetPermissions(ctx, req.Id, fromPermissions(req.Body.Permissions), s.cameraExists); err != nil {
		return nil, err
	}
	u, err := s.auth.GetUser(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	m, err := s.toMember(ctx, u)
	if err != nil {
		return nil, err
	}
	return SetUserPermissions200JSONResponse(m), nil
}

func toSessions(list []store.Session, current int64) []Session {
	out := make([]Session, len(list))
	for i, x := range list {
		out[i] = Session{
			Id: x.ID, Client: SessionClient(x.ClientType), DeviceName: x.DeviceName, Ip: x.Ip,
			CreatedAt: time.UnixMilli(x.CreatedAt).UTC(), LastSeenAt: time.UnixMilli(x.LastSeenAt).UTC(),
			ExpiresAt: time.UnixMilli(x.ExpiresAt).UTC(), Current: x.ID == current,
		}
	}
	return out
}

func (s *Server) ListUserSessions(ctx context.Context, req ListUserSessionsRequestObject) (ListUserSessionsResponseObject, error) {
	if _, err := s.auth.GetUser(ctx, req.Id); err != nil {
		return nil, err
	}
	list, err := s.auth.Sessions(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return ListUserSessions200JSONResponse(toSessions(list, principal(ctx).Session.ID)), nil
}

func (s *Server) DeleteUserSession(ctx context.Context, req DeleteUserSessionRequestObject) (DeleteUserSessionResponseObject, error) {
	if err := s.auth.RevokeSession(ctx, req.Id, req.Sid); err != nil {
		return nil, err
	}
	return DeleteUserSession204Response{}, nil
}

func (s *Server) ListMySessions(ctx context.Context, _ ListMySessionsRequestObject) (ListMySessionsResponseObject, error) {
	p := principal(ctx)
	list, err := s.auth.Sessions(ctx, p.User.ID)
	if err != nil {
		return nil, err
	}
	return ListMySessions200JSONResponse(toSessions(list, p.Session.ID)), nil
}

func (s *Server) DeleteMySession(ctx context.Context, req DeleteMySessionRequestObject) (DeleteMySessionResponseObject, error) {
	if err := s.auth.RevokeSession(ctx, principal(ctx).User.ID, req.Id); err != nil {
		return nil, err
	}
	return DeleteMySession204Response{}, nil
}

func (s *Server) ChangePassword(ctx context.Context, req ChangePasswordRequestObject) (ChangePasswordResponseObject, error) {
	if err := s.auth.ChangePassword(ctx, principal(ctx), req.Body.CurrentPassword, req.Body.NewPassword); err != nil {
		return nil, err
	}
	return ChangePassword204Response{}, nil
}

func toInvite(inv auth.Invite, now time.Time) Invite {
	out := Invite{
		Id: inv.ID, CreatedAt: time.UnixMilli(inv.CreatedAt).UTC(), ExpiresAt: time.UnixMilli(inv.ExpiresAt).UTC(),
		Status: Pending, Permissions: toPermissions(inv.Permissions),
	}
	switch {
	case inv.UsedAt.Valid:
		out.Status = Used
		at := time.UnixMilli(inv.UsedAt.Int64).UTC()
		out.UsedAt = &at
		if inv.UsedByName != "" {
			out.UsedBy = &inv.UsedByName
		}
	case now.UnixMilli() >= inv.ExpiresAt:
		out.Status = Expired
	}
	if inv.Code != "" {
		out.Code = &inv.Code
	}
	return out
}

func (s *Server) ListInvites(ctx context.Context, _ ListInvitesRequestObject) (ListInvitesResponseObject, error) {
	list, err := s.auth.ListInvites(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make(ListInvites200JSONResponse, len(list))
	for i, inv := range list {
		out[i] = toInvite(inv, now)
	}
	return out, nil
}

func (s *Server) CreateInvite(ctx context.Context, req CreateInviteRequestObject) (CreateInviteResponseObject, error) {
	inv, err := s.auth.CreateInvite(ctx, principal(ctx).User, fromPermissions(req.Body.Permissions), s.cameraExists)
	if err != nil {
		return nil, err
	}
	return CreateInvite201JSONResponse(toInvite(inv, time.Now())), nil
}

func (s *Server) DeleteInvite(ctx context.Context, req DeleteInviteRequestObject) (DeleteInviteResponseObject, error) {
	if err := s.auth.RevokeInvite(ctx, req.Id); err != nil {
		return nil, err
	}
	return DeleteInvite204Response{}, nil
}

func (s *Server) CheckInvite(ctx context.Context, req CheckInviteRequestObject) (CheckInviteResponseObject, error) {
	inv, err := s.auth.CheckInvite(ctx, req.Body.Code)
	if err != nil {
		return nil, err
	}
	name := auth.DefaultServerName
	if err := s.db.GetSetting(ctx, auth.SettingServerName, &name); err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	return CheckInvite200JSONResponse{ServerName: name, ExpiresAt: time.UnixMilli(inv.ExpiresAt).UTC()}, nil
}

func (s *Server) AcceptInvite(ctx context.Context, req AcceptInviteRequestObject) (AcceptInviteResponseObject, error) {
	b := req.Body
	device := deref(b.DeviceName)
	if device == "" {
		device = userAgent(ctx)
	}
	res, err := s.auth.AcceptInvite(ctx, b.Code, b.Username, deref(b.DisplayName), b.Password,
		auth.LoginRequest{Client: string(b.Client), DeviceName: device, IP: httpx.ClientIP(ctx)}, s.cameraExists)
	if err != nil {
		return nil, err
	}
	body := LoginResponse{User: toUser(res.User)}
	if b.Client == AcceptInviteRequestClientWeb {
		return acceptWebResponse{body: body, tokens: res.Tokens, secure: httpx.IsSecure(ctx)}, nil
	}
	body.Tokens = toTokenPair(res.Tokens)
	return AcceptInvite200JSONResponse(body), nil
}

type acceptWebResponse struct {
	body   LoginResponse
	tokens auth.Tokens
	secure bool
}

func (r acceptWebResponse) VisitAcceptInviteResponse(w http.ResponseWriter) error {
	setSessionCookies(w, r.tokens, r.secure)
	return AcceptInvite200JSONResponse(r.body).VisitAcceptInviteResponse(w)
}

// onUsersChanged 在成员被删除、停用、改密码、权限变化后调用：刷新权限缓存，断开被注销会话的 WebSocket 和 WebRTC 预览。
// 权限变化时会话不注销，但已经建立的 WebRTC 预览不会再经过鉴权，要按新权限断开没有预览权限的摄像头（docs/04 §5）。
func (s *Server) onUsersChanged(userID int64, revoked []int64) {
	s.authz.Invalidate()
	for _, id := range revoked {
		s.hub.revokeSession(id)
		if s.engine != nil {
			s.engine.Proxy().CloseOwner(sessionOwner(id))
		}
	}
	if s.engine != nil && len(revoked) == 0 {
		s.closeUnauthorizedPreviews(userID)
	}
}

// closeUnauthorizedPreviews 关闭某个用户所有会话中、已经没有预览权限的摄像头的 WebRTC 预览。
func (s *Server) closeUnauthorizedPreviews(userID int64) {
	ctx := context.Background()
	u, err := s.auth.GetUser(ctx, userID)
	if err != nil {
		return
	}
	sessions, err := s.auth.Sessions(ctx, userID)
	if err != nil {
		s.log.Warn("close previews: list sessions", "err", err)
		return
	}
	owners := make(map[string]bool, len(sessions))
	for _, ss := range sessions {
		owners[sessionOwner(ss.ID)] = true
	}
	n := s.engine.Proxy().CloseWhere(func(owner, path string) bool {
		if !owners[owner] {
			return false
		}
		id, ok := engine.CameraOfPath(path)
		return !ok || !s.authz.Can(u, authz.Live, id)
	})
	if n > 0 {
		s.log.Info("whep sessions closed after permission change", "user", u.Username, "count", n)
	}
}
