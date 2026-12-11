// Command easyeye 是易家看（EasyEye）的服务端（docs/03 §1.4）。
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // 时区校验不依赖镜像里的 tzdata

	"golang.org/x/term"

	"easyeye/internal/auth"
	"easyeye/internal/camera"
	"easyeye/internal/config"
	"easyeye/internal/db"
	"easyeye/internal/httpapi"
	"easyeye/internal/identity"
	"easyeye/internal/logging"
	"easyeye/internal/mtx"
	"easyeye/internal/secrets"
	"easyeye/internal/version"
)

const usage = `usage: easyeye <command>

commands:
  serve                     启动服务（默认）
  healthcheck               供 Docker HEALTHCHECK 调用
  setup-code                显示初始化码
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

	server := httpapi.NewServer(httpapi.Deps{
		DB: database, Auth: authSvc, Cameras: cameras, Identity: ident, Log: log,
		RecordingsDir: cfg.RecordingsDir, DefaultTimezone: os.Getenv("TZ"),
	})
	srv := &http.Server{
		Addr:              cfg.HTTPAddr(),
		Handler:           httpapi.NewRouter(server, cfg.TrustedProxies),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// 不设 WriteTimeout：LL-HLS 和回放分片是长时间的流式响应
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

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

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// printSetupBanner 把初始化码直接打印到标准输出。日志会隐藏名为 setup_code 的字段，所以不经过日志。
func printSetupBanner(w io.Writer, code string, port int) {
	line := strings.Repeat("=", 64)
	fmt.Fprintf(w, "%s\n易家看尚未初始化。在浏览器中打开 http://<NAS 的地址>:%d ，输入初始化码：\n\n    %s-%s\n\n"+
		"找不到这段日志时，执行 docker exec easyeye easyeye setup-code 查看。\n%s\n", line, port, code[:4], code[4:], line)
}

// healthcheck 供 Docker HEALTHCHECK 调用，由服务进程的 /healthz 检查数据库是否可写（M1-S4 起还检查 MediaMTX）。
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
