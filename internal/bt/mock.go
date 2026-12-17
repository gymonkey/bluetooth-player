package bt

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Mock 模拟若干蓝牙音箱，便于在无 BlueZ 的机器上联调界面与协调逻辑。
// 通过 -bluetooth=mock 启用，仅限开发使用。
type Mock struct {
	mu       sync.Mutex
	devices  []*Device
	visible  map[string]bool // 未配对设备扫描后才出现
	connAt   map[string]time.Time
	onChange func()
}

// NewMock 创建模拟管理器，内置两台已配对与两台待扫描设备。
func NewMock() *Mock {
	m := &Mock{
		devices: []*Device{
			{ID: "5C:EB:68:11:22:33", Name: "Marshall Stanmore III", Adapter: "mock0", Paired: true, Trusted: true},
			{ID: "94:20:53:AA:BB:44", Name: "JBL Flip 6", Adapter: "mock0", Paired: true, Trusted: true},
			{ID: "04:5D:4B:77:88:55", Name: "Bose SoundLink Flex", Adapter: "mock0"},
			{ID: "30:21:34:99:AA:66", Name: "Sony WH-1000XM5", Adapter: "mock0"},
		},
		visible: map[string]bool{"5C:EB:68:11:22:33": true, "94:20:53:AA:BB:44": true},
		connAt:  map[string]time.Time{},
	}
	return m
}

// ConnectedSince 返回设备连接时刻；音频模拟用它决定输出是否就绪。
func (m *Mock) ConnectedSince(id string) (time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.connAt[id]
	return t, ok
}

func (m *Mock) Available() bool    { return true }
func (m *Mock) Reason() string     { return "" }
func (m *Mock) Stop()              {}
func (m *Mock) OnChange(cb func()) { m.mu.Lock(); m.onChange = cb; m.mu.Unlock() }

func (m *Mock) notify() {
	m.mu.Lock()
	cb := m.onChange
	m.mu.Unlock()
	if cb != nil {
		go cb()
	}
}

func (m *Mock) Devices() []Device {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Device
	for _, d := range m.devices {
		if m.visible[d.ID] {
			out = append(out, *d)
		}
	}
	sortDevices(out)
	return out
}

func (m *Mock) Scan(ctx context.Context) error {
	m.notify() // 让界面立即看到“扫描中”
	select {
	case <-ctx.Done():
	case <-time.After(1300 * time.Millisecond):
	}
	m.mu.Lock()
	for _, d := range m.devices {
		m.visible[d.ID] = true
	}
	m.mu.Unlock()
	m.notify()
	return nil
}

func (m *Mock) find(id string) *Device {
	for _, d := range m.devices {
		if d.ID == id {
			return d
		}
	}
	return nil
}

func (m *Mock) Pair(ctx context.Context, id string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(750 * time.Millisecond):
	}
	m.mu.Lock()
	d := m.find(id)
	if d == nil {
		m.mu.Unlock()
		return fmt.Errorf("未找到设备 %s", id)
	}
	d.Paired, d.Trusted, m.visible[id] = true, true, true
	m.mu.Unlock()
	m.notify()
	return nil
}

func (m *Mock) Connect(ctx context.Context, id string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(800 * time.Millisecond):
	}
	m.mu.Lock()
	d := m.find(id)
	if d == nil {
		m.mu.Unlock()
		return fmt.Errorf("未找到设备 %s", id)
	}
	d.Connected = true
	m.connAt[id] = time.Now()
	m.mu.Unlock()
	m.notify()
	return nil
}

func (m *Mock) Disconnect(ctx context.Context, id string) error {
	m.mu.Lock()
	d := m.find(id)
	if d != nil {
		d.Connected = false
		delete(m.connAt, id)
	}
	m.mu.Unlock()
	m.notify()
	return nil
}
