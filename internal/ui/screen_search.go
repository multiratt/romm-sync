package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"romm-sync/internal/store"
	"romm-sync/internal/ui/gfx"
)

type searchState struct {
	query         string
	localOnly     bool
	roms          []store.Rom
	platByID      map[int]store.Platform
	cursor        int
	scroll        int
	searchingSrv  bool
	openedInitial bool
}

func (a *App) searchVisibleRows() int {
	return maxInt(5, (a.canvas.H-120)/46)
}

func (a *App) openSearch() {
	platMap := map[int]store.Platform{}
	if plats, err := a.store.ListPlatforms(); err == nil {
		for _, p := range plats {
			platMap[p.ID] = p
		}
	}
	a.search = &searchState{
		platByID: platMap,
	}
	a.reloadSearch(false)
	a.pushScreen(ScreenSearch)
	// Prompt OSK immediately so user can start searching right away.
	a.openOSK("Universal Search (All Platforms)", "", false, func(v string) {
		a.search.query = strings.TrimSpace(v)
		a.search.cursor = 0
		a.search.scroll = 0
		a.search.openedInitial = true
		a.reloadSearch(len(a.search.query) >= 2)
	})
}

func (a *App) searchPlatformAndCore(r store.Rom) (platName, core string) {
	s := a.search
	platDir := r.PlatformDir
	if s != nil {
		if p, ok := s.platByID[r.PlatformID]; ok {
			platName = p.Name
			if platDir == "" {
				platDir = p.RocknixDir
			}
		}
	}
	if platName == "" {
		platName = r.PlatformSlug
	}
	if platName == "" {
		platName = "Unknown"
	}
	if platDir == "" {
		platDir = r.PlatformSlug
	}
	core = a.mgr.ActiveCoreFor(platDir, r.FSName, r.CoreOverride)
	if core == "" {
		core = "retroarch"
	}
	return platName, core
}

func (a *App) reloadSearch(tryServer bool) {
	s := a.search
	if s == nil {
		return
	}
	roms, _ := a.store.ListRoms(store.RomFilter{
		DownloadedOnly: s.localOnly,
		Search:         s.query,
	})
	s.roms = roms
	if s.cursor >= len(roms) {
		s.cursor = maxInt(0, len(roms)-1)
	}
	if s.scroll > s.cursor {
		s.scroll = s.cursor
	}
	a.prefetchSearchCovers()
	a.markDirty()

	if tryServer && !s.localOnly && a.mgr.IsOnline() && len(s.query) >= 2 && len(roms) == 0 {
		a.searchServerAsync(s.query)
	}
}

func (a *App) searchServerAsync(query string) {
	s := a.search
	if s == nil || s.searchingSrv || !a.mgr.IsOnline() {
		return
	}
	s.searchingSrv = true
	a.markDirty()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		page, err := a.client.GetRoms(ctx, 0, 50, 0, query)
		if err == nil && page != nil && len(page.Items) > 0 {
			var toUpsert []store.Rom
			for _, rr := range page.Items {
				toUpsert = append(toUpsert, store.Rom{
					ID:           rr.ID,
					PlatformID:   rr.PlatformID,
					PlatformSlug: rr.PlatformSlug,
					Name:         rr.EffectiveName(),
					FSName:       rr.FSName,
					FSNameNoExt:  rr.FSNameNoExt,
					FSSizeBytes:  rr.FSSizeBytes,
					CoverURL:     rr.BestCover(),
					MultiFile:    rr.HasMultipleFiles,
					Summary:      rr.Summary,
					UpdatedAt:    rr.UpdatedAt,
				})
			}
			_ = a.store.UpsertRoms(toUpsert)
		}
		a.mu.Lock()
		if a.search == s {
			s.searchingSrv = false
			if s.query == query {
				roms, _ := a.store.ListRoms(store.RomFilter{
					DownloadedOnly: s.localOnly,
					Search:         s.query,
				})
				s.roms = roms
				if s.cursor >= len(roms) {
					s.cursor = maxInt(0, len(roms)-1)
				}
				if s.scroll > s.cursor {
					s.scroll = s.cursor
				}
			}
			a.dirty = true
		}
		a.mu.Unlock()
		a.prefetchSearchCovers()
	}()
}

func (a *App) prefetchSearchCovers() {
	s := a.search
	if s == nil || len(s.roms) == 0 {
		return
	}
	start := maxInt(0, s.cursor-1)
	end := minInt(len(s.roms), s.cursor+3)
	for i := start; i < end; i++ {
		a.ensureCoverAsync(s.roms[i])
	}
}

func (a *App) handleSearch(act Action) {
	s := a.search
	if s == nil {
		a.popScreen()
		return
	}
	visible := a.searchVisibleRows()
	switch act {
	case ActionBack:
		a.popScreen()
	case ActionUp:
		if s.cursor > 0 {
			s.cursor--
		}
		if s.cursor < s.scroll {
			s.scroll = s.cursor
		}
		a.prefetchSearchCovers()
	case ActionDown:
		if s.cursor < len(s.roms)-1 {
			s.cursor++
		}
		if s.cursor >= s.scroll+visible {
			s.scroll = s.cursor - visible + 1
		}
		a.prefetchSearchCovers()
	case ActionL1, ActionR1:
		s.localOnly = !s.localOnly
		s.cursor = 0
		s.scroll = 0
		a.reloadSearch(false)
	case ActionX:
		a.openOSK("Universal Search (All Platforms)", s.query, false, func(v string) {
			s.query = strings.TrimSpace(v)
			s.cursor = 0
			s.scroll = 0
			a.reloadSearch(len(s.query) >= 2)
		})
	case ActionY:
		if a.mgr.IsOnline() && len(s.query) >= 2 {
			a.searchServerAsync(s.query)
		} else {
			a.reloadSearch(false)
		}
	case ActionSelect:
		if len(s.roms) > 0 && s.roms[s.cursor].IsLocal {
			a.openDeleteRomModal(s.roms[s.cursor])
		}
	case ActionConfirm:
		if len(s.roms) > 0 {
			a.openDetail(s.roms[s.cursor].ID, true)
		}
	}
}

func (a *App) renderSearch(c *gfx.Canvas) {
	s := a.search
	if s == nil {
		return
	}
	a.drawHeader("Universal Search")

	// Search bar
	barCol := colCardSel
	qText := s.query
	qCol := colText
	if qText == "" {
		qText = "Press X to search by game name, file, or platform..."
		qCol = colMuted
	}
	rightW := clampRightPane(c.W)
	listW := c.W - rightW - 42

	c.FillRoundRect(14, 52, listW, 30, 6, barCol)
	c.StrokeRoundRect(14, 52, listW, 30, 6, colAccent)
	c.DrawTextClipped(24, 71, listW-20, qText, 12, qText != "", qCol)

	scopeLbl := "All Platforms"
	if s.localOnly {
		scopeLbl = "Local Only"
	}
	statusTxt := fmt.Sprintf("%s  |  %d results", scopeLbl, len(s.roms))
	if s.searchingSrv {
		statusTxt += "  (searching server...)"
	}
	c.DrawTextClipped(16, 97, listW, statusTxt, 10.5, true, colAccent)

	visible := a.searchVisibleRows()
	const rowH = 44
	topY := 104
	end := minInt(len(s.roms), s.scroll+visible)
	for i := s.scroll; i < end; i++ {
		r := s.roms[i]
		y := topY + (i-s.scroll)*(rowH+2)
		sel := i == s.cursor
		bg := colCard
		if sel {
			bg = colCardSel
		}
		c.FillRoundRect(14, y, listW, rowH, 6, bg)
		if sel {
			c.StrokeRoundRect(14, y, listW, rowH, 6, colAccent)
		}

		badgeTxt := "CLOUD"
		badgeBg, badgeFg := colPanel, colMuted
		if r.IsLocal {
			badgeTxt = "LOCAL"
			badgeBg, badgeFg = colSuccess, colText
		}
		bw := a.fonts.MeasureWidth(badgeTxt, 9, true) + 12
		c.FillRoundRect(14+listW-bw-6, y+6, bw, 15, 7, badgeBg)
		c.DrawText(14+listW-bw, y+17, badgeTxt, 9, true, badgeFg)

		platName, core := a.searchPlatformAndCore(r)
		c.DrawTextClipped(22, y+19, listW-bw-24, r.Name, 12.5, true, colText)
		c.DrawTextClipped(22, y+36, listW-16, fmt.Sprintf("%s  ·  %s", platName, core), 10.5, false, colAccent)
	}

	if len(s.roms) == 0 {
		msg := "No matching games found."
		if s.searchingSrv {
			msg = "Searching RomM server..."
		} else if !a.mgr.IsOnline() && s.query != "" {
			msg = "No cached matches offline. Connect & press Y to search server."
		}
		c.DrawWrappedText(22, topY+24, listW-16, 3, msg, 12, false, colMuted)
	}

	// Right preview pane
	rx := c.W - rightW - 14
	ry := 52
	rh := c.H - ry - 44
	c.FillRoundRect(rx, ry, rightW, rh, 10, colPanel)
	c.StrokeRoundRect(rx, ry, rightW, rh, 10, colBorder)
	if len(s.roms) > 0 {
		sel := s.roms[s.cursor]
		platName, core := a.searchPlatformAndCore(sel)
		covH := minInt(rh-116, rightW-20)
		if covH < 80 {
			covH = 80
		}
		if img := a.cachedImage(a.getLocalCoverPath(sel.ID, sel.LocalCoverPath)); img != nil {
			c.BlitImageFit(img, rx+10, ry+10, rightW-20, covH)
		} else {
			c.FillRoundRect(rx+10, ry+10, rightW-20, covH, 8, colCard)
			iconKey := sel.PlatformSlug
			if p, ok := s.platByID[sel.PlatformID]; ok && p.RocknixDir != "" {
				iconKey = p.RocknixDir
			}
			iconSz := minInt(64, covH-20)
			gfx.DrawConsoleIcon(c, iconKey, rx+(rightW-iconSz)/2, ry+10+(covH-iconSz)/2, iconSz)
		}

		ty := ry + covH + 26
		c.DrawWrappedText(rx+12, ty, rightW-24, 2, sel.Name, 12.5, true, colText)
		c.DrawTextClipped(rx+12, ty+36, rightW-24, "Platform: "+platName, 10.5, false, colAccent)
		c.DrawTextClipped(rx+12, ty+52, rightW-24, "Emulator: "+core, 10.5, false, colText)
		c.DrawTextClipped(rx+12, ty+68, rightW-24, "Size: "+formatBytes(sel.FSSizeBytes), 10.5, false, colMuted)
		stTxt := "Cloud Only (Press A to Download)"
		stCol := colMuted
		if sel.IsLocal {
			stTxt = "Downloaded on Device"
			stCol = colSuccess
		}
		c.DrawTextClipped(rx+12, ty+84, rightW-24, stTxt, 10.5, true, stCol)
	} else {
		c.DrawTextClipped(rx+16, ry+40, rightW-32, "No Game Selected", 12, false, colMuted)
	}

	legend := "A: Open  X: Search  L1/R1: Scope  Y: Server  B: Back"
	if len(s.roms) > 0 && s.roms[s.cursor].IsLocal {
		legend = "A: Open  X: Search  L1/R1: Scope  Sel: Del ROM  B: Back"
	}
	a.drawFooter(legend)
}
