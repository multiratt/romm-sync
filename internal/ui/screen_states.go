package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
	"romm-sync/internal/ui/gfx"
)

type statesState struct {
	rom         store.Rom
	platDir     string
	core        string
	entries     []syncer.StateEntry
	cursor      int
	scroll      int
	thumbDir    string
	loading     bool
	statusMsg   string
	delMenuOpen bool
	delCursor   int
	delItems    []savePopupAction
	confirmAct  string
	confirmText string
}

func (a *App) openStates(rom store.Rom, platDir, core string) {
	st := &statesState{
		rom:       rom,
		platDir:   platDir,
		core:      core,
		thumbDir:  filepath.Join(a.cfg.CacheDir(), "state_thumbs", fmt.Sprintf("%d", rom.ID)),
		loading:   true,
		statusMsg: "Loading states...",
	}
	a.states = st
	a.pushScreen(ScreenStates)
	a.refreshStatesList()
}

func (a *App) refreshStatesList() {
	s := a.states
	go func() {
		ctx := context.Background()
		online := a.mgr.IsOnline()
		entries, err := a.mgr.BuildStateCatalogForRom(ctx, s.rom.ID, online)
		for i := range entries {
			if online {
				syncStateEntryThumb(ctx, a.client, s.thumbDir, &entries[i])
			}
		}
		a.mu.Lock()
		s.entries = entries
		s.loading = false
		if err != nil {
			s.statusMsg = "Offline / server err: showing local states"
		} else if len(entries) == 0 {
			s.statusMsg = "No save states yet. Save inside a game to sync!"
		} else {
			s.statusMsg = ""
		}
		if s.cursor >= len(entries) {
			s.cursor = 0
		}
		a.dirty = true
		a.mu.Unlock()
	}()
}

func (a *App) statesVisibleRows() int {
	return maxInt(4, (a.canvas.H-100)/48)
}

func (a *App) handleStates(act Action) {
	s := a.states
	if s.confirmAct != "" {
		switch act {
		case ActionBack:
			s.confirmAct = ""
		case ActionConfirm:
			chosen := s.confirmAct
			s.confirmAct = ""
			if len(s.entries) > 0 {
				a.execStatesScreenDelete(s.entries[s.cursor], chosen)
			}
		}
		return
	}
	if s.delMenuOpen {
		switch act {
		case ActionBack:
			s.delMenuOpen = false
		case ActionUp:
			if s.delCursor > 0 {
				s.delCursor--
			}
		case ActionDown:
			if s.delCursor < len(s.delItems)-1 {
				s.delCursor++
			}
		case ActionConfirm:
			if len(s.delItems) == 0 || len(s.entries) == 0 {
				s.delMenuOpen = false
				return
			}
			chosen := s.delItems[s.delCursor].id
			s.delMenuOpen = false
			if chosen == "cancel" {
				return
			}
			s.confirmAct = chosen
			s.confirmText = stateDeleteConfirmText(s.entries[s.cursor], chosen)
		}
		return
	}
	visible := a.statesVisibleRows()
	switch act {
	case ActionBack:
		a.popScreen()
	case ActionUp:
		if s.cursor > 0 {
			s.cursor--
			if s.cursor < s.scroll {
				s.scroll = s.cursor
			}
			if s.cursor >= s.scroll+visible {
				s.scroll = s.cursor - visible + 1
			}
		}
	case ActionDown:
		if s.cursor < len(s.entries)-1 {
			s.cursor++
			if s.cursor >= s.scroll+visible {
				s.scroll = s.cursor - visible + 1
			}
			if s.cursor < s.scroll {
				s.scroll = s.cursor
			}
		}
	case ActionConfirm:
		if len(s.entries) == 0 {
			return
		}
		e := s.entries[s.cursor]
		if e.Compatibility == syncer.CompatMismatch {
			a.showToast("Warning: state core "+e.ServerCore+" not installed", colWarn, 3*time.Second)
		}
		eCopy := e
		a.launchOrPickLocalRom(syncer.LaunchRequest{
			RomID:     s.rom.ID,
			LoadState: &eCopy,
		}, false)
	case ActionX:
		a.runTask("Sync States", "Syncing save states with RomM...", func(progress func(string, float64)) {
			ctx := context.Background()
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot upload states now", colWarn, 3*time.Second)
				return
			}
			res := a.mgr.SyncRom(ctx, s.rom.ID)
			a.refreshPendingCount()
			a.refreshStatesList()
			if len(res.Conflicts) > 0 {
				a.showToast(fmt.Sprintf("%d conflict(s) - check Home", len(res.Conflicts)), colWarn, 4*time.Second)
			} else if len(res.Errors) > 0 {
				a.showToast("Error: "+res.Errors[0], colDanger, 4*time.Second)
			} else {
				a.showToast(fmt.Sprintf("States synced: ↑%d ↓%d", res.Uploaded, res.Downloaded), colSuccess, 3*time.Second)
			}
		})
	case ActionY:
		if len(s.entries) == 0 {
			return
		}
		e := s.entries[s.cursor]
		if !e.HasServer {
			a.showToast("State is local-only", colMuted, 2*time.Second)
			return
		}
		a.runTask("Download State", e.DisplayName, func(progress func(string, float64)) {
			_, err := syncer.DownloadSingleState(context.Background(), a.client, a.store, s.rom.ID, s.platDir, s.rom.RomStem, e, syncer.StateSyncConfig{
				DeviceID: a.cfg.DeviceID, BackupKeepCount: a.cfg.BackupKeepCount, Paths: a.mgr.Paths(),
			})
			if err != nil {
				a.showToast("Download failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.refreshStatesList()
			a.showToast("Downloaded "+e.DisplayName, colSuccess, 2*time.Second)
		})
	case ActionSelect:
		if len(s.entries) == 0 {
			return
		}
		s.delItems = buildDeleteStateActions(s.entries[s.cursor])
		s.delCursor = 0
		s.delMenuOpen = true
	}
}

func (a *App) execStatesScreenDelete(entry syncer.StateEntry, action string) {
	s := a.states
	a.runTask("Deleting State", entry.DisplayName, func(progress func(string, float64)) {
		ctx := context.Background()
		switch action {
		case "del_local":
			if err := a.mgr.DeleteLocalState(s.rom.ID, entry); err != nil {
				a.showToast("Delete failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Local state deleted (backed up)", colWarn, 3*time.Second)
		case "del_server":
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot delete server state", colWarn, 3*time.Second)
				return
			}
			if err := a.mgr.DeleteServerState(ctx, s.rom.ID, entry); err != nil {
				a.showToast("Server delete failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast(fmt.Sprintf("Deleted server state #%d", entry.ServerID), colWarn, 3*time.Second)
		case "del_both":
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot delete server state", colWarn, 3*time.Second)
				return
			}
			if err := a.mgr.DeleteServerState(ctx, s.rom.ID, entry); err != nil {
				a.showToast("Server delete failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			if err := a.mgr.DeleteLocalState(s.rom.ID, entry); err != nil {
				a.showToast("Local delete failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Deleted state (local backed up)", colWarn, 3*time.Second)
		}
		a.refreshPendingCount()
		a.refreshStatesList()
	})
}

func (a *App) renderStates(c *gfx.Canvas) {
	s := a.states
	a.drawHeader("Save States: " + s.rom.Name)

	if len(s.entries) == 0 {
		msg := s.statusMsg
		if msg == "" {
			msg = "No save states found."
		}
		c.DrawWrappedText(24, 120, c.W-48, 4, msg, 14, false, colMuted)
	} else {
		rightW := clampRightPane(c.W)
		listW := c.W - rightW - 44
		visible := a.statesVisibleRows()
		end := minInt(len(s.entries), s.scroll+visible)

		for i := s.scroll; i < end; i++ {
			e := s.entries[i]
			y := 58 + (i-s.scroll)*48
			sel := i == s.cursor
			bg := colCard
			if sel {
				bg = colCardSel
			}
			c.FillRoundRect(16, y, listW, 44, 7, bg)
			if sel {
				c.StrokeRoundRect(16, y, listW, 44, 7, colAccent)
			}
			src := "LOCAL ONLY"
			srcCol := colWarn
			switch {
			case e.InSync:
				src = "BOTH·SYNC"
				srcCol = colSuccess
			case e.HasLocal && e.HasServer:
				src = "BOTH·DIFF"
				srcCol = colWarn
			case e.HasServer:
				src = "SERVER ONLY"
				srcCol = colAccent
			}
			sw := a.fonts.MeasureWidth(src, 9, true) + 14
			title := e.DisplayName
			if e.HasServer && e.ServerID > 0 {
				title = fmt.Sprintf("%s  #%d", title, e.ServerID)
			}
			c.DrawTextClipped(28, y+19, listW-sw-24, title, 13, true, colText)
			c.DrawPill(16+listW-sw-6, y+8, src, colBg, srcCol, 9)
			ts := e.LocalModTime
			if e.HasServer && !e.ServerModTime.IsZero() {
				ts = e.ServerModTime
			}
			meta := ""
			if !ts.IsZero() {
				meta = ts.Local().Format("2006-01-02 15:04")
			}
			if e.DeviceLabel != "" {
				if meta != "" {
					meta += " · "
				}
				meta += e.DeviceLabel
			}
			coreLbl := e.ServerCore
			if coreLbl == "" {
				coreLbl = e.LocalCore
			}
			if coreLbl != "" {
				if meta != "" {
					meta += " · "
				}
				meta += coreLbl
			} else if e.HasLocal {
				if meta != "" {
					meta += " · "
				}
				meta += formatBytes(e.LocalSize)
			}
			c.DrawTextClipped(28, y+36, listW-22, meta, 10, false, colMuted)
			if e.CompatBadge != "" {
				cbw := a.fonts.MeasureWidth(e.CompatBadge, 8.5, true) + 12
				c.DrawPill(16+listW-cbw-6, y+24, e.CompatBadge, colDanger, colText, 8.5)
			}
		}

		// Right pane: thumbnail + details + compatibility badge
		e := s.entries[s.cursor]
		rx := 16 + listW + 12
		rh := c.H - 104
		c.FillRoundRect(rx, 58, rightW, rh, 10, colPanel)
		c.StrokeRoundRect(rx, 58, rightW, rh, 10, colBorder)
		thumbH := minInt(180, rightW*3/4)
		if img := a.cachedImage(e.LocalThumbPath); img != nil {
			c.BlitImageFit(img, rx+12, 70, rightW-24, thumbH)
		} else {
			c.FillRoundRect(rx+12, 70, rightW-24, thumbH, 8, colCard)
			tw := a.fonts.MeasureWidth("NO PREVIEW", 12, true)
			c.DrawText(rx+(rightW-tw)/2, 70+thumbH/2+4, "NO PREVIEW", 12, true, colMuted)
		}

		y := 92 + thumbH
		c.DrawTextClipped(rx+14, y, rightW-28, e.DisplayName, 16, true, colText)
		y += 22
		switch e.Compatibility {
		case syncer.CompatMatch:
			c.DrawPill(rx+14, y-12, "CORE MATCH", colSuccess, colText, 10.5)
		case syncer.CompatSwitchable:
			c.DrawPill(rx+14, y-12, "AUTO-SWITCH: "+e.ServerCore, colAccent, colBg, 10)
		case syncer.CompatMismatch:
			c.DrawPill(rx+14, y-12, "CORE MISSING: "+e.ServerCore, colDanger, colText, 10)
		}
		y += 26
		if e.HasServer {
			c.DrawTextClipped(rx+14, y, rightW-28, "Server: "+e.ServerModTime.Local().Format("2006-01-02 15:04"), 11, false, colMuted)
			y += 18
			dev := e.DeviceLabel
			if dev == "" {
				dev = shortStr(e.ServerDevice, 12)
			}
			c.DrawTextClipped(rx+14, y, rightW-28, fmt.Sprintf("ID #%d  %s", e.ServerID, formatBytes(e.ServerSize)), 10.5, false, colMuted)
			y += 18
			c.DrawTextClipped(rx+14, y, rightW-28, "From: "+dev, 10.5, true, colAccent)
			y += 18
		} else if e.DeviceLabel != "" {
			c.DrawTextClipped(rx+14, y, rightW-28, "From: "+e.DeviceLabel, 10.5, true, colAccent)
			y += 18
		}
		if e.HasLocal {
			c.DrawTextClipped(rx+14, y, rightW-28, "Local:  "+e.LocalModTime.Local().Format("2006-01-02 15:04"), 11, false, colMuted)
			y += 18
			c.DrawTextClipped(rx+14, y, rightW-28, fmt.Sprintf("Local size: %s", formatBytes(e.LocalSize)), 11, false, colMuted)
			y += 18
		}
		if e.HasLocal && !e.HasServer {
			c.DrawTextClipped(rx+14, y, rightW-28, "Local only — press X to upload", 10.5, false, colWarn)
		} else if !e.HasLocal && e.HasServer {
			c.DrawTextClipped(rx+14, y, rightW-28, "Server only — press A/Y to pull", 10.5, false, colAccent)
		} else if e.HasLocal && e.HasServer && !e.InSync {
			c.DrawTextClipped(rx+14, y, rightW-28, "Differs from server — sync/resolve", 10.5, false, colWarn)
		}
	}

	if s.delMenuOpen {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(360, c.W-60)
		itemH := 34
		mh := 42 + len(s.delItems)*(itemH+4) + 12
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, colDanger)
		c.DrawTextClipped(mx+18, my+26, mw-36, "Delete Save State", 15, true, colDanger)
		for i, it := range s.delItems {
			y := my + 38 + i*(itemH+4)
			sel := i == s.delCursor
			bg := colCard
			if sel {
				bg = colCardSel
			}
			c.FillRoundRect(mx+14, y, mw-28, itemH, 6, bg)
			if sel {
				c.StrokeRoundRect(mx+14, y, mw-28, itemH, 6, colDanger)
			}
			tc := colText
			if it.warn {
				tc = colDanger
			}
			c.DrawTextClipped(mx+26, y+22, mw-52, it.label, 12.5, true, tc)
		}
	}

	if s.confirmAct != "" {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(480, c.W-40)
		mh := 156
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, colDanger)
		c.DrawTextClipped(mx+22, my+32, mw-44, "Confirm Delete State", 16.5, true, colDanger)
		c.DrawWrappedText(mx+22, my+58, mw-44, 3, s.confirmText, 12, false, colText)
		c.DrawTextClipped(mx+22, my+136, mw-44, "A: Confirm Delete    B: Cancel", 12, true, colAccent)
	}

	a.drawFooter("A: Load & Play  X: Sync  Y: Download  Sel: Delete  B: Back")
}

func shortStr(s string, max int) string {
	if s == "" {
		return "-"
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
