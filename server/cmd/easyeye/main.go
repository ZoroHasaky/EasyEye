// Command easyeye 是易家看（EasyEye）的服务端（docs/03 §1.4）。
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // 时区校验不依赖镜像里的 tzdata

	"golang.org/x/term"

	"easyeye/internal/auth"
	"easyeye/internal/camera"
	"easyeye/internal/config"
	"easyeye/internal/db"
	"easyeye/internal/engine"
	"easyeye/internal/httpapi"
	"easyeye/internal/identity"
	"easyeye/internal/logging"
	"easyeye/internal/mdns"
	"easyeye/internal/motion"
	"easyeye/internal/mtx"
	"easyeye/internal/recording"
	"easyeye/internal/secrets"
	"easyeye/internal/sysinfo"
	"easyeye/internal/version"
)

const usage = `usage: easyeye <command>

commands:
  serve                     启动服务（默认）
  healthcheck               供 Docker HEALTHCHECK 调用
  setup-code                显示初始化码
  hook <事件>               供 MediaMTX 钩子调用
  reset-password <用户名>   重置密码，并注销该用户的全部会话
  version                   显示版本号`

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "healthcheck":
		err = healthcheck()
	case "hook":
		err = hook(os.Args[2:])
	case "setup-code":
		err = setupCode()
	case "reset-password":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: easyeye reset-password <用户名>")
			os.Exit(2)
		}
		err = resetPassword(os.Args[2])
	case "version":
		fmt.Println(version.Version)
	case "-h", "--help", "help":
		fmt.Println(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n%s\n", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "easyeye:", err)
		os.Exit(1)
	}
}

func serve() error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	log := logging.New(os.Stdout, cfg.LogLevel)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 目录不可写是 NAS 上最常见的部署问题（目录属主与 PUID/PGID 不一致）：启动时就说清楚，
	// 否则数据库报错难懂，录像则是静默失败
	for _, d := range []struct{ name, path, env string }{
		{"data", cfg.DataDir, "DATA_DIR"}, {"recordings", cfg.RecordingsDir, "RECORDINGS_DIR"},
	} {
		if err := checkWritable(d.path); err != nil {
			return fmt.Errorf("%s directory %s is not writable by uid %d gid %d (%w): make the host directory set as %s "+
				"in .env owned by PUID:PGID, e.g. chown -R %d:%d <dir>", d.name, d.path, os.Getuid(), os.Getgid(), err, d.env,
				os.Getuid(), os.Getgid())
		}
	}

	database, err := db.Open(ctx, cfg.DBPath(), log)
	if err != nil {
		return err
	}
	defer database.Close()

	sec, err := secrets.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	masterKey, err := sec.MasterKey()
	if err != nil {
		return fmt.Errorf("master key: %w", err)
	}
	box, err := secrets.NewBox(masterKey)
	if err != nil {
		return err
	}
	key, err := sec.IdentityKey()
	if err != nil {
		return fmt.Errorf("server identity key: %w", err)
	}
	ident, err := identity.Load(ctx, database, key)
	if err != nil {
		return err
	}

	authSvc := auth.NewService(database, sec, log)
	code, err := authSvc.Init(ctx)
	if err != nil {
		return err
	}
	if code != "" {
		printSetupBanner(os.Stdout, code, cfg.HTTPPort)
		log.Info("setup required; the setup code is printed above and saved", "file", sec.Path("setup-code"))
	}
	go authSvc.RunCleanup(ctx)

	ports := mtx.PortsFromBase(cfg.MTXPortBase, cfg.WebRTCPort)
	cameras := camera.NewService(database, box, camera.Validator{InternalPorts: ports.LoopbackOnly()})

	// 录像索引：MediaMTX 启动前先对账一次，补上服务停止期间的变化（docs/03 §4.3）
	indexer := recording.NewIndexer(database, cfg.RecordingsDir, log)
	if err := indexer.Reconcile(ctx); err != nil {
		log.Warn("recording reconcile", "err", err)
	}
	go indexer.Run(ctx)
	// 存储管理：先读取暂停状态，生成 MediaMTX 配置时用到（docs/03 §6）
	storage := recording.NewStorage(database, cfg.RecordingsDir, sysinfo.DiskSpace, log)
	if err := storage.Load(ctx); err != nil {
		return err
	}

	// 移动片段：上次意外退出时没有结束的片段先结束掉（docs/03 §7.3）
	motions := motion.NewRecorder(database, log)
	if err := motions.CloseOpen(ctx); err != nil {
		log.Warn("motion: close unfinished events", "err", err)
	}

	eng, err := engine.New(engine.Options{
		MediaMTX: cfg.MediaMTX, FFmpeg: cfg.FFmpeg, Ports: ports, RunDir: runDir(cfg.RunDir, log),
		RecordingsDir: cfg.RecordingsDir, Cameras: cameras, Segments: indexer, Motion: motions, RecordingPaused: storage.Paused, ICEInterfaces: iceInterfaces(),
		AdditionalHosts: append(externalHosts(ctx, database), cfg.WebRTCHosts...), Debug: cfg.LogLevel <= slog.LevelDebug, Log: log,
	})
	if err != nil {
		return err
	}
	// MediaMTX 在 ctx 结束后才停止；无论启动是否成功，都等它和中继退出
	defer eng.Wait()
	if err := eng.Start(ctx); err != nil {
		stop()
		return err
	}
	cameras.OnChange = eng.Trigger
	storage.OnPausedChange = func(bool) { eng.Trigger() }
	go storage.Run(ctx)

	server := httpapi.NewServer(httpapi.Deps{
		DB: database, Auth: authSvc, Cameras: cameras, Engine: eng, Identity: ident, Log: log,
		RecordingsDir: cfg.RecordingsDir, LiveRecordings: indexer, Storage: storage, DefaultTimezone: os.Getenv("TZ"), APKPath: cfg.APKPath,
	})
	motions.OnChange(server.NotifyMotion)
	srv := &http.Server{
		Addr:              cfg.HTTPAddr(),
		Handler:           httpapi.NewRouter(server, cfg.TrustedProxies),
		ReadHeaderTimeout: 10 * time.Second,
		// 读取请求体的上限时间，防止慢速发送占住连接。请求体最大 1 MiB（WHEP 的 SDP 64 KiB）；
		// WebSocket 升级后连接由 gorilla/websocket 接管，不受影响
		ReadTimeout: 30 * time.Second,
		IdleTimeout: 2 * time.Minute,
		// 不设 WriteTimeout：LL-HLS 和回放分片是长时间的流式响应
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	go advertise(ctx, cfg.HTTPPort, ident, database, log)

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr, "version", version.Version, "fingerprint", ident.DisplayFingerprint())
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	// 先停止接受请求，再停中继和 MediaMTX（由 ctx 触发，defer eng.Wait 等它们退出，docs/03 §1.3）
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// checkWritable 在目录中创建再删除一个临时文件。目录不存在时创建它。
func checkWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".easyeye-write-check-")
	if err != nil {
		return err
	}
	f.Close()
	return os.Remove(f.Name())
}

// runDir 返回存放 mediamtx.yml 的目录。compose 中 /run/easyeye 是 tmpfs；直接 docker run 时没有挂载，
// 改用 /tmp 下的目录。
func runDir(dir string, log *slog.Logger) string {
	if err := os.MkdirAll(dir, 0o700); err == nil {
		if f, err := os.CreateTemp(dir, ".probe"); err == nil {
			f.Close()
			os.Remove(f.Name())
			return dir
		}
	}
	fallback := filepath.Join(os.TempDir(), "easyeye-run")
	log.Warn("run dir is not writable, using fallback", "dir", dir, "fallback", fallback)
	return fallback
}

// iceInterfaces 默认只用默认路由所在的网卡做 WebRTC 候选地址（docs/03 §2.3）。找不到时用全部网卡。
// advertise 在局域网广播服务，供 App 发现服务器（docs/03 §9.4）。只从默认路由的网卡广播；bridge 网络下组播到不了局域网，
// 广播失败只记日志。
func advertise(ctx context.Context, httpPort int, ident *identity.Identity, d *db.DB, log *slog.Logger) {
	var iface *net.Interface
	if name := engine.DefaultRouteInterface(); name != "" {
		iface, _ = net.InterfaceByName(name)
	}
	name := func() string {
		n := auth.DefaultServerName
		_ = d.GetSetting(context.Background(), auth.SettingServerName, &n)
		return n
	}
	m := &mdns.Server{
		ID: ident.ID, Port: httpPort, Iface: iface, Log: log, Name: name,
		TXT: func() []string {
			return []string{"id=" + ident.ID, "name=" + name(), "api=" + strconv.Itoa(httpapi.APIVersion)}
		},
	}
	if err := m.Run(ctx); err != nil && ctx.Err() == nil {
		log.Warn("mdns: not advertising", "err", err)
	}
}

func iceInterfaces() []string {
	if iface := engine.DefaultRouteInterface(); iface != "" {
		return []string{iface}
	}
	return nil
}

// externalHosts 读取外网访问设置中的地址，去掉端口后作为 WebRTC 的附加候选地址（docs/02 §3.1）。
func externalHosts(ctx context.Context, d *db.DB) []string {
	var hosts []string
	if err := d.GetSetting(ctx, "network.external_hosts", &hosts); err != nil {
		return nil
	}
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		if host, _, err := net.SplitHostPort(h); err == nil {
			h = host
		}
		if h = strings.Trim(h, "[]"); h != "" {
			out = append(out, h)
		}
	}
	return out
}

// hook 由 MediaMTX 调用（runOnAvailable 等），把事件转给服务进程的内部接口。地址和令牌来自 MediaMTX 继承给
// 钩子进程的环境变量，不出现在命令行中（docs/03 §1.4）。
func hook(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: easyeye hook <event>")
	}
	body, _ := json.Marshal(map[string]string{
		"event":           args[0],
		"path":            os.Getenv("MTX_PATH"),
		"segmentPath":     os.Getenv("MTX_SEGMENT_PATH"),
		"segmentDuration": os.Getenv("MTX_SEGMENT_DURATION"),
		"sourceType":      os.Getenv("MTX_SOURCE_TYPE"),
	})
	// #nosec G704 -- 地址是服务进程自己写给 MediaMTX 的内部接口（127.0.0.1），不来自用户输入
	req, err := http.NewRequest(http.MethodPost, os.Getenv("EASYEYE_HOOK_URL"), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hook-Token", os.Getenv("EASYEYE_HOOK_TOKEN"))
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req) // #nosec G704 -- 同上
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("hook rejected: HTTP %d", resp.StatusCode)
	}
	return nil
}

// printSetupBanner 把初始化码直接打印到标准输出。日志会隐藏名为 setup_code 的字段，所以不经过日志。
func printSetupBanner(w io.Writer, code string, port int) {
	line := strings.Repeat("=", 64)
	fmt.Fprintf(w, "%s\n易家看尚未初始化。在浏览器中打开 http://<NAS 的地址>:%d ，输入初始化码：\n\n    %s-%s\n\n"+
		"找不到这段日志时，执行 docker exec easyeye easyeye setup-code 查看。\n%s\n", line, port, code[:4], code[4:], line)
}

// healthcheck 供 Docker HEALTHCHECK 调用，由服务进程的 /healthz 检查数据库是否可写、MediaMTX 控制 API 是否可用。
func healthcheck() error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", cfg.HTTPPort))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: HTTP %d", resp.StatusCode)
	}
	return nil
}

func setupCode() error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	sec, err := secrets.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	code, err := sec.SetupCode()
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("no setup code: the server is already set up, or has not started yet")
	}
	if err != nil {
		return err
	}
	fmt.Printf("%s-%s\n", code[:4], code[4:])
	return nil
}

// resetPassword 供管理员忘记密码时使用：docker exec -it easyeye easyeye reset-password <用户名>（docs/04 §4.1）。
// 在终端中运行时提示输入两次新密码；否则从标准输入读一行。
func resetPassword(username string) error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	log := logging.New(os.Stderr, slog.LevelWarn)
	ctx := context.Background()
	// 目录不可写是 NAS 上最常见的部署问题（目录属主与 PUID/PGID 不一致）：启动时就说清楚，
	// 否则数据库报错难懂，录像则是静默失败
	for _, d := range []struct{ name, path, env string }{
		{"data", cfg.DataDir, "DATA_DIR"}, {"recordings", cfg.RecordingsDir, "RECORDINGS_DIR"},
	} {
		if err := checkWritable(d.path); err != nil {
			return fmt.Errorf("%s directory %s is not writable by uid %d gid %d (%w): make the host directory set as %s "+
				"in .env owned by PUID:PGID, e.g. chown -R %d:%d <dir>", d.name, d.path, os.Getuid(), os.Getgid(), err, d.env,
				os.Getuid(), os.Getgid())
		}
	}

	database, err := db.Open(ctx, cfg.DBPath(), log)
	if err != nil {
		return err
	}
	defer database.Close()

	password, err := readNewPassword()
	if err != nil {
		return err
	}
	svc := auth.NewService(database, nil, log)
	if err := svc.ResetPassword(ctx, username, password); err != nil {
		var weak *auth.WeakPasswordError
		if errors.As(err, &weak) {
			return fmt.Errorf("password rejected (%s): at least %d characters, not a common password, not the username",
				weak.Reason, auth.MinPasswordLen)
		}
		return err
	}
	fmt.Printf("password for %q has been reset; all of its sessions were signed out\n", username)
	return nil
}

func readNewPassword() (string, error) {
	fd := int(os.Stdin.Fd()) //nolint:gosec // 文件描述符不会溢出
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	fmt.Fprint(os.Stderr, "New password: ")
	p1, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	fmt.Fprint(os.Stderr, "Repeat new password: ")
	p2, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if string(p1) != string(p2) {
		return "", errors.New("passwords do not match")
	}
	return string(p1), nil
}
