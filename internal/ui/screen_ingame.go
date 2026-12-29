package ui

import (
	"context"
	"fmt"
	"image/color"
	"log"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"romm-sync/internal/rocknix"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
	"romm-sync/internal/ui/sdl2"
)

// showInGameMenu displays the RomM-Sync In-Game Menu overlay while RetroArch is paused.
// Called on the main locked OS thread; opens & closes its own SDL2 display cleanly.
func (a *App) showInGameMenu(rom store.Rom, platDir, core string, session rocknix.SessionStateContext) rocknix.InGameChoice {
	disp, err := a.openDisplayAndSyncCanvas()
	if err != nil {
		log.Printf("ERROR: in-game menu OpenDisplay failed: %v", err)
		return rocknix.InGameChoice{Action: rocknix.InGameResume}
	}
	defer disp.Close()

	targetSlot := session.TargetSlot
	if targetSlot < rocknix.StateSlotAuto || targetSlot > 9 {
		targetSlot = 0
	}
	userChanged := session.UserChangedSlot
	menuBtnLabel := rocknix.DetectMenuButtonLabel(uint16(a.cfg.CustomMenuKeycode))
	cursor := 0
	confirmQuit := false
	loadMode := false
	loadCursor := 0
	delMenuOpen := false
	delCursor := 0
	var delItems []savePopupAction
	delConfirmAct := ""
	delConfirmText := ""
	var stateEntries []syncer.StateEntry
	loadingStates := false
	statusMsg := ""
	thumbDir := filepath.Join(a.cfg.CacheDir(), "state_thumbs", fmt.Sprintf("%d", rom.ID))
	input := InputMapper{SwapAB: a.input.SwapAB, NavMap: a.input.NavMap}
	isOnline := a.mgr.IsOnline()
	onlineCh := make(chan bool, 1)
	if a.cfg.IsConfigured() {
		go func() {
			pctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			ok, _ := a.mgr.CheckOnline(pctx)
			select {
			case onlineCh <- ok:
			default:
			}
		}()
	}

	var mu struct {
		dirty bool
	}
	mu.dirty = true

	// Menu items in the requested order:
	// 1. Resume Game
	// 2. Save State (Left/Right selects Auto / Slot 0..9)
	// 3. Load State
	// 4. Save & Quit (saves back to loaded state/slot unless changed)
	// 5. RetroArch Settings
	// 6. Quit Game (confirm)
	activeProf := a.cfg.EffectiveInputProfile(a.connectedControllerNames())
	menuItems := activeProf.CustomMenuItems
	itemCount := len(menuItems)

	cycleSlot := func(delta int) {
		// Cycle order: Auto (-1) -> 0 -> 1 -> ... -> 9 -> Auto (-1)
		const total = 11
		idx := targetSlot + 1
		idx = (idx + delta + total) % total
		targetSlot = idx - 1
		userChanged = true
	}

	formatTarget := func() string {
		if session.LoadedCustom && session.LoadedServerStateID > 0 && !userChanged {
			return fmt.Sprintf("< %s >", session.LoadedLabel)
		}
		if targetSlot == rocknix.StateSlotAuto {
			return "< Auto >"
		}
		return fmt.Sprintf("< Slot %d >", targetSlot)
	}

	fetchStates := func() {
		loadingStates = true
		statusMsg = "Loading states..."
		entries, _ := a.mgr.BuildStateCatalogForRom(context.Background(), rom.ID, a.mgr.IsOnline())
		if a.mgr.IsOnline() {
			for i := range entries {
				syncStateEntryThumb(context.Background(), a.client, thumbDir, &entries[i])
			}
		}
		stateEntries = entries
		loadingStates = false
		if len(entries) == 0 {
			statusMsg = "No save states available yet."
		} else {
			statusMsg = ""
		}
		if loadCursor >= len(entries) {
			loadCursor = 0
		}
	}

	renderOverlay := func() {
		c := a.canvas
		c.Clear(colBg)
		c.FillRect(0, 0, c.W, 46, colHeaderBg)
		c.FillRect(0, 45, c.W, 1, colBorder)
		rxHdr := a.drawHeaderClockAndBattery(c, c.W-14)
		pw := a.fonts.MeasureWidth("PAUSED", 11, true) + 16
		rxHdr -= pw
		c.DrawPill(rxHdr, 12, "PAUSED", colWarnDim, colWarn, 11)
		if a.cfg.IsConfigured() {
			rxHdr -= 8
			if isOnline {
				ow := a.fonts.MeasureWidth("ONLINE", 11, true) + 16
				rxHdr -= ow
				c.DrawPill(rxHdr, 12, "ONLINE", colSuccess, colText, 11)
			} else {
				ow := a.fonts.MeasureWidth("OFFLINE", 11, true) + 16
				rxHdr -= ow
				c.DrawPill(rxHdr, 12, "OFFLINE", colWarnDim, colWarn, 11)
			}
		}
		c.DrawTextClipped(16, 30, maxInt(110, rxHdr-24), rom.Name, 17, true, colText)

		if loadMode {
			// Inline Load State picker (Local + RomM Server)
			if len(stateEntries) == 0 {
				msg := statusMsg
				if loadingStates {
					msg = "Loading states..."
				}
				c.DrawText(24, 120, msg, 15, false, colMuted)
			} else {
				rightW := clampRightPane(c.W)
				listW := c.W - rightW - 44
				rowH := 42
				visible := maxInt(3, (c.H-100)/(rowH+4))
				start := 0
				if loadCursor >= visible {
					start = loadCursor - visible + 1
				}
				end := minInt(len(stateEntries), start+visible)
				for i := start; i < end; i++ {
					e := stateEntries[i]
					y := 58 + (i-start)*(rowH+4)
					sel := i == loadCursor
					bg := colCard
					if sel {
						bg = colCardSel
					}
					c.FillRoundRect(16, y, listW, rowH, 7, bg)
					if sel {
						c.StrokeRoundRect(16, y, listW, rowH, 7, colAccent)
					}
					title := e.DisplayName
					if e.HasServer && e.ServerID > 0 {
						title = fmt.Sprintf("%s  #%d", title, e.ServerID)
					}
					c.DrawTextClipped(28, y+20, listW-86, title, 12.5, true, colText)
					eff := e.Badge
					if e.InSync && eff != syncer.BadgeQueued && eff != syncer.BadgeConflict {
						eff = syncer.BadgeSynced
					}
					sub := syncer.ShortBadgeLabel(eff)
					sbg, sfg := badgeColors(eff)
					sw := a.fonts.MeasureWidth(sub, 9, true) + 14
					c.DrawPill(16+listW-sw-6, y+8, sub, sbg, sfg, 9)
					ts := e.LocalModTime
					if e.HasServer && !e.ServerModTime.IsZero() && (ts.IsZero() || e.ServerModTime.After(ts)) {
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
					c.DrawTextClipped(28, y+35, listW-20, meta, 9.5, false, colMuted)
					if e.CompatBadge != "" {
						cbw := a.fonts.MeasureWidth(e.CompatBadge, 8, true) + 10
						c.DrawPill(16+listW-cbw-6, y+24, e.CompatBadge, colDanger, colText, 8)
					}
				}

				// Preview card
				rx := 16 + listW + 12
				c.FillRoundRect(rx, 58, rightW, c.H-104, 10, colPanel)
				c.StrokeRoundRect(rx, 58, rightW, c.H-104, 10, colBorder)
				e := stateEntries[loadCursor]
				thumbH := minInt(170, rightW*3/4)
				if img := a.cachedImage(e.LocalThumbPath); img != nil {
					c.BlitImageFit(img, rx+10, 68, rightW-20, thumbH)
				} else {
					c.FillRoundRect(rx+10, 68, rightW-20, thumbH, 8, colCard)
					tw := a.fonts.MeasureWidth("NO PREVIEW", 12, true)
					c.DrawText(rx+(rightW-tw)/2, 68+thumbH/2+4, "NO PREVIEW", 12, true, colMuted)
				}
				ty := 86 + thumbH
				previewTitle := e.DisplayName
				if e.HasServer && e.ServerID > 0 {
					previewTitle = fmt.Sprintf("%s (#%d)", previewTitle, e.ServerID)
				}
				c.DrawTextClipped(rx+12, ty, rightW-24, previewTitle, 14, true, colText)
				ty += 22
				switch e.Compatibility {
				case syncer.CompatMatch:
					c.DrawPill(rx+12, ty-12, "CORE MATCH", colSuccess, colText, 10)
				case syncer.CompatSwitchable:
					c.DrawPill(rx+12, ty-12, "CORE: "+e.ServerCore, colAccent, colBg, 10)
				case syncer.CompatMismatch:
					c.DrawPill(rx+12, ty-12, "MISSING: "+e.ServerCore, colDanger, colText, 10)
				}
				ty += 22
				if e.DeviceLabel != "" {
					c.DrawTextClipped(rx+12, ty, rightW-24, "From: "+e.DeviceLabel, 10.5, true, colAccent)
					ty += 16
				}
				if e.HasServer && !e.ServerModTime.IsZero() {
					c.DrawTextClipped(rx+12, ty, rightW-24, "Srv: "+e.ServerModTime.Local().Format("2006-01-02 15:04"), 10, false, colMuted)
				} else if e.HasLocal && !e.LocalModTime.IsZero() {
					c.DrawTextClipped(rx+12, ty, rightW-24, "Loc: "+e.LocalModTime.Local().Format("2006-01-02 15:04"), 10, false, colMuted)
				}
			}
			if delMenuOpen {
				c.FillRect(0, 0, c.W, c.H, colOverlay)
				mw := minInt(350, c.W-56)
				ih := 32
				mh := 40 + len(delItems)*(ih+4) + 10
				mx := (c.W - mw) / 2
				my := (c.H - mh) / 2
				c.FillRoundRect(mx, my, mw, mh, 10, colPanel)
				c.StrokeRoundRect(mx, my, mw, mh, 10, colDanger)
				c.DrawTextClipped(mx+16, my+25, mw-32, "Delete State", 14.5, true, colDanger)
				for i, it := range delItems {
					yy := my + 36 + i*(ih+4)
					bg := colCard
					if i == delCursor {
						bg = colCardSel
					}
					c.FillRoundRect(mx+12, yy, mw-24, ih, 6, bg)
					if i == delCursor {
						c.StrokeRoundRect(mx+12, yy, mw-24, ih, 6, colDanger)
					}
					tc := colText
					if it.warn {
						tc = colDanger
					}
					c.DrawTextClipped(mx+22, yy+21, mw-44, it.label, 12, true, tc)
				}
			}
			if delConfirmAct != "" {
				c.FillRect(0, 0, c.W, c.H, colOverlay)
				mw := minInt(470, c.W-40)
				mh := 150
				mx := (c.W - mw) / 2
				my := (c.H - mh) / 2
				c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
				c.StrokeRoundRect(mx, my, mw, mh, 12, colDanger)
				c.DrawTextClipped(mx+20, my+30, mw-40, "Confirm Delete State", 15.5, true, colDanger)
				c.DrawWrappedText(mx+20, my+54, mw-40, 3, delConfirmText, 11.5, false, colText)
				c.DrawTextClipped(mx+20, my+132, mw-40, "A: Confirm Delete    B: Cancel", 11.5, true, colAccent)
			}
			c.FillRect(0, c.H-34, c.W, 34, colHeaderBg)
			c.FillRect(0, c.H-34, c.W, 1, colBorder)
			c.DrawTextClipped(16, c.H-12, c.W-32, "A: Load  X: Delete  B: Back  "+menuBtnLabel+": Resume", 11.5, false, colMuted)
			return
		}

		// Main centered In-Game Menu card
		cardW := minInt(460, c.W-48)
		itemH := 42
		cardH := 34 + itemCount*(itemH+6) + 18
		cx := (c.W - cardW) / 2
		cy := (c.H - 46 - 34 - cardH) / 2 + 46
		if cy < 54 {
			cy = 54
		}
		c.FillRoundRect(cx, cy, cardW, cardH, 12, colPanel)
		c.StrokeRoundRect(cx, cy, cardW, cardH, 12, colAccent)
		c.DrawText(cx+20, cy+26, "RomM-Sync Menu", 15, true, colAccent)

		type menuRow struct {
			id    string
			label string
			right string
			col   color.RGBA
		}
		targetLabel := formatTarget()
		var rows []menuRow
		for _, id := range menuItems {
			switch id {
			case "resume":
				rows = append(rows, menuRow{id, "Resume Game", menuBtnLabel + " / B", colSuccess})
			case "save_state":
				rows = append(rows, menuRow{id, "Save State", targetLabel, colAccent})
			case "load_state":
				rows = append(rows, menuRow{id, "Load State", "Local / Server", colText})
			case "fast_forward":
				rows = append(rows, menuRow{id, "Fast Forward", "Toggle", colAccent})
			case "screenshot":
				rows = append(rows, menuRow{id, "Screenshot", "Capture", colText})
			case "retroarch_menu":
				rows = append(rows, menuRow{id, "RetroArch Settings", "Shaders / Keys", colText})
			case "save_and_quit":
				rows = append(rows, menuRow{id, "Save & Quit", targetLabel, colWarn})
			case "quit":
				quitLabel := "Quit Game"
				if confirmQuit {
					quitLabel = "Press A Again to Quit Game"
				}
				rows = append(rows, menuRow{id, quitLabel, "No Sync", colDanger})
			}
		}

		for i, r := range rows {
			y := cy + 38 + i*(itemH+6)
			sel := i == cursor
			bg := colCard
			if sel {
				bg = colCardSel
			}
			c.FillRoundRect(cx+16, y, cardW-32, itemH, 8, bg)
			if sel {
				c.StrokeRoundRect(cx+16, y, cardW-32, itemH, 8, colAccent)
			}
			fg := colText
			if r.id == "quit" && confirmQuit {
				fg = colDanger
			}
			c.DrawText(cx+32, y+26, r.label, 14.5, true, fg)
			tw := a.fonts.MeasureWidth(r.right, 11.5, true)
			c.DrawText(cx+cardW-32-tw, y+26, r.right, 11.5, true, r.col)
		}

		c.FillRect(0, c.H-34, c.W, 34, colHeaderBg)
		c.FillRect(0, c.H-34, c.W, 1, colBorder)
		c.DrawTextClipped(16, c.H-12, c.W-32, "A: Select  Left/Right: Slot  B / "+menuBtnLabel+": Resume", 11.5, false, colMuted)
	}

	renderOverlay()
	_ = disp.Present(a.canvas.Img)
	mu.dirty = false

	hasGC := len(disp.Controllers) > 0
	for {
		select {
		case v := <-onlineCh:
			if v != isOnline {
				isOnline = v
				mu.dirty = true
			}
		default:
		}
		now := disp.Lib.GetTicks()
		ev, ok := disp.Lib.WaitEventTimeout(33)
		var act Action
		if ok {
			if ev.Type == sdl2.CONTROLLERDEVICEADDED || ev.Type == sdl2.CONTROLLERDEVICEREMOVED || ev.Type == sdl2.JOYDEVICEADDED || ev.Type == sdl2.JOYDEVICEREMOVED {
				disp.OpenAllControllers()
				hasGC = len(disp.Controllers) > 0
				prof := a.cfg.EffectiveInputProfile(disp.ControllerNames)
				input.SwapAB = ResolveSwapAB(prof.ButtonLayout, a.cfg.DeviceName, disp.ControllerNames, disp.ControllerMappings)
				input.NavMap = prof.NavMap
			}
			act = input.MapEvent(ev, now, hasGC)
		} else {
			act = input.PollRepeat(now)
		}
		if act != ActionNone {
			if loadMode {
				if delConfirmAct != "" {
					switch act {
					case ActionBack:
						delConfirmAct = ""
					case ActionConfirm:
						chosen := delConfirmAct
						delConfirmAct = ""
						if loadCursor >= 0 && loadCursor < len(stateEntries) {
							e := stateEntries[loadCursor]
							if chosen == "del_local" || chosen == "del_both" {
								_ = a.mgr.DeleteLocalState(rom.ID, e)
							}
							if (chosen == "del_server" || chosen == "del_both") && a.mgr.IsOnline() {
								_ = a.mgr.DeleteServerState(context.Background(), rom.ID, e)
							}
							fetchStates()
						}
					}
					mu.dirty = true
					continue
				}
				if delMenuOpen {
					switch act {
					case ActionBack:
						delMenuOpen = false
					case ActionUp:
						if delCursor > 0 {
							delCursor--
						}
					case ActionDown:
						if delCursor < len(delItems)-1 {
							delCursor++
						}
					case ActionConfirm:
						if len(delItems) == 0 || loadCursor >= len(stateEntries) {
							delMenuOpen = false
							break
						}
						chosen := delItems[delCursor].id
						delMenuOpen = false
						if chosen != "cancel" {
							delConfirmAct = chosen
							delConfirmText = stateDeleteConfirmText(stateEntries[loadCursor], chosen)
						}
					}
					mu.dirty = true
					continue
				}
				switch act {
				case ActionBack:
					loadMode = false
				case ActionGuide, ActionQuit:
					return rocknix.InGameChoice{Action: rocknix.InGameResume}
				case ActionX:
					if len(stateEntries) > 0 {
						delItems = buildDeleteStateActions(stateEntries[loadCursor])
						delCursor = 0
						delMenuOpen = true
					}
				case ActionUp:
					if loadCursor > 0 {
						loadCursor--
					}
				case ActionDown:
					if loadCursor < len(stateEntries)-1 {
						loadCursor++
					}
				case ActionConfirm:
					if len(stateEntries) == 0 {
						loadMode = false
						break
					}
					e := stateEntries[loadCursor]
					isCustom := e.IsHistorical || !syncer.IsCanonicalSlotKey(e.SlotKey)
					loadPath := e.LocalPath
					if isCustom && e.HasServer && e.ServerRaw != nil && a.mgr.IsOnline() {
						dlPath, err := syncer.DownloadStateForStaging(context.Background(), a.client, rom.ID, e, a.cfg.CacheDir())
						if err == nil {
							loadPath = dlPath
						}
					} else if syncer.ShouldDownloadServerStateForLoad(e) && a.mgr.IsOnline() {
						dlPath, err := syncer.DownloadSingleState(
							context.Background(), a.client, a.store,
							rom.ID, platDir, rom.RomStem, e,
							syncer.StateSyncConfig{DeviceID: a.cfg.DeviceID, BackupKeepCount: a.cfg.BackupKeepCount, Paths: a.mgr.Paths()},
						)
						if err == nil {
							loadPath = dlPath
						}
					}
					if loadPath == "" {
						statusMsg = "State unavailable offline."
						break
					}
					loadedSlot := e.SlotNumFromKey()
					loadedLabel := e.DisplayName
					loadedSrvID := 0
					if isCustom && e.ServerID > 0 {
						loadedSlot = rocknix.StateSlotAuto
						loadedLabel = fmt.Sprintf("Server #%d", e.ServerID)
						loadedSrvID = e.ServerID
					}
					wantedCore := e.ServerCore
					if wantedCore == "" || (!syncer.ShouldDownloadServerStateForLoad(e) && e.LocalCore != "") {
						wantedCore = e.LocalCore
					}
					targetCore := rocknix.ResolveInstalledCore(wantedCore, a.mgr.InstalledCores())
					return rocknix.InGameChoice{
						Action:              rocknix.InGameLoadState,
						StateSlot:           loadedSlot,
						LoadStatePath:       loadPath,
						LoadedLabel:         loadedLabel,
						LoadedServerStateID: loadedSrvID,
						LoadedCustom:        isCustom,
						TargetCore:          targetCore,
					}
				}
			} else {
				switch act {
				case ActionBack, ActionGuide, ActionQuit:
					return rocknix.InGameChoice{Action: rocknix.InGameResume}
				case ActionUp:
					if cursor > 0 {
						cursor--
					}
					confirmQuit = false
				case ActionDown:
					if cursor < itemCount-1 {
						cursor++
					}
					confirmQuit = false
				case ActionLeft:
					if cursor >= 0 && cursor < len(menuItems) && (menuItems[cursor] == "save_state" || menuItems[cursor] == "save_and_quit") {
						cycleSlot(-1)
					}
				case ActionRight:
					if cursor >= 0 && cursor < len(menuItems) && (menuItems[cursor] == "save_state" || menuItems[cursor] == "save_and_quit") {
						cycleSlot(1)
					}
				case ActionConfirm:
					if cursor < 0 || cursor >= len(menuItems) {
						break
					}
					switch menuItems[cursor] {
					case "resume":
						return rocknix.InGameChoice{Action: rocknix.InGameResume}
					case "save_state":
						return rocknix.InGameChoice{
							Action:          rocknix.InGameSaveState,
							StateSlot:       targetSlot,
							UserChangedSlot: userChanged,
						}
					case "load_state":
						loadMode = true
						renderOverlay()
						_ = disp.Present(a.canvas.Img)
						fetchStates()
					case "fast_forward":
						return rocknix.InGameChoice{Action: rocknix.InGameFastForward}
					case "screenshot":
						return rocknix.InGameChoice{Action: rocknix.InGameScreenshot}
					case "retroarch_menu":
						return rocknix.InGameChoice{Action: rocknix.InGameRetroArchMenu}
					case "save_and_quit":
						return rocknix.InGameChoice{
							Action:          rocknix.InGameSaveAndQuit,
							StateSlot:       targetSlot,
							UserChangedSlot: userChanged,
						}
					case "quit":
						if confirmQuit {
							return rocknix.InGameChoice{Action: rocknix.InGameQuit}
						}
						confirmQuit = true
					}
				}
			}
			mu.dirty = true
		}

		if mu.dirty {
			renderOverlay()
			_ = disp.Present(a.canvas.Img)
			mu.dirty = false
		}
	}
}

func clampRightPane(screenW int) int {
	w := screenW * 38 / 100
	if w < 185 {
		w = 185
	}
	if w > 280 {
		w = 280
	}
	return w
}

// unused imports guard
var _ = strings.TrimSpace
var _ = strconv.Itoa
