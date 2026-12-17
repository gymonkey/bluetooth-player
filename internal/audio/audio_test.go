package audio

import "testing"

func TestParseBluetoothName(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"pulse/bluez_sink.5C_EB_68_11_22_33.a2dp_sink", "5ceb68112233", true},
		{"bluez_output.5c_eb_68_11_22_33.1", "5ceb68112233", true},
		{"pulse/bluez_output.1C:3B:01:73:2C:02", "1c3b01732c02", true}, // 目标机 PipeWire 1.6 实测格式
		{"bluez_output.1C:3B:01:73:2C:02.1", "1c3b01732c02", true},
		{"alsa_output.pci-0000_00_1f.3.analog-stereo", "", false},
		{"auto", "", false},
		{"pulse/bluez_sink.zz_EB_68_11_22_33.a2dp_sink", "", false},
	}
	for _, c := range cases {
		got, ok := parseBluetoothName(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Fatalf("parseBluetoothName(%q) = (%q,%v)，期望 (%q,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}
