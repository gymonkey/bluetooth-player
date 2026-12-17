// Package web 提供 HTTP 页面、REST API 与 WebSocket 状态推送。
package web

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"soundisle/internal/core"
)

// Server 承载全部 Web 逻辑。
type Server struct {
	core *core.Coordinator
	log  *slog.Logger
	hub  *hub
}

// NewServer 创建服务并注册路由。
func NewServer(c *core.Coordinator, token string, allowedOrigins []string, log *slog.Logger) http.Handler {
	s := &Server{core: c, log: log, hub: newHub(c, token, allowedOrigins, log)}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/player/status", s.status)
	mux.HandleFunc("POST /api/player/play", s.play)
	mux.HandleFunc("POST /api/player/pause", s.simple(c.Pause))
	mux.HandleFunc("POST /api/player/resume", s.simple(c.Resume))
	mux.HandleFunc("POST /api/player/toggle", s.simple(c.TogglePlay))
	mux.HandleFunc("POST /api/player/stop", s.simple(func() error { return c.Stop() }))
	mux.HandleFunc("POST /api/player/seek", s.seek)
	mux.HandleFunc("POST /api/player/next", s.simple(c.Next))
	mux.HandleFunc("POST /api/player/previous", s.simple(c.Prev))
	mux.HandleFunc("POST /api/player/volume", s.volume)
	mux.HandleFunc("POST /api/player/mute", s.mute)
	mux.HandleFunc("PUT /api/player/mode", s.mode)

	mux.HandleFunc("GET /api/bluetooth/devices", s.btDevices)
	mux.HandleFunc("POST /api/bluetooth/scan", s.btScan)
	mux.HandleFunc("POST /api/bluetooth/devices/{id}/pair", s.btPair)
	mux.HandleFunc("POST /api/bluetooth/devices/{id}/connect", s.btConnect)
	mux.HandleFunc("POST /api/bluetooth/devices/{id}/disconnect", s.btDisconnect)

	mux.HandleFunc("GET /api/audio/outputs", s.outputs)

	mux.HandleFunc("GET /api/media", s.mediaList)
	mux.HandleFunc("POST /api/media/rescan", s.mediaRescan)
	mux.HandleFunc("PUT /api/media/{id}/favorite", s.mediaFavorite)
	mux.HandleFunc("GET /api/media/{id}/cover", s.mediaCover)

	mux.HandleFunc("GET /api/queue", s.queueGet)
	mux.HandleFunc("PUT /api/queue", s.queuePut)

	mux.HandleFunc("GET /api/events", s.hub.serveWS)

	mux.HandleFunc("GET /", s.index)
	mux.Handle("GET /assets/", http.FileServer(http.FS(staticFS)))

	return s.auth(s.logRequests(mux))
}

// ---------- 通用工具 ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]apiError{"error": {Code: code, Message: msg}})
}

func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil && !errors.Is(err, io.EOF) {
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "请求体不是合法 JSON")
		return false
	}
	return true
}

func accept202(w http.ResponseWriter) {
	writeJSON(w, http.StatusAccepted, map[string]bool{"accepted": true})
}

// ---------- 中间件 ----------

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		if s.validToken(r.Header.Get("X-Auth-Token")) || s.validToken(r.Header.Get("Authorization")) || s.validToken(r.URL.Query().Get("token")) {
			next.ServeHTTP(w, r)
			return
		}
		fail(w, http.StatusUnauthorized, "UNAUTHORIZED", "缺少或错误的访问令牌")
	})
}

func (s *Server) validToken(presented string) bool {
	if s.hub.token == "" {
		return true
	}
	presented = strings.TrimSpace(presented)
	presented = strings.TrimPrefix(presented, "Bearer ")
	return presented != "" && presented == s.hub.token
}

func (s *Server) coreConfigToken() string { return s.hub.token }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/events" || r.URL.Path == "/" {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
