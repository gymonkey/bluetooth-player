// Package config 汇总命令行与环境变量配置。
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config 为进程级配置，全部字段可在启动时覆盖。
type Config struct {
	// Addr 是 HTTP 监听地址。
	Addr string
	// MusicDir 是音乐库根目录（容器内只读挂载）。
	MusicDir string
	// StateDir 保存队列、收藏等持久化状态与 mpv 套接字。
	StateDir string
	// MPVSocket 是 mpv JSON IPC 的 Unix 套接字路径。
	MPVSocket string
	// MPVBin 是 mpv 可执行文件路径。
	MPVBin string
	// AO 是 mpv 的音频输出驱动，默认 pulse（宿主机由 pipewire-pulse 提供）。
	AO string
	// Token 非空时，API 与 WebSocket 需要携带该令牌。
	Token string
	// Bluetooth 选择蓝牙后端："auto"（默认，BlueZ）或 "mock"（开发模拟）。
	Bluetooth string
	// AllowedOrigins 额外允许的 WebSocket 来源。
	AllowedOrigins []string
	// Extensions 是曲库扫描的文件扩展名（小写、不带点）。
	Extensions []string
	// ScanTimeout 是蓝牙扫描时长。
	ScanTimeout time.Duration
	// OutputWaitTimeout 是连接后等待音频输出出现的时限。
	OutputWaitTimeout time.Duration
	// CoverBytes 限制单曲封面缓存大小。
	CoverBytes int
}

// FromEnv 按优先级合并：命令行标志 > SOUNDISLE_* 环境变量 > 默认值。
func FromEnv() (*Config, error) {
	c := &Config{
		Addr:              env("SOUNDISLE_ADDR", "127.0.0.1:8410"),
		MusicDir:          env("SOUNDISLE_MUSIC", "/srv/music"),
		StateDir:          env("SOUNDISLE_STATE", defaultStateDir()),
		MPVSocket:         env("SOUNDISLE_MPV_SOCKET", ""),
		MPVBin:            env("SOUNDISLE_MPV", "mpv"),
		AO:                env("SOUNDISLE_AO", "pulse"),
		Token:             env("SOUNDISLE_TOKEN", ""),
		Bluetooth:         env("SOUNDISLE_BLUETOOTH", "auto"),
		AllowedOrigins:    splitList(env("SOUNDISLE_ORIGINS", "")),
		Extensions:        splitList(strings.ToLower(env("SOUNDISLE_EXT", "mp3"))),
		ScanTimeout:       16 * time.Second,
		OutputWaitTimeout: 25 * time.Second,
		CoverBytes:        2 << 20,
	}
	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		k, v, hasVal := strings.Cut(args[i], "=")
		if !hasVal && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			i++
			v = args[i]
		}
		switch strings.TrimLeft(k, "-") {
		case "addr":
			c.Addr = v
		case "music":
			c.MusicDir = v
		case "state":
			c.StateDir = v
		case "mpv-socket":
			c.MPVSocket = v
		case "mpv":
			c.MPVBin = v
		case "ao":
			c.AO = v
		case "token":
			c.Token = v
		case "bluetooth":
			if v != "auto" && v != "mock" {
				return nil, fmt.Errorf("-bluetooth 仅支持 auto 或 mock")
			}
			c.Bluetooth = v
		case "origins":
			c.AllowedOrigins = splitList(v)
		case "ext":
			c.Extensions = splitList(strings.ToLower(v))
		default:
			return nil, fmt.Errorf("未知参数 %s（支持 -addr/-music/-state/-mpv-socket/-mpv/-ao/-token/-origins/-ext/-bluetooth=值）", k)
		}
	}
	if !filepath.IsAbs(c.MusicDir) {
		return nil, fmt.Errorf("音乐目录必须是绝对路径: %s", c.MusicDir)
	}
	if c.MPVSocket == "" {
		c.MPVSocket = filepath.Join(c.StateDir, "mpv.sock")
	}
	return c, nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func splitList(s string) []string {
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func defaultStateDir() string {
	if v := os.Getenv("XDG_STATE_HOME"); v != "" {
		return filepath.Join(v, "soundisle")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "/var/lib/soundisle"
	}
	return filepath.Join(home, ".local", "state", "soundisle")
}

// String 便于启动日志输出（隐藏令牌）。
func (c *Config) String() string {
	token := "-"
	if c.Token != "" {
		token = strconv.FormatBool(true)
	}
	return fmt.Sprintf("addr=%s music=%s state=%s mpv=%s socket=%s ao=%s token=%s bluetooth=%s",
		c.Addr, c.MusicDir, c.StateDir, c.MPVBin, c.MPVSocket, c.AO, token, c.Bluetooth)
}
