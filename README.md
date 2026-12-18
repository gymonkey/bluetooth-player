# SoundIsle 声屿 · 蓝牙音乐控制台

在 Linux 服务器上运行的音乐播放服务：手机或电脑浏览器选择音箱和歌曲，服务器上的 mpv 读取本地 MP3，把声音送往所选蓝牙音箱。**关闭浏览器后播放继续。**

对应《SoundIsle 声屿 · 设计评审稿 v0.1》的实现。

```
手机 / 电脑浏览器
       │  HTTP 控制请求、WebSocket 状态推送
       ▼
┌──────────────── 应用容器 ─────────────────┐
│ Go 服务                                    │
│ ├─ Web 页面、API、曲库索引、播放队列        │
│ ├─ 蓝牙设备管理 ───────────────────────────┼──→ 系统 D-Bus → BlueZ
│ ├─ 音频输出查询 ───────────────────────────┼──→ pipewire-pulse
│ └─ 播放控制 ── Unix Socket / JSON IPC      │
│                       ↓                    │
│ /music（只读） ──→ 常驻 mpv ───────────────┼──→ pipewire-pulse
└────────────────────────────────────────────┘            ↓
                                       PipeWire + WirePlumber
                                                        ↓
                                     蓝牙适配器 ─ A2DP → 所选音箱
```

## 模块

| 模块 | 位置 | 职责 |
| --- | --- | --- |
| 播放协调 | `internal/core` | 串行处理选设备/播放/暂停/停止，队列与循环模式，版本号状态推送 |
| 蓝牙管理 | `internal/bt` | 经 `godbus/dbus` 调用 BlueZ：扫描、配对（内置无人值守 Agent）、连接、断开、监听掉线 |
| 音频输出 | `internal/audio` | 从 mpv `audio-device-list` 枚举输出，按蓝牙地址关联 A2DP sink，等待输出就绪 |
| 播放器进程 | `internal/mpv` | 启动/监督/回收常驻 mpv，JSON IPC 命令匹配与事件订阅，崩溃退避重启 |
| 曲库 | `internal/library` | 索引限定目录，读取 ID3 标签、解析时长，拒绝越界符号链接，收藏与封面 |
| Web | `internal/web` | REST API、WebSocket 推送、`go:embed` 内嵌前端（控制台/音乐库/蓝牙设备） |

前端在 `internal/web/static`，视觉与交互原型一致：波形进度可拖拽定位、随机/三种循环模式、收藏、队列调整、设备切换流程（配对 → 连接 → 「正在准备音频输出」→ 就绪）。

## 宿主机前提

1. **BlueZ**：安装并启动 `bluetoothd`，适配器支持经典蓝牙并以 A2DP Source 发送音频（仅 BLE 的硬件无法使用）。
2. **音频服务**：`pipewire-pulse` 常驻（无桌面登录也可用），确保应用用户有权访问 `PULSE_SERVER` 指向的套接字。
   - 必须安装 **`libspa-0.2-bluetooth`**（PipeWire 蓝牙插件）。缺失时 BlueZ 上没有 A2DP 端点，连接音箱会报 `br-connection-unknown`，bluetoothd 日志为 `a2dp-sink profile connect failed … Protocol not available`。可用 `bluetoothctl show` 检查适配器 UUID 中是否出现 `Audio Source`。
   - 无头运行时，WirePlumber 默认只为有活动座席的用户启用蓝牙。需为音频用户添加 `~/.config/wireplumber/wireplumber.conf.d/80-headless-bluez.conf`：
     ```
     wireplumber.profiles = {
       main = {
         monitor.bluez.seat-monitoring = disabled
       }
     }
     ```
3. **D-Bus**：应用需访问系统总线 `/run/dbus/system_bus_socket`；只读挂载无法限制总线方法调用，建议用代理或策略只放行所需 BlueZ 调用。
4. 音频服务可能在设备消失时自动迁移播放流，需在目标机配置并验证**禁止回落到其他输出**（WirePlumber 蓝牙策略）。

## 本机运行

```sh
go build -o soundisle ./cmd/soundisle
./soundisle -music /srv/music -addr 0.0.0.0:8410
```

常用参数（均可通过 `SOUNDISLE_*` 环境变量设置）：

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-music` | `/srv/music` | 音乐根目录（必须为绝对路径） |
| `-addr` | `127.0.0.1:8410` | HTTP 监听地址 |
| `-state` | `~/.local/state/soundisle` | 队列/收藏/音量持久化与 mpv 套接字目录 |
| `-mpv` | `mpv` | mpv 可执行文件路径 |
| `-mpv-socket` | `<state>/mpv.sock` | mpv JSON IPC 套接字；容器部署常设为 `/run/mpv/mpv.sock` |
| `-ao` | `pulse` | mpv 音频输出驱动 |
| `-token` | 空 | 设置后 API 与 WebSocket 需携带令牌（`X-Auth-Token` 头或 `?token=`） |
| `-origins` | 空 | 额外允许的 WebSocket 来源（逗号分隔） |
| `-ext` | `mp3` | 曲库扫描扩展名（逗号分隔） |
| `-bluetooth` | `auto` | `auto`（BlueZ）或 `mock`（开发模拟，内置虚拟音箱） |

开发联调（无 BlueZ / mpv 也能跑通全流程，`cmd/fakempv` 模拟 mpv IPC）：

```sh
go build -o fakempv ./cmd/fakempv
./soundisle -bluetooth mock -mpv ./fakempv -music ./testdata/music
```

## Web 接口

基础路径 `/api`。耗时操作返回 `202 Accepted`，结果经 WebSocket 推送；出错返回可识别错误码（`OUTPUT_NOT_READY`、`BUSY`、`TRACK_NOT_FOUND` 等）。

| 方法与路径 | 用途 |
| --- | --- |
| `GET /api/player/status` | 完整状态快照（含 revision） |
| `POST /api/player/play` | `{"trackId":"t_xxx"}` 播放；曲目 ID 由服务端解析路径 |
| `POST /api/player/pause·resume·toggle·stop·next·previous` | 播放控制 |
| `POST /api/player/seek` | `{"positionSec":78}` 按秒定位 |
| `POST /api/player/volume·mute` | 音量 0–100 / 静音切换 |
| `PUT /api/player/mode` | `{"mode":"order|repeat-all|repeat-one","shuffle":bool,"autoResume":bool}` |
| `GET /api/bluetooth/devices`、`POST /api/bluetooth/scan` | 设备列表、限时扫描 |
| `POST /api/bluetooth/devices/{id}/pair·connect·disconnect` | 配对、选为输出、断开 |
| `GET /api/audio/outputs` | 输出列表与就绪状态 |
| `GET /api/media`、`POST /api/media/rescan` | 搜索/分页读取曲库、重新扫描 |
| `PUT /api/media/{id}/favorite`、`GET /api/media/{id}/cover` | 收藏、内嵌封面 |
| `GET /api/queue`、`PUT /api/queue` | 队列读取与整体替换 |
| `WS /api/events` | 推送 `{type:"state", state}` 与 `{type:"notice", text}` |

快照示例（对应评审稿第 4 节）：

```json
{
  "revision": 42,
  "services": {"bluetooth": "ok", "player": "running", "audioBackend": "PipeWire / Pulse"},
  "device": {"id": "5C:EB:68:11:22:33", "name": "Marshall Stanmore III",
             "state": "ready", "connected": true, "outputReady": true, "profile": "a2dp"},
  "player": {"state": "paused", "trackId": "t_xxx", "positionSec": 78, "durationSec": 222,
             "volume": 65, "mode": "repeat-all", "shuffle": false, "autoResume": true},
  "queue": ["t_xxx", "..."], "libraryTotal": 128
}
```

## 行为约定（与评审稿对应）

- **切换设备**：暂停 → （按需）配对 → 连接 → 等待音频输出 → 设置 mpv `audio-device` → 把该输出在音频服务侧设为 100% 音量（每台设备一致，网页滑块成为唯一音量控制）→ 按 `autoResume` 决定是否续播；连续切换以最后一次为准，过期的连接结果不会覆盖新选择。
- **意外断开**：暂停并保留曲目与进度，清除失效输出映射，页面显示重连入口；**不自动改用系统默认输出**。
- **mpv 崩溃**：退避重启（最多 5 次），恢复后重新应用音量与输出映射，等待用户手动继续播放。
- **队列与收藏**：保存在服务器 `<state>/state.json`，多个页面共享；首次扫描自动以全库（自然排序，`P2` 排在 `P10` 前）填充队列。从音乐库点播队列之外的曲目时，队列会按曲库顺序重建，播完接着播下一首。
- 播放请求只接受曲目 ID；客户端不能提交文件路径或原始 mpv 指令。

## 容器部署

`deploy/Dockerfile` 构建包含 Go 服务与 mpv 的应用容器；`deploy/docker-compose.yml` 给出宿主机服务接口的挂载方式（按目标机实际路径调整）。

```sh
docker build -f deploy/Dockerfile -t soundisle .
docker compose -f deploy/docker-compose.yml up -d
```

关键挂载（见 compose 注释）：

| 宿主机 | 容器 | 说明 |
| --- | --- | --- |
| `/srv/music` | `/music:ro` | 音乐目录只读 |
| `/run/dbus/system_bus_socket` | `/run/dbus/system_bus_socket` | BlueZ 控制 |
| `/run/user/<音频用户UID>/pulse/native` | `/run/audio/native` | 音频输出；容器内 `PULSE_SERVER=unix:/run/audio/native` |
| `soundisle-state` 卷 | `/var/lib/soundisle` | 队列/收藏与 mpv 套接字（建议 `-mpv-socket /run/mpv/mpv.sock`） |

## 测试

```sh
go test ./...
```

- `internal/library`：扫描、标签、时长解析、搜索、收藏保留。
- `internal/bt` / `internal/audio`：MAC 归一化与 `bluez_sink.` 输出名解析。
- `internal/core`：以 `cmd/fakempv`（模拟 mpv IPC）跑通 选设备 → 等输出 → 播放 → EOF 自动续播 → 暂停 → 断开 全链路。

## 实机验收清单（对应评审稿第 5 节）

1. 同一服务用户经 `bluetoothctl` 配对并连接音箱；`pactl list short sinks` 与 `mpv --audio-device=help` 确认蓝牙输出。
2. `mpv --ao=pulse --audio-device='pulse/<实际输出名>' /srv/music/test.mp3` 试播。
3. 网页选音箱播放 → 拔断音箱：播放应暂停并保留进度，其他输出无声音。
4. 关闭浏览器播放继续；`kill -9` mpv 后服务应仅恢复一个进程并可重新同步状态。
