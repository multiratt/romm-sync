package downloader

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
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

func (d *Downloader) DownloadRom(ctx context.Context, r store.Rom, platformDir string, onProgress func(StageProgress)) (*Result, error) {
	platDir := d.opts.Paths.PlatformRomDir(platformDir)
	if err := os.MkdirAll(platDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir %s: %w", platDir, err)
	}

	if r.FSSizeBytes > 0 {
		if free, err := FreeDiskBytes(platDir); err == nil {
			need := uint64(r.FSSizeBytes)
			if d.opts.ExtractArchives && !rocknix.KeepArchive(platformDir) {
				need = need * 2
			}
			if free < need {
				return nil, fmt.Errorf("insufficient disk space: need ~%d MB, have %d MB", need/(1024*1024)+1, free/(1024*1024))
			}
		}
	}

	// Best-effort refresh latest server ROM metadata before downloading so renamed/re-scanned
	// filenames or multi-file lists don't trigger stale HTTP 404 errors.
	if onProgress != nil {
		onProgress(StageProgress{Stage: 1, TotalStages: 4, Title: "[1/4] Checking server file...", Detail: r.Name, Fraction: 0})
	}
	gctx, gcancel := context.WithTimeout(ctx, 10*time.Second)
	fresh, fErr := d.client.GetRom(gctx, r.ID)
	gcancel()
	if fErr == nil && fresh != nil {
		if n := fresh.EffectiveName(); n != "" {
			r.Name = n
		}
		if fresh.FSName != "" {
			r.FSName = fresh.FSName
		}
		if fresh.FSNameNoExt != "" {
			r.FSNameNoExt = fresh.FSNameNoExt
		}
		if fresh.FSSizeBytes > 0 {
			r.FSSizeBytes = fresh.FSSizeBytes
		}
		if cov := fresh.BestCover(); cov != "" {
			r.CoverURL = cov
		}
		r.MultiFile = fresh.HasMultipleFiles
		if len(fresh.Files) > 0 {
			files := make([]store.RomFileInfo, 0, len(fresh.Files))
			for _, f := range fresh.Files {
				files = append(files, store.RomFileInfo{
					ID:            f.ID,
					FileName:      f.FileName,
					FilePath:      f.FilePath,
					FileSizeBytes: f.FileSizeBytes,
				})
			}
			r.Files = files
		}
		if d.store != nil {
			_ = d.store.UpsertRoms([]store.Rom{r})
		}
	} else if romm.IsNotFound(fErr) && strings.Contains(fErr.Error(), "{") {
		return nil, fmt.Errorf("ROM #%d (%s) no longer exists on RomM server — tap Sync to refresh your library", r.ID, r.Name)
	}

	fileName := r.FSName
	if fileName == "" && len(r.Files) > 0 {
		fileName = r.Files[0].FileName
	}
	if fileName == "" {
		return nil, fmt.Errorf("rom %d has no filename", r.ID)
	}

	var fileIDs []int
	downloadName := fileName
	if r.MultiFile && len(r.Files) > 1 {
		for _, f := range r.Files {
			if f.ID > 0 {
				fileIDs = append(fileIDs, f.ID)
			}
		}
		if !strings.HasSuffix(strings.ToLower(downloadName), ".zip") {
			downloadName = r.FSNameNoExt + ".zip"
		}
	}

	destPath := filepath.Join(platDir, sanitizeFileName(downloadName))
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
		altName := r.Files[0].FileName
		var altIDs []int
		for _, f := range r.Files {
			if f.ID > 0 {
				altIDs = append(altIDs, f.ID)
			}
		}
		if altName != "" && (altName != downloadName || len(altIDs) != len(fileIDs)) {
			downloadName = altName
			destPath = filepath.Join(platDir, sanitizeFileName(downloadName))
			n, err = d.client.DownloadRom(ctx, r.ID, downloadName, altIDs, destPath, progressCB)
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

	if err := d.store.UpsertLocalRom(store.LocalRom{
		RomID:       r.ID,
		PlatformDir: platformDir,
		LocalPath:   finalPath,
		RomStem:     romStem,
	}); err != nil {
		return nil, err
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
