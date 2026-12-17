// fakempv 模拟 mpv 的 JSON IPC 接口，用于在没有 mpv 的机器上联调 SoundIsle。
//
// 用法（配合 soundisle 的 -mpv 参数）：
//
//	fakempv --input-ipc-server=/tmp/si-state/mpv.sock
//
// 行为：维护虚拟播放状态（pause/time-pos/duration/volume/audio-device），
// 播放中按实时推进进度，曲目播完发送 end-file(eof)，随后 idle-active。
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type player struct {
	mu      sync.Mutex
	pause   bool
	volume  float64
	device  string
	pos     float64
	dur     float64
	path    string
	start   float64 // start 属性，对下一次 loadfile 生效
	eofSent bool

	conns map[net.Conn]struct{}
	mu2   sync.Mutex
}

func (p *player) send(event string, extra map[string]any) {
	msg := map[string]any{"event": event}
	for k, v := range extra {
		msg[k] = v
	}
	raw, _ := json.Marshal(msg)
	raw = append(raw, '\n')
	p.mu2.Lock()
	defer p.mu2.Unlock()
	for c := range p.conns {
		_, _ = c.Write(raw)
	}
}

func main() {
	// 容忍 mpv 的真实启动参数（--no-config 等），只取我们关心的两个。
	// 虚拟时长也可用环境变量 FAKEMPV_DURATION 指定（供测试在进程参数固定的场景下使用）。
	socket := ""
	dur := 12.0
	for i := 1; i < len(os.Args); i++ {
		a := os.Args[i]
		if strings.HasPrefix(a, "--input-ipc-server=") {
			socket = strings.TrimPrefix(a, "--input-ipc-server=")
		} else if strings.HasPrefix(a, "--duration=") {
			fmt.Sscanf(strings.TrimPrefix(a, "--duration="), "%f", &dur)
		}
	}
	if v := os.Getenv("FAKEMPV_DURATION"); v != "" {
		fmt.Sscanf(v, "%f", &dur)
	}
	if socket == "" {
		fmt.Fprintln(os.Stderr, "缺少 --input-ipc-server")
		os.Exit(2)
	}
	_ = os.MkdirAll(filepath.Dir(socket), 0o700)
	_ = os.Remove(socket)

	p := &player{volume: 65, device: "auto", conns: map[net.Conn]struct{}{}}
	ln, err := net.Listen("unix", socket)
	if err != nil {
		fmt.Fprintln(os.Stderr, "监听失败:", err)
		os.Exit(1)
	}

	// 进度推进：未暂停且已加载时每 200ms 前进 0.2 秒
	go func() {
		t := time.NewTicker(200 * time.Millisecond)
		for range t.C {
			p.mu.Lock()
			if p.path != "" && !p.pause {
				p.pos += 0.2
				if p.pos >= p.dur && !p.eofSent {
					p.eofSent = true
					p.mu.Unlock()
					p.send("end-file", map[string]any{"reason": "eof"})
					p.send("idle-active", map[string]any{"idle-active": true})
					continue
				}
			}
			p.mu.Unlock()
		}
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		p.mu2.Lock()
		p.conns[conn] = struct{}{}
		p.mu2.Unlock()
		go handleConn(conn, p, dur)
	}
}

func handleConn(conn net.Conn, p *player, defDur float64) {
	defer func() {
		p.mu2.Lock()
		delete(p.conns, conn)
		p.mu2.Unlock()
		conn.Close()
	}()
	br := bufio.NewReader(conn)
	for {
		line, err := br.ReadBytes('\n')
		if err != nil {
			return
		}
		var req struct {
			Command   []any `json:"command"`
			RequestID int   `json:"request_id"`
		}
		if json.Unmarshal(line, &req) != nil {
			continue
		}
		if len(req.Command) == 0 {
			continue
		}
		data, errMsg := execCommand(p, req.Command, defDur)
		resp := map[string]any{"error": errMsg, "request_id": req.RequestID}
		if data != nil {
			resp["data"] = data
		}
		raw, _ := json.Marshal(resp)
		p.mu2.Lock()
		_, _ = conn.Write(append(raw, '\n'))
		p.mu2.Unlock()
	}
}

func execCommand(p *player, cmd []any, defDur float64) (any, string) {
	name, _ := cmd[0].(string)
	p.mu.Lock()
	defer p.mu.Unlock()
	switch name {
	case "get_property":
		key, _ := cmd[1].(string)
		switch key {
		case "mpv-version":
			return "fakempv-0.1", "success"
		case "pause":
			return p.pause, "success"
		case "volume":
			return p.volume, "success"
		case "audio-device":
			return p.device, "success"
		case "time-pos":
			if p.path == "" {
				return nil, "property unavailable"
			}
			return p.pos, "success"
		case "duration":
			if p.path == "" {
				return nil, "property unavailable"
			}
			return p.dur, "success"
		case "audio-device-list":
			return []map[string]string{
				{"name": "auto", "description": "自动选择输出"},
				{"name": "pulse/bluez_sink.5C_EB_68_11_22_33.a2dp_sink", "description": "Marshall Stanmore III"},
				{"name": "pulse/bluez_sink.94_20_53_AA_BB_44.a2dp_sink", "description": "JBL Flip 6"},
			}, "success"
		}
		return nil, "unsupported property " + key
	case "set_property":
		key, _ := cmd[1].(string)
		switch key {
		case "pause":
			if v, ok := cmd[2].(bool); ok {
				p.pause = v
			}
		case "volume":
			if v, ok := cmd[2].(float64); ok {
				p.volume = v
			}
		case "audio-device":
			if v, ok := cmd[2].(string); ok {
				p.device = v
			}
		case "start":
			// 与 mpv 一致：取值为秒数或 none，作用于之后加载的文件
			v, _ := cmd[2].(string)
			if v == "none" {
				p.start = 0
			} else if _, err := fmt.Sscanf(v, "%f", &p.start); err != nil {
				return nil, "invalid parameter"
			}
		default:
			return nil, "unsupported property " + key
		}
		return nil, "success"
	case "observe_property":
		return nil, "success"
	case "loadfile":
		if len(cmd) < 2 {
			return nil, "loadfile 需要 path"
		}
		// 与 mpv 0.38+ 一致：第三参数为播放列表索引，必须是整数
		if len(cmd) >= 4 {
			if _, ok := cmd[3].(float64); !ok {
				return nil, "invalid parameter"
			}
		}
		path, _ := cmd[1].(string)
		p.path = path
		p.pos = p.start
		p.dur = defDur
		p.eofSent = false
		go func() {
			time.Sleep(150 * time.Millisecond)
			p.send("file-loaded", nil)
			p.mu.Lock()
			dur := p.dur
			p.mu.Unlock()
			p.send("property-change", map[string]any{"id": 11, "name": "duration", "data": dur})
		}()
		return nil, "success"
	case "seek":
		if len(cmd) >= 2 {
			if v, ok := cmd[1].(float64); ok {
				p.pos = v
				p.eofSent = false
			}
		}
		return nil, "success"
	case "stop":
		p.path = ""
		p.pos = 0
		p.send("end-file", map[string]any{"reason": "stop"})
		p.send("idle-active", map[string]any{"idle-active": true})
		return nil, "success"
	case "quit":
		os.Exit(0)
	}
	return nil, "unsupported command " + name
}
