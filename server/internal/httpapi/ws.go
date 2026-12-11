package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"easyeye/internal/apierr"
	"easyeye/internal/auth"
	"easyeye/internal/authz"
	"easyeye/internal/motion"
	"easyeye/internal/recording"
)

const (
	wsPingInterval = 30 * time.Second
	wsPongWait     = 60 * time.Second
	wsWriteWait    = 10 * time.Second
	wsPollInterval = 5 * time.Second // 摄像头状态每 5 秒采集一次（docs/03 §2.5），推送也按这个间隔比较
	wsSendBuffer   = 64
	// 码率每次采样都有小幅波动：变化超过 20% 才立即推送，否则最多每 30 秒推送一次
	wsBitrateChange  = 0.2
	wsBitrateRefresh = 30 * time.Second
)

// statusChanged 判断摄像头状态是否需要推送。在线、录像、观看人数变化时立即推送。
func statusChanged(old, cur CameraStatus, since time.Duration) bool {
	if old.Online != cur.Online || old.SubOnline != cur.SubOnline || old.Recording != cur.Recording || old.Viewers != cur.Viewers {
		return true
	}
	if old.BitrateKbps == cur.BitrateKbps {
		return false
	}
	d := float64(cur.BitrateKbps - old.BitrateKbps)
	return since >= wsBitrateRefresh || d > wsBitrateChange*float64(old.BitrateKbps) || -d > wsBitrateChange*float64(old.BitrateKbps)
}

var errBadOrigin = apierr.New(http.StatusForbidden, apierr.CodeForbidden, "cross-origin websocket connection")

// event 是推送给客户端的消息（docs/03 §9.3）。
type event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// hub 管理所有 WebSocket 连接：定时比较摄像头状态和存储提示，有变化时推送给有权限的连接。
type hub struct {
	s     *Server
	mu    sync.Mutex
	conns map[*wsConn]struct{}
	once  sync.Once
}

type wsConn struct {
	p    *auth.Principal
	send chan event
	done chan struct{}
	once sync.Once
}

func (c *wsConn) close() { c.once.Do(func() { close(c.done) }) }

// push 不阻塞：客户端读得太慢、缓冲满了就断开，客户端重连后重新拉取完整状态。
func (c *wsConn) push(e event) {
	select {
	case c.send <- e:
	case <-c.done:
	default:
		c.close()
	}
}

func (h *hub) add(c *wsConn) {
	h.once.Do(func() { go h.run() })
	h.mu.Lock()
	h.conns[c] = struct{}{}
	h.mu.Unlock()
}

func (h *hub) remove(c *wsConn) {
	h.mu.Lock()
	delete(h.conns, c)
	h.mu.Unlock()
}

func (h *hub) each(f func(c *wsConn)) {
	h.mu.Lock()
	list := make([]*wsConn, 0, len(h.conns))
	for c := range h.conns {
		list = append(list, c)
	}
	h.mu.Unlock()
	for _, c := range list {
		f(c)
	}
}

// revokeSession 通知某个会话已注销，并断开它的连接。
func (h *hub) revokeSession(sessionID int64) {
	h.each(func(c *wsConn) {
		if c.p.Session.ID == sessionID {
			c.push(event{Type: "session.revoked", Data: map[string]any{}})
			c.close()
		}
	})
}

func (h *hub) run() {
	type pushed struct {
		st CameraStatus
		at time.Time
	}
	last := map[int64]pushed{}
	var lastAlert recording.Alert
	t := time.NewTicker(wsPollInterval)
	defer t.Stop()
	for range t.C {
		h.mu.Lock()
		n := len(h.conns)
		h.mu.Unlock()
		if n == 0 {
			continue
		}
		cur := h.s.cameraStatuses()
		now := time.Now()
		for id, st := range cur {
			if old, ok := last[id]; ok && !statusChanged(old.st, st, now.Sub(old.at)) {
				continue
			}
			last[id] = pushed{st, now}
			e := event{Type: "camera.status", Data: map[string]any{"id": id, "status": st}}
			h.each(func(c *wsConn) {
				if h.s.authz.Can(c.p.User, authz.View, id) {
					c.push(e)
				}
			})
		}
		for id := range last {
			if _, ok := cur[id]; !ok {
				delete(last, id) // 摄像头已删除
			}
		}
		if h.s.storage != nil {
			if a := h.s.storage.Alert(); !reflect.DeepEqual(a, lastAlert) {
				lastAlert = a
				e := event{Type: "system.alert", Data: toAlert(a)}
				h.each(func(c *wsConn) { c.push(e) })
			}
		}
	}
}

// NotifyMotion 把移动片段的开始和结束推送给有该摄像头回放权限的连接（docs/03 §9.3）。
func (s *Server) NotifyMotion(n motion.Notice) {
	data := MotionNotice{CameraId: n.CameraID, EventId: n.EventID, Start: n.Start.UTC()}
	if !n.End.IsZero() {
		end := n.End.UTC()
		data.End = &end
	}
	e := event{Type: n.Type, Data: data}
	s.hub.each(func(c *wsConn) {
		if s.authz.Can(c.p.User, authz.Playback, n.CameraID) {
			c.push(e)
		}
	})
}

func toAlert(a recording.Alert) any {
	if a.Level == "" {
		return map[string]any{"level": nil}
	}
	sa := StorageAlert{Level: StorageAlertLevel(a.Level), At: a.At}
	if !a.DeletedBefore.IsZero() {
		sa.DeletedBefore = &a.DeletedBefore
	}
	return sa
}

// cameraStatuses 返回媒体引擎中所有摄像头的状态。
func (s *Server) cameraStatuses() map[int64]CameraStatus {
	out := map[int64]CameraStatus{}
	if s.engine == nil {
		return out
	}
	cams, err := s.cameras.List(context.Background())
	if err != nil {
		return out
	}
	for _, c := range cams {
		var cs CameraStatus
		if st, ok := s.engine.CameraStatus(c.ID); ok {
			cs = CameraStatus{Online: st.Online, SubOnline: st.SubOnline, Recording: st.Recording, BitrateKbps: st.BitrateKbps, Viewers: st.Viewers}
		}
		out[c.ID] = cs
	}
	return out
}

// sameOrigin 校验浏览器的 Origin（docs/03 §9.3）：必须与请求的 Host 相同，防止其他网站借用户的 Cookie 建立连接。
// 没有 Origin 的是 Android 客户端，只接受 Authorization 头鉴权（Cookie 鉴权的连接必须带同源的 Origin）。
func sameOrigin(r *http.Request, viaCookie bool) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return !viaCookie
	}
	u, err := url.Parse(o)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

// wsRoutes 注册 GET /ws。
func (s *Server) wsRoutes(route func(method, pattern, operationID string, h http.HandlerFunc), writeErr func(http.ResponseWriter, *http.Request, error)) {
	up := websocket.Upgrader{
		ReadBufferSize: 1024, WriteBufferSize: 4096,
		CheckOrigin: func(*http.Request) bool { return true }, // 在升级之前按会话类型检查过了
	}
	route(http.MethodGet, "/ws", "OpenEvents", func(w http.ResponseWriter, r *http.Request) {
		p := principal(r.Context())
		if !websocket.IsWebSocketUpgrade(r) {
			writeErr(w, r, apierr.BadRequest("websocket upgrade required"))
			return
		}
		if !sameOrigin(r, p.ViaCookie) {
			writeErr(w, r, errBadOrigin)
			return
		}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return // Upgrade 已经写了错误响应
		}
		c := &wsConn{p: p, send: make(chan event, wsSendBuffer), done: make(chan struct{})}
		s.hub.add(c)
		defer s.hub.remove(c)
		defer c.close()
		go s.wsRead(ws, c)

		// 连接建立后先推送一次完整状态
		for id, st := range s.cameraStatuses() {
			if s.authz.Can(p.User, authz.View, id) {
				c.push(event{Type: "camera.status", Data: map[string]any{"id": id, "status": st}})
			}
		}
		if s.storage != nil {
			if a := s.storage.Alert(); a.Level != "" {
				c.push(event{Type: "system.alert", Data: toAlert(a)})
			}
		}
		s.wsWrite(ws, c)
	})
}

// wsRead 只处理 pong 和关闭；客户端不发送消息。
func (s *Server) wsRead(ws *websocket.Conn, c *wsConn) {
	defer c.close()
	ws.SetReadLimit(1024)
	_ = ws.SetReadDeadline(time.Now().Add(wsPongWait))
	ws.SetPongHandler(func(string) error { return ws.SetReadDeadline(time.Now().Add(wsPongWait)) })
	for {
		if _, _, err := ws.ReadMessage(); err != nil {
			return
		}
	}
}

func (s *Server) wsWrite(ws *websocket.Conn, c *wsConn) {
	ping := time.NewTicker(wsPingInterval)
	defer ping.Stop()
	defer ws.Close()
	write := func(typ int, data []byte) bool {
		_ = ws.SetWriteDeadline(time.Now().Add(wsWriteWait))
		return ws.WriteMessage(typ, data) == nil
	}
	for {
		select {
		case e := <-c.send:
			b, _ := json.Marshal(e)
			if !write(websocket.TextMessage, b) {
				return
			}
		case <-ping.C:
			if !write(websocket.PingMessage, nil) {
				return
			}
		case <-c.done:
			// 把已排队的消息（例如 session.revoked）发完再关闭
			for {
				select {
				case e := <-c.send:
					b, _ := json.Marshal(e)
					write(websocket.TextMessage, b)
				default:
					write(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
					return
				}
			}
		}
	}
}
