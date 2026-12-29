package syncer

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"romm-sync/internal/emu"
)

// AndroidDetectedCore describes a libretro core discovered on Android either from
// RetroArch's shared-storage footprint, persisted runtime log hits, or RomM-Sync's
// downloaded .so folder.
type AndroidDetectedCore struct {
	CoreName     string `json:"core_name"`
	DisplayName  string `json:"display_name"`
	Version      string `json:"version,omitempty"`
	InRetroArch  bool   `json:"in_retroarch"`
	DownloadedSo bool   `json:"downloaded_so"`
	Source       string `json:"source,omitempty"`
}

var (
	reRALoadingCoreLine = regexp.MustCompile(`(?i)Loading dynamic libretro core from:\s*"([^"]+)"`)
	reRACoreRestoreLine = regexp.MustCompile(`(?i)Selected backup core file is already installed:\s*"([^"]+)"`)
)

func buildDisplayNameToCoreMap() map[string]string {
	out := make(map[string]string, len(emu.CoreDisplayNames)*2)
	for core := range emu.CoreDisplayNames {
		canon := emu.CanonicalCoreName(core)
		if canon == "" {
			continue
		}
		if disp := RetroArchCoreDisplayName(canon); disp != "" {
			out[strings.ToLower(disp)] = canon
		}
		out[strings.ToLower(canon)] = canon
	}
	for _, extra := range []string{
		"vba_next", "vbam", "duckstation", "melonds", "desmume2015",
		"parallel_n64", "mednafen_pce", "mednafen_supergrafx", "mednafen_pcfx",
		"prosystem", "cap32", "bluemsx", "fuse", "vecx", "neocd",
	} {
		if disp := RetroArchCoreDisplayName(extra); disp != "" {
			out[strings.ToLower(disp)] = extra
		}
	}
	aliases := map[string]string{
		"mupen64plus-next gles3":  "mupen64plus_next",
		"mupen64plus-next opengl": "mupen64plus_next",
		"mupen64plus-next gles2":  "mupen64plus_next",
		"pcsx rearmed":            "pcsx_rearmed",
		"pcsx-rearmed":            "pcsx_rearmed",
		"genesis plus gx":         "genesis_plus_gx",
		"genesis_plus_gx":         "genesis_plus_gx",
		"melonds ds":              "melondsds",
		"melonds":                 "melondsds",
		"beetle pce fast":         "mednafen_pce_fast",
		"mednafen pce fast":       "mednafen_pce_fast",
		"finalburn neo":           "fbneo",
		"fbneo":                   "fbneo",
		"mame 2003-plus":          "mame2003_plus",
		"dosbox-pure":             "dosbox_pure",
		"dosbox pure":             "dosbox_pure",
		"yabasanshiro":            "yabasanshiro",
		"yaba sanshiro":           "yabasanshiro",
	}
	for k, v := range aliases {
		out[k] = v
	}
	return out
}

var coreOptionPrefixes = []struct {
	prefix string
	core   string
}{
	{"mupen64plus-", "mupen64plus_next"},
	{"gambatte_", "gambatte"},
	{"mgba_", "mgba"},
	{"pcsx_rearmed_", "pcsx_rearmed"},
	{"snes9x_", "snes9x"},
	{"fceumm_", "fceumm"},
	{"genesis_plus_gx_", "genesis_plus_gx"},
	{"picodrive_", "picodrive"},
	{"ppsspp_", "ppsspp"},
	{"flycast_", "flycast"},
	{"melonds_", "melondsds"},
	{"swanstation_", "swanstation"},
	{"sameboy_", "sameboy"},
	{"gpsp_", "gpsp"},
	{"fbneo-", "fbneo"},
	{"pce_fast_", "mednafen_pce_fast"},
	{"stella_", "stella"},
	{"handy_", "handy"},
	{"dosbox_pure_", "dosbox_pure"},
	{"bsnes_", "bsnes"},
	{"nestopia_", "nestopia"},
	{"desmume_", "desmume"},
}

func scanCoreLoadsFromLog(logPath string) map[string]bool {
	loaded := map[string]bool{}
	f, err := os.Open(logPath)
	if err != nil {
		return loaded
	}
	defer f.Close()
	var pendingCore string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 16*1024), 256*1024)
	for sc.Scan() {
		line := sc.Text()
		low := strings.ToLower(line)
		if m := reRALoadingCoreLine.FindStringSubmatch(line); len(m) == 2 {
			if pendingCore != "" {
				loaded[pendingCore] = true
			}
			pendingCore = normalizeAndroidCoreFromFile(m[1])
			continue
		}
		if m := reRACoreRestoreLine.FindStringSubmatch(line); len(m) == 2 {
			if c := normalizeAndroidCoreFromFile(m[1]); c != "" {
				loaded[c] = true
			}
			continue
		}
		if pendingCore != "" && (strings.Contains(low, "failed to open libretro core") || strings.Contains(low, "cannot open shared object")) {
			pendingCore = ""
		}
	}
	if pendingCore != "" {
		loaded[pendingCore] = true
	}
	return loaded
}

func parseCoreInfoDisplayVersion(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if strings.TrimSpace(k) == "display_version" {
			return strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return ""
}

func normalizeAndroidCoreFromFile(name string) string {
	base := strings.ToLower(strings.TrimSpace(filepath.Base(name)))
	if !strings.HasSuffix(base, ".so") {
		return ""
	}
	if base == "mupen64plus_next_gles3_libretro_android.so" {
		return "mupen64plus_next"
	}
	return emu.CanonicalCoreName(base)
}

func readDetectedCoresCache(cachePath string) map[string]AndroidDetectedCore {
	out := map[string]AndroidDetectedCore{}
	if strings.TrimSpace(cachePath) == "" {
		return out
	}
	data, err := os.ReadFile(cachePath)
	if err != nil || len(data) == 0 {
		return out
	}
	_ = json.Unmarshal(data, &out)
	if out == nil {
		out = map[string]AndroidDetectedCore{}
	}
	return out
}

// RecordAndroidRetroArchCoreLoaded persists a runtime-verified RetroArch core load into cachePath.
func RecordAndroidRetroArchCoreLoaded(cachePath, core, version string) {
	cachePath = strings.TrimSpace(cachePath)
	canon := emu.CanonicalCoreName(core)
	if cachePath == "" || canon == "" {
		return
	}
	existing := readDetectedCoresCache(cachePath)
	cur := existing[canon]
	cur.CoreName = canon
	if cur.DisplayName == "" {
		cur.DisplayName = emu.RetroArchCoreDisplayLabel(canon)
	}
	cur.InRetroArch = true
	if cur.Source == "" || cur.Source == "downloaded_so" {
		cur.Source = "retroarch_log"
	}
	if strings.TrimSpace(version) != "" {
		cur.Version = strings.TrimSpace(version)
	}
	existing[canon] = cur
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		return
	}
	_ = emu.WriteFileAtomic(cachePath, data, 0o644)
}

// ReadAndroidCoreInfoVersion looks up display_version from <raRoot>/info/ first,
// then falls back to <coresDir>/ (downloaded alongside .so from Libretro Buildbot).
func ReadAndroidCoreInfoVersion(raRoot, coresDir, core string) string {
	canon := emu.CanonicalCoreName(core)
	if canon == "" {
		return ""
	}
	infoName := canon + "_libretro.info"
	var candidates []string
	if strings.TrimSpace(raRoot) != "" {
		candidates = append(candidates, filepath.Join(raRoot, "info", infoName))
	}
	if strings.TrimSpace(coresDir) != "" {
		candidates = append(candidates, filepath.Join(coresDir, infoName))
	}
	for _, p := range candidates {
		if v := parseCoreInfoDisplayVersion(p); v != "" {
			return v
		}
	}
	return ""
}

// DetectAndroidRetroArchCores inspects RetroArch shared storage, persisted log cache,
// and RomM-Sync's downloaded cores directory to report real installed/available cores.
func DetectAndroidRetroArchCores(raRoot, coresDir, cachePath string) map[string]AndroidDetectedCore {
	result := map[string]AndroidDetectedCore{}
	ensure := func(canon string) AndroidDetectedCore {
		c := result[canon]
		c.CoreName = canon
		if c.DisplayName == "" {
			c.DisplayName = emu.RetroArchCoreDisplayLabel(canon)
		}
		return c
	}

	// 1. Persisted runtime detections (from previous RetroArch log harvests).
	for k, v := range readDetectedCoresCache(cachePath) {
		canon := emu.CanonicalCoreName(k)
		if canon == "" {
			continue
		}
		c := ensure(canon)
		if v.InRetroArch {
			c.InRetroArch = true
		}
		if v.DownloadedSo {
			c.DownloadedSo = true
		}
		if c.Version == "" && v.Version != "" {
			c.Version = v.Version
		}
		if c.Source == "" && v.Source != "" {
			c.Source = v.Source
		}
		result[canon] = c
	}

	dispToCore := buildDisplayNameToCoreMap()

	if strings.TrimSpace(raRoot) != "" {
		// 2. RetroArch/config/<DisplayName>/*.opt|*.cfg (excluding .romm.bak)
		cfgDir := filepath.Join(raRoot, "config")
		if dirs, err := os.ReadDir(cfgDir); err == nil {
			for _, d := range dirs {
				if !d.IsDir() {
					continue
				}
				canon, ok := dispToCore[strings.ToLower(d.Name())]
				if !ok {
					continue
				}
				files, fErr := os.ReadDir(filepath.Join(cfgDir, d.Name()))
				if fErr != nil {
					continue
				}
				hasCfg := false
				for _, f := range files {
					if f.IsDir() {
						continue
					}
					low := strings.ToLower(f.Name())
					if strings.HasSuffix(low, ".romm.bak") {
						continue
					}
					if strings.HasSuffix(low, ".opt") || strings.HasSuffix(low, ".cfg") || strings.HasSuffix(low, ".rmp") {
						hasCfg = true
						break
					}
				}
				if hasCfg {
					c := ensure(canon)
					c.InRetroArch = true
					if c.Source == "" {
						c.Source = "retroarch_config"
					}
					result[canon] = c
				}
			}
		}

		// 2b. RetroArch/config/retroarch-core-options.cfg option-key prefixes
		coreOptsPath := filepath.Join(cfgDir, "retroarch-core-options.cfg")
		if f, err := os.Open(coreOptsPath); err == nil {
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 0, 16*1024), 256*1024)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				k, _, ok := strings.Cut(line, "=")
				if !ok {
					continue
				}
				kl := strings.ToLower(strings.TrimSpace(k))
				for _, entry := range coreOptionPrefixes {
					if strings.HasPrefix(kl, entry.prefix) {
						c := ensure(entry.core)
						c.InRetroArch = true
						if c.Source == "" {
							c.Source = "retroarch_core_options"
						}
						result[entry.core] = c
						break
					}
				}
			}
			_ = f.Close()
		}

		// 2c. RetroArch/downloads/backups/<core>_libretro*
		backupsDir := filepath.Join(raRoot, "downloads", "backups")
		if entries, err := os.ReadDir(backupsDir); err == nil {
			for _, e := range entries {
				low := strings.ToLower(e.Name())
				idx := strings.Index(low, "_libretro")
				if idx <= 0 {
					continue
				}
				rawName := low[:idx]
				if rawName == "mupen64plus_next_gles3" {
					rawName = "mupen64plus_next"
				}
				canon := emu.CanonicalCoreName(rawName)
				if canon == "" {
					continue
				}
				c := ensure(canon)
				c.InRetroArch = true
				if c.Source == "" {
					c.Source = "retroarch_backup"
				}
				result[canon] = c
			}
		}

		// 2d. RetroArch/downloads/*_libretro_android.so
		raDownloadsDir := filepath.Join(raRoot, "downloads")
		if entries, err := os.ReadDir(raDownloadsDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				low := strings.ToLower(e.Name())
				if !strings.HasSuffix(low, "_libretro_android.so") {
					continue
				}
				fi, sErr := e.Info()
				if sErr != nil || fi.Size() <= 0 {
					continue
				}
				canon := normalizeAndroidCoreFromFile(e.Name())
				if canon == "" {
					continue
				}
				c := ensure(canon)
				c.DownloadedSo = true
				if c.Source == "" {
					c.Source = "downloaded_so"
				}
				result[canon] = c
			}
		}

		// 3. RetroArch/playlists/logs/<DisplayName>/*.lrtl
		lrtlRoot := filepath.Join(raRoot, "playlists", "logs")
		if dirs, err := os.ReadDir(lrtlRoot); err == nil {
			for _, d := range dirs {
				if !d.IsDir() {
					continue
				}
				canon, ok := dispToCore[strings.ToLower(d.Name())]
				if !ok {
					continue
				}
				files, fErr := os.ReadDir(filepath.Join(lrtlRoot, d.Name()))
				if fErr != nil {
					continue
				}
				for _, f := range files {
					if !f.IsDir() && strings.HasSuffix(strings.ToLower(f.Name()), ".lrtl") {
						c := ensure(canon)
						c.InRetroArch = true
						if c.Source == "" {
							c.Source = "retroarch_lrtl"
						}
						result[canon] = c
						break
					}
				}
			}
		}

		// 4. RetroArch/logs/retroarch.log dynamic core loads (skip if immediately failed to open).
		logPath := filepath.Join(raRoot, "logs", "retroarch.log")
		for canon := range scanCoreLoadsFromLog(logPath) {
			if canon == "" {
				continue
			}
			c := ensure(canon)
			c.InRetroArch = true
			if c.Source == "" {
				c.Source = "retroarch_log"
			}
			result[canon] = c
		}

		// 5. RetroArch/info/*_libretro.info versions & core_info.cache.
		infoDir := filepath.Join(raRoot, "info")
		if cachePathFile := filepath.Join(infoDir, "core_info.cache"); fileExists(cachePathFile) {
			if cached, cErr := ParseRetroArchCoreInfoCache(cachePathFile); cErr == nil {
				for canon, dc := range cached {
					mergeDetectedCore(result, canon, dc)
				}
			}
		}
		if files, err := os.ReadDir(infoDir); err == nil {
			for _, f := range files {
				if f.IsDir() || !strings.HasSuffix(strings.ToLower(f.Name()), "_libretro.info") {
					continue
				}
				canon := emu.CanonicalCoreName(strings.TrimSuffix(f.Name(), "_libretro.info"))
				if canon == "" {
					continue
				}
				ver := parseCoreInfoDisplayVersion(filepath.Join(infoDir, f.Name()))
				if ver == "" {
					continue
				}
				c := ensure(canon)
				if c.Version == "" {
					c.Version = ver
				}
				result[canon] = c
			}
		}
	}

	// 6. RomM-Sync probe core_info.cache, logs, and downloaded cores dir (.so + .info).
	if strings.TrimSpace(coresDir) != "" {
		sharedRoot := filepath.Dir(coresDir)
		probeCache := filepath.Join(sharedRoot, "retroarch", "probe_info", "core_info.cache")
		if fileExists(probeCache) {
			if cached, cErr := ParseRetroArchCoreInfoCache(probeCache); cErr == nil {
				for canon, dc := range cached {
					mergeDetectedCore(result, canon, dc)
				}
			}
		}
		for _, logName := range []string{"romm-sync.log", "retroarch.log"} {
			rommLogPath := filepath.Join(sharedRoot, "logs", logName)
			for canon := range scanCoreLoadsFromLog(rommLogPath) {
				if canon == "" {
					continue
				}
				c := ensure(canon)
				c.InRetroArch = true
				if c.Source == "" {
					c.Source = "romm_sync_log"
				}
				result[canon] = c
			}
		}
		if files, err := os.ReadDir(coresDir); err == nil {
			for _, f := range files {
				if f.IsDir() {
					continue
				}
				low := strings.ToLower(f.Name())
				if strings.HasSuffix(low, "_libretro_android.so") {
					fi, sErr := f.Info()
					if sErr != nil || fi.Size() <= 0 {
						continue
					}
					canon := normalizeAndroidCoreFromFile(f.Name())
					if canon == "" {
						continue
					}
					c := ensure(canon)
					c.DownloadedSo = true
					if c.Source == "" {
						c.Source = "downloaded_so"
					}
					result[canon] = c
				} else if strings.HasSuffix(low, "_libretro.info") {
					canon := emu.CanonicalCoreName(strings.TrimSuffix(f.Name(), "_libretro.info"))
					if canon == "" {
						continue
					}
					ver := parseCoreInfoDisplayVersion(filepath.Join(coresDir, f.Name()))
					if ver != "" {
						c := ensure(canon)
						if c.Version == "" {
							c.Version = ver
						}
						result[canon] = c
					}
				}
			}
		}
	}

	return result
}

func raVersionsMatch(local, server string) bool {
	norm := func(v string) string {
		s := strings.ToLower(strings.TrimSpace(v))
		s = strings.TrimSuffix(s, "_git")
		s = strings.TrimSuffix(s, "-git")
		return s
	}
	l := norm(local)
	s := norm(server)
	if l == "" || s == "" {
		return false
	}
	return l == s || strings.HasPrefix(l, s) || strings.HasPrefix(s, l)
}

func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir() && fi.Size() > 0
}

func mergeDetectedCore(dst map[string]AndroidDetectedCore, canon string, src AndroidDetectedCore) {
	cur := dst[canon]
	cur.CoreName = canon
	if cur.DisplayName == "" {
		cur.DisplayName = firstNonEmpty(src.DisplayName, emu.RetroArchCoreDisplayLabel(canon))
	}
	if src.InRetroArch {
		cur.InRetroArch = true
	}
	if src.DownloadedSo {
		cur.DownloadedSo = true
	}
	if src.Version != "" && (cur.Version == "" || src.Source == "retroarch_core_info_cache") {
		cur.Version = src.Version
	}
	if src.Source == "retroarch_core_info_cache" || cur.Source == "" {
		cur.Source = src.Source
	}
	dst[canon] = cur
}

// SaveDetectedAndroidCores merges detected cores into cachePath atomically.
func SaveDetectedAndroidCores(cachePath string, detected map[string]AndroidDetectedCore) {
	cachePath = strings.TrimSpace(cachePath)
	if cachePath == "" || len(detected) == 0 {
		return
	}
	existing := readDetectedCoresCache(cachePath)
	for k, v := range detected {
		canon := emu.CanonicalCoreName(k)
		if canon == "" {
			continue
		}
		mergeDetectedCore(existing, canon, v)
	}
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		return
	}
	_ = emu.WriteFileAtomic(cachePath, data, 0o644)
}

type retroArchCoreInfoCache struct {
	Items []struct {
		DisplayName    string `json:"display_name"`
		DisplayVersion string `json:"display_version"`
		CoreName       string `json:"core_name"`
		CoreFileID     struct {
			Str string `json:"str"`
		} `json:"core_file_id"`
	} `json:"items"`
}

// ParseRetroArchCoreInfoCache reads RetroArch's plain or RZIP-compressed core_info.cache
// and returns every installed core recorded in it.
func ParseRetroArchCoreInfoCache(cacheFilePath string) (map[string]AndroidDetectedCore, error) {
	readPath := cacheFilePath
	if _, isRZIP := emu.DetectRZIPVersion(cacheFilePath); isRZIP {
		tmpFile, err := os.CreateTemp("", "romm-core-cache-*.json")
		if err != nil {
			return nil, err
		}
		tmpPath := tmpFile.Name()
		_ = tmpFile.Close()
		defer os.Remove(tmpPath)
		if _, _, _, err := emu.DecompressRZIPFile(cacheFilePath, tmpPath); err != nil {
			return nil, err
		}
		readPath = tmpPath
	}
	data, err := os.ReadFile(readPath)
	if err != nil {
		return nil, err
	}
	var parsed retroArchCoreInfoCache
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, err
	}
	dispToCore := buildDisplayNameToCoreMap()
	out := make(map[string]AndroidDetectedCore, len(parsed.Items))
	for _, it := range parsed.Items {
		rawID := strings.ToLower(strings.TrimSpace(it.CoreFileID.Str))
		rawID = strings.TrimSuffix(rawID, "_libretro_android")
		rawID = strings.TrimSuffix(rawID, "_libretro")
		if rawID == "mupen64plus_next_gles3" || rawID == "mupen64plus_next_gles2" {
			rawID = "mupen64plus_next"
		}
		canon := emu.CanonicalCoreName(rawID)
		if canon == "" {
			canon = dispToCore[strings.ToLower(strings.TrimSpace(it.CoreName))]
		}
		if canon == "" {
			canon = dispToCore[strings.ToLower(strings.TrimSpace(it.DisplayName))]
		}
		if canon == "" {
			continue
		}
		out[canon] = AndroidDetectedCore{
			CoreName:    canon,
			DisplayName: firstNonEmpty(strings.TrimSpace(it.DisplayName), emu.RetroArchCoreDisplayLabel(canon)),
			Version:     strings.TrimSpace(it.DisplayVersion),
			InRetroArch: true,
			Source:      "retroarch_core_info_cache",
		}
	}
	return out, nil
}

// PrepareRetroArchCoreProbe prepares a temporary probe directory and RetroArch config
// so RetroArch writes its authoritative installed-core list to core_info.cache.
func PrepareRetroArchCoreProbe(sharedRoot, retroarchPkg string, cores []string) (cfgPath, cacheFilePath string, err error) {
	if strings.TrimSpace(retroarchPkg) == "" {
		retroarchPkg = "com.retroarch.aarch64"
	}
	probeInfoDir := filepath.Join(sharedRoot, "retroarch", "probe_info")
	if err := os.MkdirAll(probeInfoDir, 0o755); err != nil {
		return "", "", fmt.Errorf("mkdir probe_info: %w", err)
	}
	cacheFilePath = filepath.Join(probeInfoDir, "core_info.cache")
	_ = os.Remove(cacheFilePath)
	_ = os.Remove(filepath.Join(probeInfoDir, "core_info.refresh"))

	// Seed probe_info with all .info files from <sharedRoot>/cores so RetroArch matches Android core_file_id entries.
	coresDir := filepath.Join(sharedRoot, "cores")
	if entries, rErr := os.ReadDir(coresDir); rErr == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), "_libretro.info") {
				continue
			}
			src := filepath.Join(coresDir, e.Name())
			dst := filepath.Join(probeInfoDir, e.Name())
			_ = emu.CopyFileAtomic(src, dst)
			if strings.EqualFold(e.Name(), "mupen64plus_next_libretro.info") {
				gles3Dst := filepath.Join(probeInfoDir, "mupen64plus_next_gles3_libretro.info")
				if !fileExists(gles3Dst) {
					_ = emu.CopyFileAtomic(src, gles3Dst)
				}
			}
		}
	}
	// Ensure minimal stub .info exists for requested cores whose .info could not be fetched (offline).
	for _, rawCore := range cores {
		canon := emu.CanonicalCoreName(rawCore)
		if canon == "" {
			continue
		}
		for _, infoName := range []string{canon + "_libretro.info", emu.AndroidCoreInfoFileName(canon)} {
			if infoName == "" {
				continue
			}
			dst := filepath.Join(probeInfoDir, infoName)
			if fileExists(dst) {
				continue
			}
			stub := fmt.Sprintf("display_name = \"%s\"\ncorename = \"%s\"\n", emu.RetroArchCoreDisplayLabel(canon), canon)
			_ = emu.WriteFileAtomic(dst, []byte(stub), 0o644)
		}
	}

	logDir := filepath.Join(sharedRoot, "logs")
	_ = os.MkdirAll(logDir, 0o755)
	baseCfg := fmt.Sprintf("/storage/emulated/0/Android/data/%s/files/retroarch.cfg", retroarchPkg)
	cfgPath = filepath.Join(sharedRoot, "retroarch", "retroarch-probe.cfg")
	lines := []string{
		`# RomM-Sync temporary core probe config (FIRST-key-wins before #include)`,
		`config_save_on_exit = "false"`,
		fmt.Sprintf(`libretro_info_path = "%s"`, probeInfoDir),
		`core_info_cache_enable = "true"`,
		`network_cmd_enable = "true"`,
		`network_cmd_port = "55355"`,
		`log_to_file = "true"`,
		`log_to_file_timestamp = "false"`,
		fmt.Sprintf(`log_dir = "%s"`, logDir),
		fmt.Sprintf(`#include "%s"`, baseCfg),
		``,
	}
	if err := emu.WriteFileAtomic(cfgPath, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return "", "", fmt.Errorf("write probe cfg: %w", err)
	}
	return cfgPath, cacheFilePath, nil
}

// WriteRetroArchManageConfig writes a non-invasive config overlay used by "Open RetroArch"
// so network commands (UDP QUIT) and file logging work without altering libretro_info_path.
func WriteRetroArchManageConfig(sharedRoot, retroarchPkg string) (string, error) {
	if strings.TrimSpace(retroarchPkg) == "" {
		retroarchPkg = "com.retroarch.aarch64"
	}
	logDir := filepath.Join(sharedRoot, "logs")
	_ = os.MkdirAll(logDir, 0o755)
	baseCfg := fmt.Sprintf("/storage/emulated/0/Android/data/%s/files/retroarch.cfg", retroarchPkg)
	cfgPath := filepath.Join(sharedRoot, "retroarch", "retroarch-manage.cfg")
	lines := []string{
		`# RomM-Sync manage session config (keeps default RetroArch core info and UI intact)`,
		`config_save_on_exit = "false"`,
		`network_cmd_enable = "true"`,
		`network_cmd_port = "55355"`,
		`log_to_file = "true"`,
		`log_to_file_timestamp = "false"`,
		fmt.Sprintf(`log_dir = "%s"`, logDir),
		fmt.Sprintf(`#include "%s"`, baseCfg),
		``,
	}
	if err := emu.WriteFileAtomic(cfgPath, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return "", err
	}
	return cfgPath, nil
}
