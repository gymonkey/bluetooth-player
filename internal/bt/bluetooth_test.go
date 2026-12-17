package bt

import "testing"

func TestMACKey(t *testing.T) {
	cases := map[string]string{
		"5C:EB:68:11:22:33": "5ceb68112233",
		"5c:eb:68:11:22:33": "5ceb68112233",
		"5C_EB_68_11_22_33": "5ceb68112233",
		"5C-EB-68-11-22-33": "5ceb68112233",
	}
	for in, want := range cases {
		if got := MACKey(in); got != want {
			t.Fatalf("MACKey(%s) = %s，期望 %s", in, got, want)
		}
	}
}

func TestIsBluetoothMAC(t *testing.T) {
	if !IsBluetoothMAC("5C:EB:68:11:22:33") {
		t.Fatal("合法 MAC 被拒绝")
	}
	for _, bad := range []string{"", "5C:EB:68:11:22", "5C-EB-68-11-22-33", "ZZ:EB:68:11:22:33", "5C:EB:68:11:22:33:44"} {
		if IsBluetoothMAC(bad) {
			t.Fatalf("%q 不应被识别为 MAC", bad)
		}
	}
}
