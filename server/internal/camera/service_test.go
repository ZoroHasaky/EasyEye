package camera

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"easyeye/internal/db"
	"easyeye/internal/db/store"
	"easyeye/internal/secrets"
)

func ptr[T any](v T) *T { return &v }

type fakeProbe struct {
	mu   sync.Mutex
	urls []string
}

func (f *fakeProbe) probe(_ context.Context, rawURL string) (StreamInfo, error) {
	f.mu.Lock()
	f.urls = append(f.urls, rawURL)
	f.mu.Unlock()
	if strings.Contains(rawURL, "offline") {
		return StreamInfo{}, ErrCameraUnreachable
	}
	return StreamInfo{Video: &VideoInfo{Codec: "H264", Width: 1920, Height: 1080, FPS: 25, KeyframeInterval: 2}}, nil
}

func newTestService(t *testing.T) (*Service, *fakeProbe, *db.DB) {
	t.Helper()
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "easyeye.db"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	box, err := secrets.NewBox(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	s := NewService(d, box, Validator{InternalPorts: []int{18554}})
	f := &fakeProbe{}
	s.probe = f.probe
	return s, f, d
}

func TestCreateExtractsAndEncryptsCredentials(t *testing.T) {
	s, _, _ := newTestService(t)
	ctx := context.Background()
	c, err := s.Create(ctx, Input{
		Name:    ptr(" 门口 "),
		MainURL: ptr("rtsp://admin:S3cret%21@192.168.1.64:554/stream1"),
		SubURL:  ptr("rtsp://192.168.1.64:554/stream2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "门口" || c.MainUrl != "rtsp://192.168.1.64:554/stream1" || c.SubUrl != "rtsp://192.168.1.64:554/stream2" ||
		c.Username != "admin" || c.Enabled != 1 || c.RecordEnabled != 1 || c.RetentionDays != 7 || c.MotionSensitivity != 5 {
		t.Fatalf("camera %+v", c)
	}
	if bytes.Contains(c.PasswordEnc, []byte("S3cret")) {
		t.Fatal("password stored in plain text")
	}
	if u, p, err := s.Credentials(c); err != nil || u != "admin" || p != "S3cret!" {
		t.Fatalf("credentials %q %q %v", u, p, err)
	}
	// 密文不能挪到另一条记录上使用
	c2, err := s.Create(ctx, Input{Name: ptr("后院"), MainURL: ptr("rtsp://192.168.1.65/live")})
	if err != nil {
		t.Fatal(err)
	}
	c2.PasswordEnc = c.PasswordEnc
	if _, _, err := s.Credentials(c2); !errors.Is(err, secrets.ErrDecrypt) {
		t.Fatalf("moved ciphertext: %v", err)
	}
	if c2.Sort <= c.Sort {
		t.Fatalf("new cameras go last: %d %d", c.Sort, c2.Sort)
	}
}

func TestCreateValidation(t *testing.T) {
	s, _, _ := newTestService(t)
	ctx := context.Background()
	for _, tc := range []struct {
		in    Input
		field string
	}{
		{Input{MainURL: ptr("rtsp://h/x")}, "name"},
		{Input{Name: ptr("a")}, "mainUrl"},
		{Input{Name: ptr(strings.Repeat("长", 33)), MainURL: ptr("rtsp://h/x")}, "name"},
		{Input{Name: ptr("a"), MainURL: ptr("http://h/x")}, "mainUrl"},
		{Input{Name: ptr("a"), MainURL: ptr("rtsp://h/x"), SubURL: ptr("rtsp://127.0.0.1:18554/cam_1_main")}, "subUrl"},
		{Input{Name: ptr("a"), MainURL: ptr("rtsp://h/x"), RetentionDays: ptr(0)}, "retentionDays"},
		{Input{Name: ptr("a"), MainURL: ptr("rtsp://h/x"), RecordingsLimit: ptr(int64(1 << 20))}, "recordingsLimitBytes"},
		{Input{Name: ptr("a"), MainURL: ptr("rtsp://h/x"), RecordingsLimit: ptr(int64(-1))}, "recordingsLimitBytes"},
		{Input{Name: ptr("a"), MainURL: ptr("rtsp://h/x"), MotionSensitivity: ptr(11)}, "motionSensitivity"},
		{Input{Name: ptr("a"), MainURL: ptr("rtsp://h/x"), RoomID: ptr(int64(99))}, "roomId"},
	} {
		_, err := s.Create(ctx, tc.in)
		if f := field(err); f != tc.field {
			t.Errorf("%+v: err %v (field %q), want field %q", tc.in, err, f, tc.field)
		}
	}
}

// field 返回错误的 details.field
func field(err error) string {
	if ae := asAPI(err); ae != nil {
		f, _ := ae.Details["field"].(string)
		return f
	}
	return ""
}

func TestUpdate(t *testing.T) {
	s, _, _ := newTestService(t)
	ctx := context.Background()
	room, err := s.CreateRoom(ctx, "客厅")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Create(ctx, Input{Name: ptr("门口"), MainURL: ptr("rtsp://admin:old@192.168.1.64/stream1"), SubURL: ptr("rtsp://192.168.1.64/stream2")})
	if err != nil {
		t.Fatal(err)
	}

	c, err = s.Update(ctx, c.ID, Input{Name: ptr("大门"), RoomID: ptr(room.ID), Enabled: ptr(false), RetentionDays: ptr(30),
		RecordingsLimit: ptr(int64(50 << 30))})
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "大门" || !c.RoomID.Valid || c.RoomID.Int64 != room.ID || c.Enabled != 0 || c.RetentionDays != 30 || c.SubUrl == "" ||
		c.RecordingsLimitBytes != 50<<30 {
		t.Fatalf("after update %+v", c)
	}
	if _, p, _ := s.Credentials(c); p != "old" {
		t.Fatalf("password should be kept, got %q", p)
	}

	// 同一主机换路径：沿用密码；去掉子码流
	c, err = s.Update(ctx, c.ID, Input{MainURL: ptr("rtsp://192.168.1.64/stream9"), SubURL: ptr(""), RoomID: ptr(int64(0))})
	if err != nil {
		t.Fatal(err)
	}
	if _, p, _ := s.Credentials(c); p != "old" || c.SubUrl != "" || c.RoomID.Valid {
		t.Fatalf("same host: password %q sub %q room %v", p, c.SubUrl, c.RoomID)
	}
	// 换到别的主机必须重新输入密码
	if _, err := s.Update(ctx, c.ID, Input{MainURL: ptr("rtsp://attacker.example/x")}); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("other host without password: %v", err)
	}
	c, err = s.Update(ctx, c.ID, Input{MainURL: ptr("rtsp://192.168.1.70/x"), Password: ptr("new")})
	if err != nil {
		t.Fatal(err)
	}
	if u, p, _ := s.Credentials(c); u != "admin" || p != "new" {
		t.Fatalf("new host: %q %q", u, p)
	}
	// 清除密码
	c, err = s.Update(ctx, c.ID, Input{Password: ptr("")})
	if err != nil || len(c.PasswordEnc) != 0 {
		t.Fatalf("clear password: %v %v", c.PasswordEnc, err)
	}

	if _, err := s.Update(ctx, 999, Input{Name: ptr("x")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing camera: %v", err)
	}
}

func TestProbeAndCache(t *testing.T) {
	s, f, _ := newTestService(t)
	ctx := context.Background()
	res, err := s.Probe(ctx, ProbeInput{MainURL: "rtsp://admin:pw@192.168.1.64/stream1", SubURL: "rtsp://192.168.1.64/offline"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Main.Err != nil || res.Main.Info.Video == nil || res.Sub == nil || !errors.Is(res.Sub.Err, ErrCameraUnreachable) {
		t.Fatalf("result %+v", res)
	}
	// 子码流的地址不带账号密码，也用主码流里的账号密码连接
	if len(f.urls) != 2 || !strings.Contains(strings.Join(f.urls, " "), "rtsp://admin:pw@192.168.1.64/offline") {
		t.Fatalf("probed %v", f.urls)
	}

	// 测试过的地址新建时直接保存结果，不再连接
	c, err := s.Create(ctx, Input{Name: ptr("门口"), MainURL: ptr("rtsp://admin:pw@192.168.1.64/stream1")})
	if err != nil {
		t.Fatal(err)
	}
	info := ParseStoredInfo(c.StreamInfo)
	if info.Main == nil || info.Main.Video.Width != 1920 || info.ProbedAt == 0 || len(f.urls) != 2 {
		t.Fatalf("stored info %+v (probes %d)", info, len(f.urls))
	}
	// 换了密码就不算测试过
	c2, err := s.Create(ctx, Input{Name: ptr("门口 2"), MainURL: ptr("rtsp://admin:other@192.168.1.64/stream1")})
	if err != nil || ParseStoredInfo(c2.StreamInfo).Main != nil {
		t.Fatalf("different password reused cached result: %v", err)
	}

	// 修改已有摄像头时用已保存的密码测试，但只限原来的主机
	if _, err := s.Probe(ctx, ProbeInput{MainURL: "rtsp://192.168.1.64/stream2", CameraID: c.ID}); err != nil {
		t.Fatal(err)
	}
	if last := f.urls[len(f.urls)-1]; last != "rtsp://admin:pw@192.168.1.64/stream2" {
		t.Fatalf("stored credentials not used: %s", last)
	}
	if _, err := s.Probe(ctx, ProbeInput{MainURL: "rtsp://evil.example/x", CameraID: c.ID}); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("stored password sent to another host: %v", err)
	}
	if _, err := s.Probe(ctx, ProbeInput{MainURL: "rtsp://127.0.0.1:18554/x"}); field(err) != "mainUrl" {
		t.Fatalf("internal port: %v", err)
	}
}

func TestDeleteAndReorder(t *testing.T) {
	s, _, _ := newTestService(t)
	ctx := context.Background()
	var ids []int64
	for _, name := range []string{"一", "二", "三"} {
		c, err := s.Create(ctx, Input{Name: ptr(name), MainURL: ptr("rtsp://h/" + name)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}
	if err := s.Reorder(ctx, []int64{ids[2], ids[0], ids[1]}); err != nil {
		t.Fatal(err)
	}
	list, _ := s.List(ctx)
	if names := namesOf(list); names != "三,一,二" {
		t.Fatalf("order %s", names)
	}
	for _, bad := range [][]int64{{ids[0], ids[1]}, {ids[0], ids[1], ids[1]}, {ids[0], ids[1], 99}} {
		if err := s.Reorder(ctx, bad); field(err) != "ids" {
			t.Errorf("reorder %v: %v", bad, err)
		}
	}
	if err := s.Delete(ctx, ids[0], false); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, ids[0], true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	if _, err := s.Get(ctx, ids[0]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted camera is still visible: %v", err)
	}
	list, _ = s.List(ctx)
	if names := namesOf(list); names != "三,二" {
		t.Fatalf("after delete %s", names)
	}
}

func namesOf(list []store.Camera) string {
	var names []string
	for _, c := range list {
		names = append(names, c.Name)
	}
	return strings.Join(names, ",")
}

func TestRooms(t *testing.T) {
	s, _, _ := newTestService(t)
	ctx := context.Background()
	a, err := s.CreateRoom(ctx, "客厅")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateRoom(ctx, "院子")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRoom(ctx, "客厅"); !errors.Is(err, ErrRoomTaken) {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := s.RenameRoom(ctx, b.ID, "客厅"); !errors.Is(err, ErrRoomTaken) {
		t.Fatalf("rename to duplicate: %v", err)
	}
	if _, err := s.CreateRoom(ctx, " "); field(err) != "name" {
		t.Fatalf("empty: %v", err)
	}
	if err := s.ReorderRooms(ctx, []int64{b.ID, a.ID}); err != nil {
		t.Fatal(err)
	}
	rooms, _ := s.ListRooms(ctx)
	if len(rooms) != 2 || rooms[0].ID != b.ID {
		t.Fatalf("rooms %+v", rooms)
	}
	c, err := s.Create(ctx, Input{Name: ptr("门口"), MainURL: ptr("rtsp://h/x"), RoomID: ptr(a.ID)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRoom(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ = s.Get(ctx, c.ID); c.RoomID.Valid {
		t.Fatal("camera should leave the deleted room")
	}
	if err := s.DeleteRoom(ctx, a.ID); !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}
