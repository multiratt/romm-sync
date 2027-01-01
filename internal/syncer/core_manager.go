package syncer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"romm-sync/internal/emu"
	"romm-sync/internal/platform"
	"romm-sync/internal/rocknix"
)

// CoreLocationMatch describes a single detected core installation across OS locations.
type CoreLocationMatch struct {
	Path       string `json:"path"`
	InfoPath   string `json:"info_path,omitempty"`
	Label      string `json:"label"`
	ReadOnlyOS bool   `json:"read_only_os"`
	Writable   bool   `json:"writable"`
	Version    string `json:"version,omitempty"`
	SizeBytes  int64  `json:"size_bytes,omitempty"`
	ModTime    string `json:"mod_time,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
	IsActive   bool   `json:"is_active"`
}

// CoreBackupManifest tracks the backed-up core and its exact original location for rollback.
type CoreBackupManifest struct {
	Core               string `json:"core"`
	CreatedAt          string `json:"created_at"`
	OriginalPath       string `json:"original_path"`
	OriginalInfoPath   string `json:"original_info_path,omitempty"`
	OriginalLabel      string `json:"original_label"`
	OriginalReadOnlyOS bool   `json:"original_read_only_os"`
	OriginalSHA256     string `json:"original_sha256,omitempty"`
	OriginalVersion    string `json:"original_version,omitempty"`
	BackupSoPath       string `json:"backup_so_path,omitempty"`
	BackupInfoPath     string `json:"backup_info_path,omitempty"`
	PrevUserSoBackup   string `json:"prev_user_so_backup,omitempty"`
	PrevUserInfoBackup string `json:"prev_user_info_backup,omitempty"`
	InstalledPath      string `json:"installed_path"`
	InstalledInfoPath  string `json:"installed_info_path,omitempty"`
	InstalledSHA256    string `json:"installed_sha256,omitempty"`
	PreferUserOverride bool   `json:"prefer_user_override"`
}

// CoreInspection summarizes every detected location and backup state for a core.
type CoreInspection struct {
	CoreName         string              `json:"core_name"`
	SoFileName       string              `json:"so_file_name"`
	Detected         bool                `json:"detected"`
	HasOSBundled     bool                `json:"has_os_bundled"`
	HasUserInstalled bool                `json:"has_user_installed"`
	ActivePath       string              `json:"active_path,omitempty"`
	ActiveLabel      string              `json:"active_label,omitempty"`
	TargetInstallDir string              `json:"target_install_dir,omitempty"`
	Matches          []CoreLocationMatch `json:"matches"`
	Backup           *CoreBackupManifest `json:"backup,omitempty"`
}

// CoreBackupDir returns the root directory for per-core backup manifests and snapshots.
func (m *Manager) CoreBackupDir() string {
	return filepath.Join(m.cfg.AppDir(), "core_backups")
}

// RefreshInstalledCores rescans installed cores for the current OS under lock.
func (m *Manager) RefreshInstalledCores() map[string]bool {
	fresh := rocknix.ScanInstalledCores("")
	m.mu.Lock()
	m.installed = fresh
	out := make(map[string]bool, len(fresh))
	for k, v := range fresh {
		out[k] = v
	}
	m.mu.Unlock()
	return out
}

func sha256File(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func isDirWritable(dir string) bool {
	fi, err := os.Stat(dir)
	if err != nil {
		// If directory does not exist yet, check parent writability.
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		return isDirWritable(parent)
	}
	if !fi.IsDir() {
		return false
	}
	tmp, err := os.CreateTemp(dir, ".romm-wtest-*")
	if err != nil {
		return false
	}
	name := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(name)
	return true
}

func coreSoCandidates(canon string, androidTarget bool) []string {
	if androidTarget {
		so := emu.AndroidCoreFileName(canon)
		if so != "" {
			return []string{so}
		}
		return nil
	}
	cands := []string{emu.LinuxCoreFileName(canon)}
	if canon == "pcsx_rearmed" {
		cands = append(cands, "pcsx_rearmed32_libretro.so")
	}
	return cands
}

func (m *Manager) loadCoreBackupManifest(canon string) *CoreBackupManifest {
	if canon == "" {
		return nil
	}
	p := filepath.Join(m.CoreBackupDir(), canon, "manifest.json")
	data, err := os.ReadFile(p)
	if err != nil || len(data) == 0 {
		return nil
	}
	var man CoreBackupManifest
	if err := json.Unmarshal(data, &man); err != nil {
		return nil
	}
	if !man.OriginalReadOnlyOS && man.BackupSoPath != "" {
		if _, err := os.Stat(man.BackupSoPath); err != nil {
			return nil
		}
	}
	return &man
}

func (m *Manager) saveCoreBackupManifest(canon string, man *CoreBackupManifest) error {
	dir := filepath.Join(m.CoreBackupDir(), canon)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return err
	}
	return emu.WriteFileAtomic(filepath.Join(dir, "manifest.json"), data, 0o644)
}

func (m *Manager) removeCoreBackupDir(canon string) {
	_ = os.RemoveAll(filepath.Join(m.CoreBackupDir(), canon))
}

func (m *Manager) detectedPathsSummary(insp CoreInspection) []string {
	out := make([]string, 0, len(insp.Matches))
	for _, mt := range insp.Matches {
		lbl := mt.Path
		if mt.Label != "" {
			lbl = fmt.Sprintf("%s [%s]", mt.Path, mt.Label)
		}
		out = append(out, lbl)
	}
	return out
}

// InspectCore checks every OS-appropriate core location for coreName and returns
// detected paths, active resolution, target install directory, and any backup manifest.
func (m *Manager) InspectCore(coreName string) CoreInspection {
	canon := emu.CanonicalCoreName(coreName)
	isAndroid := m.HostPlatform() == "android"
	soName := emu.LinuxCoreFileName(canon)
	if isAndroid {
		soName = emu.AndroidCoreFileName(canon)
	}
	insp := CoreInspection{
		CoreName:   canon,
		SoFileName: soName,
		Matches:    []CoreLocationMatch{},
	}
	if canon == "" {
		return insp
	}

	if isAndroid {
		raRoot := m.androidRetroArchRoot()
		coresDir := m.androidCoresDir()
		detected := DetectAndroidRetroArchCores(raRoot, coresDir, m.detectedCoresCachePath())
		if dc, ok := detected[strings.ToLower(canon)]; ok && dc.InRetroArch {
			src := dc.Source
			if src == "" {
				src = "detected"
			}
			insp.Detected = true
			insp.HasOSBundled = true
			insp.ActivePath = "RetroArch (" + src + ")"
			insp.ActiveLabel = "RetroArch App"
			insp.Matches = append(insp.Matches, CoreLocationMatch{
				Path:       insp.ActivePath,
				Label:      "RetroArch App",
				ReadOnlyOS: true,
				Writable:   false,
				Version:    dc.Version,
				IsActive:   true,
			})
		}
		androidDirs := []struct {
			dir   string
			label string
		}{
			{dir: coresDir, label: "RomM-Sync Cores"},
		}
		if raRoot != "" {
			androidDirs = append(androidDirs, struct {
				dir   string
				label string
			}{dir: filepath.Join(raRoot, "downloads"), label: "RetroArch Downloads"})
		}
		firstWritableDir := ""
		for _, loc := range androidDirs {
			if loc.dir == "" {
				continue
			}
			cand := filepath.Join(loc.dir, soName)
			fi, err := os.Stat(cand)
			if err != nil || fi.IsDir() || fi.Size() <= 0 {
				continue
			}
			insp.Detected = true
			insp.HasUserInstalled = true
			if firstWritableDir == "" {
				firstWritableDir = loc.dir
			}
			infoPath := ""
			ver := ""
			for _, iname := range []string{canon + "_libretro.info", emu.AndroidCoreInfoFileName(canon)} {
				if iname == "" {
					continue
				}
				ip := filepath.Join(loc.dir, iname)
				if _, sErr := os.Stat(ip); sErr == nil {
					infoPath = ip
					ver = parseCoreInfoDisplayVersion(ip)
					break
				}
			}
			isActive := insp.ActivePath == ""
			if isActive {
				insp.ActivePath = cand
				insp.ActiveLabel = loc.label
			}
			insp.Matches = append(insp.Matches, CoreLocationMatch{
				Path:       cand,
				InfoPath:   infoPath,
				Label:      loc.label,
				ReadOnlyOS: false,
				Writable:   true,
				Version:    ver,
				SizeBytes:  fi.Size(),
				ModTime:    fi.ModTime().UTC().Format(time.RFC3339),
				IsActive:   isActive,
			})
		}
		if firstWritableDir != "" {
			insp.TargetInstallDir = firstWritableDir
		} else {
			insp.TargetInstallDir = coresDir
		}
		insp.Backup = m.loadCoreBackupManifest(canon)
		return insp
	}

	// Linux handheld CFW path: scan every CoreLocationSpec for this OS.
	prof := platform.DetectForApp(m.cfg.AppDir())
	locs := prof.CoreLocations
	if len(locs) == 0 {
		for _, d := range prof.CoresDirs {
			locs = append(locs, platform.CoreLocationSpec{Dir: d, Label: "Cores"})
		}
	}
	activeResolved := filepath.Clean(rocknix.ResolveCoreSoPath(canon))
	cands := coreSoCandidates(canon, false)
	seenPaths := map[string]bool{}
	firstWritableMatchDir := ""

	for _, loc := range locs {
		if loc.Dir == "" {
			continue
		}
		for _, fn := range cands {
			full := filepath.Clean(filepath.Join(loc.Dir, fn))
			if seenPaths[full] {
				continue
			}
			fi, err := os.Stat(full)
			if err != nil || fi.IsDir() || fi.Size() <= 0 {
				continue
			}
			seenPaths[full] = true
			insp.Detected = true
			writable := !loc.ReadOnlyOS && isDirWritable(loc.Dir)
			if loc.ReadOnlyOS {
				insp.HasOSBundled = true
			} else {
				insp.HasUserInstalled = true
				if writable && firstWritableMatchDir == "" {
					firstWritableMatchDir = loc.Dir
				}
			}
			infoDir := loc.InfoDir
			if infoDir == "" {
				infoDir = loc.Dir
			}
			infoName := strings.TrimSuffix(fn, ".so") + ".info"
			infoPath := ""
			ver := ""
			ip := filepath.Join(infoDir, infoName)
			if _, sErr := os.Stat(ip); sErr == nil {
				infoPath = ip
				ver = parseCoreInfoDisplayVersion(ip)
			}
			isActive := full == activeResolved
			if isActive {
				insp.ActivePath = full
				insp.ActiveLabel = loc.Label
			}
			insp.Matches = append(insp.Matches, CoreLocationMatch{
				Path:       full,
				InfoPath:   infoPath,
				Label:      loc.Label,
				ReadOnlyOS: loc.ReadOnlyOS,
				Writable:   writable,
				Version:    ver,
				SizeBytes:  fi.Size(),
				ModTime:    fi.ModTime().UTC().Format(time.RFC3339),
				IsActive:   isActive,
			})
		}
	}
	if insp.ActivePath == "" && len(insp.Matches) > 0 {
		insp.Matches[0].IsActive = true
		insp.ActivePath = insp.Matches[0].Path
		insp.ActiveLabel = insp.Matches[0].Label
	}
	if firstWritableMatchDir != "" && !insp.HasOSBundled {
		insp.TargetInstallDir = firstWritableMatchDir
	} else {
		insp.TargetInstallDir = prof.WritableCoresDir()
	}
	insp.Backup = m.loadCoreBackupManifest(canon)
	return insp
}

// InstallCoreWithBackup downloads a core into staging first (validating ELF arch),
// backs up any existing detected core preserving its original location metadata,
// and installs the new core atomically.
func (m *Manager) InstallCoreWithBackup(ctx context.Context, coreName, baseURL string) (*CoreInspection, error) {
	canon := emu.CanonicalCoreName(coreName)
	if canon == "" {
		return nil, fmt.Errorf("empty core name")
	}
	isAndroid := m.HostPlatform() == "android"
	prof := platform.DetectForApp(m.cfg.AppDir())
	insp := m.InspectCore(canon)

	target := prof.BuildbotTarget()
	perm := os.FileMode(0o755)
	if isAndroid {
		target = "android_arm64"
		perm = 0o644
	}
	destDir := insp.TargetInstallDir
	if destDir == "" {
		if isAndroid {
			destDir = m.androidCoresDir()
		} else {
			destDir = prof.WritableCoresDir()
		}
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, fmt.Errorf("create core dir %s: %w", destDir, err)
	}

	backupDir := filepath.Join(m.CoreBackupDir(), canon)
	stagingDir := filepath.Join(backupDir, ".staging")
	_ = os.RemoveAll(stagingDir)
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return nil, fmt.Errorf("create staging dir: %w", err)
	}
	defer os.RemoveAll(stagingDir)

	// 1. Download & validate ELF arch in staging before touching any existing core.
	stagedSoPath, err := emu.DownloadLibretroCore(ctx, baseURL, target, canon, stagingDir)
	if err != nil {
		return nil, err
	}
	soName := filepath.Base(stagedSoPath)
	destSoPath := filepath.Join(destDir, soName)
	installedSHA := sha256File(stagedSoPath)

	// Collect any staged .info file downloaded alongside the .so.
	var stagedInfoPath, destInfoPath string
	infoFileName := canon + "_libretro.info"
	if isAndroid {
		if ai := emu.AndroidCoreInfoFileName(canon); ai != "" {
			if _, sErr := os.Stat(filepath.Join(stagingDir, ai)); sErr == nil {
				infoFileName = ai
			}
		}
	}
	if _, sErr := os.Stat(filepath.Join(stagingDir, infoFileName)); sErr == nil {
		stagedInfoPath = filepath.Join(stagingDir, infoFileName)
		destInfoPath = filepath.Join(destDir, infoFileName)
	}

	// 2. If any existing core was detected, create a location-preserving backup before installing.
	var man *CoreBackupManifest
	if insp.Detected {
		if err := os.MkdirAll(backupDir, 0o755); err != nil {
			return nil, fmt.Errorf("create backup dir: %w", err)
		}
		// Pick primary match: prefer existing writable match at destSoPath if there is no OS-bundled match,
		// otherwise record the OS-bundled match so Rollback restores OS priority.
		var osMatch, destMatch *CoreLocationMatch
		for i := range insp.Matches {
			mt := &insp.Matches[i]
			if mt.ReadOnlyOS && osMatch == nil {
				osMatch = mt
			}
			if !mt.ReadOnlyOS && filepath.Clean(mt.Path) == filepath.Clean(destSoPath) && destMatch == nil {
				destMatch = mt
			}
		}

		man = &CoreBackupManifest{
			Core:              canon,
			CreatedAt:         time.Now().UTC().Format(time.RFC3339),
			InstalledPath:     destSoPath,
			InstalledInfoPath: destInfoPath,
			InstalledSHA256:   installedSHA,
		}

		if osMatch != nil {
			man.OriginalPath = osMatch.Path
			man.OriginalInfoPath = osMatch.InfoPath
			man.OriginalLabel = osMatch.Label
			man.OriginalReadOnlyOS = true
			man.OriginalVersion = osMatch.Version
			if !isAndroid {
				man.PreferUserOverride = true
				man.OriginalSHA256 = sha256File(osMatch.Path)
				// Best-effort snapshot copy if OS file is readable.
				snapPath := filepath.Join(backupDir, "original.so.bak")
				if err := emu.CopyFileAtomicPreserveTime(osMatch.Path, snapPath); err == nil {
					man.BackupSoPath = snapPath
				}
				if osMatch.InfoPath != "" {
					snapInfo := filepath.Join(backupDir, "original.info.bak")
					if err := emu.CopyFileAtomicPreserveTime(osMatch.InfoPath, snapInfo); err == nil {
						man.BackupInfoPath = snapInfo
					}
				}
			}
			// If a user file ALSO already existed at destSoPath, back it up so Rollback restores it too.
			if destMatch != nil {
				prevUser := filepath.Join(backupDir, "prev_user.so.bak")
				if err := emu.CopyFileAtomicPreserveTime(destMatch.Path, prevUser); err != nil {
					return nil, fmt.Errorf("backup existing user core %s: %w", destMatch.Path, err)
				}
				man.PrevUserSoBackup = prevUser
				if destMatch.InfoPath != "" {
					prevInfo := filepath.Join(backupDir, "prev_user.info.bak")
					if err := emu.CopyFileAtomicPreserveTime(destMatch.InfoPath, prevInfo); err == nil {
						man.PrevUserInfoBackup = prevInfo
					}
				}
			}
		} else {
			// Writable original location (in-place backup & replace at exact original path).
			var origMatch *CoreLocationMatch
			if destMatch != nil {
				origMatch = destMatch
			} else if len(insp.Matches) > 0 {
				origMatch = &insp.Matches[0]
			}
			if origMatch != nil {
				man.OriginalPath = origMatch.Path
				man.OriginalInfoPath = origMatch.InfoPath
				man.OriginalLabel = origMatch.Label
				man.OriginalReadOnlyOS = false
				man.OriginalVersion = origMatch.Version
				man.OriginalSHA256 = sha256File(origMatch.Path)
				bakSo := filepath.Join(backupDir, "original.so.bak")
				if err := emu.CopyFileAtomicPreserveTime(origMatch.Path, bakSo); err != nil {
					return nil, fmt.Errorf("backup original core %s: %w", origMatch.Path, err)
				}
				man.BackupSoPath = bakSo
				if origMatch.InfoPath != "" {
					bakInfo := filepath.Join(backupDir, "original.info.bak")
					if err := emu.CopyFileAtomicPreserveTime(origMatch.InfoPath, bakInfo); err == nil {
						man.BackupInfoPath = bakInfo
					}
				}
				// Ensure we write back to the exact original writable directory.
				destSoPath = origMatch.Path
				man.InstalledPath = destSoPath
				if stagedInfoPath != "" && origMatch.InfoPath != "" {
					destInfoPath = origMatch.InfoPath
					man.InstalledInfoPath = destInfoPath
				}
			}
		}
	}

	// 3. Atomically install staged .so (and .info) into destination path.
	if err := emu.CopyFileAtomic(stagedSoPath, destSoPath); err != nil {
		return nil, fmt.Errorf("install core to %s: %w", destSoPath, err)
	}
	_ = os.Chmod(destSoPath, perm)
	if stagedInfoPath != "" && destInfoPath != "" {
		_ = emu.CopyFileAtomic(stagedInfoPath, destInfoPath)
		_ = os.Chmod(destInfoPath, 0o644)
	}

	if man != nil {
		if err := m.saveCoreBackupManifest(canon, man); err != nil {
			log.Printf("save core backup manifest failed for %s: %v", canon, err)
		} else {
			log.Printf("Core reinstalled with backup: core=%s orig=%q (ro=%v) dest=%q preferOverride=%v", canon, man.OriginalPath, man.OriginalReadOnlyOS, man.InstalledPath, man.PreferUserOverride)
		}
	} else {
		log.Printf("Core installed fresh: core=%s dest=%q", canon, destSoPath)
	}

	if !isAndroid {
		m.RefreshInstalledCores()
	}
	updated := m.InspectCore(canon)
	return &updated, nil
}

// RollbackCore restores a backed-up core back to its exact original location
// (or removes a user-installed override core to restore an OS-bundled core).
func (m *Manager) RollbackCore(coreName string) (*CoreInspection, error) {
	canon := emu.CanonicalCoreName(coreName)
	if canon == "" {
		return nil, fmt.Errorf("empty core name")
	}
	man := m.loadCoreBackupManifest(canon)
	if man == nil {
		return nil, fmt.Errorf("no backup available for core %s", canon)
	}
	isAndroid := m.HostPlatform() == "android"
	perm := os.FileMode(0o755)
	if isAndroid {
		perm = 0o644
	}

	if man.OriginalReadOnlyOS {
		// Restore prior user file if one existed before Reinstall, otherwise delete the override so OS core wins again.
		if man.PrevUserSoBackup != "" {
			if _, err := os.Stat(man.PrevUserSoBackup); err == nil {
				if err := emu.CopyFileAtomicPreserveTime(man.PrevUserSoBackup, man.InstalledPath); err != nil {
					return nil, fmt.Errorf("restore previous user core %s: %w", man.InstalledPath, err)
				}
				_ = os.Chmod(man.InstalledPath, perm)
			} else if man.InstalledPath != "" {
				_ = os.Remove(man.InstalledPath)
			}
			if man.PrevUserInfoBackup != "" && man.InstalledInfoPath != "" {
				_ = emu.CopyFileAtomicPreserveTime(man.PrevUserInfoBackup, man.InstalledInfoPath)
			}
		} else {
			if man.InstalledPath != "" {
				_ = os.Remove(man.InstalledPath)
			}
			if man.InstalledInfoPath != "" {
				_ = os.Remove(man.InstalledInfoPath)
			}
		}
		m.removeCoreBackupDir(canon)
		log.Printf("Core rolled back to OS-bundled: core=%s orig=%q", canon, man.OriginalPath)
	} else {
		if man.BackupSoPath == "" {
			return nil, fmt.Errorf("backup file missing for core %s", canon)
		}
		if err := os.MkdirAll(filepath.Dir(man.OriginalPath), 0o755); err != nil {
			return nil, fmt.Errorf("create original core dir: %w", err)
		}
		if err := emu.CopyFileAtomicPreserveTime(man.BackupSoPath, man.OriginalPath); err != nil {
			return nil, fmt.Errorf("restore core to %s: %w", man.OriginalPath, err)
		}
		_ = os.Chmod(man.OriginalPath, perm)
		if man.BackupInfoPath != "" && man.OriginalInfoPath != "" {
			if _, err := os.Stat(man.BackupInfoPath); err == nil {
				_ = emu.CopyFileAtomicPreserveTime(man.BackupInfoPath, man.OriginalInfoPath)
				_ = os.Chmod(man.OriginalInfoPath, 0o644)
			}
		}
		if man.InstalledPath != "" && filepath.Clean(man.InstalledPath) != filepath.Clean(man.OriginalPath) {
			_ = os.Remove(man.InstalledPath)
			if man.InstalledInfoPath != "" && filepath.Clean(man.InstalledInfoPath) != filepath.Clean(man.OriginalInfoPath) {
				_ = os.Remove(man.InstalledInfoPath)
			}
		}
		m.removeCoreBackupDir(canon)
		log.Printf("Core rolled back to original location: core=%s orig=%q", canon, man.OriginalPath)
	}

	if !isAndroid {
		m.RefreshInstalledCores()
	}
	updated := m.InspectCore(canon)
	return &updated, nil
}

// UpdateAllCoresWithOpts installs missing required cores, and when reinstallExisting is true
// also backs up and reinstalls already-detected cores.
func (m *Manager) UpdateAllCoresWithOpts(ctx context.Context, reinstallExisting bool, onProgress func(string)) (updated, skipped int, errs []string) {
	isAndroid := m.HostPlatform() == "android"
	coresDir := ""
	if isAndroid {
		coresDir = m.androidCoresDir()
	} else {
		coresDir = platform.DetectForApp(m.cfg.AppDir()).WritableCoresDir()
	}
	reqs := m.BuildRequiredCoresForPlatforms(coresDir, isAndroid)
	for i, r := range reqs {
		insp := m.InspectCore(r.CoreName)
		if insp.Detected && !reinstallExisting {
			skipped++
			continue
		}
		verb := "Installing"
		if insp.Detected {
			verb = "Reinstalling"
		}
		if onProgress != nil {
			onProgress(fmt.Sprintf("%s %s (%d/%d)...", verb, r.CoreName, i+1, len(reqs)))
		}
		if _, err := m.InstallCoreWithBackup(ctx, r.CoreName, ""); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", r.CoreName, err))
		} else {
			updated++
		}
	}
	return updated, skipped, errs
}
