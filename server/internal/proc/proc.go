// Package proc 监管子进程：异常退出后按退避重启，输出逐行写入日志（docs/03 §1.2）。
package proc

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"time"
)

// Spec 描述一个受监管的子进程。
type Spec struct {
	Name string
	Path string
	// Args 在每次启动前调用，返回本次的参数，以及进程退出后的清理函数（例如吊销临时凭据）。
	Args func() (args []string, cleanup func())
	Env  []string
	// Dir 是工作目录，为空时继承当前目录
	Dir        string
	MaxBackoff time.Duration // 默认 30 秒
	Log        *slog.Logger
	// Stdout 接收标准输出（例如移动侦测的原始帧），为空时和标准错误一起逐行写入日志
	Stdout io.Writer
}

const stableAfter = 60 * time.Second

// Run 运行进程直到 ctx 取消。进程退出后等待 1 秒重启，之后每次翻倍，最长 MaxBackoff；
// 连续稳定运行 60 秒后等待时间重置为 1 秒。
func Run(ctx context.Context, s Spec) {
	if s.MaxBackoff == 0 {
		s.MaxBackoff = 30 * time.Second
	}
	if s.Log == nil {
		s.Log = slog.Default()
	}
	backoff := time.Second
	for {
		started := time.Now()
		err := runOnce(ctx, s)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) >= stableAfter {
			backoff = time.Second
		}
		s.Log.Warn("process exited", "proc", s.Name, "err", err, "restart_in", backoff.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, s.MaxBackoff)
	}
}

func runOnce(ctx context.Context, s Spec) error {
	args, cleanup := s.Args()
	if cleanup != nil {
		defer cleanup()
	}
	cmd := exec.CommandContext(ctx, s.Path, args...) // #nosec G204 -- 固定的 MediaMTX、ffmpeg 可执行文件，参数数组，不经过 shell
	cmd.Env = append(os.Environ(), s.Env...)
	cmd.Dir = s.Dir
	setParentDeathSignal(cmd)
	cmd.Cancel = func() error { return interrupt(cmd.Process) }
	cmd.WaitDelay = 5 * time.Second
	out := newLineLogger(s.Log, s.Name)
	cmd.Stdout = out
	if s.Stdout != nil {
		cmd.Stdout = s.Stdout
	}
	cmd.Stderr = out
	s.Log.Debug("process starting", "proc", s.Name)
	if err := cmd.Start(); err != nil {
		return err
	}
	bindToParent(cmd)
	err := cmd.Wait()
	out.flush()
	return err
}

// interrupt 让进程正常退出（MediaMTX 收到中断后会写完当前录像片段）。Windows 不支持发送中断，只能直接结束。
func interrupt(p *os.Process) error {
	if runtime.GOOS == "windows" {
		return p.Kill()
	}
	return p.Signal(os.Interrupt)
}

// NewLineWriter 返回一个按行写入日志的 io.Writer，用于不经过 Run 启动的子进程的标准错误输出。
func NewLineWriter(log *slog.Logger, name string) io.Writer { return newLineLogger(log, name) }

// lineLogger 把输出按行写入日志，同一行内容 1 分钟内只记录一次，避免刷屏。
type lineLogger struct {
	log  *slog.Logger
	name string

	mu   sync.Mutex
	buf  []byte
	seen map[string]time.Time
}

func newLineLogger(log *slog.Logger, name string) *lineLogger {
	return &lineLogger{log: log, name: name, seen: map[string]time.Time{}}
}

func (l *lineLogger) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf = append(l.buf, p...)
	for {
		i := bytes.IndexByte(l.buf, '\n')
		if i < 0 {
			break
		}
		l.emit(string(bytes.TrimRight(l.buf[:i], "\r")))
		l.buf = l.buf[i+1:]
	}
	if len(l.buf) > 64<<10 { // 不含换行的超长输出
		l.emit(string(l.buf))
		l.buf = l.buf[:0]
	}
	return len(p), nil
}

func (l *lineLogger) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buf) > 0 {
		l.emit(string(l.buf))
		l.buf = nil
	}
}

func (l *lineLogger) emit(line string) {
	if line == "" {
		return
	}
	now := time.Now()
	if t, ok := l.seen[line]; ok && now.Sub(t) < time.Minute {
		return
	}
	if len(l.seen) > 1000 {
		clear(l.seen)
	}
	l.seen[line] = now
	l.log.Info(line, "proc", l.name)
}
