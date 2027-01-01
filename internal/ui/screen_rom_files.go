package ui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"romm-sync/internal/downloader"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
	"romm-sync/internal/ui/gfx"
)

type romFileModalMode string

const (
	romFileModeDownload   romFileModalMode = "download"
	romFileModePlay       romFileModalMode = "play"
	romFileModeReplace    romFileModalMode = "replace"
	romFileModeDeleteFile romFileModalMode = "delete_file"
)

type romFileChoice struct {
	label       string
	sub         string
	badge       string
	badgeKind   string // "match" | "diff" | "server" | "local" | "all" | "danger" | ""
	fileID      int
	fileName    string
	downloadAll bool
	localPath   string
	isDanger    bool
	isLocalOnly bool
}

type romFileModalState struct {
	mode             romFileModalMode
	rom              store.Rom
	platDir          string
	cursor           int
	scroll           int
	choices          []romFileChoice
	pendingOpts      downloader.RomDownloadOptions
	pendingLaunchReq *syncer.LaunchRequest
	usePlayMode      bool
	deletePath       string
	deleteName       string
	offlineNote      string
}

func (a *App) resolveRomPlatDir(r store.Rom) string {
	plat, _ := a.store.GetPlatformByID(r.PlatformID)
	if r.PlatformDir != "" {
		return r.PlatformDir
	}
	if plat != nil && plat.RocknixDir != "" {
		return plat.RocknixDir
	}
	return rocknix.ResolvePlatformDir(r.PlatformSlug, r.PlatformSlug, a.cfg.PlatformOverrides)
}

// launchOrPickLocalRom checks if multiple local ROM files exist for this game.
// If so, prompts the user to choose which ROM filename to boot (used by Play, Load Save, and Load State).
func (a *App) launchOrPickLocalRom(req syncer.LaunchRequest, usePlayMode bool) {
	rom, err := a.store.GetRom(req.RomID)
	if err != nil || rom == nil {
		if usePlayMode {
			a.launchRomWithPlayMode(req.RomID)
		} else {
			a.mu.Lock()
			rCopy := req
			a.pendingLaunch = &rCopy
			a.dirty = true
			a.mu.Unlock()
		}
		return
	}
	platDir := a.resolveRomPlatDir(*rom)
	lr, _ := a.store.GetLocalRom(rom.ID)
	localFiles := a.dl.ListLocalRomFiles(platDir, *rom, lr)
	if len(localFiles) > 1 {
		rCopy := req
		a.openPlayFilePickerWithReq(*rom, platDir, localFiles, &rCopy, usePlayMode)
		return
	}
	if usePlayMode {
		a.launchRomWithPlayMode(req.RomID)
	} else {
		a.mu.Lock()
		rCopy := req
		a.pendingLaunch = &rCopy
		a.dirty = true
		a.mu.Unlock()
	}
}

// openDownloadFilePickerWithRefresh automatically refreshes this game's ROM file list from RomM
// every time Download / Replace ROM is opened, then shows a unified Local vs Server comparison list.
func (a *App) openDownloadFilePickerWithRefresh(r store.Rom, platDir string) {
	a.runCancellableTask("ROM Files", "Refreshing file list from RomM...", true, func(ctx context.Context, progress func(string, string, float64)) {
		log.Printf("openDownloadFilePickerWithRefresh rom=%d (%s)", r.ID, r.Name)
		refCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		note := ""
		romVal := r
		online, _ := a.mgr.CheckOnline(refCtx)
		if !online {
			note = "Offline: showing cached file list"
		} else {
			fresh, err := a.dl.RefreshRomMetadata(refCtx, r.ID)
			if err != nil {
				log.Printf("RefreshRomMetadata failed rom=%d: %v", r.ID, err)
				note = "Server err: showing cached list (" + err.Error() + ")"
			} else if fresh != nil {
				romVal = *fresh
			}
		}
		lr, _ := a.store.GetLocalRom(romVal.ID)
		lr, localFiles, linked := a.dl.AutoLinkMatchingLocalRom(platDir, romVal, lr)
		if linked && lr != nil {
			romVal.IsLocal = true
			romVal.LocalPath = lr.LocalPath
			romVal.RomStem = lr.RomStem
		}
		a.mu.Lock()
		if a.detail != nil && a.detail.rom != nil && a.detail.rom.ID == romVal.ID {
			rv := romVal
			a.detail.rom = &rv
			a.detail.localFiles = localFiles
		}
		a.mu.Unlock()
		if len(localFiles) == 0 && len(romVal.Files) <= 1 {
			if !online {
				a.showToast("Offline: cannot download", colWarn, 3*time.Second)
				return
			}
			opts := downloader.RomDownloadOptions{}
			if len(romVal.Files) == 1 {
				opts.SelectedFileID = romVal.Files[0].ID
				opts.SelectedFileName = romVal.Files[0].FileName
			}
			// Must run inline inside this cancellable task; calling runRomDownload would collide with a.busy!
			progress("[1/4] Downloading...", romVal.Name, -1)
			a.performRomDownload(ctx, romVal, platDir, opts, progress)
			return
		}
		a.openDownloadFilePicker(romVal, platDir, localFiles, note)
	})
}

func (a *App) openDownloadFilePicker(r store.Rom, platDir string, localFiles []downloader.LocalRomFileInfo, offlineNote string) {
	localByName := map[string]downloader.LocalRomFileInfo{}
	for _, lf := range localFiles {
		localByName[strings.ToLower(lf.FileName)] = lf
	}
	serverSeen := map[string]bool{}
	choices := make([]romFileChoice, 0, len(r.Files)+len(localFiles)+1)

	for _, f := range r.Files {
		fn := filepath.Base(f.FileName)
		key := strings.ToLower(fn)
		serverSeen[key] = true
		lf, hasLocal := localByName[key]
		badge := "SERVER ONLY"
		kind := "server"
		sub := fmt.Sprintf("Server: %s  ·  File #%d", formatBytes(f.FileSizeBytes), f.ID)
		if hasLocal {
			if f.FileSizeBytes > 0 && f.FileSizeBytes != lf.SizeBytes {
				badge = "DIFF SIZE"
				kind = "diff"
				sub = fmt.Sprintf("Server: %s  ·  Local: %s", formatBytes(f.FileSizeBytes), formatBytes(lf.SizeBytes))
			} else {
				badge = "MATCH"
				kind = "match"
				sub = fmt.Sprintf("Local & Server match (%s)", formatBytes(lf.SizeBytes))
			}
		}
		choices = append(choices, romFileChoice{
			label:     fn,
			sub:       sub,
			badge:     badge,
			badgeKind: kind,
			fileID:    f.ID,
			fileName:  f.FileName,
			localPath: lf.Path,
		})
	}

	// If server returned no Files slice (single legacy ROM), show fs_name as the server entry.
	if len(r.Files) == 0 && r.FSName != "" {
		fn := filepath.Base(r.FSName)
		key := strings.ToLower(fn)
		serverSeen[key] = true
		lf, hasLocal := localByName[key]
		badge := "SERVER ONLY"
		kind := "server"
		sub := fmt.Sprintf("Server: %s", formatBytes(r.FSSizeBytes))
		if hasLocal {
			if r.FSSizeBytes > 0 && r.FSSizeBytes != lf.SizeBytes {
				badge = "DIFF SIZE"
				kind = "diff"
				sub = fmt.Sprintf("Server: %s  ·  Local: %s", formatBytes(r.FSSizeBytes), formatBytes(lf.SizeBytes))
			} else {
				badge = "MATCH"
				kind = "match"
				sub = fmt.Sprintf("Local & Server match (%s)", formatBytes(lf.SizeBytes))
			}
		}
		choices = append(choices, romFileChoice{
			label:     fn,
			sub:       sub,
			badge:     badge,
			badgeKind: kind,
			fileName:  r.FSName,
			localPath: lf.Path,
		})
	}

	// Append local-only files no longer present on the server so the user can see & delete them.
	for _, lf := range localFiles {
		if serverSeen[strings.ToLower(lf.FileName)] {
			continue
		}
		choices = append(choices, romFileChoice{
			label:       lf.FileName,
			sub:         fmt.Sprintf("Local: %s  ·  Not on server (X: Delete)", formatBytes(lf.SizeBytes)),
			badge:       "LOCAL ONLY",
			badgeKind:   "local",
			localPath:   lf.Path,
			isLocalOnly: true,
		})
	}

	if len(r.Files) > 1 {
		choices = append(choices, romFileChoice{
			label:       fmt.Sprintf("Download All (%d files as .zip / .m3u)", len(r.Files)),
			sub:         "Best for multi-disc games (Disc 1, Disc 2, ...)",
			badge:       "ALL",
			badgeKind:   "all",
			downloadAll: true,
		})
	}

	a.mu.Lock()
	a.romFileModal = &romFileModalState{
		mode:        romFileModeDownload,
		rom:         r,
		platDir:     platDir,
		choices:     choices,
		offlineNote: offlineNote,
	}
	a.dirty = true
	a.mu.Unlock()
}

func (a *App) beginDownloadWithReplacePrompt(r store.Rom, platDir string, opts downloader.RomDownloadOptions, localFiles []downloader.LocalRomFileInfo) {
	if len(localFiles) == 0 {
		a.runRomDownload(r, platDir, opts)
		return
	}
	targetLabel := opts.SelectedFileName
	if opts.DownloadAll {
		targetLabel = fmt.Sprintf("All %d server files (.zip)", len(r.Files))
	} else if targetLabel == "" {
		targetLabel = r.FSName
	}
	a.romFileModal = &romFileModalState{
		mode:        romFileModeReplace,
		rom:         r,
		platDir:     platDir,
		pendingOpts: opts,
		choices: []romFileChoice{
			{
				label:     "Keep Both Files",
				sub:       "Keep existing file(s) & download " + targetLabel + " (asks which to play)",
				badge:     "SAFE",
				badgeKind: "match",
			},
			{
				label:     "Replace Old File(s)",
				sub:       "Remove previous local ROM file(s) after download succeeds (keeps saves/states)",
				badge:     "REPLACE",
				badgeKind: "danger",
				isDanger:  true,
			},
			{
				label: "Cancel",
				sub:   "Do not download",
			},
		},
	}
	a.markDirty()
}

func (a *App) openPlayFilePicker(r store.Rom, platDir string, localFiles []downloader.LocalRomFileInfo, playAfter bool) {
	var req *syncer.LaunchRequest
	if playAfter {
		req = &syncer.LaunchRequest{RomID: r.ID}
	}
	a.openPlayFilePickerWithReq(r, platDir, localFiles, req, playAfter)
}

func (a *App) openPlayFilePickerWithReq(r store.Rom, platDir string, localFiles []downloader.LocalRomFileInfo, req *syncer.LaunchRequest, usePlayMode bool) {
	choices := make([]romFileChoice, 0, len(localFiles))
	for _, lf := range localFiles {
		badge := "LOCAL"
		kind := "local"
		if lf.IsActive {
			badge = "LAST"
			kind = "match"
		}
		choices = append(choices, romFileChoice{
			label:     lf.FileName,
			sub:       fmt.Sprintf("Size: %s  ·  A: Play with this ROM  ·  X: Delete", formatBytes(lf.SizeBytes)),
			badge:     badge,
			badgeKind: kind,
			localPath: lf.Path,
		})
	}
	a.romFileModal = &romFileModalState{
		mode:             romFileModePlay,
		rom:              r,
		platDir:          platDir,
		choices:          choices,
		pendingLaunchReq: req,
		usePlayMode:      usePlayMode,
	}
	a.markDirty()
}

func (a *App) openDeleteSingleFileConfirm(r store.Rom, platDir, filePath string) {
	name := filepath.Base(filePath)
	a.romFileModal = &romFileModalState{
		mode:       romFileModeDeleteFile,
		rom:        r,
		platDir:    platDir,
		deletePath: filePath,
		deleteName: name,
		choices: []romFileChoice{
			{label: "Cancel", sub: "Keep " + name},
			{label: "Delete " + name, sub: "Free SD space — saves, states & server copy are kept", badge: "DELETE", badgeKind: "danger", isDanger: true},
		},
	}
	a.markDirty()
}

func (a *App) handleRomFileModal(act Action) {
	m := a.romFileModal
	if m == nil {
		return
	}
	visible := 5
	switch act {
	case ActionBack:
		a.romFileModal = nil
		a.markDirty()
	case ActionUp:
		if m.cursor > 0 {
			m.cursor--
			if m.cursor < m.scroll {
				m.scroll = m.cursor
			}
		}
		a.markDirty()
	case ActionDown:
		if m.cursor < len(m.choices)-1 {
			m.cursor++
			if m.cursor >= m.scroll+visible {
				m.scroll = m.cursor - visible + 1
			}
		}
		a.markDirty()
	case ActionX:
		if (m.mode == romFileModePlay || m.mode == romFileModeDownload) && m.cursor >= 0 && m.cursor < len(m.choices) {
			ch := m.choices[m.cursor]
			if ch.localPath != "" {
				a.openDeleteSingleFileConfirm(m.rom, m.platDir, ch.localPath)
			}
		}
	case ActionConfirm:
		if len(m.choices) == 0 {
			a.romFileModal = nil
			return
		}
		ch := m.choices[m.cursor]
		switch m.mode {
		case romFileModeDownload:
			if ch.isLocalOnly {
				if ch.localPath != "" {
					a.openDeleteSingleFileConfirm(m.rom, m.platDir, ch.localPath)
				}
				return
			}
			opts := downloader.RomDownloadOptions{
				SelectedFileID:   ch.fileID,
				SelectedFileName: ch.fileName,
				DownloadAll:      ch.downloadAll,
			}
			lr, _ := a.store.GetLocalRom(m.rom.ID)
			localFiles := a.dl.ListLocalRomFiles(m.platDir, m.rom, lr)
			a.romFileModal = nil
			a.beginDownloadWithReplacePrompt(m.rom, m.platDir, opts, localFiles)
		case romFileModeReplace:
			opts := m.pendingOpts
			r := m.rom
			pdir := m.platDir
			a.romFileModal = nil
			switch m.cursor {
			case 0:
				opts.ReplaceExisting = false
				a.runRomDownload(r, pdir, opts)
			case 1:
				opts.ReplaceExisting = true
				a.runRomDownload(r, pdir, opts)
			default:
				a.markDirty()
			}
		case romFileModePlay:
			r := m.rom
			pdir := m.platDir
			req := m.pendingLaunchReq
			usePlayMode := m.usePlayMode
			a.romFileModal = nil
			if ch.localPath != "" {
				if err := a.dl.SetActiveLocalRomFile(r.ID, pdir, ch.localPath); err != nil {
					log.Printf("SetActiveLocalRomFile failed rom=%d path=%s: %v", r.ID, ch.localPath, err)
					a.showToast("Failed to select file: "+err.Error(), colDanger, 3*time.Second)
					return
				}
				if usePlayMode || req == nil {
					a.launchRomWithPlayMode(r.ID)
				} else {
					a.mu.Lock()
					rCopy := *req
					a.pendingLaunch = &rCopy
					a.dirty = true
					a.mu.Unlock()
				}
			}
		case romFileModeDeleteFile:
			r := m.rom
			pdir := m.platDir
			dp := m.deletePath
			dn := m.deleteName
			a.romFileModal = nil
			if m.cursor == 1 && dp != "" {
				if err := a.dl.DeleteSingleLocalRomFile(r.ID, pdir, dp); err != nil {
					log.Printf("DeleteSingleLocalRomFile failed rom=%d path=%s: %v", r.ID, dp, err)
					a.showToast("Delete failed: "+err.Error(), colDanger, 3*time.Second)
				} else {
					a.showToast("Deleted "+dn+" (saves kept)", colSuccess, 3*time.Second)
				}
				a.openDetail(r.ID, false)
			} else {
				a.markDirty()
			}
		}
	}
}

func (a *App) runRomDownload(r store.Rom, platDir string, opts downloader.RomDownloadOptions) {
	a.runCancellableTask("[1/4] Downloading...", r.Name, true, func(ctx context.Context, progress func(string, string, float64)) {
		a.performRomDownload(ctx, r, platDir, opts, progress)
	})
}

func (a *App) performRomDownload(ctx context.Context, r store.Rom, platDir string, opts downloader.RomDownloadOptions, progress func(string, string, float64)) {
	online, _ := a.mgr.CheckOnline(ctx)
	if !online {
		a.showToast("Offline: cannot download", colWarn, 3*time.Second)
		return
	}
	res, err := a.dl.DownloadRomWithOptions(ctx, r, platDir, opts, func(sp downloader.StageProgress) {
		progress(sp.Title, sp.Detail, sp.Fraction)
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			log.Printf("DownloadRom cancelled rom=%d (%s)", r.ID, r.Name)
			a.showToast("Download cancelled", colWarn, 3*time.Second)
			return
		}
		log.Printf("DownloadRom failed rom=%d (%s) file=%q id=%d all=%v: %v", r.ID, r.Name, opts.SelectedFileName, opts.SelectedFileID, opts.DownloadAll, err)
		a.showToast("Download failed: "+err.Error(), colDanger, 5*time.Second)
		return
	}
	log.Printf("DownloadRom ok rom=%d (%s) path=%q bytes=%d", r.ID, r.Name, res.LocalPath, res.Bytes)
	if a.cfg.AutoSyncOnPlay {
		progress("[4/4] Syncing saves & states...", r.Name, -1)
		_ = a.mgr.SyncRom(ctx, r.ID)
	}
	a.openDetail(r.ID, false)
	a.showToast("Downloaded: "+filepath.Base(res.LocalPath), colSuccess, 3*time.Second)
}

func (a *App) renderRomFileModal(c *gfx.Canvas) {
	m := a.romFileModal
	if m == nil {
		return
	}
	c.FillRect(0, 0, c.W, c.H, colOverlay)
	visible := minInt(5, len(m.choices))
	mw := minInt(600, c.W-24)
	mh := 102 + visible*44 + 34
	mx := (c.W - mw) / 2
	my := (c.H - mh) / 2
	c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
	c.StrokeRoundRect(mx, my, mw, mh, 12, colAccent)

	title := "ROM Files"
	subtitle := m.rom.Name
	legend := "A: Select  B: Cancel"
	switch m.mode {
	case romFileModeDownload:
		title = "ROM Files: Local vs Server"
		if m.offlineNote != "" {
			subtitle = m.offlineNote
		} else {
			subtitle = fmt.Sprintf("%s  ·  Refreshed from RomM", m.rom.Name)
		}
		legend = "A: Download  X: Delete Local  B: Cancel"
	case romFileModePlay:
		title = fmt.Sprintf("Choose ROM File to Play (%d)", len(m.choices))
		legend = "A: Play  X: Delete File  B: Cancel"
	case romFileModeReplace:
		title = "Existing Local File Found"
		subtitle = "Keep both files or replace previous ROM file(s)?"
		legend = "A: Confirm  B: Cancel"
	case romFileModeDeleteFile:
		title = "Delete Local ROM File?"
		subtitle = "Saves (.srm/.mcd), save states & server copy are kept."
		legend = "A: Confirm  B: Cancel"
	}

	c.DrawTextClipped(mx+18, my+28, mw-36, title, 16, true, colText)
	subCol := colMuted
	if m.offlineNote != "" && m.mode == romFileModeDownload {
		subCol = colWarn
	}
	c.DrawTextClipped(mx+18, my+48, mw-36, subtitle, 10.5, false, subCol)

	start := m.scroll
	end := minInt(len(m.choices), start+visible)
	for i := start; i < end; i++ {
		ch := m.choices[i]
		ry := my + 64 + (i-start)*44
		bg := colCard
		if i == m.cursor {
			bg = colCardSel
		}
		c.FillRoundRect(mx+14, ry, mw-28, 39, 7, bg)
		if i == m.cursor {
			borderCol := colAccent
			if ch.isDanger {
				borderCol = colDanger
			}
			c.StrokeRoundRect(mx+14, ry, mw-28, 39, 7, borderCol)
		}
		labelCol := colText
		if ch.isDanger {
			labelCol = colDanger
		}
		maxLabelW := mw - 60
		if ch.badge != "" {
			bbg := colCardSel
			bfg := colMuted
			switch ch.badgeKind {
			case "match":
				bbg = colSuccess
				bfg = colPanel
			case "diff":
				bbg = colWarn
				bfg = colPanel
			case "server", "all":
				bbg = colAccent
				bfg = colPanel
			case "danger":
				bbg = colDanger
				bfg = colText
			case "local":
				bbg = colCardSel
				bfg = colText
			}
			bw := int(a.fonts.MeasureWidth(ch.badge, 9.5, true)) + 16
			pw := c.DrawPill(mx+mw-22-bw, ry+10, ch.badge, bbg, bfg, 9.5)
			maxLabelW = mw - 54 - pw
		}
		c.DrawTextClipped(mx+26, ry+17, maxLabelW, ch.label, 12.5, true, labelCol)
		c.DrawTextClipped(mx+26, ry+32, mw-52, ch.sub, 10, false, colMuted)
	}
	c.DrawTextClipped(mx+18, my+mh-14, mw-36, legend, 10.5, false, colMuted)
}
