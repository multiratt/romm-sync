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
	"romm-sync/internal/store"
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
	badgeIsOK   bool
	fileID      int
	fileName    string
	downloadAll bool
	localPath   string
	isDanger    bool
}

type romFileModalState struct {
	mode        romFileModalMode
	rom         store.Rom
	platDir     string
	cursor      int
	scroll      int
	choices     []romFileChoice
	pendingOpts downloader.RomDownloadOptions
	deletePath  string
	deleteName  string
}

func (a *App) openDownloadFilePicker(r store.Rom, platDir string, localFiles []downloader.LocalRomFileInfo) {
	if len(r.Files) <= 1 {
		opts := downloader.RomDownloadOptions{}
		if len(r.Files) == 1 {
			opts.SelectedFileID = r.Files[0].ID
			opts.SelectedFileName = r.Files[0].FileName
		}
		a.beginDownloadWithReplacePrompt(r, platDir, opts, localFiles)
		return
	}

	localByName := map[string]bool{}
	for _, lf := range localFiles {
		localByName[strings.ToLower(lf.FileName)] = true
	}

	choices := make([]romFileChoice, 0, len(r.Files)+1)
	for _, f := range r.Files {
		fn := filepath.Base(f.FileName)
		isLoc := localByName[strings.ToLower(fn)]
		badge := "SERVER"
		if isLoc {
			badge = "LOCAL"
		}
		choices = append(choices, romFileChoice{
			label:     fn,
			sub:       fmt.Sprintf("Size: %s  ·  File #%d", formatBytes(f.FileSizeBytes), f.ID),
			badge:     badge,
			badgeIsOK: isLoc,
			fileID:    f.ID,
			fileName:  f.FileName,
		})
	}
	choices = append(choices, romFileChoice{
		label:       fmt.Sprintf("Download All (%d files as .zip / .m3u)", len(r.Files)),
		sub:         "Best for multi-disc games (Disc 1, Disc 2, ...)",
		badge:       "ALL",
		downloadAll: true,
	})

	a.romFileModal = &romFileModalState{
		mode:    romFileModeDownload,
		rom:     r,
		platDir: platDir,
		choices: choices,
	}
	a.markDirty()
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
				label: "Keep Both Files",
				sub:   "Download " + targetLabel + " alongside existing file(s) — ask which to play",
				badge: "SAFE",
				badgeIsOK: true,
			},
			{
				label:    "Replace Old File(s)",
				sub:      "Remove previous local ROM file(s) after download succeeds (keeps saves/states)",
				badge:    "REPLACE",
				isDanger: true,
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
	choices := make([]romFileChoice, 0, len(localFiles))
	for _, lf := range localFiles {
		badge := "FILE"
		if lf.IsActive {
			badge = "LAST"
		}
		sub := fmt.Sprintf("Size: %s", formatBytes(lf.SizeBytes))
		if playAfter {
			sub += "  ·  A: Play  ·  X: Delete File"
		} else {
			sub += "  ·  A: Set Active & Play  ·  X: Delete File"
		}
		choices = append(choices, romFileChoice{
			label:     lf.FileName,
			sub:       sub,
			badge:     badge,
			badgeIsOK: lf.IsActive,
			localPath: lf.Path,
		})
	}
	a.romFileModal = &romFileModalState{
		mode:    romFileModePlay,
		rom:     r,
		platDir: platDir,
		choices: choices,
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
			{label: "Delete " + name, sub: "Free SD space — saves, states & server copy are kept", isDanger: true},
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
	case ActionY:
		if m.mode == romFileModeDownload {
			romID := m.rom.ID
			a.romFileModal = nil
			a.refreshRomFiles(romID, true)
		}
	case ActionX:
		if m.mode == romFileModePlay && m.cursor >= 0 && m.cursor < len(m.choices) {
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
			a.romFileModal = nil
			if ch.localPath != "" {
				if err := a.dl.SetActiveLocalRomFile(r.ID, pdir, ch.localPath); err != nil {
					log.Printf("SetActiveLocalRomFile failed rom=%d path=%s: %v", r.ID, ch.localPath, err)
					a.showToast("Failed to select file: "+err.Error(), colDanger, 3*time.Second)
					return
				}
				a.launchRomWithPlayMode(r.ID)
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

func (a *App) refreshRomFiles(romID int, reopenPicker bool) {
	a.runTask("Refresh ROM Files", "Fetching latest file list from RomM...", func(progress func(string, float64)) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		online, _ := a.mgr.CheckOnline(ctx)
		if !online {
			a.showToast("Offline: cannot refresh ROM files", colWarn, 3*time.Second)
			return
		}
		fresh, err := a.dl.RefreshRomMetadata(ctx, romID)
		if err != nil {
			log.Printf("RefreshRomMetadata failed rom=%d: %v", romID, err)
			a.showToast("Refresh failed: "+err.Error(), colDanger, 4*time.Second)
			return
		}
		a.openDetail(romID, false)
		count := len(fresh.Files)
		if count == 0 && fresh.FSName != "" {
			count = 1
		}
		a.showToast(fmt.Sprintf("Updated: %d file(s) on server", count), colSuccess, 3*time.Second)
		if reopenPicker && a.detail != nil && a.detail.rom != nil {
			a.openDownloadFilePicker(*a.detail.rom, a.detail.platDir, a.detail.localFiles)
		}
	})
}

func (a *App) runRomDownload(r store.Rom, platDir string, opts downloader.RomDownloadOptions) {
	a.runCancellableTask("[1/4] Downloading...", r.Name, true, func(ctx context.Context, progress func(string, string, float64)) {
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
	})
}

func (a *App) renderRomFileModal(c *gfx.Canvas) {
	m := a.romFileModal
	if m == nil {
		return
	}
	c.FillRect(0, 0, c.W, c.H, colOverlay)
	visible := minInt(5, len(m.choices))
	mw := minInt(580, c.W-32)
	mh := 98 + visible*44 + 34
	mx := (c.W - mw) / 2
	my := (c.H - mh) / 2
	c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
	c.StrokeRoundRect(mx, my, mw, mh, 12, colAccent)

	title := "ROM Files"
	subtitle := m.rom.Name
	legend := "A: Select  B: Cancel"
	switch m.mode {
	case romFileModeDownload:
		title = fmt.Sprintf("Choose ROM File (%d)", len(m.rom.Files))
		legend = "A: Download  Y: Refresh  B: Cancel"
	case romFileModePlay:
		title = fmt.Sprintf("Choose File to Play (%d)", len(m.choices))
		legend = "A: Play  X: Delete File  B: Cancel"
	case romFileModeReplace:
		title = "Existing Local File Found"
		subtitle = "How should we handle existing ROM file(s) for " + m.rom.Name + "?"
		legend = "A: Confirm  B: Cancel"
	case romFileModeDeleteFile:
		title = "Delete Local ROM File?"
		subtitle = "Saves (.srm/.mcd), save states & server copy will NOT be deleted."
		legend = "A: Confirm  B: Cancel"
	}

	c.DrawTextClipped(mx+18, my+28, mw-36, title, 16, true, colText)
	c.DrawTextClipped(mx+18, my+48, mw-36, subtitle, 11, false, colMuted)

	start := m.scroll
	end := minInt(len(m.choices), start+visible)
	for i := start; i < end; i++ {
		ch := m.choices[i]
		ry := my + 62 + (i-start)*44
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
		maxLabelW := mw - 64
		if ch.badge != "" {
			bbg := colCardSel
			bfg := colMuted
			if ch.badgeIsOK {
				bbg = colSuccess
				bfg = colPanel
			} else if ch.isDanger {
				bbg = colDanger
				bfg = colText
			} else if ch.badge == "ALL" {
				bbg = colAccent
				bfg = colPanel
			}
			pw := c.DrawPill(mx+mw-24-66, ry+10, ch.badge, bbg, bfg, 9.5)
			maxLabelW = mw - 56 - pw
		}
		c.DrawTextClipped(mx+26, ry+17, maxLabelW, ch.label, 12.5, true, labelCol)
		c.DrawTextClipped(mx+26, ry+32, mw-52, ch.sub, 10, false, colMuted)
	}
	c.DrawTextClipped(mx+18, my+mh-14, mw-36, legend, 10.5, false, colMuted)
}
