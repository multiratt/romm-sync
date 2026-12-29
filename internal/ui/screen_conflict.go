package ui

import (
	"context"
	"fmt"
	"image/color"
	"strings"
	"time"

	"romm-sync/internal/syncer"
	"romm-sync/internal/ui/gfx"
)

type conflictConfirmMode int

const (
	confirmNone conflictConfirmMode = iota
	confirmSingle
	confirmRemove
	confirmApplyAll
)

type conflictState struct {
	items       []syncer.SyncConflict
	choices     []syncer.ConflictChoice
	cursor      int
	confirmMode conflictConfirmMode
	confirmIdx  int
}

func (a *App) openConflicts() {
	items := a.mgr.Conflicts()
	choices := make([]syncer.ConflictChoice, len(items))
	a.conflict = &conflictState{
		items:   items,
		choices: choices,
		cursor:  0,
	}
	a.pushScreen(ScreenConflicts)
}

func conflictChoiceBadge(ch syncer.ConflictChoice) (string, color.RGBA, color.RGBA) {
	switch ch {
	case syncer.ChoiceKeepLocal:
		return "REPLACE SERVER", colWarnDim, colWarn
	case syncer.ChoiceUseServer:
		return "REPLACE LOCAL", colSuccess, colText
	case syncer.ChoiceNewSlot:
		return "NEW SLOT", colCardSel, colAccent
	case syncer.ChoiceRemove:
		return "REMOVE", colCard, colMuted
	case syncer.ChoiceDeleteLocal:
		return "DELETE LOCAL", colDanger, colText
	case syncer.ChoiceDeleteServer:
		return "DELETE SERVER", colDanger, colText
	default:
		return "SKIP", colBg, colMuted
	}
}

func fmtConflictMeta(t time.Time, sz int64) string {
	if t.IsZero() {
		return formatBytes(sz)
	}
	return fmt.Sprintf("%s, %s", t.Local().Format("2006-01-02 15:04"), formatBytes(sz))
}

func conflictActionSummary(c syncer.SyncConflict, ch syncer.ConflictChoice) (title, target, action, remains, hint string, accent color.RGBA) {
	accent = colAccent
	target = fmt.Sprintf("[%s] %s  (slot: %s)", strings.ToUpper(c.Kind), c.RomName, c.SlotKey)
	locInfo := fmtConflictMeta(c.LocalModTime, c.LocalSize)
	srvInfo := fmtConflictMeta(c.ServerModTime, c.ServerSize)
	switch ch {
	case syncer.ChoiceKeepLocal:
		title = "Confirm: Replace Server"
		action = fmt.Sprintf("DEVICE (%s) -> OVERWRITE SERVER (%s)", locInfo, srvInfo)
		remains = "Remains: Device copy (now on Server). Old Server copy replaced."
		hint = "A: Confirm Replace    B: Cancel"
		accent = colWarn
	case syncer.ChoiceUseServer:
		title = "Confirm: Replace Local"
		action = fmt.Sprintf("SERVER (%s) -> OVERWRITE DEVICE (%s)", srvInfo, locInfo)
		remains = "Remains: Server copy (old Device copy backed up in .backup/)."
		hint = "A: Confirm Replace    B: Cancel"
		accent = colSuccess
	case syncer.ChoiceNewSlot:
		title = "Confirm: Split to New Slot"
		action = fmt.Sprintf("DEVICE (%s) -> NEW SLOT on RomM", locInfo)
		remains = fmt.Sprintf("Remains: BOTH copies kept (Server '%s' stays intact).", c.SlotKey)
		hint = "A: Name New Slot    B: Cancel"
		accent = colAccent
	case syncer.ChoiceRemove:
		title = "Confirm: Remove Conflict Alert"
		action = fmt.Sprintf("Dismiss alert & clear queue for '%s' (no file changes).", c.SlotKey)
		remains = "Remains: Both Device & Server files untouched until modified."
		hint = "A: Confirm Remove    B: Cancel"
		accent = colWarn
	case syncer.ChoiceDeleteLocal:
		title = "Confirm: Delete LOCAL Copy"
		action = fmt.Sprintf("DELETE DEVICE '%s' (%s) [backed up to .backup/].", c.FileName, locInfo)
		remains = fmt.Sprintf("Remains: Server copy #%d (%s) intact. Conflict cleared.", c.ServerID, srvInfo)
		hint = "A: Confirm Delete Local    B: Cancel"
		accent = colDanger
	case syncer.ChoiceDeleteServer:
		title = "Confirm: Delete SERVER Copy"
		action = fmt.Sprintf("PERMANENTLY DELETE SERVER #%d (%s) on RomM.", c.ServerID, srvInfo)
		remains = fmt.Sprintf("Remains: Device copy (%s) intact. Conflict cleared.", locInfo)
		hint = "A: Confirm Delete Server    B: Cancel"
		accent = colDanger
	default:
		title = "Confirm: Skip Conflict"
		action = fmt.Sprintf("SKIP [%s] '%s' — NO upload and NO download.", strings.ToUpper(c.Kind), c.SlotKey)
		remains = "Remains: Both Device & Server unchanged; conflict stays in list."
		hint = "A: OK (Keep Skipped)    B: Cancel"
		accent = colAccent
	}
	return
}

func (a *App) handleConflicts(act Action) {
	cs := a.conflict
	if cs.confirmMode != confirmNone {
		switch act {
		case ActionBack:
			cs.confirmMode = confirmNone
		case ActionConfirm:
			mode := cs.confirmMode
			idx := cs.confirmIdx
			cs.confirmMode = confirmNone
			switch mode {
			case confirmSingle:
				if idx >= 0 && idx < len(cs.items) {
					ch := cs.choices[idx]
					if ch == syncer.ChoiceSkip {
						a.showToast("Skipped — both copies unchanged", colMuted, 2*time.Second)
						return
					}
					a.executeSingleConflict(cs.items[idx], ch)
				}
			case confirmRemove:
				if idx >= 0 && idx < len(cs.items) {
					a.executeSingleConflict(cs.items[idx], syncer.ChoiceRemove)
				}
			case confirmApplyAll:
				a.applyConflicts()
			}
		}
		return
	}

	switch act {
	case ActionBack:
		a.popScreen()
	case ActionUp:
		if cs.cursor > 0 {
			cs.cursor--
		}
	case ActionDown:
		if cs.cursor < len(cs.items)-1 {
			cs.cursor++
		}
	case ActionLeft:
		if len(cs.items) > 0 {
			cs.choices[cs.cursor] = (cs.choices[cs.cursor] + syncer.ConflictChoiceCount - 1) % syncer.ConflictChoiceCount
		}
	case ActionRight:
		if len(cs.items) > 0 {
			cs.choices[cs.cursor] = (cs.choices[cs.cursor] + 1) % syncer.ConflictChoiceCount
		}
	case ActionConfirm:
		if len(cs.items) == 0 {
			return
		}
		cs.confirmMode = confirmSingle
		cs.confirmIdx = cs.cursor
	case ActionY:
		if len(cs.items) == 0 {
			return
		}
		cs.confirmMode = confirmRemove
		cs.confirmIdx = cs.cursor
	case ActionStart:
		if len(cs.items) == 0 {
			a.popScreen()
			return
		}
		cs.confirmMode = confirmApplyAll
	}
}

func (a *App) executeSingleConflict(c syncer.SyncConflict, ch syncer.ConflictChoice) {
	if ch == syncer.ChoiceSkip {
		return
	}
	if ch == syncer.ChoiceNewSlot {
		defSlot := syncer.DefaultNewSlotName("offline")
		a.openOSK("New Slot Name", defSlot, false, func(val string) {
			slot := syncer.SanitizeSlotName(val)
			if slot == "" {
				slot = defSlot
			}
			a.runConflictResolve(c, ch, syncer.ConflictResolveOptions{NewSlotName: slot})
		})
		return
	}
	a.runConflictResolve(c, ch, syncer.ConflictResolveOptions{})
}

func (a *App) runConflictResolve(c syncer.SyncConflict, ch syncer.ConflictChoice, opts syncer.ConflictResolveOptions) {
	a.runTask("Resolving Conflict", fmt.Sprintf("%s (%s)", c.RomName, c.SlotKey), func(progress func(string, float64)) {
		if err := a.mgr.ResolveConflictWithOpts(context.Background(), c, ch, opts); err != nil {
			a.showToast("Resolve failed: "+err.Error(), colDanger, 4*time.Second)
			return
		}
		remaining := a.mgr.Conflicts()
		a.mu.Lock()
		a.conflict.items = remaining
		a.conflict.choices = make([]syncer.ConflictChoice, len(remaining))
		if a.conflict.cursor >= len(remaining) {
			a.conflict.cursor = maxInt(0, len(remaining)-1)
		}
		a.dirty = true
		a.mu.Unlock()
		a.refreshPendingCount()
		a.requestReloadHome()
		switch ch {
		case syncer.ChoiceRemove:
			a.showToast("Conflict alert removed", colWarn, 3*time.Second)
		case syncer.ChoiceNewSlot:
			a.showToast("Saved to new slot: "+opts.NewSlotName, colSuccess, 3*time.Second)
		case syncer.ChoiceDeleteLocal:
			a.showToast("Local copy deleted (backed up)", colWarn, 3*time.Second)
		case syncer.ChoiceDeleteServer:
			a.showToast("Server copy deleted", colWarn, 3*time.Second)
		default:
			a.showToast("Conflict resolved", colSuccess, 3*time.Second)
		}
		if len(remaining) == 0 {
			a.requestPopScreen()
		}
	})
}

func (a *App) applyConflicts() {
	cs := a.conflict
	if len(cs.items) == 0 {
		a.popScreen()
		return
	}
	items := append([]syncer.SyncConflict(nil), cs.items...)
	choices := append([]syncer.ConflictChoice(nil), cs.choices...)

	a.runTask("Resolving Conflicts", "Applying selected resolutions...", func(progress func(string, float64)) {
		applied, failed := 0, 0
		for i, c := range items {
			ch := choices[i]
			if ch == syncer.ChoiceSkip {
				continue
			}
			progress(fmt.Sprintf("%s (%s)", c.RomName, c.SlotKey), float64(i)/float64(len(items)))
			opts := syncer.ConflictResolveOptions{}
			if ch == syncer.ChoiceNewSlot {
				opts.NewSlotName = syncer.DefaultNewSlotName("offline")
			}
			if err := a.mgr.ResolveConflictWithOpts(context.Background(), c, ch, opts); err != nil {
				failed++
			} else {
				applied++
			}
		}
		remaining := a.mgr.Conflicts()
		a.mu.Lock()
		a.conflict.items = remaining
		a.conflict.choices = make([]syncer.ConflictChoice, len(remaining))
		if a.conflict.cursor >= len(remaining) {
			a.conflict.cursor = maxInt(0, len(remaining)-1)
		}
		a.dirty = true
		a.mu.Unlock()
		a.refreshPendingCount()
		a.requestReloadHome()
		if failed > 0 {
			a.showToast(fmt.Sprintf("Resolved %d, failed %d", applied, failed), colWarn, 4*time.Second)
		} else {
			a.showToast(fmt.Sprintf("Resolved %d conflict(s)", applied), colSuccess, 3*time.Second)
		}
		if failed == 0 || len(remaining) == 0 {
			a.requestPopScreen()
		}
	})
}

func (a *App) renderConflicts(c *gfx.Canvas) {
	a.drawHeader("Resolve Sync Conflicts")
	cs := a.conflict
	if len(cs.items) == 0 {
		c.DrawText(24, 120, "No unresolved conflicts.", 16, false, colSuccess)
		a.drawFooter("B: Back")
		return
	}

	visible := maxInt(3, (c.H-100)/72)
	start := 0
	if cs.cursor >= visible {
		start = cs.cursor - visible + 1
	}
	end := minInt(len(cs.items), start+visible)

	for i := start; i < end; i++ {
		item := cs.items[i]
		y := 56 + (i-start)*72
		sel := i == cs.cursor
		bg := colCard
		if sel {
			bg = colCardSel
		}
		c.FillRoundRect(16, y, c.W-32, 66, 8, bg)
		if sel {
			c.StrokeRoundRect(16, y, c.W-32, 66, 8, colAccent)
		}
		chLabel, chBg, chFg := conflictChoiceBadge(cs.choices[i])
		pillW := a.fonts.MeasureWidth(chLabel, 10, true) + 16
		textMaxW := c.W - 44 - pillW - 14
		c.DrawTextClipped(28, y+21, textMaxW, fmt.Sprintf("[%s] %s (%s)", item.Kind, item.RomName, item.SlotKey), 13.5, true, colText)
		c.DrawTextClipped(28, y+39, textMaxW, fmt.Sprintf("Device: %s", fmtConflictMeta(item.LocalModTime, item.LocalSize)), 11, false, colMuted)
		c.DrawTextClipped(28, y+55, textMaxW, fmt.Sprintf("Server: %s  #%d", fmtConflictMeta(item.ServerModTime, item.ServerSize), item.ServerID), 11, false, colMuted)
		c.DrawPill(c.W-30-pillW, y+22, chLabel, chBg, chFg, 10)
	}

	if cs.confirmMode != confirmNone {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(520, c.W-36)
		mh := 184
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		var title, target, action, remains, hint string
		accent := colAccent
		switch cs.confirmMode {
		case confirmSingle:
			if cs.confirmIdx >= 0 && cs.confirmIdx < len(cs.items) {
				title, target, action, remains, hint, accent = conflictActionSummary(cs.items[cs.confirmIdx], cs.choices[cs.confirmIdx])
			}
		case confirmRemove:
			if cs.confirmIdx >= 0 && cs.confirmIdx < len(cs.items) {
				title, target, action, remains, hint, accent = conflictActionSummary(cs.items[cs.confirmIdx], syncer.ChoiceRemove)
			}
		case confirmApplyAll:
			var repSrv, repLoc, newSlot, skip, rem, del int
			for _, ch := range cs.choices {
				switch ch {
				case syncer.ChoiceKeepLocal:
					repSrv++
				case syncer.ChoiceUseServer:
					repLoc++
				case syncer.ChoiceNewSlot:
					newSlot++
				case syncer.ChoiceRemove:
					rem++
				case syncer.ChoiceDeleteLocal, syncer.ChoiceDeleteServer:
					del++
				default:
					skip++
				}
			}
			title = fmt.Sprintf("Confirm: Apply All (%d item(s))", len(cs.choices)-skip)
			target = fmt.Sprintf("Replace Srv: %d  |  Replace Loc: %d  |  New Slot: %d", repSrv, repLoc, newSlot)
			action = fmt.Sprintf("Remove Alert: %d  |  Delete: %d  |  Skip: %d", rem, del, skip)
			remains = "Remains: Skipped items are NOT touched and stay in conflict list."
			hint = "A: Confirm Apply All    B: Cancel"
			accent = colWarn
		}
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, accent)
		c.DrawTextClipped(mx+20, my+32, mw-40, title, 16, true, accent)
		c.DrawTextClipped(mx+20, my+56, mw-40, target, 12, true, colText)
		c.DrawWrappedText(mx+20, my+78, mw-40, 2, action, 11.5, false, colAccent)
		c.DrawWrappedText(mx+20, my+118, mw-40, 2, remains, 11.5, false, colMuted)
		c.DrawTextClipped(mx+20, my+164, mw-40, hint, 12, true, colText)
	}

	a.drawFooter("L/R: Action  A: Confirm Item  Y: Remove Alert  Start: Apply All  B: Back")
}
