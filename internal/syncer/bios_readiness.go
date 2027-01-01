package syncer

import (
	"context"
	"crypto/md5"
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

	"romm-sync/internal/emu"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

const MaxBIOSUploadBytes int64 = 64 * 1024 * 1024 // 64 MiB

var (
	ErrBIOSTooLarge         = errors.New("BIOS file exceeds 64 MB limit")
	ErrBIOSInvalidFormat    = errors.New("unsupported BIOS file format")
	ErrBIOSEmpty            = errors.New("BIOS file is empty")
	ErrBIOSOverwriteVerified = errors.New("refusing to overwrite a verified official BIOS with an unverified file")
)

var allowedBIOSExts = map[string]bool{
	".bin":   true,
	".rom":   true,
	".bios":  true,
	".img":   true,
	".pce":   true,
	".sms":   true,
	".gg":    true,
	".dat":   true,
	".ic":    true,
	".lo":    true,
	".a500":  true,
	".a1200": true,
	".st":    true,
	".fd":    true,
	".raw":   true,
	".keys":  true,
}

var blockedBIOSExts = map[string]bool{
	".apk":  true,
	".exe":  true,
	".msi":  true,
	".sh":   true,
	".bat":  true,
	".so":   true,
	".dll":  true,
	".dmg":  true,
	".pkg":  true,
	".iso":  true,
	".cso":  true,
	".chd":  true,
	".rvz":  true,
	".wbfs": true,
	".nsp":  true,
	".xci":  true,
	".cue":  true,
}

var allowedArchiveBIOSNames = map[string]bool{
	"neogeo.zip":     true,
	"neocd.zip":      true,
	"pgm.zip":        true,
	"skns.zip":       true,
	"awbios.zip":     true,
	"naomi.zip":      true,
	"atomiswave.zip": true,
}

// filterActivePlatforms returns only platforms that have games (RomCount > 0 || LocalCount > 0).
// If no platform in the store reports a count (e.g. minimal unit test fixtures), all are returned.
func filterActivePlatforms(plats []store.Platform) []store.Platform {
	hasAnyCount := false
	for _, p := range plats {
		if p.RomCount > 0 || p.LocalCount > 0 {
			hasAnyCount = true
			break
		}
	}
	if !hasAnyCount {
		return plats
	}
	out := make([]store.Platform, 0, len(plats))
	for _, p := range plats {
		if p.RomCount > 0 || p.LocalCount > 0 {
			out = append(out, p)
		}
	}
	return out
}

// SanitizeBIOSSubfolder validates an optional relative subfolder inside BIOSDir (e.g. "dc", "fbneo").
func SanitizeBIOSSubfolder(subDir string) (string, error) {
	s := strings.ReplaceAll(strings.TrimSpace(subDir), "\\", "/")
	s = strings.Trim(s, "/")
	if s == "" || s == "." || strings.EqualFold(s, "root") {
		return "", nil
	}
	if strings.HasPrefix(s, "/") || strings.Contains(s, ":") {
		return "", fmt.Errorf("%w: invalid subfolder %q", ErrBIOSInvalidFormat, subDir)
	}
	parts := strings.Split(s, "/")
	cleanParts := make([]string, 0, len(parts))
	for _, part := range parts {
		p := strings.TrimSpace(part)
		if p == "" || p == "." {
			continue
		}
		if p == ".." || strings.HasPrefix(p, ".") {
			return "", fmt.Errorf("%w: invalid subfolder segment %q", ErrBIOSInvalidFormat, p)
		}
		cleanParts = append(cleanParts, p)
	}
	return strings.Join(cleanParts, string(filepath.Separator)), nil
}

// BIOSImportResult reports the outcome of importing a user-supplied BIOS file.
type BIOSImportResult struct {
	FileName       string `json:"file_name"`
	LocalPath      string `json:"local_path"`
	Size           int64  `json:"size"`
	MD5            string `json:"md5"`
	CRC32          string `json:"crc32"`
	IsKnownBIOS    bool   `json:"is_known_bios"`
	Verified       bool   `json:"verified"`
	Warning        string `json:"warning,omitempty"`
	PlatformID     int    `json:"platform_id,omitempty"`
	PlatformDir    string `json:"platform_dir,omitempty"`
	ServerUploaded bool   `json:"server_uploaded"`
	ServerWarning  string `json:"server_warning,omitempty"`
}

// EmulatorReadinessEntry combines Core status and BIOS status for a single emulator card.
type EmulatorReadinessEntry struct {
	CoreName           string      `json:"core_name"`
	DisplayName        string      `json:"display_name"`
	SoFileName         string      `json:"so_file_name"`
	Platforms          []string    `json:"platforms"`
	PrimaryPlatformID  int         `json:"primary_platform_id,omitempty"`
	PrimaryPlatformDir string      `json:"primary_platform_dir,omitempty"`
	LocalVersion       string      `json:"local_version,omitempty"`
	Downloaded         bool        `json:"downloaded"`
	InRetroArch        bool        `json:"in_retroarch"`
	DownloadedPath     string      `json:"downloaded_path,omitempty"`
	Detected           bool        `json:"detected"`
	DetectedPaths      []string    `json:"detected_paths,omitempty"`
	ActivePath         string      `json:"active_path,omitempty"`
	HasOSBundled       bool        `json:"has_os_bundled"`
	HasBackup          bool        `json:"has_backup"`
	BackupOriginalPath string      `json:"backup_original_path,omitempty"`
	BackupCreatedAt    string      `json:"backup_created_at,omitempty"`
	CoreStatus         string      `json:"core_status"`
	SupportsHLE        bool        `json:"supports_hle"`
	BIOSRequired       bool        `json:"bios_required"`
	AllowBIOSUpload    bool        `json:"allow_bios_upload"`
	BIOSStatus         string      `json:"bios_status"`
	BIOSSummary        string      `json:"bios_summary"`
	BIOSReadyCount     int         `json:"bios_ready_count"`
	BIOSTotalCount     int         `json:"bios_total_count"`
	BIOSEntries        []BIOSEntry `json:"bios_entries"`
	OverallStatus      string      `json:"overall_status"` // READY | PARTIAL | MISSING
}

// BIOSCompatBundle holds BIOS catalog, Core compatibility catalog, required cores,
// and unified overview computed from a single scan pass.
type BIOSCompatBundle struct {
	BIOSEntries   []BIOSEntry
	CoreEntries   []CoreCompatEntry
	RequiredCores []RequiredCoreEntry
	Overview      *BIOSOverview
}

// BIOSOverview bundles unified emulator cards plus any unmatched BIOS files.
type BIOSOverview struct {
	Emulators      []EmulatorReadinessEntry `json:"emulators"`
	OtherBIOS      []BIOSEntry              `json:"other_bios"`
	CoresReady     int                      `json:"cores_ready"`
	CoresTotal     int                      `json:"cores_total"`
	BIOSReady      int                      `json:"bios_ready"`
	BIOSTotal      int                      `json:"bios_total"`
	MissingCount   int                      `json:"missing_count"`
	BIOSCompatMode string                   `json:"bios_compat_mode"`
	BIOSSyncMode   string                   `json:"bios_sync_mode"`
}

// ValidateBIOSFileNameAndExt sanitizes a filename against path traversal and enforces
// strict known BIOS extensions.
func ValidateBIOSFileNameAndExt(rawName string) (string, error) {
	return ValidateBIOSFileNameAndExtWithOpts(rawName, false)
}

// ValidateBIOSFileNameAndExtWithOpts validates a BIOS filename. When allowCustom is true,
// unknown extensions/archives are accepted as long as they are not on the safety blocklist.
func ValidateBIOSFileNameAndExtWithOpts(rawName string, allowCustom bool) (string, error) {
	s := strings.ReplaceAll(strings.TrimSpace(rawName), "\\", "/")
	clean := filepath.Base(s)
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, ".") {
		return "", fmt.Errorf("%w: invalid filename %q", ErrBIOSInvalidFormat, rawName)
	}
	low := strings.ToLower(clean)
	ext := filepath.Ext(low)
	if blockedBIOSExts[ext] {
		return "", fmt.Errorf("%w: %q files cannot be uploaded as BIOS", ErrBIOSInvalidFormat, ext)
	}
	if ext == ".zip" || ext == ".7z" {
		if allowedArchiveBIOSNames[low] || allowCustom {
			return clean, nil
		}
		return "", fmt.Errorf("%w: %s archives require known arcade BIOS names (or enable Allow custom / unknown BIOS file)", ErrBIOSInvalidFormat, ext)
	}
	if allowedBIOSExts[ext] || allowCustom {
		return clean, nil
	}
	return "", fmt.Errorf("%w: %q is not a standard BIOS extension (enable Allow custom / unknown BIOS file to import it)", ErrBIOSInvalidFormat, ext)
}

// ExpectedBIOSFilesForPlatformDir returns sorted known BIOS filenames for a platform directory slug.
func ExpectedBIOSFilesForPlatformDir(platformDir string) []string {
	want := strings.ToLower(strings.TrimSpace(platformDir))
	if want == "" {
		return nil
	}
	var out []string
	for fname, spec := range knownBIOSMap {
		for _, pd := range spec.PlatformDirs {
			if strings.EqualFold(pd, want) {
				out = append(out, fname)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

func coreToPlatformDirs(core string) []string {
	c := strings.ToLower(strings.TrimSpace(emu.CanonicalCoreName(core)))
	switch {
	case strings.Contains(c, "pcsx") || strings.Contains(c, "swanstation") || strings.Contains(c, "duckstation") || strings.Contains(c, "mednafen_psx") || strings.Contains(c, "beetle_psx"):
		return []string{"psx"}
	case strings.Contains(c, "mgba"):
		return []string{"gba", "gb", "gbc"}
	case strings.Contains(c, "vba") || strings.Contains(c, "gpsp"):
		return []string{"gba"}
	case strings.Contains(c, "gambatte") || strings.Contains(c, "sameboy"):
		return []string{"gb", "gbc"}
	case strings.Contains(c, "melonds") || strings.Contains(c, "desmume"):
		return []string{"nds"}
	case strings.Contains(c, "flycast"):
		return []string{"dreamcast", "dc"}
	case strings.Contains(c, "yabause") || strings.Contains(c, "yabasanshiro") || strings.Contains(c, "beetle_saturn") || strings.Contains(c, "kronos"):
		return []string{"saturn"}
	case strings.Contains(c, "genesis_plus_gx") || strings.Contains(c, "picodrive"):
		return []string{"segacd", "mastersystem", "sms", "gamegear", "gg", "sega32x"}
	case strings.Contains(c, "mednafen_pce") || strings.Contains(c, "beetle_pce"):
		return []string{"pcenginecd", "pcengine", "pce", "tg16"}
	case strings.Contains(c, "fbneo") || strings.Contains(c, "neogeo"):
		return []string{"neogeo"}
	case strings.Contains(c, "fceumm") || strings.Contains(c, "nestopia"):
		return []string{"fds", "nes"}
	case strings.Contains(c, "handy"):
		return []string{"lynx"}
	case strings.Contains(c, "atari800"):
		return []string{"atari5200"}
	case strings.Contains(c, "prosystem"):
		return []string{"atari7800"}
	case strings.Contains(c, "opera"):
		return []string{"3do"}
	case strings.Contains(c, "a5200"):
		return []string{"atari5200"}
	case strings.Contains(c, "hatari"):
		return []string{"atarist"}
	case strings.Contains(c, "bluemsx"):
		return []string{"msx", "msx2", "coleco"}
	case strings.Contains(c, "freeintv"):
		return []string{"intellivision"}
	case strings.Contains(c, "neocd"):
		return []string{"neocd"}
	case strings.Contains(c, "pcfx"):
		return []string{"pcfx"}
	case strings.Contains(c, "mame"):
		return []string{"mame", "arcade"}
	default:
		return nil
	}
}

// FindLocalBIOSForCore checks biosDir for any expected BIOS file matching the core's platforms.
// Returns the matched filename and true if a non-empty BIOS file is found locally.
func FindLocalBIOSForCore(biosDir, core string) (string, bool) {
	if strings.TrimSpace(biosDir) == "" {
		return "", false
	}
	dirs := coreToPlatformDirs(core)
	if len(dirs) == 0 {
		return "", false
	}
	entries, err := os.ReadDir(biosDir)
	if err != nil {
		return "", false
	}
	localFiles := map[string]string{}
	for _, de := range entries {
		if de.IsDir() {
			continue
		}
		fi, err := de.Info()
		if err != nil || fi.Size() <= 0 {
			continue
		}
		localFiles[strings.ToLower(de.Name())] = de.Name()
	}
	// Prefer verified PS1/GBA/etc. known filenames in priority order per platform.
	for _, pd := range dirs {
		candidates := ExpectedBIOSFilesForPlatformDir(pd)
		// First pass: return verified official file if present.
		for _, cand := range candidates {
			actual, ok := localFiles[strings.ToLower(cand)]
			if !ok {
				continue
			}
			full := filepath.Join(biosDir, actual)
			md5sum, crcsum, _ := HashFileMD5AndCRC32(full)
			if isOfficialBIOS(cand, crcsum, md5sum) {
				return actual, true
			}
		}
		// Second pass: return any matching known filename (even unverified custom dump).
		for _, cand := range candidates {
			if actual, ok := localFiles[strings.ToLower(cand)]; ok {
				return actual, true
			}
		}
	}
	return "", false
}

// CheckKnownBIOSMD5 verifies if a file matches a known BIOS entry's official hash list (when hashes exist).
// Returns (isKnown, hasExpectedHash, matched).
func CheckKnownBIOSMD5(fileName, crcHex, md5Hex string) (bool, bool, bool) {
	spec, ok := knownBIOSMap[strings.ToLower(strings.TrimSpace(fileName))]
	if !ok {
		return false, false, false
	}
	hasHash := len(spec.OfficialCRCs) > 0 || len(spec.OfficialMD5s) > 0
	if !hasHash {
		return true, false, true
	}
	return true, true, isOfficialBIOS(fileName, crcHex, md5Hex)
}

// ImportBIOSFileFromStream validates, streams to disk atomically (with backup), checks checksum,
// and optionally uploads the saved BIOS file to RomM (/api/firmware).
// HTTP 403 from RomM keeps the local file saved and surfaces a clear ServerWarning.
func (m *Manager) ImportBIOSFileFromStream(
	ctx context.Context,
	rawFileName string,
	r io.Reader,
	platformID int,
	uploadToServer bool,
	allowUnverifiedOverwrite bool,
) (*BIOSImportResult, error) {
	return m.ImportBIOSFileFromStreamWithOpts(ctx, rawFileName, r, platformID, "", uploadToServer, allowUnverifiedOverwrite, false)
}

func (m *Manager) ImportBIOSFileFromStreamWithOpts(
	ctx context.Context,
	rawFileName string,
	r io.Reader,
	platformID int,
	subDir string,
	uploadToServer bool,
	allowUnverifiedOverwrite bool,
	allowCustom bool,
) (*BIOSImportResult, error) {
	cleanName, err := ValidateBIOSFileNameAndExtWithOpts(rawFileName, allowCustom)
	if err != nil {
		return nil, err
	}
	cleanSub, err := SanitizeBIOSSubfolder(subDir)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(m.cfg.BIOSDir) == "" {
		return nil, fmt.Errorf("BIOS directory is not configured")
	}
	targetDir := m.cfg.BIOSDir
	if cleanSub != "" {
		targetDir = filepath.Join(m.cfg.BIOSDir, cleanSub)
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, fmt.Errorf("create BIOS directory: %w", err)
	}

	destPath := filepath.Join(targetDir, cleanName)
	// Confirm final path stays strictly inside BIOSDir.
	absDir, _ := filepath.Abs(m.cfg.BIOSDir)
	absDest, _ := filepath.Abs(destPath)
	if absDir != "" && absDest != "" && !strings.HasPrefix(absDest, absDir+string(filepath.Separator)) {
		return nil, fmt.Errorf("%w: invalid destination path", ErrBIOSInvalidFormat)
	}

	tmpPath := destPath + ".part"
	f, err := os.Create(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("create temp BIOS file: %w", err)
	}
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmpPath)
	}

	md5h := md5.New()
	crc32h := crc32.NewIEEE()
	lr := io.LimitReader(r, MaxBIOSUploadBytes+1)
	written, err := io.Copy(io.MultiWriter(f, md5h, crc32h), lr)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("write BIOS file: %w", err)
	}
	if written == 0 {
		cleanup()
		return nil, ErrBIOSEmpty
	}
	if written > MaxBIOSUploadBytes {
		cleanup()
		return nil, ErrBIOSTooLarge
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return nil, fmt.Errorf("sync temp BIOS file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}

	md5Hex := hex.EncodeToString(md5h.Sum(nil))
	crcHex := strings.ToUpper(fmt.Sprintf("%08x", crc32h.Sum32()))
	isKnown, hasHash, matched := CheckKnownBIOSMD5(cleanName, crcHex, md5Hex)

	res := &BIOSImportResult{
		FileName:    cleanName,
		LocalPath:   destPath,
		Size:        written,
		MD5:         md5Hex,
		CRC32:       crcHex,
		IsKnownBIOS: isKnown,
		Verified:    matched,
	}
	if isKnown && hasHash && !matched {
		res.Warning = fmt.Sprintf("Checksum mismatch for %s (MD5 %s); saved as unverified", cleanName, shortStrLocal(md5Hex, 12))
	}

	// Guard against silently overwriting an already-verified official BIOS with a mismatched dump.
	if !allowUnverifiedOverwrite && isKnown && hasHash && !matched {
		if fi, statErr := os.Stat(destPath); statErr == nil && fi.Size() > 0 {
			prevMD5, _ := MD5File(destPath)
			prevCRC, _ := CRC32File(destPath)
			if isOfficialBIOS(cleanName, prevCRC, prevMD5) {
				_ = os.Remove(tmpPath)
				return res, ErrBIOSOverwriteVerified
			}
		}
	}

	if _, err := os.Stat(destPath); err == nil {
		_, _ = rocknix.BackupFile(destPath, filepath.Join(m.cfg.BIOSDir, ".backup"), m.cfg.BackupKeepCount)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("finalize BIOS file: %w", err)
	}

	// Resolve platformID from knownBIOSMap when caller didn't specify one.
	if plats, pErr := m.store.ListPlatforms(); pErr == nil {
		platByDir := map[string]store.Platform{}
		for _, p := range plats {
			platByDir[strings.ToLower(p.RocknixDir)] = p
			if platformID > 0 && p.ID == platformID {
				res.PlatformID = p.ID
				res.PlatformDir = p.RocknixDir
			}
		}
		if platformID <= 0 {
			if kp, ok := resolvePlatformForBIOS(cleanName, platByDir); ok {
				platformID = kp.ID
				res.PlatformID = kp.ID
				res.PlatformDir = kp.RocknixDir
			}
		}
	}

	_ = m.store.AddHistory(store.SyncHistoryEntry{
		Kind: "bios", Action: "import", RomName: cleanName,
		Detail: fmt.Sprintf("%d bytes verified=%v", written, matched), OK: true,
	})
	log.Printf("BIOS imported locally: file=%s size=%d md5=%s known=%v verified=%v", cleanName, written, md5Hex, isKnown, matched)

	if uploadToServer && m.client != nil && platformID > 0 {
		if _, uErr := m.client.UploadFirmware(ctx, platformID, destPath); uErr != nil {
			var se *romm.StatusError
			if errors.As(uErr, &se) && se.StatusCode == 403 {
				res.ServerWarning = "Saved locally, but server upload was rejected (HTTP 403: missing firmware.write permission)."
			} else if errors.As(uErr, &se) && se.StatusCode == 413 {
				res.ServerWarning = "Saved locally, but server rejected file as too large (HTTP 413)."
			} else {
				res.ServerWarning = fmt.Sprintf("Saved locally, but server upload failed: %v", uErr)
			}
			log.Printf("BIOS import server upload failed file=%s plat=%d: %v", cleanName, platformID, uErr)
		} else {
			res.ServerUploaded = true
			log.Printf("BIOS imported & uploaded to RomM: file=%s plat=%d", cleanName, platformID)
		}
	}
	return res, nil
}

// ImportBIOSFileFromPath wraps ImportBIOSFileFromStream for local file paths.
func (m *Manager) ImportBIOSFileFromPath(ctx context.Context, srcPath string, platformID int, uploadToServer, allowUnverifiedOverwrite bool) (*BIOSImportResult, error) {
	f, err := os.Open(srcPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return m.ImportBIOSFileFromStream(ctx, filepath.Base(srcPath), f, platformID, uploadToServer, allowUnverifiedOverwrite)
}

func shortStrLocal(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// BuildBIOSCompatBundle builds BIOS catalog, Core compat entries, required cores, and overview
// in a single scan/fetch pass so UI screens avoid duplicate hashing and HTTP requests.
func (m *Manager) BuildBIOSCompatBundle(ctx context.Context, coresDir string, androidTarget bool, online bool) (*BIOSCompatBundle, error) {
	biosList, biosErr := m.BuildBIOSCatalog(ctx, online)
	reqs := m.BuildRequiredCoresForPlatforms(coresDir, androidTarget)
	coreList, _ := m.buildCoreCompatCatalogWithBIOS(ctx, online, biosList)
	ov := m.buildBIOSOverviewFromData(reqs, biosList)
	return &BIOSCompatBundle{
		BIOSEntries:   biosList,
		CoreEntries:   coreList,
		RequiredCores: reqs,
		Overview:      ov,
	}, biosErr
}

// BuildBIOSOverview builds unified per-emulator Core + BIOS readiness cards plus unmatched BIOS entries.
func (m *Manager) BuildBIOSOverview(ctx context.Context, coresDir string, androidTarget bool, online bool) (*BIOSOverview, error) {
	reqs := m.BuildRequiredCoresForPlatforms(coresDir, androidTarget)
	biosList, biosErr := m.BuildBIOSCatalog(ctx, online)
	return m.buildBIOSOverviewFromData(reqs, biosList), biosErr
}

func (m *Manager) buildBIOSOverviewFromData(reqs []RequiredCoreEntry, biosList []BIOSEntry) *BIOSOverview {
	plats, _ := m.store.ListPlatforms()
	platByName := map[string]store.Platform{}
	platByDir := map[string]store.Platform{}
	for _, p := range plats {
		platByName[strings.ToLower(p.Name)] = p
		platByDir[strings.ToLower(p.RocknixDir)] = p
	}

	usedBIOS := map[string]bool{}
	emulators := make([]EmulatorReadinessEntry, 0, len(reqs))
	ov := &BIOSOverview{
		BIOSCompatMode: m.cfg.BIOSCompatMode,
		BIOSSyncMode:   m.cfg.BIOSSyncMode,
	}

	for _, r := range reqs {
		card := EmulatorReadinessEntry{
			CoreName:           r.CoreName,
			DisplayName:        r.DisplayName,
			SoFileName:         r.SoFileName,
			Platforms:          r.Platforms,
			LocalVersion:       r.LocalVersion,
			Downloaded:         r.Downloaded,
			InRetroArch:        r.InRetroArch,
			DownloadedPath:     r.DownloadedPath,
			Detected:           r.Detected,
			DetectedPaths:      r.DetectedPaths,
			ActivePath:         r.ActivePath,
			HasOSBundled:       r.HasOSBundled,
			HasBackup:          r.HasBackup,
			BackupOriginalPath: r.BackupOriginalPath,
			BackupCreatedAt:    r.BackupCreatedAt,
			CoreStatus:         r.Status,
			SupportsHLE:        emu.CoreSupportsHLE(r.CoreName),
		}

		// Collect matching platform dirs for this emulator.
		pDirSet := map[string]bool{}
		for _, pLabel := range r.Platforms {
			if p, ok := platByName[strings.ToLower(pLabel)]; ok {
				pDirSet[strings.ToLower(p.RocknixDir)] = true
				if card.PrimaryPlatformID == 0 {
					card.PrimaryPlatformID = p.ID
					card.PrimaryPlatformDir = p.RocknixDir
				}
			} else if p, ok := platByDir[strings.ToLower(pLabel)]; ok {
				pDirSet[strings.ToLower(p.RocknixDir)] = true
				if card.PrimaryPlatformID == 0 {
					card.PrimaryPlatformID = p.ID
					card.PrimaryPlatformDir = p.RocknixDir
				}
			}
		}
		for _, cd := range coreToPlatformDirs(r.CoreName) {
			if _, ok := platByDir[strings.ToLower(cd)]; ok {
				pDirSet[strings.ToLower(cd)] = true
			}
		}

		// Match BIOS entries by core name OR matching platform dir.
		for _, b := range biosList {
			matched := false
			for _, uc := range b.UsedByCores {
				if strings.EqualFold(emu.CanonicalCoreName(uc), r.CoreName) {
					matched = true
					break
				}
			}
			if !matched && b.PlatformDir != "" && pDirSet[strings.ToLower(b.PlatformDir)] {
				matched = true
			}
			if matched {
				card.BIOSEntries = append(card.BIOSEntries, b)
				usedBIOS[strings.ToLower(b.FileName)] = true
			}
		}

		card.BIOSTotalCount = len(card.BIOSEntries)
		card.BIOSRequired = card.BIOSTotalCount > 0
		card.AllowBIOSUpload = true
		var localVerified []BIOSEntry
		var localAny []BIOSEntry
		hasServerOnly := false
		hasDiff := false
		for _, b := range card.BIOSEntries {
			if b.HasLocal {
				localAny = append(localAny, b)
				card.BIOSReadyCount++
				if b.LocalVerified {
					localVerified = append(localVerified, b)
				}
			} else if b.HasServer {
				hasServerOnly = true
			}
			if b.Status == BIOSDiff {
				hasDiff = true
			}
		}

		switch {
		case !card.BIOSRequired:
			card.BIOSStatus = "NOT REQUIRED"
			card.BIOSSummary = "No external BIOS required"
		case len(localVerified) > 0:
			if hasDiff {
				card.BIOSStatus = "BIOS DIFF"
				card.BIOSSummary = localVerified[0].FileName + " · Diff vs server"
			} else {
				card.BIOSStatus = "READY"
				card.BIOSSummary = localVerified[0].FileName + " · Verified"
			}
		case len(localAny) > 0:
			if hasDiff {
				card.BIOSStatus = "BIOS DIFF"
				card.BIOSSummary = localAny[0].FileName + " · Diff vs server"
			} else if localAny[0].IsKnownBIOS {
				card.BIOSStatus = "UNVERIFIED"
				card.BIOSSummary = localAny[0].FileName + " · Unverified dump"
			} else {
				card.BIOSStatus = "LOCAL ONLY"
				card.BIOSSummary = localAny[0].FileName + " · Local"
			}
		case hasServerOnly:
			card.BIOSStatus = "SERVER ONLY"
			card.BIOSSummary = "On server · tap Sync BIOS or Pull"
		case card.SupportsHLE:
			card.BIOSStatus = "HLE FALLBACK"
			card.BIOSSummary = "No local BIOS · HLE Fallback"
		default:
			card.BIOSStatus = "MISSING"
			card.BIOSSummary = "Missing required BIOS"
		}

		coreReady := card.InRetroArch || card.Downloaded
		biosOK := !card.BIOSRequired || card.BIOSStatus == "READY" || card.BIOSStatus == "LOCAL ONLY" || card.BIOSStatus == "UNVERIFIED"
		switch {
		case coreReady && biosOK:
			card.OverallStatus = "READY"
		case !coreReady && card.BIOSRequired && len(localAny) == 0 && !card.SupportsHLE:
			card.OverallStatus = "MISSING"
		case !coreReady && !hasServerOnly:
			card.OverallStatus = "MISSING"
		default:
			card.OverallStatus = "PARTIAL"
		}

		ov.CoresTotal++
		if coreReady {
			ov.CoresReady++
		}
		if card.BIOSRequired {
			ov.BIOSTotal++
			if len(localAny) > 0 {
				ov.BIOSReady++
			}
		}
		if card.OverallStatus != "READY" {
			ov.MissingCount++
		}
		emulators = append(emulators, card)
	}

	sort.Slice(emulators, func(i, j int) bool {
		return strings.ToLower(emulators[i].DisplayName) < strings.ToLower(emulators[j].DisplayName)
	})
	ov.Emulators = emulators

	for _, b := range biosList {
		if !usedBIOS[strings.ToLower(b.FileName)] {
			ov.OtherBIOS = append(ov.OtherBIOS, b)
		}
	}
	return ov
}

// Keep unused import check satisfied if slices is ever needed.
var _ = slices.Contains[[]string, string]
