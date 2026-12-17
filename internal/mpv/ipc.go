// Package mpv 负责与常驻 mpv 进程通过 JSON IPC 通信。
package mpv

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"time"
)

// Response 是 mpv 对命令的应答。
type Response struct {
	Error     string          `json:"error"`
	RequestID int             `json:"request_id"`
	Data      json.RawMessage `json:"data"`
}

// Event 是 mpv 主动推送的事件。不同事件负载字段不同，此处统一捕获：
// property-change 的值在 data，end-file 的结束原因在 reason，属性名在 name。
type Event struct {
	Name     string          `json:"event"`
	ID       int             `json:"id,omitempty"`
	Property string          `json:"name,omitempty"`
	Reason   string          `json:"reason,omitempty"`
	FileErr  string          `json:"file_error,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
}

// IPC 维护一条到 mpv 套接字的命令连接，以及一条共享的事件读取连接。
// mpv 对同一套接字支持并发连接；命令与事件各占一条，互不干扰。
type IPC struct {
	path string

	mu       sync.Mutex
	conn     net.Conn
	nextID   int
	pending  map[int]chan Response
	closed   bool
	wmu      sync.Mutex // 保证单条命令完整写入，避免行交错
	eventsMu sync.Mutex
	evtConn  net.Conn
	subs     map[int]chan Event
	subSeq   int
}

// Dial 连接套接字并启动事件读取。套接字尚未就绪时按重试等待。
func Dial(ctx context.Context, path string, readyTimeout time.Duration) (*IPC, error) {
	deadline := time.Now().Add(readyTimeout)
	for {
		c, err := dialOnce(path)
		if err == nil {
			return c, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("等待 mpv 套接字 %s 超时: %w", path, err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func dialOnce(path string) (*IPC, error) {
	cmdConn, err := net.Dial("unix", path)
	if err != nil {
		return nil, err
	}
	evtConn, err := net.Dial("unix", path)
	if err != nil {
		cmdConn.Close()
		return nil, err
	}
	ipc := &IPC{
		path:    path,
		conn:    cmdConn,
		nextID:  1,
		pending: map[int]chan Response{},
		evtConn: evtConn,
		subs:    map[int]chan Event{},
	}
	go ipc.readCommands()
	go ipc.readEvents()
	return ipc, nil
}

func (i *IPC) readCommands() {
	br := bufio.NewReader(i.conn)
	for {
		line, err := br.ReadBytes('\n')
		if err != nil {
			i.failPending(err)
			return
		}
		var resp Response
		if json.Unmarshal(line, &resp) != nil || resp.RequestID == 0 {
			continue
		}
		i.mu.Lock()
		ch, ok := i.pending[resp.RequestID]
		delete(i.pending, resp.RequestID)
		i.mu.Unlock()
		if ok {
			ch <- resp
		}
	}
}

func (i *IPC) failPending(err error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.closed {
		return
	}
	for id, ch := range i.pending {
		ch <- Response{Error: "connection lost: " + err.Error()}
		delete(i.pending, id)
	}
}

func (i *IPC) readEvents() {
	br := bufio.NewReader(i.evtConn)
	for {
		line, err := br.ReadBytes('\n')
		if err != nil {
			return
		}
		var evt Event
		if json.Unmarshal(line, &evt) != nil || evt.Name == "" {
			continue
		}
		if evt.Name == "log-message" || evt.Name == "client-message" {
			continue
		}
		i.eventsMu.Lock()
		for _, ch := range i.subs {
			select {
			case ch <- evt:
			default: // 订阅者阻塞时丢弃事件，避免拖垮 mpv 读循环
			}
		}
		i.eventsMu.Unlock()
	}
}

// Command 发送一条命令并等待应答。
func (i *IPC) Command(ctx context.Context, args ...any) (json.RawMessage, error) {
	i.mu.Lock()
	if i.closed {
		i.mu.Unlock()
		return nil, fmt.Errorf("IPC 已关闭")
	}
	id := i.nextID
	i.nextID++
	ch := make(chan Response, 1)
	i.pending[id] = ch
	conn := i.conn
	i.mu.Unlock()

	req, _ := json.Marshal(map[string]any{"command": args, "request_id": id})
	i.wmu.Lock()
	_, err := conn.Write(append(req, '\n'))
	i.wmu.Unlock()
	if err != nil {
		i.mu.Lock()
		delete(i.pending, id)
		i.mu.Unlock()
		return nil, fmt.Errorf("发送 IPC 命令失败: %w", err)
	}
	select {
	case resp := <-ch:
		if resp.Error != "success" {
			return resp.Data, &CommandError{Args: args, Message: resp.Error}
		}
		return resp.Data, nil
	case <-ctx.Done():
		i.mu.Lock()
		delete(i.pending, id)
		i.mu.Unlock()
		return nil, ctx.Err()
	}
}

// CommandError 表示 mpv 返回了错误应答。
type CommandError struct {
	Args    []any
	Message string
}

func (e *CommandError) Error() string {
	return fmt.Sprintf("mpv 命令 %v 失败: %s", e.Args, e.Message)
}

// Subscribe 订阅事件流；返回的通道在 Unsubscribe 后关闭。
func (i *IPC) Subscribe() (<-chan Event, func()) {
	i.eventsMu.Lock()
	defer i.eventsMu.Unlock()
	i.subSeq++
	id := i.subSeq
	ch := make(chan Event, 64)
	i.subs[id] = ch
	return ch, func() {
		i.eventsMu.Lock()
		defer i.eventsMu.Unlock()
		if _, ok := i.subs[id]; !ok {
			return
		}
		delete(i.subs, id)
		close(ch)
	}
}

// Ping 检查 IPC 是否可用。
func (i *IPC) Ping(ctx context.Context) error {
	_, err := i.Command(ctx, "get_property", "mpv-version")
	return err
}

// Close 释放两条连接。
func (i *IPC) Close() {
	i.mu.Lock()
	if i.closed {
		i.mu.Unlock()
		return
	}
	i.closed = true
	conn := i.conn
	i.mu.Unlock()
	conn.Close()
	i.evtConn.Close()
}
