package httpapi

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestCameraAPI(t *testing.T) {
	ts := newTestServer(t)
	ts.setup(t)
	admin := ts.bearer(t, "admin")
	api := func(method, path string, body any) (int, string) {
		rec := ts.do(t, req{method: method, path: "/api/v1" + path, header: admin, body: body})
		return rec.Code, rec.Body.String()
	}

	status, body := api(http.MethodPost, "/rooms", RoomInput{Name: "客厅"})
	if status != http.StatusCreated {
		t.Fatalf("create room: %d %s", status, body)
	}
	if status, body := api(http.MethodPost, "/rooms", RoomInput{Name: "客厅"}); status != http.StatusConflict || !strings.Contains(body, "room_name_taken") {
		t.Fatalf("duplicate room: %d %s", status, body)
	}

	rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/cameras", header: admin, body: CameraInput{
		Name: ptr("门口"), MainUrl: ptr("rtsp://admin:S3cret%21@192.168.1.64:554/stream1"),
		SubUrl: ptr("rtsp://192.168.1.64:554/stream2"), RoomId: ptr(int64(1)), RetentionDays: ptr(14),
	}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create camera: %d %s", rec.Code, rec.Body)
	}
	c := decode[Camera](t, rec)
	if c.Name != "门口" || deref(c.MainUrl) != "rtsp://192.168.1.64:554/stream1" || deref(c.Username) != "admin" ||
		!deref(c.HasPassword) || c.RoomId != 1 || c.RetentionDays != 14 || !c.Enabled || !c.RecordEnabled {
		t.Fatalf("camera %+v", c)
	}
	if strings.Contains(rec.Body.String(), "S3cret") {
		t.Fatal("password leaked in the response")
	}

	status, body = api(http.MethodGet, "/cameras", nil)
	if status != http.StatusOK || strings.Count(body, `"id"`) != 1 || strings.Contains(body, "S3cret") {
		t.Fatalf("list: %d %s", status, body)
	}
	rec = ts.do(t, req{method: http.MethodPatch, path: fmt.Sprintf("/api/v1/cameras/%d", c.Id), header: admin,
		body: CameraInput{Enabled: ptr(false), RoomId: ptr(int64(0))}})
	if c2 := decode[Camera](t, rec); rec.Code != http.StatusOK || c2.Enabled || c2.RoomId != 0 || !deref(c2.HasPassword) {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	if status, body := api(http.MethodPatch, fmt.Sprintf("/cameras/%d", c.Id), CameraInput{MainUrl: ptr("rtsp://evil.example/x")}); status != http.StatusBadRequest || !strings.Contains(body, "camera_password_required") {
		t.Fatalf("move to another host without password: %d %s", status, body)
	}

	// 连接测试：地址不合规时整个请求 400，摄像头连不上时结果里带错误码
	for _, u := range []string{"http://192.168.1.64/x", "rtsp://127.0.0.1:18554/cam_1_main"} {
		if status, body := api(http.MethodPost, "/cameras/probe", ProbeRequest{MainUrl: u}); status != http.StatusBadRequest || !strings.Contains(body, "invalid_stream_url") {
			t.Errorf("probe %s: %d %s", u, status, body)
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := l.Addr().String()
	l.Close()
	rec = ts.do(t, req{method: http.MethodPost, path: "/api/v1/cameras/probe", header: admin, body: ProbeRequest{MainUrl: "rtsp://" + closed + "/x"}})
	if p := decode[ProbeResult](t, rec); rec.Code != http.StatusOK || p.Main.Ok || p.Main.Error == nil || p.Main.Error.Code != "camera_unreachable" || p.Sub != nil {
		t.Fatalf("probe closed port: %d %s", rec.Code, rec.Body)
	}

	// 屏蔽区域
	if c.MotionMasks == nil || len(c.MotionMasks) != 0 {
		t.Fatalf("new camera masks %+v", c.MotionMasks)
	}
	stamp := MotionMask{{X: 0, Y: 0}, {X: 0.3, Y: 0}, {X: 0.3, Y: 0.1}, {X: 0, Y: 0.1}}
	rec = ts.do(t, req{method: http.MethodPut, path: fmt.Sprintf("/api/v1/cameras/%d/motion-masks", c.Id), header: admin,
		body: MotionMasksInput{Masks: []MotionMask{stamp}}})
	if c2 := decode[Camera](t, rec); rec.Code != http.StatusOK || len(c2.MotionMasks) != 1 || c2.MotionMasks[0][1].X != 0.3 {
		t.Fatalf("set masks: %d %s", rec.Code, rec.Body)
	}
	if status, body := api(http.MethodPut, fmt.Sprintf("/cameras/%d/motion-masks", c.Id), MotionMasksInput{Masks: []MotionMask{stamp[:2]}}); status != http.StatusBadRequest || !strings.Contains(body, "masks") {
		t.Fatalf("mask with 2 points: %d %s", status, body)
	}
	if status, _ := api(http.MethodPut, "/cameras/999/motion-masks", MotionMasksInput{Masks: []MotionMask{}}); status != http.StatusNotFound {
		t.Fatalf("masks of a missing camera: %d", status)
	}

	if status, body := api(http.MethodPut, "/cameras/order", IdList{Ids: []int64{c.Id}}); status != http.StatusNoContent {
		t.Fatalf("reorder: %d %s", status, body)
	}
	if status, body := api(http.MethodPut, "/cameras/order", IdList{Ids: []int64{}}); status != http.StatusBadRequest {
		t.Fatalf("reorder with missing ids: %d %s", status, body)
	}
	if status, _ := api(http.MethodDelete, fmt.Sprintf("/cameras/%d", c.Id), nil); status != http.StatusNoContent {
		t.Fatalf("delete: %d", status)
	}
	if status, body := api(http.MethodGet, fmt.Sprintf("/cameras/%d", c.Id), nil); status != http.StatusNotFound || !strings.Contains(body, "not_found") {
		t.Fatalf("get deleted: %d %s", status, body)
	}
	if status, _ := api(http.MethodDelete, "/rooms/1", nil); status != http.StatusNoContent {
		t.Fatalf("delete room: %d", status)
	}
	if status, body := api(http.MethodGet, "/rooms", nil); status != http.StatusOK || strings.TrimSpace(body) != "[]" {
		t.Fatalf("rooms after delete: %d %s", status, body)
	}
}
