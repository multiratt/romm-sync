package syncer

import (
	"archive/zip"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"romm-sync/internal/emu"
)

const (
	maxZipImportFiles = 2000
	maxZipImportBytes = 256 * 1024 * 1024 // 256 MB uncompressed safety limit
	maxZipExportFiles = 5000
	maxZipExportBytes = 512 * 1024 * 1024 // 512 MB export safety limit
)

// RetroArchConfigFile describes an editable (or viewable) RetroArch configuration file on Android.
type RetroArchConfigFile struct {
	Path      string `json:"path"`
	Label     string `json:"label"`
	Category  string `json:"category"` // user_override, core_opt, cfg_override, shared_cfg, session_cfg
	Size      int64  `json:"size"`
	Exists    bool   `json:"exists"`
	HasBackup bool   `json:"has_backup"`
	ReadOnly  bool   `json:"read_only"`
}

// ZipImportEntry describes one file inside an importable .zip archive and its resolved destination.
type ZipImportEntry struct {
	ZipName       string `json:"zip_name"`
	DestPath      string `json:"dest_path"`
	Size          int64  `json:"size"`
	WillOverwrite bool   `json:"will_overwrite"`
}

// ZipImportPreview summarizes what ApplyRetroArchZipImport will extract before any file is written.
type ZipImportPreview struct {
	Mode           string           `json:"mode"`
	TotalFiles     int              `json:"total_files"`
	TotalBytes     int64            `json:"total_bytes"`
	OverwriteCount int              `json:"overwrite_count"`
	Entries        []ZipImportEntry `json:"entries"`
	Warnings       []string         `json:"warnings,omitempty"`
}

// ZipImportResult summarizes a completed .zip import.
type ZipImportResult struct {
	Mode          string `json:"mode"`
	ImportedFiles int    `json:"imported_files"`
	BackedUpFiles int    `json:"backed_up_files"`
	MirroredBIOS  int    `json:"mirrored_bios"`
	HasCoreSo     bool   `json:"has_core_so"`
	Summary       string `json:"summary"`
}

// ZipExportResult summarizes a completed RetroArch config .zip export.
type ZipExportResult struct {
	Mode          string `json:"mode"`
	OutPath       string `json:"out_path"`
	ExportedFiles int    `json:"exported_files"`
	TotalBytes    int64  `json:"total_bytes"`
	Summary       string `json:"summary"`
}

// SessionConfigPath returns the path to RomM-Sync's Android RetroArch session config file.
func SessionConfigPath(storageRoot string) string {
	if strings.TrimSpace(storageRoot) == "" {
		return ""
	}
	return filepath.Join(filepath.Clean(storageRoot), "retroarch", "retroarch-session.cfg")
}

// SessionConfigMarkerPath returns the sidecar marker created when a user edits retroarch-session.cfg.
func SessionConfigMarkerPath(sessionCfgPath string) string {
	return sessionCfgPath + ".user"
}

// IsSessionConfigUserEdited reports whether retroarch-session.cfg was manually edited/imported by the user.
func IsSessionConfigUserEdited(sessionCfgPath string) bool {
	if strings.TrimSpace(sessionCfgPath) == "" {
		return false
	}
	_, err := os.Stat(SessionConfigMarkerPath(sessionCfgPath))
	return err == nil
}

// isSessionConfigFile checks whether targetPath refers to <storageRoot>/retroarch/retroarch-session.cfg.
func isSessionConfigFile(storageRoot, targetPath string) bool {
	if strings.TrimSpace(storageRoot) == "" {
		return false
	}
	want := filepath.Clean(SessionConfigPath(storageRoot))
	return filepath.Clean(strings.TrimSpace(targetPath)) == want
}

// mergeSessionConfigDynamicKeys updates only per-launch dynamic keys in a user-edited
// retroarch-session.cfg while keeping every other user line and comment intact.
func mergeSessionConfigDynamicKeys(existing string, dynamic map[string]string, baseCfg string) string {
	order := []string{
		"savefile_directory",
		"savestate_directory",
		"system_directory",
		"savestate_auto_load",
		"log_dir",
	}
	updated := make(map[string]bool, len(dynamic))
	includeUpdated := false
	rawLines := strings.Split(strings.ReplaceAll(existing, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(rawLines)+len(order)+2)

	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#include ") {
			if !includeUpdated {
				out = append(out, fmt.Sprintf(`#include "%s"`, baseCfg))
				includeUpdated = true
			}
			continue
		}
		replaced := false
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			if eq := strings.IndexByte(trimmed, '='); eq > 0 {
				key := strings.TrimSpace(trimmed[:eq])
				if val, ok := dynamic[key]; ok {
					if !updated[key] {
						out = append(out, fmt.Sprintf(`%s = "%s"`, key, val))
						updated[key] = true
					}
					replaced = true
				}
			}
		}
		if !replaced {
			out = append(out, line)
		}
	}

	// Trim trailing blank lines before inserting any missing dynamic keys / #include.
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}

	missing := make([]string, 0, len(order))
	for _, k := range order {
		if val, ok := dynamic[k]; ok && !updated[k] {
			missing = append(missing, fmt.Sprintf(`%s = "%s"`, k, val))
		}
	}
	if len(missing) > 0 {
		insertIdx := len(out)
		for i, line := range out {
			if strings.HasPrefix(strings.TrimSpace(line), "#include ") {
				insertIdx = i
				break
			}
		}
		merged := make([]string, 0, len(out)+len(missing))
		merged = append(merged, out[:insertIdx]...)
		merged = append(merged, missing...)
		merged = append(merged, out[insertIdx:]...)
		out = merged
	}
	if !includeUpdated {
		out = append(out, "", fmt.Sprintf(`#include "%s"`, baseCfg))
	}
	out = append(out, "")
	return strings.Join(out, "\n")
}

// UserOverridesConfigPath returns the path to RomM-Sync's user-editable RetroArch override file.
func UserOverridesConfigPath(storageRoot string) string {
	if strings.TrimSpace(storageRoot) == "" {
		return ""
	}
	return filepath.Join(storageRoot, "retroarch", "user-overrides.cfg")
}

// ReadUserOverridesLines returns active key=value lines from user-overrides.cfg (ignoring comments and #include).
func ReadUserOverridesLines(storageRoot string) []string {
	p := UserOverridesConfigPath(storageRoot)
	if p == "" {
		return nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var out []string
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line, "=") {
			out = append(out, line)
		}
	}
	return out
}

func normalizeRARoot(raRoot string) string {
	r := strings.TrimSpace(raRoot)
	if r == "" {
		return "/storage/emulated/0/RetroArch"
	}
	return filepath.Clean(r)
}

func isWithinDir(target, root string) bool {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(target) == "" {
		return false
	}
	absTarget, err1 := filepath.Abs(filepath.Clean(target))
	absRoot, err2 := filepath.Abs(filepath.Clean(root))
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return false
	}
	if rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return false
	}
	return true
}

func validateManagedRetroArchPath(storageRoot, raRoot, targetPath string, allowWrite bool) (string, error) {
	clean := filepath.Clean(strings.TrimSpace(targetPath))
	if clean == "" || clean == "." {
		return "", fmt.Errorf("empty config path")
	}
	raRoot = normalizeRARoot(raRoot)
	raSessionDir := ""
	if strings.TrimSpace(storageRoot) != "" {
		raSessionDir = filepath.Join(filepath.Clean(storageRoot), "retroarch")
	}
	inSessionDir := raSessionDir != "" && isWithinDir(clean, raSessionDir)
	inRARoot := isWithinDir(clean, raRoot)
	if !inSessionDir && !inRARoot {
		return "", fmt.Errorf("path %q is outside RetroArch config directories", targetPath)
	}
	_ = allowWrite
	return clean, nil
}

// ListRetroArchConfigFiles discovers editable and viewable RetroArch config files on Android.
func ListRetroArchConfigFiles(storageRoot, raRoot string) []RetroArchConfigFile {
	raRoot = normalizeRARoot(raRoot)
	out := make([]RetroArchConfigFile, 0, 16)

	addFile := func(p, label, cat string, readOnly, includeIfMissing bool) {
		fi, err := os.Stat(p)
		exists := err == nil && !fi.IsDir()
		if !exists && !includeIfMissing {
			return
		}
		var sz int64
		if exists {
			sz = fi.Size()
		}
		_, bakErr := os.Stat(p + ".bak")
		out = append(out, RetroArchConfigFile{
			Path:      p,
			Label:     label,
			Category:  cat,
			Size:      sz,
			Exists:    exists,
			HasBackup: bakErr == nil,
			ReadOnly:  readOnly,
		})
	}

	if strings.TrimSpace(storageRoot) != "" {
		addFile(UserOverridesConfigPath(storageRoot), "user-overrides.cfg (RomM-Sync)", "user_override", false, true)
	}

	// Global core options and shared retroarch.cfg
	configDir := filepath.Join(raRoot, "config")
	addFile(filepath.Join(configDir, "retroarch-core-options.cfg"), "retroarch-core-options.cfg", "core_opt", false, false)

	// Per-core .opt and .cfg files
	type entryItem struct {
		path  string
		label string
		cat   string
	}
	var opts []entryItem
	var cfgs []entryItem
	if entries, err := os.ReadDir(configDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			coreDir := filepath.Join(configDir, e.Name())
			subEntries, sErr := os.ReadDir(coreDir)
			if sErr != nil {
				continue
			}
			for _, se := range subEntries {
				if se.IsDir() {
					continue
				}
				name := se.Name()
				low := strings.ToLower(name)
				if strings.HasSuffix(low, ".bak") || strings.HasSuffix(low, ".tmp") {
					continue
				}
				full := filepath.Join(coreDir, name)
				lbl := e.Name() + "/" + name
				if strings.HasSuffix(low, ".opt") {
					opts = append(opts, entryItem{path: full, label: lbl, cat: "core_opt"})
				} else if strings.HasSuffix(low, ".cfg") {
					cfgs = append(cfgs, entryItem{path: full, label: lbl, cat: "cfg_override"})
				}
			}
		}
	}
	sort.Slice(opts, func(i, j int) bool { return strings.ToLower(opts[i].label) < strings.ToLower(opts[j].label) })
	sort.Slice(cfgs, func(i, j int) bool { return strings.ToLower(cfgs[i].label) < strings.ToLower(cfgs[j].label) })
	for _, it := range opts {
		addFile(it.path, it.label, it.cat, false, false)
	}
	for _, it := range cfgs {
		addFile(it.path, it.label, it.cat, false, false)
	}

	addFile(filepath.Join(raRoot, "retroarch.cfg"), "RetroArch/retroarch.cfg", "shared_cfg", false, false)
	if strings.TrimSpace(storageRoot) != "" {
		addFile(SessionConfigPath(storageRoot), "retroarch-session.cfg", "session_cfg", false, true)
	}
	return out
}

// ReadRetroArchConfigFile reads a managed RetroArch config file, returning a helpful starter comment
// when user-overrides.cfg does not exist yet.
func ReadRetroArchConfigFile(storageRoot, raRoot, targetPath string) (string, error) {
	clean, err := validateManagedRetroArchPath(storageRoot, raRoot, targetPath, false)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(clean)
	if err != nil {
		if os.IsNotExist(err) && strings.EqualFold(clean, UserOverridesConfigPath(storageRoot)) {
			return strings.Join([]string{
				"# RomM-Sync User RetroArch Overrides",
				"# Lines here are appended into retroarch-session.cfg before #include (when Custom Session Config is ON).",
				"# Example:",
				"# video_driver = \"vulkan\"",
				"# video_threaded = \"false\"",
				"",
			}, "\n"), nil
		}
		if os.IsNotExist(err) && isSessionConfigFile(storageRoot, clean) {
			return strings.Join([]string{
				"# RomM-Sync session config (editable)",
				"# Edits are preserved across launches; only per-platform paths & savestate_auto_load update automatically.",
				`config_save_on_exit = "false"`,
				`savefiles_in_content_dir = "true"`,
				`savestates_in_content_dir = "false"`,
				`savestate_thumbnail_enable = "true"`,
				`savestate_file_compression = "false"`,
				`savestate_auto_save = "false"`,
				`autosave_interval = "5"`,
				`quit_on_close_content = "1"`,
				`network_cmd_enable = "true"`,
				`network_cmd_port = "55355"`,
				`log_to_file = "true"`,
				`log_to_file_timestamp = "false"`,
				`log_verbosity = "true"`,
				`frontend_log_level = "0"`,
				`libretro_log_level = "0"`,
				"",
			}, "\n"), nil
		}
		return "", err
	}
	return string(data), nil
}

// SaveRetroArchConfigFile writes content atomically to a managed RetroArch config file,
// creating a .bak copy of the previous file first.
func SaveRetroArchConfigFile(storageRoot, raRoot, targetPath, content string) error {
	clean, err := validateManagedRetroArchPath(storageRoot, raRoot, targetPath, true)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(clean), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(clean), err)
	}
	if _, statErr := os.Stat(clean); statErr == nil {
		_ = emu.CopyFileAtomicPreserveTime(clean, clean+".bak")
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	if err := emu.WriteFileAtomic(clean, []byte(content), 0o644); err != nil {
		return err
	}
	if isSessionConfigFile(storageRoot, clean) {
		_ = emu.WriteFileAtomic(SessionConfigMarkerPath(clean), []byte("user\n"), 0o644)
	}
	log.Printf("SaveRetroArchConfigFile: saved %s (%d bytes)", clean, len(content))
	return nil
}

// RestoreRetroArchConfigBackup restores targetPath from targetPath+".bak" and returns the restored content.
func RestoreRetroArchConfigBackup(storageRoot, raRoot, targetPath string) (string, error) {
	clean, err := validateManagedRetroArchPath(storageRoot, raRoot, targetPath, true)
	if err != nil {
		return "", err
	}
	bak := clean + ".bak"
	data, err := os.ReadFile(bak)
	if err != nil {
		return "", fmt.Errorf("no backup found for %s", filepath.Base(clean))
	}
	if err := emu.WriteFileAtomic(clean, data, 0o644); err != nil {
		return "", err
	}
	log.Printf("RestoreRetroArchConfigBackup: restored %s from backup", clean)
	return string(data), nil
}

// DeleteRetroArchConfigFile deletes a user-created override/opt file (refusing to delete shared retroarch.cfg or session cfg).
func DeleteRetroArchConfigFile(storageRoot, raRoot, targetPath string) error {
	clean, err := validateManagedRetroArchPath(storageRoot, raRoot, targetPath, true)
	if err != nil {
		return err
	}
	lowBase := strings.ToLower(filepath.Base(clean))
	if lowBase == "retroarch.cfg" || lowBase == "retroarch-session.cfg" {
		return fmt.Errorf("cannot delete %s", filepath.Base(clean))
	}
	if err := os.Remove(clean); err != nil && !os.IsNotExist(err) {
		return err
	}
	_ = os.Remove(clean + ".bak")
	log.Printf("DeleteRetroArchConfigFile: deleted %s", clean)
	return nil
}

// CreateRetroArchConfigFile creates a new core .opt or .cfg file under <raRoot>/config/<coreDisplayName>/
// if it does not already exist, and returns its path.
func CreateRetroArchConfigFile(storageRoot, raRoot, coreDisplayName, fileKind string) (string, error) {
	raRoot = normalizeRARoot(raRoot)
	core := strings.TrimSpace(coreDisplayName)
	core = strings.ReplaceAll(core, "/", "")
	core = strings.ReplaceAll(core, "\\", "")
	core = strings.ReplaceAll(core, "..", "")
	if core == "" {
		return "", fmt.Errorf("core name is required")
	}
	ext := ".opt"
	starter := fmt.Sprintf("# Core options for %s\n", core)
	if strings.EqualFold(strings.TrimSpace(fileKind), "cfg") {
		ext = ".cfg"
		starter = fmt.Sprintf("# Per-core overrides for %s\n", core)
	}
	target := filepath.Join(raRoot, "config", core, core+ext)
	clean, err := validateManagedRetroArchPath(storageRoot, raRoot, target, true)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(clean); err == nil {
		return clean, nil
	}
	if err := os.MkdirAll(filepath.Dir(clean), 0o755); err != nil {
		return "", err
	}
	if err := emu.WriteFileAtomic(clean, []byte(starter), 0o644); err != nil {
		return "", err
	}
	log.Printf("CreateRetroArchConfigFile: created %s", clean)
	return clean, nil
}

var knownRATopDirs = map[string]bool{
	"config":   true,
	"shaders":  true,
	"overlays": true,
	"cheats":   true,
	"remaps":   true,
	"system":   true,
	"saves":    true,
	"states":   true,
	"cores":    true,
	"bios":     true,
}

func cleanZipEntryRelPath(name string) (string, bool) {
	norm := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	norm = strings.TrimPrefix(norm, "./")
	norm = strings.TrimPrefix(norm, "/")
	if norm == "" || strings.HasSuffix(norm, "/") {
		return "", false
	}
	parts := strings.Split(norm, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", false
		}
		if strings.EqualFold(p, "__MACOSX") {
			return "", false
		}
	}
	base := parts[len(parts)-1]
	if base == ".DS_Store" || strings.EqualFold(base, "Thumbs.db") || strings.HasPrefix(base, "._") {
		return "", false
	}
	return path.Clean(norm), true
}

func detectCommonWrapperDir(rels []string) string {
	if len(rels) == 0 {
		return ""
	}
	firstSeg := ""
	for _, r := range rels {
		idx := strings.IndexByte(r, '/')
		if idx <= 0 {
			return ""
		}
		seg := r[:idx]
		if knownRATopDirs[strings.ToLower(seg)] {
			return ""
		}
		if firstSeg == "" {
			firstSeg = seg
		} else if firstSeg != seg {
			return ""
		}
	}
	return firstSeg
}

func resolveZipEntryDest(rel, storageRoot, raRoot, mode string) (destPath string, isBIOS bool, isCoreSo bool, err error) {
	raRoot = normalizeRARoot(raRoot)
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "auto"
	}
	base := path.Base(rel)
	lowBase := strings.ToLower(base)
	lowRel := strings.ToLower(rel)
	ext := strings.ToLower(path.Ext(base))
	relOS := filepath.FromSlash(rel)

	var root string
	switch mode {
	case "ra_root":
		root = raRoot
		destPath = filepath.Join(raRoot, relOS)
		if strings.HasPrefix(lowRel, "system/") {
			isBIOS = true
		}
	case "ra_config":
		root = filepath.Join(raRoot, "config")
		trimmed := rel
		if strings.HasPrefix(lowRel, "config/") {
			trimmed = rel[len("config/"):]
		}
		destPath = filepath.Join(root, filepath.FromSlash(trimmed))
	case "bios":
		root = filepath.Join(storageRoot, "bios")
		destPath = filepath.Join(root, base)
		isBIOS = true
	case "cores":
		root = filepath.Join(storageRoot, "cores")
		destPath = filepath.Join(root, base)
		if ext == ".so" {
			isCoreSo = true
		}
	default: // "auto"
		if lowBase == "user-overrides.cfg" || lowBase == "retroarch-session.cfg" {
			root = filepath.Join(storageRoot, "retroarch")
			destPath = filepath.Join(root, lowBase)
		} else if ext == ".so" || strings.HasSuffix(lowBase, "_libretro.info") {
			root = filepath.Join(storageRoot, "cores")
			destPath = filepath.Join(root, base)
			if ext == ".so" {
				isCoreSo = true
			}
		} else if lowBase == "retroarch-core-options.cfg" {
			root = filepath.Join(raRoot, "config")
			destPath = filepath.Join(root, base)
		} else if lowBase == "retroarch.cfg" {
			root = raRoot
			destPath = filepath.Join(raRoot, base)
		} else if idx := strings.IndexByte(lowRel, '/'); idx > 0 && knownRATopDirs[lowRel[:idx]] {
			top := lowRel[:idx]
			if top == "cores" {
				root = filepath.Join(storageRoot, "cores")
				destPath = filepath.Join(root, base)
				if ext == ".so" {
					isCoreSo = true
				}
			} else if top == "bios" {
				root = filepath.Join(storageRoot, "bios")
				destPath = filepath.Join(root, filepath.FromSlash(rel[idx+1:]))
				isBIOS = true
			} else {
				root = raRoot
				destPath = filepath.Join(raRoot, relOS)
				if top == "system" {
					isBIOS = true
				}
			}
		} else if !strings.Contains(rel, "/") && (ext == ".opt" || ext == ".cfg") {
			stem := strings.TrimSuffix(base, path.Ext(base))
			root = filepath.Join(raRoot, "config")
			destPath = filepath.Join(root, stem, base)
		} else if !strings.Contains(rel, "/") && (ext == ".bin" || ext == ".rom" || ext == ".bios" || ext == ".img") {
			root = filepath.Join(storageRoot, "bios")
			destPath = filepath.Join(root, base)
			isBIOS = true
		} else {
			root = raRoot
			destPath = filepath.Join(raRoot, relOS)
		}
	}

	if !isWithinDir(destPath, root) {
		return "", false, false, fmt.Errorf("unsafe zip destination %q", rel)
	}
	return destPath, isBIOS, isCoreSo, nil
}

type plannedZipEntry struct {
	zf            *zip.File
	zipName       string
	destPath      string
	size          int64
	willOverwrite bool
	isBIOS        bool
	isCoreSo      bool
}

func planRetroArchZipImport(zr *zip.ReadCloser, storageRoot, raRoot, mode string) ([]plannedZipEntry, []string, error) {
	type cleanedItem struct {
		zf  *zip.File
		rel string
	}
	var cleaned []cleanedItem
	var rels []string
	var warnings []string
	var totalBytes int64

	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		rel, ok := cleanZipEntryRelPath(zf.Name)
		if !ok {
			continue
		}
		cleaned = append(cleaned, cleanedItem{zf: zf, rel: rel})
		rels = append(rels, rel)
		if len(cleaned) > maxZipImportFiles {
			return nil, nil, fmt.Errorf("zip contains more than %d files", maxZipImportFiles)
		}
		totalBytes += int64(zf.UncompressedSize64)
		if totalBytes > maxZipImportBytes {
			return nil, nil, fmt.Errorf("zip uncompressed size exceeds %d MB safety limit", maxZipImportBytes/(1024*1024))
		}
	}
	if len(cleaned) == 0 {
		return nil, nil, fmt.Errorf("zip archive contains no importable files")
	}

	wrapper := detectCommonWrapperDir(rels)
	if wrapper != "" {
		warnings = append(warnings, fmt.Sprintf("Stripped top-level folder %q from archive paths.", wrapper))
	}

	planned := make([]plannedZipEntry, 0, len(cleaned))
	for _, it := range cleaned {
		rel := it.rel
		if wrapper != "" {
			rel = strings.TrimPrefix(rel, wrapper+"/")
		}
		dest, isBIOS, isCoreSo, err := resolveZipEntryDest(rel, storageRoot, raRoot, mode)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("Skipped %s: %v", it.zf.Name, err))
			continue
		}
		_, stErr := os.Stat(dest)
		planned = append(planned, plannedZipEntry{
			zf:            it.zf,
			zipName:       it.zf.Name,
			destPath:      dest,
			size:          int64(it.zf.UncompressedSize64),
			willOverwrite: stErr == nil,
			isBIOS:        isBIOS,
			isCoreSo:      isCoreSo,
		})
	}
	if len(planned) == 0 {
		return nil, warnings, fmt.Errorf("no valid files to import from zip")
	}
	return planned, warnings, nil
}

// PreviewRetroArchZipImport inspects a .zip file and returns the exact files and destinations without writing anything.
func PreviewRetroArchZipImport(zipPath, storageRoot, raRoot, mode string) (*ZipImportPreview, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("open zip: %w", err)
	}
	defer zr.Close()

	if strings.TrimSpace(mode) == "" {
		mode = "auto"
	}
	planned, warnings, err := planRetroArchZipImport(zr, storageRoot, raRoot, mode)
	if err != nil {
		return nil, err
	}
	preview := &ZipImportPreview{
		Mode:       mode,
		TotalFiles: len(planned),
		Entries:    make([]ZipImportEntry, 0, len(planned)),
		Warnings:   warnings,
	}
	for _, p := range planned {
		preview.TotalBytes += p.size
		if p.willOverwrite {
			preview.OverwriteCount++
		}
		preview.Entries = append(preview.Entries, ZipImportEntry{
			ZipName:       p.zipName,
			DestPath:      p.destPath,
			Size:          p.size,
			WillOverwrite: p.willOverwrite,
		})
	}
	return preview, nil
}

// ApplyRetroArchZipImport extracts a .zip archive into the resolved RetroArch/RomM-Sync paths,
// backing up any overwritten files as .bak and mirroring BIOS files when applicable.
func ApplyRetroArchZipImport(zipPath, storageRoot, raRoot, mode string) (*ZipImportResult, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("open zip: %w", err)
	}
	defer zr.Close()

	raRoot = normalizeRARoot(raRoot)
	if strings.TrimSpace(mode) == "" {
		mode = "auto"
	}
	planned, _, err := planRetroArchZipImport(zr, storageRoot, raRoot, mode)
	if err != nil {
		return nil, err
	}

	res := &ZipImportResult{Mode: mode}
	var writtenBytes int64
	for _, p := range planned {
		if err := os.MkdirAll(filepath.Dir(p.destPath), 0o755); err != nil {
			return nil, fmt.Errorf("mkdir %s: %w", filepath.Dir(p.destPath), err)
		}
		if p.willOverwrite {
			if bErr := emu.CopyFileAtomicPreserveTime(p.destPath, p.destPath+".bak"); bErr == nil {
				res.BackedUpFiles++
			}
		}
		rc, err := p.zf.Open()
		if err != nil {
			return nil, fmt.Errorf("open zip entry %s: %w", p.zipName, err)
		}
		limited := io.LimitReader(rc, maxZipImportBytes-writtenBytes+1)
		data, rErr := io.ReadAll(limited)
		_ = rc.Close()
		if rErr != nil {
			return nil, fmt.Errorf("read zip entry %s: %w", p.zipName, rErr)
		}
		writtenBytes += int64(len(data))
		if writtenBytes > maxZipImportBytes {
			return nil, fmt.Errorf("zip uncompressed size exceeded %d MB limit", maxZipImportBytes/(1024*1024))
		}
		if err := emu.WriteFileAtomic(p.destPath, data, 0o644); err != nil {
			return nil, fmt.Errorf("write %s: %w", p.destPath, err)
		}
		if isSessionConfigFile(storageRoot, p.destPath) {
			_ = emu.WriteFileAtomic(SessionConfigMarkerPath(p.destPath), []byte("user\n"), 0o644)
		}
		res.ImportedFiles++
		if p.isCoreSo {
			res.HasCoreSo = true
		}
		if p.isBIOS && strings.TrimSpace(storageRoot) != "" {
			biosDir := filepath.Join(storageRoot, "bios")
			raSystemDir := filepath.Join(raRoot, "system")
			if isWithinDir(p.destPath, biosDir) {
				mirrorDst := filepath.Join(raSystemDir, filepath.Base(p.destPath))
				if _ = os.MkdirAll(raSystemDir, 0o755); emu.CopyFileAtomicPreserveTime(p.destPath, mirrorDst) == nil {
					res.MirroredBIOS++
				}
			} else if isWithinDir(p.destPath, raSystemDir) {
				mirrorDst := filepath.Join(biosDir, filepath.Base(p.destPath))
				if _ = os.MkdirAll(biosDir, 0o755); emu.CopyFileAtomicPreserveTime(p.destPath, mirrorDst) == nil {
					res.MirroredBIOS++
				}
			}
		}
	}

	parts := []string{fmt.Sprintf("Imported %d file(s)", res.ImportedFiles)}
	if res.BackedUpFiles > 0 {
		parts = append(parts, fmt.Sprintf("%d backed up (.bak)", res.BackedUpFiles))
	}
	if res.MirroredBIOS > 0 {
		parts = append(parts, fmt.Sprintf("%d BIOS mirrored", res.MirroredBIOS))
	}
	if res.HasCoreSo {
		parts = append(parts, "install .so via RetroArch → Load Core → Install or Restore a Core")
	}
	res.Summary = strings.Join(parts, " • ")
	log.Printf("ApplyRetroArchZipImport: mode=%s zip=%q %s", mode, filepath.Base(zipPath), res.Summary)
	return res, nil
}


// ResetRetroArchSessionConfig backs up retroarch-session.cfg, clears its user-edited marker,
// and regenerates the default managed session config file.
func ResetRetroArchSessionConfig(storageRoot, retroarchPkg string, opts AndroidRetroArchOptions) (string, error) {
	cfgPath := SessionConfigPath(storageRoot)
	if cfgPath == "" {
		return "", fmt.Errorf("storage root is empty")
	}
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		return "", err
	}
	if _, err := os.Stat(cfgPath); err == nil {
		_ = emu.CopyFileAtomicPreserveTime(cfgPath, cfgPath+".bak")
	}
	_ = os.Remove(SessionConfigMarkerPath(cfgPath))
	defaultSave := filepath.Join(filepath.Clean(storageRoot), "roms")
	defaultState := filepath.Join(filepath.Clean(storageRoot), "savestates")
	defaultBIOS := filepath.Join(filepath.Clean(storageRoot), "bios")
	if err := WriteManagedAndroidRetroArchConfigWithOpts(cfgPath, defaultSave, defaultState, defaultBIOS, retroarchPkg, false, opts); err != nil {
		return "", err
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return "", err
	}
	log.Printf("ResetRetroArchSessionConfig: regenerated %s", cfgPath)
	return string(data), nil
}

// ExportRetroArchConfigZip packs RetroArch configs/overrides (and optional assets/BIOS)
// into a .zip archive compatible with ApplyRetroArchZipImport (mode=auto).
// Modes: "configs" (default), "configs_assets", "full".
func ExportRetroArchConfigZip(storageRoot, raRoot, outZipPath, mode string) (*ZipExportResult, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "configs_assets", "full":
	default:
		mode = "configs"
	}
	raRoot = normalizeRARoot(raRoot)
	outZipPath = filepath.Clean(strings.TrimSpace(outZipPath))
	if outZipPath == "" || outZipPath == "." {
		return nil, fmt.Errorf("output zip path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(outZipPath), 0o755); err != nil {
		return nil, fmt.Errorf("mkdir export dir: %w", err)
	}

	type srcFile struct {
		srcPath string
		zipName string
		size    int64
	}
	var files []srcFile
	seenZip := make(map[string]bool)
	var totalBytes int64

	skipBackup := func(name string) bool {
		low := strings.ToLower(name)
		return strings.HasSuffix(low, ".bak") ||
			strings.HasSuffix(low, ".tmp") ||
			strings.HasSuffix(low, ".romm.bak") ||
			strings.HasSuffix(low, ".user")
	}

	addSingle := func(srcPath, zipName string) error {
		zipName = strings.TrimPrefix(path.Clean(filepath.ToSlash(zipName)), "/")
		if zipName == "" || zipName == "." || seenZip[strings.ToLower(zipName)] {
			return nil
		}
		fi, err := os.Stat(srcPath)
		if err != nil || fi.IsDir() {
			return nil
		}
		if len(files) >= maxZipExportFiles {
			return fmt.Errorf("export exceeded %d file limit", maxZipExportFiles)
		}
		if totalBytes+fi.Size() > maxZipExportBytes {
			return fmt.Errorf("export exceeded %d MB limit", maxZipExportBytes/(1024*1024))
		}
		seenZip[strings.ToLower(zipName)] = true
		totalBytes += fi.Size()
		files = append(files, srcFile{srcPath: srcPath, zipName: zipName, size: fi.Size()})
		return nil
	}

	addDir := func(dirPath, zipPrefix string) error {
		fi, err := os.Stat(dirPath)
		if err != nil || !fi.IsDir() {
			return nil
		}
		return filepath.WalkDir(dirPath, func(p string, d os.DirEntry, wErr error) error {
			if wErr != nil || d.IsDir() {
				return nil
			}
			if skipBackup(d.Name()) {
				return nil
			}
			rel, rErr := filepath.Rel(dirPath, p)
			if rErr != nil {
				return nil
			}
			zName := path.Join(zipPrefix, filepath.ToSlash(rel))
			return addSingle(p, zName)
		})
	}

	if strings.TrimSpace(storageRoot) != "" {
		if err := addSingle(UserOverridesConfigPath(storageRoot), "user-overrides.cfg"); err != nil {
			return nil, err
		}
		if err := addSingle(SessionConfigPath(storageRoot), "retroarch-session.cfg"); err != nil {
			return nil, err
		}
	}
	if err := addSingle(filepath.Join(raRoot, "retroarch.cfg"), "retroarch.cfg"); err != nil {
		return nil, err
	}
	if err := addDir(filepath.Join(raRoot, "config"), "config"); err != nil {
		return nil, err
	}

	if mode == "configs_assets" || mode == "full" {
		for _, sub := range []string{"remaps", "shaders", "overlays", "cheats"} {
			if err := addDir(filepath.Join(raRoot, sub), sub); err != nil {
				return nil, err
			}
		}
	}

	if mode == "full" {
		if strings.TrimSpace(storageRoot) != "" {
			if err := addDir(filepath.Join(storageRoot, "bios"), "system"); err != nil {
				return nil, err
			}
		}
		if err := addDir(filepath.Join(raRoot, "system"), "system"); err != nil {
			return nil, err
		}
	}

	if len(files) == 0 {
		return nil, fmt.Errorf("no RetroArch config files found to export")
	}

	sort.Slice(files, func(i, j int) bool { return files[i].zipName < files[j].zipName })

	tmpPath := outZipPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("create temp zip: %w", err)
	}
	zw := zip.NewWriter(f)
	var actualBytes int64
	for _, sf := range files {
		in, err := os.Open(sf.srcPath)
		if err != nil {
			continue
		}
		w, err := zw.Create(sf.zipName)
		if err != nil {
			_ = in.Close()
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return nil, fmt.Errorf("zip create %s: %w", sf.zipName, err)
		}
		n, cErr := io.Copy(w, in)
		_ = in.Close()
		if cErr != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return nil, fmt.Errorf("zip write %s: %w", sf.zipName, cErr)
		}
		actualBytes += n
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("zip close: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("file close: %w", err)
	}
	if err := os.Rename(tmpPath, outZipPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("rename zip: %w", err)
	}

	res := &ZipExportResult{
		Mode:          mode,
		OutPath:       outZipPath,
		ExportedFiles: len(files),
		TotalBytes:    actualBytes,
		Summary:       fmt.Sprintf("Exported %d file(s) (%s)", len(files), filepath.Base(outZipPath)),
	}
	log.Printf("ExportRetroArchConfigZip: %s (%d files, %d bytes, mode=%s)", outZipPath, len(files), actualBytes, mode)
	return res, nil
}

// mergeMissingOverridesBeforeInclude appends key/value lines from userOverrides that are not
// already present in cfgText, inserting them before #include so first-key-wins rules hold.
func mergeMissingOverridesBeforeInclude(cfgText string, userOverrides []string) string {
	if len(userOverrides) == 0 {
		return cfgText
	}
	rawLines := strings.Split(strings.ReplaceAll(cfgText, "\r\n", "\n"), "\n")
	existingKeys := make(map[string]bool)
	insertIdx := len(rawLines)
	for i, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#include ") && insertIdx == len(rawLines) {
			insertIdx = i
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if eq := strings.IndexByte(trimmed, '='); eq > 0 {
			existingKeys[strings.ToLower(strings.TrimSpace(trimmed[:eq]))] = true
		}
	}
	var toAdd []string
	for _, line := range userOverrides {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.IndexByte(trimmed, '=')
		if eq <= 0 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(trimmed[:eq]))
		if existingKeys[k] {
			continue
		}
		existingKeys[k] = true
		toAdd = append(toAdd, trimmed)
	}
	if len(toAdd) == 0 {
		return cfgText
	}
	merged := make([]string, 0, len(rawLines)+len(toAdd)+2)
	merged = append(merged, rawLines[:insertIdx]...)
	merged = append(merged, "", "# User overrides merged from user-overrides.cfg")
	merged = append(merged, toAdd...)
	merged = append(merged, rawLines[insertIdx:]...)
	out := strings.Join(merged, "\n")
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out
}

// ApplyRecommendedSaveConfig merges recommended save/state/BIOS settings into user-overrides.cfg
// (preserving unrelated user edits such as fastforward_ratio), updates retroarch-session.cfg
// immediately, and updates <raRoot>/retroarch.cfg if present.
func ApplyRecommendedSaveConfig(storageRoot, raRoot, retroarchPkg string, opts AndroidRetroArchOptions) (string, error) {
	storageRoot = filepath.Clean(strings.TrimSpace(storageRoot))
	if storageRoot == "" || storageRoot == "." {
		return "", fmt.Errorf("storage root is empty")
	}
	raRoot = normalizeRARoot(raRoot)
	biosDir := filepath.Join(storageRoot, "bios")
	defaultSave := filepath.Join(storageRoot, "roms")
	defaultState := filepath.Join(storageRoot, "savestates")

	recKeys := []struct{ k, v string }{
		{"savefiles_in_content_dir", "true"},
		{"sort_savefiles_enable", "false"},
		{"sort_savefiles_by_content_enable", "false"},
		{"savestates_in_content_dir", "false"},
		{"sort_savestates_enable", "false"},
		{"sort_savestates_by_content_enable", "false"},
		{"savestate_thumbnail_enable", "true"},
		{"savestate_file_compression", "false"},
		{"savestate_auto_save", "false"},
		{"autosave_interval", "5"},
		{"system_directory", biosDir},
	}

	mergeKeysIntoText := func(existing string) string {
		recMap := make(map[string]string, len(recKeys))
		for _, kv := range recKeys {
			recMap[strings.ToLower(kv.k)] = kv.v
		}
		seen := make(map[string]bool, len(recKeys))
		lines := strings.Split(strings.ReplaceAll(existing, "\r\n", "\n"), "\n")
		out := make([]string, 0, len(lines)+len(recKeys)+2)
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
				if eq := strings.IndexByte(trimmed, '='); eq > 0 {
					key := strings.TrimSpace(trimmed[:eq])
					low := strings.ToLower(key)
					if val, ok := recMap[low]; ok {
						if !seen[low] {
							out = append(out, fmt.Sprintf(`%s = "%s"`, key, val))
							seen[low] = true
						}
						continue
					}
				}
			}
			out = append(out, line)
		}
		for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
			out = out[:len(out)-1]
		}
		for _, kv := range recKeys {
			if !seen[strings.ToLower(kv.k)] {
				out = append(out, fmt.Sprintf(`%s = "%s"`, kv.k, kv.v))
			}
		}
		out = append(out, "")
		return strings.Join(out, "\n")
	}

	uoPath := UserOverridesConfigPath(storageRoot)
	uoExisting, _ := ReadRetroArchConfigFile(storageRoot, raRoot, uoPath)
	uoMerged := mergeKeysIntoText(uoExisting)
	if err := SaveRetroArchConfigFile(storageRoot, raRoot, uoPath, uoMerged); err != nil {
		return "", fmt.Errorf("save user-overrides.cfg: %w", err)
	}

	// Also update session config right away (keeping any other user lines in retroarch-session.cfg).
	sessPath := SessionConfigPath(storageRoot)
	if err := os.MkdirAll(filepath.Dir(sessPath), 0o755); err != nil {
		return "", err
	}
	if err := WriteManagedAndroidRetroArchConfigWithOpts(sessPath, defaultSave, defaultState, biosDir, retroarchPkg, false, opts); err != nil {
		return "", fmt.Errorf("update retroarch-session.cfg: %w", err)
	}
	if sessExisting, err := os.ReadFile(sessPath); err == nil {
		sessMerged := mergeKeysIntoText(string(sessExisting))
		// Preserve #include at the very end when rewriting.
		raw := strings.Split(strings.ReplaceAll(sessMerged, "\r\n", "\n"), "\n")
		var body, inc []string
		for _, l := range raw {
			if strings.HasPrefix(strings.TrimSpace(l), "#include ") {
				inc = append(inc, l)
			} else {
				body = append(body, l)
			}
		}
		for len(body) > 0 && strings.TrimSpace(body[len(body)-1]) == "" {
			body = body[:len(body)-1]
		}
		if len(inc) > 0 {
			body = append(body, "")
			body = append(body, inc...)
		}
		body = append(body, "")
		_ = emu.WriteFileAtomic(sessPath, []byte(strings.Join(body, "\n")), 0o644)
	}

	updatedShared := false
	sharedCfg := filepath.Join(raRoot, "retroarch.cfg")
	if data, err := os.ReadFile(sharedCfg); err == nil {
		if err := SaveRetroArchConfigFile(storageRoot, raRoot, sharedCfg, mergeKeysIntoText(string(data))); err == nil {
			updatedShared = true
		}
	}
	if updatedShared {
		return "Applied recommended save config (user-overrides.cfg, retroarch-session.cfg, retroarch.cfg) & enabled Custom Session Config", nil
	}
	return "Applied recommended save config (user-overrides.cfg & retroarch-session.cfg) & enabled Custom Session Config", nil
}
