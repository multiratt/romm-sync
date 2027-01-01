package downloader

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/bodgit/sevenzip"

	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
)

type StageProgress struct {
	Stage       int
	TotalStages int
	Title       string
	Detail      string
	Fraction    float64 // 0..1 or -1 for indeterminate
}

type Options struct {
	ExtractArchives bool
	Paths           rocknix.Paths
	SkipGamelist    bool
}

type Downloader struct {
	client *romm.Client
	store  *store.Store
	opts   Options
}

type RomDownloadOptions struct {
	SelectedFileID   int
	SelectedFileName string
	DownloadAll      bool
	ReplaceExisting  bool
}

type LocalScanSummary struct {
	Checked       int `json:"checked"`
	Linked        int `json:"linked"`
	Pruned        int `json:"pruned"`
	AlreadyLinked int `json:"already_linked"`
	LocalTotal    int `json:"local_total"`
}

type LocalRomFileInfo struct {
	Path      string
	FileName  string
	SizeBytes int64
	IsActive  bool
}

type Result struct {
	LocalPath   string
	PlatformDir string
	RomStem     string
	CoverPath   string
	Bytes       int64
}

func New(client *romm.Client, st *store.Store, opts Options) *Downloader {
	return &Downloader{client: client, store: st, opts: opts}
}

func FreeDiskBytes(path string) (uint64, error) {
	check := path
	for {
		if _, err := os.Stat(check); err == nil {
			break
		}
		parent := filepath.Dir(check)
		if parent == check {
			break
		}
		check = parent
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(check, &stat); err != nil {
		return 0, err
	}
	return stat.Bavail * uint64(stat.Bsize), nil
}

// RefreshRomMetadata fetches the latest server metadata (including files list) for a single ROM
// and persists it into SQLite, clearing stale deleted file entries.
func (d *Downloader) RefreshRomMetadata(ctx context.Context, romID int) (*store.Rom, error) {
	if d.client == nil {
		return nil, fmt.Errorf("offline: cannot refresh ROM #%d", romID)
	}
	var existing store.Rom
	if d.store != nil {
		if cur, err := d.store.GetRom(romID); err == nil && cur != nil {
			existing = *cur
		}
	}
	fresh, err := d.client.GetRom(ctx, romID)
	if err != nil {
		if romm.IsNotFound(err) && strings.Contains(err.Error(), "{") {
			return nil, fmt.Errorf("ROM #%d no longer exists on RomM server — run Refresh Catalog", romID)
		}
		return nil, err
	}
	if fresh == nil {
		return nil, fmt.Errorf("ROM #%d returned empty metadata", romID)
	}
	existing.ID = fresh.ID
	if fresh.PlatformID > 0 {
		existing.PlatformID = fresh.PlatformID
	}
	if fresh.PlatformSlug != "" {
		existing.PlatformSlug = fresh.PlatformSlug
	}
	if n := fresh.EffectiveName(); n != "" {
		existing.Name = n
	}
	if fresh.FSName != "" {
		existing.FSName = fresh.FSName
	}
	if fresh.FSNameNoExt != "" {
		existing.FSNameNoExt = fresh.FSNameNoExt
	}
	existing.FSSizeBytes = fresh.FSSizeBytes
	if cov := fresh.BestCover(); cov != "" {
		existing.CoverURL = cov
	}
	if fresh.Summary != "" {
		existing.Summary = fresh.Summary
	}
	if fresh.UpdatedAt != "" {
		existing.UpdatedAt = fresh.UpdatedAt
	}
	existing.MultiFile = fresh.HasMultipleFiles
	// Always overwrite Files slice so deleted server files are cleared immediately.
	files := make([]store.RomFileInfo, 0, len(fresh.Files))
	for _, f := range fresh.Files {
		files = append(files, store.RomFileInfo{
			ID:            f.ID,
			FileName:      f.FileName,
			FilePath:      f.FilePath,
			FileSizeBytes: f.FileSizeBytes,
		})
	}
	existing.Files = files
	if d.store != nil {
		_ = d.store.UpsertRoms([]store.Rom{existing})
	}
	return &existing, nil
}

func isPlayableRomExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pbp", ".chd", ".iso", ".bin", ".cue", ".m3u", ".cso", ".rvz", ".7z", ".zip",
		".gb", ".gbc", ".gba", ".nes", ".fds", ".sfc", ".smc", ".n64", ".z64", ".v64",
		".md", ".gen", ".smd", ".sms", ".gg", ".sg", ".pce", ".nds", ".3ds", ".gdi", ".cdi",
		".psp", ".ngp", ".ngc", ".ws", ".wsc", ".a26", ".a52", ".a78", ".lnx", ".jag", ".32x":
		return true
	default:
		return false
	}
}

func isDirPath(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func (d *Downloader) ListLocalRomFiles(platformDir string, r store.Rom, lr *store.LocalRom) []LocalRomFileInfo {
	platDir := d.opts.Paths.PlatformRomDir(platformDir)
	seen := map[string]bool{}
	var out []LocalRomFileInfo
	activePath := ""
	if lr != nil && lr.LocalPath != "" {
		activePath = filepath.Clean(lr.LocalPath)
	}
	add := func(p string) {
		cp := filepath.Clean(p)
		if seen[cp] {
			return
		}
		fi, err := os.Stat(cp)
		if err != nil || fi.IsDir() {
			return
		}
		seen[cp] = true
		out = append(out, LocalRomFileInfo{
			Path:      cp,
			FileName:  filepath.Base(cp),
			SizeBytes: fi.Size(),
			IsActive:  activePath != "" && cp == activePath,
		})
	}
	if activePath != "" {
		add(activePath)
	}
	// Match known server filenames directly in platDir and in folder matching FSName / FSNameNoExt.
	candDirs := []string{platDir}
	for _, folderName := range []string{r.FSName, r.FSNameNoExt} {
		if folderName == "" {
			continue
		}
		sub := filepath.Join(platDir, sanitizeFileName(folderName))
		if isDirPath(sub) {
			candDirs = append(candDirs, sub)
			if entries, err := os.ReadDir(sub); err == nil {
				for _, e := range entries {
					if !e.IsDir() && isPlayableRomExt(e.Name()) {
						add(filepath.Join(sub, e.Name()))
					}
				}
			}
		}
	}
	for _, f := range r.Files {
		fn := sanitizeFileName(f.FileName)
		if fn == "" {
			continue
		}
		for _, dir := range candDirs {
			add(filepath.Join(dir, fn))
		}
	}
	if r.FSName != "" && filepath.Ext(r.FSName) != "" {
		for _, dir := range candDirs {
			add(filepath.Join(dir, sanitizeFileName(r.FSName)))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsActive != out[j].IsActive {
			return out[i].IsActive
		}
		return strings.ToLower(out[i].FileName) < strings.ToLower(out[j].FileName)
	})
	return out
}

// AutoLinkMatchingLocalRom checks whether an unregistered ROM already exists on disk
// with a matching filename and exact server file size, and if so registers it in local_roms.
// Files with differing sizes (DIFF SIZE) are intentionally left unlinked so the comparison popup still appears.
func (d *Downloader) AutoLinkMatchingLocalRom(platformDir string, r store.Rom, lr *store.LocalRom) (*store.LocalRom, []LocalRomFileInfo, bool) {
	localFiles := d.ListLocalRomFiles(platformDir, r, lr)
	if (lr != nil && lr.LocalPath != "") || len(localFiles) == 0 {
		return lr, localFiles, false
	}
	srvSizes := map[string]int64{}
	for _, f := range r.Files {
		key := strings.ToLower(filepath.Base(f.FileName))
		if key != "" && f.FileSizeBytes > 0 {
			srvSizes[key] = f.FileSizeBytes
		}
	}
	if len(r.Files) == 0 && r.FSName != "" && r.FSSizeBytes > 0 {
		srvSizes[strings.ToLower(filepath.Base(r.FSName))] = r.FSSizeBytes
	}
	if len(srvSizes) == 0 {
		return lr, localFiles, false
	}
	matchIdx := -1
	preferred := strings.ToLower(filepath.Base(r.FSName))
	for i, lf := range localFiles {
		key := strings.ToLower(lf.FileName)
		if sz, ok := srvSizes[key]; ok && sz > 0 && lf.SizeBytes == sz {
			if matchIdx == -1 || (preferred != "" && key == preferred) {
				matchIdx = i
			}
		}
	}
	if matchIdx < 0 {
		return lr, localFiles, false
	}
	chosen := localFiles[matchIdx]
	if err := d.SetActiveLocalRomFile(r.ID, platformDir, chosen.Path); err != nil {
		log.Printf("AutoLinkMatchingLocalRom failed rom=%d (%s) path=%q: %v", r.ID, r.Name, chosen.Path, err)
		return lr, localFiles, false
	}
	updated, err := d.store.GetLocalRom(r.ID)
	if err != nil || updated == nil {
		return lr, localFiles, false
	}
	for i := range localFiles {
		localFiles[i].IsActive = (localFiles[i].Path == chosen.Path)
	}
	log.Printf("AutoLinkMatchingLocalRom ok rom=%d (%s) -> %q (%d bytes)", r.ID, r.Name, chosen.Path, chosen.SizeBytes)
	return updated, localFiles, true
}

// ScanAndSyncLocalRoms scans all catalog ROMs against local folders:
// 1) prunes stale local_roms entries whose files no longer exist (only when the platform folder exists, guarding unmounted SD cards)
// 2) auto-links unregistered ROMs whose filename and exact server size match a file on disk (skips DIFF SIZE).
func (d *Downloader) ScanAndSyncLocalRoms(ctx context.Context, platDirs map[int]string, onProgress func(msg string)) LocalScanSummary {
	var sum LocalScanSummary
	allRoms, err := d.store.ListRoms(store.RomFilter{})
	if err != nil {
		log.Printf("ScanAndSyncLocalRoms ListRoms error: %v", err)
		return sum
	}
	romByID := make(map[int]store.Rom, len(allRoms))
	for _, r := range allRoms {
		romByID[r.ID] = r
	}
	locals, _ := d.store.ListLocalRoms()
	validLocal := make(map[int]*store.LocalRom, len(locals))
	for i := range locals {
		if ctx.Err() != nil {
			break
		}
		lr := locals[i]
		platDir := platDirs[romByID[lr.RomID].PlatformID]
		if platDir == "" {
			platDir = lr.PlatformDir
		}
		platAbs := d.opts.Paths.PlatformRomDir(platDir)
		if _, err := os.Stat(lr.LocalPath); err == nil {
			validLocal[lr.RomID] = &locals[i]
			continue
		} else if !os.IsNotExist(err) {
			validLocal[lr.RomID] = &locals[i]
			continue
		}
		// Guard against unmounted SD card: only prune when the platform directory itself exists.
		if fi, derr := os.Stat(platAbs); derr != nil || !fi.IsDir() {
			validLocal[lr.RomID] = &locals[i]
			continue
		}
		if r, ok := romByID[lr.RomID]; ok {
			// Try re-linking to another exact-match local file before pruning.
			if updated, _, linked := d.AutoLinkMatchingLocalRom(platDir, r, nil); linked && updated != nil {
				validLocal[lr.RomID] = updated
				sum.Linked++
				continue
			}
		}
		if err := d.store.DeleteLocalRom(lr.RomID); err == nil {
			sum.Pruned++
			log.Printf("ScanAndSyncLocalRoms pruned stale rom=%d path=%q", lr.RomID, lr.LocalPath)
		}
	}

	sum.Checked = len(allRoms)
	// Pre-read each platform ROM directory once into memory to avoid thousands of os.Stat syscalls.
	type cachedDirListing struct {
		exists bool
		files  map[string]int64 // lowercase filename -> file size
		dirs   map[string]bool  // lowercase subdir name -> true
	}
	dirCache := map[string]cachedDirListing{}
	getDirListing := func(platDir string) cachedDirListing {
		if dl, ok := dirCache[platDir]; ok {
			return dl
		}
		platAbs := d.opts.Paths.PlatformRomDir(platDir)
		entries, rErr := os.ReadDir(platAbs)
		if rErr != nil {
			dl := cachedDirListing{exists: false}
			dirCache[platDir] = dl
			return dl
		}
		dl := cachedDirListing{
			exists: true,
			files:  make(map[string]int64, len(entries)),
			dirs:   map[string]bool{},
		}
		for _, e := range entries {
			key := strings.ToLower(e.Name())
			if e.IsDir() {
				dl.dirs[key] = true
				continue
			}
			if fi, iErr := e.Info(); iErr == nil {
				dl.files[key] = fi.Size()
			}
		}
		dirCache[platDir] = dl
		return dl
	}
	mayHaveLocalMatch := func(r store.Rom, dl cachedDirListing) bool {
		if !dl.exists {
			return false
		}
		if r.FSName != "" {
			sn := strings.ToLower(sanitizeFileName(r.FSName))
			if dl.dirs[sn] {
				return true
			}
			if sz, ok := dl.files[sn]; ok && (r.FSSizeBytes <= 0 || sz == r.FSSizeBytes) {
				return true
			}
		}
		if r.FSNameNoExt != "" && dl.dirs[strings.ToLower(sanitizeFileName(r.FSNameNoExt))] {
			return true
		}
		for _, f := range r.Files {
			fn := strings.ToLower(sanitizeFileName(f.FileName))
			if sz, ok := dl.files[fn]; ok && (f.FileSizeBytes <= 0 || sz == f.FileSizeBytes) {
				return true
			}
		}
		return false
	}

	for idx, r := range allRoms {
		if ctx.Err() != nil {
			break
		}
		if onProgress != nil && (idx == 0 || idx%40 == 0 || idx == len(allRoms)-1) {
			onProgress(fmt.Sprintf("Scanning local ROMs (%d/%d)...", idx+1, len(allRoms)))
		}
		if _, ok := validLocal[r.ID]; ok {
			sum.AlreadyLinked++
			continue
		}
		platDir := platDirs[r.PlatformID]
		if platDir == "" {
			platDir = r.PlatformDir
		}
		if platDir == "" {
			platDir = r.PlatformSlug
		}
		if !mayHaveLocalMatch(r, getDirListing(platDir)) {
			continue
		}
		if _, _, linked := d.AutoLinkMatchingLocalRom(platDir, r, nil); linked {
			sum.Linked++
		}
	}
	sum.LocalTotal, _ = d.store.CountLocalRoms()
	log.Printf("ScanAndSyncLocalRoms checked=%d linked=%d pruned=%d already=%d total=%d", sum.Checked, sum.Linked, sum.Pruned, sum.AlreadyLinked, sum.LocalTotal)
	return sum
}

func (d *Downloader) SetActiveLocalRomFile(romID int, platformDir, filePath string) error {
	clean := filepath.Clean(filePath)
	if _, err := os.Stat(clean); err != nil {
		return err
	}
	lr := store.LocalRom{
		RomID:       romID,
		PlatformDir: platformDir,
		LocalPath:   clean,
		RomStem:     stemOf(filepath.Base(clean)),
	}
	if existing, err := d.store.GetLocalRom(romID); err == nil && existing != nil {
		lr.CoreOverride = existing.CoreOverride
		lr.SaveSlot = existing.SaveSlot
		lr.LastPlayedAt = existing.LastPlayedAt
		lr.DownloadedAt = existing.DownloadedAt
	}
	return d.store.UpsertLocalRom(lr)
}

// DeleteSingleLocalRomFile deletes one ROM file on disk without touching saves/states/server copies.
func (d *Downloader) DeleteSingleLocalRomFile(romID int, platformDir, filePath string) error {
	clean := filepath.Clean(filePath)
	platDir := d.opts.Paths.PlatformRomDir(platformDir)
	ext := strings.ToLower(filepath.Ext(clean))
	if ext == ".m3u" {
		_ = os.RemoveAll(filepath.Join(platDir, stemOf(filepath.Base(clean))))
	}
	if err := os.Remove(clean); err != nil && !os.IsNotExist(err) {
		return err
	}
	_ = os.Remove(clean + ".part")
	if !d.opts.SkipGamelist {
		rel, err := filepath.Rel(platDir, clean)
		if err != nil {
			rel = filepath.Base(clean)
		}
		_ = rocknix.RemoveGamelistEntry(d.opts.Paths.PlatformGamelistPath(platformDir), rel)
	}
	r, _ := d.store.GetRom(romID)
	var romVal store.Rom
	if r != nil {
		romVal = *r
	}
	lr, _ := d.store.GetLocalRom(romID)
	remaining := d.ListLocalRomFiles(platformDir, romVal, nil)
	if len(remaining) == 0 {
		return d.store.DeleteLocalRom(romID)
	}
	if lr != nil && filepath.Clean(lr.LocalPath) == clean {
		return d.SetActiveLocalRomFile(romID, platformDir, remaining[0].Path)
	}
	return nil
}

func (d *Downloader) DownloadRom(ctx context.Context, r store.Rom, platformDir string, onProgress func(StageProgress)) (*Result, error) {
	return d.DownloadRomWithOptions(ctx, r, platformDir, RomDownloadOptions{}, onProgress)
}

func (d *Downloader) DownloadRomWithOptions(ctx context.Context, r store.Rom, platformDir string, opts RomDownloadOptions, onProgress func(StageProgress)) (*Result, error) {
	platDir := d.opts.Paths.PlatformRomDir(platformDir)
	if err := os.MkdirAll(platDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir %s: %w", platDir, err)
	}

	// Capture previous local files before refreshing/downloading so ReplaceExisting only removes old files after success.
	var prevLocalFiles []string
	var prevLocalRom *store.LocalRom
	if d.store != nil {
		prevLocalRom, _ = d.store.GetLocalRom(r.ID)
		if opts.ReplaceExisting {
			for _, lf := range d.ListLocalRomFiles(platformDir, r, prevLocalRom) {
				prevLocalFiles = append(prevLocalFiles, lf.Path)
			}
		}
	}

	// Best-effort refresh latest server ROM metadata before downloading so renamed/re-scanned
	// filenames or multi-file lists don't trigger stale HTTP 404 or folder-name collisions.
	if onProgress != nil {
		onProgress(StageProgress{Stage: 1, TotalStages: 4, Title: "[1/4] Checking server file...", Detail: r.Name, Fraction: 0})
	}
	gctx, gcancel := context.WithTimeout(ctx, 10*time.Second)
	fresh, fErr := d.RefreshRomMetadata(gctx, r.ID)
	gcancel()
	if fErr == nil && fresh != nil {
		r = *fresh
	} else if fErr != nil && strings.Contains(fErr.Error(), "no longer exists on RomM server") {
		return nil, fErr
	}

	var selected *store.RomFileInfo
	if opts.SelectedFileID > 0 {
		for i := range r.Files {
			if r.Files[i].ID == opts.SelectedFileID {
				selected = &r.Files[i]
				break
			}
		}
	} else if opts.SelectedFileName != "" {
		for i := range r.Files {
			if strings.EqualFold(r.Files[i].FileName, opts.SelectedFileName) {
				selected = &r.Files[i]
				break
			}
		}
	}

	var fileIDs []int
	var downloadName string
	var needBytes int64
	if selected != nil {
		downloadName = selected.FileName
		needBytes = selected.FileSizeBytes
		// Download single selected file directly (do not zip it with sibling files).
		// If direct filename returns 404 below, we retry with file_ids=[selected.ID].
	} else if opts.DownloadAll || (r.MultiFile && len(r.Files) > 1) {
		downloadName = r.FSName
		if downloadName == "" && len(r.Files) > 0 {
			downloadName = r.Files[0].FileName
		}
		for _, f := range r.Files {
			if f.ID > 0 {
				fileIDs = append(fileIDs, f.ID)
			}
			needBytes += f.FileSizeBytes
		}
		if !strings.HasSuffix(strings.ToLower(downloadName), ".zip") {
			stem := r.FSNameNoExt
			if stem == "" {
				stem = stemOf(downloadName)
			}
			downloadName = stem + ".zip"
		}
	} else {
		// Single-file download: ALWAYS prefer actual file_name from r.Files[0] when available so
		// folder-style fs_name (e.g. "Resident Evil 3 - Nemesis (USA)") never collides with a directory.
		if len(r.Files) == 1 && r.Files[0].FileName != "" {
			downloadName = r.Files[0].FileName
			needBytes = r.Files[0].FileSizeBytes
		} else if len(r.Files) > 0 && (r.FSName == "" || filepath.Ext(r.FSName) == "" || isDirPath(filepath.Join(platDir, sanitizeFileName(r.FSName)))) {
			downloadName = r.Files[0].FileName
			needBytes = r.Files[0].FileSizeBytes
		} else {
			downloadName = r.FSName
			needBytes = r.FSSizeBytes
		}
	}
	if downloadName == "" {
		return nil, fmt.Errorf("ROM #%d (%s) has no downloadable filename — tap Refresh ROM Files", r.ID, r.Name)
	}
	if needBytes <= 0 {
		needBytes = r.FSSizeBytes
	}

	if needBytes > 0 {
		if free, err := FreeDiskBytes(platDir); err == nil {
			need := uint64(needBytes)
			if d.opts.ExtractArchives && !rocknix.KeepArchive(platformDir) && (strings.HasSuffix(strings.ToLower(downloadName), ".zip") || strings.HasSuffix(strings.ToLower(downloadName), ".7z")) {
				need = need * 2
			}
			if free < need {
				return nil, fmt.Errorf("insufficient disk space: need ~%d MB, have %d MB", need/(1024*1024)+1, free/(1024*1024))
			}
		}
	}

	destPath := filepath.Join(platDir, sanitizeFileName(downloadName))
	if isDirPath(destPath) {
		return nil, fmt.Errorf("cannot save %s: destination %q is an existing directory — tap Refresh ROM Files", downloadName, destPath)
	}
	if onProgress != nil {
		onProgress(StageProgress{Stage: 1, TotalStages: 4, Title: "[1/4] Downloading...", Detail: downloadName, Fraction: 0})
	}

	startTime := time.Now()
	progressCB := func(done, total int64) {
		if onProgress == nil {
			return
		}
		elapsed := time.Since(startTime).Seconds()
		speed := 0.0
		if elapsed > 0.1 {
			speed = float64(done) / elapsed
		}
		frac := -1.0
		detail := formatBytesDL(done)
		if total > 0 {
			frac = float64(done) / float64(total)
			detail = fmt.Sprintf("%s / %s (%.0f%%)", formatBytesDL(done), formatBytesDL(total), frac*100)
			if speed > 1024 {
				eta := time.Duration(float64(total-done)/speed) * time.Second
				detail += fmt.Sprintf(" · %s/s · ETA %s", formatBytesDL(int64(speed)), formatETA(eta))
			}
		} else if speed > 1024 {
			detail += fmt.Sprintf(" · %s/s", formatBytesDL(int64(speed)))
		}
		onProgress(StageProgress{Stage: 1, TotalStages: 4, Title: "[1/4] Downloading...", Detail: detail, Fraction: frac})
	}
	n, err := d.client.DownloadRom(ctx, r.ID, downloadName, fileIDs, destPath, progressCB)
	if romm.IsNotFound(err) && len(r.Files) > 0 {
		if selected != nil && selected.ID > 0 {
			n, err = d.client.DownloadRom(ctx, r.ID, downloadName, []int{selected.ID}, destPath, progressCB)
		} else if !opts.DownloadAll && r.Files[0].FileName != "" {
			altName := r.Files[0].FileName
			altDest := filepath.Join(platDir, sanitizeFileName(altName))
			if !isDirPath(altDest) {
				downloadName = altName
				destPath = altDest
				var altIDs []int
				if r.Files[0].ID > 0 {
					altIDs = []int{r.Files[0].ID}
				}
				n, err = d.client.DownloadRom(ctx, r.ID, downloadName, altIDs, destPath, progressCB)
			}
		}
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			_ = os.Remove(destPath + ".part")
			return nil, context.Canceled
		}
		if romm.IsNotFound(err) && strings.Contains(strings.ToLower(err.Error()), "no file to download") {
			return nil, fmt.Errorf("RomM server has no file for %s (ROM #%d: %s) — verify the file on RomM or run a RomM library scan", r.Name, r.ID, downloadName)
		}
		return nil, fmt.Errorf("download %s: %w", downloadName, err)
	}

	finalPath := destPath
	ext := strings.ToLower(filepath.Ext(destPath))
	if d.opts.ExtractArchives && !rocknix.KeepArchive(platformDir) && (ext == ".zip" || ext == ".7z") {
		if onProgress != nil {
			onProgress(StageProgress{Stage: 2, TotalStages: 4, Title: "[2/4] Extracting archive...", Detail: "Inspecting " + filepath.Base(destPath), Fraction: 0})
		}
		extracted, exErr := extractArchive(ctx, destPath, platDir, stemOf(downloadName), onProgress)
		if exErr != nil {
			if errors.Is(exErr, context.Canceled) || ctx.Err() != nil {
				_ = os.Remove(destPath)
				return nil, context.Canceled
			}
			return nil, fmt.Errorf("extract %s: %w", downloadName, exErr)
		}
		finalPath = extracted
		_ = os.Remove(destPath)
	}

	if err := ctx.Err(); err != nil {
		return nil, context.Canceled
	}

	if onProgress != nil {
		onProgress(StageProgress{Stage: 3, TotalStages: 4, Title: "[3/4] Fetching cover & updating gamelist...", Detail: r.Name, Fraction: -1})
	}

	romStem := stemOf(filepath.Base(finalPath))
	coverPath := ""
	coverRel := ""
	if r.CoverURL != "" {
		cExt := coverExtension(r.CoverURL)
		coverDest := filepath.Join(d.opts.Paths.PlatformImagesDir(platformDir), romStem+"-image"+cExt)
		if err := d.client.DownloadCover(ctx, r.CoverURL, coverDest); err == nil {
			coverPath = coverDest
			coverRel = "images/" + filepath.Base(coverDest)
			_ = d.store.SetRomLocalCover(r.ID, coverPath)
		}
	}

	if !d.opts.SkipGamelist {
		relRomPath, err := filepath.Rel(platDir, finalPath)
		if err != nil {
			relRomPath = filepath.Base(finalPath)
		}
		_ = rocknix.UpsertGamelistEntry(
			d.opts.Paths.PlatformGamelistPath(platformDir),
			relRomPath,
			r.Name,
			r.Summary,
			coverRel,
		)
	}

	newLR := store.LocalRom{
		RomID:       r.ID,
		PlatformDir: platformDir,
		LocalPath:   finalPath,
		RomStem:     romStem,
	}
	if prevLocalRom != nil {
		newLR.CoreOverride = prevLocalRom.CoreOverride
		newLR.SaveSlot = prevLocalRom.SaveSlot
		newLR.LastPlayedAt = prevLocalRom.LastPlayedAt
	}
	if err := d.store.UpsertLocalRom(newLR); err != nil {
		return nil, err
	}
	if opts.ReplaceExisting {
		cleanNew := filepath.Clean(finalPath)
		for _, oldPath := range prevLocalFiles {
			if filepath.Clean(oldPath) == cleanNew {
				continue
			}
			_ = os.Remove(oldPath)
			_ = os.Remove(oldPath + ".part")
			if !d.opts.SkipGamelist {
				rel, rErr := filepath.Rel(platDir, oldPath)
				if rErr != nil {
					rel = filepath.Base(oldPath)
				}
				_ = rocknix.RemoveGamelistEntry(d.opts.Paths.PlatformGamelistPath(platformDir), rel)
			}
		}
	}

	return &Result{
		LocalPath:   finalPath,
		PlatformDir: platformDir,
		RomStem:     romStem,
		CoverPath:   coverPath,
		Bytes:       n,
	}, nil
}

// DeleteLocalRom removes the ROM file/directory (and gamelist entry) while keeping
// saves, save states, and server assets untouched.
func (d *Downloader) DeleteLocalRom(romID int) error {
	return d.DeleteLocalRomWithOptions(romID, false)
}

// DeleteLocalRomWithOptions removes the local ROM file (and optionally local saves
// & save states on this device). It NEVER deletes anything on the RomM server.
func (d *Downloader) DeleteLocalRomWithOptions(romID int, deleteLocalSaves bool) error {
	lr, err := d.store.GetLocalRom(romID)
	if err != nil {
		return err
	}
	if lr == nil {
		return nil
	}
	platDir := d.opts.Paths.PlatformRomDir(lr.PlatformDir)
	if lr.LocalPath != "" {
		ext := strings.ToLower(filepath.Ext(lr.LocalPath))
		if ext == ".m3u" {
			_ = os.RemoveAll(filepath.Join(platDir, lr.RomStem))
		}
		_ = os.Remove(lr.LocalPath)
		if !d.opts.SkipGamelist {
			rel, err := filepath.Rel(platDir, lr.LocalPath)
			if err != nil {
				rel = filepath.Base(lr.LocalPath)
			}
			_ = rocknix.RemoveGamelistEntry(d.opts.Paths.PlatformGamelistPath(lr.PlatformDir), rel)
		}
	}
	if deleteLocalSaves {
		for _, ls := range syncer.ScanLocalSaves(platDir, lr.RomStem) {
			_ = os.Remove(ls.Path)
		}
		stateDir := d.opts.Paths.PlatformSaveStatesDir(lr.PlatformDir)
		for _, lst := range syncer.ScanLocalStates(stateDir, lr.RomStem) {
			_ = os.Remove(lst.Path)
			_ = os.Remove(lst.Path + ".png")
		}
		_ = d.store.DeleteAllSaveLedgersForRom(romID)
		_ = d.store.DeleteAllStateLedgersForRom(romID)
		_ = d.store.DeleteAllPendingOpsForRom(romID)
	}
	return d.store.DeleteLocalRom(romID)
}

func (d *Downloader) DownloadMissingBIOS(ctx context.Context, platformID int, progress func(name string, done, total int)) (int, error) {
	items, err := d.client.GetFirmware(ctx, platformID)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(d.opts.Paths.BIOSDir, 0o755); err != nil {
		return 0, err
	}
	downloaded := 0
	for i, fw := range items {
		if err := ctx.Err(); err != nil {
			return downloaded, context.Canceled
		}
		if progress != nil {
			progress(fw.FileName, i, len(items))
		}
		dest := filepath.Join(d.opts.Paths.BIOSDir, sanitizeFileName(fw.FileName))
		if _, err := os.Stat(dest); err == nil {
			continue
		}
		if _, err := d.client.DownloadFirmware(ctx, fw.ID, fw.FileName, dest, nil); err != nil {
			return downloaded, fmt.Errorf("download BIOS %s: %w", fw.FileName, err)
		}
		downloaded++
	}
	if progress != nil {
		progress("Done", len(items), len(items))
	}
	return downloaded, nil
}

type archiveItem struct {
	name string
	size uint64
}

func extractArchive(ctx context.Context, archivePath, destDir, archiveStem string, onProgress func(StageProgress)) (string, error) {
	ext := strings.ToLower(filepath.Ext(archivePath))
	var items []archiveItem
	var totalBytes uint64
	var readEntry func(name string) (io.ReadCloser, error)

	switch ext {
	case ".zip":
		zr, err := zip.OpenReader(archivePath)
		if err != nil {
			return "", err
		}
		defer zr.Close()
		idx := make(map[string]*zip.File, len(zr.File))
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			clean := safeArchivePath(f.Name)
			if clean == "" {
				continue
			}
			items = append(items, archiveItem{name: clean, size: f.UncompressedSize64})
			totalBytes += f.UncompressedSize64
			idx[clean] = f
		}
		readEntry = func(name string) (io.ReadCloser, error) {
			return idx[name].Open()
		}
	case ".7z":
		zr, err := sevenzip.OpenReader(archivePath)
		if err != nil {
			return "", err
		}
		defer zr.Close()
		idx := make(map[string]*sevenzip.File, len(zr.File))
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			clean := safeArchivePath(f.Name)
			if clean == "" {
				continue
			}
			items = append(items, archiveItem{name: clean, size: f.UncompressedSize})
			totalBytes += f.UncompressedSize
			idx[clean] = f
		}
		readEntry = func(name string) (io.ReadCloser, error) {
			return idx[name].Open()
		}
	default:
		return archivePath, nil
	}

	if len(items) == 0 {
		return "", fmt.Errorf("archive is empty")
	}

	var doneBytes uint64
	report := func(idx int, name string) {
		if onProgress == nil {
			return
		}
		frac := -1.0
		detail := fmt.Sprintf("(%d/%d) %s", idx+1, len(items), filepath.Base(name))
		if totalBytes > 0 {
			frac = float64(doneBytes) / float64(totalBytes)
			if frac > 1 {
				frac = 1
			}
			detail = fmt.Sprintf("(%d/%d) %s (%.0f%%)", idx+1, len(items), filepath.Base(name), frac*100)
		}
		onProgress(StageProgress{
			Stage:       2,
			TotalStages: 4,
			Title:       "[2/4] Extracting archive...",
			Detail:      detail,
			Fraction:    frac,
		})
	}

	if len(items) == 1 {
		it := items[0]
		outPath := filepath.Join(destDir, filepath.Base(it.name))
		rc, err := readEntry(it.name)
		if err != nil {
			return "", err
		}
		defer rc.Close()
		err = writeReaderAtomicCtx(ctx, outPath, rc, func(delta uint64) {
			doneBytes += delta
			report(0, it.name)
		})
		if err != nil {
			return "", err
		}
		return outPath, nil
	}

	// Multi-file archive: extract into subfolder and generate .m3u if multi-disc.
	subDir := filepath.Join(destDir, archiveStem)
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		return "", err
	}
	var extracted []string
	var discCandidates []string
	var cueFiles []string
	var chdFiles []string
	for i, it := range items {
		if err := ctx.Err(); err != nil {
			_ = os.RemoveAll(subDir)
			return "", context.Canceled
		}
		report(i, it.name)
		rc, err := readEntry(it.name)
		if err != nil {
			_ = os.RemoveAll(subDir)
			return "", err
		}
		outPath := filepath.Join(subDir, it.name)
		err = writeReaderAtomicCtx(ctx, outPath, rc, func(delta uint64) {
			doneBytes += delta
			report(i, it.name)
		})
		_ = rc.Close()
		if err != nil {
			_ = os.RemoveAll(subDir)
			return "", err
		}
		extracted = append(extracted, outPath)
		lowerExt := strings.ToLower(filepath.Ext(it.name))
		switch lowerExt {
		case ".cue":
			cueFiles = append(cueFiles, it.name)
		case ".chd":
			chdFiles = append(chdFiles, it.name)
		case ".iso", ".pbp", ".cso", ".rvz":
			discCandidates = append(discCandidates, it.name)
		}
	}

	var playlistEntries []string
	switch {
	case len(cueFiles) > 1:
		playlistEntries = cueFiles
	case len(chdFiles) > 1:
		playlistEntries = chdFiles
	case len(discCandidates) > 1:
		playlistEntries = discCandidates
	}

	if len(playlistEntries) > 1 {
		sort.Strings(playlistEntries)
		var lines []string
		for _, p := range playlistEntries {
			lines = append(lines, filepath.ToSlash(filepath.Join(archiveStem, p)))
		}
		m3uPath := filepath.Join(destDir, archiveStem+".m3u")
		if err := rocknix.WriteFileAtomic(m3uPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			return "", err
		}
		return m3uPath, nil
	}

	if len(cueFiles) == 1 {
		return filepath.Join(subDir, cueFiles[0]), nil
	}
	if len(chdFiles) == 1 {
		return filepath.Join(subDir, chdFiles[0]), nil
	}
	sort.Strings(extracted)
	return extracted[0], nil
}

func writeReaderAtomicCtx(ctx context.Context, dst string, r io.Reader, onBytes func(delta uint64)) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	buf := make([]byte, 32*1024)
	var pending uint64
	lastReport := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return context.Canceled
		}
		n, rerr := r.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				_ = os.Remove(tmp)
				return werr
			}
			pending += uint64(n)
			if onBytes != nil && (time.Since(lastReport) > 100*time.Millisecond || rerr == io.EOF) {
				onBytes(pending)
				pending = 0
				lastReport = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return rerr
		}
	}
	if pending > 0 && onBytes != nil {
		onBytes(pending)
	}
	_ = f.Sync()
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func safeArchivePath(name string) string {
	clean := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(name, "\\", "/")))
	if clean == "." || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return ""
	}
	return clean
}

func sanitizeFileName(name string) string {
	base := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if base == "" || base == "." || base == ".." {
		return "rom.bin"
	}
	return base
}

func stemOf(fileName string) string {
	ext := filepath.Ext(fileName)
	return strings.TrimSuffix(fileName, ext)
}

func coverExtension(u string) string {
	clean := strings.Split(u, "?")[0]
	ext := strings.ToLower(filepath.Ext(clean))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp":
		return ext
	default:
		return ".png"
	}
}

func formatBytesDL(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(b)/(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func formatETA(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Seconds())
	if s < 60 {
		return fmt.Sprintf("%ds", s)
	}
	return fmt.Sprintf("%dm%02ds", s/60, s%60)
}

var _ = http.StatusOK
