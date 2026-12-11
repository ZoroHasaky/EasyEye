package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"easyeye/internal/db/store"
	"easyeye/internal/mtx"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestRelayMode(t *testing.T) {
	for _, tc := range []struct {
		spec cameraSpec
		want relayMode
	}{
		{cameraSpec{audio: "", recordAudio: true}, relayNone}, // 还不知道，先直接拉流
		{cameraSpec{audio: "G711", recordAudio: true}, relayTranscode},
		{cameraSpec{audio: "MPEG-4 Audio", recordAudio: true}, relayTranscode},
		{cameraSpec{audio: "Opus", recordAudio: true}, relayNone},
		{cameraSpec{noAudio: true, recordAudio: true}, relayNone},
		{cameraSpec{noAudio: true, recordAudio: false}, relayNone},
		// 关闭录制声音：音频编码不知道也先去掉，避免录进去几秒声音
		{cameraSpec{audio: "", recordAudio: false}, relayStripped},
		{cameraSpec{audio: "Opus", recordAudio: false}, relayStripped},
	} {
		if got := tc.spec.mode(); got != tc.want {
			t.Errorf("%+v: mode %d, want %d", tc.spec, got, tc.want)
		}
	}
}

func TestDesiredPaths(t *testing.T) {
	paths := desiredPaths([]cameraSpec{
		{id: 1, mainSource: "rtsp://u:p@cam1/main", subSource: "rtsp://u:p@cam1/sub", record: true, recordAudio: true, audio: "G711"},
		{id: 2, mainSource: "rtsp://cam2/main", record: false, recordAudio: true, noAudio: true},
	})
	want := map[string]struct {
		source string
		record bool
	}{
		"cam_1_main_src": {"rtsp://u:p@cam1/main", false},
		"cam_1_main":     {"publisher", true},
		"cam_1_sub":      {"rtsp://u:p@cam1/sub", false},
		"cam_2_main":     {"rtsp://cam2/main", false},
	}
	if len(paths) != len(want) {
		t.Fatalf("paths %v", paths)
	}
	for name, w := range want {
		p, ok := paths[name]
		if !ok || p.Source != w.source || p.Record == nil || *p.Record != w.record {
			t.Errorf("%s: %+v, want %+v", name, p, w)
		}
		if w.source != "publisher" && p.RTSPTransport != "tcp" {
			t.Errorf("%s: pull over TCP", name)
		}
	}
}

func TestRelayArgs(t *testing.T) {
	trArgs := relayArgs(relayTranscode, "rtsp://in", "rtsp://out")
	if tr := strings.Join(trArgs, " "); !strings.Contains(tr, "-map 0:a:0 -c:a libopus") || slices.Contains(trArgs, "-an") {
		t.Errorf("transcode: %s", tr)
	}
	stArgs := relayArgs(relayStripped, "rtsp://in", "rtsp://out")
	st := strings.Join(stArgs, " ")
	if !slices.Contains(stArgs, "-an") || strings.Contains(st, "libopus") || !strings.HasSuffix(st, "-f rtsp -rtsp_transport tcp rtsp://out") {
		t.Errorf("stripped: %s", st)
	}
}

// fakeMTX 模拟 MediaMTX 控制 API 中用到的接口
type fakeMTX struct {
	mu     sync.Mutex
	conf   map[string]apiPath
	status []pathStatus
	calls  []string
	cred   mtx.Credential
}

func (f *fakeMTX) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, p, ok := r.BasicAuth(); !ok || u != f.cred.User || p != f.cred.Pass {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	name := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	switch {
	case r.URL.Path == "/v3/config/paths/list":
		var items []pathConf
		for n, p := range f.conf {
			items = append(items, pathConf{Name: n, Source: p.Source, RTSPTransport: p.RTSPTransport, Record: p.Record})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
		return
	case r.URL.Path == "/v3/paths/list":
		_ = json.NewEncoder(w).Encode(map[string]any{"items": f.status})
		return
	case r.URL.Path == "/v3/config/global/get":
		_, _ = w.Write([]byte("{}"))
		return
	case strings.HasPrefix(r.URL.Path, "/v3/config/paths/add/"), strings.HasPrefix(r.URL.Path, "/v3/config/paths/replace/"):
		var p apiPath
		_ = json.NewDecoder(r.Body).Decode(&p)
		f.conf[name] = p
	case strings.HasPrefix(r.URL.Path, "/v3/config/paths/delete/"):
		delete(f.conf, name)
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	f.calls = append(f.calls, strings.Split(r.URL.Path, "/")[4]+" "+name)
	_, _ = w.Write([]byte("{}"))
}

func (f *fakeMTX) takeCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.calls
	f.calls = nil
	return c
}

type fakeCameras struct{ list []store.Camera }

func (f *fakeCameras) List(context.Context) ([]store.Camera, error) { return f.list, nil }
func (f *fakeCameras) Credentials(c store.Camera) (string, string, error) {
	return c.Username, "pw-" + strconv.FormatInt(c.ID, 10), nil
}

func newTestEngine(t *testing.T, cams *fakeCameras) (*Engine, *fakeMTX) {
	t.Helper()
	e, err := New(Options{Cameras: cams, Log: quiet, RunDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeMTX{conf: map[string]apiPath{}, cred: e.server}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	e.api.base = srv.URL
	e.relayCtx, e.stopRelay = context.WithCancel(context.Background())
	t.Cleanup(e.stopRelay)
	return e, f
}

func cam(id int64, info string) store.Camera {
	return store.Camera{
		ID: id, Enabled: 1, RecordEnabled: 1, RecordAudio: 1, Username: "admin",
		MainUrl: "rtsp://192.168.1." + strconv.FormatInt(id, 10) + "/main", StreamInfo: info,
	}
}

func TestReconcile(t *testing.T) {
	g711 := `{"main":{"video":{"codec":"H264"},"audio":{"codec":"G711A"}}}`
	cams := &fakeCameras{list: []store.Camera{cam(1, g711), cam(2, "{}")}}
	cams.list[1].SubUrl = "rtsp://192.168.1.2/sub"
	e, f := newTestEngine(t, cams)
	f.conf["stale_path"] = apiPath{Source: "publisher"}
	ctx := context.Background()

	if err := e.reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	calls := strings.Join(f.takeCalls(), ",")
	for _, want := range []string{"add cam_1_main_src", "add cam_1_main", "add cam_2_main", "add cam_2_sub", "delete stale_path"} {
		if !strings.Contains(calls, want) {
			t.Errorf("missing %q in %s", want, calls)
		}
	}
	if src := f.conf["cam_1_main_src"].Source; src != "rtsp://admin:pw-1@192.168.1.1/main" {
		t.Errorf("source with credentials: %q", src)
	}
	if !f.conf["cam_1_main"].Record || f.conf["cam_1_main_src"].Record || f.conf["cam_2_sub"].Record {
		t.Errorf("recording flags %+v", f.conf)
	}

	// 已经一致时不调用
	if err := e.reconcile(ctx); err != nil || len(f.takeCalls()) != 0 {
		t.Fatalf("second reconcile should be a no-op: %v", err)
	}

	// 改地址、停用、关闭录像
	cams.list[0].MainUrl = "rtsp://192.168.1.11/main"
	cams.list[1].Enabled = 0
	if err := e.reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	calls = strings.Join(f.takeCalls(), ",")
	if !strings.Contains(calls, "replace cam_1_main_src") || !strings.Contains(calls, "delete cam_2_main") || !strings.Contains(calls, "delete cam_2_sub") {
		t.Errorf("calls %s", calls)
	}
}

func TestCollectLearnsAudioAndRunsRelay(t *testing.T) {
	cams := &fakeCameras{list: []store.Camera{cam(1, "{}")}}
	e, f := newTestEngine(t, cams)
	e.o.FFmpeg = "ffmpeg-not-installed" // 中继进程启动失败也没关系，只检查是否启动
	ctx := context.Background()
	if err := e.reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	f.takeCalls()

	// 拉到的流里有 G.711 音频：改为经过中继
	f.mu.Lock()
	f.status = []pathStatus{{Name: "cam_1_main", Online: true, InboundBytes: 1000,
		Tracks: []struct {
			Codec string `json:"codec"`
		}{{Codec: "H264"}, {Codec: "G711"}}}}
	f.mu.Unlock()
	e.collect(ctx)
	select {
	case <-e.trigger:
	default:
		t.Fatal("detected audio should trigger a reconcile")
	}
	if err := e.reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	calls := strings.Join(f.takeCalls(), ",")
	if !strings.Contains(calls, "add cam_1_main_src") || !strings.Contains(calls, "replace cam_1_main") {
		t.Fatalf("switch to relay: %s", calls)
	}

	// 原始流在线后启动中继；掉线后停止
	f.mu.Lock()
	f.status = []pathStatus{{Name: "cam_1_main_src", Online: true, InboundBytes: 5000}, {Name: "cam_1_main", Online: true, ReaderCount: 2, Recording: true}}
	f.mu.Unlock()
	e.collect(ctx)
	e.mu.Lock()
	_, running := e.relays[1]
	e.mu.Unlock()
	st, _ := e.CameraStatus(1)
	if !running || !st.Online || !st.Recording || st.Viewers != 2 {
		t.Fatalf("relay running %v, status %+v", running, st)
	}

	// 关闭录制声音：路径不变，但中继要换成去掉音轨的方式重启
	cams.list[0].RecordAudio = 0
	if err := e.reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	r, running := e.relays[1]
	e.mu.Unlock()
	if !running || r.mode != relayStripped {
		t.Fatalf("relay should restart without audio: running %v mode %d", running, r.mode)
	}

	f.mu.Lock()
	f.status = []pathStatus{{Name: "cam_1_main_src", Online: false}}
	f.mu.Unlock()
	e.collect(ctx)
	e.mu.Lock()
	_, running = e.relays[1]
	e.mu.Unlock()
	if running {
		t.Fatal("relay should stop when the source goes offline")
	}
}

func TestHookAuth(t *testing.T) {
	e, _ := newTestEngine(t, &fakeCameras{})
	post := func(token string, ev hookEvent) int {
		b, _ := json.Marshal(ev)
		r := httptest.NewRequest(http.MethodPost, "/internal/hook", bytes.NewReader(b))
		r.Header.Set("X-Hook-Token", token)
		rec := httptest.NewRecorder()
		e.handleHook(rec, r)
		return rec.Code
	}
	if code := post("wrong", hookEvent{Event: "path-available", Path: "cam_1_main_src"}); code != http.StatusForbidden {
		t.Errorf("wrong token: %d", code)
	}
	if code := post(e.hookToken, hookEvent{Event: "segment-create", Path: "cam_1_main"}); code != http.StatusNoContent {
		t.Errorf("valid hook: %d", code)
	}
}

// 子进程凭据只能操作自己的路径：中继读原始流、推主码流，不能读别的摄像头，也不能调用控制 API
func TestChildCredentialScope(t *testing.T) {
	a := mtx.NewAuthorizer()
	c := a.Issue(mtx.Grant{Action: mtx.ActionRead, Path: SourcePath(1)}, mtx.Grant{Action: mtx.ActionPublish, Path: MainPath(1)})
	for _, tc := range []struct {
		action, path string
		want         bool
	}{
		{mtx.ActionRead, "cam_1_main_src", true},
		{mtx.ActionPublish, "cam_1_main", true},
		{mtx.ActionRead, "cam_2_main_src", false},
		{mtx.ActionPublish, "cam_1_sub", false},
		{mtx.ActionAPI, "", false},
	} {
		if got := a.Allowed(mtx.AuthRequest{User: c.User, Password: c.Pass, Action: tc.action, Path: tc.path}); got != tc.want {
			t.Errorf("%s %s: %v", tc.action, tc.path, got)
		}
	}
	a.Revoke(c)
	if a.Allowed(mtx.AuthRequest{User: c.User, Password: c.Pass, Action: mtx.ActionRead, Path: "cam_1_main_src"}) {
		t.Error("revoked credential still works")
	}
}

func TestCheckListeners(t *testing.T) {
	// 127.0.0.1:18554 和 [::1]:19997 只监听回环；0.0.0.0:8800 不在检查范围内
	ok := []string{
		"  sl  local_address rem_address   st\n" +
			"   0: 0100007F:487A 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000\n" +
			"   1: 00000000:2260 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000\n",
		"  sl  local_address rem_address st\n" +
			"   0: 00000000000000000000000001000000:4DED 00000000000000000000000000000000:0000 0A\n",
	}
	if err := checkListeners(ok, []int{18554, 19997}); err != nil {
		t.Fatal(err)
	}
	bad := []string{"  sl  local_address rem_address   st\n   0: 00000000:487A 00000000:0000 0A\n"}
	if err := checkListeners(bad, []int{18554}); err == nil || !strings.Contains(err.Error(), "18554") {
		t.Fatalf("0.0.0.0:18554 should be rejected: %v", err)
	}
	// 已建立的连接（01）不算监听
	est := []string{"  sl  local_address rem_address   st\n   0: 0A0A0A0A:487A 0100007F:9999 01\n"}
	if err := checkListeners(est, []int{18554}); err != nil {
		t.Fatal(err)
	}
}

func TestParseDefaultRoute(t *testing.T) {
	table := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\n" +
		"docker0\t000011AC\t00000000\t0001\t0\t0\t0\t0000FFFF\n" +
		"wlan0\t00000000\t010AA8C0\t0003\t0\t0\t600\t00000000\n" +
		"enp6s18\t00000000\t010AA8C0\t0003\t0\t0\t100\t00000000\n"
	if got := parseDefaultRoute(table); got != "enp6s18" {
		t.Fatalf("got %q", got)
	}
	if got := parseDefaultRoute("Iface\tDestination\n"); got != "" {
		t.Fatalf("empty table: %q", got)
	}
}

func TestParseProcAddr(t *testing.T) {
	a, p, ok := parseProcAddr("0100007F:487A")
	if !ok || a.String() != "127.0.0.1" || p != 18554 {
		t.Fatalf("%v %d %v", a, p, ok)
	}
	// 确保与 net 包的地址表示一致
	if ip := net.ParseIP(a.String()); !ip.IsLoopback() {
		t.Fatal("loopback")
	}
}
