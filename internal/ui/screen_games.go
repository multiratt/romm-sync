package ui

import (
	"fmt"

	"romm-sync/internal/store"
	"romm-sync/internal/ui/gfx"
)

type gameFilter int

const (
	filterAll gameFilter = iota
	filterDownloaded
	filterPending
)

func (f gameFilter) label() string {
	switch f {
	case filterDownloaded:
		return "Local Only"
	case filterPending:
		return "Pending Sync"
	default:
		return "All Games"
	}
}

type gamesState struct {
	platformID int
	title      string
	filter     gameFilter
	search     string
	roms       []store.Rom
	cursor     int
	scroll     int
}

func (a *App) gamesVisibleRows() int {
	return maxInt(5, (a.canvas.H-110)/40)
}

func (a *App) openGames(platformID int, title string, filter gameFilter) {
	a.games = &gamesState{
		platformID: platformID,
		title:      title,
		filter:     filter,
	}
	a.reloadGames()
	a.pushScreen(ScreenGames)
}

func (a *App) reloadGames() {
	g := a.games
	roms, _ := a.store.ListRoms(store.RomFilter{
		PlatformID:     g.platformID,
		DownloadedOnly: g.filter == filterDownloaded,
		PendingOnly:    g.filter == filterPending,
		Search:         g.search,
	})
	g.roms = roms
	if g.cursor >= len(roms) {
		g.cursor = len(roms) - 1
	}
	if g.cursor < 0 {
		g.cursor = 0
	}
	if g.scroll > g.cursor {
		g.scroll = g.cursor
	}
	a.prefetchNearbyCovers()
	a.markDirty()
}

func (a *App) prefetchNearbyCovers() {
	g := a.games
	if g == nil || len(g.roms) == 0 {
		return
	}
	start := maxInt(0, g.cursor-1)
	end := minInt(len(g.roms), g.cursor+3)
	for i := start; i < end; i++ {
		a.ensureCoverAsync(g.roms[i])
	}
}

func (a *App) handleGames(act Action) {
	g := a.games
	visible := a.gamesVisibleRows()
	switch act {
	case ActionBack:
		a.popScreen()
	case ActionUp:
		if g.cursor > 0 {
			g.cursor--
		}
		if g.cursor < g.scroll {
			g.scroll = g.cursor
		}
		a.prefetchNearbyCovers()
	case ActionDown:
		if g.cursor < len(g.roms)-1 {
			g.cursor++
		}
		if g.cursor >= g.scroll+visible {
			g.scroll = g.cursor - visible + 1
		}
		a.prefetchNearbyCovers()
	case ActionL1:
		g.cursor -= visible
		if g.cursor < 0 {
			g.cursor = 0
		}
		if g.cursor < g.scroll {
			g.scroll = g.cursor
		}
		a.prefetchNearbyCovers()
	case ActionR1:
		g.cursor += visible
		if g.cursor >= len(g.roms) {
			g.cursor = len(g.roms) - 1
		}
		if g.cursor >= g.scroll+visible {
			g.scroll = g.cursor - visible + 1
		}
		a.prefetchNearbyCovers()
	case ActionY:
		g.filter = (g.filter + 1) % 3
		g.cursor = 0
		g.scroll = 0
		a.reloadGames()
	case ActionX:
		a.openOSK("Search Games", g.search, false, func(v string) {
			g.search = v
			g.cursor = 0
			g.scroll = 0
			a.reloadGames()
		})
	case ActionSelect:
		if len(g.roms) > 0 && g.roms[g.cursor].IsLocal {
			a.openDeleteRomModal(g.roms[g.cursor])
		}
	case ActionConfirm:
		if len(g.roms) > 0 {
			a.openDetail(g.roms[g.cursor].ID, true)
		}
	}
}

func (a *App) renderGames(c *gfx.Canvas) {
	g := a.games
	hdr := g.title
	if g.search != "" {
		hdr += fmt.Sprintf(" [%s]", g.search)
	}
	a.drawHeader(hdr)

	c.DrawText(16, 62, fmt.Sprintf("Filter: %s  (%d games)", g.filter.label(), len(g.roms)), 12, true, colAccent)

	rightW := clampRightPane(c.W)
	listW := c.W - rightW - 42
	visible := a.gamesVisibleRows()
	const rowH = 38

	end := g.scroll + visible
	if end > len(g.roms) {
		end = len(g.roms)
	}
	for i := g.scroll; i < end; i++ {
		r := g.roms[i]
		y := 72 + (i-g.scroll)*(rowH+2)
		sel := i == g.cursor
		bg := colCard
		if sel {
			bg = colCardSel
		}
		c.FillRoundRect(14, y, listW, rowH, 6, bg)
		if sel {
			c.StrokeRoundRect(14, y, listW, rowH, 6, colAccent)
		}
		c.DrawTextClipped(24, y+24, listW-86, r.Name, 13.5, sel, colText)
		if r.PendingCount > 0 {
			c.DrawPill(14+listW-62, y+9, "QUEUE", colWarnDim, colWarn, 10)
		} else if r.IsLocal {
			c.DrawPill(14+listW-62, y+9, "LOCAL", colSuccess, colText, 10)
		}
	}

	if len(g.roms) == 0 {
		c.DrawWrappedText(24, 130, listW-24, 3, "No games match this filter.", 14, false, colMuted)
	}

	// Right pane: cover preview & metadata
	rx := 14 + listW + 14
	rh := c.H - 118
	c.FillRoundRect(rx, 72, rightW, rh, 10, colPanel)
	c.StrokeRoundRect(rx, 72, rightW, rh, 10, colBorder)
	if len(g.roms) > 0 {
		r := g.roms[g.cursor]
		coverSize := minInt(rightW-20, rh-165)
		if coverSize < 120 {
			coverSize = 120
		}
		cx := rx + (rightW-coverSize)/2
		if img := a.cachedImage(a.getLocalCoverPath(r.ID, r.LocalCoverPath)); img != nil {
			c.BlitImageFit(img, cx, 82, coverSize, coverSize)
		} else {
			c.FillRoundRect(cx, 82, coverSize, coverSize, 8, colCard)
			label := "NO COVER"
			if a.mgr.IsOnline() && r.CoverURL != "" {
				label = "LOADING..."
			}
			tw := a.fonts.MeasureWidth(label, 12, true)
			c.DrawText(cx+(coverSize-tw)/2, 82+coverSize/2+4, label, 12, true, colMuted)
		}
		ty := 102 + coverSize
		c.DrawWrappedText(rx+12, ty, rightW-24, 2, r.Name, 13.5, true, colText)
		ty += 42
		c.DrawTextClipped(rx+12, ty, rightW-24, fmt.Sprintf("Platform: %s", r.PlatformSlug), 11, false, colMuted)
		ty += 18
		if r.FSSizeBytes > 0 {
			c.DrawTextClipped(rx+12, ty, rightW-24, fmt.Sprintf("Size: %s", formatBytes(r.FSSizeBytes)), 11, false, colMuted)
			ty += 20
		}
		if r.IsLocal {
			c.DrawTextClipped(rx+12, ty, rightW-24, "Ready offline", 11, true, colSuccess)
		} else {
			c.DrawTextClipped(rx+12, ty, rightW-24, "On RomM server", 11, false, colAccent)
		}
		if r.PendingCount > 0 {
			c.DrawTextClipped(rx+12, ty+18, rightW-24, fmt.Sprintf("%d queued upload(s)", r.PendingCount), 11, true, colWarn)
		}
	}

	footer := "A: Open  X: Search  Y: Filter  L1/R1: Page  B: Back"
	if len(g.roms) > 0 && g.roms[g.cursor].IsLocal {
		footer = "A: Open  X: Search  Y: Filter  Sel: Delete Local  B: Back"
	}
	a.drawFooter(footer)
}
