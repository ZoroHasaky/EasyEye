package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestMembersAPI(t *testing.T) {
	ts := newTestServer(t)
	ts.setup(t)
	admin := ts.bearer(t, "admin")
	api := func(h map[string]string, method, path string, body any) (int, string) {
		rec := ts.do(t, req{method: method, path: "/api/v1" + path, header: h, body: body})
		return rec.Code, rec.Body.String()
	}
	if status, body := api(admin, http.MethodPost, "/cameras", CameraInput{Name: ptr("门口"), MainUrl: ptr("rtsp://192.168.1.64/1")}); status != http.StatusCreated {
		t.Fatalf("camera: %d %s", status, body)
	}

	// 直接添加成员，只给预览权限
	rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/users", header: admin, body: UserCreate{
		Username: "Kid", Password: password, Permissions: &[]CameraPermission{{CameraId: 1, Live: true}},
	}})
	m := decode[Member](t, rec)
	if rec.Code != http.StatusCreated || m.Username != "kid" || m.Role != MemberRoleMember || len(m.Permissions) != 1 || m.Permissions[0].Playback {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if status, body := api(admin, http.MethodPost, "/users", UserCreate{Username: "kid", Password: "blue-whale-77"}); status != http.StatusConflict || !strings.Contains(body, "username_taken") {
		t.Fatalf("duplicate: %d %s", status, body)
	}
	if status, body := api(admin, http.MethodPost, "/users", UserCreate{Username: "kid2", Password: "12345678"}); status != http.StatusBadRequest || !strings.Contains(body, "weak_password") {
		t.Fatalf("weak: %d %s", status, body)
	}
	if status, body := api(admin, http.MethodPost, "/users", UserCreate{Username: "kid3", Password: "blue-whale-77", Permissions: &[]CameraPermission{{CameraId: 9, Live: true}}}); status != http.StatusBadRequest {
		t.Fatalf("unknown camera: %d %s", status, body)
	}

	kid := ts.bearer(t, "kid")
	if status, body := api(kid, http.MethodGet, "/cameras", nil); status != http.StatusOK || !strings.Contains(body, `"id":1`) || strings.Contains(body, "mainUrl") {
		t.Fatalf("member cameras: %d %s", status, body)
	}
	if status, _ := api(kid, http.MethodGet, "/cameras/1/calendar?month=2026-12", nil); status != http.StatusNotFound {
		t.Fatalf("member without playback: %d", status)
	}
	// 管理员加上回放权限后立即生效
	if status, body := api(admin, http.MethodPut, fmt.Sprintf("/users/%d/permissions", m.Id), PermissionList{Permissions: []CameraPermission{{CameraId: 1, Live: true, Playback: true}}}); status != http.StatusOK {
		t.Fatalf("set permissions: %d %s", status, body)
	}
	if status, _ := api(kid, http.MethodGet, "/cameras/1/calendar?month=2026-12", nil); status != http.StatusOK {
		t.Fatalf("member with playback: %d", status)
	}

	// 设备列表：成员看到自己的设备，当前会话标出来
	status, body := api(kid, http.MethodGet, "/me/sessions", nil)
	if status != http.StatusOK || !strings.Contains(body, `"current":true`) {
		t.Fatalf("my sessions: %d %s", status, body)
	}
	// 修改密码：当前设备保留，其他设备注销
	other := ts.bearer(t, "kid")
	if status, body := api(kid, http.MethodPut, "/me/password", ChangePasswordRequest{CurrentPassword: "wrong", NewPassword: "red-panda-88"}); status != http.StatusBadRequest || !strings.Contains(body, "wrong_password") {
		t.Fatalf("wrong current password: %d %s", status, body)
	}
	if status, body := api(kid, http.MethodPut, "/me/password", ChangePasswordRequest{CurrentPassword: password, NewPassword: "red-panda-88"}); status != http.StatusNoContent {
		t.Fatalf("change password: %d %s", status, body)
	}
	if status, _ := api(kid, http.MethodGet, "/me", nil); status != http.StatusOK {
		t.Fatalf("current session after password change: %d", status)
	}
	if status, _ := api(other, http.MethodGet, "/me", nil); status != http.StatusUnauthorized {
		t.Fatalf("other session after password change: %d", status)
	}

	// 停用成员：全部会话注销，不能登录
	if status, body := api(admin, http.MethodPatch, fmt.Sprintf("/users/%d", m.Id), UserUpdate{Disabled: ptr(true)}); status != http.StatusOK || !strings.Contains(body, `"disabled":true`) {
		t.Fatalf("disable: %d %s", status, body)
	}
	if status, _ := api(kid, http.MethodGet, "/me", nil); status != http.StatusUnauthorized {
		t.Fatalf("disabled member still logged in: %d", status)
	}
	// 至少保留一个启用的管理员
	if status, body := api(admin, http.MethodPatch, "/users/1", UserUpdate{Role: ptr(UserUpdateRoleMember)}); status != http.StatusConflict || !strings.Contains(body, "last_admin") {
		t.Fatalf("demote last admin: %d %s", status, body)
	}
	if status, body := api(admin, http.MethodDelete, "/users/1", nil); status != http.StatusConflict || !strings.Contains(body, "last_admin") {
		t.Fatalf("delete last admin: %d %s", status, body)
	}
	// 管理员重置成员密码，再删除成员
	if status, body := api(admin, http.MethodPatch, fmt.Sprintf("/users/%d", m.Id), UserUpdate{Disabled: ptr(false), Password: ptr("green-tea-99")}); status != http.StatusOK {
		t.Fatalf("reset password: %d %s", status, body)
	}
	if status, _ := api(admin, http.MethodDelete, fmt.Sprintf("/users/%d", m.Id), nil); status != http.StatusNoContent {
		t.Fatalf("delete: %d", status)
	}
	if status, body := api(admin, http.MethodGet, "/users", nil); status != http.StatusOK || strings.Count(body, `"username"`) != 1 {
		t.Fatalf("users after delete: %d %s", status, body)
	}
	// 成员的设备
	if status, _ := api(admin, http.MethodGet, "/users/1/sessions", nil); status != http.StatusOK {
		t.Fatalf("admin sessions: %d", status)
	}
	if status, _ := api(admin, http.MethodDelete, "/users/1/sessions/999", nil); status != http.StatusNotFound {
		t.Fatalf("unknown session: %d", status)
	}
}

func TestInviteFlow(t *testing.T) {
	ts := newTestServer(t)
	ts.setup(t)
	admin := ts.bearer(t, "admin")
	if rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/cameras", header: admin, body: CameraInput{Name: ptr("门口"), MainUrl: ptr("rtsp://192.168.1.64/1")}}); rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/invites", header: admin, body: PermissionList{Permissions: []CameraPermission{{CameraId: 1, Live: true, Playback: true}}}})
	inv := decode[Invite](t, rec)
	if rec.Code != http.StatusCreated || inv.Code == nil || len(*inv.Code) < 20 || inv.Status != Pending {
		t.Fatalf("create invite: %d %s", rec.Code, rec.Body)
	}
	code := *inv.Code

	// 打开链接不消耗邀请码
	for range 2 {
		rec = ts.do(t, req{method: http.MethodPost, path: "/api/v1/invites/check", body: InviteCode{Code: code}})
		if rec.Code != http.StatusOK || decode[InviteInfo](t, rec).ServerName == "" {
			t.Fatalf("check: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/invites/check", body: InviteCode{Code: "nope"}}); rec.Code != http.StatusNotFound || errorCode(t, rec) != "invite_invalid" {
		t.Fatalf("bad code: %d %s", rec.Code, rec.Body)
	}
	// 列表中不返回邀请码
	if rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/invites", header: admin}); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), code) {
		t.Fatalf("list leaks the code: %s", rec.Body)
	}

	// 两个人同时用同一个邀请注册：只有一个成功
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := ts.do(t, req{method: http.MethodPost, path: "/api/v1/invites/accept", body: AcceptInviteRequest{
				Code: code, Username: fmt.Sprintf("grandma%d", i), Password: password, Client: AcceptInviteRequestClientAndroid,
			}})
			codes[i] = r.Code
		}()
	}
	wg.Wait()
	if !(codes[0] == http.StatusOK) != (codes[1] == http.StatusOK) {
		t.Fatalf("concurrent accepts: %v, want exactly one 200", codes)
	}
	// 注册出来的成员带着邀请中的权限
	winner := "grandma0"
	if codes[1] == http.StatusOK {
		winner = "grandma1"
	}
	gm := ts.bearer(t, winner)
	if rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/cameras/1/calendar?month=2026-12", header: gm}); rec.Code != http.StatusOK {
		t.Fatalf("invited member playback: %d", rec.Code)
	}
	// 用过的邀请不能再用
	if rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/invites/accept", body: AcceptInviteRequest{
		Code: code, Username: "again", Password: "sunny-garden-42", Client: AcceptInviteRequestClientWeb}}); rec.Code != http.StatusNotFound {
		t.Fatalf("reuse: %d %s", rec.Code, rec.Body)
	}
	rec = ts.do(t, req{method: http.MethodGet, path: "/api/v1/invites", header: admin})
	list := decode[[]Invite](t, rec)
	if len(list) != 1 || list[0].Status != Used || list[0].UsedBy == nil || *list[0].UsedBy != winner {
		t.Fatalf("list after use: %s", rec.Body)
	}

	// Web 注册：写 Cookie，响应体中没有令牌
	rec = ts.do(t, req{method: http.MethodPost, path: "/api/v1/invites", header: admin, body: PermissionList{Permissions: []CameraPermission{}}})
	code2 := *decode[Invite](t, rec).Code
	rec = ts.do(t, req{method: http.MethodPost, path: "/api/v1/invites/accept", body: AcceptInviteRequest{
		Code: code2, Username: "grandpa", Password: "sunny-garden-42", Client: AcceptInviteRequestClientWeb}})
	if rec.Code != http.StatusOK || cookie(rec, sessionCookie) == nil || decode[LoginResponse](t, rec).Tokens != nil {
		t.Fatalf("web accept: %d %s", rec.Code, rec.Body)
	}

	// 撤销未使用的邀请
	rec = ts.do(t, req{method: http.MethodPost, path: "/api/v1/invites", header: admin, body: PermissionList{Permissions: []CameraPermission{}}})
	inv3 := decode[Invite](t, rec)
	if rec := ts.do(t, req{method: http.MethodDelete, path: fmt.Sprintf("/api/v1/invites/%d", inv3.Id), header: admin}); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d", rec.Code)
	}
	if rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/invites/check", body: InviteCode{Code: *inv3.Code}}); rec.Code != http.StatusNotFound {
		t.Fatalf("revoked invite still valid: %d", rec.Code)
	}
	if rec := ts.do(t, req{method: http.MethodDelete, path: fmt.Sprintf("/api/v1/invites/%d", inv.Id), header: admin}); rec.Code != http.StatusNotFound {
		t.Fatalf("revoking a used invite: %d", rec.Code)
	}
}

func TestDeviceName(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0":            "Edge · Windows",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1":  "Safari · iPhone",
		"Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36 MicroMessenger/8.0": "微信 · Android",
		"curl/8.5.0": "curl/8.5.0",
	} {
		if got := deviceName(ua); got != want {
			t.Errorf("%q: %q, want %q", ua, got, want)
		}
	}
}
