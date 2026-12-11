package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"easyeye/internal/apierr"
	"easyeye/internal/db/store"
)

// 成员和邀请的错误码（docs/03 §9.1）。
var (
	ErrUserNotFound     = apierr.NotFound("user not found")
	ErrUsernameTaken    = apierr.New(http.StatusConflict, "username_taken", "this username is already taken")
	ErrLastAdmin        = apierr.New(http.StatusConflict, "last_admin", "at least one enabled admin must remain")
	ErrInviteInvalid    = apierr.New(http.StatusNotFound, "invite_invalid", "invite is invalid, expired or already used")
	ErrInviteNotFound   = apierr.NotFound("invite not found")
	ErrWrongPassword    = apierr.New(http.StatusBadRequest, "wrong_password", "current password is wrong")
	ErrSessionNotFound  = apierr.NotFound("session not found")
	errCameraPermission = func(id int64) error {
		return apierr.BadRequest("camera not found").WithDetails(map[string]any{"field": "permissions", "cameraId": id})
	}
)

const (
	inviteTTL       = 24 * time.Hour
	inviteKeepUsed  = 30 * 24 * time.Hour
	inviteKeepStale = 7 * 24 * time.Hour
)

// Permission 是成员对一个摄像头的权限。
type Permission struct {
	CameraID int64 `json:"cameraId"`
	Live     bool  `json:"live"`
	Playback bool  `json:"playback"`
}

// CameraExists 检查摄像头是否存在（未删除），用于校验权限列表。
type CameraExists func(ctx context.Context, id int64) bool

// UserInput 是新建和修改成员的参数。修改时 nil 表示不修改。
type UserInput struct {
	Username    string
	DisplayName *string
	Password    string
	Role        *string
	Disabled    *bool
}

// OnUsersChanged 在成员被删除、停用、改密码或权限变化后调用（例如断开 WebSocket、刷新权限缓存）。
// 参数是受影响的用户 ID，以及被注销的会话 ID。
type OnUsersChanged func(userID int64, revokedSessions []int64)

func (s *Service) SetOnUsersChanged(f OnUsersChanged) { s.onUsersChanged = f }

func (s *Service) usersChanged(userID int64, sessions []int64) {
	if s.onUsersChanged != nil {
		s.onUsersChanged(userID, sessions)
	}
}

func (s *Service) ListUsers(ctx context.Context) ([]store.User, error) { return s.q.ListUsers(ctx) }

func (s *Service) GetUser(ctx context.Context, id int64) (store.User, error) {
	u, err := s.q.GetUserByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.User{}, ErrUserNotFound
	}
	return u, err
}

// CreateUser 由管理员直接添加成员（不经过邀请）。
func (s *Service) CreateUser(ctx context.Context, in UserInput, perms []Permission, exists CameraExists) (store.User, error) {
	role := "member"
	if in.Role != nil {
		role = *in.Role
	}
	return s.createUser(ctx, in.Username, deref(in.DisplayName), in.Password, role, perms, exists, nil)
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// createUser 校验并创建用户和权限。inTx 不为空时在同一事务中执行（接受邀请时消耗邀请码）。
func (s *Service) createUser(ctx context.Context, username, display, password, role string,
	perms []Permission, exists CameraExists, inTx func(q *store.Queries, id int64) error) (store.User, error) {
	username, err := NormalizeUsername(username)
	if err != nil {
		return store.User{}, err
	}
	if display, err = cleanName(display, username, "displayName"); err != nil {
		return store.User{}, err
	}
	if role != "admin" && role != "member" {
		return store.User{}, apierr.BadRequest("role must be admin or member").WithDetails(map[string]any{"field": "role"})
	}
	if err := CheckPassword(password, username); err != nil {
		return store.User{}, weakPassword(err)
	}
	if err := checkPerms(ctx, perms, exists); err != nil {
		return store.User{}, err
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return store.User{}, err
	}
	now := s.now().UnixMilli()
	var id int64
	err = s.db.Tx(ctx, func(q *store.Queries) error {
		if _, err := q.GetUserByUsername(ctx, username); err == nil {
			return ErrUsernameTaken
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		id, err = q.CreateUser(ctx, store.CreateUserParams{
			Username: username, DisplayName: display, PasswordHash: hash, Role: role,
			PasswordChangedAt: now, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		if role == "member" {
			if err := writePerms(ctx, q, id, perms); err != nil {
				return err
			}
		}
		if inTx != nil {
			return inTx(q, id)
		}
		return nil
	})
	if err != nil {
		return store.User{}, err
	}
	s.usersChanged(id, nil)
	s.log.Info("user created", "username", username, "role", role)
	return s.GetUser(ctx, id)
}

func checkPerms(ctx context.Context, perms []Permission, exists CameraExists) error {
	seen := map[int64]bool{}
	for _, p := range perms {
		if seen[p.CameraID] || exists == nil || !exists(ctx, p.CameraID) {
			return errCameraPermission(p.CameraID)
		}
		seen[p.CameraID] = true
	}
	return nil
}

func writePerms(ctx context.Context, q *store.Queries, userID int64, perms []Permission) error {
	if err := q.DeleteUserPermissions(ctx, userID); err != nil {
		return err
	}
	for _, p := range perms {
		if !p.Live && !p.Playback {
			continue
		}
		if err := q.AddUserPermission(ctx, store.AddUserPermissionParams{
			UserID: userID, CameraID: p.CameraID, CanLive: b2i(p.Live), CanPlayback: b2i(p.Playback),
		}); err != nil {
			return err
		}
	}
	return nil
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// UpdateUser 修改成员的显示名称、角色、是否停用，或者由管理员重置密码。停用、改角色、重置密码时注销该成员的全部会话
// （docs/04 §4.3）。至少保留一个启用的管理员。
func (s *Service) UpdateUser(ctx context.Context, id int64, in UserInput) (store.User, error) {
	u, err := s.GetUser(ctx, id)
	if err != nil {
		return store.User{}, err
	}
	display, role, disabled := u.DisplayName, u.Role, u.Disabled == 1
	if in.DisplayName != nil {
		if display, err = cleanName(*in.DisplayName, u.Username, "displayName"); err != nil {
			return store.User{}, err
		}
	}
	if in.Role != nil {
		if *in.Role != "admin" && *in.Role != "member" {
			return store.User{}, apierr.BadRequest("role must be admin or member").WithDetails(map[string]any{"field": "role"})
		}
		role = *in.Role
	}
	if in.Disabled != nil {
		disabled = *in.Disabled
	}
	var hash string
	if in.Password != "" {
		if err := CheckPassword(in.Password, u.Username); err != nil {
			return store.User{}, weakPassword(err)
		}
		if hash, err = s.hasher.Hash(ctx, in.Password); err != nil {
			return store.User{}, err
		}
	}
	revoke := hash != "" || role != u.Role || (disabled && u.Disabled == 0)
	now := s.now().UnixMilli()
	var revoked []int64
	err = s.db.Tx(ctx, func(q *store.Queries) error {
		if err := q.UpdateUser(ctx, store.UpdateUserParams{DisplayName: display, Role: role, Disabled: b2i(disabled), UpdatedAt: now, ID: id}); err != nil {
			return err
		}
		if n, err := q.CountAdmins(ctx); err != nil {
			return err
		} else if n == 0 {
			return ErrLastAdmin
		}
		if hash != "" {
			if err := q.UpdatePassword(ctx, store.UpdatePasswordParams{PasswordHash: hash, PasswordChangedAt: now, UpdatedAt: now, ID: id}); err != nil {
				return err
			}
		}
		if role == "admin" {
			if err := q.DeleteUserPermissions(ctx, id); err != nil {
				return err
			}
		}
		if revoke {
			revoked, err = q.DeleteOtherSessions(ctx, store.DeleteOtherSessionsParams{UserID: id, ID: 0})
			return err
		}
		return nil
	})
	if err != nil {
		return store.User{}, err
	}
	s.usersChanged(id, revoked)
	return s.GetUser(ctx, id)
}

// DeleteUser 删除成员，会话和权限一并删除。不能删除最后一个启用的管理员。
func (s *Service) DeleteUser(ctx context.Context, id int64) error {
	if _, err := s.GetUser(ctx, id); err != nil {
		return err
	}
	var revoked []int64
	err := s.db.Tx(ctx, func(q *store.Queries) error {
		var err error
		if revoked, err = q.DeleteOtherSessions(ctx, store.DeleteOtherSessionsParams{UserID: id, ID: 0}); err != nil {
			return err
		}
		if err := q.DeleteUser(ctx, id); err != nil {
			return err
		}
		n, err := q.CountAdmins(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrLastAdmin
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.usersChanged(id, revoked)
	return nil
}

// Permissions 返回成员的摄像头权限。
func (s *Service) Permissions(ctx context.Context, userID int64) ([]Permission, error) {
	rows, err := s.q.ListUserPermissions(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Permission, len(rows))
	for i, r := range rows {
		out[i] = Permission{CameraID: r.CameraID, Live: r.CanLive == 1, Playback: r.CanPlayback == 1}
	}
	return out, nil
}

// SetPermissions 整体替换成员的摄像头权限。管理员不需要设置，返回 bad_request。
func (s *Service) SetPermissions(ctx context.Context, userID int64, perms []Permission, exists CameraExists) error {
	u, err := s.GetUser(ctx, userID)
	if err != nil {
		return err
	}
	if u.Role == "admin" {
		return apierr.BadRequest("admins have access to all cameras")
	}
	if err := checkPerms(ctx, perms, exists); err != nil {
		return err
	}
	if err := s.db.Tx(ctx, func(q *store.Queries) error { return writePerms(ctx, q, userID, perms) }); err != nil {
		return err
	}
	s.usersChanged(userID, nil)
	return nil
}

// Sessions 返回用户未过期的会话（设备列表）。
func (s *Service) Sessions(ctx context.Context, userID int64) ([]store.Session, error) {
	return s.q.ListUserSessions(ctx, store.ListUserSessionsParams{UserID: userID, Now: s.now().UnixMilli()})
}

// RevokeSession 注销用户的一个会话。
func (s *Service) RevokeSession(ctx context.Context, userID, sessionID int64) error {
	n, err := s.q.DeleteUserSession(ctx, store.DeleteUserSessionParams{ID: sessionID, UserID: userID})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrSessionNotFound
	}
	s.usersChanged(userID, []int64{sessionID})
	return nil
}

// ChangePassword 用户修改自己的密码：校验当前密码，修改后注销该用户的其他会话，保留当前会话。
func (s *Service) ChangePassword(ctx context.Context, p *Principal, current, next string) error {
	ok, err := s.hasher.Verify(ctx, current, p.User.PasswordHash)
	if err != nil {
		return err
	}
	if !ok {
		return ErrWrongPassword
	}
	if err := CheckPassword(next, p.User.Username); err != nil {
		return weakPassword(err)
	}
	hash, err := s.hasher.Hash(ctx, next)
	if err != nil {
		return err
	}
	now := s.now().UnixMilli()
	var revoked []int64
	err = s.db.Tx(ctx, func(q *store.Queries) error {
		if err := q.UpdatePassword(ctx, store.UpdatePasswordParams{PasswordHash: hash, PasswordChangedAt: now, UpdatedAt: now, ID: p.User.ID}); err != nil {
			return err
		}
		revoked, err = q.DeleteOtherSessions(ctx, store.DeleteOtherSessionsParams{UserID: p.User.ID, ID: p.Session.ID})
		return err
	})
	if err != nil {
		return err
	}
	s.usersChanged(p.User.ID, revoked)
	s.log.Info("password changed", "username", p.User.Username, "other_sessions_revoked", len(revoked))
	return nil
}

// Invite 是一个邀请。Code 只在创建时返回。
type Invite struct {
	store.Invite
	Code        string
	UsedByName  string
	Permissions []Permission
}

// CreateInvite 生成 128 位随机邀请码，24 小时内有效，只存哈希（docs/04 §4.4）。
func (s *Service) CreateInvite(ctx context.Context, by store.User, perms []Permission, exists CameraExists) (Invite, error) {
	if err := checkPerms(ctx, perms, exists); err != nil {
		return Invite{}, err
	}
	if perms == nil {
		perms = []Permission{}
	}
	raw, _ := json.Marshal(perms)
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	code := base64.RawURLEncoding.EncodeToString(b)
	now := s.now()
	id, err := s.q.CreateInvite(ctx, store.CreateInviteParams{
		CodeHash: hashToken(code), CreatedBy: by.ID, Permissions: string(raw),
		ExpiresAt: now.Add(inviteTTL).UnixMilli(), CreatedAt: now.UnixMilli(),
	})
	if err != nil {
		return Invite{}, err
	}
	s.log.Info("invite created", "by", by.Username, "invite", id)
	return Invite{Invite: store.Invite{ID: id, CreatedBy: by.ID, Permissions: string(raw), ExpiresAt: now.Add(inviteTTL).UnixMilli(), CreatedAt: now.UnixMilli()},
		Code: code, Permissions: perms}, nil
}

// ListInvites 返回邀请，最近创建的在前。顺便清理很早以前的邀请。
func (s *Service) ListInvites(ctx context.Context) ([]Invite, error) {
	now := s.now()
	if _, err := s.q.DeleteOldInvites(ctx, store.DeleteOldInvitesParams{
		UsedBefore: now.Add(-inviteKeepUsed).UnixMilli(), ExpiredBefore: now.Add(-inviteKeepStale).UnixMilli(),
	}); err != nil {
		s.log.Warn("delete old invites", "err", err)
	}
	rows, err := s.q.ListInvites(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Invite, len(rows))
	for i, r := range rows {
		out[i] = Invite{Invite: store.Invite{ID: r.ID, CreatedBy: r.CreatedBy, Permissions: r.Permissions, ExpiresAt: r.ExpiresAt,
			UsedAt: r.UsedAt, UsedBy: r.UsedBy, CreatedAt: r.CreatedAt}, UsedByName: r.UsedByName, Permissions: parsePerms(r.Permissions)}
	}
	return out, nil
}

func parsePerms(raw string) []Permission {
	var p []Permission
	if json.Unmarshal([]byte(raw), &p) != nil || p == nil {
		return []Permission{}
	}
	return p
}

// RevokeInvite 撤销未使用的邀请。
func (s *Service) RevokeInvite(ctx context.Context, id int64) error {
	n, err := s.q.DeleteUnusedInvite(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrInviteNotFound
	}
	return nil
}

// CheckInvite 查询邀请是否有效，不消耗邀请码（打开邀请链接时调用，docs/04 §4.4 第 4 条）。
func (s *Service) CheckInvite(ctx context.Context, code string) (store.Invite, error) {
	inv, err := s.q.GetInviteByCode(ctx, hashToken(strings.TrimSpace(code)))
	if errors.Is(err, sql.ErrNoRows) {
		return store.Invite{}, ErrInviteInvalid
	}
	if err != nil {
		return store.Invite{}, err
	}
	if inv.UsedAt.Valid || s.now().UnixMilli() >= inv.ExpiresAt {
		return store.Invite{}, ErrInviteInvalid
	}
	return inv, nil
}

// AcceptInvite 用邀请码注册成员并登录（docs/04 §4.4）。邀请码只在注册成功时消耗。
func (s *Service) AcceptInvite(ctx context.Context, code, username, display, password string, login LoginRequest, exists CameraExists) (LoginResult, error) {
	if login.Client != ClientWeb && login.Client != ClientAndroid {
		return LoginResult{}, apierr.BadRequest("client must be web or android").WithDetails(map[string]any{"field": "client"})
	}
	inv, err := s.CheckInvite(ctx, code)
	if err != nil {
		return LoginResult{}, err
	}
	// 邀请创建后摄像头可能被删除了：跳过不存在的，不让注册失败
	var perms []Permission
	for _, p := range parsePerms(inv.Permissions) {
		if exists != nil && exists(ctx, p.CameraID) {
			perms = append(perms, p)
		}
	}
	user, err := s.createUser(ctx, username, display, password, "member", perms, exists, func(q *store.Queries, id int64) error {
		n, err := q.UseInvite(ctx, store.UseInviteParams{Now: s.now().UnixMilli(), UsedBy: sql.NullInt64{Int64: id, Valid: true}, ID: inv.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrInviteInvalid // 同时有另一个人用这个邀请注册了
		}
		return nil
	})
	if err != nil {
		return LoginResult{}, err
	}
	s.log.Info("invite accepted", "invite", inv.ID, "username", user.Username)
	tokens, err := s.createSession(ctx, user.ID, login)
	if err != nil {
		return LoginResult{}, err
	}
	return LoginResult{User: user, Tokens: tokens}, nil
}
