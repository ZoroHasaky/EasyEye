// Package media 把客户端的 WebRTC 信令（WHEP）和 LL-HLS 请求转发给 MediaMTX（docs/03 §8）。
// 调用方负责先校验用户的 live 权限；这里只负责转发、加内部凭据、改写会话地址。
package media

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"easyeye/internal/mtx"
)

// Proxy 转发 WHEP 和 LL-HLS 请求。
type Proxy struct {
	WebRTCBase string // 例如 http://127.0.0.1:18889
	HLSBase    string // 例如 http://127.0.0.1:18888
	Cred       mtx.Credential
	// SessionURL 生成返回给客户端的会话地址，例如 /api/v1/media/whep/{id}
	SessionURL func(id string) string
	// Error 写错误响应，err 是下面的 Err* 之一。为空时写纯文本。
	Error func(w http.ResponseWriter, r *http.Request, err error)

	client *http.Client
	mu     sync.Mutex
	sess   map[string]session
	hls    map[string]*httputil.ReverseProxy
}

type session struct {
	owner    string
	location string // MediaMTX 返回的会话地址
	path     string
}

var (
	ErrNotFound    = errors.New("whep session not found") // 会话不存在或不属于该用户
	ErrOffline     = errors.New("stream is offline")      // MediaMTX 中该路径没有流
	ErrBadRequest  = errors.New("bad media request")
	ErrTooLarge    = errors.New("sdp too large")
	ErrUnavailable = errors.New("media engine unavailable")
)

var safeSegment = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func (p *Proxy) fail(w http.ResponseWriter, r *http.Request, err error) {
	if p.Error != nil {
		p.Error(w, r, err)
		return
	}
	status := http.StatusBadGateway
	switch err {
	case ErrNotFound, ErrOffline:
		status = http.StatusNotFound
	case ErrBadRequest:
		status = http.StatusBadRequest
	case ErrTooLarge:
		status = http.StatusRequestEntityTooLarge
	}
	http.Error(w, err.Error(), status)
}

// upstreamErr 把 MediaMTX 的错误状态码转为 Err*。
func upstreamErr(code int) error {
	switch code {
	case http.StatusNotFound:
		return ErrOffline
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return ErrBadRequest
	}
	return ErrUnavailable
}

func (p *Proxy) init() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client == nil {
		p.client = &http.Client{Timeout: 15 * time.Second}
		p.sess = map[string]session{}
		p.hls = map[string]*httputil.ReverseProxy{}
	}
}

// WHEP 转发 SDP offer，返回 201 和改写后的 Location。owner 是发起请求的用户，之后只有该用户能操作这个会话。
func (p *Proxy) WHEP(w http.ResponseWriter, r *http.Request, owner, mtxPath string) {
	p.init()
	if !safeSegment.MatchString(mtxPath) {
		p.fail(w, r, ErrBadRequest)
		return
	}
	offer, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		p.fail(w, r, ErrTooLarge)
		return
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, p.WebRTCBase+"/"+mtxPath+"/whep", strings.NewReader(string(offer)))
	req.Header.Set("Content-Type", "application/sdp")
	req.SetBasicAuth(p.Cred.User, p.Cred.Pass)
	resp, err := p.client.Do(req) // #nosec G704 -- resolve 已确认目标是 MediaMTX 的回环地址
	if err != nil {
		p.fail(w, r, ErrUnavailable)
		return
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusCreated {
		// 404 表示摄像头离线（路径没有流）
		p.fail(w, r, upstreamErr(resp.StatusCode))
		return
	}
	id := randID()
	p.mu.Lock()
	p.sess[id] = session{owner: owner, location: resp.Header.Get("Location"), path: mtxPath}
	p.mu.Unlock()

	w.Header().Set("Content-Type", "application/sdp")
	w.Header().Set("Location", p.SessionURL(id))
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(answer)
}

// WHEPSession 处理会话的 PATCH（补充 ICE 候选）和 DELETE（关闭）。
func (p *Proxy) WHEPSession(w http.ResponseWriter, r *http.Request, owner, id string) {
	p.init()
	p.mu.Lock()
	s, ok := p.sess[id]
	if ok && s.owner != owner {
		ok = false
	}
	if ok && r.Method == http.MethodDelete {
		delete(p.sess, id)
	}
	p.mu.Unlock()
	if !ok {
		p.fail(w, r, ErrNotFound)
		return
	}
	target, err := p.resolve(s.location)
	if err != nil {
		p.fail(w, r, ErrUnavailable)
		return
	}
	req, _ := http.NewRequestWithContext(r.Context(), r.Method, target, http.MaxBytesReader(w, r.Body, 64<<10))
	if ct := r.Header.Get("Content-Type"); ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if v := r.Header.Get("If-Match"); v != "" {
		req.Header.Set("If-Match", v)
	}
	req.SetBasicAuth(p.Cred.User, p.Cred.Pass)
	resp, err := p.client.Do(req) // #nosec G704 -- resolve 已确认目标是 MediaMTX 的回环地址
	if err != nil {
		p.fail(w, r, ErrUnavailable)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		// 会话在 MediaMTX 中已经结束（例如摄像头断线）时也是 404
		if resp.StatusCode == http.StatusNotFound {
			p.fail(w, r, ErrNotFound)
		} else {
			p.fail(w, r, upstreamErr(resp.StatusCode))
		}
		return
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 64<<10))
}

// CloseOwner 关闭某个会话的全部预览（注销时调用）。返回关闭的数量。
func (p *Proxy) CloseOwner(owner string) int {
	return p.CloseWhere(func(o, _ string) bool { return o == owner })
}

// CloseWhere 关闭满足条件的预览（参数是会话的 owner 和 MediaMTX 路径），用于撤销权限后断开已建立的 WebRTC 预览。
func (p *Proxy) CloseWhere(match func(owner, path string) bool) int {
	p.init()
	p.mu.Lock()
	var targets []string
	for id, s := range p.sess {
		if match(s.owner, s.path) {
			targets = append(targets, s.location)
			delete(p.sess, id)
		}
	}
	p.mu.Unlock()
	for _, loc := range targets {
		if t, err := p.resolve(loc); err == nil {
			req, _ := http.NewRequest(http.MethodDelete, t, nil)
			req.SetBasicAuth(p.Cred.User, p.Cred.Pass)
			if resp, err := p.client.Do(req); err == nil { // #nosec G704 -- resolve 已确认目标是 MediaMTX 的回环地址
				resp.Body.Close()
			}
		}
	}
	return len(targets)
}

// HLS 转发 LL-HLS 的播放列表和分片。rest 是路径之后的部分，例如 index.m3u8。
func (p *Proxy) HLS(w http.ResponseWriter, r *http.Request, mtxPath, rest string) {
	p.init()
	if !safeSegment.MatchString(mtxPath) {
		p.fail(w, r, ErrBadRequest)
		return
	}
	for _, seg := range strings.Split(rest, "/") {
		if !safeSegment.MatchString(seg) || seg == "." || seg == ".." {
			p.fail(w, r, ErrBadRequest)
			return
		}
	}
	rp := p.hlsProxy()
	// MediaMTX 的重定向地址（例如 /cam_2_main/index.m3u8?cookieCheck=1）要改写回客户端看到的路径
	ctx := context.WithValue(r.Context(), hlsRouteKey{}, hlsRoute{
		mtxPrefix:    "/" + mtxPath + "/",
		clientPrefix: strings.TrimSuffix(r.URL.Path, rest),
	})
	out := r.Clone(ctx)
	out.URL.Path = "/" + mtxPath + "/" + rest
	out.URL.RawPath = ""
	rp.ServeHTTP(w, out)
}

type hlsRouteKey struct{}

type hlsRoute struct{ mtxPrefix, clientPrefix string }

// rewriteLocation 把 MediaMTX 返回的重定向改写为客户端路径，无法识别的地址直接丢弃，避免暴露内部端口。
func rewriteLocation(resp *http.Response) {
	loc := resp.Header.Get("Location")
	if loc == "" {
		return
	}
	resp.Header.Del("Location")
	route, ok := resp.Request.Context().Value(hlsRouteKey{}).(hlsRoute)
	u, err := url.Parse(loc)
	if !ok || err != nil || !strings.HasPrefix(u.Path, route.mtxPrefix) {
		return
	}
	target := route.clientPrefix + strings.TrimPrefix(u.Path, route.mtxPrefix)
	if u.RawQuery != "" {
		target += "?" + u.RawQuery
	}
	resp.Header.Set("Location", target)
}

func (p *Proxy) hlsProxy() *httputil.ReverseProxy {
	p.mu.Lock()
	defer p.mu.Unlock()
	if rp, ok := p.hls[""]; ok {
		return rp
	}
	target, _ := url.Parse(p.HLSBase)
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = pr.In.URL.Path
			pr.Out.Header.Del("Cookie")
			pr.Out.Header.Del("Authorization")
			pr.Out.SetBasicAuth(p.Cred.User, p.Cred.Pass)
		},
		// LL-HLS 的阻塞式请求需要立即转发，不能缓冲
		FlushInterval: -1,
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode == http.StatusUnauthorized {
				// 服务端凭据总是有效的；MediaMTX 对过期的 HLS 会话（session 参数）也返回 401。
				// 客户端需要重新请求 index.m3u8
				return ErrNotFound
			}
			if resp.StatusCode >= 400 {
				return upstreamErr(resp.StatusCode)
			}
			rewriteLocation(resp)
			resp.Header.Del("Set-Cookie")
			// 统一用 EasyEye 的 Cache-Control（no-store），不叠加 MediaMTX 的
			resp.Header.Del("Cache-Control")
			resp.Header.Del("Access-Control-Allow-Origin")
			resp.Header.Del("Access-Control-Allow-Credentials")
			return nil
		},
	}
	rp.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		switch err {
		case ErrOffline, ErrBadRequest, ErrNotFound:
		default:
			if r.Context().Err() != nil {
				return // 客户端已断开（例如 LL-HLS 阻塞请求被取消）
			}
			err = ErrUnavailable
		}
		p.fail(w, r, err)
	}
	p.hls[""] = rp
	return rp
}

func (p *Proxy) resolve(location string) (string, error) {
	base, err := url.Parse(p.WebRTCBase)
	if err != nil {
		return "", err
	}
	loc, err := url.Parse(location)
	if err != nil {
		return "", err
	}
	u := base.ResolveReference(loc)
	if u.Host != base.Host {
		return "", fmt.Errorf("unexpected session host %q", u.Host)
	}
	return u.String(), nil
}

func randID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
