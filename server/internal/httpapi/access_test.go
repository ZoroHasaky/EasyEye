package httpapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"easyeye/internal/auth"
	"easyeye/internal/db/store"
)

type specOp struct {
	method, path, id string // id 是首字母大写的 operationId，与生成代码中的方法名一致
	public           bool   // 写了 security: []
}

// specOperations 读取 api/openapi.yaml 中的全部接口。
func specOperations(t *testing.T) []specOp {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	var ops []specOp
	for path, items := range spec.Paths {
		for method, node := range items {
			switch method {
			case "get", "post", "put", "patch", "delete":
			default:
				continue // 路径级的 parameters 等
			}
			var op struct {
				OperationID string `yaml:"operationId"`
				Security    *[]any `yaml:"security"`
			}
			if err := node.Decode(&op); err != nil {
				t.Fatal(err)
			}
			ops = append(ops, specOp{
				method: strings.ToUpper(method), path: path,
				id:     strings.ToUpper(op.OperationID[:1]) + op.OperationID[1:],
				public: op.Security != nil && len(*op.Security) == 0,
			})
		}
	}
	if len(ops) == 0 {
		t.Fatal("no operations found in the spec")
	}
	return ops
}

// 每个接口都登记了访问规则；公开接口正好是 openapi.yaml 中写了 security: [] 的那些。
func TestOperationAccessMatchesSpec(t *testing.T) {
	seen := map[string]bool{}
	for _, op := range specOperations(t) {
		seen[op.id] = true
		rule, ok := operationAccess[op.id]
		switch {
		case !ok:
			t.Errorf("%s %s (%s) has no entry in operationAccess", op.method, op.path, op.id)
		case op.public != (rule == accessPublic):
			t.Errorf("%s: public in openapi.yaml = %v, but server rule is %d", op.id, op.public, rule)
		}
	}
	for id := range operationAccess {
		if !seen[id] {
			t.Errorf("operationAccess has %s, which is not in openapi.yaml", id)
		}
	}
	for id := range setupOperations {
		if operationAccess[id] != accessPublic {
			t.Errorf("setup operation %s must be public", id)
		}
	}
}

// matrixQuery 是必填的查询参数，让请求通过参数校验，真正走到 handler 中的权限检查。
var matrixQuery = map[string]string{
	"GetTimeline":      "?from=2026-12-11T00:00:00%2B08:00&to=2026-12-12T00:00:00%2B08:00",
	"GetCalendar":      "?month=2026-12",
	"GetPlayback":      "?at=2026-12-11T00:00:00%2B08:00",
	"ListMotionEvents": "?at=2026-12-11T00:00:00%2B08:00&direction=forward",
	"ListRecordings":   "?from=2026-12-11T00:00:00%2B08:00&to=2026-12-12T00:00:00%2B08:00",
}

// 路由权限矩阵（docs/04 §5）：枚举全部接口，分别以未登录、无权限成员、有权限成员、管理员的身份请求，检查访问规则生效。
func TestRoutePermissionMatrix(t *testing.T) {
	ts := newTestServer(t)
	ts.setup(t)
	ctx := context.Background()
	hash, err := auth.NewHasher().Hash(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	// kid 没有任何摄像头的权限；grandma 有摄像头 1 的预览和回放权限
	for _, name := range []string{"kid", "grandma"} {
		if _, err := ts.s.db.Queries().CreateUser(ctx, store.CreateUserParams{
			Username: name, DisplayName: name, PasswordHash: hash, Role: "member",
			PasswordChangedAt: 1, CreatedAt: 1, UpdatedAt: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// 摄像头 1 存在：成员按无权限处理应得到 404，而不是看到它
	admin := ts.bearer(t, "admin")
	if rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/cameras", header: admin,
		body: CameraInput{Name: ptr("门口"), MainUrl: ptr("rtsp://192.168.1.64/stream1")}}); rec.Code != http.StatusCreated {
		t.Fatalf("create camera: %d %s", rec.Code, rec.Body)
	}

	gm, err := ts.s.db.Queries().GetUserByUsername(ctx, "grandma")
	if err != nil {
		t.Fatal(err)
	}
	grandmaID := gm.ID
	if err := ts.s.db.Queries().AddUserPermission(ctx, store.AddUserPermissionParams{UserID: grandmaID, CameraID: 1, CanLive: 1, CanPlayback: 1}); err != nil {
		t.Fatal(err)
	}
	ts.s.authz.Invalidate()

	tokens := map[string]map[string]string{"kid": ts.bearer(t, "kid"), "grandma": ts.bearer(t, "grandma"), "admin": admin}
	call := func(op specOp, user string) (int, string) {
		sid := "abc" // WHEP 会话 ID 是字符串；成员的设备 ID 是数字
		if strings.HasPrefix(op.path, "/users/") {
			sid = "999"
		}
		// 不能用 1：/users/1 是管理员自己，/me/sessions/1 是管理员的会话，删掉会影响后面的请求
		id := "1"
		if strings.HasPrefix(op.path, "/users/") || strings.HasPrefix(op.path, "/me/sessions/") || strings.HasPrefix(op.path, "/invites/{id}") {
			id = "999"
		}
		path := strings.NewReplacer("{id}", id, "{stream}", "main", "{sid}", sid, "{file}", "index.m3u8").Replace(op.path)
		if op.id == "GetVod" {
			path = strings.Replace(path, "/vod/index.m3u8", "/vod/1-1/index.m3u8", 1)
		}
		r := req{method: op.method, path: "/api/v1" + path + matrixQuery[op.id]}
		if op.method != http.MethodGet && op.method != http.MethodDelete {
			r.body = map[string]any{}
		}
		if user != "" {
			r.header = tokens[user]
		}
		rec := ts.do(t, r)
		code := ""
		if rec.Code >= 400 {
			code = errorCode(t, rec)
		}
		if (op.id == "Logout" || op.id == "ChangePassword") && user != "" && rec.Code < 300 {
			tokens[user] = ts.bearer(t, user) // 会话已注销，后面的请求换一个
		}
		return rec.Code, code
	}

	for _, op := range specOperations(t) {
		rule := operationAccess[op.id]
		if rule == accessPublic {
			continue // 公开接口在各自的测试中覆盖
		}
		if status, code := call(op, ""); status != http.StatusUnauthorized || code != "unauthorized" {
			t.Errorf("anonymous %s %s: %d %s, want 401", op.method, op.path, status, code)
		}
		status, code := call(op, "kid")
		switch {
		case rule == accessAdmin && (status != http.StatusForbidden || code != "forbidden"):
			t.Errorf("member %s %s: %d %s, want 403", op.method, op.path, status, code)
		case rule == accessLoggedIn && (status == http.StatusUnauthorized || status == http.StatusForbidden):
			t.Errorf("member %s %s: %d %s, want access", op.method, op.path, status, code)
		}
		if status, code := call(op, "admin"); status == http.StatusUnauthorized || status == http.StatusForbidden {
			t.Errorf("admin %s %s: %d %s, want access", op.method, op.path, status, code)
		}
	}

	// 上面以管理员身份调用了全部接口，其中 DELETE /cameras/1 删掉了摄像头，logout 换掉了管理员的令牌。重新添加一个（ID 为 2），再给 grandma 授权
	if rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/cameras", header: tokens["admin"],
		body: CameraInput{Name: ptr("客厅"), MainUrl: ptr("rtsp://192.168.1.65/stream1")}}); rec.Code != http.StatusCreated {
		t.Fatalf("create camera: %d %s", rec.Code, rec.Body)
	}
	if err := ts.s.auth.SetPermissions(ctx, grandmaID, []auth.Permission{{CameraID: 2, Live: true, Playback: true}}, ts.s.cameraExists); err != nil {
		t.Fatal(err)
	}
	callCam2 := func(op specOp, user string) (int, string) {
		op.path = strings.Replace(op.path, "{id}", "2", 1)
		return call(op, user)
	}

	// 已登录接口中涉及单个摄像头的，成员没有权限时得到 404；有权限的成员能访问（得到的可能是“没有录像”“离线”等业务错误）
	cameraOps := map[string]bool{"GetCamera": true, "GetTimeline": true, "GetCalendar": true, "GetCameraSnapshot": true,
		"GetPlayback": true, "GetVod": true, "ListMotionEvents": true, "CreateWhepSession": true, "GetLiveHls": true}
	for _, op := range specOperations(t) {
		if !cameraOps[op.id] {
			continue
		}
		if status, code := callCam2(op, "kid"); status != http.StatusNotFound || code != "not_found" {
			t.Errorf("member without permission %s %s: %d %s, want 404", op.method, op.path, status, code)
		}
		status, code := callCam2(op, "grandma")
		// 回放分片的录像文件 1 不存在，有权限时也是 404（来自录像索引，不是权限检查），只检查不是 401、403
		if status == http.StatusUnauthorized || status == http.StatusForbidden || (code == "not_found" && op.id != "GetVod") {
			t.Errorf("member with permission %s %s: %d %s, want access", op.method, op.path, status, code)
		}
	}
	// 只有预览权限的成员不能回放
	if err := ts.s.auth.SetPermissions(ctx, grandmaID, []auth.Permission{{CameraID: 2, Live: true}}, ts.s.cameraExists); err != nil {
		t.Fatal(err)
	}
	if rec := ts.do(t, req{method: http.MethodGet, header: tokens["grandma"], path: "/api/v1/cameras/2/calendar?month=2026-12"}); rec.Code != http.StatusNotFound {
		t.Errorf("live-only member calendar: %d, want 404", rec.Code)
	}
	if rec := ts.do(t, req{method: http.MethodGet, header: tokens["grandma"], path: "/api/v1/cameras"}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":2`) {
		t.Errorf("live-only member should still see the camera: %d %s", rec.Code, rec.Body)
	}

	// 成员看不到没有授权的摄像头
	kid := tokens["kid"]
	if rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/cameras/1", header: kid}); rec.Code != http.StatusNotFound {
		t.Errorf("member GET /cameras/1: %d, want 404", rec.Code)
	}
	if rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/cameras", header: kid}); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("member GET /cameras: %d %s, want []", rec.Code, rec.Body)
	}
}

// bearer 以 Android 客户端登录，返回带访问令牌的请求头。
func (ts *testServer) bearer(t *testing.T, username string) map[string]string {
	t.Helper()
	rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/login",
		body: LoginRequest{Username: username, Password: password, Client: LoginRequestClientAndroid}})
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s: %d %s", username, rec.Code, rec.Body)
	}
	return map[string]string{"Authorization": "Bearer " + decode[LoginResponse](t, rec).Tokens.AccessToken}
}
