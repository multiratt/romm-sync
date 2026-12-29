package rocknix

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadBatteryFrom(t *testing.T) {
	// Missing dir returns Present=false
	if info := ReadBatteryFrom(filepath.Join(t.TempDir(), "missing")); info.Present {
		t.Fatalf("expected Present=false for missing dir, got %+v", info)
	}

	tmp := t.TempDir()
	usbDir := filepath.Join(tmp, "axp20x-usb")
	batDir := filepath.Join(tmp, "battery")
	if err := os.MkdirAll(usbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(batDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(usbDir, "type"), []byte("USB\n"), 0o644)
	_ = os.WriteFile(filepath.Join(usbDir, "present"), []byte("1\n"), 0o644)

	_ = os.WriteFile(filepath.Join(batDir, "type"), []byte("Battery\n"), 0o644)
	_ = os.WriteFile(filepath.Join(batDir, "present"), []byte("1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(batDir, "capacity"), []byte("42\n"), 0o644)
	_ = os.WriteFile(filepath.Join(batDir, "status"), []byte("Charging\n"), 0o644)

	info := ReadBatteryFrom(tmp)
	if !info.Present || info.Capacity != 42 || !info.Charging || info.Status != "Charging" {
		t.Fatalf("unexpected battery info: %+v", info)
	}

	// Clamp out-of-range capacity and handle Discharging
	_ = os.WriteFile(filepath.Join(batDir, "capacity"), []byte("120\n"), 0o644)
	_ = os.WriteFile(filepath.Join(batDir, "status"), []byte("Discharging\n"), 0o644)
	info = ReadBatteryFrom(tmp)
	if !info.Present || info.Capacity != 100 || info.Charging {
		t.Fatalf("unexpected clamped battery info: %+v", info)
	}
}
