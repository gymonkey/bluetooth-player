package core

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"soundisle/internal/audio"
	"soundisle/internal/bt"
	"soundisle/internal/config"
	"soundisle/internal/library"
	"soundisle/internal/mpv"
)

// buildFakeMPV 编译 cmd/fakempv，返回可执行文件路径。由 Manager 负责启动（参数固定），
// 虚拟时长经 FAKEMPV_DURATION 环境变量注入。
func buildFakeMPV(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "fakempv")
	build := exec.Command("go", "build", "-buildvcs=false", "-o", bin, "./cmd/fakempv")
	build.Dir = projectRoot(t)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("编译 fakempv 失败: %v\n%s", err, out)
	}
	return bin
}

func projectRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(wd, "../..")
}

// newTestCore 组装一套带模拟蓝牙与 fakempv 的协调器。
func newTestCore(t *testing.T) *Coordinator {
	t.Helper()
	root := projectRoot(t)
	stateDir := t.TempDir()
	// macOS 的 Unix 套接字路径上限约 104 字节，t.TempDir() 含测试名常超限，
	// 套接字单独放短目录（/tmp/si-XXXX）
	sockDir, err := os.MkdirTemp("/tmp", "si-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	socket := filepath.Join(sockDir, "mpv.sock")
	t.Setenv("FAKEMPV_DURATION", "3")
	fakeBin := buildFakeMPV(t)

	cfg := &config.Config{
		MusicDir:          filepath.Join(root, "testdata/music"),
		StateDir:          stateDir,
		MPVSocket:         socket,
		MPVBin:            fakeBin,
		AO:                "pulse",
		Extensions:        []string{"mp3"},
		ScanTimeout:       2 * time.Second,
		OutputWaitTimeout: 6 * time.Second,
		CoverBytes:        1 << 20,
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

	lib := library.New(cfg.MusicDir, cfg.Extensions, nil)

	mpvm := mpv.NewManager(cfg.MPVBin, cfg.MPVSocket, cfg.AO)
	mock := bt.NewMock()
	aud := audio.New(mpvm, log)
	aud.EnableMock(func() []audio.Output {
		out := []audio.Output{{Name: "auto", Description: "默认", Default: true}}
		for _, d := range mock.Devices() {
			if ts, ok := mock.ConnectedSince(d.ID); ok && time.Since(ts) > 400*time.Millisecond {
				out = append(out, audio.Output{Name: "pulse/bluez_sink." + macUnderscore(d.ID) + ".a2dp_sink", Description: d.Name, Bluetooth: true, MACKey: bt.MACKey(d.ID)})
			}
		}
		return out
	})
	pst := LoadPersist(stateDir, log)
	c := New(cfg, lib, mpvm, mock, aud, pst, log)
	t.Cleanup(mpvm.Stop)
	tSnap = c.Snapshot
	t.Cleanup(func() { tSnap = nil })
	lib.TriggerRescan() // 与真实启动顺序一致：协调器就绪后再扫描
	waitFor(t, func() bool { return len(c.Queue()) == 4 }, "曲库扫描")
	return c
}

func macUnderscore(mac string) string {
	out := []byte(mac)
	for i := range out {
		if out[i] == ':' {
			out[i] = '_'
		}
	}
	return string(out)
}

func waitFor(t *testing.T, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	if snap := tSnap; snap != nil {
		p := snap().Player
		t.Logf("超时时状态: state=%s track=%v pos=%.1f loading=%v", p.State, p.Track, p.PositionSec, p.TrackID)
	}
	t.Fatalf("等待 %s 超时", what)
}

// tSnap 由测试注入，仅用于超时诊断。
var tSnap func() Snapshot

func TestSelectDeviceAndPlay(t *testing.T) {
	c := newTestCore(t)

	if err := c.Play(""); err != ErrDeviceNeeded {
		t.Fatalf("未连接设备时播放应被拒绝，实际 %v", err)
	}
	if err := c.SelectDevice("5C:EB:68:11:22:33"); err != nil {
		t.Fatalf("选择设备失败: %v", err)
	}
	waitFor(t, func() bool { return c.Snapshot().Device != nil && c.Snapshot().Device.State == DevReady }, "输出就绪")

	if err := c.Play(""); err != nil {
		t.Fatalf("就绪后播放失败: %v", err)
	}
	waitFor(t, func() bool { return c.Snapshot().Player.State == StatePlaying }, "进入播放")

	// fakempv 虚拟时长 3 秒；repeat-all 下应自动切到下一首并保持播放
	_ = c.SetMode(ModeRepeatAll, false)
	waitFor(t, func() bool {
		p := c.Snapshot().Player
		return p.Track != nil && p.Track.Title != "Golden Hour" && p.State == StatePlaying
	}, "EOF 自动续播")

	if err := c.Pause(); err != nil {
		t.Fatalf("暂停失败: %v", err)
	}
	if st := c.Snapshot().Player.State; st != StatePaused {
		t.Fatalf("暂停后状态应为 paused，实际 %s", st)
	}

	// 断开设备：保持暂停并清除设备
	if err := c.DisconnectDevice("5C:EB:68:11:22:33"); err != nil {
		t.Fatalf("断开失败: %v", err)
	}
	if c.Snapshot().Device != nil {
		t.Fatal("断开后设备应为空")
	}
	if st := c.Snapshot().Player.State; st != StatePaused {
		t.Fatalf("断开后应保持暂停，实际 %s", st)
	}
}

func TestQueueAndFavorites(t *testing.T) {
	c := newTestCore(t)
	lib := c.Library()
	ids := []string{}
	for _, tr := range lib.All() {
		ids = append(ids, tr.ID)
	}
	if err := c.SetQueue(ids[:2]); err != nil {
		t.Fatalf("设置队列失败: %v", err)
	}
	if q := c.Queue(); len(q) != 2 {
		t.Fatalf("队列长度应为 2，实际 %d", len(q))
	}
	id := ids[0]
	if err := c.SetFavorite(id, true); err != nil {
		t.Fatalf("收藏失败: %v", err)
	}
	if tr, _ := lib.TrackOf(id); !tr.Favorite {
		t.Fatal("收藏未生效")
	}
	if err := c.SetQueue([]string{"t_missing"}); err != nil {
		t.Fatalf("含未知 ID 的队列应被容忍: %v", err)
	}
	if q := c.Queue(); len(q) != 0 {
		t.Fatalf("无效 ID 应被过滤，实际 %v", q)
	}
}

func TestVolumeAndMode(t *testing.T) {
	c := newTestCore(t)
	if err := c.SetVolume(30); err != nil {
		t.Fatalf("设置音量失败: %v", err)
	}
	if v := c.Snapshot().Player.Volume; v != 30 {
		t.Fatalf("音量应为 30，实际 %d", v)
	}
	if err := c.SetMode(ModeRepeatOne, true); err != nil {
		t.Fatalf("设置模式失败: %v", err)
	}
	p := c.Snapshot().Player
	if p.Mode != ModeRepeatOne || !p.Shuffle {
		t.Fatalf("模式设置未生效: %+v", p)
	}
	_ = context.Background()
}

// 从音乐库点播队列外的曲目：队列应以曲库顺序重建，播完接着播下一首而不是跳回首曲。
func TestPlayOutsideQueueAdvancesInOrder(t *testing.T) {
	c := newTestCore(t)
	lib := c.Library()
	all := lib.All()
	if len(all) != 4 {
		t.Fatalf("测试曲库应为 4 首，实际 %d", len(all))
	}
	if err := c.SelectDevice("5C:EB:68:11:22:33"); err != nil {
		t.Fatalf("选择设备失败: %v", err)
	}
	waitFor(t, func() bool { return c.Snapshot().Device != nil && c.Snapshot().Device.State == DevReady }, "输出就绪")

	// 把队列换成只有前两首（模拟旧的 3 首测试队列与曲库不一致）
	if err := c.SetQueue([]string{all[0].ID, all[1].ID}); err != nil {
		t.Fatalf("设置队列失败: %v", err)
	}
	// 点播队列外的第 3 首
	if err := c.Play(all[2].ID); err != nil {
		t.Fatalf("播放失败: %v", err)
	}
	if q := c.Queue(); len(q) != len(all) {
		t.Fatalf("点播队列外曲目后队列应重建为全库 %d 首，实际 %d 首", len(all), len(q))
	}
	// fakempv 3 秒后 EOF，顺序模式应推进到曲库的下一首（第 4 首）
	waitFor(t, func() bool {
		p := c.Snapshot().Player
		return p.Track != nil && p.Track.ID == all[3].ID && p.State == StatePlaying
	}, "顺序推进到下一首")
}

// 点播曲目不在队列且不在曲库：拒绝。
func TestPlayUnknownTrack(t *testing.T) {
	c := newTestCore(t)
	if err := c.SelectDevice("5C:EB:68:11:22:33"); err != nil {
		t.Fatalf("选择设备失败: %v", err)
	}
	waitFor(t, func() bool { return c.Snapshot().Device != nil && c.Snapshot().Device.State == DevReady }, "输出就绪")
	if err := c.Play("t_nonexistent"); err != ErrTrackNotFound {
		t.Fatalf("未知曲目应返回 ErrTrackNotFound，实际 %v", err)
	}
}
