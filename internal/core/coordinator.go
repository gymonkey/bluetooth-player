// Package core 串行协调设备选择、播放控制与队列，维护全局快照并推送给 Web 客户端。
package core

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"soundisle/internal/audio"
	"soundisle/internal/bt"
	"soundisle/internal/config"
	"soundisle/internal/library"
	"soundisle/internal/mpv"
)

// Mode 描述队列循环方式。
type Mode string

const (
	ModeOrder     Mode = "order"      // 顺序播放，播完即停
	ModeRepeatAll Mode = "repeat-all" // 列表循环
	ModeRepeatOne Mode = "repeat-one" // 单曲循环
)

// PlayerState 播放器状态。
type PlayerState string

const (
	StateStopped PlayerState = "stopped"
	StatePlaying PlayerState = "playing"
	StatePaused  PlayerState = "paused"
)

// DeviceState 当前音箱的链路状态。
type DeviceState string

const (
	DevIdle       DeviceState = "idle"
	DevPairing    DeviceState = "pairing"
	DevConnecting DeviceState = "connecting"
	DevWaiting    DeviceState = "waiting-output"
	DevReady      DeviceState = "ready"
	DevLost       DeviceState = "disconnected"
	DevError      DeviceState = "error"
)

// 常见业务错误，Web 层据此映射错误码。
var (
	ErrBusy          = errors.New("有设备操作正在进行，请稍候")
	ErrDeviceNeeded  = errors.New("尚未连接音箱，请先选择输出设备")
	ErrTrackNotFound = errors.New("曲目不存在")
	ErrDeviceUnknown = errors.New("设备不存在，请先扫描")
	ErrPlayerFailed  = errors.New("播放器不可用")
)

// Update 是推送给 Web 客户端的一条消息。
type Update struct {
	Type string    `json:"type"` // state | notice
	Text string    `json:"text,omitempty"`
	Snap *Snapshot `json:"state,omitempty"`
}

// Services 汇总子系统的真实状态。
type Services struct {
	Bluetooth    string `json:"bluetooth"` // ok | off
	BTReason     string `json:"bluetoothReason,omitempty"`
	Player       string `json:"player"` // running | restarting | failed | stopped
	AudioBackend string `json:"audioBackend"`
}

// DeviceInfo 当前选中音箱及其链路进度。
type DeviceInfo struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Address     string      `json:"address"`
	State       DeviceState `json:"state"`
	Connected   bool        `json:"connected"`
	OutputReady bool        `json:"outputReady"`
	Profile     string      `json:"profile,omitempty"`
	Message     string      `json:"message,omitempty"`
	Error       string      `json:"error,omitempty"`
}

// PlayerInfo 播放器可展示状态。
type PlayerInfo struct {
	State       PlayerState    `json:"state"`
	TrackID     string         `json:"trackId,omitempty"`
	Track       *library.Track `json:"track,omitempty"`
	PositionSec float64        `json:"positionSec"`
	DurationSec float64        `json:"durationSec"`
	Volume      int            `json:"volume"`
	Muted       bool           `json:"muted"`
	Mode        Mode           `json:"mode"`
	Shuffle     bool           `json:"shuffle"`
	AutoResume  bool           `json:"autoResume"`
}

// Snapshot 是推送给前端的完整状态。
type Snapshot struct {
	Revision        int64          `json:"revision"`
	Hostname        string         `json:"hostname"`
	Services        Services       `json:"services"`
	Device          *DeviceInfo    `json:"device"`
	Devices         []bt.Device    `json:"devices"`
	Scanning        bool           `json:"scanning"`
	Outputs         []audio.Output `json:"outputs"`
	Player          PlayerInfo     `json:"player"`
	Queue           []string       `json:"queue"`
	LibraryTotal    int            `json:"libraryTotal"`
	LibraryScanning bool           `json:"libraryScanning"`
}

// Coordinator 汇聚全部子系统，串行处理状态迁移。
type Coordinator struct {
	cfg  *config.Config
	lib  *library.Library
	mpvm *mpv.Manager
	bt   bt.Manager
	aud  *audio.Manager
	log  *slog.Logger
	pst  *Persist

	mu   sync.Mutex
	rev  int64
	subs map[chan Update]struct{}

	// 播放器
	queue    []string
	state    PlayerState
	current  string // 当前曲目 ID（意图上的曲目）
	loaded   string // mpv 已加载的曲目 ID
	loading  string // 正在加载（loadfile 已发出、file-loaded 未到）的曲目 ID
	position float64
	duration float64
	posAt    time.Time
	volume   int
	prevVol  int
	muted    bool
	mode     Mode
	shuffle  bool
	resume   bool

	// 设备
	devID     string
	devName   string
	devState  DeviceState
	devMsg    string
	devErr    string
	gen       int
	outDevice string
	scanning  bool

	// queueInit 标记用户是否管理过队列（清空过），避免重复自动填充
	queueInit bool
}

// New 创建协调器并接好子系统回调。
func New(cfg *config.Config, lib *library.Library, mpvm *mpv.Manager, btMgr bt.Manager, aud *audio.Manager, pst *Persist, log *slog.Logger) *Coordinator {
	c := &Coordinator{
		cfg: cfg, lib: lib, mpvm: mpvm, bt: btMgr, aud: aud, log: log, pst: pst,
		subs:     map[chan Update]struct{}{},
		state:    StateStopped,
		devState: DevIdle,
		mode:     ModeOrder,
		resume:   true,
		volume:   65,
	}
	c.restorePersisted()

	mpvm.OnEvent = c.onMPVEvent
	mpvm.OnDead = c.onMPVDead
	mpvm.OnState = func(mpv.State) { c.pushState() }
	mpvm.OnReady = c.onMPVReady
	btMgr.OnChange(c.onBTChange)
	lib.SetOnChange(func() {
		c.syncQueueWithLibrary()
		c.pushState()
	})

	if err := mpvm.Start(); err != nil {
		log.Warn("mpv 启动失败，播放功能不可用", "err", err)
	}
	if dev := c.restoreDeviceAtBoot(); dev != "" {
		go c.connectFlow(dev, false) // 开机恢复不自动播放
	}
	go c.positionTicker()
	return c
}

func (c *Coordinator) restorePersisted() {
	d := c.pst.Snapshot()
	c.lib.SetFavorites(d.Favorites)
	c.mu.Lock()
	c.volume, c.mode, c.shuffle, c.resume = d.Volume, d.Mode, d.Shuffle, d.AutoResume
	c.devID, c.devName = d.DeviceID, d.DeviceName
	if len(d.Queue) > 0 {
		c.queue = append([]string(nil), d.Queue...)
	}
	c.queueInit = d.QueueInit || len(d.Queue) > 0
	c.mu.Unlock()
}

// restoreDeviceAtBoot 若持久化的设备当前已连接，则恢复等待其音频输出。
func (c *Coordinator) restoreDeviceAtBoot() string {
	if c.devID == "" || !c.bt.Available() {
		return ""
	}
	for _, d := range c.bt.Devices() {
		if d.ID == c.devID && d.Connected {
			c.mu.Lock()
			c.devState = DevWaiting
			c.devMsg = "蓝牙已连接，正在准备音频输出…"
			c.mu.Unlock()
			return d.ID
		}
	}
	return ""
}

// ---------- 状态推送 ----------

// Subscribe 注册状态推送通道；返回退订函数。
func (c *Coordinator) Subscribe() (<-chan Update, func()) {
	ch := make(chan Update, 16)
	c.mu.Lock()
	c.subs[ch] = struct{}{}
	c.mu.Unlock()
	return ch, func() {
		c.mu.Lock()
		delete(c.subs, ch)
		c.mu.Unlock()
	}
}

// pushState 在任何状态变化后调用：递增版本号并向所有订阅者推送完整快照。
func (c *Coordinator) pushState() {
	c.mu.Lock()
	c.rev++
	c.mu.Unlock()
	snap := c.Snapshot()
	c.mu.Lock()
	subs := make([]chan Update, 0, len(c.subs))
	for ch := range c.subs {
		subs = append(subs, ch)
	}
	c.mu.Unlock()
	upd := Update{Type: "state", Snap: &snap}
	for _, ch := range subs {
		select {
		case ch <- upd:
		default: // 慢客户端丢帧，保留最新状态
		}
	}
}

func (c *Coordinator) notice(text string) {
	c.mu.Lock()
	subs := make([]chan Update, 0, len(c.subs))
	for ch := range c.subs {
		subs = append(subs, ch)
	}
	c.mu.Unlock()
	upd := Update{Type: "notice", Text: text}
	for _, ch := range subs {
		select {
		case ch <- upd:
		default:
		}
	}
}

// Snapshot 构建当前完整状态。
func (c *Coordinator) Snapshot() Snapshot {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	c.mu.Lock()
	rev := c.rev
	dev := c.deviceInfoLocked()
	player := PlayerInfo{
		State:       c.state,
		TrackID:     c.current,
		PositionSec: c.currentPositionLocked(),
		DurationSec: c.duration,
		Volume:      c.volume,
		Muted:       c.muted,
		Mode:        c.mode,
		Shuffle:     c.shuffle,
		AutoResume:  c.resume,
	}
	if c.current != "" {
		if tr, ok := c.lib.TrackOf(c.current); ok {
			player.Track = &tr
			if tr.DurationSec > 0 {
				player.DurationSec = tr.DurationSec
			}
		}
	}
	queue := append([]string(nil), c.queue...)
	scanning := c.scanning
	c.mu.Unlock()

	host, _ := os.Hostname()
	svc := Services{
		Player:       map[mpv.State]string{mpv.StateRunning: "running", mpv.StateRestartig: "restarting", mpv.StateFailed: "failed"}[c.mpvm.State()],
		AudioBackend: "PipeWire / Pulse",
	}
	if svc.Player == "" {
		svc.Player = "stopped"
	}
	if c.bt.Available() {
		svc.Bluetooth = "ok"
	} else {
		svc.Bluetooth = "off"
		svc.BTReason = c.bt.Reason()
	}

	return Snapshot{
		Revision:        rev,
		Hostname:        host,
		Services:        svc,
		Device:          dev,
		Devices:         c.bt.Devices(),
		Scanning:        scanning,
		Outputs:         c.aud.List(ctx),
		Player:          player,
		Queue:           queue,
		LibraryTotal:    c.lib.Count(),
		LibraryScanning: c.lib.Busy(),
	}
}

func (c *Coordinator) deviceInfoLocked() *DeviceInfo {
	if c.devID == "" {
		return nil
	}
	return &DeviceInfo{
		ID:          c.devID,
		Name:        c.devName,
		Address:     c.devID,
		State:       c.devState,
		Connected:   c.devState == DevReady,
		OutputReady: c.devState == DevReady,
		Profile:     map[DeviceState]string{DevReady: "a2dp"}[c.devState],
		Message:     c.devMsg,
		Error:       c.devErr,
	}
}

// currentPositionLocked 推算当前进度（两次事件之间用时间差补齐）。
func (c *Coordinator) currentPositionLocked() float64 {
	pos := c.position
	if c.state == StatePlaying && c.duration > 0 {
		pos = min(pos+time.Since(c.posAt).Seconds(), c.duration)
	}
	return pos
}

// Library 暴露曲库（只读使用）。
func (c *Coordinator) Library() *library.Library { return c.lib }

// saveUserState 把用户偏好与队列写入持久层。
func (c *Coordinator) saveUserState() {
	c.mu.Lock()
	d := persisted{
		Queue:      append([]string(nil), c.queue...),
		Volume:     c.volume,
		Mode:       c.mode,
		Shuffle:    c.shuffle,
		AutoResume: c.resume,
		DeviceID:   c.devID,
		DeviceName: c.devName,
		QueueInit:  len(c.queue) > 0,
	}
	c.mu.Unlock()
	d.Favorites = c.lib.Favorites()
	c.pst.Set(d)
}

// syncQueueWithLibrary 在曲库变化后清理失效项；首次扫描后用全库填充队列。
func (c *Coordinator) syncQueueWithLibrary() {
	c.mu.Lock()
	kept := c.queue[:0]
	seen := map[string]bool{}
	for _, id := range c.queue {
		if _, ok := c.lib.TrackOf(id); ok && !seen[id] {
			seen[id] = true
			kept = append(kept, id)
		}
	}
	c.queue = kept
	if len(c.queue) == 0 && !c.queueInit {
		for _, t := range c.lib.All() {
			c.queue = append(c.queue, t.ID)
		}
	}
	if c.current != "" {
		if _, ok := c.lib.TrackOf(c.current); !ok {
			c.current = ""
		}
	}
	c.mu.Unlock()
}
