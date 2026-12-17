// SoundIsle 声屿：蓝牙音乐控制台服务端。
//
// 用法示例：
//
//	soundisle -music /srv/music -addr 0.0.0.0:8410
//	soundisle -bluetooth mock -music ./testdata/music   # 开发模拟
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"soundisle/internal/audio"
	"soundisle/internal/bt"
	"soundisle/internal/config"
	"soundisle/internal/core"
	"soundisle/internal/library"
	"soundisle/internal/mpv"
	"soundisle/internal/web"
)

func main() {
	logger := newLogger()
	cfg, err := config.FromEnv()
	if err != nil {
		logger.Error("配置错误", "err", err)
		os.Exit(2)
	}
	if err := os.MkdirAll(cfg.StateDir, 0o755); err != nil {
		logger.Error("无法创建状态目录", "dir", cfg.StateDir, "err", err)
		os.Exit(1)
	}

	lib := library.New(cfg.MusicDir, cfg.Extensions, nil)
	mpvm := mpv.NewManager(cfg.MPVBin, cfg.MPVSocket, cfg.AO)

	var btMgr bt.Manager
	if cfg.Bluetooth == "mock" {
		logger.Warn("使用模拟蓝牙（仅供开发联调，不代表真实设备）")
		btMgr = bt.NewMock()
	} else {
		btMgr = bt.NewBlueZ(logger)
		if !btMgr.Available() {
			logger.Warn(btMgr.Reason())
		}
	}

	aud := audio.New(mpvm, logger)
	if mock, ok := btMgr.(*bt.Mock); ok {
		aud.EnableMock(func() []audio.Output { return mockOutputs(mock) })
	}

	pst := core.LoadPersist(cfg.StateDir, logger)
	coord := core.New(cfg, lib, mpvm, btMgr, aud, pst, logger)
	lib.TriggerRescan()

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           web.NewServer(coord, cfg.Token, cfg.AllowedOrigins, logger),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		logger.Info("SoundIsle 已启动", "addr", "http://"+cfg.Addr, "config", cfg.String())
		if cfg.Token == "" {
			logger.Warn("未设置访问令牌，接口对本机与局域网开放；受信网络外部署请使用 -token")
		}
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP 服务退出", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	logger.Info("正在关闭…")
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	mpvm.Stop()
	btMgr.Stop()
	pst.Close()
	logger.Info("已退出")
}

func newLogger() *slog.Logger {
	level := slog.LevelInfo
	if os.Getenv("SOUNDISLE_DEBUG") != "" {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
}

// mockOutputs 根据模拟设备合成音频输出：连接 1.2 秒后 sink “出现”，模拟等待音频输出的过程。
func mockOutputs(m *bt.Mock) []audio.Output {
	out := []audio.Output{{Name: "auto", Description: "系统默认输出", Default: true}}
	now := time.Now()
	for _, d := range m.Devices() {
		if t, ok := m.ConnectedSince(d.ID); ok && now.Sub(t) > 1200*time.Millisecond {
			out = append(out, audio.Output{
				Name:        "pulse/bluez_sink." + strings.ReplaceAll(d.ID, ":", "_") + ".a2dp_sink",
				Description: d.Name,
				Bluetooth:   true,
				MACKey:      bt.MACKey(d.ID),
			})
		}
	}
	return out
}
