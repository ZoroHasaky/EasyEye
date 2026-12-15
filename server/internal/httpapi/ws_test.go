package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"easyeye/internal/motion"
	"easyeye/internal/recording"
)

type fakeStorage struct {
	paused    bool
	alert     recording.Alert
	usage     map[int64]recording.Usage
	threshold uint64
	limit     uint64
}

func (f *fakeStorage) Threshold() uint64 { return f.threshold }
func (f *fakeStorage) Limit() uint64     { return f.limit }
func (f *fakeStorage) SetLimit(_ context.Context, b uint64) error {
	f.limit = b
	return nil
}
func (f *fakeStorage) SetThreshold(_ context.Context, b uint64) error {
	f.threshold = b
	return nil
}

func (f *fakeStorage) Paused() bool           { return f.paused }
func (f *fakeStorage) Alert() recording.Alert { return f.alert }
func (f *fakeStorage) Usage(context.Context) (map[int64]recording.Usage, error) {
	return f.usage, nil
}
func (f *fakeStorage) DeleteFiles(context.Context, int64, []int64) (recording.Deleted, error) {
	return recording.Deleted{}, nil
}
func (f *fakeStorage) ClearCameras(context.Context, []int64, bool) (recording.Deleted, error) {
	return recording.Deleted{}, nil
}
func (f *fakeStorage) PurgeDeleted(context.Context) (recording.Deleted, error) {
	return recording.Deleted{}, nil
}

func TestSystemStatus(t *testing.T) {
	ts, _ := newMediaTestServer(t)
	at := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	ts.s.storage = &fakeStorage{
		alert: recording.Alert{Level: "warning", DeletedBefore: at.Add(-time.Hour), At: at},
		usage: map[int64]recording.Usage{1: {CameraID: 1, Bytes: 5 << 30, Oldest: at.Add(-48 * time.Hour), BitrateKbps: 4000}},
	}
	rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/system/status", header: ts.bearer(t, "admin")})
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	st := decode[SystemStatus](t, rec)
	if st.MediaEngine != Ok || st.Timezone == "" || st.Alert == nil || st.Alert.Level != Warning || len(st.Cameras) != 2 || st.Storage == nil {
		t.Fatalf("status %+v", st)
	}
	c := st.Cameras[0]
	if c.RecordingsBytes == nil || *c.RecordingsBytes != 5<<30 || c.AverageBitrateKbps == nil || c.EstimatedDays == nil || *c.EstimatedDays < 0 {
		t.Fatalf("camera %+v", c)
	}
	if st.Cameras[1].RecordingsBytes != nil {
		t.Fatalf("camera without recordings: %+v", st.Cameras[1])
	}
}

// wsURL 在真实的 HTTP 服务上测试 WebSocket（httptest.ResponseRecorder 不支持 Hijack）。
func wsDial(t *testing.T, srv *httptest.Server, header http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	return websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/ws", header)
}

func readEvent(t *testing.T, c *websocket.Conn) event {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var e event
	if err := c.ReadJSON(&e); err != nil {
		t.Fatalf("read event: %v", err)
	}
	return e
}

func TestWebSocket(t *testing.T) {
	ts, _ := newMediaTestServer(t)
	ts.s.storage = &fakeStorage{alert: recording.Alert{Level: "critical", At: time.Now()}}
	srv := httptest.NewServer(ts.h)
	defer srv.Close()

	// 未登录
	if _, resp, err := wsDial(t, srv, nil); err == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous: %v %v", err, resp)
	}

	// Android：Bearer，不带 Origin
	h := http.Header{}
	for k, v := range ts.bearer(t, "admin") {
		h.Set(k, v)
	}
	c, _, err := wsDial(t, srv, h)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got := map[string]int{}
	for range 3 { // 2 个摄像头的状态 + 1 个存储提示
		got[readEvent(t, c).Type]++
	}
	if got["camera.status"] != 2 || got["system.alert"] != 1 {
		t.Fatalf("initial events %v", got)
	}

	// 移动片段
	start := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	ts.s.NotifyMotion(motion.Notice{Type: "motion.end", CameraID: 1, EventID: 7, Start: start, End: start.Add(5 * time.Second)})
	e := readEvent(t, c)
	data, _ := json.Marshal(e.Data)
	if e.Type != "motion.end" || !strings.Contains(string(data), `"eventId":7`) || !strings.Contains(string(data), `"end":"2026-12-11T12:00:05Z"`) {
		t.Fatalf("motion event %s %s", e.Type, data)
	}

	// Web：Cookie，必须带同源的 Origin
	login := ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/login", body: LoginRequest{Username: "admin", Password: password, Client: LoginRequestClientWeb}})
	sess, csrf := cookie(login, sessionCookie), cookie(login, csrfCookie)
	ch := http.Header{"Cookie": {sess.Name + "=" + sess.Value}}
	if _, resp, err := wsDial(t, srv, ch); err == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cookie without origin: %v %v", err, resp)
	}
	ch.Set("Origin", "https://evil.example")
	if _, resp, err := wsDial(t, srv, ch); err == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin: %v %v", err, resp)
	}
	ch.Set("Origin", srv.URL)
	wc, _, err := wsDial(t, srv, ch)
	if err != nil {
		t.Fatalf("same-origin: %v", err)
	}
	defer wc.Close()
	for range 3 {
		readEvent(t, wc)
	}

	// 注销这个 Web 会话：收到 session.revoked，连接关闭；Android 的连接不受影响
	lr := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	lr.AddCookie(sess)
	lr.Header.Set(csrfHeader, csrf.Value)
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, lr)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", rec.Code, rec.Body)
	}
	if e := readEvent(t, wc); e.Type != "session.revoked" {
		t.Fatalf("got %+v", e)
	}
	_ = wc.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, err := wc.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
		t.Fatalf("connection not closed after revoke: %v", err)
	}
	if err := c.WriteMessage(websocket.PingMessage, nil); err != nil {
		t.Fatalf("android connection affected: %v", err)
	}
}

func TestAlertJSON(t *testing.T) {
	b, _ := json.Marshal(toAlert(recording.Alert{}))
	if string(b) != `{"level":null}` {
		t.Fatalf("cleared alert: %s", b)
	}
}

func TestStatusChanged(t *testing.T) {
	base := CameraStatus{Online: true, Recording: true, BitrateKbps: 2000}
	for _, c := range []struct {
		cur   CameraStatus
		since time.Duration
		want  bool
	}{
		{base, time.Minute, false},
		{CameraStatus{Online: true, Recording: true, BitrateKbps: 2100}, 5 * time.Second, false}, // 小幅波动
		{CameraStatus{Online: true, Recording: true, BitrateKbps: 2100}, 30 * time.Second, true}, // 定时刷新
		{CameraStatus{Online: true, Recording: true, BitrateKbps: 1500}, 5 * time.Second, true},  // 变化超过 20%
		{CameraStatus{Online: false, Recording: true, BitrateKbps: 2000}, 0, true},
		{CameraStatus{Online: true, Recording: true, BitrateKbps: 2000, Viewers: 1}, 0, true},
	} {
		if got := statusChanged(base, c.cur, c.since); got != c.want {
			t.Errorf("%+v after %v: %v, want %v", c.cur, c.since, got, c.want)
		}
	}
}

func TestStorageSettings(t *testing.T) {
	ts, _ := newMediaTestServer(t)
	fs := &fakeStorage{}
	ts.s.storage = fs
	h := ts.bearer(t, "admin")
	rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/system/storage", header: h})
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	st := decode[StorageSettings](t, rec)
	if st.ThresholdBytes != nil || st.EffectiveThresholdBytes != st.AutoThresholdBytes || st.MinThresholdBytes != 1<<30 {
		t.Fatalf("defaults %+v", st)
	}
	v := int64(5 << 30)
	rec = ts.do(t, req{method: http.MethodPut, path: "/api/v1/system/storage", header: h, body: StorageSettingsInput{ThresholdBytes: &v}})
	st = decode[StorageSettings](t, rec)
	if rec.Code != http.StatusOK || fs.threshold != 5<<30 || st.ThresholdBytes == nil || *st.ThresholdBytes != v {
		t.Fatalf("set: %d %+v", rec.Code, st)
	}
	// 测试机的临时目录所在卷容量未知，只检查下限和上限都会被拒绝
	for _, bad := range []int64{1 << 20, st.MaxThresholdBytes + 1} {
		rec = ts.do(t, req{method: http.MethodPut, path: "/api/v1/system/storage", header: h, body: StorageSettingsInput{ThresholdBytes: &bad}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("threshold %d accepted: %d", bad, rec.Code)
		}
	}
	rec = ts.do(t, req{method: http.MethodPut, path: "/api/v1/system/storage", header: h, body: StorageSettingsInput{ThresholdBytes: nil}})
	if rec.Code != http.StatusOK || fs.threshold != 0 {
		t.Fatalf("reset to automatic: %d %d", rec.Code, fs.threshold)
	}

	// 录像合计的容量上限：1 GB～卷容量，null 表示不限制
	if st.LimitBytes != nil || st.MinLimitBytes != 1<<30 || st.MaxLimitBytes <= st.MaxThresholdBytes {
		t.Fatalf("limit defaults %+v", st)
	}
	l := int64(2 << 30)
	rec = ts.do(t, req{method: http.MethodPut, path: "/api/v1/system/storage", header: h, body: StorageSettingsInput{LimitBytes: &l}})
	st = decode[StorageSettings](t, rec)
	if rec.Code != http.StatusOK || fs.limit != 2<<30 || st.LimitBytes == nil || *st.LimitBytes != l || st.ThresholdBytes != nil {
		t.Fatalf("set limit: %d %+v", rec.Code, st)
	}
	for _, bad := range []int64{1 << 20, st.MaxLimitBytes + 1} {
		rec = ts.do(t, req{method: http.MethodPut, path: "/api/v1/system/storage", header: h, body: StorageSettingsInput{LimitBytes: &bad}})
		if rec.Code != http.StatusBadRequest || fs.limit != 2<<30 {
			t.Fatalf("limit %d accepted: %d", bad, rec.Code)
		}
	}
	rec = ts.do(t, req{method: http.MethodPut, path: "/api/v1/system/storage", header: h, body: StorageSettingsInput{}})
	if rec.Code != http.StatusOK || fs.limit != 0 {
		t.Fatalf("remove limit: %d %d", rec.Code, fs.limit)
	}
}
