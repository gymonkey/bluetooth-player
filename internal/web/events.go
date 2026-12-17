package web

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"soundisle/internal/core"
)

// hub 管理 WebSocket 客户端并转发状态。
type hub struct {
	core   *core.Coordinator
	token  string
	origins []string
	log    *slog.Logger

	mu    sync.Mutex
	conns map[*websocket.Conn]struct{}
}

func newHub(c *core.Coordinator, token string, origins []string, log *slog.Logger) *hub {
	h := &hub{core: c, token: token, origins: origins, log: log, conns: map[*websocket.Conn]struct{}{}}
	go h.forward()
	return h
}

// forward 把协调器推送投递给所有在线连接。
func (h *hub) forward() {
	ch, _ := h.core.Subscribe()
	for upd := range ch {
		data, err := json.Marshal(upd)
		if err != nil {
			continue
		}
		h.mu.Lock()
		conns := make([]*websocket.Conn, 0, len(h.conns))
		for c := range h.conns {
			conns = append(conns, c)
		}
		h.mu.Unlock()
		for _, c := range conns {
			c.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := c.WriteMessage(websocket.TextMessage, data); err != nil {
				h.drop(c)
			}
		}
	}
}

func (h *hub) drop(c *websocket.Conn) {
	h.mu.Lock()
	if _, ok := h.conns[c]; ok {
		delete(h.conns, c)
	}
	h.mu.Unlock()
	c.Close()
}

// allowedOrigin 校验浏览器 Origin，防止跨站 WebSocket 劫持。
func (h *hub) allowedOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // 非浏览器客户端
	}
	host := r.Host
	if u := origin; strings.HasSuffix(u, host) && strings.Contains(u, "//") {
		// 同主机：http(s)://<host>
		if idx := strings.Index(u, "//"); strings.EqualFold(strings.TrimPrefix(u[idx+2:], ""), host) {
			return true
		}
	}
	for _, o := range h.origins {
		if strings.EqualFold(origin, o) {
			return true
		}
	}
	return false
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 16384,
}

func (h *hub) serveWS(w http.ResponseWriter, r *http.Request) {
	if !h.allowedOrigin(r) {
		fail(w, http.StatusForbidden, "FORBIDDEN", "来源不被允许")
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.log.Debug("WebSocket 升级失败", "err", err)
		return
	}
	h.mu.Lock()
	h.conns[conn] = struct{}{}
	h.mu.Unlock()

	// 连接后立即下发完整快照
	snap := h.core.Snapshot()
	conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_ = conn.WriteJSON(core.Update{Type: "state", Snap: &snap})

	// 读循环仅用于保活与断开检测
	conn.SetReadLimit(4096)
	deadline := 60 * time.Second
	conn.SetReadDeadline(time.Now().Add(deadline))
	conn.SetPongHandler(func(string) error {
		conn.SetReadDeadline(time.Now().Add(deadline))
		return nil
	})
	go func() {
		t := time.NewTicker(25 * time.Second)
		defer t.Stop()
		for range t.C {
			h.mu.Lock()
			_, ok := h.conns[conn]
			h.mu.Unlock()
			if !ok {
				return
			}
			conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				h.drop(conn)
				return
			}
		}
	}()
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			h.drop(conn)
			return
		}
	}
}
