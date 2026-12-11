// Package authz 是所有权限检查的唯一入口（docs/04 §5）。REST 接口、媒体代理、WebSocket 推送都调用 Can。
package authz

import "easyeye/internal/db/store"

type Action string

const (
	View     Action = "view"     // 在列表中看到摄像头
	Live     Action = "live"     // 实时预览、截图
	Playback Action = "playback" // 录像回放、时间轴
)

const RoleAdmin = "admin"

func IsAdmin(u store.User) bool { return u.Role == RoleAdmin }

// Can 判断用户能否对摄像头执行操作。管理员拥有全部权限。
// 成员的摄像头权限（user_camera_permissions）在 M2-S4 加入，在此之前成员看不到任何摄像头。
func Can(u store.User, _ Action, _ int64) bool {
	return IsAdmin(u)
}
