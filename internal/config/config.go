package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"romm-sync/internal/platform"
)

const (
	DefaultRomsDir       = "/storage/roms"
	DefaultSaveStatesDir = "/storage/roms/savestates"
	DefaultBIOSDir       = "/storage/roms/bios"
	DefaultRunEmuPath    = "/usr/bin/runemu.sh"
	DefaultDeviceName    = "ROCKNIX Handheld"
	DefaultSaveSlot      = "autosave"
	DefaultLogMaxSizeKB  = 2048
	DefaultLogLevel      = "normal"
)

type Config struct {
	ServerURL          string `json:"server_url"`
	AuthType           string `json:"auth_type"` // "bearer" | "basic"
	Token              string `json:"token,omitempty"`
	Username           string `json:"username,omitempty"`
	Password           string `json:"password,omitempty"`
	DeviceID           string `json:"device_id,omitempty"`
	DeviceName         string `json:"device_name"`
	ClientDeviceID     string `json:"client_device_id"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`

	RomsDir       string `json:"roms_dir"`
	SaveStatesDir string `json:"savestates_dir"`
	BIOSDir       string `json:"bios_dir"`
	RunEmuPath    string `json:"runemu_path"`

	AutoSyncOnStartup     bool   `json:"auto_sync_on_startup"`
	AutoSyncBIOSOnStartup bool   `json:"auto_sync_bios_on_startup"`
	AutoSyncOnReconnect   bool   `json:"auto_sync_on_reconnect"`
	AutoSyncOnPlay      bool   `json:"auto_sync_on_play"`
	SyncMode            string `json:"sync_mode"`   // "diff" | "full"
	SyncPolicy          string `json:"sync_policy"` // "newest_wins" | "manual"
	SaveMode            string `json:"save_mode"`   // "both" | "srm_only"
	SyncStates          bool   `json:"sync_states"`
	ExtractArchives     bool   `json:"extract_archives"`
	BackupKeepCount     int    `json:"backup_keep_count"` // 0 = unlimited
	DefaultSaveSlot     string `json:"default_save_slot"`
	PlayButtonMode      string `json:"play_button_mode"` // "save" | "latest_state_all" | "latest_state_local"
	BIOSCompatMode      string `json:"bios_compat_mode"` // "auto" | "official" | "hle"
	ShowHeaderClock     bool   `json:"show_header_clock"`
	ShowHeaderBattery   bool   `json:"show_header_battery"`
	HomeLayout            string `json:"home_layout"`         // "grid" | "list"
	ButtonLayout          string                  `json:"button_layout"`       // "auto" | "nintendo" | "xbox"
	BIOSSyncMode          string                  `json:"bios_sync_mode"`      // "2way" | "download" | "off"
	CustomMenuKeycode     int                     `json:"custom_menu_keycode"` // 0 = Auto all special keys
	ActiveInputProfile    string                  `json:"active_input_profile,omitempty"`
	P1ControllerMode      string                  `json:"p1_controller_mode,omitempty"` // "auto" (external first) | "0" | "1" | ...
	InputProfiles         map[string]InputProfile `json:"input_profiles,omitempty"`
	LogMaxSizeKB        int    `json:"log_max_size_kb"`     // 512 | 1024 | 2048 | 4096 | 8192
	LogLevel            string `json:"log_level"`           // "normal" | "verbose"
	AutoCheckUpdates     bool   `json:"auto_check_updates"`
	SkippedUpdateVersion string `json:"skipped_update_version,omitempty"`
	UpdateRepo           string `json:"update_repo,omitempty"`

	PlatformOverrides map[string]string `json:"platform_overrides,omitempty"`
	CoreOverrides     map[string]string `json:"core_overrides,omitempty"`

	appDir string
}

func DefaultAppDir() string {
	if env := os.Getenv("ROMM_APP_DIR"); env != "" {
		return env
	}
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		if dir != "" && dir != "." {
			return dir
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return "/storage/roms/ports/RomM-Sync"
}

func DetectDeviceName() string {
	if data, err := os.ReadFile("/sys/firmware/devicetree/base/model"); err == nil {
		model := strings.TrimSpace(strings.TrimRight(string(data), "\x00\r\n"))
		if model != "" {
			return model
		}
	}
	if host, err := os.Hostname(); err == nil {
		host = strings.TrimSpace(host)
		if host != "" && host != "localhost" {
			return host
		}
	}
	return DefaultDeviceName
}

func Default(appDir string) *Config {
	if appDir == "" {
		appDir = DefaultAppDir()
	}
	prof := platform.DetectForApp(appDir)
	cfg := &Config{
		AuthType:            "bearer",
		DeviceName:          DetectDeviceName(),
		ClientDeviceID:      newUUID(),
		RomsDir:             prof.RomsDir,
		SaveStatesDir:       prof.SaveStatesDir,
		BIOSDir:             prof.BIOSDir,
		RunEmuPath:          prof.LauncherPath,
		AutoSyncOnStartup:     true,
		AutoSyncBIOSOnStartup: true,
		AutoSyncOnReconnect:   true,
		AutoSyncOnPlay:      true,
		SyncMode:            "diff",
		SyncPolicy:          "newest_wins",
		SaveMode:            "both",
		SyncStates:          true,
		ExtractArchives:     true,
		BackupKeepCount:     3,
		DefaultSaveSlot:     DefaultSaveSlot,
		PlayButtonMode:      "save",
		BIOSCompatMode:      "auto",
		ShowHeaderClock:     true,
		ShowHeaderBattery:   true,
		HomeLayout:          "grid",
		ButtonLayout:        "auto",
		BIOSSyncMode:        "2way",
		CustomMenuKeycode:   0,
		LogMaxSizeKB:        DefaultLogMaxSizeKB,
		LogLevel:            DefaultLogLevel,
		AutoCheckUpdates:    true,
		PlatformOverrides:   map[string]string{},
		CoreOverrides:       map[string]string{},
		appDir:              appDir,
	}
	cfg.applyEnvOverrides()
	return cfg
}

func Load(appDir string) (*Config, error) {
	if appDir == "" {
		appDir = DefaultAppDir()
	}
	cfg := Default(appDir)
	path := cfg.ConfigPath()

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg.appDir = appDir
	cfg.normalize()
	cfg.applyEnvOverrides()
	return cfg, nil
}

func (c *Config) normalize() {
	c.ServerURL = strings.TrimRight(strings.TrimSpace(c.ServerURL), "/")
	if c.AuthType == "" {
		c.AuthType = "bearer"
	}
	if c.DeviceName == "" {
		c.DeviceName = DefaultDeviceName
	}
	if c.ClientDeviceID == "" {
		c.ClientDeviceID = newUUID()
	}
	prof := platform.DetectForApp(c.AppDir())
	if c.RomsDir == "" {
		c.RomsDir = prof.RomsDir
	}
	if c.SaveStatesDir == "" {
		c.SaveStatesDir = prof.SaveStatesDir
	}
	if c.BIOSDir == "" {
		c.BIOSDir = prof.BIOSDir
	}
	if c.RunEmuPath == "" && prof.LauncherPath != "" {
		c.RunEmuPath = prof.LauncherPath
	}
	if c.DefaultSaveSlot == "" {
		c.DefaultSaveSlot = DefaultSaveSlot
	}
	switch c.PlayButtonMode {
	case "save", "latest_state_all", "latest_state_local":
	default:
		c.PlayButtonMode = "save"
	}
	if c.SyncMode != "full" {
		c.SyncMode = "diff"
	}
	if c.SyncPolicy != "manual" {
		c.SyncPolicy = "newest_wins"
	}
	switch c.BIOSCompatMode {
	case "auto", "hle", "official":
	default:
		c.BIOSCompatMode = "auto"
	}
	if c.HomeLayout != "list" {
		c.HomeLayout = "grid"
	}
	switch c.ButtonLayout {
	case "nintendo", "xbox":
	default:
		c.ButtonLayout = "auto"
	}
	switch c.BIOSSyncMode {
	case "2way", "download", "off":
	default:
		if c.AutoSyncBIOSOnStartup {
			c.BIOSSyncMode = "2way"
		} else {
			c.BIOSSyncMode = "off"
		}
	}
	c.AutoSyncBIOSOnStartup = c.BIOSSyncMode != "off"
	switch c.SaveMode {
	case "both", "srm_only":
	default:
		if c.SyncStates {
			c.SaveMode = "both"
		} else {
			c.SaveMode = "srm_only"
		}
	}
	c.SyncStates = c.SaveMode != "srm_only"
	if c.CustomMenuKeycode < 0 {
		c.CustomMenuKeycode = 0
	}
	switch {
	case c.BackupKeepCount <= 0:
		c.BackupKeepCount = 3
	case c.BackupKeepCount == 1:
		c.BackupKeepCount = 1
	case c.BackupKeepCount <= 3:
		c.BackupKeepCount = 3
	default:
		c.BackupKeepCount = 5
	}
	// Log max size is fixed to 2 MB (DefaultLogMaxSizeKB).
	c.LogMaxSizeKB = DefaultLogMaxSizeKB
	if c.LogLevel != "verbose" {
		c.LogLevel = DefaultLogLevel
	}
	if c.PlatformOverrides == nil {
		c.PlatformOverrides = map[string]string{}
	}
	if c.InputProfiles == nil {
		c.InputProfiles = map[string]InputProfile{}
	}
	if c.CoreOverrides == nil {
		c.CoreOverrides = map[string]string{}
	}
}

func (c *Config) applyEnvOverrides() {
	if v := os.Getenv("ROMM_ROMS_DIR"); v != "" {
		c.RomsDir = v
	}
	if v := os.Getenv("ROMM_SAVESTATES_DIR"); v != "" {
		c.SaveStatesDir = v
	}
	if v := os.Getenv("ROMM_BIOS_DIR"); v != "" {
		c.BIOSDir = v
	}
	if v := os.Getenv("ROMM_RUNEMU"); v != "" {
		c.RunEmuPath = v
	}
}

func (c *Config) AppDir() string {
	if c.appDir == "" {
		return DefaultAppDir()
	}
	return c.appDir
}

func (c *Config) ConfigPath() string {
	return filepath.Join(c.AppDir(), "config.json")
}

func (c *Config) DBPath() string {
	return filepath.Join(c.AppDir(), "romm-sync.db")
}

func (c *Config) CacheDir() string {
	return filepath.Join(c.AppDir(), "cache")
}

func (c *Config) LogsDir() string {
	return filepath.Join(c.AppDir(), "logs")
}

func (c *Config) ClearAuth() {
	c.AuthType = "bearer"
	c.Token = ""
	c.Username = ""
	c.Password = ""
	c.DeviceID = ""
}

func (c *Config) IsConfigured() bool {
	if strings.TrimSpace(c.ServerURL) == "" {
		return false
	}
	if c.AuthType == "basic" {
		return c.Username != "" && c.Password != ""
	}
	return c.Token != ""
}

func (c *Config) Save() error {
	c.normalize()
	dir := c.AppDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	data = append(data, '\n')

	target := c.ConfigPath()
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write temp config: %w", err)
	}
	if f, err := os.Open(tmp); err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename config: %w", err)
	}
	return nil
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	var out [36]byte
	hex.Encode(out[0:8], b[0:4])
	out[8] = '-'
	hex.Encode(out[9:13], b[4:6])
	out[13] = '-'
	hex.Encode(out[14:18], b[6:8])
	out[18] = '-'
	hex.Encode(out[19:23], b[8:10])
	out[23] = '-'
	hex.Encode(out[24:36], b[10:16])
	return string(out[:])
}
