package syncer

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"romm-sync/internal/romm"
)

type SyncBadge string

const (
	BadgeNoSave      SyncBadge = "NO SAVE"
	BadgeSynced      SyncBadge = "SYNCED"
	BadgeLocalNewer  SyncBadge = "LOCAL NEWER"
	BadgeServerNewer SyncBadge = "SERVER NEWER"
	BadgeConflict    SyncBadge = "CONFLICT"
	BadgeQueued      SyncBadge = "QUEUED"
	BadgeLocalOnly   SyncBadge = "LOCAL ONLY"
	BadgeServerOnly  SyncBadge = "SERVER ONLY"
	BadgeOffline     SyncBadge = "LOCAL (OFFLINE)"
)

// ShortBadgeLabel returns the unified compact badge label used across UI screens.
func ShortBadgeLabel(b SyncBadge) string {
	switch b {
	case BadgeSynced:
		return "SYNC"
	case BadgeServerNewer, BadgeServerOnly:
		return "SERVER"
	case BadgeLocalNewer, BadgeLocalOnly:
		return "LOCAL"
	case BadgeQueued:
		return "QUEUE"
	case BadgeConflict:
		return "CONFLICT"
	case BadgeOffline:
		return "OFFLINE"
	case BadgeNoSave:
		return "NO SAVE"
	default:
		return string(b)
	}
}

type RomSyncStatus struct {
	SaveBadge               SyncBadge
	ActiveSaveSlot          string
	SaveReason              string
	LocalDeviceName         string
	LocalSaveName           string
	LocalSaveTime           time.Time
	ServerSaveName          string
	ServerSaveTime          time.Time
	LatestSaveDevice        string
	StateBadge              SyncBadge
	StateReason             string
	LocalStateCount         int
	ServerStateCount        int
	LocalLatestStateLabel   string
	LocalLatestStateTime    time.Time
	ServerLatestStateLabel  string
	ServerLatestStateTime   time.Time
	ServerLatestStateDevice string
	LatestStateLabel        string
	LatestStateDevice       string
	LatestStateTime         time.Time
	CheckedOnline           bool
}

// InspectRomStatus checks local saves/states + pending queue + ledger and, when
// online, compares against the RomM server so the UI can clearly show whether
// local saves/states match the server.
func (m *Manager) InspectRomStatus(ctx context.Context, romID int, online bool) RomSyncStatus {
	localDev := FormatDeviceLabel(m.cfg.DeviceName, "", "")
	if localDev == "" {
		localDev = "This Device"
	}
	out := RomSyncStatus{
		SaveBadge:       BadgeNoSave,
		StateBadge:      BadgeNoSave,
		LocalDeviceName: localDev,
	}
	lr, err := m.store.GetLocalRom(romID)
	if err != nil || lr == nil {
		return out
	}
	paths := m.Paths()
	localSaves := ScanLocalSaves(paths.PlatformRomDir(lr.PlatformDir), lr.RomStem)
	localStates := ScanLocalStates(paths.PlatformSaveStatesDir(lr.PlatformDir), lr.RomStem)
	out.LocalStateCount = len(localStates)

	var latestSave *LocalSave
	for i := range localSaves {
		if latestSave == nil || localSaves[i].ModTime.After(latestSave.ModTime) {
			latestSave = &localSaves[i]
		}
	}
	if latestSave != nil {
		out.LocalSaveName = latestSave.FileName
		out.LocalSaveTime = latestSave.ModTime
		out.SaveBadge = BadgeLocalOnly
	}

	var latestState *LocalState
	for i := range localStates {
		if latestState == nil || localStates[i].ModTime.After(latestState.ModTime) {
			latestState = &localStates[i]
		}
	}
	if latestState != nil {
		out.LocalLatestStateLabel = SlotKeyDisplayName(latestState.SlotKey)
		out.LocalLatestStateTime = latestState.ModTime
		out.LatestStateLabel = out.LocalLatestStateLabel
		out.LatestStateTime = latestState.ModTime
		out.StateBadge = BadgeLocalOnly
	}

	// Check pending queue flags
	pendingOps, _ := m.store.ListPendingOps()
	saveQueued, stateQueued := false, false
	saveErr, stateErr := "", ""
	for _, op := range pendingOps {
		if op.RomID != romID {
			continue
		}
		if op.Kind == "save" {
			saveQueued = true
			if op.LastError != "" {
				saveErr = op.LastError
			}
		} else if op.Kind == "state" {
			stateQueued = true
			if op.LastError != "" {
				stateErr = op.LastError
			}
		}
	}
	if saveQueued {
		out.SaveBadge = BadgeQueued
		out.SaveReason = "Saved offline — queued for upload"
		if saveErr != "" {
			out.SaveReason = "Retry failed: " + saveErr
		}
	}
	if stateQueued {
		out.StateBadge = BadgeQueued
		out.StateReason = "Saved offline — queued for upload"
		if stateErr != "" {
			out.StateReason = "Retry failed: " + stateErr
		}
	}

	// Active slot + latest history error fallback
	slot := lr.SaveSlot
	if slot == "" {
		slot = m.cfg.DefaultSaveSlot
	}
	if slot == "" {
		slot = "autosave"
	}
	out.ActiveSaveSlot = slot
	if latestSave != nil && slot != "" {
		out.LocalSaveName = slot
	}
	if out.SaveReason == "" {
		if h, err := m.store.LatestHistoryForRom(romID, "save"); err == nil && h != nil && !h.OK {
			out.SaveReason = "Last error: " + h.Detail
		}
	}
	if out.StateReason == "" {
		if h, err := m.store.LatestHistoryForRom(romID, "state"); err == nil && h != nil && !h.OK {
			out.StateReason = "Last error: " + h.Detail
		}
	}
	for _, c := range m.Conflicts() {
		if c.RomID != romID {
			continue
		}
		if c.Kind == "save" {
			out.SaveBadge = BadgeConflict
			out.SaveReason = "Conflict: both local & server modified"
		} else if c.Kind == "state" {
			out.StateBadge = BadgeConflict
			out.StateReason = "Conflict: both local & server state modified"
		}
	}

	if !online || m.client == nil {
		if latestSave != nil && !saveQueued {
			out.SaveBadge = BadgeOffline
			out.SaveReason = "Offline — cannot check server"
		}
		if latestState != nil && !stateQueued {
			out.StateBadge = BadgeOffline
			out.StateReason = "Offline — cannot check server"
		}
		return out
	}

	out.CheckedOnline = true
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	// Fetch saves and states concurrently.
	var (
		wg          sync.WaitGroup
		srvSaves    []romm.SaveSchema
		srvSavesErr error
		srvStates   []romm.StateSchema
		srvStateErr error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		srvSaves, srvSavesErr = m.client.ListSaves(pctx, romID, m.cfg.DeviceID)
	}()
	go func() {
		defer wg.Done()
		srvStates, srvStateErr = m.client.ListStates(pctx, romID)
	}()
	wg.Wait()

	// Compare Save
	if srvSavesErr == nil {
		var latestSrv *romm.SaveSchema
		var overallNewestSrv *romm.SaveSchema
		for i := range srvSaves {
			if overallNewestSrv == nil || srvSaves[i].UpdatedAt.After(overallNewestSrv.UpdatedAt) {
				overallNewestSrv = &srvSaves[i]
			}
			if srvSaves[i].SlotName() != "" && srvSaves[i].SlotName() != slot {
				continue
			}
			if latestSrv == nil || srvSaves[i].UpdatedAt.After(latestSrv.UpdatedAt) {
				latestSrv = &srvSaves[i]
			}
		}
		metaSrv := latestSrv
		if metaSrv == nil {
			metaSrv = overallNewestSrv
		}
		if metaSrv != nil {
			out.ServerSaveTime = metaSrv.UpdatedAt
			sn := metaSrv.SlotName()
			if sn == "" {
				sn = "Browser"
			}
			out.ServerSaveName = sn
			oid := ""
			if metaSrv.OriginDeviceID != nil {
				oid = *metaSrv.OriginDeviceID
			}
			out.LatestSaveDevice = m.ResolveDeviceLabel(pctx, oid, metaSrv.Labels, metaSrv.SlotName() == "", false)
		} else if latestSave != nil {
			out.LatestSaveDevice = out.LocalDeviceName
		}
		if saveQueued && out.SaveBadge != BadgeConflict {
			out.SaveBadge = BadgeQueued
		} else if latestSave == nil && latestSrv != nil {
			out.SaveBadge = BadgeServerOnly
			out.SaveReason = "On server only — sync to download"
		} else if latestSave != nil && latestSrv == nil {
			out.SaveBadge = BadgeLocalOnly
			if out.SaveReason == "" {
				out.SaveReason = "Only on device — not uploaded yet"
			}
		} else if latestSave != nil && latestSrv != nil {
			ledger, _ := m.store.GetSaveLedger(romID, slot, latestSave.FileName)
			b := classifyPair(latestSave.MD5, latestSrv.ContentHash, ledger != nil,
				func() bool { return latestSave.MD5 != ledger.LastSyncedLocalMD5 },
				func() bool {
					return (latestSrv.ContentHash != "" && latestSrv.ContentHash != ledger.LastSyncedSrvMD5) ||
						latestSrv.ID != ledger.LastSyncedServerID
				},
				latestSave.ModTime, latestSrv.UpdatedAt,
			)
			out.SaveBadge = b
			switch b {
			case BadgeConflict:
				out.SaveReason = "Conflict: both local & server modified"
			case BadgeLocalNewer:
				out.SaveReason = "Local save newer than server"
			case BadgeServerNewer:
				out.SaveReason = "Server save newer than device"
			case BadgeSynced:
				out.SaveReason = ""
			}
		}
	}

	// Compare States
	if srvStateErr == nil {
		activeCore := m.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), lr.CoreOverride)
		latestBySlot := pickLatestRemoteBySlotForCore(srvStates, lr.RomStem, activeCore)
		out.ServerStateCount = len(srvStates)
		localBySlot := map[string]LocalState{}
		for _, ls := range localStates {
			localBySlot[ls.SlotKey] = ls
		}
		for _, rs := range srvStates {
			if rs.UpdatedAt.After(out.ServerLatestStateTime) {
				sk, _ := NormalizeRemoteSlotKey(lr.RomStem, rs.FileName)
				out.ServerLatestStateLabel = SlotKeyDisplayName(sk)
				out.ServerLatestStateTime = rs.UpdatedAt
				out.ServerLatestStateDevice = m.ResolveDeviceLabel(pctx, rs.OriginDevice(), rs.Labels, false, false)
			}
			if rs.UpdatedAt.After(out.LatestStateTime) {
				sk, _ := NormalizeRemoteSlotKey(lr.RomStem, rs.FileName)
				out.LatestStateLabel = SlotKeyDisplayName(sk)
				out.LatestStateTime = rs.UpdatedAt
				out.LatestStateDevice = m.ResolveDeviceLabel(pctx, rs.OriginDevice(), rs.Labels, false, false)
			}
		}

		if stateQueued && out.StateBadge != BadgeConflict {
			out.StateBadge = BadgeQueued
		} else if len(localBySlot) == 0 && len(latestBySlot) == 0 {
			out.StateBadge = BadgeNoSave
		} else if len(localBySlot) == 0 {
			out.StateBadge = BadgeServerOnly
		} else if len(latestBySlot) == 0 {
			out.StateBadge = BadgeLocalOnly
		} else {
			hasConflict, hasLocalNewer, hasServerNewer := false, false, false
			for sk, ls := range localBySlot {
				rs, ok := latestBySlot[sk]
				if !ok {
					hasLocalNewer = true
					continue
				}
				if rs.ContentHash != "" && ls.MD5 == rs.ContentHash {
					continue
				}
				ledger, _ := m.store.GetStateLedger(romID, sk)
				b := classifyPair(ls.MD5, rs.ContentHash, ledger != nil,
					func() bool { return ls.MD5 != ledger.LastSyncedLocalMD5 },
					func() bool {
						return (rs.ContentHash != "" && rs.ContentHash != ledger.LastSyncedSrvMD5) ||
							rs.ID != ledger.LastSyncedServerID
					},
					ls.ModTime, rs.UpdatedAt,
				)
				switch b {
				case BadgeConflict:
					hasConflict = true
				case BadgeLocalNewer:
					hasLocalNewer = true
				case BadgeServerNewer:
					hasServerNewer = true
				}
			}
			for sk := range latestBySlot {
				if _, ok := localBySlot[sk]; !ok {
					hasServerNewer = true
				}
			}
			switch {
			case hasConflict:
				out.StateBadge = BadgeConflict
			case hasLocalNewer && hasServerNewer:
				out.StateBadge = BadgeConflict
			case hasLocalNewer:
				out.StateBadge = BadgeLocalNewer
			case hasServerNewer:
				out.StateBadge = BadgeServerNewer
			default:
				out.StateBadge = BadgeSynced
			}
		}
	}

	return out
}

func classifyPair(localMD5, srvMD5 string, hasLedger bool, localChangedFn, srvChangedFn func() bool, localTime, srvTime time.Time) SyncBadge {
	if srvMD5 != "" && localMD5 == srvMD5 {
		return BadgeSynced
	}
	if hasLedger {
		lc := localChangedFn()
		sc := srvChangedFn()
		switch {
		case lc && sc:
			return BadgeConflict
		case lc:
			return BadgeLocalNewer
		case sc:
			return BadgeServerNewer
		default:
			return BadgeSynced
		}
	}
	if localTime.After(srvTime.Add(2 * time.Second)) {
		return BadgeLocalNewer
	}
	if srvTime.After(localTime.Add(2 * time.Second)) {
		return BadgeServerNewer
	}
	return BadgeConflict
}
