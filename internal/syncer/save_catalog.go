package syncer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

type SaveLocation string

const (
	LocLocalOnly  SaveLocation = "LOCAL ONLY"
	LocServerOnly SaveLocation = "SERVER ONLY"
	LocBoth       SaveLocation = "LOCAL + SERVER"
)

type SaveSlotEntry struct {
	Slot           string
	IsActive       bool
	IsHistorical   bool
	Location       SaveLocation
	Badge          SyncBadge
	Reason         string
	HasLocal       bool
	LocalPath      string
	LocalFileName  string
	LocalMD5       string
	LocalSize      int64
	LocalModTime   time.Time
	LocalCore      string
	LocalThumbPath string
	HasServer      bool
	ServerID       int
	ServerFileName string
	ServerMD5      string
	ServerSize     int64
	ServerModTime  time.Time
	ServerDevice   string
	DeviceLabel    string
	ServerCore     string
	IsBrowserSave  bool
	ServerRaw      *romm.SaveSchema
	serverLabels   []string
	CompatBadge    string
	CompatDetail   string
	HasConflict    bool
	IsQueued       bool
	LastError      string
}

func (e SaveSlotEntry) EffectiveTime() time.Time {
	t := e.LocalModTime
	if !e.ServerModTime.IsZero() && e.ServerModTime.After(t) {
		t = e.ServerModTime
	}
	return t
}

func findSaveScreenshotPath(localSavePath, stateDir, romStem string) string {
	if localSavePath != "" {
		if fi, err := os.Stat(localSavePath + ".png"); err == nil && fi.Size() > 0 {
			return localSavePath + ".png"
		}
	}
	if stateDir != "" && romStem != "" {
		var bestPath string
		var bestTime time.Time
		for _, ls := range ScanLocalStates(stateDir, romStem) {
			if ls.ThumbPath == "" {
				continue
			}
			if fi, err := os.Stat(ls.ThumbPath); err == nil && fi.Size() > 0 && fi.ModTime().After(bestTime) {
				bestPath = ls.ThumbPath
				bestTime = fi.ModTime()
			}
		}
		return bestPath
	}
	return ""
}

func effectiveActiveSlot(lr store.LocalRom, defaultSlot string) string {
	if strings.TrimSpace(lr.SaveSlot) != "" {
		return lr.SaveSlot
	}
	if strings.TrimSpace(defaultSlot) != "" {
		return defaultSlot
	}
	return "autosave"
}

func BuildSaveCatalog(
	ctx context.Context,
	client *romm.Client,
	st *store.Store,
	online bool,
	romID int,
	lr store.LocalRom,
	activeCore string,
	defaultSlot string,
	deviceID string,
	activeConflicts []SyncConflict,
	paths rocknix.Paths,
) ([]SaveSlotEntry, error) {
	activeSlot := effectiveActiveSlot(lr, defaultSlot)
	localSaves := ScanLocalSaves(paths.PlatformRomDir(lr.PlatformDir), lr.RomStem)

	var latestLocal *LocalSave
	for i := range localSaves {
		if latestLocal == nil || localSaves[i].ModTime.After(latestLocal.ModTime) {
			latestLocal = &localSaves[i]
		}
	}

	pendingBySlot := map[string]store.PendingOp{}
	if pendingOps, err := st.ListPendingOps(); err == nil {
		for _, op := range pendingOps {
			if op.Kind == "save" && op.RomID == romID {
				pendingBySlot[op.SlotKey] = op
			}
		}
	}

	conflictBySlot := map[string]SyncConflict{}
	for _, c := range activeConflicts {
		if c.Kind == "save" && c.RomID == romID {
			conflictBySlot[c.SlotKey] = c
		}
	}

	lastErr := ""
	if h, err := st.LatestHistoryForRom(romID, "save"); err == nil && h != nil && !h.OK {
		lastErr = h.Detail
	}

	entriesMap := map[string]*SaveSlotEntry{}
	ensure := func(slot string) *SaveSlotEntry {
		if e, ok := entriesMap[slot]; ok {
			return e
		}
		e := &SaveSlotEntry{
			Slot:      slot,
			IsActive:  slot == activeSlot,
			Badge:     BadgeNoSave,
			LocalCore: activeCore,
		}
		entriesMap[slot] = e
		return e
	}

	if latestLocal != nil {
		e := ensure(activeSlot)
		e.HasLocal = true
		e.LocalPath = latestLocal.Path
		e.LocalFileName = latestLocal.FileName
		e.LocalMD5 = latestLocal.MD5
		e.LocalSize = latestLocal.Size
		e.LocalModTime = latestLocal.ModTime
		if _, err := os.Stat(latestLocal.Path + ".png"); err == nil {
			e.LocalThumbPath = latestLocal.Path + ".png"
		}
	}

	var fetchErr error
	var historical []SaveSlotEntry
	if online && client != nil {
		pctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		srvSaves, err := client.ListSaves(pctx, romID, deviceID)
		cancel()
		if err != nil {
			fetchErr = err
		} else {
			sortedSrv := make([]romm.SaveSchema, len(srvSaves))
			copy(sortedSrv, srvSaves)
			sort.Slice(sortedSrv, func(i, j int) bool {
				if !sortedSrv[i].UpdatedAt.Equal(sortedSrv[j].UpdatedAt) {
					return sortedSrv[i].UpdatedAt.After(sortedSrv[j].UpdatedAt)
				}
				return sortedSrv[i].ID > sortedSrv[j].ID
			})

			resolveSlot := func(rs romm.SaveSchema) string {
				s := rs.SlotName()
				if s == "" {
					s = defaultSlot
					if s == "" {
						s = "autosave"
					}
				}
				return s
			}

			bindSave := func(e *SaveSlotEntry, rs romm.SaveSchema) {
				rsCopy := rs
				e.HasServer = true
				e.ServerID = rs.ID
				e.ServerFileName = rs.FileName
				e.ServerMD5 = rs.ContentHash
				e.ServerSize = rs.FileSizeBytes
				e.ServerModTime = rs.UpdatedAt
				e.ServerCore = strings.TrimSpace(rs.Emulator)
				e.IsBrowserSave = rs.SlotName() == ""
				e.ServerRaw = &rsCopy
				e.serverLabels = rs.Labels
				e.CompatBadge, e.CompatDetail = evaluateLabelCompat(rs.Labels, activeCore, paths.BIOSDir, rocknix.InstalledCoresDir)
				if rs.OriginDeviceID != nil {
					e.ServerDevice = *rs.OriginDeviceID
				}
			}

			matchedIDs := map[int]bool{}

			// Pass 1: if local save exists, match activeSlot to an exact-MD5 server save first.
			if latestLocal != nil {
				ae := ensure(activeSlot)
				for _, rs := range sortedSrv {
					if matchedIDs[rs.ID] || rs.ContentHash == "" || rs.ContentHash != latestLocal.MD5 {
						continue
					}
					if resolveSlot(rs) != activeSlot {
						continue
					}
					bindSave(ae, rs)
					matchedIDs[rs.ID] = true
					break
				}
				// Pass 2: if still unmatched, bind the newest unmatched server save in activeSlot.
				if !ae.HasServer {
					for _, rs := range sortedSrv {
						if matchedIDs[rs.ID] || resolveSlot(rs) != activeSlot {
							continue
						}
						bindSave(ae, rs)
						matchedIDs[rs.ID] = true
						break
					}
				}
			}

			// Ensure slots with pending ops or conflicts are visible and bound to newest unmatched server save.
			for slot := range pendingBySlot {
				e := ensure(slot)
				if !e.HasServer {
					for _, rs := range sortedSrv {
						if matchedIDs[rs.ID] || resolveSlot(rs) != slot {
							continue
						}
						bindSave(e, rs)
						matchedIDs[rs.ID] = true
						break
					}
				}
			}
			for slot := range conflictBySlot {
				e := ensure(slot)
				if !e.HasServer {
					for _, rs := range sortedSrv {
						if matchedIDs[rs.ID] || resolveSlot(rs) != slot {
							continue
						}
						bindSave(e, rs)
						matchedIDs[rs.ID] = true
						break
					}
				}
			}

			// Pass 3: include EVERY remaining unmatched server save (never collapse older versions!).
			for _, rs := range sortedSrv {
				if matchedIDs[rs.ID] {
					continue
				}
				slot := resolveSlot(rs)
				_, alreadyHaveSlot := entriesMap[slot]
				if !alreadyHaveSlot {
					e := ensure(slot)
					bindSave(e, rs)
					matchedIDs[rs.ID] = true
					continue
				}
				se := SaveSlotEntry{
					Slot:         slot,
					IsActive:     false,
					IsHistorical: true,
					Location:     LocServerOnly,
					Badge:        BadgeServerOnly,
					LocalCore:    activeCore,
					Reason:       "Server save — Load & Play or Switch to download",
				}
				bindSave(&se, rs)
				historical = append(historical, se)
				matchedIDs[rs.ID] = true
			}
		}
	}

	// Ensure slots with pending ops or conflicts are visible even if offline.
	for slot := range pendingBySlot {
		ensure(slot)
	}
	for slot := range conflictBySlot {
		ensure(slot)
	}

	var out []SaveSlotEntry
	for _, e := range entriesMap {
		if op, ok := pendingBySlot[e.Slot]; ok {
			e.IsQueued = true
			if op.LastError != "" {
				e.LastError = op.LastError
			}
		}
		if c, ok := conflictBySlot[e.Slot]; ok {
			e.HasConflict = true
			if c.Reason != "" {
				e.LastError = c.Reason
			}
			if !e.HasServer && c.ServerID > 0 {
				e.HasServer = true
				e.ServerID = c.ServerID
				e.ServerMD5 = c.ServerMD5
				e.ServerSize = c.ServerSize
				e.ServerModTime = c.ServerModTime
			}
		}
		if e.LastError == "" && e.IsActive && lastErr != "" {
			e.LastError = lastErr
		}

		switch {
		case e.HasLocal && e.HasServer:
			e.Location = LocBoth
		case e.HasLocal:
			e.Location = LocLocalOnly
		case e.HasServer:
			e.Location = LocServerOnly
		default:
			e.Location = LocLocalOnly
		}

		isEmptyLocal := e.HasLocal && IsEmptySaveFile(e.LocalPath)
		switch {
		case e.HasConflict:
			e.Badge = BadgeConflict
			e.Reason = "Both local & server modified — resolve, replace, or duplicate to new slot"
			if e.LastError != "" {
				e.Reason += " (" + e.LastError + ")"
			}
		case e.IsQueued:
			e.Badge = BadgeQueued
			if e.LastError != "" {
				e.Reason = "Queued (retry failed): " + e.LastError
			} else {
				e.Reason = "Saved offline — queued for upload when online"
			}
		case e.HasLocal && e.HasServer:
			ledger, _ := st.GetSaveLedger(romID, e.Slot, e.LocalFileName)
			b := classifyPair(e.LocalMD5, e.ServerMD5, ledger != nil,
				func() bool { return e.LocalMD5 != ledger.LastSyncedLocalMD5 },
				func() bool {
					return (e.ServerMD5 != "" && e.ServerMD5 != ledger.LastSyncedSrvMD5) ||
						e.ServerID != ledger.LastSyncedServerID
				},
				e.LocalModTime, e.ServerModTime,
			)
			e.Badge = b
			switch b {
			case BadgeSynced:
				e.Reason = "In sync with RomM server"
			case BadgeLocalNewer:
				e.Reason = "Local save is newer — press X or Upload to push to server"
			case BadgeServerNewer:
				e.Reason = "Server save is newer — switch/load or sync to pull"
			case BadgeConflict:
				e.HasConflict = true
				e.Reason = "Both local & server differ — replace or duplicate to new slot"
			}
			if isEmptyLocal && b == BadgeSynced {
				e.CompatBadge = "EMPTY"
				e.Reason = "Empty / uninitialized save (no in-game save yet)"
			}
		case e.HasLocal && !e.HasServer:
			if isEmptyLocal {
				e.Badge = BadgeLocalOnly
				e.CompatBadge = "EMPTY"
				e.Reason = "Empty / uninitialized save (no in-game save yet — auto-upload skipped)"
			} else if !online {
				e.Badge = BadgeOffline
				e.Reason = "Offline — cannot verify or upload to server yet"
			} else if e.LastError != "" {
				e.Badge = BadgeLocalOnly
				e.Reason = "Not on server (last error: " + e.LastError + ")"
			} else {
				e.Badge = BadgeLocalOnly
				e.Reason = "Only on device — not uploaded to server yet"
			}
		case !e.HasLocal && e.HasServer:
			e.Badge = BadgeServerOnly
			if e.IsActive {
				e.Reason = "On server only — load or sync to download to device"
			} else {
				e.Reason = "Inactive server slot — switch to load it on device"
			}
		default:
			e.Badge = BadgeNoSave
			if e.LastError != "" {
				e.Reason = "Sync error: " + e.LastError
			}
		}

		out = append(out, *e)
	}

	out = append(out, historical...)
	sort.Slice(out, func(i, j int) bool {
		ti, tj := out[i].EffectiveTime(), out[j].EffectiveTime()
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		if out[i].ServerID != out[j].ServerID {
			return out[i].ServerID > out[j].ServerID
		}
		if out[i].IsActive != out[j].IsActive {
			return out[i].IsActive
		}
		return out[i].Slot < out[j].Slot
	})
	return out, fetchErr
}

func (m *Manager) BuildSaveCatalogForRom(ctx context.Context, romID int, online bool) ([]SaveSlotEntry, error) {
	lr, err := m.store.GetLocalRom(romID)
	var effectiveLR store.LocalRom
	if err == nil && lr != nil {
		effectiveLR = *lr
	} else {
		rom, rErr := m.store.GetRom(romID)
		if rErr != nil || rom == nil {
			return nil, fmt.Errorf("rom %d not found", romID)
		}
		fsSlug := ""
		if plat, pErr := m.store.GetPlatformByID(rom.PlatformID); pErr == nil && plat != nil {
			fsSlug = plat.FSSlug
		}
		pdir := rocknix.ResolvePlatformDir(rom.PlatformSlug, fsSlug, m.cfg.PlatformOverrides)
		stem := rom.FSNameNoExt
		if stem == "" && rom.FSName != "" {
			stem = strings.TrimSuffix(rom.FSName, filepath.Ext(rom.FSName))
		}
		effectiveLR = store.LocalRom{
			RomID:       rom.ID,
			PlatformDir: pdir,
			RomStem:     stem,
		}
	}
	core := m.ActiveCoreFor(effectiveLR.PlatformDir, filepath.Base(effectiveLR.LocalPath), effectiveLR.CoreOverride)
	entries, err := BuildSaveCatalog(ctx, m.client, m.store, online, romID, effectiveLR, core, m.cfg.DefaultSaveSlot, m.cfg.DeviceID, m.Conflicts(), m.Paths())
	for i := range entries {
		e := &entries[i]
		e.DeviceLabel = m.ResolveDeviceLabel(ctx, e.ServerDevice, e.serverLabels, e.IsBrowserSave, e.HasLocal && !e.HasServer)
	}
	return entries, err
}

func (m *Manager) SwitchSaveSlot(ctx context.Context, romID int, entry SaveSlotEntry) error {
	rom, err := m.store.GetRom(romID)
	if err != nil || rom == nil {
		return fmt.Errorf("rom %d not found", romID)
	}
	lr, err := m.store.GetLocalRom(romID)
	if err != nil || lr == nil {
		return fmt.Errorf("rom %d not downloaded", romID)
	}
	paths := m.Paths()
	platDir := paths.PlatformRomDir(lr.PlatformDir)
	localSaves := ScanLocalSaves(platDir, lr.RomStem)
	preferred := filepath.Join(platDir, canonicalLocalSaveName(lr.RomStem, entry.ServerFileName, ".srm"))
	targetPath := preferred
	prefExt := strings.ToLower(filepath.Ext(preferred))
	if entry.ServerFileName == "" && len(localSaves) > 0 {
		targetPath = localSaves[0].Path
	} else {
		for _, ls := range localSaves {
			if strings.ToLower(filepath.Ext(ls.Path)) == prefExt {
				targetPath = ls.Path
				break
			}
		}
	}

	if entry.HasServer && entry.ServerID > 0 {
		skipDownload := false
		if !m.IsOnline() && entry.HasLocal && entry.LocalPath != "" {
			if _, statErr := os.Stat(entry.LocalPath); statErr == nil {
				skipDownload = true
			}
		}
		if !skipDownload {
			if _, err := rocknix.BackupFile(targetPath, paths.SaveBackupDir(lr.PlatformDir), m.cfg.BackupKeepCount); err != nil {
				return err
			}
			if _, err := m.client.DownloadSave(ctx, entry.ServerID, m.cfg.DeviceID, "", targetPath); err != nil {
				if romm.IsNotFound(err) {
					return fmt.Errorf("server save #%d file missing (HTTP 404)", entry.ServerID)
				}
				return err
			}
			if !entry.ServerModTime.IsZero() {
				_ = os.Chtimes(targetPath, entry.ServerModTime, entry.ServerModTime)
			}
			if entry.ServerRaw != nil && entry.ServerRaw.Screenshot != nil {
				_ = m.client.DownloadSaveScreenshot(ctx, *entry.ServerRaw, targetPath+".png")
				if !entry.ServerModTime.IsZero() {
					_ = os.Chtimes(targetPath+".png", entry.ServerModTime, entry.ServerModTime)
				}
			}
			newMD5, _ := MD5File(targetPath)
			_ = m.client.MarkSaveDownloaded(ctx, entry.ServerID, m.cfg.DeviceID, newMD5)
			srvMD5 := entry.ServerMD5
			if srvMD5 == "" {
				srvMD5 = newMD5
			}
			_ = m.store.UpsertSaveLedger(store.SaveLedgerEntry{
				RomID: romID, Slot: entry.Slot, FileName: filepath.Base(targetPath), LocalPath: targetPath,
				LastSyncedLocalMD5: newMD5, LastSyncedServerID: entry.ServerID, LastSyncedSrvMD5: srvMD5,
			})
		}
	}
	if err := m.store.SetRomSaveSlot(romID, entry.Slot); err != nil {
		return err
	}
	// Auto-switch RetroArch core to match the selected save's core if installed.
	if entry.ServerCore != "" {
		m.AutoSwitchCoreForName(romID, entry.ServerCore)
	}
	_ = m.store.DeletePendingOpByKey("save", romID, entry.Slot)
	m.RemoveConflictByKey("save", romID, entry.Slot)
	_ = m.store.AddHistory(store.SyncHistoryEntry{
		Kind: "save", Action: "switch-slot", RomID: romID, RomName: rom.Name,
		Detail: entry.Slot, OK: true,
	})
	return nil
}

func (m *Manager) DuplicateSaveToSlot(ctx context.Context, romID int, entry SaveSlotEntry, newSlot string, switchToNew bool) error {
	cleanSlot := SanitizeSlotName(newSlot)
	if cleanSlot == "" {
		return fmt.Errorf("invalid slot name")
	}
	rom, err := m.store.GetRom(romID)
	if err != nil || rom == nil {
		return fmt.Errorf("rom %d not found", romID)
	}
	lr, err := m.store.GetLocalRom(romID)
	if err != nil || lr == nil {
		return fmt.Errorf("rom %d not downloaded", romID)
	}
	core := m.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), lr.CoreOverride)

	srcPath := entry.LocalPath
	fileName := entry.LocalFileName
	cleanupTmp := ""
	if !entry.HasLocal {
		if !entry.HasServer || entry.ServerID <= 0 {
			return fmt.Errorf("no save file available to duplicate")
		}
		tmpFile, err := os.CreateTemp("", "romm-dup-*.srm")
		if err != nil {
			return err
		}
		tmpPath := tmpFile.Name()
		_ = tmpFile.Close()
		cleanupTmp = tmpPath
		if _, err := m.client.DownloadSave(ctx, entry.ServerID, m.cfg.DeviceID, "", tmpPath); err != nil {
			_ = os.Remove(tmpPath)
			return err
		}
		srcPath = tmpPath
		fileName = entry.ServerFileName
		if fileName == "" {
			fileName = lr.RomStem + ".srm"
		}
	}
	if cleanupTmp != "" {
		defer os.Remove(cleanupTmp)
	}

	md5, err := MD5File(srcPath)
	if err != nil {
		return err
	}
	saved, err := m.client.UploadSave(ctx, romm.UploadSaveParams{
		RomID: romID, FilePath: srcPath, FileName: fileName,
		Emulator: saveEmulatorForCore(core), Core: core, Slot: cleanSlot,
		DeviceID: m.cfg.DeviceID, ContentHash: md5, Overwrite: false,
	})
	if err != nil {
		return err
	}
	if switchToNew {
		if err := m.store.SetRomSaveSlot(romID, cleanSlot); err != nil {
			return err
		}
	}
	srvMD5 := saved.ContentHash
	if srvMD5 == "" {
		srvMD5 = md5
	}
	ledgerLocalPath := entry.LocalPath
	if ledgerLocalPath == "" {
		ledgerLocalPath = filepath.Join(m.Paths().PlatformRomDir(lr.PlatformDir), fileName)
	}
	_ = m.store.UpsertSaveLedger(store.SaveLedgerEntry{
		RomID: romID, Slot: cleanSlot, FileName: fileName, LocalPath: ledgerLocalPath,
		LastSyncedLocalMD5: md5, LastSyncedServerID: saved.ID, LastSyncedSrvMD5: srvMD5,
	})
	_ = m.store.AddHistory(store.SyncHistoryEntry{
		Kind: "save", Action: "duplicate-slot", RomID: romID, RomName: rom.Name,
		Detail: fmt.Sprintf("%s -> %s", entry.Slot, cleanSlot), OK: true,
	})
	return nil
}

func (m *Manager) UploadSaveSlot(ctx context.Context, romID int, entry SaveSlotEntry, overwrite bool) error {
	if !entry.HasLocal || entry.LocalPath == "" {
		return fmt.Errorf("no local save file to upload")
	}
	rom, err := m.store.GetRom(romID)
	if err != nil || rom == nil {
		return fmt.Errorf("rom %d not found", romID)
	}
	lr, err := m.store.GetLocalRom(romID)
	if err != nil || lr == nil {
		return fmt.Errorf("rom %d not downloaded", romID)
	}
	core := m.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), lr.CoreOverride)
	md5, err := MD5File(entry.LocalPath)
	if err != nil {
		return err
	}
	shotPath := findSaveScreenshotPath(entry.LocalPath, m.Paths().PlatformSaveStatesDir(lr.PlatformDir), lr.RomStem)
	saved, err := m.client.UploadSave(ctx, romm.UploadSaveParams{
		RomID: romID, FilePath: entry.LocalPath, FileName: entry.LocalFileName, ScreenshotPath: shotPath,
		Emulator: saveEmulatorForCore(core), Core: core, Slot: entry.Slot,
		DeviceID: m.cfg.DeviceID, ContentHash: md5, Overwrite: overwrite,
	})
	if err != nil {
		_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "upload", RomID: romID, RomName: rom.Name, Detail: err.Error(), OK: false})
		return err
	}
	srvMD5 := saved.ContentHash
	if srvMD5 == "" {
		srvMD5 = md5
	}
	_ = m.store.UpsertSaveLedger(store.SaveLedgerEntry{
		RomID: romID, Slot: entry.Slot, FileName: entry.LocalFileName, LocalPath: entry.LocalPath,
		LastSyncedLocalMD5: md5, LastSyncedServerID: saved.ID, LastSyncedSrvMD5: srvMD5,
	})
	_ = m.store.DeletePendingOpByKey("save", romID, entry.Slot)
	m.RemoveConflictByKey("save", romID, entry.Slot)
	_ = m.store.AddHistory(store.SyncHistoryEntry{
		Kind: "save", Action: "upload", RomID: romID, RomName: rom.Name,
		Detail: entry.Slot, OK: true,
	})
	m.tagSaveLabelsBestEffort(ctx, saved.ID, core)
	return nil
}

func (m *Manager) DeleteLocalSave(romID int, entry SaveSlotEntry) error {
	if !entry.HasLocal || entry.LocalPath == "" {
		return fmt.Errorf("no local save file to delete")
	}
	rom, _ := m.store.GetRom(romID)
	romName := fmt.Sprintf("ROM #%d", romID)
	if rom != nil {
		romName = rom.Name
	}
	lr, _ := m.store.GetLocalRom(romID)
	if lr != nil {
		if _, err := rocknix.BackupFile(entry.LocalPath, m.Paths().SaveBackupDir(lr.PlatformDir), m.cfg.BackupKeepCount); err != nil {
			return err
		}
	}
	if err := os.Remove(entry.LocalPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	_ = m.store.DeleteSaveLedger(romID, entry.Slot)
	_ = m.store.DeletePendingOpByKey("save", romID, entry.Slot)
	m.RemoveConflictByKey("save", romID, entry.Slot)
	_ = m.store.AddHistory(store.SyncHistoryEntry{
		Kind: "save", Action: "delete-local", RomID: romID, RomName: romName,
		Detail: entry.LocalFileName, OK: true,
	})
	return nil
}

func (m *Manager) DeleteServerSave(ctx context.Context, romID int, entry SaveSlotEntry) error {
	if !entry.HasServer || entry.ServerID <= 0 {
		return fmt.Errorf("no server save to delete")
	}
	rom, _ := m.store.GetRom(romID)
	romName := fmt.Sprintf("ROM #%d", romID)
	if rom != nil {
		romName = rom.Name
	}
	if err := m.client.DeleteSave(ctx, entry.ServerID); err != nil {
		_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "delete-server", RomID: romID, RomName: romName, Detail: err.Error(), OK: false})
		return err
	}
	if !entry.IsHistorical {
		_ = m.store.DeleteSaveLedger(romID, entry.Slot)
		m.RemoveConflictByKey("save", romID, entry.Slot)
	} else if ledger, lErr := m.store.GetSaveLedger(romID, entry.Slot, ""); lErr == nil && ledger != nil && ledger.LastSyncedServerID == entry.ServerID {
		_ = m.store.DeleteSaveLedger(romID, entry.Slot)
	}
	_ = m.store.AddHistory(store.SyncHistoryEntry{
		Kind: "save", Action: "delete-server", RomID: romID, RomName: romName,
		Detail: fmt.Sprintf("%s (#%d)", entry.Slot, entry.ServerID), OK: true,
	})
	return nil
}
