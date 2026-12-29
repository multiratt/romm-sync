package ui

import (
	"context"
	"errors"
	"time"

	"romm-sync/internal/downloader"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
	"romm-sync/internal/ui/gfx"
)

type recentPopupItem struct {
	id    string
	label string
	warn  bool
}

type recentState struct {
	entries    []syncer.RecentGameEntry
	cursor     int
	scroll     int
	loading    bool
	statusMsg  string
	menuOpen   bool
	menuCursor int
	menuItems  []recentPopupItem
}

func (a *App) openRecent() {
	a.recent = &recentState{
		loading:   true,
		statusMsg: "Loading recent games...",
	}
	a.pushScreen(ScreenRecent)
	a.refreshRecentList()
}

func (a *App) refreshRecentList() {
	s := a.recent
	if s == nil {
		return
	}
	go func() {
		ctx := context.Background()
		online := a.mgr.IsOnline()
		entries, err := a.mgr.BuildRecentGames(ctx, online, 30)
		a.mu.Lock()
		if a.recent == s {
			s.entries = entries
			s.loading = false
			if err != nil {
				s.statusMsg = "Offline / server err: showing local recent"
			} else if len(entries) == 0 {
				s.statusMsg = "No recent games yet. Play a game or press X to refresh from RomM!"
			} else {
				s.statusMsg = ""
			}
			if s.cursor >= len(entries) {
				s.cursor = maxInt(0, len(entries)-1)
			}
			if s.scroll > s.cursor {
				s.scroll = s.cursor
			}
			a.dirty = true
		}
		a.mu.Unlock()
		a.prefetchRecentCovers()
	}()
}

func (a *App) prefetchRecentCovers() {
	a.mu.Lock()
	s := a.recent
	var toFetch []store.Rom
	if s != nil && len(s.entries) > 0 {
		start := maxInt(0, s.cursor-1)
		end := minInt(len(s.entries), s.cursor+3)
		for i := start; i < end; i++ {
			toFetch = append(toFetch, s.entries[i].Rom)
		}
	}
	a.mu.Unlock()
	for _, r := range toFetch {
		a.ensureCoverAsync(r)
	}
}

func (a *App) recentVisibleRows() int {
	return maxInt(4, (a.canvas.H-104)/48)
}

func (a *App) handleRecent(act Action) {
	s := a.recent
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
			if len(s.menuItems) == 0 || len(s.entries) == 0 {
				s.menuOpen = false
				return
			}
			chosen := s.menuItems[s.menuCursor].id
			entry := s.entries[s.cursor]
			s.menuOpen = false
			switch chosen {
			case "dl_and_play":
				a.downloadSyncAndPlay(entry.Rom)
			case "play":
				a.launchRomWithPlayMode(entry.Rom.ID)
			case "detail":
				a.openDetail(entry.Rom.ID, true)
			case "delete":
				a.openDeleteRomModal(entry.Rom)
			}
		}
		return
	}

	visible := a.recentVisibleRows()
	switch act {
	case ActionBack:
		a.popScreen()
	case ActionUp:
		if s.cursor > 0 {
			s.cursor--
			if s.cursor < s.scroll {
				s.scroll = s.cursor
			}
			a.prefetchRecentCovers()
		}
	case ActionDown:
		if s.cursor < len(s.entries)-1 {
			s.cursor++
			if s.cursor >= s.scroll+visible {
				s.scroll = s.cursor - visible + 1
			}
			a.prefetchRecentCovers()
		}
	case ActionL1:
		if len(s.entries) > 0 {
			s.cursor = maxInt(0, s.cursor-visible)
			if s.cursor < s.scroll {
				s.scroll = s.cursor
			}
			a.prefetchRecentCovers()
		}
	case ActionR1:
		if len(s.entries) > 0 {
			s.cursor = minInt(len(s.entries)-1, s.cursor+visible)
			if s.cursor >= s.scroll+visible {
				s.scroll = s.cursor - visible + 1
			}
			a.prefetchRecentCovers()
		}
	case ActionX:
		a.runTask("Refresh Recent", "Checking RomM recent games...", func(progress func(string, float64)) {
			online, _ := a.mgr.CheckOnline(context.Background())
			if !online {
				a.showToast("Offline: showing local & cached recent", colWarn, 3*time.Second)
			}
			a.refreshRecentList()
		})
	case ActionSelect:
		if len(s.entries) > 0 && s.entries[s.cursor].IsLocal {
			a.openDeleteRomModal(s.entries[s.cursor].Rom)
		}
	case ActionConfirm:
		if len(s.entries) == 0 {
			return
		}
		entry := s.entries[s.cursor]
		if entry.IsLocal {
			s.menuItems = []recentPopupItem{
				{id: "play", label: a.playActionLabel("Continue Playing")},
				{id: "detail", label: "Open Game Details"},
				{id: "delete", label: "Delete from Device (Keep on Server)", warn: true},
				{id: "cancel", label: "Cancel"},
			}
		} else {
			s.menuItems = []recentPopupItem{
				{id: "dl_and_play", label: a.playActionLabel("Download & Play")},
				{id: "detail", label: "Open Game Details"},
				{id: "cancel", label: "Cancel"},
			}
		}
		s.menuCursor = 0
		s.menuOpen = true
	}
}

func (a *App) downloadSyncAndPlay(r store.Rom) {
	plat, _ := a.store.GetPlatformByID(r.PlatformID)
	platDir := r.PlatformDir
	if platDir == "" {
		if plat != nil && plat.RocknixDir != "" {
			platDir = plat.RocknixDir
		} else {
			platDir = rocknix.ResolvePlatformDir(r.PlatformSlug, r.PlatformSlug, a.cfg.PlatformOverrides)
		}
	}
	a.runCancellableTask("[1/4] Downloading...", r.Name, true, func(ctx context.Context, progress func(string, string, float64)) {
		online, _ := a.mgr.CheckOnline(ctx)
		if !online {
			a.showToast("Offline: connect to download from RomM", colWarn, 3*time.Second)
			return
		}
		_, err := a.dl.DownloadRom(ctx, r, platDir, func(sp downloader.StageProgress) {
			progress(sp.Title, sp.Detail, sp.Fraction)
		})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				a.showToast("Download cancelled", colWarn, 3*time.Second)
				return
			}
			a.showToast("Download failed: "+err.Error(), colDanger, 4*time.Second)
			return
		}
		progress("[3/4] Syncing latest save & states...", r.Name, -1)
		_ = a.mgr.SyncRom(ctx, r.ID)
		var latest *syncer.StateEntry
		if a.cfg.PlayButtonMode == "latest_state_all" || a.cfg.PlayButtonMode == "latest_state_local" {
			latest, _ = a.mgr.ResolveLatestStateForPlay(ctx, r.ID, a.cfg.PlayButtonMode == "latest_state_local")
		}
		progress("[4/4] Launching game...", r.Name, 1.0)
		a.requestReloadHome()
		a.mu.Lock()
		a.pendingLaunch = &syncer.LaunchRequest{RomID: r.ID, LoadState: latest}
		a.dirty = true
		a.mu.Unlock()
	})
}

func (a *App) renderRecent(c *gfx.Canvas) {
	s := a.recent
	a.drawHeader("Recent Play")

	if len(s.entries) == 0 {
		msg := s.statusMsg
		if msg == "" {
			msg = "No recent games yet."
		}
		c.DrawWrappedText(24, 120, c.W-48, 3, msg, 14, false, colMuted)
	} else {
		rightW := clampRightPane(c.W)
		listW := c.W - rightW - 42
		visible := a.recentVisibleRows()
		end := minInt(len(s.entries), s.scroll+visible)

		for i := s.scroll; i < end; i++ {
			e := s.entries[i]
			y := 58 + (i-s.scroll)*48
			sel := i == s.cursor
			bg := colCard
			if sel {
				bg = colCardSel
			}
			c.FillRoundRect(14, y, listW, 44, 7, bg)
			if sel {
				c.StrokeRoundRect(14, y, listW, 44, 7, colAccent)
			}

			badgeTxt := "LOCAL"
			bBg, bFg := colSuccess, colText
			switch {
			case e.CachedOffline:
				badgeTxt = "OFFLINE"
				bBg, bFg = colWarnDim, colWarn
			case e.IsFromOtherDevice:
				badgeTxt = "OTHER"
				bBg, bFg = colBlue, colText
			case !e.IsLocal:
				badgeTxt = "CLOUD"
				bBg, bFg = colBlue, colText
			}
			bw := a.fonts.MeasureWidth(badgeTxt, 9, true) + 14
			c.DrawTextClipped(24, y+19, listW-bw-20, e.Rom.Name, 13.5, sel, colText)
			c.DrawPill(14+listW-bw-6, y+8, badgeTxt, bBg, bFg, 9)

			meta := e.SourceDevice
			if !e.PlayedAt.IsZero() {
				meta += " · " + e.PlayedAt.Local().Format("2006-01-02 15:04")
			}
			c.DrawTextClipped(24, y+36, listW-16, meta, 10, false, colMuted)
		}

		// Right pane: cover + metadata
		e := s.entries[s.cursor]
		rx := 14 + listW + 14
		rh := c.H - 104
		c.FillRoundRect(rx, 58, rightW, rh, 10, colPanel)
		c.StrokeRoundRect(rx, 58, rightW, rh, 10, colBorder)
		coverSize := minInt(rightW-20, rh-162)
		if coverSize < 110 {
			coverSize = 110
		}
		cx := rx + (rightW-coverSize)/2
		if img := a.cachedImage(a.getLocalCoverPath(e.Rom.ID, e.Rom.LocalCoverPath)); img != nil {
			c.BlitImageFit(img, cx, 68, coverSize, coverSize)
		} else {
			c.FillRoundRect(cx, 68, coverSize, coverSize, 8, colCard)
			lbl := "NO COVER"
			if a.mgr.IsOnline() && e.Rom.CoverURL != "" {
				lbl = "LOADING..."
			}
			tw := a.fonts.MeasureWidth(lbl, 11.5, true)
			c.DrawText(cx+(coverSize-tw)/2, 68+coverSize/2+4, lbl, 11.5, true, colMuted)
		}

		ty := 88 + coverSize
		c.DrawWrappedText(rx+12, ty, rightW-24, 2, e.Rom.Name, 13, true, colText)
		ty += 38
		c.DrawTextClipped(rx+12, ty, rightW-24, "From: "+e.SourceDevice, 11, false, colMuted)
		ty += 17
		if !e.PlayedAt.IsZero() {
			c.DrawTextClipped(rx+12, ty, rightW-24, "Played: "+e.PlayedAt.Local().Format("2006-01-02 15:04"), 10.5, false, colMuted)
			ty += 17
		}
		if e.HasServerSave || e.HasServerState {
			c.DrawTextClipped(rx+12, ty, rightW-24, "Cloud save/state available", 10.5, true, colAccent)
			ty += 17
		}
		if e.IsLocal {
			c.DrawTextClipped(rx+12, ty, rightW-24, "Downloaded (ready offline)", 10.5, true, colSuccess)
		} else if a.mgr.IsOnline() {
			c.DrawTextClipped(rx+12, ty, rightW-24, "Press A to download & continue", 10.5, true, colWarn)
		} else {
			c.DrawTextClipped(rx+12, ty, rightW-24, "Offline — connect to download", 10.5, true, colWarn)
		}
	}

	if s.menuOpen {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(400, c.W-52)
		itemH := 36
		mh := 44 + len(s.menuItems)*(itemH+5) + 12
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, colAccent)
		title := "Recent Game"
		if len(s.entries) > 0 && !s.entries[s.cursor].IsLocal {
			title = "Continue from Other Device"
		}
		c.DrawTextClipped(mx+18, my+27, mw-36, title, 15, true, colAccent)
		for i, it := range s.menuItems {
			y := my + 40 + i*(itemH+5)
			sel := i == s.menuCursor
			bg := colCard
			if sel {
				bg = colCardSel
			}
			c.FillRoundRect(mx+14, y, mw-28, itemH, 7, bg)
			if sel {
				bc := colAccent
				if it.warn {
					bc = colDanger
				}
				c.StrokeRoundRect(mx+14, y, mw-28, itemH, 7, bc)
			}
			tc := colText
			if it.warn {
				tc = colDanger
			}
			c.DrawTextClipped(mx+26, y+23, mw-52, it.label, 12.5, true, tc)
		}
	}

	footer := "A: Open  X: Refresh  B: Back"
	if len(s.entries) > 0 && s.entries[s.cursor].IsLocal {
		footer = "A: Open  X: Refresh  Sel: Delete Local  B: Back"
	}
	a.drawFooter(footer)
}

// Shared safe Delete-from-Device modal (never deletes from RomM server)

func (a *App) openDeleteRomModal(r store.Rom) {
	a.deleteModal = &deleteRomModal{
		rom:    r,
		cursor: 0,
	}
	a.dirty = true
}

func (a *App) handleDeleteRomModal(act Action) {
	dm := a.deleteModal
	if dm == nil {
		return
	}
	switch act {
	case ActionBack:
		a.deleteModal = nil
	case ActionUp:
		if dm.cursor > 0 {
			dm.cursor--
		}
	case ActionDown:
		if dm.cursor < 2 {
			dm.cursor++
		}
	case ActionConfirm:
		choice := dm.cursor
		romObj := dm.rom
		a.deleteModal = nil
		if choice == 2 {
			return
		}
		delLocalSaves := choice == 1
		if err := a.dl.DeleteLocalRomWithOptions(romObj.ID, delLocalSaves); err != nil {
			a.showToast("Delete failed: "+err.Error(), colDanger, 3*time.Second)
			return
		}
		a.mgr.RemoveAllConflictsForRom(romObj.ID)
		a.refreshPendingCount()
		a.reloadHome()
		if a.screen == ScreenGames {
			a.reloadGames()
		} else if a.screen == ScreenRecent {
			a.refreshRecentList()
		} else if a.screen == ScreenDetail && a.detail.rom != nil && a.detail.rom.ID == romObj.ID {
			a.openDetail(romObj.ID, false)
		}
		if delLocalSaves {
			a.showToast("Deleted ROM + local saves (RomM server kept)", colWarn, 3*time.Second)
		} else {
			a.showToast("Deleted ROM only (saves & server kept)", colWarn, 3*time.Second)
		}
	}
}

func (a *App) renderDeleteRomModal(c *gfx.Canvas) {
	dm := a.deleteModal
	if dm == nil {
		return
	}
	c.FillRect(0, 0, c.W, c.H, colOverlay)
	mw := minInt(470, c.W-48)
	mh := 214
	mx := (c.W - mw) / 2
	my := (c.H - mh) / 2
	c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
	c.StrokeRoundRect(mx, my, mw, mh, 12, colDanger)
	c.DrawTextClipped(mx+20, my+30, mw-40, "Delete from Device (Keep on Server)", 16, true, colDanger)
	c.DrawTextClipped(mx+20, my+52, mw-40, dm.rom.Name, 13, true, colText)
	c.DrawTextClipped(mx+20, my+70, mw-40, "ROM and cloud saves on RomM server will NOT be deleted.", 11, false, colMuted)

	opts := []struct {
		label string
		warn  bool
	}{
		{"Delete ROM Only (Keep Local Saves)", false},
		{"Delete ROM + Local Saves & States", true},
		{"Cancel", false},
	}
	for i, opt := range opts {
		y := my + 84 + i*38
		sel := i == dm.cursor
		bg := colCard
		if sel {
			bg = colCardSel
		}
		c.FillRoundRect(mx+16, y, mw-32, 33, 6, bg)
		if sel {
			bc := colAccent
			if opt.warn {
				bc = colDanger
			}
			c.StrokeRoundRect(mx+16, y, mw-32, 33, 6, bc)
		}
		tc := colText
		if opt.warn {
			tc = colDanger
		}
		c.DrawTextClipped(mx+28, y+21, mw-56, opt.label, 12.5, true, tc)
	}
}
