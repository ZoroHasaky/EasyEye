package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"

	"easyeye/internal/media"
	"easyeye/internal/mtx"
	"easyeye/internal/onvif"
)

const (
	snapshotTTL     = 60 * time.Second
	snapshotTimeout = 10 * time.Second
	maxSnapshotJobs = 2
)

// ErrStreamUnavailable 表示摄像头已停用、离线，或者没有请求的码流。
var ErrStreamUnavailable = errors.New("stream unavailable")

// Proxy 返回转发 WHEP 和 LL-HLS 的代理（docs/03 §8）。调用方负责先校验 live 权限。
func (e *Engine) Proxy() *media.Proxy { return e.proxy }

// StreamPath 返回摄像头码流在 MediaMTX 中的路径。stream 为 main 或 sub；摄像头已停用或没有子码流时返回 false。
func (e *Engine) StreamPath(id int64, stream string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.specs[id]
	if !ok {
		return "", false
	}
	switch stream {
	case "main":
		return MainPath(id), true
	case "sub":
		return SubPath(id), s.subSource != ""
	}
	return "", false
}

type snapshot struct {
	jpeg []byte
	at   time.Time
}

type snapshots struct {
	mu       sync.Mutex
	cache    map[int64]snapshot
	inflight map[int64]chan struct{}
	sem      chan struct{}
	// onvif 记录各摄像头 ONVIF 截图地址的查询结果。键包含连接信息，改了地址或密码后重新查询
	onvif map[onvifConf]onvifSnapshot
}

// onvifSnapshot 是 GetSnapshotUri 的结果。uri 为空表示摄像头不支持（例如 TP-Link，M2-S1 实测），之后直接用 ffmpeg
type onvifSnapshot struct {
	uri string
	at  time.Time
}

// onvifRetry 是 ONVIF 截图失败后再次尝试的间隔
const onvifRetry = 10 * time.Minute

// Snapshot 返回摄像头的 JPEG 截图，用于摄像头列表的缩略图（docs/03 §8.3）。
// 通过 ONVIF 添加的摄像头先用 GetSnapshotUri 从摄像头取 JPEG，服务端不需要解码；不支持或失败时，
// 从 MediaMTX 读取子码流（没有子码流时读主码流）解码一帧。结果缓存 60 秒；缓存过期时先返回旧图，后台刷新。
// fresh 为 true 时不用缓存（屏蔽区域编辑器的底图）。同时最多 2 个截图任务。
func (e *Engine) Snapshot(ctx context.Context, id int64, fresh bool) ([]byte, error) {
	sn := &e.snap
	sn.mu.Lock()
	c, cached := sn.cache[id]
	sn.mu.Unlock()
	if cached && !fresh {
		if time.Since(c.at) >= snapshotTTL {
			go func() { _, _ = e.takeSnapshot(context.WithoutCancel(ctx), id) }()
		}
		return c.jpeg, nil
	}
	return e.takeSnapshot(ctx, id)
}

// takeSnapshot 截一张图。同一摄像头同时只截一张：后来的请求等前一张完成后直接用它的结果。
func (e *Engine) takeSnapshot(ctx context.Context, id int64) ([]byte, error) {
	sn := &e.snap
	sn.mu.Lock()
	if wait, ok := sn.inflight[id]; ok {
		sn.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		sn.mu.Lock()
		c, ok := sn.cache[id]
		sn.mu.Unlock()
		if !ok {
			return nil, ErrStreamUnavailable
		}
		return c.jpeg, nil
	}
	done := make(chan struct{})
	sn.inflight[id] = done
	sn.mu.Unlock()
	defer func() {
		sn.mu.Lock()
		delete(sn.inflight, id)
		sn.mu.Unlock()
		close(done)
	}()

	path, ok := e.StreamPath(id, "sub")
	if !ok {
		if path, ok = e.StreamPath(id, "main"); !ok {
			return nil, ErrStreamUnavailable
		}
	}
	select {
	case sn.sem <- struct{}{}:
		defer func() { <-sn.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	jpeg := e.onvifSnapshot(ctx, id)
	if jpeg == nil {
		var err error
		if jpeg, err = e.grabFrame(ctx, path); err != nil {
			return nil, err
		}
	}
	sn.mu.Lock()
	sn.cache[id] = snapshot{jpeg: jpeg, at: time.Now()}
	sn.mu.Unlock()
	return jpeg, nil
}

// grabFrame 用 ffmpeg 从 MediaMTX 读取一帧并编码为 JPEG。凭据只能读这一个路径，用完立即吊销。
func (e *Engine) grabFrame(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	c := e.auth.Issue(mtx.Grant{Action: mtx.ActionRead, Path: path})
	defer e.auth.Revoke(c)
	u := url.URL{Scheme: "rtsp", User: c.Userinfo(), Host: fmt.Sprintf("127.0.0.1:%d", e.o.Ports.RTSP), Path: "/" + path}
	// #nosec G204 -- 固定的 ffmpeg，参数数组，不经过 shell；地址是 MediaMTX 的回环地址
	cmd := exec.CommandContext(ctx, e.o.FFmpeg,
		"-hide_banner", "-loglevel", "error", "-nostats",
		"-rtsp_transport", "tcp", "-i", u.String(),
		"-an", "-frames:v", "1", "-vf", "scale='min(1280,iw)':-2", "-q:v", "5",
		"-f", "image2", "-c:v", "mjpeg", "pipe:1")
	cmd.Dir = e.o.RunDir
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		// 路径不在线时 MediaMTX 返回 404
		if strings.Contains(msg, "404") {
			return nil, ErrStreamUnavailable
		}
		return nil, fmt.Errorf("snapshot %s: %w: %s", path, err, msg)
	}
	if out.Len() == 0 {
		return nil, ErrStreamUnavailable
	}
	return out.Bytes(), nil
}

// onvifSnapshot 用 ONVIF 从摄像头取截图，不支持或失败时返回 nil。摄像头离线时也返回 nil，由 ffmpeg 给出离线错误。
func (e *Engine) onvifSnapshot(ctx context.Context, id int64) []byte {
	e.mu.Lock()
	s, ok := e.specs[id]
	online := e.status[id].Online
	e.mu.Unlock()
	if !ok || s.onvif.port == 0 || !online {
		return nil
	}
	sn := &e.snap
	sn.mu.Lock()
	known, queried := sn.onvif[s.onvif]
	sn.mu.Unlock()
	if queried && known.uri == "" && time.Since(known.at) < onvifRetry {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	c := onvif.NewClient(s.onvif.host, s.onvif.port, s.onvif.username, s.onvif.password, nil)
	uri := known.uri
	if uri == "" {
		_ = c.SyncClock(ctx)
		profiles, err := c.Profiles(ctx)
		var token string
		if err == nil {
			// 截图用子码流的 Profile 就够了，分辨率低、传输快
			if main, sub := onvif.ChooseStreams(profiles); sub != nil {
				token = sub.Token
			} else if main != nil {
				token = main.Token
			}
		}
		if token != "" {
			uri, err = c.SnapshotURI(ctx, token)
		}
		sn.mu.Lock()
		sn.onvif[s.onvif] = onvifSnapshot{uri: uri, at: time.Now()}
		sn.mu.Unlock()
		if uri == "" {
			e.o.Log.Debug("onvif snapshot not available, using ffmpeg", "camera", id, "err", err)
			return nil
		}
	} else {
		_ = c.SyncClock(ctx)
	}
	jpeg, err := c.FetchSnapshot(ctx, uri)
	if err != nil {
		e.o.Log.Debug("onvif snapshot failed, using ffmpeg", "camera", id, "err", err)
		sn.mu.Lock()
		sn.onvif[s.onvif] = onvifSnapshot{at: time.Now()}
		sn.mu.Unlock()
		return nil
	}
	return jpeg
}
