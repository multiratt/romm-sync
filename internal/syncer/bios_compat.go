package syncer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"romm-sync/internal/emu"
	"romm-sync/internal/platform"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

type BIOSStatus string

const (
	BIOSMatch      BIOSStatus = "MATCH"
	BIOSDiff       BIOSStatus = "BIOS DIFF"
	BIOSServerOnly BIOSStatus = "SERVER ONLY"
	BIOSLocalOnly  BIOSStatus = "LOCAL ONLY"
	BIOSMissing    BIOSStatus = "MISSING"
)

type BIOSEntry struct {
	FileName       string
	PlatformID     int
	PlatformName   string
	PlatformDir    string
	UsedByCores    []string
	Status         BIOSStatus
	HasLocal          bool
	LocalPath         string
	LocalSize         int64
	LocalMD5          string
	LocalCRC          string
	LocalVerified     bool
	LocalModTime      time.Time
	HasServer         bool
	ServerID          int
	ServerSize        int64
	ServerMD5         string
	ServerCRC         string
	ServerVerified    bool
	ServerUpdatedAt   time.Time
	IsKnownBIOS       bool
	RecommendedAction string // "download" | "upload" | "replace_server" | "match" | "none"
}

type knownBIOSSpec struct {
	PlatformDirs []string
	OfficialCRCs []string
	OfficialMD5s []string
	Label        string
}

var knownBIOSMap = map[string]knownBIOSSpec{
	"gba_bios.bin":        {PlatformDirs: []string{"gba"}, OfficialCRCs: []string{"B6FA50C5", "81977335"}, OfficialMD5s: []string{"a860e8c0b6d573d191e4ec7db1b1e4f6"}, Label: "Game Boy Advance"},
	"gb_bios.bin":         {PlatformDirs: []string{"gb"}, OfficialMD5s: []string{"32fbbd84168d3482956eb3c5051637f5"}, Label: "Game Boy"},
	"gbc_bios.bin":        {PlatformDirs: []string{"gbc"}, OfficialMD5s: []string{"dbfce9db9deaa2567f6a84fde55f9680"}, Label: "Game Boy Color"},
	"scph5500.bin":        {PlatformDirs: []string{"psx"}, OfficialMD5s: []string{"8dd7d5296a650fac7319bce665a6a53c"}, Label: "PlayStation (JP)"},
	"scph5501.bin":        {PlatformDirs: []string{"psx"}, OfficialMD5s: []string{"490f666e1afb15b7362b406ed1cea246"}, Label: "PlayStation (US)"},
	"scph5502.bin":        {PlatformDirs: []string{"psx"}, OfficialMD5s: []string{"32736f17079d0b2b7024407c39bd3050"}, Label: "PlayStation (EU)"},
	"scph1001.bin":        {PlatformDirs: []string{"psx"}, OfficialMD5s: []string{"924e392ed05558ffdb115408c263dccf"}, Label: "PlayStation (US v2.2)"},
	"psxonpsp660.bin":     {PlatformDirs: []string{"psx"}, OfficialMD5s: []string{"c53ca5908936d412331790f4426c6c33"}, Label: "PS1 on PSP"},
	"bios7.bin":           {PlatformDirs: []string{"nds"}, OfficialMD5s: []string{"df692a80a5b1bc90728bc3dfc76cd948"}, Label: "Nintendo DS ARM7"},
	"bios9.bin":           {PlatformDirs: []string{"nds"}, OfficialMD5s: []string{"a392174eb3e572fed6447e956bde4b25"}, Label: "Nintendo DS ARM9"},
	"firmware.bin":        {PlatformDirs: []string{"nds"}, Label: "Nintendo DS Firmware"},
	"bios_cd_u.bin":       {PlatformDirs: []string{"segacd"}, OfficialMD5s: []string{"2efd74e3232ff260e371b99f84024f7f"}, Label: "Sega CD (US)"},
	"bios_cd_e.bin":       {PlatformDirs: []string{"segacd"}, OfficialMD5s: []string{"e66fa1dc5820d254611fdcdba0662372"}, Label: "Sega CD (EU)"},
	"bios_cd_j.bin":       {PlatformDirs: []string{"segacd"}, OfficialMD5s: []string{"278a9397d192149e84e820ac621a8edd"}, Label: "Sega CD (JP)"},
	"32x_g_bios.bin":      {PlatformDirs: []string{"sega32x"}, Label: "Sega 32X G"},
	"32x_m_bios.bin":      {PlatformDirs: []string{"sega32x"}, Label: "Sega 32X M"},
	"32x_s_bios.bin":      {PlatformDirs: []string{"sega32x"}, Label: "Sega 32X S"},
	"bios_u.sms":          {PlatformDirs: []string{"mastersystem", "sms"}, Label: "Master System (US)"},
	"bios_e.sms":          {PlatformDirs: []string{"mastersystem", "sms"}, Label: "Master System (EU)"},
	"bios_j.sms":          {PlatformDirs: []string{"mastersystem", "sms"}, Label: "Master System (JP)"},
	"bios.gg":             {PlatformDirs: []string{"gamegear", "gg"}, Label: "Game Gear"},
	"syscard3.pce":        {PlatformDirs: []string{"pcengine", "pce", "tg16", "pcenginecd"}, OfficialMD5s: []string{"38179df8f4ac870017db21ebcbf53114"}, Label: "PC Engine CD"},
	"dc_boot.bin":         {PlatformDirs: []string{"dreamcast", "dc"}, OfficialMD5s: []string{"e10c53c2f8b90bab96ead2d368858623"}, Label: "Dreamcast Boot"},
	"dc_flash.bin":        {PlatformDirs: []string{"dreamcast", "dc"}, Label: "Dreamcast Flash"},
	"sega_101.bin":        {PlatformDirs: []string{"saturn"}, OfficialMD5s: []string{"85ec9ca47d8f6807718151cbcca8b964"}, Label: "Sega Saturn (JP)"},
	"mpr-17933.bin":       {PlatformDirs: []string{"saturn"}, OfficialMD5s: []string{"3240872c70984b6cbfda1586cab68dbe"}, Label: "Sega Saturn (US/EU)"},
	"neogeo.zip":          {PlatformDirs: []string{"neogeo"}, Label: "Neo Geo"},
	"disksys.rom":         {PlatformDirs: []string{"fds", "nes"}, OfficialMD5s: []string{"ca30b50f880eb660a320674ed365ef7a"}, Label: "Famicom Disk System"},
	"lynxboot.img":        {PlatformDirs: []string{"lynx"}, OfficialMD5s: []string{"fcd403db69f54290b51035d82f835e7b"}, Label: "Atari Lynx"},
	"5200.rom":            {PlatformDirs: []string{"atari5200"}, Label: "Atari 5200"},
	"7800 bios (u).rom":   {PlatformDirs: []string{"atari7800"}, Label: "Atari 7800"},
	"panafz10.bin":        {PlatformDirs: []string{"3do"}, Label: "3DO FZ-10"},
	"panafz1.bin":         {PlatformDirs: []string{"3do"}, Label: "3DO FZ-1"},
	"neocd_z.rom":         {PlatformDirs: []string{"neocd"}, Label: "Neo Geo CD"},
	"neocd.zip":           {PlatformDirs: []string{"neocd"}, Label: "Neo Geo CD Archive"},
	"000-lo.lo":           {PlatformDirs: []string{"neocd", "neogeo"}, Label: "Neo Geo LO ROM"},
	"pcfx.rom":            {PlatformDirs: []string{"pcfx"}, Label: "PC-FX"},
	"msx.rom":             {PlatformDirs: []string{"msx"}, Label: "MSX"},
	"msx2.rom":            {PlatformDirs: []string{"msx2"}, Label: "MSX2"},
	"coleco.rom":          {PlatformDirs: []string{"coleco"}, Label: "ColecoVision"},
	"exec.bin":            {PlatformDirs: []string{"intellivision"}, Label: "Intellivision Exec"},
	"grom.bin":            {PlatformDirs: []string{"intellivision"}, Label: "Intellivision GROM"},
	"tos.img":             {PlatformDirs: []string{"atarist"}, Label: "Atari ST TOS"},
	"pgm.zip":             {PlatformDirs: []string{"arcade", "fbneo"}, Label: "Arcade PGM"},
	"skns.zip":            {PlatformDirs: []string{"arcade", "fbneo"}, Label: "Arcade SKNS"},
	"awbios.zip":          {PlatformDirs: []string{"arcade", "fbneo", "dreamcast"}, Label: "Atomiswave"},
	"naomi.zip":           {PlatformDirs: []string{"arcade", "fbneo", "dreamcast"}, Label: "NAOMI"},
	"atomiswave.zip":      {PlatformDirs: []string{"arcade", "fbneo", "dreamcast"}, Label: "Atomiswave"},
}

func isIgnoredBIOSFile(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	low := strings.ToLower(name)
	for _, ext := range []string{".ini", ".sav", ".srm", ".cfg", ".txt", ".log", ".sha", ".fnt", ".tmp", ".bak", ".png", ".jpg", ".xml", ".json", ".db", ".opt", ".brm"} {
		if strings.HasSuffix(low, ext) {
			return true
		}
	}
	return false
}

func isOfficialBIOS(fileName, crc, md5 string) bool {
	spec, ok := knownBIOSMap[strings.ToLower(strings.TrimSpace(fileName))]
	if !ok {
		return false
	}
	for _, wantCRC := range spec.OfficialCRCs {
		if crc != "" && strings.EqualFold(crc, wantCRC) {
			return true
		}
	}
	for _, wantMD5 := range spec.OfficialMD5s {
		if md5 != "" && strings.EqualFold(md5, wantMD5) {
			return true
		}
	}
	return false
}

func resolvePlatformForBIOS(fileName string, platByDir map[string]store.Platform) (store.Platform, bool) {
	spec, ok := knownBIOSMap[strings.ToLower(strings.TrimSpace(fileName))]
	if !ok {
		return store.Platform{}, false
	}
	for _, d := range spec.PlatformDirs {
		if p, found := platByDir[strings.ToLower(d)]; found {
			return p, true
		}
	}
	return store.Platform{}, false
}

type CoreCompatEntry struct {
	Core               string
	DisplayName        string
	PlatformName       string
	LocalVersion       string
	LocalRAVersion     string
	ServerVersion      string
	ServerRAVersion    string
	Installed          bool
	InRetroArch        bool
	Detected           bool
	DetectedPaths      []string
	ActivePath         string
	HasOSBundled       bool
	HasBackup          bool
	BackupOriginalPath string
	BackupCreatedAt    string
	BIOSStatus         BIOSStatus
	BIOSDetail         string
	Status             string // MATCH | READY | VER DIFF | BIOS DIFF | CORE MISSING | NO SERVER DATA
}

type CompatWarning struct {
	Severity     string // bios_syncable | bios_missing | core_ver_diff | core_missing
	Badge        string // BIOS DIFF | BIOS MISSING | CORE VER DIFF | RA VER DIFF | CORE MISSING
	Title        string
	Detail       string
	SyncableBIOS []BIOSEntry
}

type CompatMetadata struct {
	Core             string
	CoreVersion      string
	RetroArchVersion string
	DeviceName       string
	BIOSCRCs         map[string]string // lower(filename) -> UPPER(crc32)
	NoBIOS           bool
}

// FormatDeviceLabel converts a RomM device name/platform/client tuple into a short
// human-friendly badge label (e.g. "Handheld A", "Handheld B", "Web (Chrome)").
func FormatDeviceLabel(name, platform, client string) string {
	n := strings.TrimSpace(name)
	p := strings.ToLower(strings.TrimSpace(platform))
	c := strings.ToLower(strings.TrimSpace(client))
	if c == "web" || p == "web" {
		if idx := strings.Index(strings.ToLower(n), " on "); idx > 0 {
			browser := strings.TrimSpace(n[:idx])
			if browser != "" {
				return "Web (" + browser + ")"
			}
		}
		if n != "" && !strings.EqualFold(n, "web") {
			return "Web (" + n + ")"
		}
		return "Web"
	}
	for _, prefix := range []string{
		"Samsung Galaxy ", "Samsung ",
		"Anbernic ", "Powkiddy ", "Trimui ", "Retroid ", "Miyoo ",
		"Google ", "Apple ", "Xiaomi ", "OnePlus ",
	} {
		if strings.HasPrefix(strings.ToLower(n), strings.ToLower(prefix)) && len(n) > len(prefix) {
			n = strings.TrimSpace(n[len(prefix):])
			break
		}
	}
	if n == "" {
		return ""
	}
	return n
}

func truncateLabel(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen-1]) + "…"
}

func CRC32File(path string) (string, error) {
	clean := filepath.Clean(path)
	fi, err := os.Stat(clean)
	if err != nil {
		return "", err
	}
	if entry, ok := hashCacheLookup(clean, fi); ok && entry.crc32 != "" {
		return entry.crc32, nil
	}
	f, err := os.Open(clean)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := crc32.NewIEEE()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	sum := strings.ToUpper(hex.EncodeToString(h.Sum(nil)))
	hashCacheStore(clean, fi, "", sum)
	return sum, nil
}

func ComputeCompatLabels(biosDir, core, coreVer, raVer string, fwSpecs []rocknix.CoreFirmwareSpec) []string {
	return ComputeCompatLabelsWithOpts(biosDir, core, coreVer, raVer, "", false, fwSpecs)
}

func ComputeCompatLabelsWithOpts(biosDir, core, coreVer, raVer, deviceName string, forceNoBIOS bool, fwSpecs []rocknix.CoreFirmwareSpec) []string {
	var labels []string
	if c := strings.TrimSpace(core); c != "" {
		labels = append(labels, "core:"+c)
	}
	if v := strings.TrimSpace(coreVer); v != "" {
		labels = append(labels, "cver:"+v)
	}
	if v := strings.TrimSpace(raVer); v != "" {
		labels = append(labels, "ra:"+v)
	}
	if d := FormatDeviceLabel(deviceName, "", ""); d != "" {
		labels = append(labels, "dev:"+d)
	}
	if forceNoBIOS {
		labels = append(labels, "bios:none")
		return labels
	}
	foundAny := false
	for _, spec := range fwSpecs {
		if spec.Path == "" {
			continue
		}
		p := filepath.Join(biosDir, spec.Path)
		if crc, err := CRC32File(p); err == nil && crc != "" {
			labels = append(labels, "bios:"+filepath.Base(spec.Path)+"="+crc)
			foundAny = true
		}
	}
	if len(fwSpecs) > 0 && !foundAny {
		labels = append(labels, "bios:none")
	}
	return labels
}

func ParseCompatLabels(labels []string) CompatMetadata {
	meta := CompatMetadata{BIOSCRCs: map[string]string{}}
	for _, raw := range labels {
		s := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(s, "core:"):
			meta.Core = strings.TrimSpace(strings.TrimPrefix(s, "core:"))
		case strings.HasPrefix(s, "cver:"):
			meta.CoreVersion = strings.TrimSpace(strings.TrimPrefix(s, "cver:"))
		case strings.HasPrefix(s, "ra:"):
			meta.RetroArchVersion = strings.TrimSpace(strings.TrimPrefix(s, "ra:"))
		case strings.HasPrefix(s, "dev:"):
			meta.DeviceName = strings.TrimSpace(strings.TrimPrefix(s, "dev:"))
		case s == "bios:none":
			meta.NoBIOS = true
		case strings.HasPrefix(s, "bios:"):
			rest := strings.TrimPrefix(s, "bios:")
			if name, crc, ok := strings.Cut(rest, "="); ok && name != "" && crc != "" {
				meta.BIOSCRCs[strings.ToLower(strings.TrimSpace(name))] = strings.ToUpper(strings.TrimSpace(crc))
			}
		}
	}
	return meta
}

func evaluateLabelCompat(labels []string, activeCore, biosDir, coresDir string) (badge, detail string) {
	if len(labels) == 0 {
		return "", ""
	}
	meta := ParseCompatLabels(labels)
	// 1. Check BIOS CRC recorded on the server save/state.
	if biosDir != "" && len(meta.BIOSCRCs) > 0 {
		for fname, wantCRC := range meta.BIOSCRCs {
			localPath := filepath.Join(biosDir, fname)
			localCRC, err := CRC32File(localPath)
			if err != nil {
				return "BIOS MISSING", fmt.Sprintf("Needs %s (CRC %s)", fname, wantCRC)
			}
			if !strings.EqualFold(localCRC, wantCRC) {
				return "BIOS DIFF", fmt.Sprintf("%s CRC local=%s want=%s", fname, localCRC, wantCRC)
			}
		}
	}
	// 2. Check Core version ONLY against the same core that created the state/save
	// (never compare e.g. mgba's version against gambatte's version).
	if meta.CoreVersion != "" {
		targetCore := strings.TrimSpace(meta.Core)
		if targetCore == "" {
			targetCore = activeCore
		}
		if targetCore != "" {
			localVer := rocknix.ReadCoreVersion(coresDir, targetCore)
			if localVer != "" && !strings.EqualFold(localVer, meta.CoreVersion) {
				return "CORE VER DIFF", fmt.Sprintf("%s local=%s srv=%s", targetCore, localVer, meta.CoreVersion)
			}
		}
	}
	// 3. Check RetroArch version recorded on the server save/state.
	if meta.RetroArchVersion != "" {
		localRA := rocknix.DetectRetroArchVersion()
		if localRA != "" && !strings.EqualFold(localRA, meta.RetroArchVersion) {
			return "RA VER DIFF", fmt.Sprintf("RA local=%s srv=%s", localRA, meta.RetroArchVersion)
		}
	}
	return "", ""
}

func (m *Manager) androidRetroArchRoot() string {
	raRoot := strings.TrimSpace(m.getAndroidRetroArchOptions().AndroidRetroArchRoot)
	if raRoot == "" && m.HostPlatform() == "android" {
		raRoot = "/storage/emulated/0/RetroArch"
	}
	return raRoot
}

func (m *Manager) androidCoresDir() string {
	return filepath.Join(filepath.Dir(m.cfg.RomsDir), "cores")
}

func (m *Manager) detectedCoresCachePath() string {
	return filepath.Join(m.cfg.AppDir(), "detected_retroarch_cores.json")
}

func (m *Manager) ReadLocalCoreVersion(core string) string {
	if m.HostPlatform() == "android" {
		if v := ReadAndroidCoreInfoVersion(m.androidRetroArchRoot(), m.androidCoresDir(), core); v != "" {
			return v
		}
		detected := DetectAndroidRetroArchCores(m.androidRetroArchRoot(), m.androidCoresDir(), m.detectedCoresCachePath())
		if dc, ok := detected[strings.ToLower(emu.CanonicalCoreName(core))]; ok && dc.Version != "" {
			return dc.Version
		}
		return ""
	}
	return rocknix.ReadCoreInfo("", core).Version
}

func (m *Manager) tagSaveLabelsBestEffort(ctx context.Context, saveID int, core string) {
	if saveID <= 0 || m.client == nil {
		return
	}
	info := rocknix.ReadCoreInfo("", core)
	ver := m.ReadLocalCoreVersion(core)
	if ver == "" {
		ver = info.Version
	}
	labels := ComputeCompatLabelsWithOpts(m.cfg.BIOSDir, core, ver, m.RetroArchVersion(), m.cfg.DeviceName, false, info.Firmwares)
	if len(labels) == 0 {
		return
	}
	if err := m.client.UpdateSaveLabels(ctx, saveID, labels); err != nil {
		log.Printf("label update skipped for save #%d: %v", saveID, err)
	}
}

func (m *Manager) tagStateLabelsBestEffort(ctx context.Context, stateID int, core string, forceNoBIOS bool) {
	if stateID <= 0 || m.client == nil {
		return
	}
	info := rocknix.ReadCoreInfo("", core)
	ver := m.ReadLocalCoreVersion(core)
	if ver == "" {
		ver = info.Version
	}
	labels := ComputeCompatLabelsWithOpts(m.cfg.BIOSDir, core, ver, m.RetroArchVersion(), m.cfg.DeviceName, forceNoBIOS, info.Firmwares)
	if len(labels) == 0 {
		return
	}
	if err := m.client.UpdateStateLabels(ctx, stateID, labels); err != nil {
		log.Printf("label update skipped for state #%d: %v", stateID, err)
	}
}

func biosStatusOrder(s BIOSStatus) int {
	switch s {
	case BIOSDiff:
		return 0
	case BIOSServerOnly:
		return 1
	case BIOSLocalOnly:
		return 2
	case BIOSMissing:
		return 3
	default:
		return 4
	}
}

func (m *Manager) BuildBIOSCatalog(ctx context.Context, online bool) ([]BIOSEntry, error) {
	platByID := map[int]store.Platform{}
	platByDir := map[string]store.Platform{}
	if plats, err := m.store.ListPlatforms(); err == nil {
		for _, p := range plats {
			platByID[p.ID] = p
			platByDir[strings.ToLower(p.RocknixDir)] = p
		}
	}

	entriesMap := map[string]*BIOSEntry{}
	ensure := func(fileName string) *BIOSEntry {
		key := strings.ToLower(strings.TrimSpace(fileName))
		if e, ok := entriesMap[key]; ok {
			return e
		}
		e := &BIOSEntry{
			FileName: fileName,
			Status:   BIOSMissing,
		}
		entriesMap[key] = e
		return e
	}

	// 1. Collect firmware specs from cores used by locally downloaded ROMs and installed .info files.
	locals, _ := m.store.ListLocalRoms()
	seenCores := map[string]bool{}
	for _, lr := range locals {
		core := m.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), lr.CoreOverride)
		if core == "" || seenCores[core] {
			continue
		}
		seenCores[core] = true
		info := rocknix.ReadCoreInfo("", core)
		p := platByDir[strings.ToLower(lr.PlatformDir)]
		for _, spec := range info.Firmwares {
			bn := filepath.Base(spec.Path)
			e := ensure(bn)
			e.IsKnownBIOS = true
			// Always prefer knownBIOSMap (e.g. gba_bios.bin -> gba) over local ROM platform (e.g. GB running on mgba).
			if e.PlatformID == 0 {
				if kp, ok := resolvePlatformForBIOS(bn, platByDir); ok {
					e.PlatformID = kp.ID
					e.PlatformName = kp.Name
					e.PlatformDir = kp.RocknixDir
				} else if p.ID > 0 {
					e.PlatformID = p.ID
					e.PlatformName = p.Name
					e.PlatformDir = p.RocknixDir
				}
			}
			if !slices.Contains(e.UsedByCores, core) {
				e.UsedByCores = append(e.UsedByCores, core)
			}
		}
	}
	// Scan all detected OS info directories instead of hardcoding /tmp/cores.
	var infoScanDirs []string
	if m.HostPlatform() != "android" {
		for _, loc := range platform.DetectForApp(m.cfg.AppDir()).CoreLocations {
			d := loc.InfoDir
			if d == "" {
				d = loc.Dir
			}
			if d != "" {
				infoScanDirs = append(infoScanDirs, d)
			}
		}
	}
	if len(infoScanDirs) == 0 && m.HostPlatform() != "android" {
		infoScanDirs = []string{rocknix.InstalledCoresDir}
	}
	for _, infoDir := range infoScanDirs {
		infoEntries, err := os.ReadDir(infoDir)
		if err != nil {
			continue
		}
		for _, de := range infoEntries {
			if de.IsDir() || !strings.HasSuffix(de.Name(), "_libretro.info") {
				continue
			}
			core := strings.TrimSuffix(de.Name(), "_libretro.info")
			if seenCores[core] {
				continue
			}
			seenCores[core] = true
			info := rocknix.ReadCoreInfo(infoDir, core)
			for _, spec := range info.Firmwares {
				bn := filepath.Base(spec.Path)
				// Only surface core firmware entries when matched to a cached platform or known BIOS.
				kp, hasKP := resolvePlatformForBIOS(bn, platByDir)
				if !hasKP {
					continue
				}
				e := ensure(bn)
				e.IsKnownBIOS = true
				if e.PlatformID == 0 {
					e.PlatformID = kp.ID
					e.PlatformName = kp.Name
					e.PlatformDir = kp.RocknixDir
				}
				if !slices.Contains(e.UsedByCores, core) {
					e.UsedByCores = append(e.UsedByCores, core)
				}
			}
		}
	}

	// 1b. Populate expected BIOS entries from knownBIOSMap for cached platforms (critical on Android
	// where ROCKNIX's /usr/share/libretro/info directory does not exist).
	if plats, pErr := m.store.ListPlatforms(); pErr == nil {
		for _, p := range filterActivePlatforms(plats) {
			coreName := emu.CanonicalCoreName(m.ActiveCoreFor(p.RocknixDir, "", ""))
			for _, fname := range ExpectedBIOSFilesForPlatformDir(p.RocknixDir) {
				e := ensure(fname)
				e.IsKnownBIOS = true
				if e.PlatformID == 0 {
					e.PlatformID = p.ID
					e.PlatformName = p.Name
					e.PlatformDir = p.RocknixDir
				}
				if coreName != "" && !slices.Contains(e.UsedByCores, coreName) {
					e.UsedByCores = append(e.UsedByCores, coreName)
				}
			}
		}
	}

	// 2. Scan local BIOSDir.
	if dirEntries, err := os.ReadDir(m.cfg.BIOSDir); err == nil {
		for _, de := range dirEntries {
			if de.IsDir() {
				continue
			}
			name := de.Name()
			if isIgnoredBIOSFile(name) {
				continue
			}
			full := filepath.Join(m.cfg.BIOSDir, name)
			fi, err := de.Info()
			if err != nil {
				continue
			}
			e := ensure(name)
			e.HasLocal = true
			e.LocalPath = full
			e.LocalSize = fi.Size()
			e.LocalModTime = fi.ModTime()
			e.LocalMD5, e.LocalCRC, _ = HashFileMD5AndCRC32(full)
			if _, ok := knownBIOSMap[strings.ToLower(name)]; ok {
				e.IsKnownBIOS = true
				if e.PlatformID == 0 {
					if kp, found := resolvePlatformForBIOS(name, platByDir); found {
						e.PlatformID = kp.ID
						e.PlatformName = kp.Name
						e.PlatformDir = kp.RocknixDir
					}
				}
			}
			e.LocalVerified = isOfficialBIOS(name, e.LocalCRC, e.LocalMD5)
		}
	}

	// 3. Fetch server firmware list if online.
	var fetchErr error
	if online && m.client != nil {
		pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		fwList, err := m.client.GetFirmware(pctx, 0)
		cancel()
		if err != nil {
			fetchErr = err
		} else {
			for _, fw := range fwList {
				e := ensure(fw.FileName)
				e.HasServer = true
				e.ServerID = fw.ID
				e.ServerSize = fw.FileSizeBytes
				e.ServerMD5 = strings.ToLower(strings.TrimSpace(fw.MD5Hash))
				e.ServerCRC = strings.ToUpper(strings.TrimSpace(fw.CRCHash))
				e.ServerVerified = fw.IsVerified || isOfficialBIOS(fw.FileName, e.ServerCRC, e.ServerMD5)
				e.ServerUpdatedAt = fw.UpdatedAt
				if e.ServerUpdatedAt.IsZero() {
					e.ServerUpdatedAt = fw.CreatedAt
				}
				if fw.PlatformID > 0 {
					e.PlatformID = fw.PlatformID
					if p, ok := platByID[fw.PlatformID]; ok {
						e.PlatformName = p.Name
						e.PlatformDir = p.RocknixDir
					}
				}
			}
		}
	}

	out := make([]BIOSEntry, 0, len(entriesMap))
	for _, e := range entriesMap {
		switch {
		case e.HasLocal && e.HasServer:
			md5Match := e.ServerMD5 != "" && strings.EqualFold(e.LocalMD5, e.ServerMD5)
			crcMatch := e.ServerCRC != "" && strings.EqualFold(e.LocalCRC, e.ServerCRC)
			if md5Match || crcMatch || (e.ServerMD5 == "" && e.ServerCRC == "" && e.LocalSize == e.ServerSize) {
				e.Status = BIOSMatch
			} else {
				e.Status = BIOSDiff
			}
		case !e.HasLocal && e.HasServer:
			e.Status = BIOSServerOnly
		case e.HasLocal && !e.HasServer:
			e.Status = BIOSLocalOnly
		default:
			e.Status = BIOSMissing
		}
		e.RecommendedAction = DecideSmartBIOSSync(*e, m.cfg.BIOSSyncMode)
		sort.Strings(e.UsedByCores)
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool {
		oi, oj := biosStatusOrder(out[i].Status), biosStatusOrder(out[j].Status)
		if oi != oj {
			return oi < oj
		}
		if out[i].IsKnownBIOS != out[j].IsKnownBIOS {
			return out[i].IsKnownBIOS
		}
		return strings.ToLower(out[i].FileName) < strings.ToLower(out[j].FileName)
	})
	return out, fetchErr
}

func (m *Manager) SyncSingleBIOSFromServer(ctx context.Context, entry BIOSEntry) error {
	if !entry.HasServer || entry.ServerID <= 0 {
		return fmt.Errorf("BIOS %s is not available on RomM server", entry.FileName)
	}
	if err := os.MkdirAll(m.cfg.BIOSDir, 0o755); err != nil {
		return err
	}
	dest := filepath.Join(m.cfg.BIOSDir, filepath.Base(entry.FileName))
	if _, err := rocknix.BackupFile(dest, filepath.Join(m.cfg.BIOSDir, ".backup"), m.cfg.BackupKeepCount); err != nil {
		return err
	}
	if _, err := m.client.DownloadFirmware(ctx, entry.ServerID, entry.FileName, dest, nil); err != nil {
		log.Printf("BIOS download failed file=%s id=%d: %v", entry.FileName, entry.ServerID, err)
		_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "bios", Action: "download", RomName: entry.FileName, Detail: err.Error(), OK: false})
		return err
	}
	log.Printf("BIOS synced from server: %s (id=%d)", entry.FileName, entry.ServerID)
	_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "bios", Action: "download", RomName: entry.FileName, Detail: fmt.Sprintf("#%d", entry.ServerID), OK: true})
	return nil
}

func (m *Manager) UploadSingleBIOSToServer(ctx context.Context, entry BIOSEntry) error {
	if !entry.HasLocal || entry.LocalPath == "" {
		return fmt.Errorf("BIOS %s is not on device", entry.FileName)
	}
	platID := entry.PlatformID
	if platID <= 0 {
		return fmt.Errorf("cannot determine RomM platform for %s", entry.FileName)
	}
	if _, err := m.client.UploadFirmware(ctx, platID, entry.LocalPath); err != nil {
		log.Printf("BIOS upload failed file=%s plat=%d: %v", entry.FileName, platID, err)
		_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "bios", Action: "upload", RomName: entry.FileName, Detail: err.Error(), OK: false})
		return err
	}
	log.Printf("BIOS uploaded to server: %s (plat=%d)", entry.FileName, platID)
	_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "bios", Action: "upload", RomName: entry.FileName, Detail: fmt.Sprintf("plat#%d", platID), OK: true})
	return nil
}

func (m *Manager) DeleteLocalBIOS(entry BIOSEntry) error {
	if !entry.HasLocal || entry.LocalPath == "" {
		return fmt.Errorf("BIOS %s is not on device", entry.FileName)
	}
	if _, err := rocknix.BackupFile(entry.LocalPath, filepath.Join(m.cfg.BIOSDir, ".backup"), m.cfg.BackupKeepCount); err != nil {
		return err
	}
	if err := os.Remove(entry.LocalPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	log.Printf("BIOS deleted locally (backed up): %s", entry.FileName)
	_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "bios", Action: "delete-local", RomName: entry.FileName, Detail: "backed up", OK: true})
	return nil
}

// DecideSmartBIOSSync determines the recommended sync action for a BIOS entry
// under the configured mode ("2way", "download", or "off").
func DecideSmartBIOSSync(e BIOSEntry, mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "off":
		return "none"
	case "download":
		if e.Status == BIOSServerOnly || e.Status == BIOSDiff {
			return "download"
		}
		if e.Status == BIOSMatch {
			return "match"
		}
		return "none"
	default: // "2way"
		switch e.Status {
		case BIOSMatch:
			return "match"
		case BIOSServerOnly:
			return "download"
		case BIOSLocalOnly:
			if e.IsKnownBIOS && e.PlatformID > 0 {
				return "upload"
			}
			return "none"
		case BIOSDiff:
			if e.ServerVerified && !e.LocalVerified {
				return "download"
			}
			if e.LocalVerified && !e.ServerVerified {
				return "replace_server"
			}
			if !e.ServerUpdatedAt.IsZero() && !e.LocalModTime.IsZero() {
				if e.ServerUpdatedAt.After(e.LocalModTime.Add(2 * time.Second)) {
					return "download"
				}
				if e.LocalModTime.After(e.ServerUpdatedAt.Add(2 * time.Second)) {
					return "replace_server"
				}
			}
			return "download"
		default:
			return "none"
		}
	}
}

func (m *Manager) ReplaceServerBIOSWithLocal(ctx context.Context, entry BIOSEntry) error {
	if !entry.HasLocal || entry.LocalPath == "" {
		return fmt.Errorf("BIOS %s is not on device", entry.FileName)
	}
	if entry.PlatformID <= 0 {
		return fmt.Errorf("cannot determine RomM platform for %s", entry.FileName)
	}
	if entry.ServerID > 0 {
		if err := m.client.DeleteFirmware(ctx, []int{entry.ServerID}); err != nil {
			log.Printf("BIOS replace delete warning file=%s id=%d: %v", entry.FileName, entry.ServerID, err)
			return err
		}
	}
	return m.UploadSingleBIOSToServer(ctx, entry)
}

func computeLocalBIOSFingerprint(biosDir string) string {
	var parts []string
	_ = filepath.WalkDir(biosDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, rErr := filepath.Rel(biosDir, path)
		if rErr != nil {
			rel = d.Name()
		}
		fi, sErr := d.Info()
		if sErr != nil {
			return nil
		}
		parts = append(parts, fmt.Sprintf("%s|%d|%d", filepath.ToSlash(rel), fi.Size(), fi.ModTime().UnixNano()))
		return nil
	})
	sort.Strings(parts)
	h := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(h[:])
}

func computeServerBIOSFingerprint(fwList []romm.Firmware) string {
	parts := make([]string, 0, len(fwList))
	for _, fw := range fwList {
		ts := fw.UpdatedAt
		if ts.IsZero() {
			ts = fw.CreatedAt
		}
		parts = append(parts, fmt.Sprintf("%d|%s|%s|%d|%s", fw.ID, fw.FileName, strings.ToLower(strings.TrimSpace(fw.MD5Hash)), fw.FileSizeBytes, ts.UTC().Format(time.RFC3339)))
	}
	sort.Strings(parts)
	h := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(h[:])
}

func (m *Manager) SmartSyncAllBIOS(ctx context.Context, mode string, onProgress func(string)) (downloaded, uploaded, skipped int, errs []string) {
	if strings.EqualFold(strings.TrimSpace(mode), "off") {
		return 0, 0, 0, nil
	}
	diffMode := m.cfg.SyncMode != "full"
	var preFP string
	if diffMode && m.client != nil && m.store != nil {
		pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		fwList, fwErr := m.client.GetFirmware(pctx, 0)
		cancel()
		if fwErr == nil {
			localFP := computeLocalBIOSFingerprint(m.cfg.BIOSDir)
			srvFP := computeServerBIOSFingerprint(fwList)
			preFP = fmt.Sprintf("%s|%s|%s", strings.ToLower(strings.TrimSpace(mode)), srvFP, localFP)
			if prev, gErr := m.store.GetSyncMeta("bios_sync_fp"); gErr == nil && prev != "" && prev == preFP {
				log.Printf("SmartSyncAllBIOS diff: unchanged (skipped) mode=%s", mode)
				return 0, 0, 0, nil
			}
		}
	}
	entries, err := m.BuildBIOSCatalog(ctx, true)
	if err != nil {
		errs = append(errs, err.Error())
		return 0, 0, 0, errs
	}
	isForbidden := func(err error) bool {
		var se *romm.StatusError
		return errors.As(err, &se) && se.StatusCode == 403
	}
	uploadForbidden := false
	for _, e := range entries {
		act := DecideSmartBIOSSync(e, mode)
		switch act {
		case "download":
			if onProgress != nil {
				onProgress("Downloading BIOS: " + e.FileName)
			}
			if err := m.SyncSingleBIOSFromServer(ctx, e); err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", e.FileName, err))
			} else {
				downloaded++
			}
		case "upload":
			if uploadForbidden {
				skipped++
				continue
			}
			if onProgress != nil {
				onProgress("Uploading BIOS: " + e.FileName)
			}
			if err := m.UploadSingleBIOSToServer(ctx, e); err != nil {
				if isForbidden(err) {
					log.Printf("BIOS upload skipped: RomM account lacks firmware.write permission (HTTP 403)")
					uploadForbidden = true
					skipped++
					continue
				}
				errs = append(errs, fmt.Sprintf("%s: %v", e.FileName, err))
			} else {
				uploaded++
			}
		case "replace_server":
			if uploadForbidden {
				skipped++
				continue
			}
			if onProgress != nil {
				onProgress("Replacing server BIOS: " + e.FileName)
			}
			if err := m.ReplaceServerBIOSWithLocal(ctx, e); err != nil {
				if isForbidden(err) {
					log.Printf("BIOS replace skipped: RomM account lacks firmware.write permission (HTTP 403)")
					uploadForbidden = true
					skipped++
					continue
				}
				errs = append(errs, fmt.Sprintf("%s: %v", e.FileName, err))
			} else {
				uploaded++
			}
		default:
			skipped++
		}
	}
	if diffMode && len(errs) == 0 && m.client != nil && m.store != nil {
		localFP := computeLocalBIOSFingerprint(m.cfg.BIOSDir)
		postFP := preFP
		if downloaded > 0 || uploaded > 0 || postFP == "" {
			pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			fwList, fwErr := m.client.GetFirmware(pctx, 0)
			cancel()
			if fwErr == nil {
				postFP = fmt.Sprintf("%s|%s|%s", strings.ToLower(strings.TrimSpace(mode)), computeServerBIOSFingerprint(fwList), localFP)
			}
		}
		if postFP != "" {
			_ = m.store.SetSyncMeta("bios_sync_fp", postFP)
		}
	}
	log.Printf("SmartSyncAllBIOS mode=%s entries=%d dl=%d up=%d skip=%d errs=%v", mode, len(entries), downloaded, uploaded, skipped, errs)
	return downloaded, uploaded, skipped, errs
}

func (m *Manager) SyncAllBIOSFromServer(ctx context.Context, overwriteDiff bool, onProgress func(string)) (downloaded, skipped int, errs []string) {
	entries, err := m.BuildBIOSCatalog(ctx, true)
	if err != nil {
		errs = append(errs, err.Error())
		return 0, 0, errs
	}
	for _, e := range entries {
		if !e.HasServer {
			continue
		}
		if e.Status == BIOSMatch {
			skipped++
			continue
		}
		if e.Status == BIOSDiff && !overwriteDiff {
			skipped++
			continue
		}
		if onProgress != nil {
			onProgress("Syncing BIOS: " + e.FileName)
		}
		if err := m.SyncSingleBIOSFromServer(ctx, e); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", e.FileName, err))
		} else {
			downloaded++
		}
	}
	return downloaded, skipped, errs
}

func (m *Manager) BuildCoreCompatCatalog(ctx context.Context, online bool) ([]CoreCompatEntry, error) {
	biosList, _ := m.BuildBIOSCatalog(ctx, online)
	return m.buildCoreCompatCatalogWithBIOS(ctx, online, biosList)
}

func (m *Manager) buildCoreCompatCatalogWithBIOS(ctx context.Context, online bool, biosList []BIOSEntry) ([]CoreCompatEntry, error) {
	biosByCore := map[string][]BIOSEntry{}
	for _, be := range biosList {
		for _, c := range be.UsedByCores {
			biosByCore[strings.ToLower(c)] = append(biosByCore[strings.ToLower(c)], be)
		}
	}

	platByDir := map[string]store.Platform{}
	if plats, err := m.store.ListPlatforms(); err == nil {
		for _, p := range plats {
			platByDir[strings.ToLower(p.RocknixDir)] = p
		}
	}

	isAndroid := m.HostPlatform() == "android"
	var androidDetected map[string]AndroidDetectedCore
	if isAndroid {
		androidDetected = DetectAndroidRetroArchCores(m.androidRetroArchRoot(), m.androidCoresDir(), m.detectedCoresCachePath())
	}
	installedSnap := m.installedSnapshot()
	raLocal := m.RetroArchVersion()
	locals, _ := m.store.ListLocalRoms()
	coreMap := map[string]*CoreCompatEntry{}
	var labelTargets []struct {
		romID int
		key   string
	}
	for _, lr := range locals {
		core := m.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), lr.CoreOverride)
		if core == "" {
			continue
		}
		canon := emu.CanonicalCoreName(core)
		if canon == "" {
			canon = strings.ToLower(core)
		}
		key := strings.ToLower(canon)
		if _, ok := coreMap[key]; !ok {
			pName := lr.PlatformDir
			if p, ok := platByDir[strings.ToLower(lr.PlatformDir)]; ok && p.Name != "" {
				pName = p.Name
			}
			insp := m.InspectCore(canon)
			entry := &CoreCompatEntry{
				Core:           core,
				DisplayName:    emu.RetroArchCoreDisplayLabel(canon),
				PlatformName:   pName,
				LocalRAVersion: raLocal,
				Detected:       insp.Detected,
				DetectedPaths:  m.detectedPathsSummary(insp),
				ActivePath:     insp.ActivePath,
				HasOSBundled:   insp.HasOSBundled,
				HasBackup:      insp.Backup != nil,
				BIOSStatus:     BIOSMatch,
				Status:         "NO SERVER DATA",
			}
			if insp.Backup != nil {
				entry.BackupOriginalPath = insp.Backup.OriginalPath
				entry.BackupCreatedAt = insp.Backup.CreatedAt
			}
			if isAndroid {
				dc := androidDetected[key]
				entry.LocalVersion = firstNonEmpty(dc.Version, m.ReadLocalCoreVersion(canon))
				entry.InRetroArch = dc.InRetroArch
				entry.Installed = true
			} else {
				info := rocknix.ReadCoreInfo("", core)
				entry.LocalVersion = info.Version
				resolved := rocknix.ResolveInstalledCore(core, installedSnap)
				entry.Installed = resolved != "" || insp.Detected
				entry.InRetroArch = entry.Installed
			}
			if !entry.Installed {
				entry.Status = "CORE MISSING"
			}
			coreMap[key] = entry
		}
		if online && m.client != nil {
			labelTargets = append(labelTargets, struct {
				romID int
				key   string
			}{romID: lr.RomID, key: key})
		}
	}

	// Inspect server state/save labels concurrently with bounded 4-worker pool.
	if online && m.client != nil && len(labelTargets) > 0 {
		var labelMu sync.Mutex
		hasBoth := func(key string) bool {
			labelMu.Lock()
			defer labelMu.Unlock()
			e := coreMap[key]
			return e == nil || (e.ServerVersion != "" && e.ServerRAVersion != "")
		}
		applyLabels := func(key string, labels []string) {
			if len(labels) == 0 {
				return
			}
			meta := ParseCompatLabels(labels)
			if meta.Core != "" && emu.CanonicalCoreName(meta.Core) != key {
				return
			}
			if meta.CoreVersion == "" && meta.RetroArchVersion == "" {
				return
			}
			labelMu.Lock()
			entry := coreMap[key]
			if entry != nil {
				if entry.ServerVersion == "" && meta.CoreVersion != "" {
					entry.ServerVersion = meta.CoreVersion
				}
				if entry.ServerRAVersion == "" && meta.RetroArchVersion != "" {
					entry.ServerRAVersion = meta.RetroArchVersion
				}
			}
			labelMu.Unlock()
		}
		workers := 4
		if len(labelTargets) < workers {
			workers = len(labelTargets)
		}
		jobs := make(chan struct {
			romID int
			key   string
		}, len(labelTargets))
		for _, lt := range labelTargets {
			jobs <- lt
		}
		close(jobs)
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for lt := range jobs {
					if hasBoth(lt.key) {
						continue
					}
					pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
					states, sErr := m.client.ListStates(pctx, lt.romID)
					cancel()
					if sErr == nil {
						for _, rs := range states {
							applyLabels(lt.key, rs.Labels)
							if hasBoth(lt.key) {
								break
							}
						}
					}
					if hasBoth(lt.key) {
						continue
					}
					pctx, cancel = context.WithTimeout(ctx, 6*time.Second)
					saves, sErr := m.client.ListSaves(pctx, lt.romID, m.cfg.DeviceID)
					cancel()
					if sErr == nil {
						for _, sv := range saves {
							applyLabels(lt.key, sv.Labels)
							if hasBoth(lt.key) {
								break
							}
						}
					}
				}
			}()
		}
		wg.Wait()
	}

	out := make([]CoreCompatEntry, 0, len(coreMap))
	for key, e := range coreMap {
		var diffNames, missNames []string
		for _, be := range biosByCore[key] {
			switch be.Status {
			case BIOSDiff:
				diffNames = append(diffNames, be.FileName)
			case BIOSServerOnly:
				missNames = append(missNames, be.FileName)
			}
		}
		switch {
		case len(diffNames) > 0:
			e.BIOSStatus = BIOSDiff
			e.BIOSDetail = "Diff: " + strings.Join(diffNames, ", ")
		case len(missNames) > 0:
			e.BIOSStatus = BIOSServerOnly
			e.BIOSDetail = "On server: " + strings.Join(missNames, ", ")
		default:
			e.BIOSStatus = BIOSMatch
			e.BIOSDetail = "OK"
		}

		switch {
		case !e.Installed:
			e.Status = "CORE MISSING"
		case e.BIOSStatus == BIOSDiff || e.BIOSStatus == BIOSServerOnly:
			e.Status = "BIOS DIFF"
		case e.ServerVersion != "" && e.LocalVersion != "" && !strings.EqualFold(e.LocalVersion, e.ServerVersion):
			e.Status = "VER DIFF"
		case e.ServerRAVersion != "" && e.LocalRAVersion != "" && !raVersionsMatch(e.LocalRAVersion, e.ServerRAVersion):
			e.Status = "VER DIFF"
		case e.ServerVersion != "" || e.ServerRAVersion != "":
			e.Status = "MATCH"
		case e.InRetroArch || e.Installed:
			e.Status = "READY"
		default:
			e.Status = "NO SERVER DATA"
		}
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Core < out[j].Core })
	return out, nil
}

// RequiredCoreEntry describes a libretro core required by one or more platforms in the user's library.
type RequiredCoreEntry struct {
	CoreName           string   `json:"core_name"`
	DisplayName        string   `json:"display_name"`
	SoFileName         string   `json:"so_file_name"`
	Platforms          []string `json:"platforms"`
	LocalVersion       string   `json:"local_version,omitempty"`
	Downloaded         bool     `json:"downloaded"`
	InRetroArch        bool     `json:"in_retroarch"`
	Status             string   `json:"status,omitempty"`
	DownloadedPath     string   `json:"downloaded_path,omitempty"`
	Detected           bool     `json:"detected"`
	DetectedPaths      []string `json:"detected_paths,omitempty"`
	ActivePath         string   `json:"active_path,omitempty"`
	HasOSBundled       bool     `json:"has_os_bundled"`
	HasBackup          bool     `json:"has_backup"`
	BackupOriginalPath string   `json:"backup_original_path,omitempty"`
	BackupCreatedAt    string   `json:"backup_created_at,omitempty"`
}

// BuildRequiredCoresForPlatforms inspects cached platforms and returns deduplicated required libretro cores.
func (m *Manager) BuildRequiredCoresForPlatforms(coresDir string, androidTarget bool) []RequiredCoreEntry {
	plats, err := m.store.ListPlatforms()
	if err != nil {
		return nil
	}
	var androidDetected map[string]AndroidDetectedCore
	if androidTarget {
		androidDetected = DetectAndroidRetroArchCores(m.androidRetroArchRoot(), coresDir, m.detectedCoresCachePath())
	}
	installedSnap := m.installedSnapshot()
	byCore := map[string]*RequiredCoreEntry{}
	for _, p := range filterActivePlatforms(plats) {
		rawCore := m.ActiveCoreFor(p.RocknixDir, "", "")
		if rawCore == "" {
			continue
		}
		canonical := emu.CanonicalCoreName(rawCore)
		if canonical == "" {
			continue
		}
		entry, ok := byCore[canonical]
		if !ok {
			soName := emu.LinuxCoreFileName(canonical)
			if androidTarget {
				soName = emu.AndroidCoreFileName(canonical)
			}
			insp := m.InspectCore(canonical)
			entry = &RequiredCoreEntry{
				CoreName:      canonical,
				DisplayName:   emu.RetroArchCoreDisplayLabel(canonical),
				SoFileName:    soName,
				Detected:      insp.Detected,
				DetectedPaths: m.detectedPathsSummary(insp),
				ActivePath:    insp.ActivePath,
				HasOSBundled:  insp.HasOSBundled,
				HasBackup:     insp.Backup != nil,
			}
			if insp.Backup != nil {
				entry.BackupOriginalPath = insp.Backup.OriginalPath
				entry.BackupCreatedAt = insp.Backup.CreatedAt
			}
			if coresDir != "" && soName != "" {
				cand := filepath.Join(coresDir, soName)
				if fi, sErr := os.Stat(cand); sErr == nil && fi.Size() > 0 {
					entry.Downloaded = true
					entry.DownloadedPath = cand
				}
			}
			if androidTarget {
				dc := androidDetected[strings.ToLower(canonical)]
				entry.InRetroArch = dc.InRetroArch
				entry.LocalVersion = firstNonEmpty(dc.Version, ReadAndroidCoreInfoVersion(m.androidRetroArchRoot(), coresDir, canonical))
				switch {
				case entry.InRetroArch:
					entry.Status = "IN RETROARCH"
				case entry.Downloaded:
					entry.Status = "DOWNLOADED"
				default:
					entry.Status = "SERVER"
				}
			} else {
				entry.LocalVersion = rocknix.ReadCoreVersion("", canonical)
				if rocknix.ResolveInstalledCore(canonical, installedSnap) != "" || insp.Detected {
					entry.InRetroArch = true
					entry.Status = "SYNC"
				} else {
					entry.Status = "SERVER"
				}
			}
			byCore[canonical] = entry
		}
		pLabel := p.Name
		if pLabel == "" {
			pLabel = strings.ToUpper(p.RocknixDir)
		}
		exists := false
		for _, ex := range entry.Platforms {
			if strings.EqualFold(ex, pLabel) {
				exists = true
				break
			}
		}
		if !exists {
			entry.Platforms = append(entry.Platforms, pLabel)
		}
	}
	out := make([]RequiredCoreEntry, 0, len(byCore))
	for _, e := range byCore {
		sort.Strings(e.Platforms)
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CoreName < out[j].CoreName
	})
	return out
}

// UpdateRocknixCore installs or reinstalls a core for the current OS using location-preserving backup.
func (m *Manager) UpdateRocknixCore(ctx context.Context, coreName string) (string, error) {
	insp, err := m.InstallCoreWithBackup(ctx, coreName, "")
	if err != nil {
		return "", err
	}
	if insp.Backup != nil && insp.Backup.InstalledPath != "" {
		return insp.Backup.InstalledPath, nil
	}
	return insp.ActivePath, nil
}

// UpdateAllRocknixCores updates all required cores for platforms in the library.
func (m *Manager) UpdateAllRocknixCores(ctx context.Context, onProgress func(string)) (int, []string) {
	updated, _, errs := m.UpdateAllCoresWithOpts(ctx, true, onProgress)
	return updated, errs
}

// CheckLaunchCompatibility never blocks launch before RetroArch tries to run.
// Core resolution/fallbacks and BIOS/HLE auto-match run silently; popups appear
// only if launching genuinely fails.
func (m *Manager) CheckLaunchCompatibility(ctx context.Context, romID int, loadState *StateEntry, online bool) *CompatWarning {
	return nil
}
