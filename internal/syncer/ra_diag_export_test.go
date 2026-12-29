package syncer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildRetroArchDiagHeader(t *testing.T) {
	tmp := t.TempDir()
	appDir := filepath.Join(tmp, "app")
	storageRoot := filepath.Join(tmp, "storage")
	raRoot := filepath.Join(tmp, "RetroArch")

	_ = os.MkdirAll(appDir, 0o755)
	_ = os.MkdirAll(filepath.Join(storageRoot, "cores"), 0o755)
	_ = os.MkdirAll(filepath.Join(storageRoot, "retroarch"), 0o755)
	_ = os.MkdirAll(filepath.Join(storageRoot, "logs"), 0o755)
	_ = os.MkdirAll(filepath.Join(raRoot, "config", "Mupen64Plus-Next"), 0o755)

	// Cached core metadata & downloaded .so
	SaveDetectedAndroidCores(filepath.Join(appDir, "detected_retroarch_cores.json"), map[string]AndroidDetectedCore{
		"mupen64plus_next": {
			CoreName:    "mupen64plus_next",
			DisplayName: "Mupen64Plus-Next",
			Version:     "2.6",
			InRetroArch: true,
			Source:      "core_info.cache",
		},
	})
	_ = os.WriteFile(filepath.Join(storageRoot, "cores", "mgba_libretro_android.so"), []byte("ELF"), 0o644)

	// Session config
	_ = os.WriteFile(filepath.Join(storageRoot, "retroarch", "retroarch-session.cfg"), []byte(
		"config_save_on_exit = \"false\"\nsavestate_file_compression = \"false\"\n",
	), 0o644)

	// RetroArch main cfg with both whitelisted and ignored keys + secret
	_ = os.WriteFile(filepath.Join(raRoot, "retroarch.cfg"), []byte(strings.Join([]string{
		`video_driver = "vulkan"`,
		`menu_driver = "glui"`,
		`savefiles_in_content_dir = "true"`,
		`system_directory = "/storage/emulated/0/RomM-Sync/bios"`,
		`cheevos_password = "supersecretpassword"`,
		`cheevos_token = "secrettoken123"`,
		`unrelated_key = "should-not-appear"`,
	}, "\n")+"\n"), 0o644)

	// Core options and small override
	_ = os.WriteFile(filepath.Join(raRoot, "config", "Mupen64Plus-Next", "Mupen64Plus-Next.opt"), []byte(
		"mupen64plus-rdp-plugin = \"parallel\"\n",
	), 0o644)
	_ = os.WriteFile(filepath.Join(raRoot, "config", "Mupen64Plus-Next", "Mario Kart 64.cfg"), []byte(
		"savestate_auto_load = \"true\"\n",
	), 0o644)

	// RetroArch log with >30 matching lines to verify tail capping
	var logLines []string
	for i := 0; i < 40; i++ {
		logLines = append(logLines, fmt.Sprintf("[INFO] [Video] frame line %d", i))
	}
	logLines = append(logLines, "[ERROR] [State] failed to load state")
	logLines = append(logLines, "[INFO] unrelated noise line")
	_ = os.WriteFile(filepath.Join(storageRoot, "logs", "retroarch.log"), []byte(strings.Join(logLines, "\n")+"\n"), 0o644)

	out := BuildRetroArchDiagHeader(RetroArchDiagOptions{
		AppDir:         appDir,
		StorageRoot:    storageRoot,
		RetroArchRoot:  raRoot,
		RetroArchPkg:   "com.retroarch.aarch64",
		AndroidSummary: "app_version=0.5.11-android\ntoken=abc123\npassword=xyz",
		ConfigSummary:  "server_host=romm.example.com\nplay_button_mode=save",
	})

	for _, want := range []string{
		"[App & Settings]",
		"app_version=0.5.11-android",
		"server_host=romm.example.com",
		"token= [REDACTED]",
		"password= [REDACTED]",
		"[Detected RetroArch Cores]",
		"core=mupen64plus_next",
		"mgba_libretro_android.so (3 bytes)",
		"[RomM-Sync Session Config]",
		`config_save_on_exit = "false"`,
		"[RetroArch Main Config (Filtered)]",
		`video_driver = "vulkan"`,
		`menu_driver = "glui"`,
		`savefiles_in_content_dir = "true"`,
		"[RetroArch Core Options & Overrides]",
		`mupen64plus-rdp-plugin = "parallel"`,
		"Mario Kart 64.cfg",
		`savestate_auto_load = "true"`,
		"[RetroArch Log Tail]",
		"[ERROR] [State] failed to load state",
		"frame line 39",
		"matched 30 line(s)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("diagnostic header missing %q:\n%s", want, out)
		}
	}

	for _, forbidden := range []string{
		"abc123",
		"supersecretpassword",
		"secrettoken123",
		"unrelated_key",
		"frame line 0",
		"unrelated noise line",
	} {
		if strings.Contains(out, forbidden) {
			t.Errorf("diagnostic header leaked/included %q:\n%s", forbidden, out)
		}
	}
}
