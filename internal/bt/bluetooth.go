// Package bt 抽象蓝牙设备管理：真实实现走 BlueZ/D-Bus，另提供开发用模拟实现。
package bt

import "context"

// Device 是一台蓝牙音箱（或耳机）。
type Device struct {
	ID        string `json:"id"` // 蓝牙地址，如 "5C:EB:68:12:34:56"
	Name      string `json:"name"`
	Adapter   string `json:"adapter"`
	Paired    bool   `json:"paired"`
	Trusted   bool   `json:"trusted"`
	Connected bool   `json:"connected"`
	// Path 是 BlueZ 上的原始对象路径（/org/bluez/hci0/dev_XX…），仅内部使用
	Path string `json:"-"`
}

// Manager 抽象设备管理能力。
type Manager interface {
	// Available 返回蓝牙子系统是否可用；不可用时调用其余方法返回错误。
	Available() bool
	// Reason 返回不可用原因。
	Reason() string
	// Devices 返回当前已知设备快照。
	Devices() []Device
	// Scan 限时扫描，完成后设备列表已更新。
	Scan(ctx context.Context) error
	// Pair 发起配对；无人值守时由本地 Agent 自动确认。
	Pair(ctx context.Context, id string) error
	// Connect 连接设备（必要时先置为 Trusted）。
	Connect(ctx context.Context, id string) error
	// Disconnect 断开设备。
	Disconnect(ctx context.Context, id string) error
	// OnChange 注册设备变化回调。
	OnChange(func())
	// Stop 释放资源。
	Stop()
}

// IsBluetoothMAC 判断字符串是否形如 MAC 地址。
func IsBluetoothMAC(s string) bool {
	if len(s) != 17 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i%3 == 2 {
			if c != ':' {
				return false
			}
			continue
		}
		if !isHexDigit(c) {
			return false
		}
	}
	return true
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// MACKey 归一化 MAC，用于音频输出名比对。
func MACKey(mac string) string {
	out := make([]byte, 0, len(mac))
	for _, r := range mac {
		switch {
		case r == ':' || r == '-' || r == '_':
		default:
			if r >= 'A' && r <= 'F' {
				r += 32
			}
			out = append(out, byte(r))
		}
	}
	return string(out)
}
