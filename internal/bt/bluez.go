package bt

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	bluezName       = "org.bluez"
	objMgrInterface = "org.freedesktop.DBus.ObjectManager"
	propsInterface  = "org.freedesktop.DBus.Properties"
	deviceInterface = "org.bluez.Device1"
	adapterIface    = "org.bluez.Adapter1"
	agentIface      = "org.bluez.Agent1"
	agentMgrIface   = "org.bluez.AgentManager1"
	agentPath       = "/soundisle/agent"
)

// BlueZ 是 Manager 的真实实现，通过系统 D-Bus 访问 BlueZ。
type BlueZ struct {
	mu       sync.RWMutex
	conn     *dbus.Conn
	devices  map[string]*Device // 以 MAC 地址为键
	onChange func()
	avail    bool
	reason   string

	sigCh   chan *dbus.Signal
	closing bool
}

// NewBlueZ 连接系统总线；失败时返回不可用的降级实现（进程照常启动）。
func NewBlueZ(logger *slog.Logger) *BlueZ {
	b := &BlueZ{
		devices: map[string]*Device{},
		reason:  "系统 D-Bus 不可用",
	}
	conn, err := dbus.SystemBus()
	if err != nil {
		b.reason = fmt.Sprintf("无法连接系统 D-Bus（%v），蓝牙功能停用", err)
		return b
	}
	b.conn = conn
	b.avail = true
	b.reason = ""

	if err := b.refresh(); err != nil {
		logger.Warn("读取 BlueZ 设备失败", "err", err)
	}
	if err := b.registerAgent(); err != nil {
		logger.Warn("注册配对 Agent 失败（无人值守配对可能不可用）", "err", err)
	}
	b.sigCh = make(chan *dbus.Signal, 32)
	conn.Signal(b.sigCh)
	conn.AddMatchSignal(
		dbus.WithMatchInterface(objMgrInterface),
		dbus.WithMatchObjectPath("/"),
	)
	conn.AddMatchSignal(
		dbus.WithMatchInterface(propsInterface),
		dbus.WithMatchSender(bluezName),
		dbus.WithMatchPathNamespace("/org/bluez"),
	)
	go b.watchSignals(logger)
	return b
}

func (b *BlueZ) Available() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.avail
}

func (b *BlueZ) Reason() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.reason
}

func (b *BlueZ) Devices() []Device {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]Device, 0, len(b.devices))
	for _, d := range b.devices {
		out = append(out, *d)
	}
	sortDevices(out)
	return out
}

// sortDevices：已连接 > 已配对 > 其余，再按名称。
func sortDevices(ds []Device) {
	rank := func(d Device) int {
		switch {
		case d.Connected:
			return 0
		case d.Paired:
			return 1
		default:
			return 2
		}
	}
	for i := 1; i < len(ds); i++ {
		for j := i; j > 0; j-- {
			a, b := ds[j-1], ds[j]
			if rank(a) < rank(b) || rank(a) == rank(b) && strings.ToLower(a.Name) <= strings.ToLower(b.Name) {
				break
			}
			ds[j-1], ds[j] = ds[j], ds[j-1]
		}
	}
}

func (b *BlueZ) OnChange(cb func()) {
	b.mu.Lock()
	b.onChange = cb
	b.mu.Unlock()
}

func (b *BlueZ) notify() {
	b.mu.RLock()
	cb := b.onChange
	b.mu.RUnlock()
	if cb != nil {
		go cb()
	}
}

func (b *BlueZ) Stop() {
	b.mu.Lock()
	if b.closing {
		b.mu.Unlock()
		return
	}
	b.closing = true
	conn := b.conn
	b.mu.Unlock()
	if conn != nil {
		conn.Close()
	}
}

// refresh 通过 GetManagedObjects 全量重建设备表。
func (b *BlueZ) refresh() error {
	obj := b.conn.Object(bluezName, "/")
	var objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	if err := obj.Call(objMgrInterface+".GetManagedObjects", 0).Store(&objs); err != nil {
		return err
	}
	devs := map[string]*Device{}
	for path, ifaces := range objs {
		props, ok := ifaces[deviceInterface]
		if !ok {
			continue
		}
		d := deviceFromProps(path, props)
		if d != nil {
			devs[d.ID] = d
		}
	}
	b.mu.Lock()
	b.devices = devs
	b.mu.Unlock()
	return nil
}

func deviceFromProps(path dbus.ObjectPath, props map[string]dbus.Variant) *Device {
	addr, _ := props["Address"].Value().(string)
	if addr == "" || !IsBluetoothMAC(addr) {
		return nil
	}
	name, _ := props["Alias"].Value().(string)
	if name == "" {
		name, _ = props["Name"].Value().(string)
	}
	if name == "" {
		name = addr
	}
	adapter := strings.TrimSuffix(string(path), "/dev_"+macToPath(addr))
	adapter = strings.TrimPrefix(adapter, "/org/bluez/")
	getBool := func(k string) bool { v, _ := props[k].Value().(bool); return v }
	return &Device{
		ID:        addr,
		Name:      name,
		Adapter:   adapter,
		Paired:    getBool("Paired"),
		Trusted:   getBool("Trusted"),
		Connected: getBool("Connected"),
		Path:      string(path),
	}
}

func macToPath(mac string) string {
	return strings.ToUpper(strings.ReplaceAll(mac, ":", "_"))
}

// devicePath 从设备缓存取真实对象路径。
func (b *BlueZ) devicePath(id string) (dbus.ObjectPath, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	d, ok := b.devices[id]
	if !ok || d.Path == "" {
		return "", false
	}
	return dbus.ObjectPath(d.Path), true
}

func (b *BlueZ) require(id string) (dbus.BusObject, error) {
	if !b.Available() {
		return nil, fmt.Errorf("蓝牙子系统不可用: %s", b.Reason())
	}
	path, ok := b.devicePath(id)
	if !ok {
		return nil, fmt.Errorf("未找到设备 %s，请先扫描", id)
	}
	return b.conn.Object(bluezName, path), nil
}

// Scan 限时扫描；优先按 audio 传输过滤，仅发现音频设备。
func (b *BlueZ) Scan(ctx context.Context) error {
	obj, err := b.firstAdapter()
	if err != nil {
		return err
	}
	_ = obj.Call(adapterIface+".SetDiscoveryFilter", 0, map[string]dbus.Variant{
		"Transport": dbus.MakeVariant("audio"),
	}).Err
	if err := obj.Call(adapterIface+".StartDiscovery", 0).Err; err != nil {
		return fmt.Errorf("启动扫描失败: %s", dbusErrText(err))
	}
	defer func() {
		if err := obj.Call(adapterIface+".StopDiscovery", 0).Err; err != nil && !strings.Contains(err.Error(), "NoDiscoveryStarted") {
			// 已尽力停止，忽略
		}
	}()

	// 扫描期间设备经 InterfacesAdded 信号进入列表；到时即返回。
	<-ctx.Done()
	return nil
}

func (b *BlueZ) firstAdapter() (dbus.BusObject, error) {
	if !b.Available() {
		return nil, fmt.Errorf("蓝牙子系统不可用: %s", b.Reason())
	}
	obj := b.conn.Object(bluezName, "/")
	var objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	if err := obj.Call(objMgrInterface+".GetManagedObjects", 0).Store(&objs); err != nil {
		return nil, err
	}
	for path, ifaces := range objs {
		if _, ok := ifaces[adapterIface]; ok {
			return b.conn.Object(bluezName, path), nil
		}
	}
	return nil, fmt.Errorf("未找到蓝牙适配器")
}

// Pair 发起配对。本地 Agent 以 NoInputNoOutput 能力注册，音箱的 Just Works 流程会自动确认。
func (b *BlueZ) Pair(ctx context.Context, id string) error {
	obj, err := b.require(id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if err := obj.CallWithContext(ctx, deviceInterface+".Pair", 0).Err; err != nil {
		if strings.Contains(err.Error(), "AlreadyExists") || strings.Contains(err.Error(), "org.bluez.Error.AlreadyPaired") {
			return nil
		}
		return fmt.Errorf("配对失败: %s", dbusErrText(err))
	}
	_ = obj.SetProperty(deviceInterface+".Trusted", true)
	b.markDevice(id, func(d *Device) { d.Paired, d.Trusted = true, true })
	return nil
}

// Connect 连接设备；已连接时直接成功。
func (b *BlueZ) Connect(ctx context.Context, id string) error {
	obj, err := b.require(id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	if err := obj.CallWithContext(ctx, deviceInterface+".Connect", 0).Err; err != nil {
		if strings.Contains(err.Error(), "AlreadyConnected") {
			return nil
		}
		return fmt.Errorf("连接失败: %s", dbusErrText(err))
	}
	_ = obj.SetProperty(deviceInterface+".Trusted", true)
	b.markDevice(id, func(d *Device) { d.Connected, d.Trusted, d.Paired = true, true, true })
	return nil
}

func (b *BlueZ) Disconnect(ctx context.Context, id string) error {
	obj, err := b.require(id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := obj.CallWithContext(ctx, deviceInterface+".Disconnect", 0).Err; err != nil {
		return fmt.Errorf("断开失败: %s", dbusErrText(err))
	}
	b.markDevice(id, func(d *Device) { d.Connected = false })
	return nil
}

func (b *BlueZ) markDevice(id string, edit func(*Device)) {
	b.mu.Lock()
	if d, ok := b.devices[id]; ok {
		edit(d)
	}
	b.mu.Unlock()
}

func dbusErrText(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 && strings.Contains(msg, ".Error.") {
		msg = msg[i+2:]
	}
	return bluetoothErrText(msg)
}

// bluetoothErrText 把 BlueZ 的底层错误码翻译为可操作的提示。
func bluetoothErrText(msg string) string {
	switch {
	case strings.Contains(msg, "br-connection-unknown"):
		return "音箱拒绝了连接：请确认它没有连着其他手机/App，长按进入配对模式后重试；仍失败请删除配对记录重新配对"
	case strings.Contains(msg, "br-connection-page-timeout"), strings.Contains(msg, "Connection attempt failed"):
		return "音箱无响应：请确认已开机且在附近，必要时长按进入配对模式后重试"
	case strings.Contains(msg, "br-connection-profile-unavailable"):
		return "音箱暂无可用音频通道：请断开其与其他设备的连接后重试"
	case strings.Contains(msg, "br-connection-in-progress"):
		return "连接正在进行中，请稍候"
	case strings.Contains(msg, "br-connection-busy"), strings.Contains(msg, "br-connection-refused"):
		return "音箱正忙或拒绝连接：请断开其他设备的连接后重试"
	case strings.Contains(msg, "AlreadyExists"):
		return "设备已在配对中"
	case strings.Contains(msg, "No such device"):
		return "设备不可见：请扫描后重试"
	default:
		return msg
	}
}

func (b *BlueZ) watchSignals(logger *slog.Logger) {
	dirty := false
	flush := func() {
		if !dirty {
			return
		}
		dirty = false
		if err := b.refresh(); err != nil {
			logger.Debug("刷新 BlueZ 设备失败", "err", err)
		}
		b.notify()
	}
	for s := range b.sigCh {
		switch s.Name {
		case objMgrInterface + ".InterfacesAdded", objMgrInterface + ".InterfacesRemoved":
			dirty = true
		case propsInterface + ".PropertiesChanged":
			if len(s.Body) >= 1 {
				if iface, _ := s.Body[0].(string); iface == deviceInterface {
					dirty = true
				}
			}
		}
		flush()
	}
}

// registerAgent 注册无人值守配对代理。
func (b *BlueZ) registerAgent() error {
	agent := &noInputAgent{}
	if err := b.conn.Export(agent, agentPath, agentIface); err != nil {
		return err
	}
	mgr := b.conn.Object(bluezName, "/org/bluez")
	// BlueZ 要求 agent 路径为 object path 类型（签名 o），传 string 会签名不匹配
	if err := mgr.Call(agentMgrIface+".RegisterAgent", 0, dbus.ObjectPath(agentPath), "NoInputNoOutput").Err; err != nil {
		return err
	}
	if err := mgr.Call(agentMgrIface+".RequestDefaultAgent", 0, dbus.ObjectPath(agentPath)).Err; err != nil {
		return err
	}
	return nil
}

// noInputAgent 实现 org.bluez.Agent1，适合音箱类设备的 Just Works 配对。
type noInputAgent struct{}

func (noInputAgent) Release() *dbus.Error { return nil }

func (noInputAgent) RequestPinCode(_ *dbus.Message) (string, *dbus.Error) {
	return "", dbus.MakeFailedError(fmt.Errorf("不支持 PIN 配对"))
}

func (noInputAgent) RequestPasskey(_ *dbus.Message) (uint32, *dbus.Error) {
	return 0, dbus.MakeFailedError(fmt.Errorf("不支持 Passkey 配对"))
}

func (noInputAgent) DisplayPasskey(_ *dbus.Message) *dbus.Error { return nil }

func (noInputAgent) DisplayPinCode(_ *dbus.Message) *dbus.Error { return nil }

func (noInputAgent) RequestConfirmation(_ *dbus.Message) *dbus.Error { return nil }

func (noInputAgent) RequestAuthorization(_ *dbus.Message) *dbus.Error { return nil }

func (noInputAgent) AuthorizeService(_ *dbus.Message) *dbus.Error { return nil }

func (noInputAgent) Cancel() *dbus.Error { return nil }
