package syncer

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"romm-sync/internal/config"
	"romm-sync/internal/emu"
	"romm-sync/internal/store"
)

func TestDetectAndroidRetroArchCores(t *testing.T) {
	tmp := t.TempDir()
	raRoot := filepath.Join(tmp, "RetroArch")
	coresDir := filepath.Join(tmp, "RomM-Sync", "cores")
	cachePath := filepath.Join(tmp, "app", "detected_retroarch_cores.json")

	// 1. config/<DisplayName>/*.opt (ignoring .romm.bak)
	gambatteCfgDir := filepath.Join(raRoot, "config", "Gambatte")
	if err := os.MkdirAll(gambatteCfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gambatteCfgDir, "Gambatte.opt"), []byte(`gambatte_gb_bootloader = "disabled"`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Only a .romm.bak file should NOT count as detected.
	bakOnlyDir := filepath.Join(raRoot, "config", "Stella")
	if err := os.MkdirAll(bakOnlyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bakOnlyDir, "Stella.cfg.romm.bak"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. playlists/logs/<DisplayName>/*.lrtl
	mgbaLrtlDir := filepath.Join(raRoot, "playlists", "logs", "mGBA")
	if err := os.MkdirAll(mgbaLrtlDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mgbaLrtlDir, "Emerald.lrtl"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. RetroArch/info/*_libretro.info
	infoDir := filepath.Join(raRoot, "info")
	if err := os.MkdirAll(infoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(infoDir, "gambatte_libretro.info"), []byte("display_version = \"v0.5.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 4. RomM-Sync/cores/*_libretro_android.so + .info
	if err := os.MkdirAll(coresDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coresDir, "pcsx_rearmed_libretro_android.so"), []byte("FAKE_SO"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coresDir, "pcsx_rearmed_libretro.info"), []byte("display_version = \"r23\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 5. Persisted runtime log detection
	RecordAndroidRetroArchCoreLoaded(cachePath, "snes9x", "1.63")

	got := DetectAndroidRetroArchCores(raRoot, coresDir, cachePath)

	// config/<Core>/*.opt alone (without .so/log/cache/lrtl) must NOT falsely report InRetroArch=true.
	if g := got["gambatte"]; g.InRetroArch || g.Version != "v0.5.0" {
		t.Errorf("gambatte mismatch (expected InRetroArch=false, Version=v0.5.0): %+v", g)
	}
	if m := got["mgba"]; !m.InRetroArch {
		t.Errorf("mgba mismatch: %+v", m)
	}
	if p := got["pcsx_rearmed"]; !p.DownloadedSo || p.Version != "r23" {
		t.Errorf("pcsx_rearmed mismatch: %+v", p)
	}
	if s := got["snes9x"]; !s.InRetroArch || s.Version != "1.63" {
		t.Errorf("snes9x mismatch: %+v", s)
	}
	if st := got["stella"]; st.InRetroArch {
		t.Errorf("stella .romm.bak should not mark InRetroArch: %+v", st)
	}

	// 6. Extended detection signals: alias folder, retroarch-core-options.cfg, downloads/backups, and romm-sync.log
	t.Run("extended signals", func(t *testing.T) {
		tmp2 := t.TempDir()
		ra2 := filepath.Join(tmp2, "RetroArch")
		cores2 := filepath.Join(tmp2, "RomM-Sync", "cores")
		cache2 := filepath.Join(tmp2, "app", "detected.json")
		_ = os.MkdirAll(cores2, 0o755)

		// Alias folder: Mupen64Plus-Next GLES3/*.opt
		mupenDir := filepath.Join(ra2, "config", "Mupen64Plus-Next GLES3")
		_ = os.MkdirAll(mupenDir, 0o755)
		_ = os.WriteFile(filepath.Join(mupenDir, "Mupen64Plus-Next GLES3.opt"), []byte(`mupen64plus-43screensize = "640x480"`), 0o644)

		// retroarch-core-options.cfg prefix detection
		_ = os.WriteFile(filepath.Join(ra2, "config", "retroarch-core-options.cfg"), []byte("flycast_internal_resolution = \"640x480\"\n"), 0o644)

		// downloads/backups/<core>_libretro*
		bkDir := filepath.Join(ra2, "downloads", "backups", "ppsspp_libretro_android")
		_ = os.MkdirAll(bkDir, 0o755)

		// RomM-Sync/logs/romm-sync.log dynamic core load line
		logDir := filepath.Join(tmp2, "RomM-Sync", "logs")
		_ = os.MkdirAll(logDir, 0o755)
		_ = os.WriteFile(filepath.Join(logDir, "romm-sync.log"), []byte(
			"2026/12/28 04:36:15 RA-Android: [Core] Loading dynamic libretro core from: \"/data/user/0/com.retroarch.aarch64/cores/genesis_plus_gx_libretro_android.so\".\n",
		), 0o644)

		got2 := DetectAndroidRetroArchCores(ra2, cores2, cache2)
		if got2["mupen64plus_next"].InRetroArch {
			t.Errorf("expected mupen64plus_next .opt alone NOT to report InRetroArch, got %+v", got2["mupen64plus_next"])
		}
		for _, core := range []string{"flycast", "ppsspp", "genesis_plus_gx"} {
			if !got2[core].InRetroArch {
				t.Errorf("expected %s to be detected InRetroArch, got %+v", core, got2[core])
			}
		}
	})
}

func TestBuildBIOSCatalogReturnsEmptyArrayJSON(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default(filepath.Join(tmp, "app"))
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.BIOSDir = filepath.Join(tmp, "empty-bios")
	_ = os.MkdirAll(cfg.BIOSDir, 0o755)
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	mgr := NewManager(cfg, nil, st)
	mgr.SetHostRuntime(HostRuntime{Platform: "android"})

	list, err := mgr.BuildBIOSCatalog(context.Background(), false)
	if err != nil {
		t.Fatalf("BuildBIOSCatalog: %v", err)
	}
	if list == nil {
		t.Fatalf("expected non-nil empty slice, got nil")
	}
	raw, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "[]" {
		t.Fatalf("expected JSON [], got %s", string(raw))
	}
}

func TestRAVersionsMatch(t *testing.T) {
	if !raVersionsMatch("1.22.2_GIT", "1.22.2") {
		t.Errorf("expected 1.22.2_GIT to match 1.22.2")
	}
	if !raVersionsMatch("1.22.2", "1.22.2-git") {
		t.Errorf("expected 1.22.2 to match 1.22.2-git")
	}
	if raVersionsMatch("1.21.0", "1.22.2") {
		t.Errorf("expected 1.21.0 not to match 1.22.2")
	}
}

func TestWriteManagedAndroidRetroArchConfigQuitAndNetworkCmd(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "retroarch", "retroarch-session.cfg")
	err := WriteManagedAndroidRetroArchConfigWithOpts(
		cfgPath,
		filepath.Join(tmp, "roms", "gba"),
		filepath.Join(tmp, "savestates", "gba"),
		filepath.Join(tmp, "bios"),
		"com.retroarch.aarch64",
		false,
		AndroidRetroArchOptions{},
	)
	if err != nil {
		t.Fatalf("WriteManagedAndroidRetroArchConfigWithOpts: %v", err)
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	for _, want := range []string{
		`quit_on_close_content = "1"`,
		`network_cmd_enable = "true"`,
		`network_cmd_port = "55355"`,
		`savestate_auto_save = "false"`,
		`autosave_interval = "5"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in android session cfg:\n%s", want, body)
		}
	}
}

func buildTestRZIPv2(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	var hdr [20]byte
	copy(hdr[:6], "#RZIPv")
	hdr[6] = emu.RZIPVersionZstd
	hdr[7] = '#'
	binary.LittleEndian.PutUint32(hdr[8:12], 131072)
	binary.LittleEndian.PutUint64(hdr[12:20], uint64(len(raw)))
	buf.Write(hdr[:])
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	comp := enc.EncodeAll(raw, nil)
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(comp)))
	buf.Write(lenBuf[:])
	buf.Write(comp)
	return buf.Bytes()
}

func TestParseRetroArchCoreInfoCachePlainAndRZIP(t *testing.T) {
	sample := []byte(`{
  "version": "1.6",
  "items": [
    {"display_name": "Nintendo - Game Boy / Color (Gambatte)", "display_version": "v0.5.0", "core_name": "Gambatte", "core_file_id": {"str": "gambatte_libretro_android", "hash": 1}},
    {"display_name": "Nintendo - Game Boy Advance (mGBA)", "display_version": "0.10-dev", "core_name": "mGBA", "core_file_id": {"str": "mgba_libretro_android", "hash": 2}},
    {"display_name": "Nintendo - Nintendo 64 (Mupen64Plus-Next GLES3)", "display_version": "2.6", "core_name": "Mupen64Plus-Next", "core_file_id": {"str": "mupen64plus_next_gles3_libretro_android", "hash": 3}},
    {"display_name": "Sony - PlayStation (PCSX ReARMed)", "display_version": "r23", "core_name": "PCSX-ReARMed", "core_file_id": {"str": "pcsx_rearmed_libretro_android", "hash": 4}}
  ]
}`)
	tmp := t.TempDir()

	plainPath := filepath.Join(tmp, "core_info_plain.cache")
	if err := os.WriteFile(plainPath, sample, 0o644); err != nil {
		t.Fatal(err)
	}
	plainGot, err := ParseRetroArchCoreInfoCache(plainPath)
	if err != nil {
		t.Fatalf("ParseRetroArchCoreInfoCache plain: %v", err)
	}
	for _, tc := range []struct {
		core string
		ver  string
	}{
		{"gambatte", "v0.5.0"},
		{"mgba", "0.10-dev"},
		{"mupen64plus_next", "2.6"},
		{"pcsx_rearmed", "r23"},
	} {
		got := plainGot[tc.core]
		if !got.InRetroArch || got.Version != tc.ver {
			t.Errorf("plain %s: got %+v, want InRetroArch=true Version=%q", tc.core, got, tc.ver)
		}
	}

	rzipPath := filepath.Join(tmp, "core_info_rzip.cache")
	if err := os.WriteFile(rzipPath, buildTestRZIPv2(t, sample), 0o644); err != nil {
		t.Fatal(err)
	}
	rzipGot, err := ParseRetroArchCoreInfoCache(rzipPath)
	if err != nil {
		t.Fatalf("ParseRetroArchCoreInfoCache rzip: %v", err)
	}
	if !rzipGot["mupen64plus_next"].InRetroArch || rzipGot["mupen64plus_next"].Version != "2.6" {
		t.Errorf("rzip mupen64plus_next mismatch: %+v", rzipGot["mupen64plus_next"])
	}
}

func TestPrepareRetroArchCoreProbeAndCoreRestoreLog(t *testing.T) {
	tmp := t.TempDir()
	sharedRoot := filepath.Join(tmp, "RomM-Sync")
	probeInfoDir := filepath.Join(sharedRoot, "retroarch", "probe_info")
	_ = os.MkdirAll(probeInfoDir, 0o755)
	staleCache := filepath.Join(probeInfoDir, "core_info.cache")
	_ = os.WriteFile(staleCache, []byte("stale"), 0o644)

	coresDir := filepath.Join(sharedRoot, "cores")
	_ = os.MkdirAll(coresDir, 0o755)
	_ = os.WriteFile(filepath.Join(coresDir, "mupen64plus_next_libretro.info"), []byte("display_version = \"2.6\"\n"), 0o644)

	cfgPath, cachePath, err := PrepareRetroArchCoreProbe(sharedRoot, "com.retroarch.aarch64", []string{"mupen64plus_next", "gambatte"})
	if err != nil {
		t.Fatalf("PrepareRetroArchCoreProbe: %v", err)
	}
	if cachePath != staleCache {
		t.Fatalf("cachePath = %q, want %q", cachePath, staleCache)
	}
	if _, err := os.Stat(staleCache); !os.IsNotExist(err) {
		t.Errorf("expected stale core_info.cache to be removed")
	}
	if !fileExists(filepath.Join(probeInfoDir, "mupen64plus_next_gles3_libretro.info")) {
		t.Errorf("expected mupen64plus_next_gles3_libretro.info to be seeded")
	}
	cfgData, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfgBody := string(cfgData)
	for _, want := range []string{
		`libretro_info_path = "` + probeInfoDir + `"`,
		`core_info_cache_enable = "true"`,
		`network_cmd_enable = "true"`,
		`config_save_on_exit = "false"`,
	} {
		if !strings.Contains(cfgBody, want) {
			t.Errorf("missing %q in probe cfg:\n%s", want, cfgBody)
		}
	}

	// Verify [Core Restore] log line detection.
	logPath := filepath.Join(tmp, "retroarch.log")
	_ = os.WriteFile(logPath, []byte(
		"[INFO] [Core Restore] Selected backup core file is already installed: \"/data/user/0/com.retroarch.aarch64/cores/mupen64plus_next_gles3_libretro_android.so\".\n",
	), 0o644)
	loaded := scanCoreLoadsFromLog(logPath)
	if !loaded["mupen64plus_next"] {
		t.Errorf("expected mupen64plus_next from [Core Restore] log line, got %+v", loaded)
	}
}
