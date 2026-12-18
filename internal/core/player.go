package core

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"soundisle/internal/mpv"
)

const ipcTimeout = 6 * time.Second

// ipc 在锁外安全执行一条 mpv 命令。
func (c *Coordinator) ipc(args ...any) (json.RawMessage, error) {
	conn := c.mpvm.IPC()
	if conn == nil {
		return nil, ErrPlayerFailed
	}
	ctx, cancel := context.WithTimeout(context.Background(), ipcTimeout)
	defer cancel()
	return conn.Command(ctx, args...)
}

// needOutputLocked 检查输出就绪；未就绪时返回引导选设备的错误。
func (c *Coordinator) needOutputLocked() error {
	if c.devState != DevReady {
		return ErrDeviceNeeded
	}
	return nil
}

// Play 按曲目 ID 播放；trackID 为空时播放当前曲目（或队列首曲）。
func (c *Coordinator) Play(trackID string) error {
	c.mu.Lock()
	if err := c.needOutputLocked(); err != nil {
		c.mu.Unlock()
		return err
	}
	if trackID == "" {
		trackID = c.current
		if trackID == "" && len(c.queue) > 0 {
			trackID = c.queue[0]
		}
		if trackID == "" {
			c.mu.Unlock()
			return ErrTrackNotFound
		}
	}
	path, ok := c.lib.PathOf(trackID)
	if !ok {
		c.mu.Unlock()
		return ErrTrackNotFound
	}
	queueChanged := false
	if !c.inQueueLocked(trackID) {
		// 当前曲目不在队列中（例如直接从音乐库点播）：以曲库顺序重建队列，
		// 播完会接着播曲库里的下一首，而不是跳回队列第一首。
		// 用户手动维护过的队列不受影响——那种情况下曲目本来就在队列里。
		all := c.lib.All()
		ids := make([]string, 0, len(all))
		for _, t := range all {
			ids = append(ids, t.ID)
		}
		c.queue = ids
		c.queueInit = true
		queueChanged = true
	}
	resumeSame := c.loaded == trackID && c.state != StateStopped
	startPos := 0.0
	if !resumeSame && c.current == trackID && c.position > 2 && c.position < c.duration-2 {
		// 意外断开后的恢复：从未播完的进度继续
		startPos = c.position
	}
	c.current = trackID
	c.mu.Unlock()

	_, err := c.ipc("set_property", "pause", true)
	if err != nil {
		return fmt.Errorf("无法暂停播放器: %w", err)
	}
	if !resumeSame {
		// 起播位置经 start 属性传入：mpv 0.38 起 loadfile 第三参数是播放列表索引，
		// 选项要放第四位，旧写法 loadfile <url> replace <opts> 会被拒为 invalid parameter。
		// start 对后续文件持续生效，所以无起播位置时要显式重置为 none。
		start := "none"
		if startPos > 0 {
			start = fmt.Sprintf("%.2f", startPos)
		}
		if _, err := c.ipc("set_property", "start", start); err != nil {
			return fmt.Errorf("设置起播位置失败: %w", err)
		}
		if _, err := c.ipc("loadfile", path, "replace"); err != nil {
			return fmt.Errorf("加载曲目失败: %w", err)
		}
		c.mu.Lock()
		c.loaded = trackID
		c.loading = trackID // file-loaded 到达前，忽略过期的 idle-active
		c.position = startPos
		c.posAt = time.Now()
		c.mu.Unlock()
		time.AfterFunc(12*time.Second, func() {
			c.mu.Lock()
			if c.loading == trackID {
				c.loading = ""
			}
			c.mu.Unlock()
		})
	}
	if _, err := c.ipc("set_property", "pause", false); err != nil {
		return fmt.Errorf("无法开始播放: %w", err)
	}

	c.mu.Lock()
	c.state = StatePlaying
	c.posAt = time.Now()
	c.mu.Unlock()
	if queueChanged {
		c.saveUserState()
	}
	c.pushState()
	return nil
}

// inQueueLocked 判断曲目是否在队列中（调用方持锁）。
func (c *Coordinator) inQueueLocked(id string) bool {
	return slices.Contains(c.queue, id)
}

// Pause 暂停并保留进度。
func (c *Coordinator) Pause() error {
	c.mu.Lock()
	if c.state != StatePlaying {
		c.mu.Unlock()
		return nil
	}
	c.position = c.currentPositionLocked()
	c.state = StatePaused
	c.mu.Unlock()
	_, err := c.ipc("set_property", "pause", true)
	c.pushState()
	return err
}

// Resume 恢复播放。
func (c *Coordinator) Resume() error {
	c.mu.Lock()
	if c.state == StatePlaying {
		c.mu.Unlock()
		return nil
	}
	needDevice := c.loaded == ""
	c.mu.Unlock()
	if needDevice {
		return c.Play("")
	}
	if err := c.needOutput(); err != nil {
		return err
	}
	_, err := c.ipc("set_property", "pause", false)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.state = StatePlaying
	c.posAt = time.Now()
	c.mu.Unlock()
	c.pushState()
	return nil
}

// TogglePlay 供前端播放/暂停按钮调用。
func (c *Coordinator) TogglePlay() error {
	c.mu.Lock()
	st := c.state
	c.mu.Unlock()
	if st == StatePlaying {
		return c.Pause()
	}
	return c.Resume()
}

// needOutput 检查输出就绪（带锁）。
func (c *Coordinator) needOutput() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.needOutputLocked()
}

// Stop 停止播放并清零进度。
func (c *Coordinator) Stop() error {
	_, err := c.ipc("stop")
	c.mu.Lock()
	c.state = StateStopped
	c.position = 0
	c.loaded = ""
	c.loading = ""
	c.mu.Unlock()
	c.pushState()
	return err
}

// Seek 按秒定位。
func (c *Coordinator) Seek(sec float64) error {
	c.mu.Lock()
	dur := c.duration
	loaded := c.loaded
	c.mu.Unlock()
	sec = min(max(sec, 0), max(dur, 0))

	if loaded == "" {
		c.mu.Lock()
		c.position = sec
		c.mu.Unlock()
		c.pushState()
		return nil
	}
	if _, err := c.ipc("seek", sec, "absolute"); err != nil {
		return err
	}
	c.mu.Lock()
	c.position = sec
	c.posAt = time.Now()
	c.mu.Unlock()
	c.pushState()
	return nil
}

// Next 手动切到下一首。
func (c *Coordinator) Next() error {
	id, err := c.pickNext(false)
	if err != nil || id == "" {
		return err
	}
	return c.Play(id)
}

// pickNext 依据队列、循环模式与随机开关挑选下一曲；返回空表示没有可播曲目。
func (c *Coordinator) pickNext(end bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.queue) == 0 {
		return "", nil
	}
	at := -1
	for i, id := range c.queue {
		if id == c.current {
			at = i
			break
		}
	}

	if c.shuffle && len(c.queue) > 1 {
		choices := make([]string, 0, len(c.queue)-1)
		for _, id := range c.queue {
			if id != c.current {
				choices = append(choices, id)
			}
		}
		return choices[rand.IntN(len(choices))], nil
	}
	if at < 0 {
		// 当前曲目不在队列里（例如队列被替换过）：按曲库顺序继续，避免跳回队列开头
		all := c.lib.All()
		idx := -1
		for i, t := range all {
			if t.ID == c.current {
				idx = i
				break
			}
		}
		if idx >= 0 {
			if end && c.mode == ModeRepeatOne {
				return c.current, nil
			}
			next := idx + 1
			if next >= len(all) {
				if end && c.mode == ModeOrder {
					return "", nil
				}
				next = 0
			}
			return all[next].ID, nil
		}
		return c.queue[0], nil
	}
	if end && c.mode == ModeRepeatOne {
		return c.current, nil
	}
	next := at + 1
	if next >= len(c.queue) {
		if end && c.mode == ModeOrder {
			return "", nil // 队列播完，停止
		}
		next = 0 // 列表循环或手动切换时回绕
	}
	return c.queue[next], nil
}

// replaySame 单曲循环时重新加载当前曲目。
func (c *Coordinator) replaySame() error {
	c.mu.Lock()
	id := c.current
	c.mu.Unlock()
	_, ok := c.lib.PathOf(id)
	if !ok {
		return ErrTrackNotFound
	}
	if _, err := c.ipc("seek", 0, "absolute"); err != nil {
		return err
	}
	if _, err := c.ipc("set_property", "pause", false); err != nil {
		return err
	}
	c.mu.Lock()
	c.position = 0
	c.posAt = time.Now()
	c.state = StatePlaying
	c.mu.Unlock()
	c.pushState()
	return nil
}

// Prev 上一首：播放中超过 3 秒时先回到曲目开头。
func (c *Coordinator) Prev() error {
	c.mu.Lock()
	pos, st := c.currentPositionLocked(), c.state
	c.mu.Unlock()
	if st == StatePlaying && pos > 3 {
		return c.Seek(0)
	}
	id, err := c.pickNext(false)
	if err != nil || id == "" {
		return err
	}
	// pickNext 在随机模式下仍会跳曲；手动上一首取队列前一项
	if c.shuffle {
		c.mu.Lock()
		at := -1
		for i, x := range c.queue {
			if x == c.current {
				at = i
			}
		}
		if at >= 0 {
			id = c.queue[(at-1+len(c.queue))%len(c.queue)]
		}
		c.mu.Unlock()
	}
	return c.Play(id)
}

// SetVolume 设置 0–100 的播放器音量。
func (c *Coordinator) SetVolume(v int) error {
	v = min(max(v, 0), 100)
	if _, err := c.ipc("set_property", "volume", float64(v)); err != nil {
		return err
	}
	c.mu.Lock()
	c.volume, c.muted = v, v == 0
	c.mu.Unlock()
	c.saveUserState()
	c.pushState()
	return nil
}

// SetMuted 静音切换；取消静音时恢复上次音量。
func (c *Coordinator) SetMuted(muted bool) error {
	if muted {
		c.mu.Lock()
		c.prevVol = c.volume
		c.mu.Unlock()
		return c.SetVolume(0)
	}
	c.mu.Lock()
	v := c.prevVol
	c.mu.Unlock()
	if v <= 0 {
		v = 65
	}
	return c.SetVolume(v)
}

// SetMode 设置循环模式与随机开关。
func (c *Coordinator) SetMode(mode Mode, shuffle bool) error {
	switch mode {
	case ModeOrder, ModeRepeatAll, ModeRepeatOne:
	default:
		return fmt.Errorf("未知播放模式 %q", mode)
	}
	c.mu.Lock()
	c.mode, c.shuffle = mode, shuffle
	c.mu.Unlock()
	c.saveUserState()
	c.pushState()
	return nil
}

// SetQueue 整体替换队列。
func (c *Coordinator) SetQueue(ids []string) error {
	valid := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		if _, ok := c.lib.TrackOf(id); !ok || seen[id] {
			continue
		}
		seen[id] = true
		valid = append(valid, id)
	}
	c.mu.Lock()
	c.queue = valid
	c.queueInit = true
	c.mu.Unlock()
	c.saveUserState()
	c.pushState()
	return nil
}

// Queue 返回队列副本。
func (c *Coordinator) Queue() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.queue...)
}

// SetFavorite 设置收藏。
func (c *Coordinator) SetFavorite(id string, fav bool) error {
	if !c.lib.SetFavorite(id, fav) {
		return ErrTrackNotFound
	}
	c.saveUserState()
	c.pushState()
	return nil
}

// SetAutoResume 设置切换音箱成功后是否自动续播。
func (c *Coordinator) SetAutoResume(on bool) {
	c.mu.Lock()
	c.resume = on
	c.mu.Unlock()
	c.saveUserState()
	c.pushState()
}

// RescanLibrary 触发曲库重新扫描。
func (c *Coordinator) RescanLibrary() {
	c.lib.TriggerRescan()
	c.pushState()
}

// ---------- mpv 回调 ----------

// onMPVReady 在 mpv（重）启后重新订阅属性并恢复音量与输出映射。
func (c *Coordinator) onMPVReady(conn *mpv.IPC, gen int) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	// 属性订阅（id 与属性一一对应）
	for i, name := range []string{"pause", "duration", "volume"} {
		_, _ = conn.Command(ctx, "observe_property", 10+i, name)
	}
	_, _ = conn.Command(ctx, "set_property", "volume", float64(c.volumeValue()))
	// 恢复输出映射；设备尚未就绪时保持静音占位，绝不回落到默认输出
	c.mu.Lock()
	out := c.outDevice
	c.mu.Unlock()
	if out != "" {
		_, _ = conn.Command(ctx, "set_property", "audio-device", out)
	}
	c.mu.Lock()
	c.loaded = ""
	if c.state == StatePlaying {
		c.state = StatePaused // 按《评审稿》：mpv 崩溃后等待用户恢复播放
	}
	c.mu.Unlock()
	c.pushState()
	c.notice("播放引擎已恢复，请手动继续播放")
}

// onMPVDead 在 mpv 意外退出后暂停状态机，等待重启。
func (c *Coordinator) onMPVDead() {
	c.mu.Lock()
	if c.state == StatePlaying {
		c.position = c.currentPositionLocked()
		c.state = StatePaused
	}
	c.loaded = ""
	c.loading = ""
	c.mu.Unlock()
	c.pushState()
}

// onMPVEvent 处理 mpv 推送的事件。
func (c *Coordinator) onMPVEvent(evt mpv.Event) {
	switch evt.Name {
	case "property-change":
		var data any
		_ = json.Unmarshal(evt.Data, &data)
		switch evt.ID {
		case 11: // duration
			if v, ok := data.(float64); ok {
				c.mu.Lock()
				c.duration = v
				c.mu.Unlock()
			}
		}
	case "end-file":
		switch evt.Reason {
		case "eof":
			c.mu.Lock()
			finished := c.current
			c.mu.Unlock()
			_ = c.advanceEnded(finished)
		case "error", "unknown-format", "not-found":
			c.mu.Lock()
			c.state = StateStopped
			c.loading = ""
			c.mu.Unlock()
			c.pushState()
			c.notice("曲目播放出错（" + evt.FileErr + "），已停止")
		case "stop", "redirect", "quit":
			// loadfile replace / stop / 退出时产生；交给 idle-active 或后续 loadfile 收敛状态
		}
	case "file-loaded":
		c.mu.Lock()
		if c.loading != "" {
			c.loaded = c.loading
			c.loading = ""
			if c.state == StateStopped {
				c.state = StatePlaying
				c.posAt = time.Now()
			}
		}
		c.mu.Unlock()
		c.pushState()
	case "idle-active":
		// 播放器进入空闲：文件已卸载。等待用户恢复，不自动换曲。
		c.mu.Lock()
		if c.loading != "" {
			// 新曲目正在加载，这是上一首残留的过期通知
			c.mu.Unlock()
			return
		}
		c.loaded = ""
		if c.state != StateStopped {
			c.state = StateStopped
			c.position = 0
		}
		c.mu.Unlock()
		c.pushState()
	}
}

// advanceEnded 处理曲目自然结束后的推进。
func (c *Coordinator) advanceEnded(finished string) error {
	c.mu.Lock()
	mode := c.mode
	c.mu.Unlock()
	id, err := c.pickNext(true)
	if err != nil {
		return err
	}
	if id == "" {
		return c.Stop() // 顺序播放播完队列
	}
	if id == finished && mode == ModeRepeatOne {
		return c.replaySame()
	}
	return c.Play(id)
}

// positionTicker 播放时周期性向 mpv 校对进度并推送状态。
func (c *Coordinator) positionTicker() {
	t := time.NewTicker(900 * time.Millisecond)
	defer t.Stop()
	for range t.C {
		c.mu.Lock()
		playing, loaded := c.state == StatePlaying, c.loaded
		c.mu.Unlock()
		if !playing || loaded == "" {
			continue
		}
		raw, err := c.ipc("get_property", "time-pos")
		if err != nil {
			continue
		}
		var pos float64
		if json.Unmarshal(raw, &pos) == nil && pos >= 0 {
			c.mu.Lock()
			c.position = pos
			c.posAt = time.Now()
			c.mu.Unlock()
			c.pushState()
		}
	}
}

// volumeValue 读取音量（带锁）。
func (c *Coordinator) volumeValue() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.volume
}
