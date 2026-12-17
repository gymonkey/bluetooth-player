package core

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// persisted 是写入磁盘的状态。播放进度不持久化：重启后等待用户恢复。
type persisted struct {
	Queue      []string `json:"queue"`
	Favorites  []string `json:"favorites"`
	Volume     int      `json:"volume"`
	Mode       Mode     `json:"mode"`
	Shuffle    bool     `json:"shuffle"`
	AutoResume bool     `json:"autoResume"`
	DeviceID   string   `json:"deviceId,omitempty"`
	DeviceName string   `json:"deviceName,omitempty"`
	QueueInit  bool     `json:"queueInit"`
}

// Persist 把队列、收藏等用户状态保存到 state.json。
type Persist struct {
	path string
	log  *slog.Logger

	mu     sync.Mutex
	timer  *time.Timer
	data   persisted
	closed bool
}

// LoadPersist 读取持久化状态；文件不存在时返回零值。
func LoadPersist(stateDir string, log *slog.Logger) *Persist {
	p := &Persist{
		path: filepath.Join(stateDir, "state.json"),
		log:  log,
		data: persisted{Volume: 65, Mode: ModeOrder, AutoResume: true},
	}
	raw, err := os.ReadFile(p.path)
	if err != nil {
		return p
	}
	var d persisted
	if json.Unmarshal(raw, &d) == nil {
		if d.Volume < 0 || d.Volume > 100 {
			d.Volume = 65
		}
		if d.Mode == "" {
			d.Mode = ModeOrder
		}
		p.data = d
	}
	return p
}

// Snapshot 返回已加载的数据副本。
func (p *Persist) Snapshot() persisted {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data
}

// Set 原子替换数据并安排落盘（防抖 500ms）。
func (p *Persist) Set(d persisted) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.data = d
	if p.timer == nil {
		p.timer = time.AfterFunc(500*time.Millisecond, p.flush)
	}
	p.mu.Unlock()
}

func (p *Persist) flush() {
	p.mu.Lock()
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	raw, err := json.MarshalIndent(p.data, "", " ")
	if err != nil || p.closed {
		p.mu.Unlock()
		return
	}
	dir := filepath.Dir(p.path)
	if err := os.MkdirAll(dir, 0o755); err == nil {
		tmp := p.path + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o600); err == nil {
			if err := os.Rename(tmp, p.path); err != nil {
				p.log.Warn("保存状态失败", "err", err)
			}
		} else {
			p.log.Warn("保存状态失败", "err", err)
		}
	}
	p.mu.Unlock()
}

// Close 立即落盘并停止后续写入。
func (p *Persist) Close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.flush()
}
