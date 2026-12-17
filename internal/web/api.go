package web

import (
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"soundisle/internal/core"
	"soundisle/internal/library"
)

// ---------- 播放器 ----------

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.core.Snapshot())
}

func (s *Server) play(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TrackID string `json:"trackId"`
	}
	readBody(w, r, &body)
	if err := s.core.Play(body.TrackID); err != nil {
		s.failErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.core.Snapshot())
}

func (s *Server) simple(fn func() error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = readBody(w, r, &struct{}{})
		if err := fn(); err != nil {
			s.failErr(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, s.core.Snapshot())
	}
}

func (s *Server) seek(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PositionSec float64 `json:"positionSec"`
	}
	readBody(w, r, &body)
	if err := s.core.Seek(body.PositionSec); err != nil {
		s.failErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.core.Snapshot())
}

func (s *Server) volume(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Volume int `json:"volume"`
	}
	readBody(w, r, &body)
	if err := s.core.SetVolume(body.Volume); err != nil {
		s.failErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.core.Snapshot())
}

func (s *Server) mute(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Muted bool `json:"muted"`
	}
	readBody(w, r, &body)
	if err := s.core.SetMuted(body.Muted); err != nil {
		s.failErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.core.Snapshot())
}

func (s *Server) mode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode       *core.Mode `json:"mode"`
		Shuffle    *bool      `json:"shuffle"`
		AutoResume *bool      `json:"autoResume"`
	}
	readBody(w, r, &body)
	snap := s.core.Snapshot()
	mode, shuffle := snap.Player.Mode, snap.Player.Shuffle
	if body.Mode != nil {
		mode = *body.Mode
	}
	if body.Shuffle != nil {
		shuffle = *body.Shuffle
	}
	if body.Mode != nil || body.Shuffle != nil {
		if err := s.core.SetMode(mode, shuffle); err != nil {
			fail(w, http.StatusBadRequest, "BAD_REQUEST", err.Error())
			return
		}
	}
	if body.AutoResume != nil {
		s.core.SetAutoResume(*body.AutoResume)
	}
	if body.Mode == nil && body.Shuffle == nil && body.AutoResume == nil {
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "缺少 mode/shuffle/autoResume 字段")
		return
	}
	writeJSON(w, http.StatusOK, s.core.Snapshot())
}

// ---------- 蓝牙 ----------

func (s *Server) btDevices(w http.ResponseWriter, r *http.Request) {
	snap := s.core.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"devices": snap.Devices,
		"scanning": snap.Scanning,
		"services": snap.Services,
		"active":   snap.Device,
	})
}

func (s *Server) btScan(w http.ResponseWriter, r *http.Request) {
	if err := s.core.Scan(r.Context()); err != nil {
		s.failErr(w, r, err)
		return
	}
	accept202(w)
}

func (s *Server) btPair(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.core.PairDevice(id) {
		fail(w, http.StatusNotFound, "NOT_FOUND", "未找到设备 "+id)
		return
	}
	accept202(w)
}

func (s *Server) btConnect(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.core.SelectDevice(id); err != nil {
		s.failErr(w, r, err)
		return
	}
	accept202(w)
}

func (s *Server) btDisconnect(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.core.DisconnectDevice(id); err != nil {
		s.failErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.core.Snapshot())
}

// ---------- 音频输出 ----------

func (s *Server) outputs(w http.ResponseWriter, r *http.Request) {
	snap := s.core.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"outputs": snap.Outputs,
		"device":  snap.Device,
	})
}

// ---------- 曲库 ----------

func (s *Server) mediaList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	tracks, total := s.core.Library().Query(
		q.Get("q"), q.Get("sort"), q.Get("fav") == "true", page, pageSize)
	writeJSON(w, http.StatusOK, map[string]any{
		"total":     total,
		"page":      page,
		"pageSize":  pageSize,
		"tracks":    tracks,
		"scanning":  s.core.Library().Busy(),
		"root":      s.core.Library().Root(),
	})
}

func (s *Server) mediaRescan(w http.ResponseWriter, r *http.Request) {
	s.core.RescanLibrary()
	accept202(w)
}

func (s *Server) mediaFavorite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Favorite *bool `json:"favorite"`
	}
	if !readBody(w, r, &body) || body.Favorite == nil {
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "缺少 favorite 字段")
		return
	}
	if err := s.core.SetFavorite(id, *body.Favorite); err != nil {
		s.failErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) mediaCover(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	data, mime := s.core.Library().Cover(id, 2<<20)
	if data == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "max-age=86400")
	_, _ = w.Write(data)
}

// ---------- 队列 ----------

func (s *Server) queueGet(w http.ResponseWriter, r *http.Request) {
	ids := s.core.Queue()
	items := make([]library.Track, 0, len(ids))
	for _, id := range ids {
		if t, ok := s.core.Library().TrackOf(id); ok {
			items = append(items, t)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "trackIds": ids})
}

func (s *Server) queuePut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TrackIDs []string `json:"trackIds"`
	}
	readBody(w, r, &body)
	if err := s.core.SetQueue(body.TrackIDs); err != nil {
		s.failErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- 页面 ----------

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && strings.HasPrefix(r.URL.Path, "/api/") {
		fail(w, http.StatusNotFound, "NOT_FOUND", "未知接口")
		return
	}
	data, err := fs.ReadFile(staticFS, "index.html")
	if err != nil {
		http.Error(w, "页面缺失", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

// failErr 把业务错误映射为 HTTP 状态码与错误码。
func (s *Server) failErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case err == core.ErrDeviceNeeded:
		fail(w, http.StatusPreconditionFailed, "OUTPUT_NOT_READY", err.Error())
	case err == core.ErrBusy:
		fail(w, http.StatusConflict, "BUSY", err.Error())
	case err == core.ErrTrackNotFound:
		fail(w, http.StatusNotFound, "TRACK_NOT_FOUND", err.Error())
	case err == core.ErrDeviceUnknown:
		fail(w, http.StatusNotFound, "DEVICE_NOT_FOUND", err.Error())
	case err == core.ErrPlayerFailed:
		fail(w, http.StatusServiceUnavailable, "PLAYER_UNAVAILABLE", err.Error())
	default:
		s.log.Warn("API 出错", "path", r.URL.Path, "err", err)
		fail(w, http.StatusInternalServerError, "INTERNAL", err.Error())
	}
}
