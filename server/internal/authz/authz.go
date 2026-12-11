// Package authz 是所有权限检查的唯一入口（docs/04 §5）。REST 接口、媒体代理、WebSocket 推送都调用 Checker.Can。
package authz

import (
	"context"
	"log/slog"
	"sync"

	"easyeye/internal/db/store"
)

type Action string

const (
	View     Action = "view"     // 在列表中看到摄像头：有预览或回放权限之一即可
	Live     Action = "live"     // 实时预览、截图
	Playback Action = "playback" // 录像回放、时间轴、移动片段
)

const (
	RoleAdmin  = "admin"
	RoleMember = "member"
)

func IsAdmin(u store.User) bool { return u.Role == RoleAdmin }

// Perm 是成员对一个摄像头的权限。
type Perm struct{ Live, Playback bool }

// Checker 判断权限。成员的摄像头权限（user_camera_permissions）缓存在内存中，修改后调用 Invalidate 重新读取。
// 读取失败时一律拒绝。
type Checker struct {
	load func(ctx context.Context) ([]store.UserCameraPermission, error)
	log  *slog.Logger

	mu    sync.RWMutex
	perms map[int64]map[int64]Perm // 用户 ID → 摄像头 ID → 权限；nil 表示需要重新读取
}

func NewChecker(q *store.Queries, log *slog.Logger) *Checker {
	return &Checker{load: q.ListAllPermissions, log: log}
}

// Can 判断用户能否对摄像头执行操作。管理员拥有全部权限。
func (c *Checker) Can(u store.User, a Action, cameraID int64) bool {
	if IsAdmin(u) {
		return true
	}
	p := c.perm(u.ID, cameraID)
	switch a {
	case View:
		return p.Live || p.Playback
	case Live:
		return p.Live
	case Playback:
		return p.Playback
	}
	return false
}

// Of 返回成员对各摄像头的权限。管理员返回 nil（拥有全部权限）。
func (c *Checker) Of(u store.User) map[int64]Perm {
	if IsAdmin(u) {
		return nil
	}
	c.ensure()
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := map[int64]Perm{}
	for id, p := range c.perms[u.ID] {
		out[id] = p
	}
	return out
}

// Invalidate 在权限修改后调用。
func (c *Checker) Invalidate() {
	c.mu.Lock()
	c.perms = nil
	c.mu.Unlock()
}

func (c *Checker) perm(userID, cameraID int64) Perm {
	c.ensure()
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.perms[userID][cameraID]
}

func (c *Checker) ensure() {
	c.mu.RLock()
	ok := c.perms != nil
	c.mu.RUnlock()
	if ok {
		return
	}
	rows, err := c.load(context.Background())
	if err != nil {
		c.log.Error("load camera permissions", "err", err)
		return // 不缓存，下次再读
	}
	m := map[int64]map[int64]Perm{}
	for _, r := range rows {
		if m[r.UserID] == nil {
			m[r.UserID] = map[int64]Perm{}
		}
		m[r.UserID][r.CameraID] = Perm{Live: r.CanLive == 1, Playback: r.CanPlayback == 1}
	}
	c.mu.Lock()
	c.perms = m
	c.mu.Unlock()
}
