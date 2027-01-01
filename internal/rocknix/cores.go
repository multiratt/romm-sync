package rocknix

import (
	"bufio"
	"encoding/json"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"romm-sync/internal/emu"
	"romm-sync/internal/platform"
)

var (
	coreBackupRootMu sync.RWMutex
	coreBackupRoot   string
)

// SetCoreBackupRoot configures the directory where per-core backup manifests
// (including prefer_user_override flags) are stored.
func SetCoreBackupRoot(dir string) {
	coreBackupRootMu.Lock()
	coreBackupRoot = strings.TrimSpace(dir)
	coreBackupRootMu.Unlock()
}

// GetCoreBackupRoot returns the configured core backup root directory.
func GetCoreBackupRoot() string {
	coreBackupRootMu.RLock()
	defer coreBackupRootMu.RUnlock()
	return coreBackupRoot
}

func resolveUserOverrideCorePath(core string) string {
	root := GetCoreBackupRoot()
	if root == "" {
		return ""
	}
	canon := emu.CanonicalCoreName(core)
	if canon == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(root, canon, "manifest.json"))
	if err != nil {
		return ""
	}
	var m struct {
		InstalledPath      string `json:"installed_path"`
		PreferUserOverride bool   `json:"prefer_user_override"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return ""
	}
	if !m.PreferUserOverride || m.InstalledPath == "" {
		return ""
	}
	if fi, err := os.Stat(m.InstalledPath); err == nil && !fi.IsDir() {
		return m.InstalledPath
	}
	return ""
}

// DefaultH700Cores provides sensible RetroArch libretro defaults for ROCKNIX H700 handhelds.
var DefaultH700Cores = emu.DefaultCores

type SystemCoreInfo struct {
	Platform    string
	DefaultCore string
	Cores       []string
}

type esSystemListXML struct {
	Systems []struct {
		Name      string `xml:"name"`
		Emulators []struct {
			Name  string `xml:"name,attr"`
			Cores []struct {
				Default string `xml:"default,attr"`
				Name    string `xml:",chardata"`
			} `xml:"cores>core"`
		} `xml:"emulators>emulator"`
	} `xml:"system"`
}

// ParseESSystems reads RetroArch cores from ROCKNIX es_systems.cfg.
func ParseESSystems(path string) (map[string]SystemCoreInfo, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var parsed esSystemListXML
	if err := xml.Unmarshal(data, &parsed); err != nil {
		return nil, err
	}
	out := make(map[string]SystemCoreInfo, len(parsed.Systems))
	for _, sys := range parsed.Systems {
		name := strings.ToLower(strings.TrimSpace(sys.Name))
		if name == "" {
			continue
		}
		var info SystemCoreInfo
		info.Platform = name
		for _, emu := range sys.Emulators {
			if strings.ToLower(strings.TrimSpace(emu.Name)) != "retroarch" {
				continue
			}
			for _, c := range emu.Cores {
				cn := strings.TrimSpace(c.Name)
				if cn == "" {
					continue
				}
				if !slices.Contains(info.Cores, cn) {
					info.Cores = append(info.Cores, cn)
				}
				if strings.EqualFold(c.Default, "true") {
					info.DefaultCore = cn
				}
			}
		}
		if info.DefaultCore == "" && len(info.Cores) > 0 {
			info.DefaultCore = info.Cores[0]
		}
		if len(info.Cores) > 0 {
			out[name] = info
		}
	}
	return out, nil
}

// LoadESSystems loads user override es_systems.cfg or system default.
func LoadESSystems() map[string]SystemCoreInfo {
	paths := platform.Detect().ESSystemsPaths
	if len(paths) == 0 {
		paths = []string{UserESSystemsPath, DefaultESSystemsPath}
	}
	for _, p := range paths {
		if m, err := ParseESSystems(p); err == nil && len(m) > 0 {
			return m
		}
	}
	return map[string]SystemCoreInfo{}
}

// ParseSystemCfg parses ROCKNIX /storage/.config/system/configs/system.cfg key=value entries.
func ParseSystemCfg(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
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
		out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	return out
}

// ResolveCoreSoPath prefers an explicit user-confirmed Reinstall override when present,
// otherwise prefers OS-bundled cores (e.g. /tmp/cores built with Mali/GLES or /usr/lib/libretro)
// and falls back to user-downloaded cores.
func ResolveCoreSoPath(core string) string {
	if ov := resolveUserOverrideCorePath(core); ov != "" {
		return ov
	}
	for _, d := range platform.Detect().CoresDirs {
		p := filepath.Join(d, core+"_libretro.so")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	osPath := filepath.Join(InstalledCoresDir, core+"_libretro.so")
	if _, err := os.Stat(osPath); err == nil {
		return osPath
	}
	userPath := filepath.Join(UserCoresDir, core+"_libretro.so")
	if _, err := os.Stat(userPath); err == nil {
		return userPath
	}
	return osPath
}

// ScanInstalledCores lists libretro cores available in dir (default checks detected platform core directories).
func ScanInstalledCores(dir string) map[string]bool {
	out := map[string]bool{}
	dirs := []string{dir}
	if dir == "" {
		dirs = append([]string{}, platform.Detect().CoresDirs...)
		if len(dirs) == 0 {
			dirs = []string{InstalledCoresDir, UserCoresDir}
		}
	}
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasSuffix(name, "_libretro.so") {
				core := strings.TrimSuffix(name, "_libretro.so")
				out[core] = true
			}
		}
	}
	return out
}

type CoreFirmwareSpec = emu.CoreFirmwareSpec

type CoreInfo = emu.CoreInfo

// ReadCoreInfo parses <coresDir>/<core>_libretro.info for version and firmware specs.
// When coresDir is empty, checks any active user-override info file first, then every
// detected OS core location (respecting InfoDir if specified).
func ReadCoreInfo(coresDir, core string) CoreInfo {
	info := CoreInfo{Name: core}
	if core == "" {
		return info
	}
	var data []byte
	var err error
	infoFile := core + "_libretro.info"
	if coresDir != "" {
		data, err = os.ReadFile(filepath.Join(coresDir, infoFile))
	} else {
		if ov := resolveUserOverrideCorePath(core); ov != "" {
			if b, rErr := os.ReadFile(filepath.Join(filepath.Dir(ov), infoFile)); rErr == nil {
				data = b
			}
		}
		if len(data) == 0 {
			for _, loc := range platform.Detect().CoreLocations {
				dir := loc.InfoDir
				if dir == "" {
					dir = loc.Dir
				}
				if dir == "" {
					continue
				}
				if b, rErr := os.ReadFile(filepath.Join(dir, infoFile)); rErr == nil {
					data = b
					break
				}
			}
		}
		if len(data) == 0 {
			data, err = os.ReadFile(filepath.Join(InstalledCoresDir, infoFile))
			if err != nil {
				data, err = os.ReadFile(filepath.Join(UserCoresDir, infoFile))
			}
		}
	}
	if len(data) == 0 && err != nil {
		return info
	}
	if len(data) == 0 {
		return info
	}
	kv := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		kv[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	info.DisplayName = kv["display_name"]
	info.Version = kv["display_version"]
	if cnt, err := strconv.Atoi(kv["firmware_count"]); err == nil && cnt > 0 {
		for i := 0; i < cnt; i++ {
			pfx := "firmware" + strconv.Itoa(i)
			p := strings.TrimSpace(kv[pfx+"_path"])
			if p == "" {
				continue
			}
			info.Firmwares = append(info.Firmwares, CoreFirmwareSpec{
				Path:     p,
				Desc:     kv[pfx+"_desc"],
				Optional: strings.EqualFold(kv[pfx+"_opt"], "true"),
			})
		}
	}
	return info
}

// ReadCoreVersion reads display_version from <coresDir>/<core>_libretro.info if available.
func ReadCoreVersion(coresDir, core string) string {
	return ReadCoreInfo(coresDir, core).Version
}

var (
	raVersionOnce sync.Once
	raVersionVal  string
)

// DetectRetroArchVersion returns the installed RetroArch version (e.g. "1.22.2") if available.
func DetectRetroArchVersion() string {
	raVersionOnce.Do(func() {
		out, err := exec.Command("retroarch", "--version").CombinedOutput()
		if err != nil && len(out) == 0 {
			return
		}
		raVersionVal = ParseRetroArchVersion(string(out))
	})
	return raVersionVal
}

func ParseRetroArchVersion(output string) string {
	sc := bufio.NewScanner(strings.NewReader(output))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if idx := strings.Index(strings.ToLower(line), "version:"); idx >= 0 {
			rest := strings.TrimSpace(line[idx+len("version:"):])
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				return fields[0]
			}
		}
	}
	return ""
}

// ResolveCore determines the active RetroArch core for a game/platform using precedence:
// 1. per-game override from app DB / config
// 2. per-game override in ROCKNIX system.cfg (`<platform>["<rom>"].core`)
// 3. per-platform override in app config
// 4. per-platform override in ROCKNIX system.cfg (`<platform>.core`)
// 5. ES systems XML default core
// 6. built-in H700 default core map
func ResolveCore(platformDir, romFileName, localOverride string, appCoreOverrides map[string]string, esSystems map[string]SystemCoreInfo, sysCfg map[string]string) string {
	if localOverride != "" {
		return localOverride
	}
	p := strings.ToLower(strings.TrimSpace(platformDir))
	if sysCfg != nil && romFileName != "" {
		if v := sysCfg[p+`["`+romFileName+`"].core`]; v != "" {
			return v
		}
	}
	if appCoreOverrides != nil {
		if v := appCoreOverrides[p]; v != "" {
			return v
		}
	}
	if sysCfg != nil {
		if v := sysCfg[p+".core"]; v != "" {
			return v
		}
	}
	if esSystems != nil {
		if info, ok := esSystems[p]; ok && info.DefaultCore != "" {
			return info.DefaultCore
		}
	}
	if v, ok := DefaultH700Cores[p]; ok {
		return v
	}
	return ""
}

// AvailableCoresForPlatform returns candidate RetroArch cores for the platform UI selector.
func AvailableCoresForPlatform(platformDir string, esSystems map[string]SystemCoreInfo, installed map[string]bool) []string {
	p := strings.ToLower(strings.TrimSpace(platformDir))
	var out []string
	add := func(c string) {
		c = strings.TrimSpace(c)
		if c == "" || slices.Contains(out, c) {
			return
		}
		if len(installed) > 0 && !installed[c] {
			return
		}
		out = append(out, c)
	}
	if info, ok := esSystems[p]; ok {
		for _, c := range info.Cores {
			add(c)
		}
	}
	if def := DefaultH700Cores[p]; def != "" {
		add(def)
	}
	if len(out) == 0 {
		// Fall back to unfiltered defaults if /tmp/cores wasn't populated (e.g. desktop test).
		if info, ok := esSystems[p]; ok {
			out = append(out, info.Cores...)
		}
		if def := DefaultH700Cores[p]; def != "" && !slices.Contains(out, def) {
			out = append(out, def)
		}
	}
	return out
}

// ResolveInstalledCore normalizes a raw core/emulator name (case-insensitive, stripping
// _libretro(.so), handling '-' vs '_' and pcsx_rearmed <-> pcsx_rearmed32 aliases) and
// returns the matching installed core key if available. Returns "" for wrapper names or
// when no installed core matches.
func ResolveInstalledCore(rawCore string, installed map[string]bool) string {
	clean := strings.TrimSpace(rawCore)
	if clean == "" {
		return ""
	}
	lower := strings.ToLower(clean)
	lower = strings.TrimSuffix(lower, ".so")
	lower = strings.TrimSuffix(lower, "_libretro")
	switch lower {
	case "", "retroarch", "retroarch_64", "libretro", "builtin", "argosy":
		return ""
	}
	if len(installed) == 0 {
		return lower
	}
	if installed[clean] {
		return clean
	}
	if installed[lower] {
		return lower
	}
	norm := strings.ReplaceAll(lower, "-", "_")
	for k := range installed {
		kl := strings.ToLower(k)
		if kl == lower || strings.ReplaceAll(kl, "-", "_") == norm {
			return k
		}
	}
	// Strictly compatible 32/64-bit or renamed core variants.
	aliases := map[string][]string{
		"pcsx_rearmed":   {"pcsx_rearmed32"},
		"pcsx_rearmed32": {"pcsx_rearmed"},
		"mupen64plus":    {"mupen64plus_next"},
	}
	for _, alt := range aliases[norm] {
		if installed[alt] {
			return alt
		}
		for k := range installed {
			if strings.EqualFold(k, alt) {
				return k
			}
		}
	}
	return ""
}
