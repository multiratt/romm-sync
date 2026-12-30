package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"romm-sync/internal/downloader"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
	"romm-sync/internal/ui/gfx"
)

type detailAction struct {
	id    string
	label string
	sub   string
}

type detailState struct {
	rom        *store.Rom
	platDir    string
	localFiles []downloader.LocalRomFileInfo
	core       string
	coreList   []string
	actions    []detailAction
	cursor     int
	scroll     int
	saveCount  int
	stateCnt   int
	syncStatus *syncer.RomSyncStatus
	checking   bool
}

func (a *App) playActionLabel(prefix string) string {
	switch a.cfg.PlayButtonMode {
	case "latest_state_all":
		return prefix + " (Latest State)"
	case "latest_state_local":
		return prefix + " (Local State)"
	default:
		return prefix + " (Sync Save)"
	}
}

func (a *App) launchRomWithPlayMode(romID int) {
	switch a.cfg.PlayButtonMode {
	case "latest_state_all", "latest_state_local":
		localOnly := a.cfg.PlayButtonMode == "latest_state_local"
		a.runTask("Preparing Game", "Finding latest save state...", func(progress func(string, float64)) {
			latest, _ := a.mgr.ResolveLatestStateForPlay(context.Background(), romID, localOnly)
			if latest == nil {
				a.showToast("No state yet — starting from game save", colMuted, 2*time.Second)
			}
			a.mu.Lock()
			a.pendingLaunch = &syncer.LaunchRequest{RomID: romID, LoadState: latest}
			a.dirty = true
			a.mu.Unlock()
		})
	default:
		a.pendingLaunch = &syncer.LaunchRequest{RomID: romID}
	}
}

func (a *App) openDetail(romID int, push bool) {
	rom, err := a.store.GetRom(romID)
	if err != nil || rom == nil {
		a.showToast("Game not found", colDanger, 2*time.Second)
		return
	}
	plat, _ := a.store.GetPlatformByID(rom.PlatformID)
	platDir := rom.PlatformDir
	if platDir == "" {
		if plat != nil && plat.RocknixDir != "" {
			platDir = plat.RocknixDir
		} else {
			platDir = rocknix.ResolvePlatformDir(rom.PlatformSlug, rom.PlatformSlug, a.cfg.PlatformOverrides)
		}
	}
	romFile := ""
	if rom.LocalPath != "" {
		romFile = filepath.Base(rom.LocalPath)
	}
	core := a.mgr.ActiveCoreFor(platDir, romFile, rom.CoreOverride)
	coreList := a.mgr.AvailableCores(platDir)

	var saveCnt, stateCnt int
	if rom.IsLocal {
		paths := a.mgr.Paths()
		saveCnt = len(syncer.ScanLocalSaves(paths.PlatformRomDir(platDir), rom.RomStem))
		stateCnt = len(syncer.ScanLocalStates(paths.PlatformSaveStatesDir(platDir), rom.RomStem))
	}

	lr, _ := a.store.GetLocalRom(rom.ID)
	localFiles := a.dl.ListLocalRomFiles(platDir, *rom, lr)

	var acts []detailAction
	if rom.IsLocal {
		menuBtn := rocknix.DetectMenuButtonLabel(uint16(a.cfg.CustomMenuKeycode))
		playLabel := a.playActionLabel("Play")
		playSub := "Boot with synced game save · Press " + menuBtn + " for menu"
		switch a.cfg.PlayButtonMode {
		case "latest_state_all":
			playSub = "Resume newest state (Local & Server) · Press " + menuBtn + " for menu"
		case "latest_state_local":
			playSub = "Resume newest state on this device · Press " + menuBtn + " for menu"
		}
		if len(localFiles) > 1 {
			playSub = fmt.Sprintf("%d local files — asks which file to play", len(localFiles))
		}
		acts = append(acts, detailAction{id: "play", label: playLabel, sub: playSub})
		if len(localFiles) > 1 {
			acts = append(acts, detailAction{id: "local_files", label: fmt.Sprintf("Manage Local Files (%d)", len(localFiles)), sub: "Pick file to play or delete individual ROM files (keeps saves)"})
		}
		acts = append(acts, detailAction{id: "saves", label: "Manage Saves & States", sub: "Load & Play saves or states, view previews, delete, or duplicate"})
		acts = append(acts, detailAction{id: "sync", label: "Sync This Game Now", sub: "Upload/download battery saves & save states"})
		dlLabel := "Download / Replace ROM File"
		dlSub := "Fetch latest file from RomM server (asks replace or keep both)"
		if len(rom.Files) > 1 {
			dlLabel = fmt.Sprintf("Choose ROM File (%d)", len(rom.Files))
			dlSub = "Pick a specific ROM file or download all (multi-disc)"
		}
		acts = append(acts, detailAction{id: "download", label: dlLabel, sub: dlSub})
		acts = append(acts, detailAction{id: "refresh_files", label: "Refresh ROM Files", sub: "Re-fetch this game's file list from RomM server (Y)"})
		acts = append(acts, detailAction{id: "core", label: fmt.Sprintf("Core: %s", core), sub: "Press A to cycle available RetroArch cores"})
		acts = append(acts, detailAction{id: "bios", label: "Download Missing BIOS", sub: "Fetch platform firmware into /storage/roms/bios"})
		acts = append(acts, detailAction{id: "delete", label: "Delete from Device (Keep on Server)", sub: "Free SD space — RomM server copy is never deleted"})
	} else {
		dlLabel := "Download Game"
		dlSub := "Save locally for offline play + fetch cover art"
		if len(rom.Files) > 1 {
			dlLabel = fmt.Sprintf("Choose ROM File (%d)", len(rom.Files))
			dlSub = "Multiple files on server — choose one or download all"
		}
		acts = append(acts, detailAction{id: "download", label: dlLabel, sub: dlSub})
		acts = append(acts, detailAction{id: "refresh_files", label: "Refresh ROM Files", sub: "Re-fetch this game's file list from RomM server (Y)"})
		acts = append(acts, detailAction{id: "bios", label: "Download Missing BIOS", sub: "Fetch platform firmware into /storage/roms/bios"})
	}

	cur := a.detail.cursor
	if cur >= len(acts) {
		cur = 0
	}
	d := &detailState{
		rom:        rom,
		platDir:    platDir,
		localFiles: localFiles,
		core:      core,
		coreList:  coreList,
		actions:   acts,
		cursor:    cur,
		saveCount: saveCnt,
		stateCnt:  stateCnt,
	}
	a.detail = d
	if push {
		a.pushScreen(ScreenDetail)
	}
	a.ensureCoverAsync(*rom)
	if rom.IsLocal {
		d.checking = true
		go func(targetID int) {
			st := a.mgr.InspectRomStatus(context.Background(), targetID, a.mgr.IsOnline())
			a.mu.Lock()
			if a.detail == d {
				d.syncStatus = &st
				d.checking = false
				a.dirty = true
			}
			a.mu.Unlock()
		}(rom.ID)
	}
	a.markDirty()
}

func (a *App) detailVisibleRows() int {
	return maxInt(3, (a.canvas.H-236)/42)
}

func (a *App) handleDetail(act Action) {
	d := a.detail
	visible := a.detailVisibleRows()
	switch act {
	case ActionBack:
		a.popScreen()
	case ActionUp:
		if d.cursor > 0 {
			d.cursor--
			if d.cursor < d.scroll {
				d.scroll = d.cursor
			}
			if d.cursor >= d.scroll+visible {
				d.scroll = d.cursor - visible + 1
			}
		}
	case ActionDown:
		if d.cursor < len(d.actions)-1 {
			d.cursor++
			if d.cursor >= d.scroll+visible {
				d.scroll = d.cursor - visible + 1
			}
			if d.cursor < d.scroll {
				d.scroll = d.cursor
			}
		}
	case ActionX:
		if d.rom != nil && d.rom.IsLocal {
			a.syncSingleGame(d.rom.ID)
		}
	case ActionY:
		if d.rom != nil {
			a.refreshRomFiles(d.rom.ID, false)
		}
	case ActionConfirm:
		if len(d.actions) == 0 {
			return
		}
		a.execDetailAction(d.actions[d.cursor].id)
	}
}

func (a *App) execDetailAction(id string) {
	d := a.detail
	if d.rom == nil {
		return
	}
	r := *d.rom
	switch id {
	case "play":
		if len(d.localFiles) > 1 {
			a.openPlayFilePicker(r, d.platDir, d.localFiles, true)
			return
		}
		a.launchRomWithPlayMode(r.ID)
	case "local_files":
		a.openPlayFilePicker(r, d.platDir, d.localFiles, false)
	case "refresh_files":
		a.refreshRomFiles(r.ID, false)
	case "states":
		a.openStates(r, d.platDir, d.core)
	case "saves":
		a.openSaves(r)
	case "sync":
		a.syncSingleGame(r.ID)
	case "core":
		if len(d.coreList) <= 1 {
			a.showToast("Only one core available", colMuted, 2*time.Second)
			return
		}
		idx := 0
		for i, c := range d.coreList {
			if c == d.core {
				idx = (i + 1) % len(d.coreList)
				break
			}
		}
		next := d.coreList[idx]
		_ = a.store.SetRomCoreOverride(r.ID, next)
		a.openDetail(r.ID, false)
		a.showToast("Core set to "+next, colAccent, 2*time.Second)
	case "download":
		a.openDownloadFilePicker(r, d.platDir, d.localFiles)
	case "bios":
		a.runCancellableTask("BIOS Download", "Checking platform firmware...", true, func(ctx context.Context, progress func(string, string, float64)) {
			n, err := a.dl.DownloadMissingBIOS(ctx, r.PlatformID, func(name string, done, total int) {
				frac := -1.0
				if total > 0 {
					frac = float64(done) / float64(total)
				}
				progress("BIOS Download", name, frac)
			})
			if err != nil {
				if errors.Is(err, context.Canceled) {
					a.showToast("BIOS download cancelled", colWarn, 3*time.Second)
					return
				}
				a.showToast("BIOS error: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast(fmt.Sprintf("Downloaded %d BIOS file(s)", n), colSuccess, 3*time.Second)
		})
	case "delete":
		a.openDeleteRomModal(r)
	}
}

func (a *App) syncSingleGame(romID int) {
	a.runTask("Syncing Game", "Contacting RomM...", func(progress func(string, float64)) {
		ctx := context.Background()
		online, _ := a.mgr.CheckOnline(ctx)
		if !online {
			a.showToast("Offline: changes queued", colWarn, 3*time.Second)
			return
		}
		res := a.mgr.SyncRom(ctx, romID)
		a.refreshPendingCount()
		a.openDetail(romID, false)
		switch {
		case len(res.Conflicts) > 0:
			a.showToast(fmt.Sprintf("%d conflict(s) - press Start on Home", len(res.Conflicts)), colWarn, 4*time.Second)
		case len(res.Errors) > 0:
			a.showToast("Sync error: "+res.Errors[0], colDanger, 4*time.Second)
		default:
			a.showToast(fmt.Sprintf("Synced: ↑%d ↓%d", res.Uploaded, res.Downloaded), colSuccess, 3*time.Second)
		}
	})
}

func (a *App) renderDetail(c *gfx.Canvas) {
	d := a.detail
	if d.rom == nil {
		return
	}
	r := d.rom
	a.drawHeader(r.Name)

	// Top info card
	cardH := 130
	c.FillRoundRect(16, 56, c.W-32, cardH, 10, colPanel)
	c.StrokeRoundRect(16, 56, c.W-32, cardH, 10, colBorder)
	coverSize := 110
	if img := a.cachedImage(a.getLocalCoverPath(r.ID, r.LocalCoverPath)); img != nil {
		c.BlitImageFit(img, 26, 66, coverSize, coverSize)
	} else {
		c.FillRoundRect(26, 66, coverSize, coverSize, 8, colCard)
		label := "NO ART"
		if a.mgr.IsOnline() && r.CoverURL != "" {
			label = "LOADING"
		}
		tw := a.fonts.MeasureWidth(label, 11.5, true)
		c.DrawText(26+(coverSize-tw)/2, 66+coverSize/2+4, label, 11.5, true, colMuted)
	}
	tx := 150
	twMax := c.W - tx - 28
	c.DrawTextClipped(tx, 80, twMax, r.Name, 18, true, colText)
	c.DrawTextClipped(tx, 101, twMax, fmt.Sprintf("Platform: %s (%s)  |  Size: %s  |  Core: %s", r.PlatformSlug, d.platDir, formatBytes(r.FSSizeBytes), d.core), 11, false, colMuted)

	if r.IsLocal {
		if d.syncStatus != nil {
			ss := d.syncStatus
			joinParts := func(parts ...string) string {
				var out []string
				for _, p := range parts {
					if p = strings.TrimSpace(p); p != "" {
						out = append(out, p)
					}
				}
				return strings.Join(out, " · ")
			}

			bg, fg := badgeColors(ss.SaveBadge)
			pw := c.DrawPill(tx, 112, "SAVE: "+syncer.ShortBadgeLabel(ss.SaveBadge), bg, fg, 10)
			useServerSave := ss.SaveBadge == syncer.BadgeSynced || ss.SaveBadge == syncer.BadgeServerOnly || ss.SaveBadge == syncer.BadgeServerNewer
			saveSummary := ""
			if useServerSave && !ss.ServerSaveTime.IsZero() {
				saveSummary = joinParts(ss.ServerSaveName, ss.ServerSaveTime.Local().Format("2006-01-02 15:04"), ss.LatestSaveDevice)
			} else if !ss.LocalSaveTime.IsZero() {
				saveSummary = joinParts(ss.LocalSaveName, ss.LocalSaveTime.Local().Format("2006-01-02 15:04"), ss.LocalDeviceName)
			} else if !ss.ServerSaveTime.IsZero() {
				saveSummary = joinParts(ss.ServerSaveName, ss.ServerSaveTime.Local().Format("2006-01-02 15:04"), ss.LatestSaveDevice)
			}
			if saveSummary != "" {
				c.DrawTextClipped(tx+pw+10, 125, twMax-pw-12, saveSummary, 10.5, false, colMuted)
			}

			sbg, sfg := badgeColors(ss.StateBadge)
			spw := c.DrawPill(tx, 140, "STATE: "+syncer.ShortBadgeLabel(ss.StateBadge), sbg, sfg, 10)
			useServerState := ss.StateBadge == syncer.BadgeSynced || ss.StateBadge == syncer.BadgeServerOnly || ss.StateBadge == syncer.BadgeServerNewer
			stateSummary := ""
			if useServerState && !ss.ServerLatestStateTime.IsZero() {
				stateSummary = joinParts(ss.ServerLatestStateLabel, ss.ServerLatestStateTime.Local().Format("2006-01-02 15:04"), ss.ServerLatestStateDevice)
			} else if !ss.LocalLatestStateTime.IsZero() {
				stateSummary = joinParts(ss.LocalLatestStateLabel, ss.LocalLatestStateTime.Local().Format("2006-01-02 15:04"), ss.LocalDeviceName)
			} else if !ss.ServerLatestStateTime.IsZero() {
				stateSummary = joinParts(ss.ServerLatestStateLabel, ss.ServerLatestStateTime.Local().Format("2006-01-02 15:04"), ss.ServerLatestStateDevice)
			}
			if stateSummary != "" {
				c.DrawTextClipped(tx+spw+10, 153, twMax-spw-12, stateSummary, 10.5, false, colMuted)
			}

			// Show warning only on actual conflict or sync error (Active save slot line removed).
			if ss.SaveBadge == syncer.BadgeConflict && ss.SaveReason != "" {
				c.DrawTextClipped(tx, 177, twMax, ss.SaveReason, 10.5, false, colDanger)
			} else if ss.StateBadge == syncer.BadgeConflict && ss.StateReason != "" {
				c.DrawTextClipped(tx, 177, twMax, ss.StateReason, 10.5, false, colDanger)
			} else if strings.HasPrefix(ss.SaveReason, "Retry failed:") || strings.HasPrefix(ss.SaveReason, "Last error:") {
				c.DrawTextClipped(tx, 177, twMax, ss.SaveReason, 10.5, false, colWarn)
			} else if strings.HasPrefix(ss.StateReason, "Retry failed:") || strings.HasPrefix(ss.StateReason, "Last error:") {
				c.DrawTextClipped(tx, 177, twMax, ss.StateReason, 10.5, false, colWarn)
			}
		} else {
			txt := fmt.Sprintf("Local Saves: %d   Local States: %d", d.saveCount, d.stateCnt)
			if d.checking {
				txt += "   (checking server...)"
			}
			c.DrawTextClipped(tx, 128, twMax, txt, 12, true, colAccent)
			c.DrawTextClipped(tx, 150, twMax, "Downloaded - Ready for offline play", 11.5, true, colSuccess)
		}
	} else {
		c.DrawTextClipped(tx, 130, twMax, "Not downloaded yet — select Download Game", 12, false, colWarn)
	}

	// Actions list
	visible := a.detailVisibleRows()
	start := d.scroll
	end := minInt(len(d.actions), start+visible)
	for i := start; i < end; i++ {
		act := d.actions[i]
		y := 198 + (i-start)*42
		if y+38 > c.H-38 {
			break
		}
		sel := i == d.cursor
		bg := colCard
		if sel {
			bg = colCardSel
		}
		c.FillRoundRect(16, y, c.W-32, 38, 7, bg)
		if sel {
			c.StrokeRoundRect(16, y, c.W-32, 38, 7, colAccent)
		}
		c.DrawTextClipped(30, y+17, c.W-60, act.label, 14, true, colText)
		c.DrawTextClipped(30, y+32, c.W-60, act.sub, 10.5, false, colMuted)
	}

	a.drawFooter("A: Select  X: Sync  Y: Refresh Files  B: Back")
}
