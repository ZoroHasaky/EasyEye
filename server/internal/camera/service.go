package camera

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"easyeye/internal/apierr"
	"easyeye/internal/db"
	"easyeye/internal/db/store"
	"easyeye/internal/motion"
	"easyeye/internal/secrets"
)

const (
	maxNameLen     = 32
	maxRoomNameLen = 16
	probeCacheTTL  = 10 * time.Minute
	// 录像容量上限的范围（docs/03 §6.4）
	MinRecordingsLimit = 1 << 30
	MaxRecordingsLimit = 1 << 50
)

var (
	ErrNotFound     = apierr.NotFound("camera not found")
	ErrRoomNotFound = apierr.NotFound("room not found")
	ErrRoomTaken    = apierr.New(http.StatusConflict, "room_name_taken", "a room with this name already exists")
)

func fieldError(field, message string) error {
	return apierr.BadRequest(message).WithDetails(map[string]any{"field": field})
}

// StoredInfo 是 cameras.stream_info 的内容：最近一次连接测试的结果。
type StoredInfo struct {
	Main     *StreamInfo `json:"main,omitempty"`
	Sub      *StreamInfo `json:"sub,omitempty"`
	ProbedAt int64       `json:"probedAt,omitempty"` // UTC 毫秒
}

// ParseStoredInfo 解析 stream_info，内容损坏时返回空值。
func ParseStoredInfo(raw string) StoredInfo {
	var s StoredInfo
	_ = json.Unmarshal([]byte(raw), &s)
	return s
}

// Input 是新建和修改摄像头的参数。指针为 nil 表示不修改（新建时取默认值）。
type Input struct {
	Name *string
	// RoomID 为 0 表示不属于任何房间
	RoomID   *int64
	MainURL  *string
	SubURL   *string // 空字符串表示没有子码流
	Username *string
	// Password 为 nil 表示不修改，空字符串表示清除
	Password      *string
	Enabled       *bool
	RecordEnabled *bool
	RecordAudio   *bool
	RetentionDays *int
	// RecordingsLimit 是录像容量上限（字节），0 表示不限制
	RecordingsLimit   *int64
	MotionEnabled     *bool
	MotionSensitivity *int
	// OnvifPort、Brand、Model 来自 ONVIF 探测（POST /onvif/probe），用于截图（GetSnapshotUri）和兼容性统计。
	// OnvifPort 为 0 表示不是通过 ONVIF 添加的
	OnvifPort *int
	Brand     *string
	Model     *string
}

type Service struct {
	db        *db.DB
	q         *store.Queries
	box       *secrets.Box
	validator Validator
	now       func() time.Time
	probe     func(ctx context.Context, rawURL string) (StreamInfo, error)
	// ONVIF 探测：测试中换成本机的模拟设备
	checkHost  func(host string) (string, error)
	onvifPorts []int

	cacheMu sync.Mutex
	cache   map[[32]byte]cachedProbe

	// OnChange 在摄像头新建、修改、删除后调用，用于让 MediaMTX 立即同步路径（docs/03 §2.4）
	OnChange func()
}

func (s *Service) changed() {
	if s.OnChange != nil {
		s.OnChange()
	}
}

type cachedProbe struct {
	info StreamInfo
	at   time.Time
}

func NewService(d *db.DB, box *secrets.Box, v Validator) *Service {
	return &Service{db: d, q: d.Queries(), box: box, validator: v, now: time.Now, probe: Probe, cache: map[[32]byte]cachedProbe{},
		checkHost: checkHost, onvifPorts: OnvifPorts}
}

func (s *Service) List(ctx context.Context) ([]store.Camera, error) {
	return s.q.ListCameras(ctx)
}

func (s *Service) Get(ctx context.Context, id int64) (store.Camera, error) {
	c, err := s.q.GetCamera(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Camera{}, ErrNotFound
	}
	return c, err
}

// Credentials 解密摄像头的账号密码。
func (s *Service) Credentials(c store.Camera) (username, password string, err error) {
	if len(c.PasswordEnc) == 0 {
		return c.Username, "", nil
	}
	p, err := s.box.Open(c.PasswordEnc, passwordAAD(c.ID))
	if err != nil {
		return "", "", fmt.Errorf("camera %d password: %w", c.ID, err)
	}
	return c.Username, string(p), nil
}

func passwordAAD(id int64) []byte { return fmt.Appendf(nil, "easyeye-camera-v1|%d|password", id) }

// ErrPasswordRequired：地址换到了别的主机，不能沿用已保存的密码。否则拿到管理员会话的人可以把地址改成
// 自己的 RTSP 服务器，用 Basic 认证套出摄像头密码（接口本身从不返回密码明文）。
var ErrPasswordRequired = apierr.New(http.StatusBadRequest, "camera_password_required",
	"enter the password again when moving the camera to another host").WithDetails(map[string]any{"field": "password"})

// reusePassword 返回已保存的密码，前提是新地址的主机都是原来用过的。
func (s *Service) reusePassword(old store.Camera, r resolved) (string, error) {
	_, password, err := s.Credentials(old)
	if err != nil || password == "" {
		return password, err
	}
	known := map[string]bool{}
	for _, u := range []string{old.MainUrl, old.SubUrl} {
		if u != "" {
			known[strings.ToLower(MustParse(u).u.Host)] = true
		}
	}
	for _, u := range []StreamURL{r.main, r.sub} {
		if !u.IsZero() && !known[strings.ToLower(u.u.Host)] {
			return "", ErrPasswordRequired
		}
	}
	return password, nil
}

// resolved 是校验后的地址和账号密码
type resolved struct {
	main, sub          StreamURL
	username, password string
	passwordSet        bool
}

// resolve 校验地址，并确定账号密码：明确填写的优先，其次是地址里带的。
// old 是修改前的摄像头，新建时为 nil。
func (s *Service) resolve(in Input, old *store.Camera) (resolved, error) {
	var r resolved
	var mainUser, mainPass, subUser, subPass string
	var err error
	switch {
	case in.MainURL != nil:
		r.main, mainUser, mainPass, err = s.validator.Parse("mainUrl", *in.MainURL)
		if err != nil {
			return r, err
		}
	case old != nil:
		r.main = MustParse(old.MainUrl)
	default:
		return r, fieldError("mainUrl", "mainUrl is required")
	}
	switch {
	case in.SubURL != nil && strings.TrimSpace(*in.SubURL) != "":
		r.sub, subUser, subPass, err = s.validator.Parse("subUrl", *in.SubURL)
		if err != nil {
			return r, err
		}
	case in.SubURL == nil && old != nil && old.SubUrl != "":
		r.sub = MustParse(old.SubUrl)
	}

	if old != nil {
		r.username = old.Username
	}
	switch {
	case in.Username != nil:
		r.username = strings.TrimSpace(*in.Username)
	case mainUser != "":
		r.username = mainUser
	case subUser != "":
		r.username = subUser
	}
	switch {
	case in.Password != nil:
		r.password, r.passwordSet = *in.Password, true
	case mainPass != "":
		r.password, r.passwordSet = mainPass, true
	case subPass != "":
		r.password, r.passwordSet = subPass, true
	}
	if len(r.username) > 128 || len(r.password) > 128 {
		return r, fieldError("username", "username and password must be at most 128 bytes")
	}
	return r, nil
}

func cleanName(field, s string, maxLen int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > maxLen || strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", fieldError(field, fmt.Sprintf("%s must be 1-%d characters", field, maxLen))
	}
	return s, nil
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// settings 把 Input 中的开关和数值合并到 base 上，并检查范围。
func (s *Service) settings(ctx context.Context, in Input, base store.UpdateCameraParams) (store.UpdateCameraParams, error) {
	p := base
	if in.Name != nil {
		name, err := cleanName("name", *in.Name, maxNameLen)
		if err != nil {
			return p, err
		}
		p.Name = name
	}
	if in.RoomID != nil {
		p.RoomID = sql.NullInt64{}
		if *in.RoomID != 0 {
			if _, err := s.q.GetRoom(ctx, *in.RoomID); errors.Is(err, sql.ErrNoRows) {
				return p, fieldError("roomId", "room not found")
			} else if err != nil {
				return p, err
			}
			p.RoomID = sql.NullInt64{Int64: *in.RoomID, Valid: true}
		}
	}
	for _, b := range []struct {
		in  *bool
		out *int64
	}{
		{in.Enabled, &p.Enabled}, {in.RecordEnabled, &p.RecordEnabled},
		{in.RecordAudio, &p.RecordAudio}, {in.MotionEnabled, &p.MotionEnabled},
	} {
		if b.in != nil {
			*b.out = boolInt(*b.in)
		}
	}
	if in.RetentionDays != nil {
		if *in.RetentionDays < 1 || *in.RetentionDays > 365 {
			return p, fieldError("retentionDays", "retentionDays must be 1-365")
		}
		p.RetentionDays = int64(*in.RetentionDays)
	}
	if in.RecordingsLimit != nil {
		if v := *in.RecordingsLimit; v != 0 && (v < MinRecordingsLimit || v > MaxRecordingsLimit) {
			return p, fieldError("recordingsLimitBytes", "recordingsLimitBytes must be 0 or 1 GB-1 PB")
		}
		p.RecordingsLimitBytes = *in.RecordingsLimit
	}
	if in.MotionSensitivity != nil {
		if *in.MotionSensitivity < 1 || *in.MotionSensitivity > 10 {
			return p, fieldError("motionSensitivity", "motionSensitivity must be 1-10")
		}
		p.MotionSensitivity = int64(*in.MotionSensitivity)
	}
	if in.OnvifPort != nil {
		if *in.OnvifPort < 0 || *in.OnvifPort > 65535 {
			return p, fieldError("onvifPort", "onvifPort must be 1-65535")
		}
		p.OnvifPort = sql.NullInt64{Int64: int64(*in.OnvifPort), Valid: *in.OnvifPort != 0}
	}
	for _, f := range []struct {
		in    *string
		out   *string
		field string
	}{{in.Brand, &p.Brand, "brand"}, {in.Model, &p.Model, "model"}} {
		if f.in != nil {
			v := strings.TrimSpace(*f.in)
			if len(v) > 64 {
				return p, fieldError(f.field, f.field+" must be at most 64 bytes")
			}
			*f.out = v
		}
	}
	return p, nil
}

// Create 新建摄像头。名称和主码流地址必填；最近 10 分钟内做过连接测试的，测试结果一并保存。
func (s *Service) Create(ctx context.Context, in Input) (store.Camera, error) {
	if in.Name == nil {
		return store.Camera{}, fieldError("name", "name is required")
	}
	r, err := s.resolve(in, nil)
	if err != nil {
		return store.Camera{}, err
	}
	p, err := s.settings(ctx, in, store.UpdateCameraParams{
		Enabled: 1, RecordEnabled: 1, RecordAudio: 1, RetentionDays: 7, MotionEnabled: 1, MotionSensitivity: 5,
	})
	if err != nil {
		return store.Camera{}, err
	}
	now := s.now()
	info := s.cachedInfo(r, StoredInfo{})
	var id int64
	err = s.db.Tx(ctx, func(q *store.Queries) error {
		sort, err := q.MaxCameraSort(ctx)
		if err != nil {
			return err
		}
		id, err = q.CreateCamera(ctx, store.CreateCameraParams{
			Name: p.Name, RoomID: p.RoomID, Sort: sort + 1, Enabled: p.Enabled,
			MainUrl: r.main.String(), SubUrl: r.sub.String(), Username: r.username,
			OnvifPort: p.OnvifPort, Brand: p.Brand, Model: p.Model,
			RecordEnabled: p.RecordEnabled, RecordAudio: p.RecordAudio, RetentionDays: p.RetentionDays,
			RecordingsLimitBytes: p.RecordingsLimitBytes, MotionEnabled: p.MotionEnabled, MotionSensitivity: p.MotionSensitivity,
			StreamInfo: info, CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli(),
		})
		if err != nil {
			return err
		}
		// 密码以摄像头 ID 作为附加数据加密，所以在拿到 ID 之后再写入
		return s.setPassword(ctx, q, id, r.password, now)
	})
	if err != nil {
		return store.Camera{}, err
	}
	s.changed()
	return s.Get(ctx, id)
}

func (s *Service) setPassword(ctx context.Context, q *store.Queries, id int64, password string, now time.Time) error {
	var enc []byte
	if password != "" {
		enc = s.box.Seal([]byte(password), passwordAAD(id))
	}
	return q.SetCameraPassword(ctx, store.SetCameraPasswordParams{PasswordEnc: enc, UpdatedAt: now.UnixMilli(), ID: id})
}

// Update 修改摄像头。地址变化时，测试结果换成最近 10 分钟内对新地址的测试结果，没有则清空。
func (s *Service) Update(ctx context.Context, id int64, in Input) (store.Camera, error) {
	old, err := s.Get(ctx, id)
	if err != nil {
		return store.Camera{}, err
	}
	r, err := s.resolve(in, &old)
	if err != nil {
		return store.Camera{}, err
	}
	p, err := s.settings(ctx, in, store.UpdateCameraParams{
		Name: old.Name, RoomID: old.RoomID, Enabled: old.Enabled, RecordEnabled: old.RecordEnabled,
		RecordAudio: old.RecordAudio, RetentionDays: old.RetentionDays, RecordingsLimitBytes: old.RecordingsLimitBytes,
		MotionEnabled:     old.MotionEnabled,
		MotionSensitivity: old.MotionSensitivity, OnvifPort: old.OnvifPort, Brand: old.Brand, Model: old.Model,
	})
	if err != nil {
		return store.Camera{}, err
	}
	if !r.passwordSet {
		if r.password, err = s.reusePassword(old, r); err != nil {
			return store.Camera{}, err
		}
	}
	prev := StoredInfo{}
	if r.main.String() == old.MainUrl && r.sub.String() == old.SubUrl {
		prev = ParseStoredInfo(old.StreamInfo)
	}
	now := s.now()
	p.MainUrl, p.SubUrl, p.Username = r.main.String(), r.sub.String(), r.username
	p.StreamInfo = s.cachedInfo(r, prev)
	p.UpdatedAt, p.ID = now.UnixMilli(), id
	err = s.db.Tx(ctx, func(q *store.Queries) error {
		if err := q.UpdateCamera(ctx, p); err != nil {
			return err
		}
		if r.passwordSet {
			return s.setPassword(ctx, q, id, r.password, now)
		}
		return nil
	})
	if err != nil {
		return store.Camera{}, err
	}
	s.changed()
	return s.Get(ctx, id)
}

// SetMotionMasks 整体替换屏蔽区域（docs/03 §7.2）。
func (s *Service) SetMotionMasks(ctx context.Context, id int64, masks []motion.Polygon) (store.Camera, error) {
	if err := motion.ValidateMasks(masks); err != nil {
		return store.Camera{}, fieldError("masks", err.Error())
	}
	if masks == nil {
		masks = []motion.Polygon{}
	}
	raw, err := json.Marshal(masks)
	if err != nil {
		return store.Camera{}, err
	}
	n, err := s.q.SetCameraMotionMasks(ctx, store.SetCameraMotionMasksParams{MotionMasks: string(raw), UpdatedAt: s.now().UnixMilli(), ID: id})
	if err != nil {
		return store.Camera{}, err
	}
	if n == 0 {
		return store.Camera{}, ErrNotFound
	}
	s.changed()
	return s.Get(ctx, id)
}

// Delete 软删除摄像头。purgeRecordings 为 true 时记下它的录像都要删，由 recording.Storage.PurgeDeleted 删除（docs/03 §6.5）；
// 否则录像保留，按删除时的保留天数和容量上限清理。
func (s *Service) Delete(ctx context.Context, id int64, purgeRecordings bool) error {
	now := s.now().UnixMilli()
	var purge int64
	if purgeRecordings {
		purge = 1
	}
	n, err := s.q.DeleteCamera(ctx, store.DeleteCameraParams{DeletedAt: sql.NullInt64{Int64: now, Valid: true}, PurgeRecordings: purge, UpdatedAt: now, ID: id})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	s.changed()
	return nil
}

// Reorder 按给定顺序排列摄像头。ids 必须恰好包含所有摄像头。
func (s *Service) Reorder(ctx context.Context, ids []int64) error {
	now := s.now().UnixMilli()
	return s.db.Tx(ctx, func(q *store.Queries) error {
		all, err := q.ListCameras(ctx)
		if err != nil {
			return err
		}
		if !samePermutation(ids, len(all), func(i int) int64 { return all[i].ID }) {
			return fieldError("ids", "ids must list every camera exactly once")
		}
		for i, id := range ids {
			if err := q.SetCameraSort(ctx, store.SetCameraSortParams{Sort: int64(i), UpdatedAt: now, ID: id}); err != nil {
				return err
			}
		}
		return nil
	})
}

func samePermutation(ids []int64, n int, at func(int) int64) bool {
	if len(ids) != n {
		return false
	}
	want := make(map[int64]bool, n)
	for i := range n {
		want[at(i)] = true
	}
	for _, id := range ids {
		if !want[id] {
			return false
		}
		delete(want, id)
	}
	return true
}

// ProbeInput 是连接测试的参数。CameraID 不为 0 时（修改已有摄像头），没有填写的账号密码取已保存的。
type ProbeInput struct {
	MainURL  string
	SubURL   string
	Username *string
	Password *string
	CameraID int64
}

type StreamProbe struct {
	Info StreamInfo
	Err  error
}

type ProbeResult struct {
	Main  StreamProbe
	Sub   *StreamProbe
	Hints []Hint
}

// Probe 同时测试主码流和子码流。地址不合规时返回错误；摄像头连不上等结果放在各码流的 Err 中。
func (s *Service) Probe(ctx context.Context, in ProbeInput) (ProbeResult, error) {
	var old *store.Camera
	if in.CameraID != 0 {
		c, err := s.Get(ctx, in.CameraID)
		if err != nil {
			return ProbeResult{}, err
		}
		old = &c
	}
	sub := in.SubURL
	r, err := s.resolve(Input{MainURL: &in.MainURL, SubURL: &sub, Username: in.Username, Password: in.Password}, old)
	if err != nil {
		return ProbeResult{}, err
	}
	if old != nil && !r.passwordSet {
		if r.password, err = s.reusePassword(*old, r); err != nil {
			return ProbeResult{}, err
		}
	}

	var res ProbeResult
	var wg sync.WaitGroup
	run := func(u StreamURL, out *StreamProbe) {
		defer wg.Done()
		full := u.WithCredentials(r.username, r.password)
		out.Info, out.Err = s.probe(ctx, full)
		if out.Err == nil {
			s.remember(full, out.Info)
		}
	}
	wg.Add(1)
	go run(r.main, &res.Main)
	if !r.sub.IsZero() {
		res.Sub = &StreamProbe{}
		wg.Add(1)
		go run(r.sub, res.Sub)
	}
	wg.Wait()

	var mainInfo, subInfo *StreamInfo
	if res.Main.Err == nil {
		mainInfo = &res.Main.Info
	}
	if res.Sub != nil && res.Sub.Err == nil {
		subInfo = &res.Sub.Info
	}
	res.Hints = Hints(mainInfo, subInfo)
	return res, nil
}

// remember 缓存成功的测试结果，新建或修改摄像头时直接保存，不再连接一次。
// 键是带账号密码的完整地址的哈希：换了密码就需要重新测试。
func (s *Service) remember(fullURL string, info StreamInfo) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	now := s.now()
	for k, v := range s.cache {
		if now.Sub(v.at) > probeCacheTTL {
			delete(s.cache, k)
		}
	}
	s.cache[sha256.Sum256([]byte(fullURL))] = cachedProbe{info: info, at: now}
}

func (s *Service) lookup(fullURL string) *StreamInfo {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	c, ok := s.cache[sha256.Sum256([]byte(fullURL))]
	if !ok || s.now().Sub(c.at) > probeCacheTTL {
		return nil
	}
	return &c.info
}

func (s *Service) cachedInfo(r resolved, prev StoredInfo) string {
	info := prev
	if m := s.lookup(r.main.WithCredentials(r.username, r.password)); m != nil {
		info = StoredInfo{Main: m, ProbedAt: s.now().UnixMilli()}
		if !r.sub.IsZero() {
			info.Sub = s.lookup(r.sub.WithCredentials(r.username, r.password))
		}
	}
	b, _ := json.Marshal(info)
	return string(b)
}

func (s *Service) ListRooms(ctx context.Context) ([]store.Room, error) {
	return s.q.ListRooms(ctx)
}

func (s *Service) CreateRoom(ctx context.Context, name string) (store.Room, error) {
	name, err := cleanName("name", name, maxRoomNameLen)
	if err != nil {
		return store.Room{}, err
	}
	now := s.now().UnixMilli()
	var id int64
	err = s.db.Tx(ctx, func(q *store.Queries) error {
		sort, err := q.MaxRoomSort(ctx)
		if err != nil {
			return err
		}
		id, err = q.CreateRoom(ctx, store.CreateRoomParams{Name: name, Sort: sort + 1, CreatedAt: now, UpdatedAt: now})
		return err
	})
	if isUniqueViolation(err) {
		return store.Room{}, ErrRoomTaken
	}
	if err != nil {
		return store.Room{}, err
	}
	return s.q.GetRoom(ctx, id)
}

func (s *Service) RenameRoom(ctx context.Context, id int64, name string) (store.Room, error) {
	name, err := cleanName("name", name, maxRoomNameLen)
	if err != nil {
		return store.Room{}, err
	}
	n, err := s.q.RenameRoom(ctx, store.RenameRoomParams{Name: name, UpdatedAt: s.now().UnixMilli(), ID: id})
	if isUniqueViolation(err) {
		return store.Room{}, ErrRoomTaken
	}
	if err != nil {
		return store.Room{}, err
	}
	if n == 0 {
		return store.Room{}, ErrRoomNotFound
	}
	return s.q.GetRoom(ctx, id)
}

// DeleteRoom 删除房间，房间里的摄像头变为不属于任何房间。
func (s *Service) DeleteRoom(ctx context.Context, id int64) error {
	n, err := s.q.DeleteRoom(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrRoomNotFound
	}
	return nil
}

func (s *Service) ReorderRooms(ctx context.Context, ids []int64) error {
	now := s.now().UnixMilli()
	return s.db.Tx(ctx, func(q *store.Queries) error {
		all, err := q.ListRooms(ctx)
		if err != nil {
			return err
		}
		if !samePermutation(ids, len(all), func(i int) int64 { return all[i].ID }) {
			return fieldError("ids", "ids must list every room exactly once")
		}
		for i, id := range ids {
			if err := q.SetRoomSort(ctx, store.SetRoomSortParams{Sort: int64(i), UpdatedAt: now, ID: id}); err != nil {
				return err
			}
		}
		return nil
	})
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func asAPI(err error) *apierr.Error {
	var e *apierr.Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}
