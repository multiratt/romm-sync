package ui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"time"

	"romm-sync/internal/romm"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
	"romm-sync/internal/ui/gfx"
)

type savePopupAction struct {
	id    string
	label string
	warn  bool
}

type savesState struct {
	rom          store.Rom
	tab          int // 0 = Saves, 1 = States
	entries      []syncer.SaveSlotEntry
	stateEntries []syncer.StateEntry
	cursor       int
	scroll       int
	stateCursor  int
	stateScroll  int
	thumbDir     string
	loading      bool
	statusMsg    string
	stateStatus  string
	menuOpen     bool
	menuCursor   int
	menuItems    []savePopupAction
	confirmAct   string
	confirmKind  string // "save" | "state"
	confirmText  string
	confirmWarn       bool
	syncPromptOpen    bool
	syncPromptCursor  int
	syncPromptMsg     string
	syncPromptChecked bool
}

func (a *App) openSaves(rom store.Rom) {
	a.saves = &savesState{
		rom:         rom,
		tab:         0,
		thumbDir:    filepath.Join(a.cfg.CacheDir(), "state_thumbs", fmt.Sprintf("%d", rom.ID)),
		loading:     true,
		statusMsg:   "Loading save slots...",
		stateStatus: "Loading states...",
	}
	a.pushScreen(ScreenSaves)
	a.refreshSavesList()
}

func (a *App) refreshSavesList() {
	s := a.saves
	if s == nil {
		return
	}
	go func() {
		ctx := context.Background()
		online := a.mgr.IsOnline()
		saveEntries, saveErr := a.mgr.BuildSaveCatalogForRom(ctx, s.rom.ID, online)
		stateEntries, stateErr := a.mgr.BuildStateCatalogForRom(ctx, s.rom.ID, online)
		if online {
			saveThumbDir := filepath.Join(a.cfg.CacheDir(), "save_thumbs", fmt.Sprintf("%d", s.rom.ID))
			for i := range saveEntries {
				syncSaveEntryThumb(ctx, a.client, saveThumbDir, &saveEntries[i])
			}
			for i := range stateEntries {
				syncStateEntryThumb(ctx, a.client, s.thumbDir, &stateEntries[i])
			}
		}
		a.mu.Lock()
		if a.saves == s {
			s.entries = saveEntries
			s.stateEntries = stateEntries
			s.loading = false
			if saveErr != nil {
				s.statusMsg = "Offline / server err: showing local saves"
			} else if len(saveEntries) == 0 {
				s.statusMsg = "No saves found yet. Save inside a game to sync!"
			} else {
				s.statusMsg = ""
			}
			if stateErr != nil {
				s.stateStatus = "Offline / server err: showing local states"
			} else if len(stateEntries) == 0 {
				s.stateStatus = "No save states found yet. Save inside a game to sync!"
			} else {
				s.stateStatus = ""
			}
			if s.cursor >= len(saveEntries) {
				s.cursor = maxInt(0, len(saveEntries)-1)
			}
			if s.stateCursor >= len(stateEntries) {
				s.stateCursor = maxInt(0, len(stateEntries)-1)
			}
			if online && !s.syncPromptChecked {
				s.syncPromptChecked = true
				diffSaves := 0
				for _, e := range saveEntries {
					if e.CompatBadge == "EMPTY" {
						continue
					}
					isRealDiff := e.HasConflict || e.IsQueued ||
						e.Badge == syncer.BadgeConflict ||
						e.Badge == syncer.BadgeQueued ||
						e.Badge == syncer.BadgeLocalNewer ||
						e.Badge == syncer.BadgeServerNewer ||
						(e.IsActive && e.HasLocal && e.HasServer && e.LocalMD5 != "" && e.ServerMD5 != "" && e.LocalMD5 != e.ServerMD5)
					if isRealDiff {
						diffSaves++
					}
				}
				diffStates := 0
				for _, e := range stateEntries {
					if e.CompatBadge == "EMPTY" || e.InSync {
						continue
					}
					if e.Badge == syncer.BadgeConflict ||
						e.Badge == syncer.BadgeQueued ||
						e.Badge == syncer.BadgeLocalNewer ||
						e.Badge == syncer.BadgeServerNewer {
						diffStates++
					}
				}
				if diffSaves > 0 || diffStates > 0 {
					s.syncPromptOpen = true
					s.syncPromptCursor = 0
					s.syncPromptMsg = fmt.Sprintf("%d save(s) · %d state(s) differ from server", diffSaves, diffStates)
				}
			}
			a.dirty = true
		}
		a.mu.Unlock()
	}()
}

func (a *App) savesVisibleRows() int {
	return maxInt(4, (a.canvas.H-134)/54)
}

func buildSavePopupActions(e syncer.SaveSlotEntry) []savePopupAction {
	var acts []savePopupAction
	acts = append(acts, savePopupAction{id: "load_play", label: "Load & Play Save"})
	acts = append(acts, savePopupAction{id: "switch", label: "Switch / Load This Slot"})
	if e.HasLocal || e.HasServer {
		acts = append(acts, savePopupAction{id: "duplicate", label: "Duplicate to New Slot"})
	}
	if e.HasLocal {
		acts = append(acts, savePopupAction{id: "upload", label: "Upload Local -> Server"})
		acts = append(acts, savePopupAction{id: "del_local", label: "Delete Local Save", warn: true})
	}
	if e.HasServer {
		acts = append(acts, savePopupAction{id: "del_server", label: "Delete Server Save", warn: true})
	}
	if e.HasLocal && e.HasServer {
		acts = append(acts, savePopupAction{id: "del_both", label: "Delete Both (Local + Server)", warn: true})
	}
	acts = append(acts, savePopupAction{id: "cancel", label: "Cancel"})
	return acts
}

func buildStatePopupActions(e syncer.StateEntry) []savePopupAction {
	var acts []savePopupAction
	acts = append(acts, savePopupAction{id: "load_play", label: "Load & Play State"})
	if e.HasServer {
		acts = append(acts, savePopupAction{id: "dl_state", label: "Download to Device Slot"})
	}
	if e.HasLocal {
		acts = append(acts, savePopupAction{id: "up_state", label: "Upload Local -> Server"})
		acts = append(acts, savePopupAction{id: "del_local", label: "Delete Local State", warn: true})
	}
	if e.HasServer {
		acts = append(acts, savePopupAction{id: "del_server", label: "Delete Server State", warn: true})
	}
	if e.HasLocal && e.HasServer {
		acts = append(acts, savePopupAction{id: "del_both", label: "Delete Both (Local + Server)", warn: true})
	}
	acts = append(acts, savePopupAction{id: "cancel", label: "Cancel"})
	return acts
}

func buildDeleteSaveActions(e syncer.SaveSlotEntry) []savePopupAction {
	var acts []savePopupAction
	if e.HasLocal {
		acts = append(acts, savePopupAction{id: "del_local", label: "Delete Local Save (Backup)", warn: true})
	}
	if e.HasServer {
		acts = append(acts, savePopupAction{id: "del_server", label: fmt.Sprintf("Delete Server Save (#%d)", e.ServerID), warn: true})
	}
	if e.HasLocal && e.HasServer {
		acts = append(acts, savePopupAction{id: "del_both", label: "Delete Both (Local + Server)", warn: true})
	}
	acts = append(acts, savePopupAction{id: "cancel", label: "Cancel"})
	return acts
}

func buildDeleteStateActions(e syncer.StateEntry) []savePopupAction {
	var acts []savePopupAction
	if e.HasLocal {
		acts = append(acts, savePopupAction{id: "del_local", label: "Delete Local State (Backup)", warn: true})
	}
	if e.HasServer {
		acts = append(acts, savePopupAction{id: "del_server", label: fmt.Sprintf("Delete Server State (#%d)", e.ServerID), warn: true})
	}
	if e.HasLocal && e.HasServer {
		acts = append(acts, savePopupAction{id: "del_both", label: "Delete Both (Local + Server)", warn: true})
	}
	acts = append(acts, savePopupAction{id: "cancel", label: "Cancel"})
	return acts
}

func saveDeleteConfirmText(e syncer.SaveSlotEntry, mode string) string {
	locTS := "-"
	if !e.LocalModTime.IsZero() {
		locTS = e.LocalModTime.Local().Format("2006-01-02 15:04")
	}
	srvTS := "-"
	if !e.ServerModTime.IsZero() {
		srvTS = e.ServerModTime.Local().Format("2006-01-02 15:04")
	}
	switch mode {
	case "del_local":
		rem := "No server copy exists."
		if e.HasServer {
			rem = fmt.Sprintf("Server #%d (%s) remains safe.", e.ServerID, srvTS)
		}
		return fmt.Sprintf("DELETE LOCAL save '%s' (%s, backed up to .backup/). %s", e.LocalFileName, locTS, rem)
	case "del_server":
		rem := "No local copy exists."
		if e.HasLocal {
			rem = fmt.Sprintf("Device copy (%s) remains intact.", locTS)
		}
		return fmt.Sprintf("PERMANENTLY DELETE SERVER save slot '%s' (#%d, %s). %s", e.Slot, e.ServerID, srvTS, rem)
	default:
		return fmt.Sprintf("DELETE save slot '%s' from BOTH device (%s, backed up) and RomM (#%d, %s permanently).", e.Slot, locTS, e.ServerID, srvTS)
	}
}

func stateDeleteConfirmText(e syncer.StateEntry, mode string) string {
	locTS := "-"
	if !e.LocalModTime.IsZero() {
		locTS = e.LocalModTime.Local().Format("2006-01-02 15:04")
	}
	srvTS := "-"
	if !e.ServerModTime.IsZero() {
		srvTS = e.ServerModTime.Local().Format("2006-01-02 15:04")
	}
	switch mode {
	case "del_local":
		rem := "No server copy exists."
		if e.HasServer {
			rem = fmt.Sprintf("Server #%d (%s) remains safe.", e.ServerID, srvTS)
		}
		return fmt.Sprintf("DELETE LOCAL state '%s' (%s, backed up to .backup/). %s", filepath.Base(e.LocalPath), locTS, rem)
	case "del_server":
		rem := "No local copy exists."
		if e.HasLocal {
			rem = fmt.Sprintf("Device copy (%s) remains intact.", locTS)
		}
		return fmt.Sprintf("PERMANENTLY DELETE SERVER state '%s' (#%d, %s). %s", e.DisplayName, e.ServerID, srvTS, rem)
	default:
		return fmt.Sprintf("DELETE state '%s' from BOTH device (%s, backed up) and RomM (#%d, %s permanently).", e.DisplayName, locTS, e.ServerID, srvTS)
	}
}

func (a *App) handleSaves(act Action) {
	s := a.saves
	if s.syncPromptOpen {
		switch act {
		case ActionBack:
			s.syncPromptOpen = false
		case ActionUp, ActionLeft:
			s.syncPromptCursor = 0
		case ActionDown, ActionRight:
			s.syncPromptCursor = 1
		case ActionConfirm:
			doSync := s.syncPromptCursor == 0
			s.syncPromptOpen = false
			if doSync {
				a.runTask("Sync Saves & States", "Syncing with RomM...", func(progress func(string, float64)) {
					ctx := context.Background()
					online, _ := a.mgr.CheckOnline(ctx)
					if !online {
						a.showToast("Offline: cannot sync", colWarn, 3*time.Second)
						return
					}
					res := a.mgr.SyncRom(ctx, s.rom.ID)
					a.refreshPendingCount()
					a.refreshSavesList()
					if len(res.Conflicts) > 0 {
						a.showToast(fmt.Sprintf("%d conflict(s) found — check Conflicts", len(res.Conflicts)), colWarn, 4*time.Second)
					} else if len(res.Errors) > 0 {
						a.showToast("Sync error: "+res.Errors[0], colDanger, 4*time.Second)
					} else {
						a.showToast(fmt.Sprintf("Synced: ↑%d ↓%d", res.Uploaded, res.Downloaded), colSuccess, 3*time.Second)
					}
				})
			}
		}
		a.dirty = true
		return
	}
	if s.confirmAct != "" {
		switch act {
		case ActionBack:
			s.confirmAct = ""
			s.confirmKind = ""
		case ActionY:
		if s.tab == 1 {
			if len(s.stateEntries) == 0 {
				return
			}
			s.menuItems = buildDeleteStateActions(s.stateEntries[s.stateCursor])
		} else {
			if len(s.entries) == 0 {
				return
			}
			s.menuItems = buildDeleteSaveActions(s.entries[s.cursor])
		}
		s.menuCursor = 0
		s.menuOpen = true
	case ActionConfirm:
			chosen := s.confirmAct
			kind := s.confirmKind
			s.confirmAct = ""
			s.confirmKind = ""
			if kind == "state" {
				if len(s.stateEntries) > 0 {
					a.execStateAction(s.stateEntries[s.stateCursor], chosen)
				}
			} else {
				if len(s.entries) > 0 {
					a.execSaveAction(s.entries[s.cursor], chosen)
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
		case ActionY:
		if s.tab == 1 {
			if len(s.stateEntries) == 0 {
				return
			}
			s.menuItems = buildDeleteStateActions(s.stateEntries[s.stateCursor])
		} else {
			if len(s.entries) == 0 {
				return
			}
			s.menuItems = buildDeleteSaveActions(s.entries[s.cursor])
		}
		s.menuCursor = 0
		s.menuOpen = true
	case ActionConfirm:
			if len(s.menuItems) == 0 {
				s.menuOpen = false
				return
			}
			item := s.menuItems[s.menuCursor]
			s.menuOpen = false
			if item.id == "cancel" {
				return
			}
			if s.tab == 1 {
				if len(s.stateEntries) == 0 {
					return
				}
				entry := s.stateEntries[s.stateCursor]
				switch item.id {
				case "load_play":
					eCopy := entry
					a.launchOrPickLocalRom(syncer.LaunchRequest{
						RomID:           s.rom.ID,
						LoadState:       &eCopy,
						SkipCompatCheck: true,
					}, false)
				case "dl_state":
					a.execStateAction(entry, "dl_state")
				case "up_state":
					s.confirmKind = "state"
					s.confirmAct = "up_state"
					s.confirmText = fmt.Sprintf("Upload local state '%s' to RomM server?", entry.DisplayName)
					s.confirmWarn = true
				case "del_local":
					s.confirmKind = "state"
					s.confirmAct = "del_local"
					s.confirmText = stateDeleteConfirmText(entry, "del_local")
					s.confirmWarn = true
				case "del_server":
					s.confirmKind = "state"
					s.confirmAct = "del_server"
					s.confirmText = stateDeleteConfirmText(entry, "del_server")
					s.confirmWarn = true
				case "del_both":
					s.confirmKind = "state"
					s.confirmAct = "del_both"
					s.confirmText = stateDeleteConfirmText(entry, "del_both")
					s.confirmWarn = true
				}
				return
			}
			if len(s.entries) == 0 {
				return
			}
			entry := s.entries[s.cursor]
			switch item.id {
			case "load_play":
				a.execSaveAction(entry, "load_play")
			case "duplicate":
				defSlot := syncer.DefaultNewSlotName(entry.Slot + "-copy")
				a.openOSK("Duplicate Save to Slot", defSlot, false, func(val string) {
					slot := syncer.SanitizeSlotName(val)
					if slot == "" {
						slot = defSlot
					}
					a.runDuplicateSave(entry, slot)
				})
			case "switch":
				if entry.HasServer && !entry.IsActive {
					s.confirmKind = "save"
					s.confirmAct = "switch"
					s.confirmText = fmt.Sprintf("Backup current local save and load server slot '%s'?", entry.Slot)
					s.confirmWarn = false
				} else {
					a.execSaveAction(entry, "switch")
				}
			case "upload":
				s.confirmKind = "save"
				s.confirmAct = "upload"
				s.confirmText = fmt.Sprintf("Upload local save to RomM slot '%s' (overwrite server)?", entry.Slot)
				s.confirmWarn = true
			case "del_local":
				s.confirmKind = "save"
				s.confirmAct = "del_local"
				s.confirmText = saveDeleteConfirmText(entry, "del_local")
				s.confirmWarn = true
			case "del_server":
				s.confirmKind = "save"
				s.confirmAct = "del_server"
				s.confirmText = saveDeleteConfirmText(entry, "del_server")
				s.confirmWarn = true
			case "del_both":
				s.confirmKind = "save"
				s.confirmAct = "del_both"
				s.confirmText = saveDeleteConfirmText(entry, "del_both")
				s.confirmWarn = true
			}
		}
		return
	}

	visible := a.savesVisibleRows()
	switch act {
	case ActionBack:
		a.popScreen()
	case ActionL1, ActionR1:
		s.tab = 1 - s.tab
	case ActionUp:
		if s.tab == 1 {
			if s.stateCursor > 0 {
				s.stateCursor--
				if s.stateCursor < s.stateScroll {
					s.stateScroll = s.stateCursor
				}
				if s.stateCursor >= s.stateScroll+visible {
					s.stateScroll = s.stateCursor - visible + 1
				}
			}
		} else {
			if s.cursor > 0 {
				s.cursor--
				if s.cursor < s.scroll {
					s.scroll = s.cursor
				}
				if s.cursor >= s.scroll+visible {
					s.scroll = s.cursor - visible + 1
				}
			}
		}
	case ActionDown:
		if s.tab == 1 {
			if s.stateCursor < len(s.stateEntries)-1 {
				s.stateCursor++
				if s.stateCursor >= s.stateScroll+visible {
					s.stateScroll = s.stateCursor - visible + 1
				}
				if s.stateCursor < s.stateScroll {
					s.stateScroll = s.stateCursor
				}
			}
		} else {
			if s.cursor < len(s.entries)-1 {
				s.cursor++
				if s.cursor >= s.scroll+visible {
					s.scroll = s.cursor - visible + 1
				}
				if s.cursor < s.scroll {
					s.scroll = s.cursor
				}
			}
		}
	case ActionY:
		if s.tab == 1 {
			if len(s.stateEntries) == 0 {
				return
			}
			s.menuItems = buildDeleteStateActions(s.stateEntries[s.stateCursor])
		} else {
			if len(s.entries) == 0 {
				return
			}
			s.menuItems = buildDeleteSaveActions(s.entries[s.cursor])
		}
		s.menuCursor = 0
		s.menuOpen = true
	case ActionConfirm:
		if s.tab == 1 {
			if len(s.stateEntries) == 0 {
				return
			}
			s.menuItems = buildStatePopupActions(s.stateEntries[s.stateCursor])
		} else {
			if len(s.entries) == 0 {
				return
			}
			s.menuItems = buildSavePopupActions(s.entries[s.cursor])
		}
		s.menuCursor = 0
		s.menuOpen = true
	case ActionX:
		a.runTask("Sync Saves & States", "Syncing with RomM...", func(progress func(string, float64)) {
			ctx := context.Background()
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot sync now", colWarn, 3*time.Second)
				return
			}
			res := a.mgr.SyncRom(ctx, s.rom.ID)
			a.refreshPendingCount()
			a.refreshSavesList()
			if len(res.Conflicts) > 0 {
				a.notifyConflicts(res.Conflicts)
			} else if len(res.Errors) > 0 {
				a.showToast("Error: "+res.Errors[0], colDanger, 4*time.Second)
			} else {
				a.showToast(fmt.Sprintf("Synced: ↑%d ↓%d", res.Uploaded, res.Downloaded), colSuccess, 3*time.Second)
			}
		})
	}
}

func (a *App) runDuplicateSave(entry syncer.SaveSlotEntry, newSlot string) {
	s := a.saves
	a.runTask("Duplicating Save", fmt.Sprintf("%s -> %s", entry.Slot, newSlot), func(progress func(string, float64)) {
		ctx := context.Background()
		online, _ := a.mgr.CheckOnline(ctx)
		if !online {
			a.showToast("Offline: cannot duplicate to RomM", colWarn, 3*time.Second)
			return
		}
		if err := a.mgr.DuplicateSaveToSlot(ctx, s.rom.ID, entry, newSlot, true); err != nil {
			a.showToast("Duplicate failed: "+err.Error(), colDanger, 4*time.Second)
			return
		}
		a.refreshSavesList()
		a.showToast("Duplicated & switched to "+newSlot, colSuccess, 3*time.Second)
	})
}

func (a *App) execSaveAction(entry syncer.SaveSlotEntry, action string) {
	s := a.saves
	a.runTask("Updating Save", entry.Slot, func(progress func(string, float64)) {
		ctx := context.Background()
		switch action {
		case "load_play":
			needSwitch := !entry.IsActive
			needDownload := entry.HasServer && (!entry.HasLocal || !entry.IsActive || entry.Badge == syncer.BadgeServerNewer || entry.Badge == syncer.BadgeServerOnly)
			if needDownload {
				online, _ := a.mgr.CheckOnline(ctx)
				if !online {
					if !entry.HasLocal {
						a.showToast("Offline: cannot load server save", colWarn, 3*time.Second)
						return
					}
					if needSwitch {
						if err := a.store.SetRomSaveSlot(s.rom.ID, entry.Slot); err != nil {
							a.showToast("Switch failed: "+err.Error(), colDanger, 4*time.Second)
							return
						}
					}
				} else if err := a.mgr.SwitchSaveSlot(ctx, s.rom.ID, entry); err != nil {
					a.showToast("Load save failed: "+err.Error(), colDanger, 4*time.Second)
					return
				}
			} else if needSwitch {
				if err := a.mgr.SwitchSaveSlot(ctx, s.rom.ID, entry); err != nil {
					a.showToast("Switch failed: "+err.Error(), colDanger, 4*time.Second)
					return
				}
			}
			if a.detail != nil && a.detail.rom != nil && a.detail.rom.ID == s.rom.ID {
				a.openDetail(s.rom.ID, false)
			}
			a.launchOrPickLocalRom(syncer.LaunchRequest{RomID: s.rom.ID, SkipCompatCheck: true}, false)
			return
		case "switch":
			if entry.HasServer {
				online, _ := a.mgr.CheckOnline(ctx)
				if !online {
					a.showToast("Offline: cannot load server slot", colWarn, 3*time.Second)
					return
				}
			}
			oldCore := ""
			if lr, _ := a.store.GetLocalRom(s.rom.ID); lr != nil {
				oldCore = a.mgr.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), lr.CoreOverride)
			}
			if err := a.mgr.SwitchSaveSlot(ctx, s.rom.ID, entry); err != nil {
				a.showToast("Switch failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			newCore := oldCore
			if lr, _ := a.store.GetLocalRom(s.rom.ID); lr != nil {
				newCore = a.mgr.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), lr.CoreOverride)
			}
			if newCore != "" && newCore != oldCore {
				a.showToast(fmt.Sprintf("Active slot: %s (Core -> %s)", entry.Slot, newCore), colSuccess, 3*time.Second)
			} else {
				a.showToast("Active slot set to "+entry.Slot, colSuccess, 3*time.Second)
			}
			if a.detail != nil && a.detail.rom != nil && a.detail.rom.ID == s.rom.ID {
				a.openDetail(s.rom.ID, false)
			}
		case "upload":
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot upload save", colWarn, 3*time.Second)
				return
			}
			if err := a.mgr.UploadSaveSlot(ctx, s.rom.ID, entry, true); err != nil {
				a.showToast("Upload failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Uploaded to slot "+entry.Slot, colSuccess, 3*time.Second)
		case "del_local":
			if err := a.mgr.DeleteLocalSave(s.rom.ID, entry); err != nil {
				a.showToast("Delete failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Local save deleted (backup saved)", colWarn, 3*time.Second)
		case "del_server":
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot delete server save", colWarn, 3*time.Second)
				return
			}
			if err := a.mgr.DeleteServerSave(ctx, s.rom.ID, entry); err != nil {
				a.showToast("Server delete failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Deleted server slot "+entry.Slot, colWarn, 3*time.Second)
		case "del_both":
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot delete server save", colWarn, 3*time.Second)
				return
			}
			if err := a.mgr.DeleteServerSave(ctx, s.rom.ID, entry); err != nil {
				a.showToast("Server delete failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			if err := a.mgr.DeleteLocalSave(s.rom.ID, entry); err != nil {
				a.showToast("Local delete failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Deleted slot "+entry.Slot+" (local backup saved)", colWarn, 3*time.Second)
		}
		a.refreshPendingCount()
		a.refreshSavesList()
	})
}

func (a *App) execStateAction(entry syncer.StateEntry, action string) {
	s := a.saves
	a.runTask("Updating State", entry.DisplayName, func(progress func(string, float64)) {
		ctx := context.Background()
		switch action {
		case "dl_state":
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot download server state", colWarn, 3*time.Second)
				return
			}
			targetSlot := entry.SlotKey
			if !syncer.IsCanonicalSlotKey(targetSlot) {
				targetSlot = "slot0"
			}
			if _, err := a.mgr.DownloadServerStateToSlot(ctx, s.rom.ID, entry, targetSlot); err != nil {
				a.showToast("Download failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Downloaded to "+syncer.SlotKeyDisplayName(targetSlot), colSuccess, 3*time.Second)
		case "up_state":
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot upload state", colWarn, 3*time.Second)
				return
			}
			if err := a.mgr.UploadLocalState(ctx, s.rom.ID, entry); err != nil {
				a.showToast("Upload failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Uploaded "+entry.DisplayName, colSuccess, 3*time.Second)
		case "del_local":
			if err := a.mgr.DeleteLocalState(s.rom.ID, entry); err != nil {
				a.showToast("Delete failed: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			a.showToast("Local state deleted (backup saved)", colWarn, 3*time.Second)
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
			a.showToast("Deleted state (local backup saved)", colWarn, 3*time.Second)
		}
		a.refreshPendingCount()
		a.refreshSavesList()
	})
}

func locationColors(loc syncer.SaveLocation) (color.RGBA, color.RGBA) {
	switch loc {
	case syncer.LocBoth:
		return colCardSel, colAccent
	case syncer.LocServerOnly:
		return colPanel, colAccent
	default:
		return colWarnDim, colWarn
	}
}

func (a *App) renderSaves(c *gfx.Canvas) {
	s := a.saves
	a.drawHeader("Manage Saves & States: " + s.rom.Name)

	// Tab bar: Saves (N) | States (M)
	tabY := 52
	tabH := 28
	savesLabel := fmt.Sprintf("Saves (%d)", len(s.entries))
	statesLabel := fmt.Sprintf("States (%d)", len(s.stateEntries))
	tw1 := a.fonts.MeasureWidth(savesLabel, 12, true) + 28
	tw2 := a.fonts.MeasureWidth(statesLabel, 12, true) + 28
	if s.tab == 0 {
		c.FillRoundRect(16, tabY, tw1, tabH, 7, colCardSel)
		c.StrokeRoundRect(16, tabY, tw1, tabH, 7, colAccent)
		c.DrawText(30, tabY+19, savesLabel, 12, true, colAccent)
		c.FillRoundRect(24+tw1, tabY, tw2, tabH, 7, colCard)
		c.DrawText(38+tw1, tabY+19, statesLabel, 12, true, colMuted)
	} else {
		c.FillRoundRect(16, tabY, tw1, tabH, 7, colCard)
		c.DrawText(30, tabY+19, savesLabel, 12, true, colMuted)
		c.FillRoundRect(24+tw1, tabY, tw2, tabH, 7, colCardSel)
		c.StrokeRoundRect(24+tw1, tabY, tw2, tabH, 7, colAccent)
		c.DrawText(38+tw1, tabY+19, statesLabel, 12, true, colAccent)
	}
	hint := "L1/R1 switch tab"
	hw := a.fonts.MeasureWidth(hint, 10.5, false)
	c.DrawText(c.W-16-hw, tabY+18, hint, 10.5, false, colMuted)

	contentTop := 88
	if s.tab == 1 {
		a.renderSavesStatesTab(c, contentTop)
	} else {
		a.renderSavesBatteryTab(c, contentTop)
	}

	if s.menuOpen {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(360, c.W-60)
		itemH := 34
		mh := 42 + len(s.menuItems)*(itemH+4) + 12
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, colAccent)
		mTitle := "Save Slot Actions"
		if s.tab == 1 {
			mTitle = "Save State Actions"
		}
		c.DrawTextClipped(mx+18, my+26, mw-36, mTitle, 15, true, colAccent)
		for i, it := range s.menuItems {
			y := my + 38 + i*(itemH+4)
			sel := i == s.menuCursor
			bg := colCard
			if sel {
				bg = colCardSel
			}
			c.FillRoundRect(mx+14, y, mw-28, itemH, 6, bg)
			if sel {
				bc := colAccent
				if it.warn {
					bc = colDanger
				}
				c.StrokeRoundRect(mx+14, y, mw-28, itemH, 6, bc)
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
		accent := colAccent
		if s.confirmWarn {
			accent = colDanger
		}
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, accent)
		c.DrawTextClipped(mx+22, my+32, mw-44, "Confirm Action", 16.5, true, accent)
		c.DrawWrappedText(mx+22, my+58, mw-44, 3, s.confirmText, 12, false, colText)
		c.DrawTextClipped(mx+22, my+136, mw-44, "A: Confirm    B: Cancel", 12, true, colAccent)
	}

	if s.syncPromptOpen {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(470, c.W-40)
		mh := 168
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, colWarn)
		c.DrawTextClipped(mx+22, my+32, mw-44, "Saves / States Out of Sync", 16.5, true, colWarn)
		c.DrawWrappedText(mx+22, my+56, mw-44, 2, s.syncPromptMsg+". Sync this game now?", 12, false, colText)
		opts := []string{"Sync Now", "Later"}
		bw := (mw - 52) / 2
		for i, lbl := range opts {
			bx := mx + 20 + i*(bw+12)
			by := my + 108
			bg := colCard
			if i == s.syncPromptCursor {
				bg = colCardSel
			}
			c.FillRoundRect(bx, by, bw, 40, 8, bg)
			if i == s.syncPromptCursor {
				c.StrokeRoundRect(bx, by, bw, 40, 8, colAccent)
			}
			tw := a.fonts.MeasureWidth(lbl, 13, true)
			c.DrawText(bx+(bw-tw)/2, by+25, lbl, 13, true, colText)
		}
	}

	a.drawFooter("L1/R1: Tab  A: Actions  Y: Delete  X: Sync  B: Back")
}

func syncStateEntryThumb(ctx context.Context, client *romm.Client, thumbDir string, e *syncer.StateEntry) {
	if client == nil || !e.HasServer || e.ServerRaw == nil || e.ServerRaw.Screenshot == nil {
		return
	}
	shot := e.ServerRaw.Screenshot
	cachePath := filepath.Join(thumbDir, fmt.Sprintf("state_%d_%d_%d.png", e.ServerID, shot.ID, shot.FileSizeBytes))
	needUse := e.LocalThumbPath == "" || !e.HasLocal
	if !needUse {
		if fi, err := os.Stat(e.LocalThumbPath); err != nil || fi.Size() == 0 {
			needUse = true
		} else if !e.ServerModTime.IsZero() && e.ServerModTime.After(fi.ModTime().Add(5*time.Second)) {
			needUse = true
		}
	}
	if !needUse {
		return
	}
	if _, err := os.Stat(cachePath); err != nil {
		if err := client.DownloadStateScreenshot(ctx, *e.ServerRaw, cachePath); err != nil {
			return
		}
	}
	e.LocalThumbPath = cachePath
}

func syncSaveEntryThumb(ctx context.Context, client *romm.Client, thumbDir string, e *syncer.SaveSlotEntry) {
	if client == nil || !e.HasServer || e.ServerRaw == nil || e.ServerRaw.Screenshot == nil {
		return
	}
	shot := e.ServerRaw.Screenshot
	cachePath := filepath.Join(thumbDir, fmt.Sprintf("save_%d_%d_%d.png", e.ServerID, shot.ID, shot.FileSizeBytes))
	needUse := e.LocalThumbPath == "" || !e.HasLocal
	if !needUse {
		if fi, err := os.Stat(e.LocalThumbPath); err != nil || fi.Size() == 0 {
			needUse = true
		} else if !e.ServerModTime.IsZero() && e.ServerModTime.After(fi.ModTime().Add(5*time.Second)) {
			needUse = true
		}
	}
	if !needUse {
		return
	}
	if _, err := os.Stat(cachePath); err != nil {
		if err := client.DownloadSaveScreenshot(ctx, *e.ServerRaw, cachePath); err != nil {
			return
		}
	}
	e.LocalThumbPath = cachePath
}

func (a *App) renderSavesBatteryTab(c *gfx.Canvas, top int) {
	s := a.saves
	if len(s.entries) == 0 {
		msg := s.statusMsg
		if msg == "" {
			msg = "No saves found."
		}
		c.DrawWrappedText(24, top+40, c.W-48, 4, msg, 14, false, colMuted)
		return
	}
	rightW := clampRightPane(c.W)
	listW := c.W - rightW - 44
	visible := a.savesVisibleRows()
	end := minInt(len(s.entries), s.scroll+visible)

	for i := s.scroll; i < end; i++ {
		e := s.entries[i]
		y := top + (i-s.scroll)*54
		sel := i == s.cursor
		bg := colCard
		if sel {
			bg = colCardSel
		}
		c.FillRoundRect(16, y, listW, 49, 7, bg)
		if sel {
			c.StrokeRoundRect(16, y, listW, 49, 7, colAccent)
		}
		eff := e.Badge
		if e.HasConflict {
			eff = syncer.BadgeConflict
		} else if e.IsQueued {
			eff = syncer.BadgeQueued
		}
		src := syncer.ShortBadgeLabel(eff)
		srcBg, srcFg := badgeColors(eff)
		sw := a.fonts.MeasureWidth(src, 9, true) + 14
		title := e.Slot
		if e.IsActive {
			title = "* " + title
		}
		if e.HasServer && e.ServerID > 0 {
			title = fmt.Sprintf("%s  #%d", title, e.ServerID)
		}
		c.DrawTextClipped(26, y+20, listW-sw-20, title, 12.5, true, colText)
		c.DrawPill(16+listW-sw-6, y+6, src, srcBg, srcFg, 9)

		ts := e.LocalModTime
		if e.HasServer && !e.ServerModTime.IsZero() && (ts.IsZero() || e.ServerModTime.After(ts)) {
			ts = e.ServerModTime
		}
		coreLbl := e.ServerCore
		if coreLbl == "" {
			coreLbl = e.LocalCore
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
		c.DrawTextClipped(26, y+38, listW-18, meta, 10, false, colMuted)
		if e.CompatBadge != "" {
			cbw := a.fonts.MeasureWidth(e.CompatBadge, 8.5, true) + 12
			c.DrawPill(16+listW-cbw-6, y+26, e.CompatBadge, colDanger, colText, 8.5)
		}
	}

	// Right detail pane matching Save States tab layout (thumbnail top + metadata)
	e := s.entries[s.cursor]
	rx := 16 + listW + 12
	rh := c.H - top - 44
	c.FillRoundRect(rx, top, rightW, rh, 10, colPanel)
	c.StrokeRoundRect(rx, top, rightW, rh, 10, colBorder)
	thumbH := minInt(150, rh-165)
	if thumbH < 80 {
		thumbH = 80
	}
	thumbImg := a.cachedImage(e.LocalThumbPath)
	if thumbImg == nil {
		thumbImg = a.cachedImage(a.getLocalCoverPath(s.rom.ID, s.rom.LocalCoverPath))
	}
	if thumbImg != nil {
		c.BlitImageFit(thumbImg, rx+12, top+10, rightW-24, thumbH)
	} else {
		c.FillRoundRect(rx+12, top+10, rightW-24, thumbH, 8, colCard)
		tw := a.fonts.MeasureWidth("NO PREVIEW", 11, true)
		c.DrawText(rx+(rightW-tw)/2, top+10+thumbH/2+4, "NO PREVIEW", 11, true, colMuted)
	}

	y := top + 28 + thumbH
	title := e.Slot
	if e.HasServer && e.ServerID > 0 {
		title = fmt.Sprintf("%s (#%d)", title, e.ServerID)
	}
	c.DrawTextClipped(rx+14, y, rightW-28, title, 14, true, colText)
	y += 10
	effBadge := e.Badge
	if e.HasConflict {
		effBadge = syncer.BadgeConflict
	} else if e.IsQueued {
		effBadge = syncer.BadgeQueued
	}
	sbg, sfg := badgeColors(effBadge)
	px := rx + 14
	pw := c.DrawPill(px, y, syncer.ShortBadgeLabel(effBadge), sbg, sfg, 9.5)
	px += pw + 6
	if e.IsActive {
		c.DrawPill(px, y, "ACTIVE", colSuccess, colText, 9)
	}
	y += 28

	if e.HasServer {
		c.DrawTextClipped(rx+14, y, rightW-28, "Server: "+e.ServerModTime.Local().Format("2006-01-02 15:04"), 10.5, false, colText)
		y += 16
		srvCore := e.ServerCore
		if srvCore == "" {
			srvCore = "-"
		}
		dev := e.DeviceLabel
		if dev == "" {
			dev = shortStr(e.ServerDevice, 12)
		}
		c.DrawTextClipped(rx+14, y, rightW-28, fmt.Sprintf("Core: %s · %s", srvCore, formatBytes(e.ServerSize)), 10, false, colMuted)
		y += 16
		c.DrawTextClipped(rx+14, y, rightW-28, "From: "+dev, 10.5, true, colAccent)
		y += 16
	}
	if e.HasLocal {
		c.DrawTextClipped(rx+14, y, rightW-28, fmt.Sprintf("Local:  %s (%s)", e.LocalModTime.Local().Format("2006-01-02 15:04"), formatBytes(e.LocalSize)), 10.5, false, colText)
		y += 16
		if !e.HasServer && e.DeviceLabel != "" {
			c.DrawTextClipped(rx+14, y, rightW-28, "From: "+e.DeviceLabel, 10.5, true, colAccent)
			y += 16
		}
	}
	if (e.HasConflict || e.LastError != "") && y+12 < top+rh {
		msg := e.Reason
		if e.LastError != "" {
			msg = e.LastError
		}
		c.DrawTextClipped(rx+14, y, rightW-28, msg, 9.5, true, colDanger)
	}
}

func (a *App) renderSavesStatesTab(c *gfx.Canvas, top int) {
	s := a.saves
	if len(s.stateEntries) == 0 {
		msg := s.stateStatus
		if msg == "" {
			msg = "No save states found."
		}
		c.DrawWrappedText(24, top+40, c.W-48, 4, msg, 14, false, colMuted)
		return
	}
	rightW := clampRightPane(c.W)
	listW := c.W - rightW - 44
	visible := a.savesVisibleRows()
	end := minInt(len(s.stateEntries), s.stateScroll+visible)

	for i := s.stateScroll; i < end; i++ {
		e := s.stateEntries[i]
		y := top + (i-s.stateScroll)*54
		sel := i == s.stateCursor
		bg := colCard
		if sel {
			bg = colCardSel
		}
		c.FillRoundRect(16, y, listW, 49, 7, bg)
		if sel {
			c.StrokeRoundRect(16, y, listW, 49, 7, colAccent)
		}
		eff := e.Badge
		if e.InSync && eff != syncer.BadgeQueued && eff != syncer.BadgeConflict {
			eff = syncer.BadgeSynced
		}
		src := syncer.ShortBadgeLabel(eff)
		srcBg, srcFg := badgeColors(eff)
		sw := a.fonts.MeasureWidth(src, 9, true) + 14
		title := e.DisplayName
		if e.HasServer && e.ServerID > 0 {
			title = fmt.Sprintf("%s  #%d", title, e.ServerID)
		}
		c.DrawTextClipped(26, y+20, listW-sw-20, title, 12.5, true, colText)
		c.DrawPill(16+listW-sw-6, y+6, src, srcBg, srcFg, 9)

		ts := e.LocalModTime
		if e.HasServer && !e.ServerModTime.IsZero() && (ts.IsZero() || e.ServerModTime.After(ts)) {
			ts = e.ServerModTime
		}
		coreLbl := e.ServerCore
		if coreLbl == "" {
			coreLbl = e.LocalCore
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
		c.DrawTextClipped(26, y+38, listW-18, meta, 10, false, colMuted)
		if e.CompatBadge != "" {
			cbw := a.fonts.MeasureWidth(e.CompatBadge, 8.5, true) + 12
			c.DrawPill(16+listW-cbw-6, y+26, e.CompatBadge, colDanger, colText, 8.5)
		}
	}

	// Right detail pane with thumbnail + year + core + compatibility badge
	e := s.stateEntries[s.stateCursor]
	rx := 16 + listW + 12
	rh := c.H - top - 44
	c.FillRoundRect(rx, top, rightW, rh, 10, colPanel)
	c.StrokeRoundRect(rx, top, rightW, rh, 10, colBorder)
	thumbH := minInt(150, rh-165)
	if thumbH < 80 {
		thumbH = 80
	}
	if img := a.cachedImage(e.LocalThumbPath); img != nil {
		c.BlitImageFit(img, rx+12, top+10, rightW-24, thumbH)
	} else {
		c.FillRoundRect(rx+12, top+10, rightW-24, thumbH, 8, colCard)
		tw := a.fonts.MeasureWidth("NO PREVIEW", 11, true)
		c.DrawText(rx+(rightW-tw)/2, top+10+thumbH/2+4, "NO PREVIEW", 11, true, colMuted)
	}

	y := top + 28 + thumbH
	title := e.DisplayName
	if e.HasServer && e.ServerID > 0 {
		title = fmt.Sprintf("%s (#%d)", title, e.ServerID)
	}
	c.DrawTextClipped(rx+14, y, rightW-28, title, 14, true, colText)
	y += 10
	effStateBadge := e.Badge
	if e.InSync && effStateBadge != syncer.BadgeQueued && effStateBadge != syncer.BadgeConflict {
		effStateBadge = syncer.BadgeSynced
	}
	sbg, sfg := badgeColors(effStateBadge)
	bpx := rx + 14
	bpw := c.DrawPill(bpx, y, syncer.ShortBadgeLabel(effStateBadge), sbg, sfg, 9.5)
	switch e.Compatibility {
	case syncer.CompatMatch:
		c.DrawPill(bpx+bpw+6, y, "CORE MATCH", colSuccess, colText, 9)
	case syncer.CompatSwitchable:
		c.DrawPill(bpx+bpw+6, y, "AUTO-SWITCH: "+e.ServerCore, colAccent, colBg, 9)
	case syncer.CompatMismatch:
		c.DrawPill(bpx+bpw+6, y, "MISSING: "+e.ServerCore, colDanger, colText, 9)
	}
	if e.CompatBadge != "" {
		y += 22
		c.DrawPill(rx+14, y, e.CompatBadge, colDanger, colText, 9)
	}
	y += 28
	if e.HasServer {
		c.DrawTextClipped(rx+14, y, rightW-28, "Server: "+e.ServerModTime.Local().Format("2006-01-02 15:04"), 10.5, false, colText)
		y += 16
		srvCore := e.ServerCore
		if srvCore == "" {
			srvCore = "-"
		}
		dev := e.DeviceLabel
		if dev == "" {
			dev = shortStr(e.ServerDevice, 12)
		}
		c.DrawTextClipped(rx+14, y, rightW-28, fmt.Sprintf("Core: %s · %s", srvCore, formatBytes(e.ServerSize)), 10, false, colMuted)
		y += 16
		c.DrawTextClipped(rx+14, y, rightW-28, "From: "+dev, 10.5, true, colAccent)
		y += 16
	}
	if e.HasLocal {
		c.DrawTextClipped(rx+14, y, rightW-28, "Local:  "+e.LocalModTime.Local().Format("2006-01-02 15:04"), 10.5, false, colText)
		y += 16
		c.DrawTextClipped(rx+14, y, rightW-28, fmt.Sprintf("Core: %s · %s", e.LocalCore, formatBytes(e.LocalSize)), 10, false, colMuted)
		y += 16
	}
	if e.Reason != "" {
		c.DrawWrappedText(rx+14, y+4, rightW-28, 2, e.Reason, 10, false, colAccent)
	}
}
