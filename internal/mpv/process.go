package mpv

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// State 描述 mpv 进程状态。
type State string

const (
	StateStopped   State = "stopped"
	StateStarting  State = "starting"
	StateRunning   State = "running"
	StateRestartig State = "restarting"
	StateFailed    State = "failed"
)

// Manager 启动、监督并回收一个常驻 mpv 进程。
type Manager struct {
	bin    string
	socket string
	ao     string

	mu      sync.Mutex
	cmd     *exec.Cmd
	ipc     *IPC
	state   State
	gen     int // 进程代次，防止旧进程的延迟结果覆盖新一轮
	closing bool

	OnEvent func(Event) // mpv 事件（含 property-change / file-loaded / end-file）
	OnDead  func()      // 进程意外退出后回调（含将重启与最终失败两种情况）
	OnReady func(ipc *IPC, gen int)
	OnState func(State)

	failures int
}

// NewManager 创建管理器；调用 Start 才会拉起进程。
func NewManager(bin, socket, ao string) *Manager {
	return &Manager{bin: bin, socket: socket, ao: ao, state: StateStopped}
}

// State 返回当前进程状态。
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// IPC 返回当前 IPC 连接（未运行时为 nil）。
func (m *Manager) IPC() *IPC {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ipc
}

// Generation 返回当前进程代次；协调器用它忽略过期回调。
func (m *Manager) Generation() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gen
}

// Start 拉起 mpv 并进入监督循环。重复调用无副作用。
func (m *Manager) Start() error {
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return fmt.Errorf("管理器已关闭")
	}
	if m.cmd != nil {
		m.mu.Unlock()
		return nil
	}
	m.gen++
	gen := m.gen
	m.failures = 0
	m.mu.Unlock()

	if err := m.launch(gen); err != nil {
		m.setState(StateFailed)
		return err
	}
	go m.supervise(gen)
	return nil
}

func (m *Manager) launch(gen int) error {
	dir := filepath.Dir(m.socket)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建 IPC 目录失败: %w", err)
	}
	_ = os.Remove(m.socket) // 清理上次异常退出遗留的套接字

	args := []string{
		"--no-config", "--idle=yes", "--no-terminal", "--no-video",
		"--audio-display=no", "--ao=" + m.ao, "--input-ipc-server=" + m.socket,
	}
	cmd := exec.Command(m.bin, args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 mpv 失败: %w", err)
	}
	m.mu.Lock()
	m.cmd = cmd
	m.state = StateStarting
	m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	ipc, err := Dial(ctx, m.socket, 10*time.Second)
	if err != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		m.mu.Lock()
		m.cmd = nil
		m.mu.Unlock()
		return err
	}
	if err := ipc.Ping(ctx); err != nil {
		ipc.Close()
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		m.mu.Lock()
		m.cmd = nil
		m.mu.Unlock()
		return fmt.Errorf("mpv IPC 无应答: %w", err)
	}

	go func(g int, conn *IPC) {
		ch, unsub := conn.Subscribe()
		for evt := range ch {
			if m.Generation() != g {
				continue
			}
			if m.OnEvent != nil {
				m.OnEvent(evt)
			}
		}
		_ = unsub
	}(gen, ipc)

	m.mu.Lock()
	m.ipc = ipc
	m.state = StateRunning
	m.mu.Unlock()
	if m.OnReady != nil {
		go m.OnReady(ipc, gen)
	}
	return nil
}

// supervise 等待进程退出，并按退避策略重启。
func (m *Manager) supervise(gen int) {
	for {
		m.mu.Lock()
		cmd := m.cmd
		m.mu.Unlock()
		if cmd == nil {
			return
		}
		_ = cmd.Wait()
		m.mu.Lock()
		if m.closing || m.gen != gen {
			m.mu.Unlock()
			return
		}
		m.ipc = nil
		m.cmd = nil
		m.mu.Unlock()

		if m.OnDead != nil {
			m.OnDead()
		}
		restarted := false
		for m.failures < 5 {
			m.failures++
			m.setState(StateRestartig)
			backoff := min(time.Duration(1<<(m.failures-1))*time.Second, 30*time.Second)
			time.Sleep(backoff)
			if m.Generation() != gen {
				return
			}
			if err := m.launch(gen); err == nil {
				restarted = true
				break
			}
		}
		if !restarted {
			m.setState(StateFailed)
			return
		}
	}
}

// Stop 发送 quit 并回收进程。
func (m *Manager) Stop() {
	m.mu.Lock()
	m.closing = true
	m.gen++
	ipc := m.ipc
	cmd := m.cmd
	m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if ipc != nil {
		_, _ = ipc.Command(ctx, "quit")
		ipc.Close()
	}
	if cmd != nil && cmd.Process != nil {
		done := make(chan struct{})
		go func() { _, _ = cmd.Process.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Signal(syscall.SIGKILL)
			<-done
		}
	}
	m.mu.Lock()
	m.ipc = nil
	m.cmd = nil
	m.state = StateStopped
	m.mu.Unlock()
}

func (m *Manager) setState(s State) {
	m.mu.Lock()
	changed := m.state != s
	m.state = s
	m.mu.Unlock()
	if changed && m.OnState != nil {
		m.OnState(s)
	}
}

// AudioDevice 是 audio-device-list 中的一项。
type AudioDevice struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// AudioDeviceList 枚举 mpv 可选的音频输出。
func (m *Manager) AudioDeviceList(ctx context.Context) ([]AudioDevice, error) {
	ipc := m.IPC()
	if ipc == nil {
		return nil, fmt.Errorf("mpv 未运行")
	}
	raw, err := ipc.Command(ctx, "get_property", "audio-device-list")
	if err != nil {
		return nil, err
	}
	var list []AudioDevice
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	return list, nil
}
