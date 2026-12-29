package emu

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	DefaultLinuxAArch64BuildbotURL = "https://buildbot.libretro.com/nightly/linux/aarch64/latest"
	DefaultAndroidArm64BuildbotURL = "https://buildbot.libretro.com/nightly/android/latest/arm64-v8a"
	DefaultCoreInfoBaseURL         = "https://raw.githubusercontent.com/libretro/libretro-core-info/master"
)

// CoreDisplayNames maps libretro core short names to official RetroArch Online Updater labels.
var CoreDisplayNames = map[string]string{
	"mgba":              "Nintendo - Game Boy Advance (mGBA)",
	"gpsp":              "Nintendo - Game Boy Advance (gpSP)",
	"gambatte":          "Nintendo - Game Boy / Color (Gambatte)",
	"sameboy":           "Nintendo - Game Boy / Color (SameBoy)",
	"snes9x":            "Nintendo - SNES / SFC (Snes9x)",
	"bsnes":             "Nintendo - SNES / SFC (bsnes)",
	"fceumm":            "Nintendo - NES / Famicom (FCEUmm)",
	"nestopia":          "Nintendo - NES / Famicom (Nestopia)",
	"genesis_plus_gx":   "Sega - MS/GG/MD/CD (Genesis Plus GX)",
	"picodrive":         "Sega - MS/GG/MD/CD/32X (PicoDrive)",
	"pcsx_rearmed":      "Sony - PlayStation (PCSX ReARMed)",
	"swanstation":       "Sony - PlayStation (SwanStation)",
	"ppsspp":            "Sony - PlayStation Portable (PPSSPP)",
	"mupen64plus_next":  "Nintendo - Nintendo 64 (Mupen64Plus-Next)",
	"melondsds":         "Nintendo - DS (melonDS DS)",
	"desmume":           "Nintendo - DS (DeSmuME)",
	"flycast":           "Sega - Dreamcast/NAOMI (Flycast)",
	"fbneo":             "Arcade (FinalBurn Neo)",
	"mame2003_plus":     "Arcade (MAME 2003-Plus)",
	"mednafen_pce_fast": "NEC - PC Engine / CD (Beetle PCE Fast)",
	"mednafen_ngp":      "SNK - Neo Geo Pocket / Color (Beetle NeoPop)",
	"mednafen_wswan":    "Bandai - WonderSwan / Color (Beetle Cygne)",
	"mednafen_vb":       "Nintendo - Virtual Boy (Beetle VB)",
	"stella":            "Atari - 2600 (Stella)",
	"handy":             "Atari - Lynx (Handy)",
	"yabasanshiro":      "Sega - Saturn (YabaSanshiro)",
	"dolphin":           "Nintendo - GameCube / Wii (Dolphin)",
	"citra":             "Nintendo - 3DS (Citra)",
	"opera":             "The 3DO Company - 3DO (Opera)",
	"dosbox_pure":       "DOS (DOSBox-pure)",
	"scummvm":           "ScummVM",
	"fake08":            "PICO-8 (FAKE-08)",
	"pokemini":          "Nintendo - Pokemon Mini (PokeMini)",
}

func CanonicalCoreName(core string) string {
	c := strings.ToLower(strings.TrimSpace(core))
	c = strings.TrimSuffix(c, "_libretro_android.so")
	c = strings.TrimSuffix(c, "_libretro.so")
	c = strings.TrimSuffix(c, "_libretro")
	if c == "pcsx_rearmed32" {
		return "pcsx_rearmed"
	}
	return c
}

func RetroArchCoreDisplayLabel(core string) string {
	c := CanonicalCoreName(core)
	if lbl, ok := CoreDisplayNames[c]; ok {
		return lbl
	}
	return c
}

func AndroidCoreFileName(core string) string {
	c := CanonicalCoreName(core)
	if c == "" {
		return ""
	}
	if c == "mupen64plus_next" {
		c = "mupen64plus_next_gles3"
	}
	return c + "_libretro_android.so"
}

func AndroidCoreInfoFileName(core string) string {
	so := AndroidCoreFileName(core)
	if so == "" {
		return ""
	}
	return strings.TrimSuffix(so, "_android.so") + ".info"
}

func LinuxCoreFileName(core string) string {
	c := CanonicalCoreName(core)
	if c == "" {
		return ""
	}
	return c + "_libretro.so"
}

// DownloadLibretroCore downloads and extracts a libretro core from Buildbot (or custom baseURL)
// into destDir atomically. target must be "linux_aarch64" or "android_arm64".
func DownloadLibretroCore(ctx context.Context, baseURL, target, coreName, destDir string) (string, error) {
	canonical := CanonicalCoreName(coreName)
	if canonical == "" {
		return "", fmt.Errorf("empty core name")
	}
	useDefaultBase := strings.TrimSpace(baseURL) == ""
	var soName string
	var perm os.FileMode
	switch target {
	case "linux_aarch64":
		if useDefaultBase {
			baseURL = DefaultLinuxAArch64BuildbotURL
		}
		soName = LinuxCoreFileName(canonical)
		perm = 0o755
	case "android_arm64":
		if useDefaultBase {
			baseURL = DefaultAndroidArm64BuildbotURL
		}
		soName = AndroidCoreFileName(canonical)
		perm = 0o644
	default:
		return "", fmt.Errorf("unsupported core target %q", target)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", fmt.Errorf("mkdir %s: %w", destDir, err)
	}

	zipURL := strings.TrimRight(baseURL, "/") + "/" + soName + ".zip"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, zipURL, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch %s: %w", soName, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("buildbot HTTP %d for %s", resp.StatusCode, soName)
	}

	tmpZip, err := os.CreateTemp(destDir, ".romm-core-*.zip.tmp")
	if err != nil {
		return "", err
	}
	tmpZipPath := tmpZip.Name()
	defer os.Remove(tmpZipPath)
	if _, err := io.Copy(tmpZip, resp.Body); err != nil {
		_ = tmpZip.Close()
		return "", fmt.Errorf("download %s: %w", soName, err)
	}
	_ = tmpZip.Close()

	zr, err := zip.OpenReader(tmpZipPath)
	if err != nil {
		return "", fmt.Errorf("open zip %s: %w", soName, err)
	}
	defer zr.Close()

	destPath := filepath.Join(destDir, soName)
	var found *zip.File
	for _, f := range zr.File {
		base := filepath.Base(f.Name)
		if base == soName || strings.HasSuffix(base, ".so") {
			found = f
			break
		}
	}
	if found == nil {
		return "", fmt.Errorf("archive for %s did not contain a .so library", soName)
	}
	rc, err := found.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()

	tmpOut := destPath + ".tmp"
	out, err := os.OpenFile(tmpOut, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(out, rc)
	_ = out.Sync()
	closeErr := out.Close()
	if err != nil || closeErr != nil {
		_ = os.Remove(tmpOut)
		if err != nil {
			return "", err
		}
		return "", closeErr
	}
	if n <= 1024 {
		_ = os.Remove(tmpOut)
		return "", fmt.Errorf("extracted %s is unexpectedly small (%d bytes)", soName, n)
	}
	if err := os.Rename(tmpOut, destPath); err != nil {
		_ = os.Remove(tmpOut)
		return "", err
	}

	// Best-effort fetch .info metadata for Linux & Android cores when using live Buildbot so version display stays accurate.
	if (target == "linux_aarch64" || target == "android_arm64") && useDefaultBase {
		_ = FetchCoreInfoMetadata(ctx, canonical, destDir)
		if target == "android_arm64" {
			_ = FetchAndroidCoreInfoMetadata(ctx, canonical, destDir)
		}
	}

	return destPath, nil
}

// FetchAndroidCoreInfoMetadata downloads the Android-specific .info filename when it differs
// from the canonical Linux name (e.g. mupen64plus_next_gles3_libretro.info).
func FetchAndroidCoreInfoMetadata(ctx context.Context, coreName, destDir string) error {
	canonical := CanonicalCoreName(coreName)
	if canonical == "" {
		return fmt.Errorf("empty core name")
	}
	androidInfo := AndroidCoreInfoFileName(canonical)
	if androidInfo == "" || androidInfo == canonical+"_libretro.info" {
		return nil
	}
	return fetchCoreInfoFile(ctx, androidInfo, destDir)
}

// FetchCoreInfoMetadata downloads <canonical>_libretro.info from libretro-core-info into destDir.
func FetchCoreInfoMetadata(ctx context.Context, coreName, destDir string) error {
	canonical := CanonicalCoreName(coreName)
	if canonical == "" {
		return fmt.Errorf("empty core name")
	}
	return fetchCoreInfoFile(ctx, canonical+"_libretro.info", destDir)
}

func fetchCoreInfoFile(ctx context.Context, fileName, destDir string) error {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	infoURL := DefaultCoreInfoBaseURL + "/" + fileName
	fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ireq, err := http.NewRequestWithContext(fctx, http.MethodGet, infoURL, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 10 * time.Second}
	iresp, err := client.Do(ireq)
	if err != nil {
		return err
	}
	defer iresp.Body.Close()
	if iresp.StatusCode < 200 || iresp.StatusCode >= 300 {
		return fmt.Errorf("core info HTTP %d for %s", iresp.StatusCode, fileName)
	}
	data, err := io.ReadAll(io.LimitReader(iresp.Body, 256*1024))
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return fmt.Errorf("empty core info for %s", fileName)
	}
	return WriteFileAtomic(filepath.Join(destDir, fileName), data, 0o644)
}
