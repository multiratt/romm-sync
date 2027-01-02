package ui

import (
	"context"
	"fmt"
	"time"

	"romm-sync/internal/downloader"
	"romm-sync/internal/platform"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/store"
	"romm-sync/internal/ui/gfx"
)

type homeState struct {
	platforms   []store.Platform
	localCount  int
	cursor      int
	scroll      int
	confirmExit bool
}

type homeTile struct {
	iconKey   string
	title     string
	sub       string
	badge     string
	badgeOk   bool
	badgeWarn bool
	isRecent  bool
	isSearch  bool
	isDown    bool
	isSet     bool
	plat      store.Platform
}

func (a *App) homeIsGrid() bool {
	return a.cfg.HomeLayout != "list"
}

// homeGridCols returns 4 for 16:9 / widescreen (aspect >= 1.5), and 3 for 4:3 / 1:1.
func (a *App) homeGridCols() int {
	if a.canvas.W*2 >= a.canvas.H*3 {
		return 4
	}
	return 3
}

func (a *App) homeGridVisibleRows() int {
	return 3
}

const (
	homeGridTopY  = 54
	homeGridPadX  = 16
	homeGridGapX  = 10
	homeGridGapY  = 10
	homeGridFootH = 34
	homeGridPadB  = 8
)

func (a *App) homeGridCardH(hasOverflow bool) int {
	rows := a.homeGridVisibleRows()
	padB := homeGridPadB
	if hasOverflow {
		// Reserve a subtle bottom peek strip so users see the next row continues vertically.
		padB = 22
	}
	availH := a.canvas.H - homeGridTopY - homeGridFootH - padB - (rows-1)*homeGridGapY
	h := availH / rows
	if h < 80 {
		h = 80
	}
	return h
}

func (a *App) homeVisibleRows() int {
	return maxInt(4, (a.canvas.H-100)/53)
}

func (a *App) homeTotalRows() int {
	// 0: Recent Play, 1: Search Games, 2..N+1: Platforms, N+2: Downloaded Games, N+3: Settings
	return 2 + len(a.home.platforms) + 2
}

func (a *App) buildHomeTiles() []homeTile {
	tiles := make([]homeTile, 0, len(a.home.platforms)+4)
	tiles = append(tiles, homeTile{
		iconKey:  "__recent",
		title:    "Recent Play",
		sub:      "Local & Server",
		isRecent: true,
	})
	tiles = append(tiles, homeTile{
		iconKey:  "__search",
		title:    "Search Games",
		sub:      "All Platforms",
		isSearch: true,
	})
	for _, p := range a.home.platforms {
		iconKey := p.Slug
		if iconKey == "" {
			iconKey = p.RocknixDir
		}
		badge := ""
		badgeOk := false
		badgeWarn := false
		if p.PendingCount > 0 {
			badge = fmt.Sprintf("%d QUEUE", p.PendingCount)
			badgeWarn = true
		} else if p.LocalCount > 0 {
			badge = fmt.Sprintf("%d LOCAL", p.LocalCount)
			badgeOk = true
		}
		tiles = append(tiles, homeTile{
			iconKey:   iconKey,
			title:     p.Name,
			sub:       fmt.Sprintf("%d ROMs", p.RomCount),
			badge:     badge,
			badgeOk:   badgeOk,
			badgeWarn: badgeWarn,
			plat:      p,
		})
	}
	downBadge := ""
	if a.home.localCount > 0 {
		downBadge = fmt.Sprintf("%d LOCAL", a.home.localCount)
	}
	tiles = append(tiles, homeTile{
		iconKey: "__downloaded",
		title:   "Downloaded Games",
		sub:     "On Device Only",
		badge:   downBadge,
		badgeOk: true,
		isDown:  true,
	})
	tiles = append(tiles, homeTile{
		iconKey: "__settings",
		title:   "Settings",
		sub:     a.cfg.DeviceName,
		isSet:   true,
	})
	return tiles
}

func (a *App) reloadHome() {
	plats, _ := a.store.ListPlatforms()
	cnt, _ := a.store.CountLocalRoms()
	a.home.platforms = plats
	a.home.localCount = cnt
	total := a.homeTotalRows()
	if a.home.cursor >= total {
		a.home.cursor = total - 1
	}
	if a.home.cursor < 0 {
		a.home.cursor = 0
	}
	a.clampHomeScroll()
	a.markDirty()
}

func (a *App) clampHomeScroll() {
	h := a.home
	total := a.homeTotalRows()
	if a.homeIsGrid() {
		cols := a.homeGridCols()
		visRows := a.homeGridVisibleRows()
		curRow := h.cursor / cols
		maxRows := (total + cols - 1) / cols
		if curRow < h.scroll {
			h.scroll = curRow
		}
		if curRow >= h.scroll+visRows {
			h.scroll = curRow - visRows + 1
		}
		if h.scroll > maxInt(0, maxRows-visRows) {
			h.scroll = maxInt(0, maxRows-visRows)
		}
		if h.scroll < 0 {
			h.scroll = 0
		}
		return
	}
	vis := a.homeVisibleRows()
	if h.cursor < h.scroll {
		h.scroll = h.cursor
	}
	if h.cursor >= h.scroll+vis {
		h.scroll = h.cursor - vis + 1
	}
	if h.scroll > maxInt(0, total-vis) {
		h.scroll = maxInt(0, total-vis)
	}
	if h.scroll < 0 {
		h.scroll = 0
	}
}

func (a *App) handleHome(act Action) {
	h := a.home
	if h.confirmExit {
		switch act {
		case ActionConfirm:
			h.confirmExit = false
			a.running = false
		case ActionBack:
			h.confirmExit = false
		}
		return
	}
	total := a.homeTotalRows()

	if a.homeIsGrid() {
		cols := a.homeGridCols()
		page := cols * a.homeGridVisibleRows()
		switch act {
		case ActionLeft:
			if h.cursor > 0 {
				h.cursor--
			}
		case ActionRight:
			if h.cursor < total-1 {
				h.cursor++
			}
		case ActionUp:
			if h.cursor-cols >= 0 {
				h.cursor -= cols
			}
		case ActionDown:
			if h.cursor+cols < total {
				h.cursor += cols
			} else if h.cursor/cols < (total-1)/cols {
				h.cursor = total - 1
			}
		case ActionL1:
			h.cursor -= page
			if h.cursor < 0 {
				h.cursor = 0
			}
		case ActionR1:
			h.cursor += page
			if h.cursor >= total {
				h.cursor = total - 1
			}
		case ActionConfirm:
			a.openHomeSelection()
			return
		case ActionX:
			a.triggerSyncAll()
			return
		case ActionY:
			a.triggerRefreshCatalog()
			return
		case ActionSelect:
			a.openSettings()
			return
		case ActionStart:
			if len(a.mgr.Conflicts()) > 0 {
				a.openConflicts()
			} else {
				a.openSettings()
			}
			return
		case ActionBack:
			h.confirmExit = true
			return
		}
		a.clampHomeScroll()
		return
	}

	visible := a.homeVisibleRows()
	switch act {
	case ActionUp:
		if h.cursor > 0 {
			h.cursor--
		}
	case ActionDown:
		if h.cursor < total-1 {
			h.cursor++
		}
	case ActionL1:
		h.cursor -= visible
		if h.cursor < 0 {
			h.cursor = 0
		}
	case ActionR1:
		h.cursor += visible
		if h.cursor >= total {
			h.cursor = total - 1
		}
	case ActionConfirm:
		a.openHomeSelection()
		return
	case ActionX:
		a.triggerSyncAll()
		return
	case ActionY:
		a.triggerRefreshCatalog()
		return
	case ActionSelect:
		a.openSettings()
		return
	case ActionStart:
		if len(a.mgr.Conflicts()) > 0 {
			a.openConflicts()
		} else {
			a.openSettings()
		}
		return
	case ActionBack:
		h.confirmExit = true
		return
	}
	a.clampHomeScroll()
}

func (a *App) openHomeSelection() {
	h := a.home
	downloadedIdx := 2 + len(h.platforms)
	settingsIdx := downloadedIdx + 1
	switch {
	case h.cursor == 0:
		a.openRecent()
	case h.cursor == 1:
		a.openSearch()
	case h.cursor == downloadedIdx:
		a.openGames(0, "Downloaded (On Device)", filterDownloaded)
	case h.cursor == settingsIdx:
		a.openSettings()
	default:
		p := h.platforms[h.cursor-2]
		a.openGames(p.ID, p.Name, filterAll)
	}
}

func (a *App) localPlatDirs() map[int]string {
	plats, _ := a.store.ListPlatforms()
	m := make(map[int]string, len(plats))
	for _, p := range plats {
		dir := p.RocknixDir
		if dir == "" {
			dir = rocknix.ResolvePlatformDir(p.Slug, p.FSSlug, a.cfg.PlatformOverrides)
		}
		m[p.ID] = dir
	}
	return m
}

func (a *App) scanLocalLibrary(ctx context.Context, onProgress func(string)) downloader.LocalScanSummary {
	return a.dl.ScanAndSyncLocalRoms(ctx, a.localPlatDirs(), onProgress)
}

func (a *App) triggerScanLocalLibrary() {
	a.runCancellableTask("Local Library", "Scanning local ROM folders...", true, func(ctx context.Context, progress func(string, string, float64)) {
		sum := a.scanLocalLibrary(ctx, func(msg string) {
			progress("Local Library", msg, -1)
		})
		a.requestReloadHome()
		a.showToast(fmt.Sprintf("Local library: %d linked, %d pruned (%d local)", sum.Linked, sum.Pruned, sum.LocalTotal), colSuccess, 3*time.Second)
	})
}

func (a *App) triggerSyncAll() {
	if !a.cfg.IsConfigured() {
		a.showToast("Not connected to RomM", colWarn, 2*time.Second)
		return
	}
	a.runTask("Manual Sync", "Checking server connection...", func(progress func(string, float64)) {
		ctx := context.Background()
		online, _ := a.mgr.CheckOnline(ctx)
		if !online {
			a.showToast("Offline: cannot sync now (queue saved)", colWarn, 3*time.Second)
			return
		}
		res := a.mgr.SyncAll(ctx, func(msg string) {
			progress(msg, -1)
		})
		a.scanLocalLibrary(ctx, func(msg string) {
			progress(msg, -1)
		})
		a.refreshPendingCount()
		a.requestReloadHome()
		switch {
		case len(res.Conflicts) > 0:
			a.notifyConflicts(res.Conflicts)
		case len(res.Errors) > 0:
			a.showToast(fmt.Sprintf("Sync errors: %d (%s)", len(res.Errors), res.Errors[0]), colDanger, 4*time.Second)
		default:
			a.showToast(fmt.Sprintf("Sync complete: ↑%d ↓%d", res.Uploaded, res.Downloaded), colSuccess, 3*time.Second)
		}
	})
}

func (a *App) triggerRefreshCatalog() {
	a.runTask("Refresh Catalog", "Connecting to RomM...", func(progress func(string, float64)) {
		ctx := context.Background()
		online, _ := a.mgr.CheckOnline(ctx)
		if !online {
			a.showToast("Offline: showing cached library", colWarn, 3*time.Second)
			return
		}
		if err := a.mgr.RefreshCatalog(ctx, func(msg string) {
			progress(msg, -1)
		}); err != nil {
			a.showToast("Catalog error: "+err.Error(), colDanger, 4*time.Second)
			return
		}
		sum := a.scanLocalLibrary(ctx, func(msg string) {
			progress(msg, -1)
		})
		a.requestReloadHome()
		a.showToast(fmt.Sprintf("Library refreshed (%d local)", sum.LocalTotal), colSuccess, 3*time.Second)
	})
}

func (a *App) renderHome(c *gfx.Canvas) {
	a.drawHeader("RomM-Sync")
	h := a.home
	tiles := a.buildHomeTiles()

	if a.homeIsGrid() {
		a.clampHomeScroll()
		cols := a.homeGridCols()
		visRows := a.homeGridVisibleRows()
		totalRows := (len(tiles) + cols - 1) / cols
		hasOverflow := totalRows > visRows
		cardH := a.homeGridCardH(hasOverflow)

		rightPad := homeGridPadX
		if hasOverflow {
			rightPad = homeGridPadX + 10
		}
		cardW := (c.W - homeGridPadX - rightPad - (cols-1)*homeGridGapX) / cols
		iconSize := minInt(cardH-54, cardW*46/100)
		if iconSize < 44 {
			iconSize = 44
		}
		if iconSize > 86 {
			iconSize = 86
		}

		startIdx := h.scroll * cols
		endIdx := minInt(len(tiles), startIdx+visRows*cols)

		for idx := startIdx; idx < endIdx; idx++ {
			t := tiles[idx]
			rel := idx - startIdx
			row := rel / cols
			col := rel % cols
			x := homeGridPadX + col*(cardW+homeGridGapX)
			y := homeGridTopY + row*(cardH+homeGridGapY)
			sel := idx == h.cursor
			bg := colCard
			if sel {
				bg = colCardSel
			}
			c.FillRoundRect(x, y, cardW, cardH, 10, bg)
			accent := gfx.ConsoleAccentColor(t.iconKey)
			c.FillRect(x+10, y+2, cardW-20, 3, accent)
			if sel {
				c.StrokeRoundRect(x, y, cardW, cardH, 10, colAccent)
			}

			// Icon centered cleanly in upper region
			ix := x + (cardW-iconSize)/2
			iy := y + maxInt(8, (cardH-iconSize-40)/2+6)
			gfx.DrawConsoleIcon(c, t.iconKey, ix, iy, iconSize)

			// Corner badge
			if t.badge != "" {
				bgP, fgP := colPanel, colAccent
				if t.badgeWarn {
					bgP, fgP = colWarnDim, colWarn
				} else if t.badgeOk {
					bgP, fgP = colSuccess, colText
				}
				bw := a.fonts.MeasureWidth(t.badge, 9, true) + 12
				c.FillRoundRect(x+cardW-bw-7, y+8, bw, 16, 8, bgP)
				c.DrawText(x+cardW-bw-1, y+19, t.badge, 9, true, fgP)
			}

			// Title + subtitle anchored near bottom of card
			titleCol := colText
			if t.isRecent {
				titleCol = colWarn
			} else if t.isSearch || t.isDown {
				titleCol = colAccent
			}
			titleY := y + cardH - 25
			subY := y + cardH - 9
			titleTxt := a.fonts.Truncate(t.title, 12.5, true, cardW-14)
			tw := a.fonts.MeasureWidth(titleTxt, 12.5, true)
			c.DrawText(x+(cardW-tw)/2, titleY, titleTxt, 12.5, true, titleCol)

			subTxt := a.fonts.Truncate(t.sub, 10.5, false, cardW-14)
			sw := a.fonts.MeasureWidth(subTxt, 10.5, false)
			c.DrawText(x+(cardW-sw)/2, subY, subTxt, 10.5, false, colMuted)
		}

		// Peek strip of the next row below when more rows exist vertically
		if hasOverflow && h.scroll+visRows < totalRows {
			peekStart := (h.scroll + visRows) * cols
			peekEnd := minInt(len(tiles), peekStart+cols)
			peekY := homeGridTopY + visRows*(cardH+homeGridGapY)
			peekH := c.H - homeGridFootH - peekY - 2
			if peekH >= 6 {
				for idx := peekStart; idx < peekEnd; idx++ {
					t := tiles[idx]
					col := idx - peekStart
					x := homeGridPadX + col*(cardW+homeGridGapX)
					c.FillRoundRect(x, peekY, cardW, peekH+8, 8, colCard)
					accent := gfx.ConsoleAccentColor(t.iconKey)
					c.FillRect(x+10, peekY+2, cardW-20, 3, accent)
				}
			}
		}

		// Right-edge scrollbar + row range indicator when > 3 rows
		if hasOverflow {
			trackX := c.W - 12
			trackY := homeGridTopY + 12
			trackH := visRows*cardH + (visRows-1)*homeGridGapY - 24
			if trackH < 40 {
				trackH = 40
			}
			c.FillRoundRect(trackX, trackY, 6, trackH, 3, colCard)
			thumbH := maxInt(24, trackH*visRows/totalRows)
			maxScroll := totalRows - visRows
			thumbY := trackY + (trackH-thumbH)*h.scroll/maxInt(1, maxScroll)
			c.FillRoundRect(trackX, thumbY, 6, thumbH, 3, colAccent)

			upCol := colMuted
			if h.scroll > 0 {
				upCol = colAccent
			}
			dnCol := colMuted
			if h.scroll < maxScroll {
				dnCol = colAccent
			}
			c.DrawText(trackX-1, homeGridTopY+9, "▲", 9, true, upCol)
			c.DrawText(trackX-1, trackY+trackH+11, "▼", 9, true, dnCol)

			rowEnd := minInt(totalRows, h.scroll+visRows)
			ind := fmt.Sprintf("Rows %d-%d / %d", h.scroll+1, rowEnd, totalRows)
			if h.scroll+visRows < totalRows {
				ind = fmt.Sprintf("▼ Rows %d-%d / %d", h.scroll+1, rowEnd, totalRows)
			} else if h.scroll > 0 {
				ind = fmt.Sprintf("▲ Rows %d-%d / %d", h.scroll+1, rowEnd, totalRows)
			}
			iw := a.fonts.MeasureWidth(ind, 9.5, true) + 12
			ix := (c.W - iw) / 2
			iy := c.H - homeGridFootH - 16
			c.FillRoundRect(ix, iy, iw, 14, 7, colHeaderBg)
			c.DrawText(ix+6, iy+10, ind, 9.5, true, colAccent)
		}

		if len(h.platforms) == 0 {
			c.DrawWrappedText(24, c.H-105, c.W-48, 2, "No platforms cached yet. Press Y to refresh your RomM library (requires online connection).", 12.5, false, colMuted)
		}

		legend := "D-Pad: Move  A: Open  X: Sync  Y: Refresh  Sel: Settings  B: Quit"
		if hasOverflow {
			legend = "D-Pad/L1/R1: Scroll  A: Open  X: Sync  Y: Refresh  Sel: Settings"
		}
		if len(a.mgr.Conflicts()) > 0 {
			legend = "A: Open  X: Sync  Start: Conflicts  Sel: Settings  B: Quit"
		}
		a.drawFooter(legend)
		a.renderHomeExitModal(c)
		return
	}

	// List view with console icons
	a.clampHomeScroll()
	visible := a.homeVisibleRows()
	const rowH = 49
	end := minInt(len(tiles), h.scroll+visible)
	for i := h.scroll; i < end; i++ {
		t := tiles[i]
		y := 58 + (i-h.scroll)*(rowH+4)
		sel := i == h.cursor
		bg := colCard
		if sel {
			bg = colCardSel
		}
		c.FillRoundRect(16, y, c.W-32, rowH, 8, bg)
		if sel {
			c.StrokeRoundRect(16, y, c.W-32, rowH, 8, colAccent)
		}
		gfx.DrawConsoleIcon(c, t.iconKey, 24, y+7, 34)

		titleCol := colText
		sub := t.sub
		switch {
		case t.isRecent:
			titleCol = colWarn
			sub = "Resume across devices or download latest cloud save"
		case t.isSearch:
			titleCol = colAccent
			sub = "Search ROMs across all platforms & emulators"
		case t.isDown:
			titleCol = colAccent
			sub = "Games downloaded on this device (offline ready)"
		case t.isSet:
			sub = fmt.Sprintf("Sync options, layout, history, logout (%s)", a.cfg.DeviceName)
		default:
			sub = fmt.Sprintf("ROMs: %d  |  Dir: %s", t.plat.RomCount, t.plat.RocknixDir)
		}
		c.DrawTextClipped(68, y+22, c.W-186, t.title, 15.5, true, titleCol)
		c.DrawTextClipped(68, y+40, c.W-186, sub, 11, false, colMuted)
		if t.badge != "" {
			bgP, fgP := colPanel, colAccent
			if t.badgeWarn {
				bgP, fgP = colWarnDim, colWarn
			} else if t.badgeOk {
				bgP, fgP = colSuccess, colText
			}
			tw := a.fonts.MeasureWidth(t.badge, 11, true) + 16
			c.DrawPill(c.W-30-tw, y+13, t.badge, bgP, fgP, 11)
		}
	}

	if len(h.platforms) == 0 {
		c.DrawWrappedText(24, 175, c.W-48, 3, "No platforms cached yet. Press Y to refresh your RomM library (requires online connection).", 13.5, false, colMuted)
	}

	legend := "A: Open  X: Sync All  Y: Refresh  Sel: Settings  B: Quit"
	if len(a.mgr.Conflicts()) > 0 {
		legend = "A: Open  X: Sync All  Start: Conflicts  Sel: Settings  B: Quit"
	}
	a.drawFooter(legend)
	a.renderHomeExitModal(c)
}

func (a *App) renderHomeExitModal(c *gfx.Canvas) {
	if a.home == nil || !a.home.confirmExit {
		return
	}
	c.FillRect(0, 0, c.W, c.H, colOverlay)
	mw := minInt(440, c.W-48)
	a.mu.Lock()
	pend := a.pendingCnt
	a.mu.Unlock()
	mh := 136
	if pend > 0 {
		mh = 158
	}
	mx := (c.W - mw) / 2
	my := (c.H - mh) / 2
	c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
	c.StrokeRoundRect(mx, my, mw, mh, 12, colAccent)
	c.DrawTextClipped(mx+22, my+34, mw-44, "Exit RomM-Sync?", 17, true, colText)
	c.DrawTextClipped(mx+22, my+62, mw-44, fmt.Sprintf("Return to %s?", platform.DetectForApp(a.cfg.AppDir()).DisplayName), 12.5, false, colMuted)
	if pend > 0 {
		c.DrawTextClipped(mx+22, my+88, mw-44, fmt.Sprintf("%d offline save(s) queued — will sync next time online.", pend), 11, true, colWarn)
	}
	c.DrawTextClipped(mx+22, my+mh-22, mw-44, "A: Exit App    B: Cancel", 12.5, true, colAccent)
}
