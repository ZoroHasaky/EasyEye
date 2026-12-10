// Package mtx 集成 MediaMTX：生成配置、处理鉴权回调、调用控制 API（docs/03 §2）。
package mtx

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"sync"
)

// AuthRequest 是 MediaMTX 以 authMethod: http 调用鉴权接口时的请求体。
type AuthRequest struct {
	User     string `json:"user"`
	Password string `json:"password"`
	Token    string `json:"token"`
	IP       string `json:"ip"`
	Action   string `json:"action"`
	Path     string `json:"path"`
	Protocol string `json:"protocol"`
	ID       string `json:"id"`
	Query    string `json:"query"`
}

// MediaMTX 的操作名。
const (
	ActionRead     = "read"
	ActionPublish  = "publish"
	ActionAPI      = "api"
	ActionPlayback = "playback"
)

// Grant 允许对某个路径执行某个操作。Path 为空表示所有路径。
type Grant struct {
	Action string
	Path   string
}

// Credential 是一组内部凭据。
type Credential struct {
	User string
	Pass string
}

// Userinfo 返回可以放进 rtsp:// 地址的 user:pass。
func (c Credential) Userinfo() *url.Userinfo { return url.UserPassword(c.User, c.Pass) }

type principal struct {
	pass   []byte
	all    bool
	grants []Grant
}

// Authorizer 保存所有内部凭据，并作为 MediaMTX 的鉴权接口（docs/03 §2.3）。
// 服务端凭据拥有全部权限；子进程凭据只能操作指定路径，进程退出后应立即吊销。
type Authorizer struct {
	mu    sync.RWMutex
	users map[string]*principal

	// OnDecision 在每次判定后调用，可用于统计和调试。
	OnDecision func(req AuthRequest, allowed bool)
}

func NewAuthorizer() *Authorizer {
	return &Authorizer{users: map[string]*principal{}}
}

// Issue 生成一组随机凭据。不传 grants 时拥有全部权限。
func (a *Authorizer) Issue(grants ...Grant) Credential {
	c := Credential{User: "u" + randHex(8), Pass: randHex(24)}
	p := &principal{pass: []byte(c.Pass), all: len(grants) == 0, grants: append([]Grant(nil), grants...)}
	a.mu.Lock()
	a.users[c.User] = p
	a.mu.Unlock()
	return c
}

// Revoke 吊销凭据。
func (a *Authorizer) Revoke(c Credential) {
	a.mu.Lock()
	delete(a.users, c.User)
	a.mu.Unlock()
}

// Allowed 判断请求是否允许。
func (a *Authorizer) Allowed(r AuthRequest) bool {
	a.mu.RLock()
	p := a.users[r.User]
	a.mu.RUnlock()
	if p == nil || subtle.ConstantTimeCompare([]byte(r.Password), p.pass) != 1 {
		return false
	}
	if p.all {
		return true
	}
	for _, g := range p.grants {
		if g.Action == r.Action && (g.Path == "" || g.Path == r.Path) {
			return true
		}
	}
	return false
}

func (a *Authorizer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req AuthRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ok := a.Allowed(req)
	if a.OnDecision != nil {
		a.OnDecision(req, ok)
	}
	if !ok {
		// 返回 401，RTSP 客户端会带上账号密码重试
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
