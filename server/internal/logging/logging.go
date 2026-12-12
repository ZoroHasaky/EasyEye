// Package logging 提供带凭据脱敏的日志（docs/04 §7）。
package logging

import (
	"context"
	"io"
	"log/slog"
	"regexp"
	"strings"
)

// URL 中的账号密码，例如 rtsp://admin:secret@192.168.1.64/stream。
var urlUserinfo = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*)://[^/\s@]+@`)

// 这些字段的值整体隐藏。
var secretKeys = map[string]bool{
	"password": true, "pass": true, "secret": true, "token": true,
	"access_token": true, "refresh_token": true, "authorization": true, "cookie": true,
	"setup_code": true, "invite_code": true,
}

// 文本中的令牌：查询参数（?token=…、&access_token=…）和 Authorization / Cookie 头。
// MediaMTX、ffmpeg 的输出整行作为日志消息，里面可能带这些内容（docs/04 §7）
var (
	tokenParam = regexp.MustCompile(`(?i)([?&](?:token|access_token|refresh_token|jwt|key)=)[^&\s"']+`)
	authHeader = regexp.MustCompile(`(?i)\b(authorization|cookie|set-cookie)(["']?\s*[:=]\s*["']?)(?:bearer\s+|basic\s+)?[^\s"',;]+`)
)

// Redact 把字符串中 URL 携带的账号密码、令牌参数和认证头替换为 ***。
func Redact(s string) string {
	s = urlUserinfo.ReplaceAllString(s, "$1://***@")
	s = tokenParam.ReplaceAllString(s, "${1}***")
	return authHeader.ReplaceAllString(s, "${1}${2}***")
}

// New 返回输出文本格式日志的 Logger，所有消息和字段都经过脱敏。
func New(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(redactHandler{slog.NewTextHandler(w, &slog.HandlerOptions{Level: level})})
}

type redactHandler struct{ inner slog.Handler }

func (h redactHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.inner.Enabled(ctx, l)
}

func (h redactHandler) Handle(ctx context.Context, r slog.Record) error {
	nr := slog.NewRecord(r.Time, r.Level, Redact(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		nr.AddAttrs(redactAttr(a))
		return true
	})
	return h.inner.Handle(ctx, nr)
}

func (h redactHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	out := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		out[i] = redactAttr(a)
	}
	return redactHandler{h.inner.WithAttrs(out)}
}

func (h redactHandler) WithGroup(name string) slog.Handler {
	return redactHandler{h.inner.WithGroup(name)}
}

func redactAttr(a slog.Attr) slog.Attr {
	if secretKeys[strings.ToLower(a.Key)] {
		return slog.String(a.Key, "***")
	}
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, Redact(v.String()))
	case slog.KindGroup:
		g := v.Group()
		out := make([]slog.Attr, len(g))
		for i, ga := range g {
			out[i] = redactAttr(ga)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(out...)}
	case slog.KindAny:
		if err, ok := v.Any().(error); ok {
			return slog.String(a.Key, Redact(err.Error()))
		}
	}
	return slog.Attr{Key: a.Key, Value: v}
}
