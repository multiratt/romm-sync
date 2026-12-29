package syncer

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// RetroArchDiagOptions configures what BuildRetroArchDiagHeader collects for troubleshooting exports.
type RetroArchDiagOptions struct {
	AppDir         string
	StorageRoot    string
	RetroArchRoot  string // defaults to "/storage/emulated/0/RetroArch"
	RetroArchPkg   string // defaults to "com.retroarch.aarch64"
	AndroidSummary string // non-secret key=value summary passed from Android
	ConfigSummary  string // non-secret key=value summary from Go config
}

var diagRetroArchKeys = map[string]bool{
	"video_driver":                        true,
	"video_threaded":                      true,
	"video_fullscreen":                    true,
	"video_scale_integer":                 true,
	"video_context_driver":                true,
	"video_gpu_record":                    true,
	"menu_driver":                         true,
	"menu_scale_factor":                   true,
	"dpi_override_enable":                 true,
	"dpi_override_value":                  true,
	"savefiles_in_content_dir":            true,
	"savefile_directory":                  true,
	"sort_savefiles_enable":               true,
	"sort_savefiles_by_content_enable":    true,
	"autosave_interval":                   true,
	"savefile_compression":                true,
	"savestates_in_content_dir":           true,
	"savestate_directory":                 true,
	"sort_savestates_enable":              true,
	"sort_savestates_by_content_enable":   true,
	"savestate_auto_load":                 true,
	"savestate_auto_save":                 true,
	"savestate_file_compression":          true,
	"savestate_thumbnail_enable":          true,
	"system_directory":                    true,
	"libretro_directory":                  true,
	"libretro_info_path":                  true,
	"config_save_on_exit":                 true,
	"quit_on_close_content":               true,
	"network_cmd_enable":                  true,
	"network_cmd_port":                    true,
	"log_to_file":                         true,
	"log_to_file_timestamp":               true,
	"log_dir":                             true,
	"log_verbosity":                       true,
	"frontend_log_level":                  true,
	"libretro_log_level":                  true,
	"input_joypad_driver":                 true,
	"input_autodetect_enable":             true,
}

var diagSecretKeywords = []string{
	"token",
	"password",
	"passwd",
	"secret",
	"authorization",
	"bearer ",
	"api_key",
	"apikey",
}

var diagPriorityOptCores = []string{
	"Mupen64Plus-Next",
	"mGBA",
	"Gambatte",
	"PCSX-ReARMed",
	"Snes9x",
	"FCEUmm",
	"Genesis Plus GX",
	"PPSSPP",
	"melonDS",
}

var diagLogKeywords = []string{
	"error",
	"warn",
	"video",
	"vulkan",
	"gl",
	"core",
	"sram",
	"save",
	"state",
	"override",
	"bios",
	"mupen",
	"mgba",
	"gambatte",
	"pcsx",
}

// BuildRetroArchDiagHeader builds a non-secret diagnostic header containing app settings,
// detected cores, RomM-Sync session cfg, filtered RetroArch cfg, core options/overrides,
// and the latest RetroArch log tail.
func BuildRetroArchDiagHeader(opts RetroArchDiagOptions) string {
	raRoot := strings.TrimSpace(opts.RetroArchRoot)
	if raRoot == "" {
		raRoot = "/storage/emulated/0/RetroArch"
	}
	raPkg := strings.TrimSpace(opts.RetroArchPkg)
	if raPkg == "" {
		raPkg = "com.retroarch.aarch64"
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("# RomM-Sync Diagnostic Export (%s)\n", time.Now().UTC().Format(time.RFC3339)))

	// 1. App & Settings
	b.WriteString("\n[App & Settings]\n")
	wroteSummary := false
	for _, block := range []string{opts.AndroidSummary, opts.ConfigSummary} {
		for _, rawLine := range strings.Split(block, "\n") {
			line := strings.TrimSpace(rawLine)
			if line == "" {
				continue
			}
			b.WriteString(sanitizeDiagLine(line))
			b.WriteByte('\n')
			wroteSummary = true
		}
	}
	if !wroteSummary {
		b.WriteString("(no summary provided)\n")
	}

	// 2. Detected RetroArch Cores
	b.WriteString("\n[Detected RetroArch Cores]\n")
	cores := map[string]AndroidDetectedCore{}
	if opts.AppDir != "" {
		for k, v := range readDetectedCoresCache(filepath.Join(opts.AppDir, "detected_retroarch_cores.json")) {
			cores[k] = v
		}
	}
	if opts.StorageRoot != "" {
		probeCache := filepath.Join(opts.StorageRoot, "retroarch", "probe_info", "core_info.cache")
		if parsed, err := ParseRetroArchCoreInfoCache(probeCache); err == nil {
			for k, v := range parsed {
				mergeDetectedCore(cores, k, v)
			}
		}
	}
	raInfoCache := filepath.Join(raRoot, "config", "core_info.cache")
	if parsed, err := ParseRetroArchCoreInfoCache(raInfoCache); err == nil {
		for k, v := range parsed {
			mergeDetectedCore(cores, k, v)
		}
	}
	if len(cores) == 0 {
		b.WriteString("cached_cores=(none)\n")
	} else {
		names := make([]string, 0, len(cores))
		for k := range cores {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, name := range names {
			c := cores[name]
			b.WriteString(fmt.Sprintf("core=%s display=%q ver=%q in_ra=%v downloaded_so=%v source=%q\n",
				name, c.DisplayName, c.Version, c.InRetroArch, c.DownloadedSo, c.Source))
		}
	}
	if opts.StorageRoot != "" {
		coresDir := filepath.Join(opts.StorageRoot, "cores")
		entries, err := os.ReadDir(coresDir)
		if err != nil {
			b.WriteString(fmt.Sprintf("cores_dir=%s (%v)\n", coresDir, err))
		} else {
			var soLines []string
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".so") {
					continue
				}
				if fi, iErr := e.Info(); iErr == nil {
					soLines = append(soLines, fmt.Sprintf("%s (%d bytes)", e.Name(), fi.Size()))
				} else {
					soLines = append(soLines, e.Name())
				}
			}
			sort.Strings(soLines)
			if len(soLines) == 0 {
				b.WriteString(fmt.Sprintf("cores_dir=%s (no .so files)\n", coresDir))
			} else {
				b.WriteString(fmt.Sprintf("cores_dir=%s: %s\n", coresDir, strings.Join(soLines, ", ")))
			}
		}
	}

	// 3. RomM-Sync Session & User Override Config
	b.WriteString("\n[RomM-Sync Session Config]\n")
	if opts.StorageRoot != "" {
		for _, cfgPath := range []string{
			UserOverridesConfigPath(opts.StorageRoot),
			filepath.Join(opts.StorageRoot, "retroarch", "retroarch-session.cfg"),
		} {
			data, err := os.ReadFile(cfgPath)
			if err != nil {
				if os.IsNotExist(err) {
					b.WriteString(fmt.Sprintf("path=%s (not present)\n", cfgPath))
				} else {
					b.WriteString(fmt.Sprintf("path=%s (unreadable: %v)\n", cfgPath, err))
				}
			} else {
				b.WriteString(fmt.Sprintf("path=%s\n", cfgPath))
				content := strings.TrimSpace(string(data))
				if content == "" {
					b.WriteString("(empty)\n")
				} else {
					for _, line := range strings.Split(content, "\n") {
						b.WriteString(sanitizeDiagLine(line))
						b.WriteByte('\n')
					}
				}
			}
		}
	} else {
		b.WriteString("(storage root unavailable)\n")
	}

	// 4. RetroArch Main Config (Filtered)
	b.WriteString("\n[RetroArch Main Config (Filtered)]\n")
	cfgCandidates := []string{
		fmt.Sprintf("/storage/emulated/0/Android/data/%s/files/retroarch.cfg", raPkg),
		filepath.Join(raRoot, "retroarch.cfg"),
	}
	for _, cfgPath := range cfgCandidates {
		writeFilteredRetroArchCfg(&b, cfgPath)
	}

	// 5. RetroArch Core Options & Overrides
	b.WriteString("\n[RetroArch Core Options & Overrides]\n")
	writeRetroArchOptsAndOverrides(&b, filepath.Join(raRoot, "config"))

	// 6. RetroArch Log Tail
	b.WriteString("\n[RetroArch Log Tail]\n")
	var logCandidates []string
	if opts.StorageRoot != "" {
		logCandidates = append(logCandidates, filepath.Join(opts.StorageRoot, "logs", "retroarch.log"))
	}
	logCandidates = append(logCandidates, filepath.Join(raRoot, "logs", "retroarch.log"))
	wroteLog := false
	for _, lp := range logCandidates {
		tail, ok, err := readDiagLogTail(lp, 30)
		if err != nil {
			if !os.IsNotExist(err) {
				b.WriteString(fmt.Sprintf("path=%s (unreadable: %v)\n", lp, err))
			}
			continue
		}
		if ok {
			wroteLog = true
			b.WriteString(fmt.Sprintf("path=%s (matched %d line(s))\n", lp, len(tail)))
			for _, l := range tail {
				b.WriteString(sanitizeDiagLine(l))
				b.WriteByte('\n')
			}
		}
	}
	if !wroteLog {
		b.WriteString("(no retroarch.log found)\n")
	}

	return strings.TrimRight(b.String(), "\n")
}

func sanitizeDiagLine(line string) string {
	low := strings.ToLower(line)
	for _, kw := range diagSecretKeywords {
		if strings.Contains(low, kw) {
			if idx := strings.IndexAny(line, "=:"); idx > 0 {
				return strings.TrimSpace(line[:idx+1]) + " [REDACTED]"
			}
			return "[REDACTED]"
		}
	}
	return line
}

func writeFilteredRetroArchCfg(b *strings.Builder, cfgPath string) {
	f, err := os.Open(cfgPath)
	if err != nil {
		if os.IsPermission(err) {
			b.WriteString(fmt.Sprintf("--- %s ---\n(unreadable: %v — Android scoped storage)\n", cfgPath, err))
		} else if os.IsNotExist(err) {
			b.WriteString(fmt.Sprintf("--- %s ---\n(not present)\n", cfgPath))
		} else {
			b.WriteString(fmt.Sprintf("--- %s ---\n(unreadable: %v)\n", cfgPath, err))
		}
		return
	}
	defer f.Close()

	var matched []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 16*1024), 256*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:eq]))
		if diagRetroArchKeys[key] {
			matched = append(matched, sanitizeDiagLine(line))
		}
	}
	if err := sc.Err(); err != nil {
		b.WriteString(fmt.Sprintf("--- %s ---\n(read error: %v)\n", cfgPath, err))
		return
	}
	b.WriteString(fmt.Sprintf("--- %s (%d keys) ---\n", cfgPath, len(matched)))
	if len(matched) == 0 {
		b.WriteString("(no matching diagnostic keys)\n")
		return
	}
	sort.Strings(matched)
	for _, m := range matched {
		b.WriteString(m)
		b.WriteByte('\n')
	}
}

func writeRetroArchOptsAndOverrides(b *strings.Builder, configDir string) {
	if _, err := os.Stat(configDir); err != nil {
		if os.IsPermission(err) {
			b.WriteString(fmt.Sprintf("config_dir=%s (unreadable: %v — Android scoped storage)\n", configDir, err))
		} else {
			b.WriteString(fmt.Sprintf("config_dir=%s (not present)\n", configDir))
		}
		return
	}

	const maxOptLinesTotal = 150
	usedOptLines := 0

	type optEntry struct {
		label string
		path  string
		prio  int
	}
	var optFiles []optEntry
	var overrideCfgs []string

	globalOpt := filepath.Join(configDir, "retroarch-core-options.cfg")
	if fi, err := os.Stat(globalOpt); err == nil && !fi.IsDir() {
		optFiles = append(optFiles, optEntry{label: "retroarch-core-options.cfg", path: globalOpt, prio: 1})
	}

	prioRank := map[string]int{}
	for i, c := range diagPriorityOptCores {
		prioRank[strings.ToLower(c)] = i
	}

	entries, err := os.ReadDir(configDir)
	if err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			coreDir := filepath.Join(configDir, e.Name())
			subEntries, sErr := os.ReadDir(coreDir)
			if sErr != nil {
				continue
			}
			rank := 100
			if r, ok := prioRank[strings.ToLower(e.Name())]; ok {
				rank = r
			}
			for _, se := range subEntries {
				if se.IsDir() {
					continue
				}
				full := filepath.Join(coreDir, se.Name())
				low := strings.ToLower(se.Name())
				switch {
				case strings.HasSuffix(low, ".opt"):
					optFiles = append(optFiles, optEntry{label: e.Name() + "/" + se.Name(), path: full, prio: rank})
				case strings.HasSuffix(low, ".cfg"):
					overrideCfgs = append(overrideCfgs, full)
				}
			}
		}
	}

	sort.Slice(optFiles, func(i, j int) bool {
		if optFiles[i].prio != optFiles[j].prio {
			return optFiles[i].prio < optFiles[j].prio
		}
		return optFiles[i].label < optFiles[j].label
	})
	sort.Strings(overrideCfgs)

	if len(optFiles) == 0 {
		b.WriteString("core_options=(none)\n")
	} else {
		for _, oe := range optFiles {
			if usedOptLines >= maxOptLinesTotal {
				b.WriteString(fmt.Sprintf("--- %s --- (truncated: reached %d-line cap)\n", oe.label, maxOptLinesTotal))
				continue
			}
			data, rErr := os.ReadFile(oe.path)
			if rErr != nil {
				b.WriteString(fmt.Sprintf("--- %s --- (unreadable: %v)\n", oe.label, rErr))
				continue
			}
			var lines []string
			for _, l := range strings.Split(string(data), "\n") {
				t := strings.TrimSpace(l)
				if t != "" {
					lines = append(lines, sanitizeDiagLine(t))
				}
			}
			b.WriteString(fmt.Sprintf("--- %s (%d lines) ---\n", oe.label, len(lines)))
			for _, l := range lines {
				if usedOptLines >= maxOptLinesTotal {
					b.WriteString(fmt.Sprintf("... (truncated at %d total core option lines)\n", maxOptLinesTotal))
					break
				}
				b.WriteString(l)
				b.WriteByte('\n')
				usedOptLines++
			}
		}
	}

	if len(overrideCfgs) == 0 {
		b.WriteString("overrides=(none)\n")
	} else {
		b.WriteString(fmt.Sprintf("overrides (%d):\n", len(overrideCfgs)))
		for i, cp := range overrideCfgs {
			fi, sErr := os.Stat(cp)
			sizeStr := "?"
			if sErr == nil {
				sizeStr = fmt.Sprintf("%d B", fi.Size())
			}
			b.WriteString(fmt.Sprintf("  - %s (%s)\n", cp, sizeStr))
			if i >= 5 {
				continue
			}
			data, rErr := os.ReadFile(cp)
			if rErr != nil {
				continue
			}
			var lines []string
			for _, l := range strings.Split(string(data), "\n") {
				t := strings.TrimSpace(l)
				if t != "" {
					lines = append(lines, sanitizeDiagLine(t))
				}
			}
			if len(lines) > 0 && len(lines) <= 25 {
				for _, l := range lines {
					b.WriteString("      " + l + "\n")
				}
			}
		}
	}
}

func readDiagLogTail(path string, maxLines int) ([]string, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	if maxLines <= 0 {
		maxLines = 30
	}
	var matched []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 16*1024), 256*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		low := strings.ToLower(line)
		for _, kw := range diagLogKeywords {
			if strings.Contains(low, kw) {
				matched = append(matched, line)
				if len(matched) > maxLines {
					matched = matched[len(matched)-maxLines:]
				}
				break
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, false, err
	}
	return matched, true, nil
}
