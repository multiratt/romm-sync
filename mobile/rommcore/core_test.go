package rommcore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEngineInitConfigAndQRValidation(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	tmp := t.TempDir()
	storageRoot := filepath.Join(tmp, "storage")
	eng, err := NewEngine(filepath.Join(tmp, "app"), storageRoot, "Android Phone")
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer eng.Close()

	wantTmp := filepath.Join(tmp, "app", "tmp")
	if got := os.TempDir(); got != wantTmp {
		t.Errorf("os.TempDir() = %q, want %q", got, wantTmp)
	}
	f, err := os.CreateTemp("", "romm-test-*")
	if err != nil {
		t.Fatalf("os.CreateTemp: %v", err)
	}
	fName := f.Name()
	_ = f.Close()
	if err := os.Remove(fName); err != nil {
		t.Fatalf("remove temp test file: %v", err)
	}

	cfgJSON, err := eng.GetConfigJSON()
	if err != nil {
		t.Fatalf("GetConfigJSON: %v", err)
	}
	var cfg ConfigDTO
	if err := json.Unmarshal([]byte(cfgJSON), &cfg); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	if cfg.DeviceName != "Android Phone" {
		t.Errorf("device name = %q, want Android Phone", cfg.DeviceName)
	}
	if cfg.RomsDir != filepath.Join(storageRoot, "roms") {
		t.Errorf("roms dir = %q, want %s", cfg.RomsDir, filepath.Join(storageRoot, "roms"))
	}

	// Update config patch.
	updated, err := eng.UpdateConfigJSON(`{"home_layout":"list","sync_policy":"manual","show_header_clock":false}`)
	if err != nil {
		t.Fatalf("UpdateConfigJSON: %v", err)
	}
	var cfg2 ConfigDTO
	if err := json.Unmarshal([]byte(updated), &cfg2); err != nil {
		t.Fatal(err)
	}
	if cfg2.HomeLayout != "list" || cfg2.SyncPolicy != "manual" || cfg2.ShowHeaderClock {
		t.Errorf("unexpected updated config: %+v", cfg2)
	}

	// QR validation rejects missing credentials cleanly.
	if _, err := eng.ApplyQRSetup(`{"server_url":"https://example.com"}`); err == nil {
		t.Errorf("expected error for QR missing credentials")
	}

	// Catalog & dashboard JSON serialize cleanly on empty store.
	dashJSON, err := eng.GetDashboardStatusJSON()
	if err != nil {
		t.Fatalf("GetDashboardStatusJSON: %v", err)
	}
	var dash DashboardStatusDTO
	if err := json.Unmarshal([]byte(dashJSON), &dash); err != nil {
		t.Fatal(err)
	}
	if dash.PlatformCount != 0 || dash.DownloadedCount != 0 {
		t.Errorf("expected empty dashboard, got %+v", dash)
	}

	coresJSON, err := eng.GetAvailableCoresJSON("gba")
	if err != nil {
		t.Fatalf("GetAvailableCoresJSON: %v", err)
	}
	var cores []string
	if err := json.Unmarshal([]byte(coresJSON), &cores); err != nil || len(cores) == 0 {
		t.Errorf("expected default gba cores, got %s (%v)", coresJSON, err)
	}

	// Log read/clear works.
	if _, err := eng.ReadLogs(50); err != nil && !os.IsNotExist(err) {
		t.Errorf("ReadLogs: %v", err)
	}
	if err := eng.ClearLogs(); err != nil {
		t.Errorf("ClearLogs: %v", err)
	}
}

func TestSetTimeZone(t *testing.T) {
	orig := time.Local
	defer func() { time.Local = orig }()

	SetTimeZone("Asia/Bangkok", 0)
	ut := time.Date(2026, 12, 29, 7, 57, 0, 0, time.UTC)
	local := ut.In(time.Local)
	if _, off := local.Zone(); off != 7*3600 {
		t.Fatalf("Asia/Bangkok offset = %d, want %d", off, 7*3600)
	}
	if local.Hour() != 14 || local.Minute() != 57 {
		t.Fatalf("Asia/Bangkok local time = %s, want 14:57", local.Format("15:04"))
	}

	SetTimeZone("Unknown/CustomZone", 3600)
	if _, off := ut.In(time.Local).Zone(); off != 3600 {
		t.Fatalf("fallback fixed zone offset = %d, want 3600", off)
	}
}
