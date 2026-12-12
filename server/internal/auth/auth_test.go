package auth

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"easyeye/internal/apierr"
	"easyeye/internal/db"
	"easyeye/internal/db/store"
	"easyeye/internal/secrets"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

const goodPassword = "kitchen-window-42"

// clock 是可以手动拨动的时钟
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

type fixture struct {
	svc    *Service
	db     *db.DB
	sec    *secrets.Store
	clock  *clock
	delays []time.Duration
	code   string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(context.Background(), filepath.Join(dir, "easyeye.db"), quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	sec, err := secrets.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{db: d, sec: sec, clock: &clock{t: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)}}
	f.svc = newService(d, sec, quiet, f.clock.Now)
	f.svc.sleep = func(_ context.Context, d time.Duration) { f.delays = append(f.delays, d) }
	f.code, err = f.svc.Init(context.Background())
	if err != nil || f.code == "" {
		t.Fatalf("init: code %q err %v", f.code, err)
	}
	return f
}

func (f *fixture) setup(t *testing.T) {
	t.Helper()
	err := f.svc.Setup(context.Background(), SetupRequest{
		Code: f.code, Username: " Admin ", Password: goodPassword, ServerName: "我的家", Timezone: "Asia/Shanghai",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func code(err error) string {
	var e *apierr.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

var ip = netip.MustParseAddr("192.168.1.20")

func TestCheckPassword(t *testing.T) {
	for pw, want := range map[string]string{
		"short":                   WeakTooShort,
		"password":                WeakCommon,
		"PassWord1":               WeakCommon, // 比对时不区分大小写
		"qwertyuiop":              WeakCommon,
		"admin123!":               "",
		"administrator":           WeakAsUsername,
		goodPassword:              "",
		"密码密码密码密码":                "", // 8 个字符，按字符计数而不是字节
		string(make([]byte, 129)): WeakTooLong,
	} {
		err := CheckPassword(pw, "administrator")
		var w *WeakPasswordError
		got := ""
		if errors.As(err, &w) {
			got = w.Reason
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", pw, got, want)
		}
	}
}

func TestHashAndVerify(t *testing.T) {
	h := NewHasher()
	ctx := context.Background()
	hash, err := h.Hash(ctx, goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := h.Verify(ctx, goodPassword, hash); err != nil || !ok {
		t.Fatalf("verify: %v %v", ok, err)
	}
	if ok, _ := h.Verify(ctx, goodPassword+"x", hash); ok {
		t.Fatal("wrong password verified")
	}
	if _, err := h.Verify(ctx, goodPassword, "$argon2id$v=19$m=999999999,t=2,p=1$AAAA$AAAA"); err == nil {
		t.Fatal("absurd parameters should be rejected")
	}
	if h2, _ := h.Hash(ctx, goodPassword); h2 == hash {
		t.Fatal("salt must be random")
	}
}

// 同时发出的大量尝试：结果出来之前，进行中的尝试也计入锁定上限（docs/04 §4.2）。
func TestLimiterConcurrentAttempts(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)}
	l := newLoginLimiter(c.Now)
	started := 0
	for range 50 {
		if l.begin("k") == 0 {
			started++
		}
	}
	if started != lockFailures {
		t.Fatalf("%d attempts started concurrently, want %d", started, lockFailures)
	}
	for range started {
		l.fail("k")
	}
	if l.begin("k") != lockDuration {
		t.Fatal("should be locked after the in-flight attempts failed")
	}
	// 出错放弃的尝试不计入
	l2 := newLoginLimiter(c.Now)
	for range 20 {
		if l2.begin("k") != 0 {
			t.Fatal("cancelled attempts must not count")
		}
		l2.cancel("k")
	}
}

func TestLimiter(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)}
	l := newLoginLimiter(c.Now)
	var delays []time.Duration
	for i := 1; i <= 9; i++ {
		d, locked := l.fail("k")
		if locked {
			t.Fatalf("locked after %d failures", i)
		}
		delays = append(delays, d)
	}
	want := []time.Duration{0, 0, 0, 0, 0, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}
	for i := range want {
		if delays[i] != want[i] {
			t.Fatalf("delays %v, want %v", delays, want)
		}
	}
	if _, locked := l.fail("k"); !locked || l.locked("k") != lockDuration {
		t.Fatalf("10th failure should lock for %v", lockDuration)
	}
	if l.locked("other") != 0 {
		t.Fatal("other keys are not affected")
	}
	c.Add(lockDuration)
	if l.locked("k") != 0 {
		t.Fatal("lock should expire")
	}

	// 失败分散在 15 分钟窗口之外时不锁定
	l2 := newLoginLimiter(c.Now)
	for i := 0; i < 20; i++ {
		if _, locked := l2.fail("k"); locked {
			t.Fatalf("locked at %d although failures are spread out", i)
		}
		c.Add(2 * time.Minute)
	}
	l2.succeed("k")
	if d, _ := l2.fail("k"); d != 0 {
		t.Fatal("success should reset the streak")
	}
	c.Add(failureWindow)
	l2.prune()
	if len(l2.entries) != 0 {
		t.Fatal("prune should drop stale entries")
	}
}

func TestSetup(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if f.svc.Initialized() {
		t.Fatal("fresh server should not be initialized")
	}
	if got, _ := f.sec.SetupCode(); got != f.code {
		t.Fatalf("setup code file %q, want %q", got, f.code)
	}
	req := SetupRequest{Code: f.code, Username: "admin", Password: goodPassword, Timezone: "Asia/Shanghai"}

	for _, tc := range []struct {
		name string
		mod  func(*SetupRequest)
		code string
	}{
		{"bad username", func(r *SetupRequest) { r.Username = "a" }, "invalid_username"},
		{"weak password", func(r *SetupRequest) { r.Password = "iloveyou" }, "weak_password"},
		{"bad timezone", func(r *SetupRequest) { r.Timezone = "Mars/Olympus" }, "bad_request"},
		{"missing timezone", func(r *SetupRequest) { r.Timezone = "" }, "bad_request"},
	} {
		r := req
		tc.mod(&r)
		if err := f.svc.Setup(ctx, r); code(err) != tc.code {
			t.Errorf("%s: err %v, want %s", tc.name, err, tc.code)
		}
	}

	// 用户输入的初始化码可以是小写、带分隔符
	r := req
	r.Code = f.code[:4] + "-" + f.code[4:]
	if err := f.svc.Setup(ctx, SetupRequest{Code: "wrong", Username: "admin", Password: goodPassword, Timezone: "UTC"}); code(err) != "setup_code_invalid" {
		t.Fatalf("wrong code: %v", err)
	}
	r.DisplayName = "爸爸"
	if err := f.svc.Setup(ctx, r); err != nil {
		t.Fatal(err)
	}
	if !f.svc.Initialized() {
		t.Fatal("should be initialized")
	}
	if _, err := f.sec.SetupCode(); err == nil {
		t.Fatal("setup code file should be removed")
	}
	var name, tz string
	if err := f.db.GetSetting(ctx, SettingServerName, &name); err != nil || name != DefaultServerName {
		t.Fatalf("server name %q (err %v)", name, err)
	}
	if err := f.db.GetSetting(ctx, SettingTimezone, &tz); err != nil || tz != "Asia/Shanghai" {
		t.Fatalf("timezone %q (err %v)", tz, err)
	}
	if err := f.svc.Setup(ctx, req); !errors.Is(err, ErrAlreadySetup) {
		t.Fatalf("second setup: %v", err)
	}

	// 重启后仍是已初始化状态，不再生成初始化码
	svc2 := newService(f.db, f.sec, quiet, f.clock.Now)
	if c, err := svc2.Init(ctx); err != nil || c != "" || !svc2.Initialized() {
		t.Fatalf("restart: code %q err %v", c, err)
	}
}

func TestSetupCodeLocksAfterTenFailures(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	bad := SetupRequest{Code: "ZZZZZZZZ", Username: "admin", Password: goodPassword, Timezone: "UTC"}
	for i := 1; i < maxSetupFailures; i++ {
		err := f.svc.Setup(ctx, bad)
		var e *apierr.Error
		if !errors.As(err, &e) || e.Code != "setup_code_invalid" || e.Details["remainingAttempts"] != maxSetupFailures-i {
			t.Fatalf("attempt %d: %v %v", i, err, e)
		}
	}
	if err := f.svc.Setup(ctx, bad); !errors.Is(err, ErrSetupCodeLocked) {
		t.Fatalf("10th failure: %v", err)
	}
	good := bad
	good.Code = f.code
	if err := f.svc.Setup(ctx, good); !errors.Is(err, ErrSetupCodeLocked) || !f.svc.SetupLocked() {
		t.Fatalf("correct code after lock must still fail: %v", err)
	}
	// 重启生成新码后可以继续
	newCode, err := f.svc.Init(ctx)
	if err != nil || newCode == f.code {
		t.Fatalf("new code %q (err %v)", newCode, err)
	}
	good.Code = newCode
	if err := f.svc.Setup(ctx, good); err != nil {
		t.Fatal(err)
	}
}

func TestLoginWeb(t *testing.T) {
	f := newFixture(t)
	f.setup(t)
	ctx := context.Background()

	res, err := f.svc.Login(ctx, LoginRequest{Username: "ADMIN", Password: goodPassword, Client: ClientWeb, IP: ip})
	if err != nil {
		t.Fatal(err)
	}
	tok := res.Tokens
	if res.User.Username != "admin" || res.User.Role != "admin" || tok.RefreshToken != "" || tok.CSRFToken == "" {
		t.Fatalf("unexpected result %+v", res)
	}
	if got := tok.SessionExpires.Sub(f.clock.Now()); got != webSessionTTL {
		t.Fatalf("web session ttl %v", got)
	}

	p, err := f.svc.Authenticate(ctx, tok.AccessToken, true, ip)
	if err != nil || p.User.Username != "admin" || p.CSRFToken != tok.CSRFToken {
		t.Fatalf("authenticate: %+v %v", p, err)
	}
	// Web 会话令牌不能当 Bearer 用
	if _, err := f.svc.Authenticate(ctx, tok.AccessToken, false, ip); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("cookie token as bearer: %v", err)
	}

	// 滑动续期：6 天后访问一次，再过 6 天仍然有效
	f.clock.Add(6 * 24 * time.Hour)
	p, err = f.svc.Authenticate(ctx, tok.AccessToken, true, ip)
	if err != nil || p.Renewed == nil {
		t.Fatalf("renew: %+v %v", p, err)
	}
	f.clock.Add(6 * 24 * time.Hour)
	if _, err := f.svc.Authenticate(ctx, tok.AccessToken, true, ip); err != nil {
		t.Fatalf("after sliding renewal: %v", err)
	}
	// 7 天不访问就过期
	f.clock.Add(7*24*time.Hour + time.Second)
	if _, err := f.svc.Authenticate(ctx, tok.AccessToken, true, ip); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expired session: %v", err)
	}

	res, err = f.svc.Login(ctx, LoginRequest{Username: "admin", Password: goodPassword, Client: ClientWeb, Remember: true, IP: ip})
	if err != nil || res.Tokens.SessionExpires.Sub(f.clock.Now()) != webRememberTTL {
		t.Fatalf("remember me: %+v %v", res.Tokens, err)
	}
	p, _ = f.svc.Authenticate(ctx, res.Tokens.AccessToken, true, ip)
	if err := f.svc.Logout(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, res.Tokens.AccessToken, true, ip); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("after logout: %v", err)
	}
}

func TestLoginFailuresAreRateLimited(t *testing.T) {
	f := newFixture(t)
	f.setup(t)
	ctx := context.Background()
	wrong := LoginRequest{Username: "admin", Password: "not-the-password", Client: ClientWeb, IP: ip}
	for i := 1; i < lockFailures; i++ {
		if _, err := f.svc.Login(ctx, wrong); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if len(f.delays) != lockFailures-1-freeFailures {
		t.Fatalf("delays %v", f.delays)
	}
	_, err := f.svc.Login(ctx, wrong)
	if code(err) != apierr.CodeRateLimited {
		t.Fatalf("10th failure: %v", err)
	}
	// 锁定期间密码正确也不行，但换一个 IP 不受影响
	right := wrong
	right.Password = goodPassword
	if _, err := f.svc.Login(ctx, right); code(err) != apierr.CodeRateLimited {
		t.Fatalf("locked: %v", err)
	}
	right.IP = netip.MustParseAddr("192.168.1.21")
	if _, err := f.svc.Login(ctx, right); err != nil {
		t.Fatalf("other ip: %v", err)
	}
	// 不存在的用户返回同样的错误
	if _, err := f.svc.Login(ctx, LoginRequest{Username: "nobody", Password: goodPassword, Client: ClientWeb, IP: ip}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown user: %v", err)
	}
	var e *apierr.Error
	if errors.As(ErrInvalidCredentials, &e) && e.Status != http.StatusUnauthorized {
		t.Fatal("invalid_credentials should be 401")
	}
}

func TestAndroidRefresh(t *testing.T) {
	f := newFixture(t)
	f.setup(t)
	ctx := context.Background()
	res, err := f.svc.Login(ctx, LoginRequest{Username: "admin", Password: goodPassword, Client: ClientAndroid, DeviceName: "Pixel", IP: ip})
	if err != nil {
		t.Fatal(err)
	}
	t1 := res.Tokens
	if t1.RefreshToken == "" || t1.AccessExpires.Sub(f.clock.Now()) != androidAccessTTL || t1.CSRFToken != "" {
		t.Fatalf("tokens %+v", t1)
	}
	if _, err := f.svc.Authenticate(ctx, t1.AccessToken, false, ip); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, t1.AccessToken, true, ip); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("android token must not work as a cookie")
	}
	f.clock.Add(androidAccessTTL)
	if _, err := f.svc.Authenticate(ctx, t1.AccessToken, false, ip); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("access token should expire after 1 hour")
	}

	t2, err := f.svc.Refresh(ctx, t1.RefreshToken, ip)
	if err != nil || t2.AccessToken == t1.AccessToken || t2.RefreshToken == t1.RefreshToken {
		t.Fatalf("refresh: %+v %v", t2, err)
	}
	// 响应丢失，客户端 30 秒后用旧令牌重试：正常轮换
	f.clock.Add(30 * time.Second)
	t3, err := f.svc.Refresh(ctx, t1.RefreshToken, ip)
	if err != nil {
		t.Fatalf("retry within grace: %v", err)
	}
	if _, err := f.svc.Refresh(ctx, t2.RefreshToken, ip); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("token from the lost response is superseded")
	}
	if _, err := f.svc.Authenticate(ctx, t3.AccessToken, false, ip); err != nil {
		t.Fatal(err)
	}
	// 宽限期从最初的轮换算起，不随重试延长
	f.clock.Add(31 * time.Second)
	if _, err := f.svc.Refresh(ctx, t1.RefreshToken, ip); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("old token after grace must be rejected")
	}
	// 被盗用检测：整个会话被注销
	if _, err := f.svc.Authenticate(ctx, t3.AccessToken, false, ip); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("session should be revoked after refresh token reuse")
	}
	if _, err := f.svc.Refresh(ctx, t3.RefreshToken, ip); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("revoked session cannot refresh")
	}
}

func TestResetPasswordRevokesSessions(t *testing.T) {
	f := newFixture(t)
	f.setup(t)
	ctx := context.Background()
	res, err := f.svc.Login(ctx, LoginRequest{Username: "admin", Password: goodPassword, Client: ClientAndroid, IP: ip})
	if err != nil {
		t.Fatal(err)
	}
	var weak *WeakPasswordError
	if err := f.svc.ResetPassword(ctx, "admin", "12345678"); !errors.As(err, &weak) {
		t.Fatalf("weak password: %v", err)
	}
	if err := f.svc.ResetPassword(ctx, "nobody", "another-good-one-7"); err == nil {
		t.Fatal("unknown user")
	}
	if err := f.svc.ResetPassword(ctx, "Admin", "another-good-one-7"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, res.Tokens.AccessToken, false, ip); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("sessions should be revoked")
	}
	if _, err := f.svc.Login(ctx, LoginRequest{Username: "admin", Password: goodPassword, Client: ClientWeb, IP: ip}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("old password must not work")
	}
	if _, err := f.svc.Login(ctx, LoginRequest{Username: "admin", Password: "another-good-one-7", Client: ClientWeb, IP: ip}); err != nil {
		t.Fatal(err)
	}
}

func TestDisabledUserIsLoggedOut(t *testing.T) {
	f := newFixture(t)
	f.setup(t)
	ctx := context.Background()
	res, err := f.svc.Login(ctx, LoginRequest{Username: "admin", Password: goodPassword, Client: ClientWeb, IP: ip})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Queries().SetUserDisabled(ctx, store.SetUserDisabledParams{Disabled: 1, UpdatedAt: 1, ID: res.User.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, res.Tokens.AccessToken, true, ip); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("disabled user must be treated as logged out")
	}
}
