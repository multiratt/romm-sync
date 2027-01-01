package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"
	"romm-sync/internal/biosweb"
	"romm-sync/internal/platform"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/syncer"
	"romm-sync/internal/ui/gfx"
)

type biosState struct {
	tab          int // 0 = BIOS / Firmware, 1 = Cores & Emulator
	biosEntries  []syncer.BIOSEntry
	coreEntries  []syncer.CoreCompatEntry
	biosCursor   int
	biosScroll   int
	coreCursor   int
	coreScroll   int
	loading      bool
	statusMsg    string
	menuOpen     bool
	menuTitle    string
	menuKind     string // "bios" | "core" | "core_all"
	menuCursor   int
	menuItems    []savePopupAction
	confirmTitle string
	confirmAct   string
	confirmText  string
	confirmWarn  bool
	overview     *syncer.BIOSOverview
	qrOpen       bool
	qrSrv        *biosweb.Server
	qrURL        string
	qrImg        image.Image
	qrStatus     string
}

func (a *App) openBIOSCompat() {
	a.bios = &biosState{
		tab:       0,
		loading:   true,
		statusMsg: "Scanning BIOS, cores & RomM server...",
	}
	a.pushScreen(ScreenBIOSCompat)
	a.refreshBIOSCompat()
}

func (a *App) refreshBIOSCompat() {
	s := a.bios
	if s == nil {
		return
	}
	go func() {
		ctx := context.Background()
		online := a.mgr.IsOnline()
		coresDir := platform.DetectForApp(a.cfg.AppDir()).WritableCoresDir()
		bundle, err := a.mgr.BuildBIOSCompatBundle(ctx, coresDir, false, online)
		a.mu.Lock()
		if a.bios == s && bundle != nil {
			s.biosEntries = bundle.BIOSEntries
			s.coreEntries = bundle.CoreEntries
			s.overview = bundle.Overview
			s.loading = false
			if err != nil {
				s.statusMsg = "Offline / server err: showing local BIOS & cores"
			} else {
				s.statusMsg = ""
			}
			if s.biosCursor >= len(bundle.BIOSEntries) {
				s.biosCursor = maxInt(0, len(bundle.BIOSEntries)-1)
			}
			if s.coreCursor >= len(bundle.CoreEntries) {
				s.coreCursor = maxInt(0, len(bundle.CoreEntries)-1)
			}
			a.dirty = true
		}
		a.mu.Unlock()
	}()
}

func (a *App) biosVisibleRows() int {
	return maxInt(4, (a.canvas.H-158)/46)
}

func biosStatusColors(st syncer.BIOSStatus) (color.RGBA, color.RGBA) {
	switch st {
	case syncer.BIOSMatch:
		return colSuccess, colText
	case syncer.BIOSDiff:
		return colDanger, colText
	case syncer.BIOSServerOnly:
		return colCardSel, colAccent
	case syncer.BIOSLocalOnly:
		return colWarnDim, colWarn
	default:
		return colCard, colMuted
	}
}

func coreCompatStatusColors(st string) (color.RGBA, color.RGBA) {
	switch st {
	case "MATCH", "READY", "IN RETROARCH":
		return colSuccess, colText
	case "VER DIFF":
		return colWarnDim, colWarn
	case "BIOS DIFF", "CORE MISSING":
		return colDanger, colText
	default:
		return colCard, colMuted
	}
}

func buildBIOSActions(e syncer.BIOSEntry) []savePopupAction {
	var acts []savePopupAction
	if e.HasServer {
		lbl := "Download Server -> Device"
		if e.Status == syncer.BIOSDiff {
			lbl = "Overwrite Device with Server"
		}
		acts = append(acts, savePopupAction{id: "dl_bios", label: lbl, warn: e.Status == syncer.BIOSDiff})
	}
	if e.HasLocal && e.PlatformID > 0 {
		lbl := "Upload Device -> Server"
		warn := false
		if e.Status == syncer.BIOSDiff {
			lbl = "Replace Server with Device"
			warn = true
		}
		acts = append(acts, savePopupAction{id: "up_bios", label: lbl, warn: warn})
	}
	if e.HasLocal {
		acts = append(acts, savePopupAction{id: "del_local", label: "Delete Local BIOS (Backup)", warn: true})
	}
	acts = append(acts, savePopupAction{id: "cancel", label: "Cancel"})
	return acts
}

func (a *App) handleBIOSCompat(act Action) {
	s := a.bios
	if s == nil {
		a.popScreen()
		return
	}
	if s.qrOpen {
		if act == ActionBack || act == ActionY || act == ActionConfirm {
			a.stopBIOSWebUpload(s)
		}
		return
	}
	if s.confirmAct != "" {
		switch act {
		case ActionBack:
			s.confirmAct = ""
			s.confirmTitle = ""
		case ActionConfirm:
			chosen := s.confirmAct
			s.confirmAct = ""
			s.confirmTitle = ""
			switch chosen {
			case "sync_all":
				a.runSyncAllBIOS(true)
			case "upload_all":
				a.runUploadLocalBIOS()
			case "update_core":
				if len(s.coreEntries) > 0 {
					a.runUpdateRocknixCore(s.coreEntries[s.coreCursor].Core)
				}
			case "rollback_core":
				if len(s.coreEntries) > 0 {
					a.runRollbackCore(s.coreEntries[s.coreCursor].Core)
				}
			case "update_missing_cores":
				a.runUpdateAllRocknixCores(false)
			case "update_all_cores":
				a.runUpdateAllRocknixCores(true)
			default:
				if len(s.biosEntries) > 0 {
					a.execSingleBIOSAction(s.biosEntries[s.biosCursor], chosen)
				}
			}
		}
		return
	}
	if s.menuOpen {
		switch act {
		case ActionBack:
			s.menuOpen = false
		case ActionUp:
			if s.menuCursor > 0 {
				s.menuCursor--
			}
		case ActionDown:
			if s.menuCursor < len(s.menuItems)-1 {
				s.menuCursor++
			}
		case ActionConfirm:
			if len(s.menuItems) == 0 {
				s.menuOpen = false
				return
			}
			chosen := s.menuItems[s.menuCursor].id
			kind := s.menuKind
			s.menuOpen = false
			if chosen == "cancel" {
				return
			}
			if kind == "core_all" {
				switch chosen {
				case "install_missing":
					a.runUpdateAllRocknixCores(false)
				case "reinstall_all":
					a.runUpdateAllRocknixCores(true)
				}
				return
			}
			if kind == "core" && len(s.coreEntries) > 0 {
				ce := s.coreEntries[s.coreCursor]
				switch chosen {
				case "reinstall_core":
					a.promptCoreInstallOrReinstall(s, ce.Core)
				case "rollback_core":
					orig := ce.BackupOriginalPath
					if orig == "" {
						orig = "original location"
					}
					s.confirmTitle = "Confirm Core Rollback"
					s.confirmAct = "rollback_core"
					s.confirmText = fmt.Sprintf("Restore backed-up '%s' back to %s?", ce.Core, orig)
					s.confirmWarn = false
				}
				return
			}
			if len(s.biosEntries) == 0 {
				return
			}
			e := s.biosEntries[s.biosCursor]
			switch chosen {
			case "dl_bios":
				if e.Status == syncer.BIOSDiff {
					s.confirmTitle = "Confirm BIOS Action"
					s.confirmAct = "dl_bios"
					s.confirmText = fmt.Sprintf("Overwrite local '%s' (CRC %s) with server CRC %s? Local copy backed up in .backup/.", e.FileName, e.LocalCRC, e.ServerCRC)
					s.confirmWarn = true
				} else {
					a.execSingleBIOSAction(e, "dl_bios")
				}
			case "up_bios":
				if e.Status == syncer.BIOSDiff {
					s.confirmTitle = "Confirm BIOS Action"
					s.confirmAct = "replace_srv"
					s.confirmText = fmt.Sprintf("Replace server '%s' (CRC %s) with local CRC %s? Other devices will sync this copy.", e.FileName, e.ServerCRC, e.LocalCRC)
					s.confirmWarn = true
				} else {
					s.confirmTitle = "Confirm BIOS Action"
					s.confirmAct = "up_bios"
					s.confirmText = fmt.Sprintf("Upload local '%s' (CRC %s) to RomM Firmware for platform '%s'?", e.FileName, e.LocalCRC, e.PlatformName)
					s.confirmWarn = false
				}
			case "del_local":
				s.confirmTitle = "Confirm BIOS Action"
				s.confirmAct = "del_local"
				s.confirmText = fmt.Sprintf("Backup and DELETE local BIOS '%s' from device? (RomM server copy untouched.)", e.FileName)
				s.confirmWarn = true
			}
		}
		return
	}

	visible := a.biosVisibleRows()
	switch act {
	case ActionBack:
		a.stopBIOSWebUpload(s)
		a.popScreen()
	case ActionL1, ActionR1:
		s.tab = 1 - s.tab
	case ActionUp:
		if s.tab == 0 && s.biosCursor > 0 {
			s.biosCursor--
			if s.biosCursor < s.biosScroll {
				s.biosScroll = s.biosCursor
			}
			if s.biosCursor >= s.biosScroll+visible {
				s.biosScroll = s.biosCursor - visible + 1
			}
		} else if s.tab == 1 && s.coreCursor > 0 {
			s.coreCursor--
			if s.coreCursor < s.coreScroll {
				s.coreScroll = s.coreCursor
			}
			if s.coreCursor >= s.coreScroll+visible {
				s.coreScroll = s.coreCursor - visible + 1
			}
		}
	case ActionDown:
		if s.tab == 0 && s.biosCursor < len(s.biosEntries)-1 {
			s.biosCursor++
			if s.biosCursor >= s.biosScroll+visible {
				s.biosScroll = s.biosCursor - visible + 1
			}
			if s.biosCursor < s.biosScroll {
				s.biosScroll = s.biosCursor
			}
		} else if s.tab == 1 && s.coreCursor < len(s.coreEntries)-1 {
			s.coreCursor++
			if s.coreCursor >= s.coreScroll+visible {
				s.coreScroll = s.coreCursor - visible + 1
			}
			if s.coreCursor < s.coreScroll {
				s.coreScroll = s.coreCursor
			}
		}
	case ActionConfirm:
		if s.tab == 0 && len(s.biosEntries) > 0 {
			s.menuTitle = "BIOS Actions"
			s.menuKind = "bios"
			s.menuItems = buildBIOSActions(s.biosEntries[s.biosCursor])
			s.menuCursor = 0
			s.menuOpen = true
		} else if s.tab == 1 && len(s.coreEntries) > 0 {
			ce := s.coreEntries[s.coreCursor]
			if ce.HasBackup {
				rbLbl := "Rollback Core"
				if ce.BackupOriginalPath != "" {
					rbLbl = "Rollback -> " + ce.BackupOriginalPath
				}
				s.menuTitle = "Core Actions: " + ce.Core
				s.menuKind = "core"
				s.menuItems = []savePopupAction{
					{id: "reinstall_core", label: "Reinstall Core (Backup First)", warn: ce.HasOSBundled},
					{id: "rollback_core", label: rbLbl},
					{id: "cancel", label: "Cancel"},
				}
				s.menuCursor = 0
				s.menuOpen = true
				return
			}
			a.promptCoreInstallOrReinstall(s, ce.Core)
		}
	case ActionX:
		if s.tab == 1 {
			missing, existing := 0, 0
			for _, ce := range s.coreEntries {
				if ce.Detected {
					existing++
				} else {
					missing++
				}
			}
			if existing > 0 {
				s.menuTitle = fmt.Sprintf("Install / Reinstall Cores (%d exist)", existing)
				s.menuKind = "core_all"
				s.menuItems = []savePopupAction{
					{id: "install_missing", label: fmt.Sprintf("Install Missing Only (%d) [Recommended]", missing)},
					{id: "reinstall_all", label: fmt.Sprintf("Backup & Reinstall All (%d)", len(s.coreEntries)), warn: true},
					{id: "cancel", label: "Cancel"},
				}
				s.menuCursor = 0
				s.menuOpen = true
				return
			}
			prof := platform.DetectForApp(a.cfg.AppDir())
			s.confirmTitle = "Install All Missing Cores"
			s.confirmAct = "update_missing_cores"
			s.confirmText = fmt.Sprintf("Install all missing cores (%s) from Libretro Buildbot into %s?", prof.BuildbotTarget(), prof.WritableCoresDir())
			s.confirmWarn = false
			return
		}
		dlCnt, upCnt := 0, 0
		for _, e := range s.biosEntries {
			act := syncer.DecideSmartBIOSSync(e, a.cfg.BIOSSyncMode)
			switch act {
			case "download":
				dlCnt++
			case "upload", "replace_server":
				upCnt++
			}
		}
		if dlCnt == 0 && upCnt == 0 {
			a.showToast("All BIOS already synced / no known local BIOS", colSuccess, 2*time.Second)
			return
		}
		s.confirmTitle = "Confirm BIOS Sync"
		s.confirmAct = "sync_all"
		s.confirmText = fmt.Sprintf("Sync BIOS (%s): download %d from server, upload/replace %d to server? (Local files backed up.)", a.cfg.BIOSSyncMode, dlCnt, upCnt)
		s.confirmWarn = false
	case ActionY:
		a.startBIOSWebUpload(s)
	}
}

func (a *App) promptCoreInstallOrReinstall(s *biosState, coreName string) {
	prof := platform.DetectForApp(a.cfg.AppDir())
	insp := a.mgr.InspectCore(coreName)
	s.confirmAct = "update_core"
	if insp.Detected {
		locs := make([]string, 0, len(insp.Matches))
		for _, mt := range insp.Matches {
			locs = append(locs, fmt.Sprintf("%s [%s]", mt.Path, mt.Label))
		}
		s.confirmTitle = "Warning: Core Already Exists"
		if insp.HasOSBundled {
			s.confirmText = fmt.Sprintf("Detected '%s' at: %s. OS-bundled Mali/GLES cores may break if replaced by Buildbot. Existing core will be backed up for Rollback. Reinstall?", coreName, strings.Join(locs, ", "))
		} else {
			s.confirmText = fmt.Sprintf("Detected '%s' at: %s. Existing core will be backed up from its original location so you can Rollback anytime. Reinstall?", coreName, strings.Join(locs, ", "))
		}
		s.confirmWarn = true
		return
	}
	s.confirmTitle = "Confirm Core Install"
	s.confirmText = fmt.Sprintf("Install '%s' (%s) from Libretro Buildbot into %s?", coreName, prof.BuildbotTarget(), insp.TargetInstallDir)
	s.confirmWarn = false
}

func (a *App) execSingleBIOSAction(entry syncer.BIOSEntry, action string) {
	a.runTask("BIOS Sync", entry.FileName, func(progress func(string, float64)) {
		ctx := context.Background()
		switch action {
		case "dl_bios":
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot download BIOS", colWarn, 3*time.Second)
				return
			}
			if err := a.mgr.SyncSingleBIOSFromServer(ctx, entry); err != nil {
				a.showToast("BIOS download failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Synced BIOS: "+entry.FileName, colSuccess, 3*time.Second)
		case "up_bios":
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot upload BIOS", colWarn, 3*time.Second)
				return
			}
			if err := a.mgr.UploadSingleBIOSToServer(ctx, entry); err != nil {
				a.showToast("BIOS upload failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Uploaded BIOS: "+entry.FileName, colSuccess, 3*time.Second)
		case "replace_srv":
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot replace server BIOS", colWarn, 3*time.Second)
				return
			}
			if err := a.mgr.ReplaceServerBIOSWithLocal(ctx, entry); err != nil {
				a.showToast("BIOS replace failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Replaced server BIOS: "+entry.FileName, colSuccess, 3*time.Second)
		case "del_local":
			if err := a.mgr.DeleteLocalBIOS(entry); err != nil {
				a.showToast("Delete failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Deleted local BIOS (backup saved)", colWarn, 3*time.Second)
		}
		a.refreshBIOSCompat()
	})
}

func (a *App) runSyncAllBIOS(overwriteDiff bool) {
	a.runTask("Smart BIOS Sync", "Checking device & RomM Firmware...", func(progress func(string, float64)) {
		ctx := context.Background()
		online, _ := a.mgr.CheckOnline(ctx)
		if !online {
			a.showToast("Offline: cannot sync BIOS", colWarn, 3*time.Second)
			return
		}
		mode := a.cfg.BIOSSyncMode
		if mode == "off" {
			mode = "2way"
		}
		dl, up, skip, errs := a.mgr.SmartSyncAllBIOS(ctx, mode, func(msg string) {
			progress(msg, -1)
		})
		a.refreshBIOSCompat()
		if len(errs) > 0 {
			a.showToast("BIOS sync error: "+errs[0], colDanger, 4*time.Second)
		} else {
			a.showToast(fmt.Sprintf("BIOS synced: ↓%d ↑%d (skipped %d)", dl, up, skip), colSuccess, 3*time.Second)
		}
	})
}

func (a *App) runUploadLocalBIOS() {
	s := a.bios
	entries := append([]syncer.BIOSEntry(nil), s.biosEntries...)
	a.runTask("Upload Local BIOS", "Uploading to RomM Firmware...", func(progress func(string, float64)) {
		ctx := context.Background()
		online, _ := a.mgr.CheckOnline(ctx)
		if !online {
			a.showToast("Offline: cannot upload BIOS", colWarn, 3*time.Second)
			return
		}
		up, failed := 0, 0
		for _, e := range entries {
			if e.Status != syncer.BIOSLocalOnly || e.PlatformID <= 0 {
				continue
			}
			progress("Uploading "+e.FileName, -1)
			if err := a.mgr.UploadSingleBIOSToServer(ctx, e); err != nil {
				failed++
			} else {
				up++
			}
		}
		a.refreshBIOSCompat()
		if failed > 0 {
			a.showToast(fmt.Sprintf("BIOS uploaded: %d, failed: %d", up, failed), colWarn, 4*time.Second)
		} else {
			a.showToast(fmt.Sprintf("Uploaded %d BIOS to RomM", up), colSuccess, 3*time.Second)
		}
	})
}

func (a *App) runUpdateRocknixCore(coreName string) {
	a.runTask("Install / Reinstall Core", coreName, func(progress func(string, float64)) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		progress("Downloading "+coreName+" from Libretro Buildbot...", -1)
		insp, err := a.mgr.InstallCoreWithBackup(ctx, coreName, "")
		if err != nil {
			a.showToast("Core install failed: "+err.Error(), colDanger, 4*time.Second)
			return
		}
		a.refreshBIOSCompat()
		if insp != nil && insp.Backup != nil {
			a.showToast("Reinstalled "+coreName+" (backup saved)", colSuccess, 3*time.Second)
		} else {
			a.showToast("Installed core: "+coreName, colSuccess, 3*time.Second)
		}
	})
}

func (a *App) runRollbackCore(coreName string) {
	a.runTask("Rollback Core", coreName, func(progress func(string, float64)) {
		progress("Restoring "+coreName+" to original location...", -1)
		insp, err := a.mgr.RollbackCore(coreName)
		if err != nil {
			a.showToast("Rollback failed: "+err.Error(), colDanger, 4*time.Second)
			return
		}
		a.refreshBIOSCompat()
		msg := "Rolled back " + coreName
		if insp != nil && insp.ActivePath != "" {
			msg += " -> " + insp.ActivePath
		}
		a.showToast(msg, colSuccess, 3*time.Second)
	})
}

func (a *App) runUpdateAllRocknixCores(reinstallExisting bool) {
	title := "Install Missing Cores"
	if reinstallExisting {
		title = "Backup & Reinstall All Cores"
	}
	a.runTask(title, "Connecting to Libretro Buildbot...", func(progress func(string, float64)) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		updated, skipped, errs := a.mgr.UpdateAllCoresWithOpts(ctx, reinstallExisting, func(msg string) {
			progress(msg, -1)
		})
		a.refreshBIOSCompat()
		if len(errs) > 0 {
			a.showToast(fmt.Sprintf("Cores updated: %d (skip %d), err: %s", updated, skipped, errs[0]), colWarn, 4*time.Second)
		} else {
			a.showToast(fmt.Sprintf("Updated %d core(s), skipped %d", updated, skipped), colSuccess, 3*time.Second)
		}
	})
}

func (a *App) renderBIOSCompat(c *gfx.Canvas) {
	s := a.bios
	a.drawHeader("BIOS, Cores & Emulator")

	// Top summary bar
	raVer := rocknix.DetectRetroArchVersion()
	if raVer == "" {
		raVer = "-"
	}
	srvVer := a.mgr.ServerVersion()
	if srvVer == "" {
		srvVer = "-"
	}
	okCnt := 0
	for _, e := range s.biosEntries {
		if e.Status == syncer.BIOSMatch {
			okCnt++
		}
	}
	c.FillRoundRect(16, 52, c.W-32, 28, 7, colPanel)
	c.StrokeRoundRect(16, 52, c.W-32, 28, 7, colBorder)
	coresTxt := "-"
	if s.overview != nil {
		coresTxt = fmt.Sprintf("%d/%d", s.overview.CoresReady, s.overview.CoresTotal)
	}
	summary := fmt.Sprintf("RA: %s  |  Cores: %s  |  BIOS Match: %d/%d", raVer, coresTxt, okCnt, len(s.biosEntries))
	c.DrawTextClipped(26, 70, c.W-52, summary, 11.5, true, colAccent)

	// Tab bar
	tabY := 86
	tabH := 26
	biosLbl := fmt.Sprintf("BIOS / Firmware (%d)", len(s.biosEntries))
	coreLbl := fmt.Sprintf("Cores & Emulator (%d)", len(s.coreEntries))
	tw1 := a.fonts.MeasureWidth(biosLbl, 11.5, true) + 24
	tw2 := a.fonts.MeasureWidth(coreLbl, 11.5, true) + 24
	if s.tab == 0 {
		c.FillRoundRect(16, tabY, tw1, tabH, 6, colCardSel)
		c.StrokeRoundRect(16, tabY, tw1, tabH, 6, colAccent)
		c.DrawText(28, tabY+17, biosLbl, 11.5, true, colAccent)
		c.FillRoundRect(24+tw1, tabY, tw2, tabH, 6, colCard)
		c.DrawText(36+tw1, tabY+17, coreLbl, 11.5, true, colMuted)
	} else {
		c.FillRoundRect(16, tabY, tw1, tabH, 6, colCard)
		c.DrawText(28, tabY+17, biosLbl, 11.5, true, colMuted)
		c.FillRoundRect(24+tw1, tabY, tw2, tabH, 6, colCardSel)
		c.StrokeRoundRect(24+tw1, tabY, tw2, tabH, 6, colAccent)
		c.DrawText(36+tw1, tabY+17, coreLbl, 11.5, true, colAccent)
	}

	top := 120
	if s.tab == 0 {
		a.renderBIOSTab(c, top)
	} else {
		a.renderCoresTab(c, top)
	}

	if s.menuOpen {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(440, c.W-40)
		ih := 34
		mh := 42 + len(s.menuItems)*(ih+4) + 12
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, colAccent)
		mTitle := s.menuTitle
		if mTitle == "" {
			mTitle = "BIOS Actions"
		}
		c.DrawTextClipped(mx+18, my+26, mw-36, mTitle, 14.5, true, colAccent)
		for i, it := range s.menuItems {
			y := my + 38 + i*(ih+4)
			bg := colCard
			if i == s.menuCursor {
				bg = colCardSel
			}
			c.FillRoundRect(mx+14, y, mw-28, ih, 6, bg)
			if i == s.menuCursor {
				bc := colAccent
				if it.warn {
					bc = colDanger
				}
				c.StrokeRoundRect(mx+14, y, mw-28, ih, 6, bc)
			}
			tc := colText
			if it.warn {
				tc = colDanger
			}
			c.DrawTextClipped(mx+26, y+22, mw-52, it.label, 12, true, tc)
		}
	}

	if s.confirmAct != "" {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(500, c.W-36)
		mh := 162
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		accent := colAccent
		if s.confirmWarn {
			accent = colDanger
		}
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, accent)
		cTitle := s.confirmTitle
		if cTitle == "" {
			cTitle = "Confirm BIOS Action"
		}
		c.DrawTextClipped(mx+20, my+30, mw-40, cTitle, 15.5, true, accent)
		c.DrawWrappedText(mx+20, my+54, mw-40, 4, s.confirmText, 11, false, colText)
		btnHint := "A: Confirm    B: Cancel"
		if s.confirmAct == "update_core" && s.confirmWarn {
			btnHint = "A: Backup & Reinstall    B: Cancel"
		} else if s.confirmAct == "update_core" {
			btnHint = "A: Install    B: Cancel"
		} else if s.confirmAct == "rollback_core" {
			btnHint = "A: Rollback    B: Cancel"
		}
		c.DrawTextClipped(mx+20, my+mh-18, mw-40, btnHint, 12, true, accent)
	}

	if s.qrOpen {
		a.renderBIOSQRModal(c, s)
	}
	footer := "L1/R1: Tab  A: Actions  X: Sync BIOS  Y: QR Upload  B: Back"
	if s.tab == 1 {
		actionLbl := "Install Core"
		if len(s.coreEntries) > 0 {
			ce := s.coreEntries[s.coreCursor]
			if ce.HasBackup {
				actionLbl = "Reinstall / Rollback"
			} else if ce.Detected {
				actionLbl = "Reinstall Core"
			}
		}
		footer = "A: " + actionLbl + "  X: Install/Reinstall All  Y: QR Upload  B: Back"
	}
	a.drawFooter(footer)
}

func (a *App) renderBIOSTab(c *gfx.Canvas, top int) {
	s := a.bios
	if len(s.biosEntries) == 0 {
		msg := s.statusMsg
		if msg == "" {
			msg = "No BIOS/firmware entries found on device or RomM server."
		}
		c.DrawWrappedText(24, top+36, c.W-48, 3, msg, 13.5, false, colMuted)
		return
	}
	rightW := clampRightPane(c.W)
	listW := c.W - rightW - 44
	visible := a.biosVisibleRows()
	end := minInt(len(s.biosEntries), s.biosScroll+visible)
	for i := s.biosScroll; i < end; i++ {
		e := s.biosEntries[i]
		y := top + (i-s.biosScroll)*46
		sel := i == s.biosCursor
		bg := colCard
		if sel {
			bg = colCardSel
		}
		c.FillRoundRect(16, y, listW, 42, 7, bg)
		if sel {
			c.StrokeRoundRect(16, y, listW, 42, 7, colAccent)
		}
		sbg, sfg := biosStatusColors(e.Status)
		sw := a.fonts.MeasureWidth(string(e.Status), 9, true) + 12
		c.DrawTextClipped(26, y+18, listW-sw-20, e.FileName, 12.5, true, colText)
		c.DrawPill(16+listW-sw-6, y+7, string(e.Status), sbg, sfg, 9)
		sub := e.PlatformName
		if sub == "" && len(e.UsedByCores) > 0 {
			sub = strings.Join(e.UsedByCores, ", ")
		}
		if sub == "" {
			sub = "bios"
		}
		c.DrawTextClipped(26, y+34, listW-20, sub, 9.5, false, colMuted)
	}

	e := s.biosEntries[s.biosCursor]
	rx := 16 + listW + 12
	rh := c.H - top - 42
	c.FillRoundRect(rx, top, rightW, rh, 10, colPanel)
	c.StrokeRoundRect(rx, top, rightW, rh, 10, colBorder)
	y := top + 22
	c.DrawTextClipped(rx+14, y, rightW-28, e.FileName, 14, true, colText)
	y += 12
	sbg, sfg := biosStatusColors(e.Status)
	c.DrawPill(rx+14, y, string(e.Status), sbg, sfg, 9.5)
	y += 30
	if e.HasLocal {
		vTag := ""
		if e.LocalVerified {
			vTag = " [OFFICIAL]"
		}
		c.DrawTextClipped(rx+14, y, rightW-28, "Device CRC: "+e.LocalCRC+vTag, 11, false, colText)
		y += 16
		dt := ""
		if !e.LocalModTime.IsZero() {
			dt = " · " + e.LocalModTime.Format("2006-01-02")
		}
		c.DrawTextClipped(rx+14, y, rightW-28, "MD5: "+shortStr(e.LocalMD5, 12)+" ("+formatBytes(e.LocalSize)+")"+dt, 10, false, colMuted)
		y += 20
	} else {
		c.DrawTextClipped(rx+14, y, rightW-28, "Device: missing (HLE used)", 11, false, colWarn)
		y += 20
	}
	if e.HasServer {
		vTag := ""
		if e.ServerVerified {
			vTag = " [VERIFIED]"
		}
		c.DrawTextClipped(rx+14, y, rightW-28, "Server CRC: "+e.ServerCRC+vTag, 11, false, colText)
		y += 16
		dt := ""
		if !e.ServerUpdatedAt.IsZero() {
			dt = " · " + e.ServerUpdatedAt.Format("2006-01-02")
		}
		c.DrawTextClipped(rx+14, y, rightW-28, "MD5: "+shortStr(e.ServerMD5, 12)+" ("+formatBytes(e.ServerSize)+")"+dt, 10, false, colMuted)
		y += 20
	} else {
		c.DrawTextClipped(rx+14, y, rightW-28, "Server: not uploaded", 11, false, colMuted)
		y += 20
	}
	if e.RecommendedAction != "" && e.RecommendedAction != "none" && e.RecommendedAction != "match" {
		c.DrawTextClipped(rx+14, y, rightW-28, "Smart Action: "+strings.ToUpper(strings.ReplaceAll(e.RecommendedAction, "_", " ")), 10, true, colAccent)
		y += 18
	}
	if len(e.UsedByCores) > 0 {
		c.DrawWrappedText(rx+14, y, rightW-28, 2, "Cores: "+strings.Join(e.UsedByCores, ", "), 10, false, colAccent)
	}
}

func (a *App) renderCoresTab(c *gfx.Canvas, top int) {
	s := a.bios
	if len(s.coreEntries) == 0 {
		c.DrawWrappedText(24, top+36, c.W-48, 3, "Download a game first to inspect core & emulator versions.", 13.5, false, colMuted)
		return
	}
	rightW := clampRightPane(c.W)
	listW := c.W - rightW - 44
	visible := a.biosVisibleRows()
	end := minInt(len(s.coreEntries), s.coreScroll+visible)
	for i := s.coreScroll; i < end; i++ {
		e := s.coreEntries[i]
		y := top + (i-s.coreScroll)*46
		sel := i == s.coreCursor
		bg := colCard
		if sel {
			bg = colCardSel
		}
		c.FillRoundRect(16, y, listW, 42, 7, bg)
		if sel {
			c.StrokeRoundRect(16, y, listW, 42, 7, colAccent)
		}
		sbg, sfg := coreCompatStatusColors(e.Status)
		sw := a.fonts.MeasureWidth(e.Status, 8.5, true) + 12
		c.DrawTextClipped(26, y+18, listW-sw-20, e.Core, 12.5, true, colText)
		c.DrawPill(16+listW-sw-6, y+7, e.Status, sbg, sfg, 8.5)
		if s.overview != nil {
			for _, oe := range s.overview.Emulators {
				if strings.EqualFold(oe.CoreName, e.Core) {
					bTag := "BIOS:" + oe.BIOSStatus
					bbg, bfg := colCard, colMuted
					switch oe.BIOSStatus {
					case "READY", "NOT REQUIRED":
						bbg, bfg = colSuccess, colText
					case "HLE FALLBACK", "UNVERIFIED", "LOCAL ONLY":
						bbg, bfg = colWarnDim, colWarn
					case "MISSING", "BIOS DIFF":
						bbg, bfg = colDanger, colText
					case "SERVER ONLY":
						bbg, bfg = colCardSel, colAccent
					}
					bw := a.fonts.MeasureWidth(bTag, 8, true) + 10
					c.DrawPill(16+listW-sw-bw-12, y+7, bTag, bbg, bfg, 8)
					break
				}
			}
		}
		lv := e.LocalVersion
		if lv == "" {
			lv = "?"
		}
		sv := e.ServerVersion
		if sv == "" {
			sv = "-"
		}
		c.DrawTextClipped(26, y+34, listW-20, fmt.Sprintf("%s · Loc: %s / Srv: %s", e.PlatformName, lv, sv), 9.5, false, colMuted)
	}

	e := s.coreEntries[s.coreCursor]
	rx := 16 + listW + 12
	rh := c.H - top - 42
	c.FillRoundRect(rx, top, rightW, rh, 10, colPanel)
	c.StrokeRoundRect(rx, top, rightW, rh, 10, colBorder)
	y := top + 22
	c.DrawTextClipped(rx+14, y, rightW-28, e.Core, 14.5, true, colText)
	y += 12
	sbg, sfg := coreCompatStatusColors(e.Status)
	c.DrawPill(rx+14, y, e.Status, sbg, sfg, 9.5)
	y += 30
	c.DrawTextClipped(rx+14, y, rightW-28, "Device Ver: "+nonEmptyOrDash(e.LocalVersion), 11, false, colText)
	y += 16
	c.DrawTextClipped(rx+14, y, rightW-28, "Server Ver: "+nonEmptyOrDash(e.ServerVersion), 11, false, colText)
	y += 18
	c.DrawTextClipped(rx+14, y, rightW-28, fmt.Sprintf("RA Loc: %s  Srv: %s", nonEmptyOrDash(e.LocalRAVersion), nonEmptyOrDash(e.ServerRAVersion)), 10, false, colMuted)
	y += 20
	c.DrawTextClipped(rx+14, y, rightW-28, "BIOS: "+string(e.BIOSStatus)+" ("+e.BIOSDetail+")", 10.5, false, colAccent)
	y += 18
	if len(e.DetectedPaths) > 0 {
		c.DrawWrappedText(rx+14, y, rightW-28, 2, "Found: "+strings.Join(e.DetectedPaths, ", "), 9.5, false, colText)
		y += 28
	}
	if e.HasBackup {
		c.DrawWrappedText(rx+14, y, rightW-28, 2, "Backup: "+nonEmptyOrDash(e.BackupOriginalPath), 9.5, true, colWarn)
		y += 26
	}
	prof := platform.DetectForApp(a.cfg.AppDir())
	hint := "Press A to Install (" + prof.BuildbotTarget() + ")."
	if e.HasBackup {
		hint = "Press A to Reinstall or Rollback to original location."
	} else if e.Detected {
		hint = "Press A to Reinstall (existing core will be backed up)."
	}
	c.DrawWrappedText(rx+14, y, rightW-28, 2, hint, 9.5, false, colMuted)
}

func nonEmptyOrDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func (a *App) startBIOSWebUpload(s *biosState) {
	a.stopBIOSWebUpload(s)
	srv, err := biosweb.Start(a.mgr, platform.DetectForApp(a.cfg.AppDir()).WritableCoresDir(), func(res syncer.BIOSImportResult) {
		a.mu.Lock()
		if a.bios == s {
			status := "Saved " + res.FileName
			if res.Verified {
				status += " (verified)"
			} else if res.ServerWarning != "" {
				status += " (local only)"
			}
			s.qrStatus = status
			a.dirty = true
		}
		a.mu.Unlock()
		a.refreshBIOSCompat()
	})
	if err != nil {
		a.showToast("QR upload error: "+err.Error(), colDanger, 4*time.Second)
		return
	}
	var img image.Image
	if q, qErr := qrcode.New(srv.URL(), qrcode.Medium); qErr == nil {
		img = q.Image(220)
	}
	s.qrSrv = srv
	s.qrURL = srv.URL()
	s.qrImg = img
	s.qrStatus = "Waiting for file... (max 64 MB)"
	s.qrOpen = true
	a.dirty = true
}

func (a *App) stopBIOSWebUpload(s *biosState) {
	if s.qrSrv != nil {
		srv := s.qrSrv
		s.qrSrv = nil
		go func() { _ = srv.Close() }()
	}
	s.qrOpen = false
	s.qrURL = ""
	s.qrImg = nil
	s.qrStatus = ""
	a.dirty = true
}

func (a *App) renderBIOSQRModal(c *gfx.Canvas, s *biosState) {
	c.FillRect(0, 0, c.W, c.H, colOverlay)
	mw := minInt(480, c.W-36)
	mh := minInt(340, c.H-40)
	mx := (c.W - mw) / 2
	my := (c.H - mh) / 2
	c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
	c.StrokeRoundRect(mx, my, mw, mh, 12, colAccent)
	c.DrawTextClipped(mx+18, my+28, mw-36, "Upload BIOS via QR / Web", 15, true, colAccent)
	qrSize := minInt(172, mh-138)
	if s.qrImg != nil {
		qx := mx + (mw-qrSize)/2
		qy := my + 40
		c.FillRoundRect(qx-6, qy-6, qrSize+12, qrSize+12, 8, colText)
		c.BlitImageFit(s.qrImg, qx, qy, qrSize, qrSize)
	}
	ty := my + 48 + qrSize + 14
	c.DrawWrappedText(mx+18, ty, mw-36, 2, s.qrURL, 10, false, colText)
	c.DrawTextClipped(mx+18, my+mh-40, mw-36, s.qrStatus, 10.5, true, colWarn)
	c.DrawTextClipped(mx+18, my+mh-18, mw-36, "A / B / Y: Close & Stop Server", 10.5, false, colMuted)
}
