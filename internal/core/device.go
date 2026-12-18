package core

import (
	"context"
	"errors"
	"time"

	"soundisle/internal/bt"
)

// SelectDevice 选择输出音箱：必要时配对，连接并等待音频输出就绪。
// 立即返回 202 语义；进度与结果经状态推送送达。
func (c *Coordinator) SelectDevice(id string) error {
	dev := c.findDevice(id)
	if dev == nil {
		return ErrDeviceUnknown
	}
	c.mu.Lock()
	switch c.devState {
	case DevPairing, DevConnecting, DevWaiting:
		c.mu.Unlock()
		return ErrBusy
	}
	wasPlaying := c.state == StatePlaying
	if wasPlaying {
		c.position = c.currentPositionLocked()
		c.state = StatePaused
	}
	c.devID, c.devName = dev.ID, dev.Name
	c.gen++
	c.devState = DevConnecting
	c.devMsg = "正在连接蓝牙…"
	c.devErr = ""
	c.mu.Unlock()
	_, _ = c.ipc("set_property", "pause", true) // 尽快静音，避免切换期间误播
	c.saveUserState()
	c.pushState()

	go c.connectFlow(dev.ID, wasPlaying && c.resume)
	return nil
}

// connectFlow 执行连接全流程；resume 决定就绪后是否续播。
func (c *Coordinator) connectFlow(id string, resume bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	fail := func(err error) {
		if !c.switchCurrent(id) {
			return
		}
		c.mu.Lock()
		c.devState = DevError
		c.devMsg = ""
		c.devErr = err.Error()
		c.mu.Unlock()
		c.pushState()
	}

	setStage := func(state DeviceState, msg string) {
		if !c.switchCurrent(id) {
			return
		}
		c.mu.Lock()
		c.devState, c.devMsg = state, msg
		c.mu.Unlock()
		c.pushState()
	}

	dev := c.findDevice(id)
	if dev == nil {
		fail(ErrDeviceUnknown)
		return
	}

	if !dev.Paired {
		setStage(DevPairing, "正在配对…")
		if err := c.bt.Pair(ctx, id); err != nil {
			fail(err)
			return
		}
	}

	setStage(DevConnecting, "正在连接蓝牙…")
	if err := c.bt.Connect(ctx, id); err != nil {
		fail(err)
		return
	}
	if !c.switchCurrent(id) {
		return
	}

	setStage(DevWaiting, "蓝牙已连接，正在准备音频输出…")
	out, err := c.aud.WaitByKey(ctx, bt.MACKey(id), c.cfg.OutputWaitTimeout)
	if err != nil {
		fail(errors.New("音频输出未能就绪，请确认音箱已进入蓝牙输入模式后重试"))
		return
	}
	if !c.switchCurrent(id) {
		return
	}

	if _, err := c.ipc("set_property", "audio-device", out.Name); err != nil {
		fail(errors.New("无法把播放器输出指向该音箱"))
		return
	}
	// 新连接的蓝牙音箱在音频服务侧默认只有约 40% 音量；这里由程序统一拉满，
	// 音量只由播放器（网页滑块）控制，对每台设备都一样
	if err := c.aud.EnsureFullVolume(out.Name); err != nil {
		c.log.Warn("设置输出音量失败", "output", out.Name, "err", err)
	}
	c.mu.Lock()
	c.outDevice = out.Name
	c.devState = DevReady
	c.devMsg = ""
	c.mu.Unlock()
	c.pushState()
	c.notice("已连接 " + c.devName)

	// 仅在切换时正在播放且用户开启自动续播时才继续
	if resume {
		_ = c.Play("")
	}
}

// switchCurrent 报告 gen 对应的选择是否仍是最新选择。
func (c *Coordinator) switchCurrent(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.devID == id
}

// findDevice 在当前设备列表中查找。
func (c *Coordinator) findDevice(id string) *bt.Device {
	for _, d := range c.bt.Devices() {
		if d.ID == id {
			return &d
		}
	}
	return nil
}

// DisconnectDevice 主动断开：保持暂停，清除输出映射，不改用默认输出。
func (c *Coordinator) DisconnectDevice(id string) error {
	c.mu.Lock()
	if c.devID != id {
		c.mu.Unlock()
		return ErrDeviceUnknown
	}
	c.gen++ // 使进行中的连接流程失效
	if c.state == StatePlaying {
		c.position = c.currentPositionLocked()
		c.state = StatePaused
	}
	c.mu.Unlock()
	_, _ = c.ipc("set_property", "pause", true)

	err := c.bt.Disconnect(context.Background(), id)
	c.mu.Lock()
	c.devState = DevIdle
	c.devMsg = ""
	c.devErr = ""
	c.outDevice = ""
	c.devID = ""
	c.mu.Unlock()
	c.saveUserState()
	c.pushState()
	c.notice("设备已断开，播放已暂停")
	return err
}

// PairDevice 单独发起配对（结果经设备列表推送）；返回设备是否存在。
func (c *Coordinator) PairDevice(id string) bool {
	dev := c.findDevice(id)
	if dev == nil {
		return false
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
		defer cancel()
		if err := c.bt.Pair(ctx, id); err != nil {
			c.notice("配对失败：" + err.Error())
		}
	}()
	return true
}

// Scan 限时扫描蓝牙设备。
func (c *Coordinator) Scan(ctx context.Context) error {
	c.mu.Lock()
	if c.scanning {
		c.mu.Unlock()
		return ErrBusy
	}
	c.scanning = true
	c.mu.Unlock()
	c.pushState()

	scanCtx, cancel := context.WithTimeout(ctx, c.cfg.ScanTimeout)
	defer cancel()
	err := c.bt.Scan(scanCtx)

	c.mu.Lock()
	c.scanning = false
	c.mu.Unlock()
	c.pushState()
	return err
}

// onBTChange 响应蓝牙子系统变化：刷新设备缓存，处理意外掉线与重连。
func (c *Coordinator) onBTChange() {
	devs := c.bt.Devices()

	c.mu.Lock()
	id := c.devID
	state := c.devState
	c.mu.Unlock()
	if id == "" {
		c.pushState()
		return
	}
	var cur *bt.Device
	for i, d := range devs {
		if d.ID == id {
			cur = &devs[i]
			break
		}
	}

	lost := false
	reconnected := false
	c.mu.Lock()
	switch {
	case cur == nil:
		if state == DevReady || state == DevLost {
			c.pauseAndMarkLostLocked()
			lost = true
		}
	case !cur.Connected && (state == DevReady || state == DevWaiting):
		c.pauseAndMarkLostLocked()
		lost = true
	case cur.Connected && state == DevLost:
		c.devState = DevWaiting
		c.devMsg = "蓝牙已连接，正在准备音频输出…"
		c.devErr = ""
		reconnected = true
	}
	c.mu.Unlock()

	switch {
	case lost:
		c.pushState()
		c.notice("音箱已断开连接，播放已暂停")
	case reconnected:
		go c.waitForOutputAfterReconnect(id)
	}
	c.pushState()
}

// pauseAndMarkLostLocked 意外掉线时暂停并保留进度（调用方持锁）。
func (c *Coordinator) pauseAndMarkLostLocked() {
	if c.state == StatePlaying {
		c.position = c.currentPositionLocked()
		c.state = StatePaused
	}
	c.devState = DevLost
	c.devMsg = ""
	c.outDevice = ""
}

func (c *Coordinator) waitForOutputAfterReconnect(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), c.cfg.OutputWaitTimeout)
	defer cancel()
	out, err := c.aud.WaitByKey(ctx, bt.MACKey(id), c.cfg.OutputWaitTimeout)
	if err != nil || !c.switchCurrent(id) {
		return
	}
	if _, err := c.ipc("set_property", "audio-device", out.Name); err != nil {
		return
	}
	if err := c.aud.EnsureFullVolume(out.Name); err != nil {
		c.log.Warn("设置输出音量失败", "output", out.Name, "err", err)
	}
	c.mu.Lock()
	c.outDevice = out.Name
	c.devState = DevReady
	c.devMsg = ""
	c.mu.Unlock()
	c.pushState()
	c.notice("音箱已恢复连接")
}
