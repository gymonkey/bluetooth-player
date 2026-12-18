// Package audio 枚举音频输出并按蓝牙地址关联 A2DP 输出。
// 真实输出来自 mpv 的 audio-device-list（经 pipewire-pulse）；
// 模拟模式供无音频栈的环境联调。
package audio

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"soundisle/internal/bt"
	"soundisle/internal/mpv"
)

// Output 是一个可选的音频输出。
type Output struct {
	Name        string `json:"name"` // mpv 的 audio-device 值
	Description string `json:"description"`
	MACKey      string `json:"macKey,omitempty"` // 归一化蓝牙地址；非蓝牙输出为空
	Bluetooth   bool   `json:"bluetooth"`
	Default     bool   `json:"default"` // 系统默认输出（auto）
}

// Manager 查询音频输出。
type Manager struct {
	mpv *mpv.Manager
	log *slog.Logger

	mockOnce sync.Once
	mockFn   func() []Output

	cacheMu   sync.Mutex
	cacheList []Output
	cacheAt   time.Time
}

// New 创建管理器。
func New(m *mpv.Manager, logger *slog.Logger) *Manager {
	return &Manager{mpv: m, log: logger}
}

// EnableMock 启用模拟输出源（配合 bt.Mock）。
func (m *Manager) EnableMock(fn func() []Output) {
	m.mockOnce.Do(func() {
		m.mockFn = fn
	})
}

// List 返回当前全部输出（结果缓存 2 秒）。
func (m *Manager) List(ctx context.Context) []Output {
	m.cacheMu.Lock()
	if time.Since(m.cacheAt) < 2*time.Second {
		out := m.cacheList
		m.cacheMu.Unlock()
		return out
	}
	m.cacheMu.Unlock()

	list := m.probe(ctx)

	m.cacheMu.Lock()
	m.cacheList = list
	m.cacheAt = time.Now()
	m.cacheMu.Unlock()
	return list
}

func (m *Manager) probe(ctx context.Context) []Output {
	if m.mockFn != nil {
		return m.mockFn()
	}
	devs, err := m.mpv.AudioDeviceList(ctx)
	if err != nil {
		m.log.Debug("枚举音频输出失败", "err", err)
		return nil
	}
	var out []Output
	for _, d := range devs {
		switch d.Name {
		case "auto":
			out = append(out, Output{Name: d.Name, Description: "系统默认输出", Default: true})
		case "null":
			// 内部静音占位，不对用户展示
		default:
			o := Output{Name: d.Name, Description: d.Description}
			if key, btDev := parseBluetoothName(d.Name); btDev {
				o.Bluetooth, o.MACKey = true, key
			}
			out = append(out, o)
		}
	}
	return out
}

// parseBluetoothName 从 pulse/pipewire 输出名中提取归一化蓝牙地址。
// 不同版本格式不同，例：
//
//	pulse/bluez_sink.5C_EB_68_11_22_33.a2dp_sink
//	bluez_output.5c_eb_68_11_22_33.1
//	pulse/bluez_output.1C:3B:01:73:2C:02   （PipeWire 1.x：冒号分隔、无后缀）
func parseBluetoothName(name string) (string, bool) {
	for _, prefix := range []string{"bluez_sink.", "bluez_output."} {
		i := strings.Index(name, prefix)
		if i < 0 {
			continue
		}
		rest := name[i+len(prefix):]
		if dot := strings.IndexByte(rest, '.'); dot >= 0 {
			rest = rest[:dot]
		}
		mac := strings.ToUpper(strings.ReplaceAll(rest, "_", ":"))
		if bt.IsBluetoothMAC(mac) {
			return bt.MACKey(mac), true
		}
	}
	return "", false
}

// FindByKey 按归一化 MAC 查找输出。
func (m *Manager) FindByKey(ctx context.Context, macKey string) *Output {
	if macKey == "" {
		return nil
	}
	for _, o := range m.List(ctx) {
		if o.Bluetooth && o.MACKey == macKey {
			return &o
		}
	}
	return nil
}

// EnsureFullVolume 把所选输出在音频服务侧设为 100%（模拟模式跳过）。
// 蓝牙音箱新连接时音频服务默认只给约 40%，这里统一拉满，
// 之后音量只由播放器（网页滑块）控制。
func (m *Manager) EnsureFullVolume(name string) error {
	if m.mockFn != nil {
		return nil
	}
	return SinkFullVolume("", name)
}

// ErrOutputNotFound 表示指定时限内未见对应输出。
var ErrOutputNotFound = fmt.Errorf("音频输出尚未就绪")

// WaitByKey 轮询等待某蓝牙地址的输出出现（连接成功后音频服务需要数秒注册 sink）。
func (m *Manager) WaitByKey(ctx context.Context, macKey string, timeout time.Duration) (*Output, error) {
	deadline := time.Now().Add(timeout)
	for {
		m.cacheMu.Lock()
		m.cacheAt = time.Time{} // 等待期间绕过缓存，及时感知新输出
		m.cacheMu.Unlock()
		if o := m.FindByKey(ctx, macKey); o != nil {
			return o, nil
		}
		if time.Now().After(deadline) {
			return nil, ErrOutputNotFound
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(700 * time.Millisecond):
		}
	}
}
