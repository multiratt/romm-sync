package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigSaveLoadAndEnvOverrides(t *testing.T) {
	dir := t.TempDir()
	cfg := Default(dir)
	if cfg.IsConfigured() {
		t.Fatal("default config should not be configured")
	}
	if cfg.ClientDeviceID == "" {
		t.Fatal("expected generated ClientDeviceID")
	}

	cfg.ServerURL = "http://192.168.1.50:8080/"
	cfg.Token = "tok-123"
	cfg.DeviceID = "dev-1"
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		t.Fatalf("config file missing: %v", err)
	}

	t.Setenv("ROMM_ROMS_DIR", "/tmp/custom-roms")
	t.Setenv("ROMM_SAVESTATES_DIR", "/tmp/custom-states")
	t.Setenv("ROMM_RUNEMU", "/tmp/fake-runemu.sh")

	loaded, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !loaded.IsConfigured() {
		t.Fatal("expected loaded config to be configured")
	}
	if loaded.ServerURL != "http://192.168.1.50:8080" {
		t.Fatalf("expected trailing slash stripped, got %q", loaded.ServerURL)
	}
	if loaded.ClientDeviceID != cfg.ClientDeviceID {
		t.Fatalf("expected ClientDeviceID preserved: %q vs %q", loaded.ClientDeviceID, cfg.ClientDeviceID)
	}
	if loaded.RomsDir != "/tmp/custom-roms" || loaded.SaveStatesDir != "/tmp/custom-states" || loaded.RunEmuPath != "/tmp/fake-runemu.sh" {
		t.Fatalf("env overrides not applied: %+v", loaded)
	}
}
