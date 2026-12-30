package syncer

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"romm-sync/internal/config"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

func TestAndroidCoreLibretroFile(t *testing.T) {
	cases := map[string]string{
		"mgba":                     "mgba_libretro_android.so",
		"mgba_libretro":            "mgba_libretro_android.so",
		"mgba_libretro.so":         "mgba_libretro_android.so",
		"mgba_libretro_android.so": "mgba_libretro_android.so",
		"pcsx_rearmed32":           "pcsx_rearmed_libretro_android.so",
		"mupen64plus_next":         "mupen64plus_next_gles3_libretro_android.so",
		"":                         "",
	}
	for in, want := range cases {
		if got := AndroidCoreLibretroFile(in); got != want {
			t.Errorf("AndroidCoreLibretroFile(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWriteManagedAndroidRetroArchConfig(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "retroarch-session.cfg")
	err := WriteManagedAndroidRetroArchConfig(cfgPath, "/sdcard/RomM-Sync/roms/gba", "/sdcard/RomM-Sync/savestates/gba", "/sdcard/RomM-Sync/bios", "com.retroarch.aarch64", true)
	if err != nil {
		t.Fatalf("WriteManagedAndroidRetroArchConfig: %v", err)
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read cfg: %v", err)
	}
	text := string(data)
	includeLine := `#include "/storage/emulated/0/Android/data/com.retroarch.aarch64/files/retroarch.cfg"`
	incIdx := strings.Index(text, includeLine)
	if incIdx < 0 {
		t.Fatalf("config missing %q:\n%s", includeLine, text)
	}
	if strings.Contains(text, "video_driver =") {
		t.Errorf("video_driver must NOT be emitted when Auto (empty):\n%s", text)
	}
	if strings.Contains(text, "menu_scale_factor =") {
		t.Errorf("menu_scale_factor must NOT be emitted when Auto (empty):\n%s", text)
	}
	if strings.Contains(text, "menu_driver =") {
		t.Errorf("menu_driver must NOT be emitted when Auto (empty):\n%s", text)
	}
	for _, want := range []string{
		`config_save_on_exit = "false"`,
		`savefiles_in_content_dir = "true"`,
		`savefile_directory = "/sdcard/RomM-Sync/roms/gba"`,
		`sort_savefiles_enable = "false"`,
		`sort_savefiles_by_content_enable = "false"`,
		`savestates_in_content_dir = "false"`,
		`savestate_directory = "/sdcard/RomM-Sync/savestates/gba"`,
		`sort_savestates_enable = "false"`,
		`sort_savestates_by_content_enable = "false"`,
		`system_directory = "/sdcard/RomM-Sync/bios"`,
		`savestate_file_compression = "false"`,
		`savestate_auto_load = "true"`,
		`savestate_auto_save = "false"`,
		`log_to_file = "true"`,
		`log_dir =`,
	} {
		idx := strings.Index(text, want)
		if idx < 0 {
			t.Errorf("config missing %q:\n%s", want, text)
		} else if idx > incIdx {
			t.Errorf("override %q must appear BEFORE #include (first-key-wins):\n%s", want, text)
		}
	}

	// Custom menu scale must appear before #include; video_driver must never be emitted.
	cfgPath2 := filepath.Join(tmp, "retroarch-scale.cfg")
	if err := WriteManagedAndroidRetroArchConfigWithOpts(
		cfgPath2, "/sdcard/RomM-Sync/roms/gba", "/sdcard/RomM-Sync/savestates/gba", "/sdcard/RomM-Sync/bios",
		"com.retroarch.aarch64", false,
		AndroidRetroArchOptions{MenuScale: "1.000000"},
	); err != nil {
		t.Fatalf("WriteManagedAndroidRetroArchConfigWithOpts: %v", err)
	}
	text2Bytes, err := os.ReadFile(cfgPath2)
	if err != nil {
		t.Fatal(err)
	}
	text2 := string(text2Bytes)
	if strings.Contains(text2, "video_driver =") {
		t.Errorf("video_driver must NOT be emitted:\n%s", text2)
	}
	incIdx2 := strings.Index(text2, includeLine)
	for _, want := range []string{`dpi_override_enable = "false"`, `menu_scale_factor = "1.000000"`, `savestate_auto_load = "false"`, `savestate_file_compression = "false"`} {
		idx := strings.Index(text2, want)
		if idx < 0 || idx > incIdx2 {
			t.Errorf("expected %q BEFORE #include:\n%s", want, text2)
		}
	}
}

func TestExternalSessionLifecycleOfflineQueue(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	cfg.ServerURL = "http://127.0.0.1:1" // unreachable => offline
	cfg.AutoSyncOnPlay = true
	cfg.SyncStates = true

	st, err := store.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer st.Close()

	if err := st.UpsertRoms([]store.Rom{{
		ID: 42, PlatformID: 1, PlatformSlug: "gba", Name: "Golden Sun", FSName: "Golden Sun.gba", FSNameNoExt: "Golden Sun",
	}}); err != nil {
		t.Fatalf("upsert rom: %v", err)
	}
	romDir := filepath.Join(cfg.RomsDir, "gba")
	stateDir := filepath.Join(cfg.SaveStatesDir, "gba")
	if err := os.MkdirAll(romDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	romPath := filepath.Join(romDir, "Golden Sun.gba")
	if err := os.WriteFile(romPath, []byte("rom"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertLocalRom(store.LocalRom{
		RomID: 42, PlatformDir: "gba", LocalPath: romPath, RomStem: "Golden Sun", SaveSlot: "autosave",
	}); err != nil {
		t.Fatalf("upsert local rom: %v", err)
	}

	client := romm.NewClient(cfg.ServerURL, cfg.InsecureSkipVerify)
	mgr := NewManager(cfg, client, st)
	mgr.SetHostRuntime(HostRuntime{
		Platform:     "android",
		SkipGamelist: true,
	})

	// Stage a local state to load.
	slot0Path := filepath.Join(stateDir, "Golden Sun.state0")
	if err := os.WriteFile(slot0Path, []byte("state-v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	spec, err := mgr.PrepareExternalLaunch(context.Background(), LaunchRequest{
		RomID: 42,
		LoadState: &StateEntry{
			SlotKey:   "slot0",
			HasLocal:  true,
			LocalPath: slot0Path,
			LocalCore: "mgba",
		},
	}, "com.retroarch.aarch64", true)
	if err != nil {
		t.Fatalf("PrepareExternalLaunch: %v", err)
	}
	if spec.CoreLibretroFile != "mgba_libretro_android.so" {
		t.Errorf("unexpected core file: %s", spec.CoreLibretroFile)
	}
	if spec.StagedAutoStatePath == "" {
		t.Fatalf("expected StagedAutoStatePath to be populated")
	}
	if _, err := os.Stat(spec.StagedAutoStatePath); err != nil {
		t.Fatalf("staged auto state missing: %v", err)
	}
	if spec.ConfigFilePath == "" {
		t.Fatalf("expected ConfigFilePath when manageConfig=true")
	}
	wantCfg := filepath.Join(tmp, "retroarch", "retroarch-session.cfg")
	if spec.ConfigFilePath != wantCfg {
		t.Errorf("ConfigFilePath = %q, want shared %q", spec.ConfigFilePath, wantCfg)
	}

	// Simulate mid-game battery save write.
	savePath := filepath.Join(romDir, "Golden Sun.srm")
	if err := os.WriteFile(savePath, []byte("save-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	poll, err := mgr.PollExternalSession(context.Background(), spec.SessionID)
	if err != nil {
		t.Fatalf("PollExternalSession: %v", err)
	}
	if !poll.Active || poll.Queued == 0 {
		t.Errorf("expected active session with queued offline save, got %+v", poll)
	}

	// Simulate state write before finishing.
	if err := os.WriteFile(filepath.Join(stateDir, "Golden Sun.state1"), []byte("state-new"), 0o644); err != nil {
		t.Fatal(err)
	}
	outcome, err := mgr.FinishExternalSession(context.Background(), spec.SessionID)
	if err != nil {
		t.Fatalf("FinishExternalSession: %v", err)
	}
	if !outcome.Offline {
		t.Errorf("expected offline outcome")
	}
	if _, err := os.Stat(spec.StagedAutoStatePath); !os.IsNotExist(err) {
		t.Errorf("expected staged .state.auto to be cleaned up after finish")
	}
	ops, err := st.ListPendingOps()
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) < 2 {
		t.Errorf("expected queued save + state ops, got %d", len(ops))
	}
}

func TestExternalSessionRetroArchSharedMirrorAndOverride(t *testing.T) {
	tmp := t.TempDir()
	raRoot := filepath.Join(tmp, "RetroArch")
	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	cfg.BIOSCompatMode = "hle"
	cfg.ServerURL = "http://127.0.0.1:1"
	cfg.AutoSyncOnPlay = true
	cfg.SyncStates = true

	st, err := store.Open(filepath.Join(tmp, "mirror.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	_ = st.UpsertRoms([]store.Rom{{
		ID: 77, PlatformID: 1, PlatformSlug: "gba", Name: "Metroid Zero Mission", FSName: "Metroid.gba", FSNameNoExt: "Metroid",
	}})
	romDir := filepath.Join(cfg.RomsDir, "gba")
	stateDir := filepath.Join(cfg.SaveStatesDir, "gba")
	_ = os.MkdirAll(romDir, 0o755)
	_ = os.MkdirAll(stateDir, 0o755)
	_ = os.MkdirAll(cfg.BIOSDir, 0o755)
	romPath := filepath.Join(romDir, "Metroid.gba")
	_ = os.WriteFile(romPath, []byte("rom"), 0o644)
	_ = os.WriteFile(filepath.Join(romDir, "Metroid.srm"), []byte("save-initial"), 0o644)
	_ = os.WriteFile(filepath.Join(cfg.BIOSDir, "gba_bios.bin"), []byte("bios"), 0o644)
	slot0 := filepath.Join(stateDir, "Metroid.state0")
	_ = os.WriteFile(slot0, []byte("state0"), 0o644)
	_ = st.UpsertLocalRom(store.LocalRom{
		RomID: 77, PlatformDir: "gba", LocalPath: romPath, RomStem: "Metroid", SaveSlot: "autosave",
	})

	mgr := NewManager(cfg, romm.NewClient(cfg.ServerURL, false), st)
	mgr.SetHostRuntime(HostRuntime{Platform: "android", SkipGamelist: true})
	mgr.SetAndroidRetroArchOptions(AndroidRetroArchOptions{AndroidRetroArchRoot: raRoot})

	// Pre-create mGBA.opt with an unrelated setting and Official BIOS mode to verify merge + restore.
	optPath := filepath.Join(raRoot, "config", "mGBA", "mGBA.opt")
	_ = os.MkdirAll(filepath.Dir(optPath), 0o755)
	origOpt := "mgba_frameskip = \"0\"\nmgba_use_bios = \"ON\"\n"
	if err := os.WriteFile(optPath, []byte(origOpt), 0o644); err != nil {
		t.Fatal(err)
	}

	spec, err := mgr.PrepareExternalLaunch(context.Background(), LaunchRequest{
		RomID: 77,
		LoadState: &StateEntry{
			SlotKey:   "slot0",
			HasLocal:  true,
			LocalPath: slot0,
			LocalCore: "mgba",
		},
	}, "com.retroarch.aarch64", false)
	if err != nil {
		t.Fatalf("PrepareExternalLaunch: %v", err)
	}
	if spec.ConfigFilePath != "" {
		t.Errorf("expected empty ConfigFilePath when manageConfig=false, got %q", spec.ConfigFilePath)
	}
	overridePath := filepath.Join(raRoot, "config", "mGBA", "Metroid.cfg")
	for _, p := range []string{
		filepath.Join(raRoot, "saves", "Metroid.srm"),
		filepath.Join(raRoot, "saves", "mGBA", "Metroid.srm"),
		filepath.Join(raRoot, "saves", "gba", "Metroid.srm"),
		filepath.Join(raRoot, "saves", "mGBA", "gba", "Metroid.srm"),
		filepath.Join(raRoot, "states", "Metroid.state.auto"),
		filepath.Join(raRoot, "states", "mGBA", "Metroid.state.auto"),
		filepath.Join(raRoot, "states", "gba", "Metroid.state.auto"),
		filepath.Join(raRoot, "states", "mGBA", "gba", "Metroid.state.auto"),
		filepath.Join(romDir, "Metroid.state.auto"),
		filepath.Join(raRoot, "system", "gba_bios.bin"),
		overridePath,
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected mirrored/staged file %s: %v", p, err)
		}
	}

	overrideBytes, err := os.ReadFile(overridePath)
	if err != nil {
		t.Fatalf("read override: %v", err)
	}
	overrideText := string(overrideBytes)
	for _, want := range []string{
		`savefiles_in_content_dir = "true"`,
		`savefile_directory = "` + romDir + `"`,
		`sort_savefiles_enable = "false"`,
		`sort_savefiles_by_content_enable = "false"`,
		`savestates_in_content_dir = "false"`,
		`savestate_directory = "` + stateDir + `"`,
		`sort_savestates_enable = "false"`,
		`sort_savestates_by_content_enable = "false"`,
		`system_directory = "` + cfg.BIOSDir + `"`,
		`savestate_auto_load = "true"`,
		`savestate_auto_save = "false"`,
	} {
		if !strings.Contains(overrideText, want) {
			t.Errorf("per-game override missing %q:\n%s", want, overrideText)
		}
	}

	optDuringBytes, err := os.ReadFile(optPath)
	if err != nil {
		t.Fatalf("read mGBA.opt during session: %v", err)
	}
	optDuring := string(optDuringBytes)
	if !strings.Contains(optDuring, `mgba_frameskip = "0"`) || !strings.Contains(optDuring, `mgba_use_bios = "OFF"`) {
		t.Errorf("expected merged HLE override in mGBA.opt, got:\n%s", optDuring)
	}

	// Simulate RetroArch writing updated save + new state1 with thumbnail inside /sdcard/RetroArch.
	_ = os.WriteFile(filepath.Join(raRoot, "saves", "mGBA", "Metroid.srm"), []byte("save-updated"), 0o644)
	_ = os.WriteFile(filepath.Join(raRoot, "states", "mGBA", "gba", "Metroid.state1"), []byte("state1-new"), 0o644)
	_ = os.WriteFile(filepath.Join(raRoot, "states", "mGBA", "gba", "Metroid.state1.png"), []byte("png"), 0o644)

	poll, err := mgr.PollExternalSession(context.Background(), spec.SessionID)
	if err != nil {
		t.Fatalf("PollExternalSession: %v", err)
	}
	if !poll.Active || poll.Queued < 2 {
		t.Errorf("expected mirrored save+state to be harvested & queued, got %+v", poll)
	}
	gotSave, _ := os.ReadFile(filepath.Join(romDir, "Metroid.srm"))
	if string(gotSave) != "save-updated" {
		t.Errorf("harvested save = %q, want save-updated", string(gotSave))
	}
	if _, err := os.Stat(filepath.Join(stateDir, "Metroid.state1.png")); err != nil {
		t.Errorf("expected harvested state1 thumbnail: %v", err)
	}

	if _, err := mgr.FinishExternalSession(context.Background(), spec.SessionID); err != nil {
		t.Fatalf("FinishExternalSession: %v", err)
	}
	for _, p := range []string{
		overridePath,
		filepath.Join(romDir, "Metroid.state.auto"),
		filepath.Join(raRoot, "states", "gba", "Metroid.state.auto"),
		filepath.Join(raRoot, "states", "mGBA", "gba", "Metroid.state.auto"),
	} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("expected temporary file %s to be removed after finish", p)
		}
	}
	optAfterBytes, err := os.ReadFile(optPath)
	if err != nil {
		t.Fatalf("read mGBA.opt after finish: %v", err)
	}
	if string(optAfterBytes) != origOpt {
		t.Errorf("mGBA.opt not restored:\ngot:  %q\nwant: %q", string(optAfterBytes), origOpt)
	}

	// Battery save launch (LoadState == nil) must still write per-game override with auto_load=false.
	spec2, err := mgr.PrepareExternalLaunch(context.Background(), LaunchRequest{
		RomID:     77,
		LoadState: nil,
	}, "com.retroarch.aarch64", false)
	if err != nil {
		t.Fatalf("PrepareExternalLaunch (battery save): %v", err)
	}
	ov2Bytes, err := os.ReadFile(overridePath)
	if err != nil {
		t.Fatalf("read battery save override: %v", err)
	}
	ov2 := string(ov2Bytes)
	for _, want := range []string{
		`savefile_directory = "` + romDir + `"`,
		`savestate_directory = "` + stateDir + `"`,
		`savestate_auto_load = "false"`,
	} {
		if !strings.Contains(ov2, want) {
			t.Errorf("battery save override missing %q:\n%s", want, ov2)
		}
	}
	if _, err := mgr.FinishExternalSession(context.Background(), spec2.SessionID); err != nil {
		t.Fatalf("FinishExternalSession (battery save): %v", err)
	}
	if _, err := os.Stat(overridePath); !os.IsNotExist(err) {
		t.Errorf("expected battery save override to be removed after finish")
	}
}

func TestCountNonEmptySaveBytesAndRecordPlaySessionClamp(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "test.srm")
	if err := os.WriteFile(p, []byte{0x00, 0xFF, 0x12, 0x34, 0x00, 0xAB}, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := countNonEmptySaveBytes(p); got != 3 {
		t.Errorf("countNonEmptySaveBytes = %d, want 3", got)
	}

	st, err := store.Open(filepath.Join(tmp, "play.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := config.Default(tmp)
	mgr := NewManager(cfg, romm.NewClient("http://127.0.0.1:1", false), st)
	sameTime := time.Date(2026, 12, 27, 18, 24, 19, 100, time.UTC)
	mgr.RecordPlaySession(context.Background(), 41, "autosave", sameTime, sameTime.Add(200*time.Millisecond), false)
	pending, err := st.ListPendingPlaySessions()
	if err != nil || len(pending) != 1 {
		t.Fatalf("expected 1 pending play session, got %d (%v)", len(pending), err)
	}
	if pending[0].EndTime <= pending[0].StartTime {
		t.Errorf("expected EndTime > StartTime, got start=%s end=%s", pending[0].StartTime, pending[0].EndTime)
	}
}

func TestMirrorMCDToSRMAliasAndSkipPreLaunchSaveSync(t *testing.T) {
	tmp := t.TempDir()
	raRoot := filepath.Join(tmp, "RetroArch")
	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	cfg.ServerURL = "http://127.0.0.1:1"
	cfg.AutoSyncOnPlay = true

	st, err := store.Open(filepath.Join(tmp, "mcd.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	_ = st.UpsertRoms([]store.Rom{{
		ID: 4, PlatformID: 2, PlatformSlug: "psx", Name: "Biohazard", FSName: "Biohazard.PBP", FSNameNoExt: "Biohazard",
	}})
	romDir := filepath.Join(cfg.RomsDir, "psx")
	stateDir := filepath.Join(cfg.SaveStatesDir, "psx")
	_ = os.MkdirAll(romDir, 0o755)
	_ = os.MkdirAll(stateDir, 0o755)
	romPath := filepath.Join(romDir, "Biohazard.PBP")
	_ = os.WriteFile(romPath, []byte("pbp"), 0o644)
	_ = os.WriteFile(filepath.Join(romDir, "Biohazard.mcd"), []byte("mcd-data"), 0o644)
	_ = st.UpsertLocalRom(store.LocalRom{
		RomID: 4, PlatformDir: "psx", LocalPath: romPath, RomStem: "Biohazard", SaveSlot: "autosave",
	})

	mgr := NewManager(cfg, romm.NewClient(cfg.ServerURL, false), st)
	mgr.SetHostRuntime(HostRuntime{Platform: "android", SkipGamelist: true})
	mgr.SetAndroidRetroArchOptions(AndroidRetroArchOptions{AndroidRetroArchRoot: raRoot})

	spec, err := mgr.PrepareExternalLaunch(context.Background(), LaunchRequest{
		RomID:                 4,
		SkipPreLaunchSaveSync: true,
		BIOSModeOverride:      "official",
	}, "com.retroarch.aarch64", false)
	if err != nil {
		t.Fatalf("PrepareExternalLaunch: %v", err)
	}
	// .mcd should be mirrored as both Biohazard.mcd and Biohazard.srm alias in RetroArch saves dirs.
	for _, p := range []string{
		filepath.Join(raRoot, "saves", "Biohazard.mcd"),
		filepath.Join(raRoot, "saves", "Biohazard.srm"),
		filepath.Join(raRoot, "saves", "PCSX-ReARMed", "Biohazard.srm"),
	} {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("expected mirrored save %s: %v", p, err)
		} else if string(data) != "mcd-data" {
			t.Errorf("mirrored save %s = %q, want mcd-data", p, string(data))
		}
	}
	optData, err := os.ReadFile(filepath.Join(raRoot, "config", "PCSX-ReARMed", "PCSX-ReARMed.opt"))
	if err != nil {
		t.Fatalf("expected PCSX-ReARMed.opt: %v", err)
	}
	if !strings.Contains(string(optData), `pcsx_rearmed_bios = "auto"`) {
		t.Errorf("expected official BIOS override, got:\n%s", string(optData))
	}
	if _, err := mgr.FinishExternalSession(context.Background(), spec.SessionID); err != nil {
		t.Fatalf("FinishExternalSession: %v", err)
	}
}

func TestSwitchSaveSlotMatchesExtension(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/content"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("new-srm-payload"))
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/downloaded"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	cfg.ServerURL = srv.URL

	st, err := store.Open(filepath.Join(tmp, "switch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	_ = st.UpsertRoms([]store.Rom{{
		ID: 4, PlatformID: 2, PlatformSlug: "psx", Name: "Biohazard", FSName: "Biohazard.PBP", FSNameNoExt: "Biohazard",
	}})
	romDir := filepath.Join(cfg.RomsDir, "psx")
	_ = os.MkdirAll(romDir, 0o755)
	romPath := filepath.Join(romDir, "Biohazard.PBP")
	_ = os.WriteFile(romPath, []byte("pbp"), 0o644)
	mcdPath := filepath.Join(romDir, "Biohazard.mcd")
	_ = os.WriteFile(mcdPath, []byte("original-mcd"), 0o644)
	_ = st.UpsertLocalRom(store.LocalRom{
		RomID: 4, PlatformDir: "psx", LocalPath: romPath, RomStem: "Biohazard", SaveSlot: "autosave",
	})

	client := romm.NewClient(srv.URL, false)
	client.SetBearerToken("test-token")
	mgr := NewManager(cfg, client, st)
	mgr.SetHostRuntime(HostRuntime{Platform: "android", SkipGamelist: true})

	err = mgr.SwitchSaveSlot(context.Background(), 4, SaveSlotEntry{
		Slot:           "offline-1227-0000",
		HasServer:      true,
		ServerID:       99,
		ServerFileName: "Biohazard [2026-12-27_07-02-27-201].srm",
	})
	if err != nil {
		t.Fatalf("SwitchSaveSlot: %v", err)
	}
	gotMCD, err := os.ReadFile(mcdPath)
	if err != nil || string(gotMCD) != "original-mcd" {
		t.Fatalf("existing .mcd should remain untouched, got %q (err=%v)", string(gotMCD), err)
	}
	gotSRM, err := os.ReadFile(filepath.Join(romDir, "Biohazard.srm"))
	if err != nil || string(gotSRM) != "new-srm-payload" {
		t.Fatalf("expected new .srm written to Biohazard.srm, got %q (err=%v)", string(gotSRM), err)
	}
}

func buildTestRZIPZstd(t *testing.T, chunkSize int, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	var hdr [20]byte
	copy(hdr[:6], "#RZIPv")
	hdr[6] = 2
	hdr[7] = '#'
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(chunkSize))
	binary.LittleEndian.PutUint64(hdr[12:20], uint64(len(raw)))
	buf.Write(hdr[:])
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	for off := 0; off < len(raw); off += chunkSize {
		end := off + chunkSize
		if end > len(raw) {
			end = len(raw)
		}
		comp := enc.EncodeAll(raw[off:end], nil)
		var lenBuf [4]byte
		binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(comp)))
		buf.Write(lenBuf[:])
		buf.Write(comp)
	}
	return buf.Bytes()
}

func TestStageAndMirrorDecompressesRZIPv2Zstd(t *testing.T) {
	tmp := t.TempDir()
	raRoot := filepath.Join(tmp, "RetroArch")
	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	cfg.ServerURL = "http://127.0.0.1:1"
	cfg.AutoSyncOnPlay = false

	st, err := store.Open(filepath.Join(tmp, "rzip.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	_ = st.UpsertRoms([]store.Rom{{
		ID: 41, PlatformID: 1, PlatformSlug: "gba", Name: "Crash Bandicoot", FSName: "Crash.gba", FSNameNoExt: "Crash",
	}})
	romDir := filepath.Join(cfg.RomsDir, "gba")
	stateDir := filepath.Join(cfg.SaveStatesDir, "gba")
	_ = os.MkdirAll(romDir, 0o755)
	_ = os.MkdirAll(stateDir, 0o755)
	romPath := filepath.Join(romDir, "Crash.gba")
	_ = os.WriteFile(romPath, []byte("rom"), 0o644)
	_ = st.UpsertLocalRom(store.LocalRom{
		RomID: 41, PlatformDir: "gba", LocalPath: romPath, RomStem: "Crash", SaveSlot: "autosave",
	})

	rawPayload := append([]byte("RASTATE\x01"), bytes.Repeat([]byte("GBA-STATE-DATA!!"), 600)...)
	rzipData := buildTestRZIPZstd(t, 4096, rawPayload)

	// 1. Slot 0 RZIP v2 state -> decompressed in .state.auto and mirrors, original untouched.
	slot0 := filepath.Join(stateDir, "Crash.state0")
	if err := os.WriteFile(slot0, rzipData, 0o644); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(cfg, romm.NewClient(cfg.ServerURL, false), st)
	mgr.SetHostRuntime(HostRuntime{Platform: "android", SkipGamelist: true})
	mgr.SetAndroidRetroArchOptions(AndroidRetroArchOptions{AndroidRetroArchRoot: raRoot})

	spec, err := mgr.PrepareExternalLaunch(context.Background(), LaunchRequest{
		RomID: 41,
		LoadState: &StateEntry{
			SlotKey:   "slot0",
			HasLocal:  true,
			LocalPath: slot0,
			LocalCore: "mgba",
		},
	}, "com.retroarch.aarch64", false)
	if err != nil {
		t.Fatalf("PrepareExternalLaunch (slot0 rzip): %v", err)
	}
	for _, p := range []string{
		spec.StagedAutoStatePath,
		filepath.Join(raRoot, "states", "Crash.state.auto"),
		filepath.Join(raRoot, "states", "mGBA", "Crash.state.auto"),
		filepath.Join(raRoot, "states", "mGBA", "Crash.state0"),
	} {
		got, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		if !bytes.Equal(got, rawPayload) {
			t.Errorf("%s not decompressed (len=%d, want %d)", p, len(got), len(rawPayload))
		}
	}
	origSlot0, _ := os.ReadFile(slot0)
	if !bytes.Equal(origSlot0, rzipData) {
		t.Errorf("original slot0 should remain untouched RZIP v2")
	}
	if _, err := mgr.FinishExternalSession(context.Background(), spec.SessionID); err != nil {
		t.Fatalf("FinishExternalSession: %v", err)
	}

	// 2. Auto State RZIP v2 (absLoad == absAuto) -> decompressed during session, restored on finish.
	autoPath := filepath.Join(stateDir, "Crash.state.auto")
	if err := os.WriteFile(autoPath, rzipData, 0o644); err != nil {
		t.Fatal(err)
	}
	spec2, err := mgr.PrepareExternalLaunch(context.Background(), LaunchRequest{
		RomID: 41,
		LoadState: &StateEntry{
			SlotKey:   "auto",
			HasLocal:  true,
			LocalPath: autoPath,
			LocalCore: "mgba",
		},
	}, "com.retroarch.aarch64", false)
	if err != nil {
		t.Fatalf("PrepareExternalLaunch (auto rzip): %v", err)
	}
	gotAutoDuring, err := os.ReadFile(autoPath)
	if err != nil || !bytes.Equal(gotAutoDuring, rawPayload) {
		t.Fatalf("expected auto state decompressed during session, got len=%d err=%v", len(gotAutoDuring), err)
	}
	if _, err := mgr.FinishExternalSession(context.Background(), spec2.SessionID); err != nil {
		t.Fatalf("FinishExternalSession (auto rzip): %v", err)
	}
	gotAutoAfter, err := os.ReadFile(autoPath)
	if err != nil || !bytes.Equal(gotAutoAfter, rzipData) {
		t.Fatalf("expected original RZIP v2 auto state restored after finish, got len=%d err=%v", len(gotAutoAfter), err)
	}
}

func TestSyncSavesForRomResolvesTimestampedUploadFilename(t *testing.T) {
	tmp := t.TempDir()
	romStem := "Pokemon - Emerald Version (USA, Europe)"
	localName := romStem + ".srm"
	srvName := romStem + " [2026-12-27_03-18-33-756].srm"
	localData := bytes.Repeat([]byte{0x42}, 131072)

	var uploadedFileName string
	var uploadedCount int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/sync/negotiate":
			_, _ = w.Write([]byte(`{
				"session_id": 1,
				"operations": [{
					"action": "upload",
					"slot": "autosave",
					"file_name": "` + srvName + `",
					"reason": "Client save is newer than last sync"
				}]
			}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/saves":
			uploadedCount++
			if err := r.ParseMultipartForm(4 << 20); err == nil {
				if _, fh, fErr := r.FormFile("saveFile"); fErr == nil && fh != nil {
					uploadedFileName = fh.Filename
				}
			}
			_, _ = w.Write([]byte(`{"id": 99, "rom_id": 145, "file_name": "` + localName + `", "content_hash": "abc", "slot": "autosave"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/complete"):
			_, _ = w.Write([]byte(`{"ok": true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/saves":
			t.Fatalf("must NOT fall back to GET /api/saves when upload matches canonical local save")
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	cfg.ServerURL = srv.URL

	st, err := store.Open(filepath.Join(tmp, "savesync.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	romDir := filepath.Join(cfg.RomsDir, "gba")
	_ = os.MkdirAll(romDir, 0o755)
	romPath := filepath.Join(romDir, romStem+".gba")
	_ = os.WriteFile(romPath, []byte("rom"), 0o644)
	savePath := filepath.Join(romDir, localName)
	_ = os.WriteFile(savePath, localData, 0o644)

	rom := store.Rom{ID: 145, PlatformID: 1, PlatformSlug: "gba", Name: "Pokémon Emerald Version", FSName: romStem + ".gba", FSNameNoExt: romStem}
	lr := store.LocalRom{RomID: 145, PlatformDir: "gba", LocalPath: romPath, RomStem: romStem, SaveSlot: "autosave"}
	_ = st.UpsertRoms([]store.Rom{rom})
	_ = st.UpsertLocalRom(lr)

	res := SyncSavesForRom(context.Background(), romm.NewClient(srv.URL, false), st, rom, lr, "mgba", SaveSyncConfig{
		DeviceID:        "dev-1",
		DeviceName:      "Android",
		DefaultSlot:     "autosave",
		BackupKeepCount: 3,
		SyncPolicy:      "newest_wins",
		Paths:           (&Manager{cfg: cfg}).Paths(),
	})
	if uploadedCount != 1 || res.Uploaded != 1 {
		t.Fatalf("expected 1 upload, got uploadedCount=%d res.Uploaded=%d errs=%v", uploadedCount, res.Uploaded, res.Errors)
	}
	if uploadedFileName != localName {
		t.Errorf("uploaded filename = %q, want %q", uploadedFileName, localName)
	}
}

func TestStageSaveFilesRZIPAndFinishRestoreOrKeep(t *testing.T) {
	tmp := t.TempDir()
	raRoot := filepath.Join(tmp, "RetroArch")
	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	cfg.ServerURL = "http://127.0.0.1:1"
	cfg.AutoSyncOnPlay = false

	st, err := store.Open(filepath.Join(tmp, "rzip_save.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	_ = st.UpsertRoms([]store.Rom{{
		ID: 145, PlatformID: 1, PlatformSlug: "gba", Name: "Pokemon Emerald", FSName: "Emerald.gba", FSNameNoExt: "Emerald",
	}})
	romDir := filepath.Join(cfg.RomsDir, "gba")
	_ = os.MkdirAll(romDir, 0o755)
	romPath := filepath.Join(romDir, "Emerald.gba")
	_ = os.WriteFile(romPath, []byte("rom"), 0o644)
	_ = st.UpsertLocalRom(store.LocalRom{
		RomID: 145, PlatformDir: "gba", LocalPath: romPath, RomStem: "Emerald", SaveSlot: "autosave",
	})

	rawSRM := make([]byte, 131072)
	copy(rawSRM[0x0FF8:0x0FFC], []byte{0x25, 0x20, 0x01, 0x08})
	copy(rawSRM[0x1FF8:0x1FFC], []byte{0x25, 0x20, 0x01, 0x08})
	rzipSRM := buildTestRZIPZstd(t, 4096, rawSRM)
	srmPath := filepath.Join(romDir, "Emerald.srm")
	if err := os.WriteFile(srmPath, rzipSRM, 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(cfg, romm.NewClient(cfg.ServerURL, false), st)
	mgr.SetHostRuntime(HostRuntime{Platform: "android", SkipGamelist: true})
	mgr.SetAndroidRetroArchOptions(AndroidRetroArchOptions{AndroidRetroArchRoot: raRoot})

	// 1. Unmodified during session -> decompressed in place while running, restored to RZIP on finish.
	spec, err := mgr.PrepareExternalLaunch(context.Background(), LaunchRequest{RomID: 145}, "com.retroarch.aarch64", false)
	if err != nil {
		t.Fatalf("PrepareExternalLaunch: %v", err)
	}
	gotDuring, err := os.ReadFile(srmPath)
	if err != nil || !bytes.Equal(gotDuring, rawSRM) {
		t.Fatalf("expected decompressed SRM in content dir during session, len=%d err=%v", len(gotDuring), err)
	}
	if _, err := mgr.FinishExternalSession(context.Background(), spec.SessionID); err != nil {
		t.Fatalf("FinishExternalSession: %v", err)
	}
	gotAfter, err := os.ReadFile(srmPath)
	if err != nil || !bytes.Equal(gotAfter, rzipSRM) {
		t.Fatalf("expected original RZIP SRM restored after unmodified session, len=%d err=%v", len(gotAfter), err)
	}

	// 2. Modified during session -> new save kept, backup removed.
	spec2, err := mgr.PrepareExternalLaunch(context.Background(), LaunchRequest{RomID: 145}, "com.retroarch.aarch64", false)
	if err != nil {
		t.Fatalf("PrepareExternalLaunch 2: %v", err)
	}
	modifiedSRM := append([]byte(nil), rawSRM...)
	modifiedSRM[10] = 0xAB
	if err := os.WriteFile(srmPath, modifiedSRM, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.FinishExternalSession(context.Background(), spec2.SessionID); err != nil {
		t.Fatalf("FinishExternalSession 2: %v", err)
	}
	gotMod, err := os.ReadFile(srmPath)
	if err != nil || !bytes.Equal(gotMod, modifiedSRM) {
		t.Fatalf("expected modified SRM kept after session, err=%v", err)
	}
	if _, err := os.Stat(srmPath + ".romm.bak"); !os.IsNotExist(err) {
		t.Errorf("expected backup removed after modified save")
	}
}

func TestInspectSaveDiagnosticsGen3AndHarvestLog(t *testing.T) {
	tmp := t.TempDir()
	srmPath := filepath.Join(tmp, "Pokemon - Emerald Version (USA, Europe).srm")
	raw := make([]byte, 131072)
	copy(raw[0x0000:0x0004], []byte{0xDE, 0xAD, 0xBE, 0xEF})
	copy(raw[0x0FF8:0x0FFC], []byte{0x25, 0x20, 0x01, 0x08})
	copy(raw[0x1FF8:0x1FFC], []byte{0x25, 0x20, 0x01, 0x08})
	copy(raw[0x2FF8:0x2FFC], []byte{0x25, 0x20, 0x01, 0x08})
	if err := os.WriteFile(srmPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	diag := inspectSaveDiagnostics(srmPath)
	for _, want := range []string{"rzip=0", "magic=deadbeef00000000", "firstNonEmptyOff=0", "gen3Sectors=3"} {
		if !strings.Contains(diag, want) {
			t.Errorf("inspectSaveDiagnostics = %q, missing %q", diag, want)
		}
	}

	logDir := filepath.Join(tmp, "logs")
	_ = os.MkdirAll(logDir, 0o755)
	logFile := filepath.Join(logDir, "retroarch.log")
	_ = os.WriteFile(logFile, []byte("[INFO] unrelated line\n[INFO] [SRAM] Loading RAM type #0 from \"Emerald.srm\"\n[WARN] Override loaded\n"), 0o644)
	harvestRetroArchLogDiagnostics(logDir, "", time.Now().Add(-5*time.Second), "gba", "mgba")
	if _, err := os.Stat(logFile); !os.IsNotExist(err) {
		t.Errorf("expected temporary retroarch.log removed after harvesting")
	}
}

func TestPollExternalSessionSkipsStagedAutoSlot(t *testing.T) {
	tmp := t.TempDir()
	var uploadedSlots []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/states":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/states":
			if err := r.ParseMultipartForm(4 << 20); err == nil {
				if _, fh, fErr := r.FormFile("stateFile"); fErr == nil && fh != nil {
					uploadedSlots = append(uploadedSlots, fh.Filename)
				}
			}
			_, _ = w.Write([]byte(`{"id": 50, "rom_id": 41, "file_name": "Crash.state1", "emulator": "retroarch", "core": "mgba"}`))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	cfg.ServerURL = srv.URL
	cfg.Token = "test-token"
	cfg.AutoSyncOnPlay = true
	cfg.SyncStates = true

	st, err := store.Open(filepath.Join(tmp, "skipauto.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	romDir := filepath.Join(cfg.RomsDir, "gba")
	stateDir := filepath.Join(cfg.SaveStatesDir, "gba")
	_ = os.MkdirAll(romDir, 0o755)
	_ = os.MkdirAll(stateDir, 0o755)
	romPath := filepath.Join(romDir, "Crash.gba")
	_ = os.WriteFile(romPath, []byte("rom"), 0o644)
	slot0 := filepath.Join(stateDir, "Crash.state0")
	_ = os.WriteFile(slot0, buildTestRZIPZstd(t, 4096, bytes.Repeat([]byte("A"), 1024)), 0o644)
	_ = st.UpsertRoms([]store.Rom{{ID: 41, PlatformID: 1, PlatformSlug: "gba", Name: "Crash", FSName: "Crash.gba", FSNameNoExt: "Crash"}})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 41, PlatformDir: "gba", LocalPath: romPath, RomStem: "Crash", SaveSlot: "autosave"})

	mgr := NewManager(cfg, romm.NewClient(srv.URL, false), st)
	mgr.SetHostRuntime(HostRuntime{Platform: "android", SkipGamelist: true})
	mgr.SetAndroidRetroArchOptions(AndroidRetroArchOptions{AndroidRetroArchRoot: filepath.Join(tmp, "RetroArch")})
	spec, err := mgr.PrepareExternalLaunch(context.Background(), LaunchRequest{
		RomID:     41,
		LoadState: &StateEntry{SlotKey: "slot0", HasLocal: true, LocalPath: slot0, LocalCore: "mgba"},
	}, "com.retroarch.aarch64", false)
	if err != nil {
		t.Fatalf("PrepareExternalLaunch: %v", err)
	}
	// Create a new mid-game slot1 save.
	_ = os.WriteFile(filepath.Join(stateDir, "Crash.state1"), []byte("new-slot1"), 0o644)
	if _, err := mgr.PollExternalSession(context.Background(), spec.SessionID); err != nil {
		t.Fatalf("PollExternalSession: %v", err)
	}
	for _, fn := range uploadedSlots {
		if strings.HasSuffix(fn, ".state.auto") {
			t.Errorf("staged .state.auto must NOT be uploaded during PollExternalSession, got %v", uploadedSlots)
		}
	}
	if len(uploadedSlots) == 0 {
		t.Errorf("expected Crash.state1 to be uploaded, got none")
	}
	_, _ = mgr.FinishExternalSession(context.Background(), spec.SessionID)
}

func TestV052EmptySaveNonLocalCatalogRZIPUploadAndRecent(t *testing.T) {
	tmp := t.TempDir()
	saveDir := filepath.Join(tmp, "roms", "gba")
	stateDir := filepath.Join(tmp, "savestates", "gba")
	_ = os.MkdirAll(saveDir, 0o755)
	_ = os.MkdirAll(stateDir, 0o755)

	// 1. IsEmptySaveFile checks
	blankFF := filepath.Join(saveDir, "Crash.srm")
	_ = os.WriteFile(blankFF, bytes.Repeat([]byte{0xFF}, 4096), 0o644)
	if !IsEmptySaveFile(blankFF) {
		t.Fatalf("expected all-0xFF .srm to be treated as empty")
	}
	blank00 := filepath.Join(saveDir, "Blank00.srm")
	_ = os.WriteFile(blank00, bytes.Repeat([]byte{0x00}, 1024), 0o644)
	if !IsEmptySaveFile(blank00) {
		t.Fatalf("expected all-0x00 .srm to be treated as empty")
	}
	nonEmpty := filepath.Join(saveDir, "Emerald.srm")
	data := bytes.Repeat([]byte{0x00}, 4096)
	data[100] = 0x42
	_ = os.WriteFile(nonEmpty, data, 0o644)
	if IsEmptySaveFile(nonEmpty) {
		t.Fatalf("expected non-empty .srm NOT to be treated as empty")
	}

	// 2. Mock RomM server for non-local catalog, empty save skip, RZIP upload, EnsureDeviceRegistered, Recent
	var uploadedSaves int
	var uploadedStateBody []byte
	var registeredDev bool
	var gotPlaySessionDev string
	older := time.Now().UTC().Add(-2 * time.Hour)
	newer := time.Now().UTC().Add(-5 * time.Minute)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/devices":
			registeredDev = true
			_, _ = w.Write([]byte(`{"device_id":"dev-self"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/devices":
			_, _ = w.Write([]byte(`[{"device_id":"dev-a","name":"Handheld A"},{"device_id":"dev-b","name":"Android Phone"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/play-sessions":
			var p romm.PlaySessionIngestPayload
			_ = r.ParseForm()
			buf := new(bytes.Buffer)
			_, _ = buf.ReadFrom(r.Body)
			if strings.Contains(buf.String(), "dev-self") {
				gotPlaySessionDev = "dev-self"
			}
			_ = p
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/play-sessions":
			_, _ = w.Write([]byte(`[{"id":1,"rom_id":77,"device_id":"dev-b","save_slot":"autosave","start_time":"` + newer.Format(time.RFC3339) + `","end_time":"` + newer.Format(time.RFC3339) + `"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/sync/negotiate":
			_, _ = w.Write([]byte(`{"session_id":1,"operations":[{"action":"upload","slot":"autosave","file_name":"Crash.srm"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/sync/complete":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/saves":
			uploadedSaves++
			_, _ = w.Write([]byte(`{"id":9,"rom_id":41,"file_name":"Crash.srm","updated_at":"` + newer.Format(time.RFC3339) + `"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/saves":
			_, _ = w.Write([]byte(`[{"id":1,"rom_id":77,"file_name":"Game.srm","slot":"autosave","emulator":"mgba","origin_device_id":"dev-a","updated_at":"` + older.Format(time.RFC3339) + `"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/states":
			_, _ = w.Write([]byte(`[{"id":2,"rom_id":77,"file_name":"Game.state","emulator":"retroarch","core":"mgba","updated_at":"` + older.Format(time.RFC3339) + `"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/states":
			_ = r.ParseMultipartForm(10 << 20)
			f, _, err := r.FormFile("stateFile")
			if err == nil {
				buf := new(bytes.Buffer)
				_, _ = buf.ReadFrom(f)
				uploadedStateBody = buf.Bytes()
				_ = f.Close()
			}
			_, _ = w.Write([]byte(`{"id":55,"rom_id":41,"file_name":"Crash.state","emulator":"retroarch","core":"mgba","updated_at":"` + newer.Format(time.RFC3339) + `"}`))
		case strings.HasPrefix(r.URL.Path, "/api/states/") && strings.HasSuffix(r.URL.Path, "/labels"):
			_, _ = w.Write([]byte(`{}`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()

	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	cfg.DeviceID = "" // force EnsureDeviceRegistered

	st, err := store.Open(filepath.Join(tmp, "v052.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	_ = st.UpsertPlatforms([]store.Platform{
		{ID: 1, Slug: "gba", Name: "GBA", RocknixDir: "gba", RomCount: 2},
		{ID: 2, Slug: "nes", Name: "NES", RocknixDir: "nes", RomCount: 1},
		{ID: 3, Slug: "snes", Name: "SNES", RocknixDir: "snes", RomCount: 1},
	})
	_ = st.UpsertRoms([]store.Rom{
		{ID: 41, PlatformID: 1, PlatformSlug: "gba", Name: "Crash", FSName: "Crash.gba", FSNameNoExt: "Crash"},
		{ID: 77, PlatformID: 1, PlatformSlug: "gba", Name: "Server Only Game", FSName: "Game.gba", FSNameNoExt: "Game"},
		{ID: 88, PlatformID: 2, PlatformSlug: "nes", Name: "Local NES", FSName: "Nes.nes", FSNameNoExt: "Nes"},
		{ID: 99, PlatformID: 3, PlatformSlug: "snes", Name: "Deleted SNES", FSName: "Snes.smc", FSNameNoExt: "Snes"},
	})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 88, PlatformDir: "nes", LocalPath: filepath.Join(tmp, "Nes.nes"), RomStem: "Nes"})

	// PruneRemovedPlatforms keeps platform 1 (active) & platform 2 (has local ROM 88), deletes platform 3.
	if err := st.PruneRemovedPlatforms([]int{1}); err != nil {
		t.Fatalf("PruneRemovedPlatforms: %v", err)
	}
	plats, _ := st.ListPlatforms()
	if len(plats) != 2 {
		t.Fatalf("expected 2 remaining platforms (active + local), got %d: %+v", len(plats), plats)
	}

	client := romm.NewClient(srv.URL, false)
	client.SetBearerToken("tok")
	mgr := NewManager(cfg, client, st)
	mgr.SetHostRuntime(HostRuntime{Platform: "android", SkipGamelist: true})

	// Empty .srm must NOT be auto-uploaded.
	sres := SyncSavesForRom(context.Background(), client, st,
		store.Rom{ID: 41, Name: "Crash"},
		store.LocalRom{RomID: 41, PlatformDir: "gba", RomStem: "Crash", SaveSlot: "autosave"},
		"mgba",
		SaveSyncConfig{DeviceID: "dev-self", DefaultSlot: "autosave", SyncPolicy: "newest_wins", Paths: mgr.Paths()},
	)
	if len(sres.Errors) > 0 {
		t.Fatalf("unexpected negotiate errors: %v", sres.Errors)
	}
	if uploadedSaves != 0 {
		t.Fatalf("expected empty .srm upload to be skipped, got %d uploads", uploadedSaves)
	}

	// Non-downloaded ROM 77 must list server saves and states cleanly.
	saves, err := mgr.BuildSaveCatalogForRom(context.Background(), 77, true)
	if err != nil || len(saves) == 0 {
		t.Fatalf("BuildSaveCatalogForRom(non-local) err=%v len=%d", err, len(saves))
	}
	states, err := mgr.BuildStateCatalogForRom(context.Background(), 77, true)
	if err != nil || len(states) == 0 {
		t.Fatalf("BuildStateCatalogForRom(non-local) err=%v len=%d", err, len(states))
	}

	// pushState must decompress RZIP v2 before uploading.
	rawState := bytes.Repeat([]byte("RASTATE_RAW_"), 200)
	rzipPath := filepath.Join(stateDir, "Crash.state")
	_ = os.WriteFile(rzipPath, buildTestRZIPZstd(t, 512, rawState), 0o644)
	if err := pushState(context.Background(), client, st,
		store.Rom{ID: 41, Name: "Crash"},
		LocalState{Path: rzipPath, FileName: "Crash.state", SlotKey: "slot0", MD5: "abc"},
		"mgba", 0, "", StateSyncConfig{DeviceID: "dev-self", Paths: mgr.Paths()},
	); err != nil {
		t.Fatalf("pushState: %v", err)
	}
	if !bytes.Equal(uploadedStateBody, rawState) {
		t.Fatalf("expected pushState to upload decompressed state (%d bytes), got %d bytes", len(rawState), len(uploadedStateBody))
	}

	// EnsureDeviceRegistered + BuildRecentGames attributes rom 77 to Galaxy S26 (dev-b) via play session.
	recent, err := mgr.BuildRecentGames(context.Background(), true, 10)
	if err != nil {
		t.Fatalf("BuildRecentGames: %v", err)
	}
	if !registeredDev || cfg.DeviceID != "dev-self" {
		t.Fatalf("expected EnsureDeviceRegistered to set dev-self, got registered=%v id=%q", registeredDev, cfg.DeviceID)
	}
	mgr.RecordPlaySession(context.Background(), 77, "autosave", older, newer, true)
	if gotPlaySessionDev != "dev-self" {
		t.Fatalf("expected RecordPlaySession to include dev-self, got %q", gotPlaySessionDev)
	}
	found77 := false
	for _, rg := range recent {
		if rg.Rom.ID == 77 {
			found77 = true
			if !strings.Contains(rg.SourceDevice, "Android Phone") {
				t.Fatalf("expected rom 77 attributed to Galaxy S26 from play session, got %q", rg.SourceDevice)
			}
		}
	}
	if !found77 {
		t.Fatalf("expected rom 77 in recent games")
	}
}

func TestParseRetroArchDiagLines(t *testing.T) {
	// Harry Potter GBC: 202,816 B state loaded into Gambatte (59,680 B) -> suggest mgba & sameboy
	d1 := parseRetroArchDiagLines([]string{
		`[INFO] [State] Loading state "/storage/emulated/0/RomM-Sync/savestates/gbc/Harry.state.auto", 202816 bytes.`,
		`[INFO] [State] Saving state "RAM", 59680 bytes.`,
		`[ERROR] [State] Failed to load state from "/storage/emulated/0/RomM-Sync/savestates/gbc/Harry.state.auto".`,
	}, "gbc", "gambatte")
	if !d1.StateLoadFailed || d1.CoreMissing {
		t.Fatalf("unexpected d1 flags: %+v", d1)
	}
	if len(d1.SuggestedCores) != 2 || d1.SuggestedCores[0] != "mgba" || d1.SuggestedCores[1] != "sameboy" {
		t.Fatalf("expected [mgba sameboy] suggestion, got %+v", d1.SuggestedCores)
	}

	// Harry Potter GBC: 59,632 B vs Gambatte 59,680 B -> version mismatch message
	d2 := parseRetroArchDiagLines([]string{
		`[INFO] [State] Loading state "/tmp/Harry.state.auto", 59632 bytes.`,
		`[INFO] [State] Saving state "RAM", 59680 bytes.`,
		`[ERROR] [State] Failed to load state from "/tmp/Harry.state.auto".`,
	}, "gbc", "gambatte")
	if !d2.StateLoadFailed || !strings.Contains(d2.Message, "59632") || !strings.Contains(d2.Message, "59680") {
		t.Fatalf("expected size mismatch message, got %+v", d2)
	}

	// Missing core
	d3 := parseRetroArchDiagLines([]string{
		`[ERROR] Failed to open libretro core: "/data/data/com.retroarch.aarch64/cores/mgba_libretro_android.so"`,
	}, "gba", "mgba")
	if !d3.CoreMissing || !strings.Contains(d3.Message, "mgba_libretro_android.so") {
		t.Fatalf("expected CoreMissing diag, got %+v", d3)
	}

	// Missing --libretro on RetroArch 1.22.2
	d4 := parseRetroArchDiagLines([]string{
		`--libretro argument "/data/user/0/com.retroarch.aarch64/cores/gambatte_libretro_android.so" is not a file, core name or directory. Ignoring.`,
		`[Core] Frontend is built for dynamic libretro cores, but path is not set. Cannot continue.`,
		`Fatal error received in: "init_libretro_symbols()"`,
	}, "gb", "gambatte")
	if !d4.CoreMissing || !strings.Contains(d4.Message, "gambatte_libretro_android.so") {
		t.Fatalf("expected CoreMissing diag for missing --libretro, got %+v", d4)
	}
}
