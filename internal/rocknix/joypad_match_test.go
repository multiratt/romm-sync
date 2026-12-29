package rocknix

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseSDLMappingVIDPID(t *testing.T) {
	vid, pid, ok := ParseSDLMappingVIDPID("0300f5a35e040000120b000011050000,Xbox Series Controller,a:b0,b:b1,platform:Linux,")
	if !ok || vid != 0x045e || pid != 0x0b12 {
		t.Fatalf("got (%04x, %04x, %v), want (045e, 0b12, true)", vid, pid, ok)
	}
	if _, _, ok := ParseSDLMappingVIDPID("short"); ok {
		t.Fatal("expected short guid to fail")
	}
}

func TestHasMatchingJoypadAutoconfigByVIDPID(t *testing.T) {
	tmp := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmp, "Microsoft_X-Box_Series_XS_pad.cfg"), []byte(`input_driver = "udev"
input_device = "Microsoft X-Box Series X|S pad"
input_vendor_id = "1118"
input_product_id = "2834"
`), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "XInput_only.cfg"), []byte(`input_driver = "xinput"
input_device = "Xbox Series Controller"
input_vendor_id = "1118"
input_product_id = "2834"
`), 0o644)

	if !HasMatchingJoypadAutoconfig([]string{tmp}, "Xbox Series Controller", 0x045e, 0x0b12) {
		t.Fatal("expected udev VID:PID match for 045e:0b12")
	}
	if HasMatchingJoypadAutoconfig([]string{tmp}, "Xbox Series Controller", 0x9999, 0x9999) {
		t.Fatal("expected xinput-only cfg to be ignored when VID:PID does not match udev cfg")
	}
}

func TestResolveUdevJoypadIndexSkipsHiddenAndSensors(t *testing.T) {
	proc := `I: Bus=0019 Vendor=0000 Product=0000 Version=0000
N: Name="adc-joystick"
H: Handlers=js0 event5

I: Bus=0019 Vendor=0001 Product=0001 Version=0100
N: Name="gpio-keys-control"
H: Handlers=js1 event6

I: Bus=0003 Vendor=054c Product=0ce6 Version=8111
N: Name="Sony Interactive Entertainment DualSense Wireless Controller"
H: Handlers=js2 event9

I: Bus=0003 Vendor=054c Product=0ce6 Version=8111
N: Name="Sony Interactive Entertainment DualSense Wireless Controller Motion Sensors"
H: Handlers=js3 event10

I: Bus=0003 Vendor=045e Product=0b12 Version=0511
N: Name="Microsoft Xbox Series S|X Controller"
H: Handlers=js4 event13
`
	exists := func(p string) bool {
		return p == "/dev/input/event9" || p == "/dev/input/event10" || p == "/dev/input/event13"
	}
	idx, ok := resolveUdevJoypadIndexFromProc(proc, exists, 0, "Xbox Series Controller", 0x045e, 0x0b12)
	if !ok || idx != 1 {
		t.Fatalf("expected udev index 1 (after DualSense, skipping hidden js0/js1 and motion sensors), got %d (ok=%v)", idx, ok)
	}
}
