package syncer

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createTestZip(t *testing.T, zipPath string, files map[string]string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("create zip: %v", err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	_ = f.Close()
}

func TestRetroArchConfigManagerCRUDAndSecurity(t *testing.T) {
	tmp := t.TempDir()
	storageRoot := filepath.Join(tmp, "RomM-Sync")
	raRoot := filepath.Join(tmp, "RetroArch")

	// 1. List should always include user-overrides.cfg and retroarch-session.cfg even before creation.
	files := ListRetroArchConfigFiles(storageRoot, raRoot)
	if len(files) != 2 || files[0].Category != "user_override" || files[1].Category != "session_cfg" || files[1].ReadOnly {
		t.Fatalf("unexpected initial list: %+v", files)
	}

	// 2. Read nonexistent user-overrides.cfg returns starter template.
	starter, err := ReadRetroArchConfigFile(storageRoot, raRoot, files[0].Path)
	if err != nil || !strings.Contains(starter, "User RetroArch Overrides") {
		t.Fatalf("unexpected starter content: err=%v content=%q", err, starter)
	}

	// 3. Save, overwrite (creates .bak), and restore backup.
	if err := SaveRetroArchConfigFile(storageRoot, raRoot, files[0].Path, `video_driver = "vulkan"`); err != nil {
		t.Fatalf("save v1: %v", err)
	}
	if err := SaveRetroArchConfigFile(storageRoot, raRoot, files[0].Path, `video_driver = "gl"`); err != nil {
		t.Fatalf("save v2: %v", err)
	}
	got, err := ReadRetroArchConfigFile(storageRoot, raRoot, files[0].Path)
	if err != nil || strings.TrimSpace(got) != `video_driver = "gl"` {
		t.Fatalf("expected v2, got %q (err=%v)", got, err)
	}
	restored, err := RestoreRetroArchConfigBackup(storageRoot, raRoot, files[0].Path)
	if err != nil || strings.TrimSpace(restored) != `video_driver = "vulkan"` {
		t.Fatalf("expected restored v1, got %q (err=%v)", restored, err)
	}

	// 4. Create new core .opt file and verify it appears in list.
	optPath, err := CreateRetroArchConfigFile(storageRoot, raRoot, "Mupen64Plus-Next", "opt")
	if err != nil {
		t.Fatalf("CreateRetroArchConfigFile: %v", err)
	}
	if !strings.HasSuffix(optPath, filepath.Join("config", "Mupen64Plus-Next", "Mupen64Plus-Next.opt")) {
		t.Fatalf("unexpected opt path: %s", optPath)
	}
	files = ListRetroArchConfigFiles(storageRoot, raRoot)
	foundOpt := false
	for _, f := range files {
		if f.Path == optPath && f.Category == "core_opt" && f.Exists {
			foundOpt = true
		}
	}
	if !foundOpt {
		t.Fatalf("expected created opt in list: %+v", files)
	}

	// 5. Security: reject outside paths and refuse deleting retroarch-session.cfg/retroarch.cfg;
	// allow editing retroarch-session.cfg and mark it user-edited.
	if err := SaveRetroArchConfigFile(storageRoot, raRoot, filepath.Join(tmp, "outside.cfg"), "bad=1"); err == nil {
		t.Fatalf("expected outside path to be rejected")
	}
	sessionCfg := SessionConfigPath(storageRoot)
	if err := SaveRetroArchConfigFile(storageRoot, raRoot, sessionCfg, `video_driver = "vulkan"`+"\n"+`savestate_auto_load = "false"`+"\n"); err != nil {
		t.Fatalf("expected editing retroarch-session.cfg to succeed, got %v", err)
	}
	if !IsSessionConfigUserEdited(sessionCfg) {
		t.Fatalf("expected user-edited marker to be created for retroarch-session.cfg")
	}
	if err := DeleteRetroArchConfigFile(storageRoot, raRoot, sessionCfg); err == nil {
		t.Fatalf("expected deleting retroarch-session.cfg to be rejected")
	}
	if err := DeleteRetroArchConfigFile(storageRoot, raRoot, filepath.Join(raRoot, "retroarch.cfg")); err == nil {
		t.Fatalf("expected deleting retroarch.cfg to be rejected")
	}

	// 6. ReadUserOverridesLines ignores comments and blanks.
	lines := ReadUserOverridesLines(storageRoot)
	if len(lines) != 1 || lines[0] != `video_driver = "vulkan"` {
		t.Fatalf("unexpected ReadUserOverridesLines: %+v", lines)
	}
}

func TestRetroArchZipImportAutoAndZipSlip(t *testing.T) {
	tmp := t.TempDir()
	storageRoot := filepath.Join(tmp, "RomM-Sync")
	raRoot := filepath.Join(tmp, "RetroArch")

	// Pre-create an existing .opt file to verify overwrite backup.
	existingOpt := filepath.Join(raRoot, "config", "Mupen64Plus-Next", "Mupen64Plus-Next.opt")
	_ = os.MkdirAll(filepath.Dir(existingOpt), 0o755)
	_ = os.WriteFile(existingOpt, []byte("mupen64plus-rdp-plugin = \"gliden64\"\n"), 0o644)

	zipPath := filepath.Join(tmp, "fix-pack.zip")
	createTestZip(t, zipPath, map[string]string{
		"fix-pack/config/Mupen64Plus-Next/Mupen64Plus-Next.opt": "mupen64plus-rdp-plugin = \"parallel\"\n",
		"fix-pack/user-overrides.cfg":                           "video_driver = \"vulkan\"\n",
		"fix-pack/system/gba_bios.bin":                          "BIOSDATA",
		"fix-pack/mupen64plus_next_gles3_libretro_android.so":   "ELF",
		"fix-pack/__MACOSX/._junk":                              "junk",
		"../../evil.txt":                                        "escape",
	})

	preview, err := PreviewRetroArchZipImport(zipPath, storageRoot, raRoot, "auto")
	if err != nil {
		t.Fatalf("PreviewRetroArchZipImport: %v", err)
	}
	if preview.TotalFiles != 4 {
		t.Fatalf("expected 4 valid files, got %d: %+v", preview.TotalFiles, preview.Entries)
	}
	if preview.OverwriteCount != 1 {
		t.Fatalf("expected 1 overwrite, got %d", preview.OverwriteCount)
	}

	res, err := ApplyRetroArchZipImport(zipPath, storageRoot, raRoot, "auto")
	if err != nil {
		t.Fatalf("ApplyRetroArchZipImport: %v", err)
	}
	if res.ImportedFiles != 4 || res.BackedUpFiles != 1 || res.MirroredBIOS != 1 || !res.HasCoreSo {
		t.Fatalf("unexpected import result: %+v", res)
	}

	// Verify overwritten .opt was backed up and replaced.
	newOpt, _ := os.ReadFile(existingOpt)
	bakOpt, _ := os.ReadFile(existingOpt + ".bak")
	if !strings.Contains(string(newOpt), "parallel") || !strings.Contains(string(bakOpt), "gliden64") {
		t.Fatalf("opt replace/backup mismatch: new=%q bak=%q", string(newOpt), string(bakOpt))
	}

	// Verify BIOS mirrored to RomM-Sync/bios/gba_bios.bin.
	biosMirror, err := os.ReadFile(filepath.Join(storageRoot, "bios", "gba_bios.bin"))
	if err != nil || string(biosMirror) != "BIOSDATA" {
		t.Fatalf("expected BIOS mirror, err=%v data=%q", err, string(biosMirror))
	}

	// Verify .so landed in RomM-Sync/cores/.
	if _, err := os.Stat(filepath.Join(storageRoot, "cores", "mupen64plus_next_gles3_libretro_android.so")); err != nil {
		t.Fatalf("expected .so in cores dir: %v", err)
	}

	// Verify user-overrides.cfg landed in RomM-Sync/retroarch/.
	uo, err := os.ReadFile(UserOverridesConfigPath(storageRoot))
	if err != nil || !strings.Contains(string(uo), "vulkan") {
		t.Fatalf("expected user-overrides.cfg, err=%v data=%q", err, string(uo))
	}
}


func TestSessionConfigEditsSurviveLaunchAndReset(t *testing.T) {
	tmp := t.TempDir()
	storageRoot := filepath.Join(tmp, "RomM-Sync")
	cfgPath := SessionConfigPath(storageRoot)
	content := strings.Join([]string{
		"# My custom session config",
		`video_driver = "vulkan"`,
		`custom_flag = "yes"`,
		`savestate_auto_load = "false"`,
		`#include "/storage/emulated/0/Android/data/old.pkg/files/retroarch.cfg"`,
		"",
	}, "\n")
	if err := SaveRetroArchConfigFile(storageRoot, filepath.Join(tmp, "RetroArch"), cfgPath, content); err != nil {
		t.Fatalf("save session cfg: %v", err)
	}
	if err := WriteManagedAndroidRetroArchConfigWithOpts(
		cfgPath,
		filepath.Join(storageRoot, "roms", "gba"),
		filepath.Join(storageRoot, "savestates", "gba"),
		filepath.Join(storageRoot, "bios"),
		"com.retroarch.aarch64",
		true,
		AndroidRetroArchOptions{},
	); err != nil {
		t.Fatalf("WriteManagedAndroidRetroArchConfigWithOpts: %v", err)
	}
	gotBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read merged session cfg: %v", err)
	}
	got := string(gotBytes)
	for _, want := range []string{
		"# My custom session config",
		`video_driver = "vulkan"`,
		`custom_flag = "yes"`,
		`savestate_auto_load = "true"`,
		filepath.Join(storageRoot, "roms", "gba"),
		filepath.Join(storageRoot, "savestates", "gba"),
		`#include "/storage/emulated/0/Android/data/com.retroarch.aarch64/files/retroarch.cfg"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("merged session cfg missing %q:\n%s", want, got)
		}
	}
	resetOut, err := ResetRetroArchSessionConfig(storageRoot, "com.retroarch.aarch64", AndroidRetroArchOptions{})
	if err != nil {
		t.Fatalf("ResetRetroArchSessionConfig: %v", err)
	}
	if IsSessionConfigUserEdited(cfgPath) {
		t.Fatalf("expected marker cleared after reset")
	}
	if strings.Contains(resetOut, `custom_flag = "yes"`) {
		t.Fatalf("expected custom_flag removed after reset:\n%s", resetOut)
	}
}

func TestExportRetroArchConfigZipRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	storageRoot := filepath.Join(tmp, "RomM-Sync")
	raRoot := filepath.Join(tmp, "RetroArch")
	_ = SaveRetroArchConfigFile(storageRoot, raRoot, UserOverridesConfigPath(storageRoot), `video_driver = "vulkan"`)
	_ = SaveRetroArchConfigFile(storageRoot, raRoot, SessionConfigPath(storageRoot), `custom_session = "1"`)
	_ = os.MkdirAll(filepath.Join(raRoot, "config", "mGBA"), 0o755)
	_ = os.WriteFile(filepath.Join(raRoot, "config", "mGBA", "mGBA.opt"), []byte(`mgba_frameskip = "0"`+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(raRoot, "config", "mGBA", "mGBA.opt.bak"), []byte("ignore\n"), 0o644)
	_ = os.WriteFile(filepath.Join(raRoot, "retroarch.cfg"), []byte(`audio_enable = "true"`+"\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(raRoot, "shaders"), 0o755)
	_ = os.WriteFile(filepath.Join(raRoot, "shaders", "test.glsl"), []byte("shader"), 0o644)

	outZip := filepath.Join(tmp, "exports", "ra-configs.zip")
	res, err := ExportRetroArchConfigZip(storageRoot, raRoot, outZip, "configs")
	if err != nil {
		t.Fatalf("ExportRetroArchConfigZip configs: %v", err)
	}
	if res.ExportedFiles != 4 {
		t.Fatalf("expected 4 files (no .bak, no shaders), got %+v", res)
	}

	// Round-trip import into a clean target root.
	dstStorage := filepath.Join(tmp, "dst", "RomM-Sync")
	dstRA := filepath.Join(tmp, "dst", "RetroArch")
	imp, err := ApplyRetroArchZipImport(outZip, dstStorage, dstRA, "auto")
	if err != nil {
		t.Fatalf("round-trip ApplyRetroArchZipImport: %v", err)
	}
	if imp.ImportedFiles != 4 {
		t.Fatalf("expected 4 imported files, got %+v", imp)
	}
	if !IsSessionConfigUserEdited(SessionConfigPath(dstStorage)) {
		t.Fatalf("expected imported retroarch-session.cfg to keep user-edited marker")
	}
	if _, err := os.Stat(filepath.Join(dstRA, "config", "mGBA", "mGBA.opt")); err != nil {
		t.Fatalf("expected imported mGBA.opt: %v", err)
	}

	// configs_assets includes shaders too.
	outAssets := filepath.Join(tmp, "exports", "ra-assets.zip")
	res2, err := ExportRetroArchConfigZip(storageRoot, raRoot, outAssets, "configs_assets")
	if err != nil {
		t.Fatalf("ExportRetroArchConfigZip configs_assets: %v", err)
	}
	if res2.ExportedFiles != 5 {
		t.Fatalf("expected 5 files including shader, got %+v", res2)
	}
}

func TestUserOverridesMergeIntoUserEditedSessionConfig(t *testing.T) {
	tmp := t.TempDir()
	storageRoot := filepath.Join(tmp, "RomM-Sync")
	raRoot := filepath.Join(tmp, "RetroArch")
	cfgPath := SessionConfigPath(storageRoot)

	// User edits session cfg AND adds fastforward_ratio in user-overrides.cfg.
	_ = SaveRetroArchConfigFile(storageRoot, raRoot, cfgPath, `video_driver = "vulkan"`+"\n"+`#include "/old/retroarch.cfg"`+"\n")
	_ = SaveRetroArchConfigFile(storageRoot, raRoot, UserOverridesConfigPath(storageRoot), `fastforward_ratio = "3.000000"`+"\n"+`video_driver = "gl"`+"\n")

	if err := WriteManagedAndroidRetroArchConfigWithOpts(
		cfgPath,
		filepath.Join(storageRoot, "roms", "gb"),
		filepath.Join(storageRoot, "savestates", "gb"),
		filepath.Join(storageRoot, "bios"),
		"com.retroarch.aarch64",
		false,
		AndroidRetroArchOptions{},
	); err != nil {
		t.Fatalf("WriteManagedAndroidRetroArchConfigWithOpts: %v", err)
	}
	gotBytes, _ := os.ReadFile(cfgPath)
	got := string(gotBytes)
	if !strings.Contains(got, `fastforward_ratio = "3.000000"`) {
		t.Fatalf("expected fastforward_ratio merged from user-overrides.cfg:\n%s", got)
	}
	// Existing session cfg value takes precedence over user-overrides.cfg.
	if !strings.Contains(got, `video_driver = "vulkan"`) || strings.Contains(got, `video_driver = "gl"`) {
		t.Fatalf("expected session cfg video_driver=vulkan to stay dominant:\n%s", got)
	}
}

func TestApplyRecommendedSaveConfigAndUnclippedLabel(t *testing.T) {
	tmp := t.TempDir()
	storageRoot := filepath.Join(tmp, "RomM-Sync")
	raRoot := filepath.Join(tmp, "RetroArch")
	_ = SaveRetroArchConfigFile(storageRoot, raRoot, UserOverridesConfigPath(storageRoot), `fastforward_ratio = "3.000000"`+"\n")
	summary, err := ApplyRecommendedSaveConfig(storageRoot, raRoot, "com.retroarch.aarch64", AndroidRetroArchOptions{})
	if err != nil {
		t.Fatalf("ApplyRecommendedSaveConfig: %v", err)
	}
	if !strings.Contains(summary, "Applied recommended save config") {
		t.Fatalf("unexpected summary: %q", summary)
	}
	uo, _ := os.ReadFile(UserOverridesConfigPath(storageRoot))
	for _, want := range []string{`fastforward_ratio = "3.000000"`, `savefiles_in_content_dir = "true"`, `savestate_auto_save = "false"`, `autosave_interval = "5"`} {
		if !strings.Contains(string(uo), want) {
			t.Fatalf("user-overrides.cfg missing %q:\n%s", want, string(uo))
		}
	}
	if got := FormatDeviceLabel("Samsung Galaxy Model Ultra Long Edition", "", ""); got != "Model Ultra Long Edition" {
		t.Fatalf("expected unclipped label, got %q", got)
	}
}
