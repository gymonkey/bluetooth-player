package audio

import (
	"fmt"
	"strings"
	"time"

	"github.com/jfreymuth/pulse"
	"github.com/jfreymuth/pulse/proto"
)

// SinkFullVolume 把指定输出（PulseAudio/PipeWire sink）设为 100%（0 dB）并解除静音。
//
// 蓝牙音箱新连接时音频服务默认只给约 40% 音量，而不少音箱（如小度）本身没有
// 硬件音量控制。这里统一在软件层拉满，使网页上的播放器音量滑块成为唯一音量控制，
// 且对每台设备一视同仁。
//
// sinkName 可以是 mpv 的 audio-device 名（pulse/bluez_output.XX…），
// 也接受原始 sink 名（bluez_output.XX…）。
func SinkFullVolume(server, sinkName string) error {
	name := strings.TrimPrefix(sinkName, "pulse/")
	if name == "" || name == "auto" {
		return nil
	}
	opts := []pulse.ClientOption{
		pulse.ClientApplicationName("soundisle"),
		pulse.ClientTimeout(3 * time.Second),
	}
	if server != "" {
		opts = append(opts, pulse.ClientServerString(server))
	}
	c, err := pulse.NewClient(opts...)
	if err != nil {
		return fmt.Errorf("连接音频服务失败: %w", err)
	}
	defer c.Close()

	var info proto.GetSinkInfoReply
	if err := c.RawRequest(&proto.GetSinkInfo{SinkIndex: proto.Undefined, SinkName: name}, &info); err != nil {
		return fmt.Errorf("查找输出 %s 失败: %w", name, err)
	}
	chans := len(info.ChannelMap)
	if chans == 0 {
		chans = max(len(info.ChannelVolumes), 2)
	}
	vols := make(proto.ChannelVolumes, chans)
	for i := range vols {
		vols[i] = proto.VolumeNorm
	}
	if err := c.RawRequest(&proto.SetSinkVolume{SinkIndex: info.SinkIndex, ChannelVolumes: vols}, nil); err != nil {
		return fmt.Errorf("设置输出音量失败: %w", err)
	}
	if info.Mute {
		if err := c.RawRequest(&proto.SetSinkMute{SinkIndex: info.SinkIndex, Mute: false}, nil); err != nil {
			return fmt.Errorf("解除输出静音失败: %w", err)
		}
	}
	return nil
}
