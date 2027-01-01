package syncer

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"romm-sync/internal/config"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

// HostRuntime allows non-ROCKNIX hosts (e.g. Android) to customize platform-specific hooks
// without changing default ROCKNIX behavior.
type HostRuntime struct {
	Platform             string
	SkipGamelist         bool
	InstalledCoresFunc   func() map[string]bool
	RetroArchVersionFunc func() string
}

type Manager struct {
	cfg    *config.Config
	client *romm.Client
	store  *store.Store

	esSystems map[string]rocknix.SystemCoreInfo
	sysCfg    map[string]string
	installed map[string]bool

	mu             sync.Mutex
	host           HostRuntime
	androidRAOpts  AndroidRetroArchOptions
	online         bool
	hasProbedOnce  bool
	lastOnlineAt   time.Time
	serverVer      string
	conflicts      []SyncConflict
	dismissed      map[string]string
	deviceLabels   map[string]string
	deviceLabelsAt time.Time
	activeSessions map[string]*externalSession
}

func NewManager(cfg *config.Config, client *romm.Client, st *store.Store) *Manager {
	if cfg != nil {
		rocknix.SetCoreBackupRoot(filepath.Join(cfg.AppDir(), "core_backups"))
	}
	return &Manager{
		cfg:            cfg,
		client:         client,
		store:          st,
		esSystems:      rocknix.LoadESSystems(),
		sysCfg:         rocknix.ParseSystemCfg(rocknix.SystemCfgPath),
		installed:      rocknix.ScanInstalledCores(""),
		dismissed:      map[string]string{},
		activeSessions: map[string]*externalSession{},
	}
}

func (m *Manager) SetHostRuntime(rt HostRuntime) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.host = rt
}

func (m *Manager) SetAndroidRetroArchOptions(opts AndroidRetroArchOptions) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.androidRAOpts = opts
}

func (m *Manager) getAndroidRetroArchOptions() AndroidRetroArchOptions {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.androidRAOpts
}

func (m *Manager) HostPlatform() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.host.Platform != "" {
		return m.host.Platform
	}
	return "rocknix"
}

func (m *Manager) RetroArchVersion() string {
	m.mu.Lock()
	fn := m.host.RetroArchVersionFunc
	m.mu.Unlock()
	if fn != nil {
		return fn()
	}
	return rocknix.DetectRetroArchVersion()
}

func (m *Manager) Paths() rocknix.Paths {
	return rocknix.Paths{
		RomsDir:       m.cfg.RomsDir,
		SaveStatesDir: m.cfg.SaveStatesDir,
		BIOSDir:       m.cfg.BIOSDir,
		RunEmuPath:    m.cfg.RunEmuPath,
	}
}

func (m *Manager) installedSnapshot() map[string]bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]bool, len(m.installed))
	for k, v := range m.installed {
		out[k] = v
	}
	return out
}

func (m *Manager) InstalledCores() map[string]bool {
	m.mu.Lock()
	fn := m.host.InstalledCoresFunc
	if fn != nil {
		m.mu.Unlock()
		return fn()
	}
	out := make(map[string]bool, len(m.installed))
	for k, v := range m.installed {
		out[k] = v
	}
	m.mu.Unlock()
	return out
}

func (m *Manager) ActiveCoreFor(platformDir, romFileName, localOverride string) string {
	return rocknix.ResolveCore(platformDir, romFileName, localOverride, m.cfg.CoreOverrides, m.esSystems, m.sysCfg)
}

func (m *Manager) AvailableCores(platformDir string) []string {
	return rocknix.AvailableCoresForPlatform(platformDir, m.esSystems, m.installedSnapshot())
}

func (m *Manager) IsOnline() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.online
}

func (m *Manager) ServerVersion() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.serverVer
}

func (m *Manager) Conflicts() []SyncConflict {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]SyncConflict, len(m.conflicts))
	copy(out, m.conflicts)
	return out
}

func (m *Manager) SetConflicts(list []SyncConflict) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.conflicts = list
}

func snapshotSaveBytes(snaps map[string]rocknix.FileSnapshot, maxBytes int64) map[string][]byte {
	out := make(map[string][]byte, len(snaps))
	for _, s := range snaps {
		if s.Size < 0 || s.Size > maxBytes {
			continue
		}
		if data, err := os.ReadFile(s.Path); err == nil {
			out[s.Path] = data
		}
	}
	return out
}

func restoreSavesAfterStateError(before, after map[string]rocknix.FileSnapshot, backupBytes map[string][]byte) {
	for path, data := range backupBytes {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			log.Printf("restore save failed %s: %v", path, err)
		}
	}
	for name, snap := range after {
		if _, existed := before[name]; !existed {
			_ = os.Remove(snap.Path)
		}
	}
}

func conflictKey(kind string, romID int, slotKey string) string {
	return fmt.Sprintf("%s:%d:%s", kind, romID, slotKey)
}

func conflictFingerprint(c SyncConflict) string {
	return fmt.Sprintf("%s|%s|%d", c.LocalMD5, c.ServerMD5, c.ServerID)
}

func (m *Manager) mergeConflicts(newOnes []SyncConflict) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dismissed == nil {
		m.dismissed = map[string]string{}
	}
	for _, nc := range newOnes {
		key := conflictKey(nc.Kind, nc.RomID, nc.SlotKey)
		if fp, ok := m.dismissed[key]; ok && fp == conflictFingerprint(nc) {
			continue
		}
		replaced := false
		for i, ex := range m.conflicts {
			if ex.Kind == nc.Kind && ex.RomID == nc.RomID && ex.SlotKey == nc.SlotKey {
				m.conflicts[i] = nc
				replaced = true
				break
			}
		}
		if !replaced {
			m.conflicts = append(m.conflicts, nc)
		}
	}
}

func (m *Manager) isConflictDismissed(c SyncConflict) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dismissed == nil {
		return false
	}
	fp, ok := m.dismissed[conflictKey(c.Kind, c.RomID, c.SlotKey)]
	return ok && fp == conflictFingerprint(c)
}

func (m *Manager) removeConflict(target SyncConflict) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var kept []SyncConflict
	for _, ex := range m.conflicts {
		if ex.Kind == target.Kind && ex.RomID == target.RomID && ex.SlotKey == target.SlotKey {
			continue
		}
		kept = append(kept, ex)
	}
	m.conflicts = kept
}

func (m *Manager) RemoveConflictByKey(kind string, romID int, slotKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var kept []SyncConflict
	for _, ex := range m.conflicts {
		if ex.Kind == kind && ex.RomID == romID && ex.SlotKey == slotKey {
			continue
		}
		kept = append(kept, ex)
	}
	m.conflicts = kept
	delete(m.dismissed, conflictKey(kind, romID, slotKey))
}

func (m *Manager) RemoveAllConflictsForRom(romID int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var kept []SyncConflict
	for _, ex := range m.conflicts {
		if ex.RomID == romID {
			continue
		}
		kept = append(kept, ex)
	}
	m.conflicts = kept
}

// MarkOnline records that a real API call just succeeded so back-to-back probes don't flip offline.
func (m *Manager) MarkOnline() {
	m.mu.Lock()
	m.online = true
	m.lastOnlineAt = time.Now()
	m.mu.Unlock()
}

// CheckOnline probes GET /api/heartbeat (8s timeout, 1 retry on stale socket) and returns (isOnline, transitionedOnline).
func (m *Manager) CheckOnline(ctx context.Context) (bool, bool) {
	if !m.cfg.IsConfigured() {
		m.mu.Lock()
		m.online = false
		m.mu.Unlock()
		return false, false
	}
	m.mu.Lock()
	if m.online && !m.lastOnlineAt.IsZero() && time.Since(m.lastOnlineAt) < 3*time.Second {
		m.mu.Unlock()
		return true, false
	}
	m.mu.Unlock()

	ver, err := m.client.Heartbeat(ctx)
	nowOnline := err == nil

	m.mu.Lock()
	wasOnline := m.online
	probedBefore := m.hasProbedOnce
	m.hasProbedOnce = true
	m.online = nowOnline
	if nowOnline {
		m.lastOnlineAt = time.Now()
		if ver != "" {
			m.serverVer = ver
		}
	}
	m.mu.Unlock()

	if wasOnline && !nowOnline {
		log.Printf("CheckOnline: transitioned offline: %v", err)
	}
	return nowOnline, probedBefore && !wasOnline && nowOnline
}

func (m *Manager) RefreshCatalog(ctx context.Context, onProgress func(msg string)) error {
	return m.RefreshCatalogWithOpts(ctx, m.cfg.SyncMode == "full", onProgress)
}

func (m *Manager) RefreshCatalogWithOpts(ctx context.Context, forceFull bool, onProgress func(msg string)) error {
	if onProgress != nil {
		onProgress("Fetching platforms...")
	}
	plats, err := m.client.GetPlatforms(ctx)
	if err != nil {
		return err
	}
	m.MarkOnline()
	var storePlats []store.Platform
	for _, p := range plats {
		dir := rocknix.ResolvePlatformDir(p.Slug, p.FSSlug, m.cfg.PlatformOverrides)
		storePlats = append(storePlats, store.Platform{
			ID:         p.ID,
			Slug:       p.Slug,
			FSSlug:     p.FSSlug,
			Name:       p.EffectiveName(),
			RocknixDir: dir,
			RomCount:   p.RomCount,
		})
	}
	if err := m.store.UpsertPlatforms(storePlats); err != nil {
		return err
	}
	activeIDs := make([]int, 0, len(storePlats))
	for _, p := range storePlats {
		activeIDs = append(activeIDs, p.ID)
	}

	var changedIdx []int
	newTokens := make([]string, len(plats))
	skippedPlats := 0
	if forceFull {
		for i := range plats {
			changedIdx = append(changedIdx, i)
		}
	} else {
		romCounts, _ := m.store.CountRomsByPlatform()
		type probeRes struct {
			skip  bool
			token string
		}
		probeOut := make([]probeRes, len(plats))
		workers := 4
		if len(plats) < workers {
			workers = len(plats)
		}
		if workers > 0 {
			jobs := make(chan int, len(plats))
			for i := range plats {
				jobs <- i
			}
			close(jobs)
			var wg sync.WaitGroup
			for w := 0; w < workers; w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for idx := range jobs {
						p := plats[idx]
						cachedCnt := romCounts[p.ID]
						metaKey := fmt.Sprintf("catalog_plat:%d", p.ID)
						prevMeta, _ := m.store.GetSyncMeta(metaKey)
						stamp := ""
						switch {
						case p.UpdatedAt != "":
							stamp = "pu:" + p.UpdatedAt
						case p.RomCount == 0:
							stamp = "empty"
						case cachedCnt == p.RomCount:
							if total, latest, pErr := m.client.GetPlatformLatestRomProbe(ctx, p.ID); pErr == nil && total == p.RomCount {
								stamp = fmt.Sprintf("ru:%d|%s", total, latest)
							}
						}
						if stamp != "" {
							tok := fmt.Sprintf("%d|%s", p.RomCount, stamp)
							probeOut[idx].token = tok
							if cachedCnt == p.RomCount && (prevMeta == tok || (p.RomCount == 0 && prevMeta == "")) {
								probeOut[idx].skip = true
								if prevMeta == "" && p.RomCount == 0 {
									_ = m.store.SetSyncMeta(metaKey, tok)
								}
							}
						}
					}
				}()
			}
			wg.Wait()
		}
		for i := range plats {
			if probeOut[i].skip {
				skippedPlats++
				continue
			}
			changedIdx = append(changedIdx, i)
			newTokens[i] = probeOut[i].token
		}
	}

	type platFetchResult struct {
		idx  int
		plat romm.Platform
		roms []romm.Rom
		err  error
	}
	results := make([]platFetchResult, len(changedIdx))
	workers := 4
	if len(changedIdx) < workers {
		workers = len(changedIdx)
	}
	if workers > 0 {
		jobs := make(chan int, len(changedIdx))
		for pos := range changedIdx {
			jobs <- pos
		}
		close(jobs)
		var wg sync.WaitGroup
		var progMu sync.Mutex
		doneCnt := 0
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for pos := range jobs {
					idx := changedIdx[pos]
					p := plats[idx]
					roms, rErr := m.client.GetAllPlatformRoms(ctx, p.ID)
					results[pos] = platFetchResult{idx: idx, plat: p, roms: roms, err: rErr}
					if onProgress != nil {
						progMu.Lock()
						doneCnt++
						onProgress(fmt.Sprintf("Syncing catalog: %s (%d/%d)", p.EffectiveName(), doneCnt, len(changedIdx)))
						progMu.Unlock()
					}
				}
			}()
		}
		wg.Wait()
	}
	for _, fr := range results {
		p := fr.plat
		if fr.err != nil {
			return fmt.Errorf("fetch roms for %s: %w", p.EffectiveName(), fr.err)
		}
		roms := fr.roms
		var sroms []store.Rom
		maxUpdated := ""
		maxID := 0
		for _, r := range roms {
			if r.UpdatedAt > maxUpdated {
				maxUpdated = r.UpdatedAt
			}
			if r.ID > maxID {
				maxID = r.ID
			}
			var files []store.RomFileInfo
			for _, f := range r.Files {
				files = append(files, store.RomFileInfo{
					ID:            f.ID,
					FileName:      f.FileName,
					FilePath:      f.FilePath,
					FileSizeBytes: f.FileSizeBytes,
				})
			}
			sroms = append(sroms, store.Rom{
				ID:           r.ID,
				PlatformID:   r.PlatformID,
				PlatformSlug: r.PlatformSlug,
				Name:         r.EffectiveName(),
				FSName:       r.FSName,
				FSNameNoExt:  r.FSNameNoExt,
				FSSizeBytes:  r.FSSizeBytes,
				CoverURL:     r.BestCover(),
				MultiFile:    r.HasMultipleFiles,
				Files:        files,
				Summary:      r.Summary,
				UpdatedAt:    r.UpdatedAt,
			})
		}
		if err := m.store.UpsertRoms(sroms); err != nil {
			return err
		}
		keepIDs := make([]int, 0, len(sroms))
		for _, sr := range sroms {
			keepIDs = append(keepIDs, sr.ID)
		}
		if err := m.store.PruneRemovedRomsForPlatform(p.ID, keepIDs); err != nil {
			log.Printf("RefreshCatalog: prune removed roms for %s failed: %v", p.EffectiveName(), err)
		}
		tok := newTokens[fr.idx]
		if tok == "" {
			switch {
			case p.UpdatedAt != "":
				tok = fmt.Sprintf("%d|pu:%s", p.RomCount, p.UpdatedAt)
			case len(roms) == 0:
				tok = "0|empty"
			case maxUpdated != "":
				tok = fmt.Sprintf("%d|ru:%d|%s", len(roms), len(roms), maxUpdated)
			default:
				tok = fmt.Sprintf("%d|ru:%d|id:%d", len(roms), len(roms), maxID)
			}
		}
		_ = m.store.SetSyncMeta(fmt.Sprintf("catalog_plat:%d", p.ID), tok)
	}
	if len(activeIDs) > 0 {
		if err := m.store.PruneRemovedPlatforms(activeIDs); err != nil {
			log.Printf("RefreshCatalog: prune removed platforms failed: %v", err)
		}
	}
	mode := "diff"
	if forceFull {
		mode = "full"
	}
	log.Printf("RefreshCatalog mode=%s platforms=%d changed=%d skipped=%d", mode, len(plats), len(changedIdx), skippedPlats)
	return nil
}

func (m *Manager) SyncRom(ctx context.Context, romID int) SyncResult {
	return m.syncRomSelective(ctx, romID, true, m.cfg.SyncStates, false, nil)
}

func (m *Manager) syncRomSelective(ctx context.Context, romID int, doSaves, doStates, hasPrefetchedStates bool, prefetchedStates []romm.StateSchema) SyncResult {
	var total SyncResult
	rom, err := m.store.GetRom(romID)
	if err != nil || rom == nil {
		total.Errors = append(total.Errors, fmt.Sprintf("rom %d not found in local DB", romID))
		return total
	}
	lr, err := m.store.GetLocalRom(romID)
	if err != nil || lr == nil {
		total.Errors = append(total.Errors, fmt.Sprintf("rom %s is not downloaded locally", rom.Name))
		return total
	}
	core := m.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), lr.CoreOverride)

	forceNoBIOS := m.cfg.BIOSCompatMode == "hle" && rocknix.CoreSupportsHLE(core)
	activeSlot := effectiveActiveSlot(*lr, m.cfg.DefaultSaveSlot)
	if doSaves {
		saveRes := SyncSavesForRom(ctx, m.client, m.store, *rom, *lr, core, SaveSyncConfig{
			DeviceID:        m.cfg.DeviceID,
			DeviceName:      m.cfg.DeviceName,
			DefaultSlot:     m.cfg.DefaultSaveSlot,
			BackupKeepCount: m.cfg.BackupKeepCount,
			ForceNoBIOS:     forceNoBIOS,
			SyncPolicy:      m.cfg.SyncPolicy,
			Paths:           m.Paths(),
		})
		total.Merge(saveRes)

		if len(saveRes.Errors) == 0 && len(saveRes.Conflicts) == 0 {
			if ops, pErr := m.store.ListPendingOps(); pErr == nil {
				for _, op := range ops {
					if op.RomID != romID || op.Kind != "save" {
						continue
					}
					_, statErr := os.Stat(op.LocalPath)
					if op.SlotKey == activeSlot || os.IsNotExist(statErr) {
						_ = m.store.DeletePendingOp(op.ID)
					}
				}
			}
		}
	}

	// Flush any pending custom:srv-<id> state ops recorded offline.
	if doStates {
		if ops, pErr := m.store.ListPendingOps(); pErr == nil {
			for _, op := range ops {
				if op.RomID != romID || op.Kind != "state" || !strings.HasPrefix(op.SlotKey, "custom:srv-") {
					continue
				}
				if _, statErr := os.Stat(op.LocalPath); os.IsNotExist(statErr) {
					_ = m.store.DeletePendingOp(op.ID)
					continue
				}
				srvID, _ := strconv.Atoi(strings.TrimPrefix(op.SlotKey, "custom:srv-"))
				thumb := ""
				if fi, err := os.Stat(op.LocalPath + ".png"); err == nil && fi.Size() > 0 {
					thumb = op.LocalPath + ".png"
				}
				opCore := firstNonEmpty(op.Core, core)
				var uploaded *romm.StateSchema
				var upErr error
				if srvID > 0 {
					uploaded, upErr = m.client.UpdateState(ctx, srvID, m.cfg.DeviceID, op.LocalPath, thumb)
				}
				if srvID <= 0 || romm.IsConflict(upErr) || romm.IsNotFound(upErr) {
					uploaded, upErr = m.client.UploadState(ctx, romm.UploadStateParams{
						RomID: rom.ID, StatePath: op.LocalPath,
						StateFileName: fmt.Sprintf("%s.state", lr.RomStem), ScreenshotPath: thumb,
						Emulator: "retroarch", Core: opCore,
						CoreVersion: rocknix.ReadCoreVersion("", opCore),
						DeviceID:    m.cfg.DeviceID,
					})
				}
				if upErr != nil {
					log.Printf("flush custom pending state failed rom=%d slot=%s: %v", rom.ID, op.SlotKey, upErr)
					total.Errors = append(total.Errors, fmt.Sprintf("upload pending state %s: %v", op.SlotKey, upErr))
					_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "upload", RomID: rom.ID, RomName: rom.Name, Detail: upErr.Error(), OK: false})
				} else {
					if uploaded != nil && uploaded.ID > 0 {
						m.tagStateLabelsBestEffort(ctx, uploaded.ID, opCore, forceNoBIOS)
					}
					total.Uploaded++
					_ = m.store.DeletePendingOp(op.ID)
					detail := op.SlotKey
					if uploaded != nil && uploaded.ID > 0 {
						detail = fmt.Sprintf("server#%d", uploaded.ID)
					}
					_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "upload", RomID: rom.ID, RomName: rom.Name, Detail: detail, OK: true})
				}
			}
		}

		stateCfg := StateSyncConfig{
			DeviceID:        m.cfg.DeviceID,
			DeviceName:      m.cfg.DeviceName,
			CoreVersion:     rocknix.ReadCoreVersion("", core),
			BackupKeepCount: m.cfg.BackupKeepCount,
			ForceNoBIOS:     forceNoBIOS,
			SyncPolicy:      m.cfg.SyncPolicy,
			Paths:           m.Paths(),
		}
		var stateRes SyncResult
		if hasPrefetchedStates {
			stateRes = SyncStatesForRomWithRemote(ctx, m.client, m.store, *rom, *lr, core, stateCfg, prefetchedStates)
		} else {
			stateRes = SyncStatesForRom(ctx, m.client, m.store, *rom, *lr, core, stateCfg)
		}
		total.Merge(stateRes)
		if len(stateRes.Errors) == 0 && len(stateRes.Conflicts) == 0 {
			if ops, pErr := m.store.ListPendingOps(); pErr == nil {
				for _, op := range ops {
					if op.RomID != romID || op.Kind != "state" {
						continue
					}
					if _, statErr := os.Stat(op.LocalPath); os.IsNotExist(statErr) {
						_ = m.store.DeletePendingOp(op.ID)
					}
				}
			}
		}
	}

	m.mergeConflicts(total.Conflicts)
	var active []SyncConflict
	for _, c := range total.Conflicts {
		if !m.isConflictDismissed(c) {
			active = append(active, c)
		}
	}
	total.Conflicts = active
	return total
}

func (m *Manager) romHasSaveDiff(lr store.LocalRom, activeSlot string, srvSaves []romm.SaveSchema) bool {
	platDir := m.Paths().PlatformRomDir(lr.PlatformDir)
	localSaves := ScanLocalSaves(platDir, lr.RomStem)
	var latestSrv *romm.SaveSchema
	for i := range srvSaves {
		s := &srvSaves[i]
		sn := s.SlotName()
		if sn != activeSlot && !(activeSlot == "autosave" && sn == "") {
			continue
		}
		if latestSrv == nil || s.UpdatedAt.After(latestSrv.UpdatedAt) || (s.UpdatedAt.Equal(latestSrv.UpdatedAt) && s.ID > latestSrv.ID) {
			latestSrv = s
		}
	}
	if len(localSaves) == 0 && latestSrv == nil {
		return false
	}
	if len(localSaves) == 0 && latestSrv != nil {
		return true
	}
	if len(localSaves) > 0 && latestSrv == nil {
		for _, ls := range localSaves {
			if !IsEmptySaveFile(ls.Path) {
				return true
			}
		}
		return false
	}
	ledgers, _ := m.store.ListSaveLedgerForRom(lr.RomID)
	ledByKey := make(map[string]store.SaveLedgerEntry, len(ledgers))
	for _, le := range ledgers {
		ledByKey[le.Slot+"|"+le.FileName] = le
	}
	for _, ls := range localSaves {
		if latestSrv.ContentHash != "" && strings.EqualFold(latestSrv.ContentHash, ls.MD5) {
			continue
		}
		led, ok := ledByKey[activeSlot+"|"+ls.FileName]
		if ok &&
			strings.EqualFold(ls.MD5, led.LastSyncedLocalMD5) &&
			latestSrv.ID == led.LastSyncedServerID &&
			(latestSrv.ContentHash == "" || led.LastSyncedSrvMD5 == "" || strings.EqualFold(latestSrv.ContentHash, led.LastSyncedSrvMD5)) {
			continue
		}
		return true
	}
	return false
}

func (m *Manager) romHasStateDiff(lr store.LocalRom, core string, remoteStates []romm.StateSchema) bool {
	stateDir := m.Paths().PlatformSaveStatesDir(lr.PlatformDir)
	locals := ScanLocalStates(stateDir, lr.RomStem)
	localBySlot := map[string]LocalState{}
	for _, ls := range locals {
		if IsCanonicalSlotKey(ls.SlotKey) {
			localBySlot[ls.SlotKey] = ls
		}
	}
	latestRemote := pickLatestRemoteBySlotForCore(remoteStates, lr.RomStem, core)
	slots := map[string]bool{}
	for sk := range localBySlot {
		slots[sk] = true
	}
	for sk := range latestRemote {
		slots[sk] = true
	}
	if len(slots) == 0 {
		return false
	}
	ledgers, _ := m.store.ListStateLedgerForRom(lr.RomID)
	ledBySlot := make(map[string]store.StateLedgerEntry, len(ledgers))
	for _, le := range ledgers {
		ledBySlot[le.SlotKey] = le
	}
	for sk := range slots {
		ls, hasLocal := localBySlot[sk]
		rs, hasRemote := latestRemote[sk]
		if hasLocal != hasRemote {
			return true
		}
		if rs.ContentHash != "" && strings.EqualFold(rs.ContentHash, ls.MD5) {
			continue
		}
		led, ok := ledBySlot[sk]
		if ok &&
			strings.EqualFold(ls.MD5, led.LastSyncedLocalMD5) &&
			rs.ID == led.LastSyncedServerID &&
			(rs.ContentHash == "" || led.LastSyncedSrvMD5 == "" || strings.EqualFold(rs.ContentHash, led.LastSyncedSrvMD5)) &&
			(led.ServerUpdatedAt == "" || rs.UpdatedAt.UTC().Format(time.RFC3339) == led.ServerUpdatedAt) {
			continue
		}
		return true
	}
	return false
}

// SyncAll syncs pending offline ops first, then syncs locally downloaded games
// according to cfg.SyncMode ("diff" fast default or "full").
// Conflicts are never silently overwritten.
func (m *Manager) SyncAll(ctx context.Context, onProgress func(msg string)) SyncResult {
	return m.SyncAllWithOpts(ctx, m.cfg.SyncMode == "full", onProgress)
}

func (m *Manager) SyncAllWithOpts(ctx context.Context, forceFull bool, onProgress func(msg string)) SyncResult {
	var total SyncResult
	m.FlushPendingPlaySessions(ctx)

	locals, err := m.store.ListLocalRoms()
	if err != nil {
		total.Errors = append(total.Errors, err.Error())
		return total
	}

	// Track which ROMs have pending ops so they are synced first.
	pendingOps, _ := m.store.ListPendingOps()
	pendingRomSet := map[int]bool{}
	for _, op := range pendingOps {
		pendingRomSet[op.RomID] = true
	}

	synced := map[int]bool{}
	for _, op := range pendingOps {
		if synced[op.RomID] {
			continue
		}
		synced[op.RomID] = true
		if onProgress != nil {
			onProgress(fmt.Sprintf("Flushing pending sync (ROM #%d)...", op.RomID))
		}
		res := m.SyncRom(ctx, op.RomID)
		total.Merge(res)
	}

	if forceFull {
		for i, lr := range locals {
			if synced[lr.RomID] {
				continue
			}
			if onProgress != nil {
				onProgress(fmt.Sprintf("Syncing game %d/%d...", i+1, len(locals)))
			}
			res := m.SyncRom(ctx, lr.RomID)
			total.Merge(res)
		}
		log.Printf("SyncAll mode=full total=%d up=%d dl=%d conflicts=%d errs=%d", len(locals), total.Uploaded, total.Downloaded, len(total.Conflicts), len(total.Errors))
	} else {
		if onProgress != nil {
			onProgress(fmt.Sprintf("Checking diffs (%d games)...", len(locals)))
		}
		var savesByRom map[int][]romm.SaveSchema
		var statesByRom map[int][]romm.StateSchema
		bulkSavesOK := false
		bulkStatesOK := false
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			if allSaves, sErr := m.client.ListSaves(ctx, 0, ""); sErr == nil {
				m := make(map[int][]romm.SaveSchema, len(allSaves))
				for _, s := range allSaves {
					m[s.RomID] = append(m[s.RomID], s)
				}
				savesByRom = m
				bulkSavesOK = true
			}
		}()
		if m.cfg.SyncStates {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if allStates, stErr := m.client.ListStates(ctx, 0); stErr == nil {
					m := make(map[int][]romm.StateSchema, len(allStates))
					for _, st := range allStates {
						m[st.RomID] = append(m[st.RomID], st)
					}
					statesByRom = m
					bulkStatesOK = true
				}
			}()
		}
		wg.Wait()

		type diffItem struct {
			lr        store.LocalRom
			needSave  bool
			needState bool
		}
		var changed []diffItem
		skipped := 0
		for _, lr := range locals {
			if synced[lr.RomID] {
				continue
			}
			activeSlot := effectiveActiveSlot(lr, m.cfg.DefaultSaveSlot)
			core := m.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), lr.CoreOverride)
			needSave := !bulkSavesOK || m.romHasSaveDiff(lr, activeSlot, savesByRom[lr.RomID])
			needState := m.cfg.SyncStates && (!bulkStatesOK || m.romHasStateDiff(lr, core, statesByRom[lr.RomID]))
			if !needSave && !needState {
				skipped++
				continue
			}
			changed = append(changed, diffItem{lr: lr, needSave: needSave, needState: needState})
		}
		for i, item := range changed {
			if onProgress != nil {
				onProgress(fmt.Sprintf("Syncing %d/%d changed game(s)...", i+1, len(changed)))
			}
			res := m.syncRomSelective(ctx, item.lr.RomID, item.needSave, item.needState, bulkStatesOK, statesByRom[item.lr.RomID])
			total.Merge(res)
		}
		if len(changed) == 0 && onProgress != nil {
			onProgress(fmt.Sprintf("All %d games up to date", skipped))
		}
		log.Printf("SyncAll mode=diff total=%d changed=%d skipped=%d bulkSaves=%v bulkStates=%v up=%d dl=%d conflicts=%d errs=%d",
			len(locals), len(changed), skipped, bulkSavesOK, bulkStatesOK, total.Uploaded, total.Downloaded, len(total.Conflicts), len(total.Errors))
	}

	// If a pending op references a file whose ROM was deleted locally, clear or record error.
	rem, _ := m.store.ListPendingOps()
	for _, op := range rem {
		if !pendingRomSet[op.RomID] {
			continue
		}
		if _, err := os.Stat(op.LocalPath); os.IsNotExist(err) {
			_ = m.store.DeletePendingOp(op.ID)
		}
	}

	return total
}

func (m *Manager) ResolveConflict(ctx context.Context, c SyncConflict, choice ConflictChoice) error {
	return m.ResolveConflictWithOpts(ctx, c, choice, ConflictResolveOptions{})
}

func (m *Manager) ResolveConflictWithOpts(ctx context.Context, c SyncConflict, choice ConflictChoice, opts ConflictResolveOptions) error {
	var err error
	if c.Kind == "save" {
		err = ResolveSaveConflictWithOpts(ctx, m.client, m.store, c, choice, SaveSyncConfig{
			DeviceID:        m.cfg.DeviceID,
			DefaultSlot:     m.cfg.DefaultSaveSlot,
			BackupKeepCount: m.cfg.BackupKeepCount,
			Paths:           m.Paths(),
		}, opts)
	} else {
		err = ResolveStateConflictWithOpts(ctx, m.client, m.store, c, choice, StateSyncConfig{
			DeviceID:        m.cfg.DeviceID,
			BackupKeepCount: m.cfg.BackupKeepCount,
			Paths:           m.Paths(),
		}, opts)
	}
	if err == nil {
		if choice == ChoiceRemove {
			m.mu.Lock()
			if m.dismissed == nil {
				m.dismissed = map[string]string{}
			}
			m.dismissed[conflictKey(c.Kind, c.RomID, c.SlotKey)] = conflictFingerprint(c)
			m.mu.Unlock()
		}
		m.removeConflict(c)
	}
	return err
}

// LaunchWithSync executes the complete synchronous play lifecycle:
// 1. If online & AutoSyncOnPlay: pull latest save (and state if requested).
// 2. Snapshot local saves & states.
// 3. Call beforeLaunch (GUI tears down SDL2 cleanly!).
// 4. Invoke ROCKNIX /usr/bin/runemu.sh synchronously.
// 5. Call afterLaunch (GUI re-initializes SDL2).
// 6. Diff snapshots: if online, push changes; if offline (or network error), enqueue to pending_ops!
// AutoSwitchCoreForName resolves rawCore against installed libretro cores and, if it
// differs from the ROM's current active core, persists it as core_override so RetroArch
// launches with the matching core automatically.
func (m *Manager) AutoSwitchCoreForName(romID int, rawCore string) (oldCore, newCore string, switched bool) {
	lr, err := m.store.GetLocalRom(romID)
	if err != nil || lr == nil {
		return "", "", false
	}
	cur := m.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), lr.CoreOverride)
	resolved := rocknix.ResolveInstalledCore(rawCore, m.installedSnapshot())
	if resolved == "" || strings.EqualFold(resolved, cur) {
		return cur, cur, false
	}
	if err := m.store.SetRomCoreOverride(romID, resolved); err != nil {
		log.Printf("auto-switch core failed rom=%d %s -> %s: %v", romID, cur, resolved, err)
		return cur, cur, false
	}
	log.Printf("auto-switch core rom=%d: %s -> %s (from=%q)", romID, cur, resolved, rawCore)
	return cur, resolved, true
}

type LaunchRequest struct {
	RomID                int
	CoreOverride         string
	LoadState            *StateEntry // nil = normal Play; non-nil = Load State
	DisableBIOS          bool
	BIOSModeOverride      string // "" | "hle" | "official"
	SkipCompatCheck       bool
	SkipPreLaunchSaveSync bool
	BeforeLaunch         func()
	AfterLaunch          func()
	ControllerNames      []string
	Player1Index         int
	Player1Name          string
	Player1SDLMapping    string
	Player1SwapAB        bool
	OnInGameMenu         rocknix.InGameMenuFunc
	OnInGameMenuWithCore func(effectiveCore string, session rocknix.SessionStateContext) rocknix.InGameChoice
}

type LaunchOutcome struct {
	Result           rocknix.LaunchResult
	SyncResult       SyncResult
	Queued           int
	Offline          bool
	EffectiveCore    string
	SwitchedCoreFrom string
	SwitchedCoreTo   string
	StateLoadError   string
	UsedHLE          bool
	SessionDiag      *RetroArchSessionDiag
}

// MissingServerStateError indicates a selected server save state returned HTTP 404
// (missing on RomM disk) so the UI can offer to delete the broken entry.
type MissingServerStateError struct {
	RomID   int
	StateID int
	Label   string
	Err     error
}

func (e *MissingServerStateError) Error() string {
	return fmt.Sprintf("server state #%d missing on RomM disk: %v", e.StateID, e.Err)
}

func (e *MissingServerStateError) Unwrap() error { return e.Err }

func resolveInitialBIOSMode(core string, loadState *StateEntry, biosDir, cfgMode string) string {
	if !rocknix.CoreSupportsHLE(core) {
		return ""
	}
	mode := strings.ToLower(strings.TrimSpace(cfgMode))
	switch mode {
	case "official":
		// Explicit Force Official: do not override silently with state labels.
		return "official"
	case "hle":
		// Explicit Force HLE: do not override silently with local BIOS or state labels.
		return "hle"
	default:
		// "auto" (prefer official BIOS whenever found locally).
		if loadState != nil && loadState.ServerRaw != nil {
			meta := ParseCompatLabels(loadState.ServerRaw.Labels)
			if meta.NoBIOS {
				return "hle"
			}
			if len(meta.BIOSCRCs) > 0 && biosDir != "" {
				allPresent := true
				for fname := range meta.BIOSCRCs {
					if _, err := os.Stat(filepath.Join(biosDir, fname)); err != nil {
						allPresent = false
						break
					}
				}
				if allPresent {
					return "official"
				}
			}
		}
		if _, ok := FindLocalBIOSForCore(biosDir, core); ok {
			return "official"
		}
		return "hle"
	}
}

// ResolveDeviceLabel turns a RomM device ID / labels / browser flag into a short human-readable label.
func (m *Manager) ResolveDeviceLabel(ctx context.Context, originDeviceID string, labels []string, isBrowserSlot bool, hasLocalOnly bool) string {
	if len(labels) > 0 {
		if meta := ParseCompatLabels(labels); meta.DeviceName != "" {
			return meta.DeviceName
		}
	}
	oid := strings.TrimSpace(originDeviceID)
	if oid != "" && m.client != nil && m.IsOnline() {
		m.mu.Lock()
		stale := len(m.deviceLabels) == 0 || time.Since(m.deviceLabelsAt) > 2*time.Minute
		m.mu.Unlock()
		if stale {
			pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			devs, err := m.client.ListDevices(pctx)
			cancel()
			if err == nil {
				cache := make(map[string]string, len(devs))
				for _, d := range devs {
					id := d.EffectiveID()
					if id == "" {
						continue
					}
					cache[id] = FormatDeviceLabel(d.Name, d.Platform, d.Client)
				}
				m.mu.Lock()
				m.deviceLabels = cache
				m.deviceLabelsAt = time.Now()
				m.mu.Unlock()
			}
		}
	}
	if oid != "" {
		m.mu.Lock()
		lbl := m.deviceLabels[oid]
		m.mu.Unlock()
		if lbl != "" {
			return lbl
		}
		if oid == m.cfg.DeviceID {
			return FormatDeviceLabel(m.cfg.DeviceName, "", "")
		}
	}
	if isBrowserSlot {
		return "Web"
	}
	if hasLocalOnly {
		if d := FormatDeviceLabel(m.cfg.DeviceName, "", ""); d != "" {
			return d
		}
		return "This Device"
	}
	if len(oid) > 8 {
		return oid[:8]
	}
	return oid
}

// ResolveLatestStateForPlay picks the newest state (local-only or across local+server) for Play Button Action.
func (m *Manager) ResolveLatestStateForPlay(ctx context.Context, romID int, localOnly bool) (*StateEntry, error) {
	online := !localOnly && m.IsOnline()
	entries, err := m.BuildStateCatalogForRom(ctx, romID, online)
	if err != nil && len(entries) == 0 {
		return nil, err
	}
	var best *StateEntry
	var bestTime time.Time
	for i := range entries {
		e := &entries[i]
		if localOnly && !e.HasLocal {
			continue
		}
		ts := e.LocalModTime
		if !localOnly && e.HasServer && e.ServerModTime.After(ts) {
			ts = e.ServerModTime
		}
		if best == nil || ts.After(bestTime) {
			cp := *e
			best = &cp
			bestTime = ts
		}
	}
	return best, nil
}

func (m *Manager) LaunchWithSync(ctx context.Context, req LaunchRequest) (*LaunchOutcome, error) {
	rom, err := m.store.GetRom(req.RomID)
	if err != nil || rom == nil {
		return nil, fmt.Errorf("rom %d not found", req.RomID)
	}
	lr, err := m.store.GetLocalRom(req.RomID)
	if err != nil || lr == nil {
		return nil, fmt.Errorf("rom %s not downloaded", rom.Name)
	}

	core := m.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), firstNonEmpty(req.CoreOverride, lr.CoreOverride))
	paths := m.Paths()
	saveDir := paths.PlatformRomDir(lr.PlatformDir)
	stateDir := paths.PlatformSaveStatesDir(lr.PlatformDir)

	online, _ := m.CheckOnline(ctx)
	outcome := &LaunchOutcome{Offline: !online, EffectiveCore: core}

	var loadStatePath string
	var stateSlot *int
	var isAutoState, autoLoad, autoSave bool
	initialSession := rocknix.SessionStateContext{
		TargetSlot:  0,
		LoadedLabel: "Slot 0",
	}

	if online && m.cfg.AutoSyncOnPlay {
		forceNoBIOS := m.cfg.BIOSCompatMode == "hle" && rocknix.CoreSupportsHLE(core)
		// Pre-launch save sync (so we always play latest battery save).
		outcome.SyncResult.Merge(SyncSavesForRom(ctx, m.client, m.store, *rom, *lr, core, SaveSyncConfig{
			DeviceID: m.cfg.DeviceID, DeviceName: m.cfg.DeviceName, DefaultSlot: m.cfg.DefaultSaveSlot,
			BackupKeepCount: m.cfg.BackupKeepCount, ForceNoBIOS: forceNoBIOS,
			SyncPolicy: m.cfg.SyncPolicy, Paths: paths,
		}))
	}

	if req.LoadState != nil {
		// Auto-switch core to match the state we will actually load:
		// prefer ServerCore when downloading a newer server state; otherwise prefer LocalCore.
		if req.CoreOverride == "" {
			var wantedCore string
			if ShouldDownloadServerStateForLoad(*req.LoadState) {
				wantedCore = firstNonEmpty(req.LoadState.ServerCore, req.LoadState.LocalCore)
			} else {
				wantedCore = firstNonEmpty(req.LoadState.LocalCore, req.LoadState.ServerCore)
			}
			if wantedCore != "" {
				if oldC, newC, sw := m.AutoSwitchCoreForName(rom.ID, wantedCore); sw {
					core = newC
					outcome.SwitchedCoreFrom = oldC
					outcome.SwitchedCoreTo = newC
					outcome.EffectiveCore = newC
				}
			}
		}
		autoLoad = true
		isCustom := req.LoadState.IsHistorical || !IsCanonicalSlotKey(req.LoadState.SlotKey)
		if isCustom && req.LoadState.HasServer && req.LoadState.ServerRaw != nil {
			if !online {
				return nil, fmt.Errorf("offline: server state is only on server")
			}
			dlPath, dlErr := DownloadStateForStaging(ctx, m.client, rom.ID, *req.LoadState, m.cfg.CacheDir())
			if dlErr != nil {
				if romm.IsNotFound(dlErr) {
					if req.LoadState.HasLocal && req.LoadState.LocalPath != "" {
						if _, statErr := os.Stat(req.LoadState.LocalPath); statErr == nil {
							loadStatePath = req.LoadState.LocalPath
						}
					}
					if loadStatePath == "" {
						return nil, &MissingServerStateError{
							RomID: rom.ID, StateID: req.LoadState.ServerID,
							Label: req.LoadState.DisplayName, Err: dlErr,
						}
					}
				} else {
					return nil, fmt.Errorf("download server state: %w", dlErr)
				}
			} else {
				loadStatePath = dlPath
			}
			if loadStatePath != req.LoadState.LocalPath {
				initialSession = rocknix.SessionStateContext{
					TargetSlot:          rocknix.StateSlotAuto,
					LoadedLabel:         fmt.Sprintf("Server #%d", req.LoadState.ServerID),
					LoadedServerStateID: req.LoadState.ServerID,
					LoadedCustom:        true,
				}
			}
		} else {
			isAutoState = req.LoadState.SlotKey == "auto"
			autoSave = isAutoState
			stateSlot = SlotNumFromKey(req.LoadState.SlotKey)
			if isAutoState {
				initialSession = rocknix.SessionStateContext{
					TargetSlot:  rocknix.StateSlotAuto,
					LoadedLabel: "Auto State",
				}
			} else if stateSlot != nil {
				initialSession = rocknix.SessionStateContext{
					TargetSlot:  *stateSlot,
					LoadedLabel: SlotKeyDisplayName(req.LoadState.SlotKey),
				}
			}
			if ShouldDownloadServerStateForLoad(*req.LoadState) {
				if online {
					dlPath, dlErr := DownloadSingleState(ctx, m.client, m.store, rom.ID, lr.PlatformDir, lr.RomStem, *req.LoadState, StateSyncConfig{
						DeviceID: m.cfg.DeviceID, BackupKeepCount: m.cfg.BackupKeepCount, Paths: paths,
					})
					if dlErr != nil {
						if req.LoadState.HasLocal {
							loadStatePath = req.LoadState.LocalPath
						} else if romm.IsNotFound(dlErr) {
							return nil, &MissingServerStateError{
								RomID: rom.ID, StateID: req.LoadState.ServerID,
								Label: req.LoadState.DisplayName, Err: dlErr,
							}
						} else {
							return nil, fmt.Errorf("download state: %w", dlErr)
						}
					} else {
						loadStatePath = dlPath
					}
				} else if req.LoadState.HasLocal {
					loadStatePath = req.LoadState.LocalPath
				} else {
					return nil, fmt.Errorf("offline: state is only on server")
				}
			} else {
				loadStatePath = req.LoadState.LocalPath
			}
		}
	} else if req.CoreOverride == "" && lr.CoreOverride == "" && online {
		// Normal Play without manual core override: match active save slot's server core if installed.
		if cat, err := m.BuildSaveCatalogForRom(ctx, rom.ID, true); err == nil {
			for _, e := range cat {
				if e.IsActive && e.HasServer && e.ServerCore != "" {
					if oldC, newC, sw := m.AutoSwitchCoreForName(rom.ID, e.ServerCore); sw {
						core = newC
						outcome.SwitchedCoreFrom = oldC
						outcome.SwitchedCoreTo = newC
						outcome.EffectiveCore = newC
					}
					break
				}
			}
		}
	}

	beforeSaves := rocknix.SnapshotMatchingFiles(saveDir, func(name string) bool {
		return IsSaveFileForStem(name, lr.RomStem)
	})
	preLaunchSaveBytes := snapshotSaveBytes(beforeSaves, 4<<20)
	beforeStates := rocknix.SnapshotMatchingFiles(stateDir, func(name string) bool {
		_, _, ok := IsStateFileForStem(name, lr.RomStem)
		return ok
	})

	if req.BeforeLaunch != nil {
		req.BeforeLaunch()
	}

	playStart := time.Now()
	var launchRes rocknix.LaunchResult
	var launchErr error
	curCore := core
	curLoadPath := loadStatePath
	curIsAuto := isAutoState
	curAutoLoad := autoLoad
	curAutoSave := autoSave
	curSlot := stateSlot
	curSession := initialSession
	curBIOSMode := resolveInitialBIOSMode(curCore, req.LoadState, m.cfg.BIOSDir, m.cfg.BIOSCompatMode)
	if req.BIOSModeOverride != "" {
		curBIOSMode = req.BIOSModeOverride
	} else if req.DisableBIOS {
		curBIOSMode = "hle"
	}
	triedBIOSForCore := false
	triedCores := map[string]bool{strings.ToLower(curCore): true}
	var fallbackCores []string
	if curLoadPath != "" && req.CoreOverride == "" {
		inst := m.installedSnapshot()
		for _, cand := range m.AvailableCores(lr.PlatformDir) {
			lc := strings.ToLower(strings.TrimSpace(cand))
			if lc == "" || triedCores[lc] {
				continue
			}
			if len(inst) > 0 && !inst[cand] {
				continue
			}
			fallbackCores = append(fallbackCores, cand)
			if len(fallbackCores) >= 3 {
				break
			}
		}
	}

	var bgMu sync.Mutex
	var bgSyncWG sync.WaitGroup
	var onStateSaved func(slotKey, statePath, thumbPath, activeCore string)
	var onSaveChanged func(savePath, activeCore string)
	if m.cfg.AutoSyncOnPlay {
		onStateSaved = func(slotKey, statePath, thumbPath, activeCore string) {
			if !m.cfg.SyncStates {
				return
			}
			bgSyncWG.Add(1)
			defer bgSyncWG.Done()
			bgMu.Lock()
			defer bgMu.Unlock()

			sum, err := MD5File(statePath)
			if err != nil {
				return
			}
			fi, err := os.Stat(statePath)
			if err != nil {
				return
			}
			if ledger, _ := m.store.GetStateLedger(rom.ID, slotKey); ledger != nil && ledger.LastSyncedLocalMD5 == sum {
				return
			}
			ls := LocalState{
				Path: statePath, FileName: filepath.Base(statePath),
				SlotKey: slotKey, ThumbPath: thumbPath, MD5: sum,
				Size: fi.Size(), ModTime: fi.ModTime(),
			}
			forceNoBIOS := m.cfg.BIOSCompatMode == "hle" && rocknix.CoreSupportsHLE(activeCore)
			sCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			on, _ := m.CheckOnline(sCtx)
			if !on {
				_ = m.store.UpsertPendingOp(store.PendingOp{
					Kind: "state", RomID: rom.ID, PlatformDir: lr.PlatformDir,
					SlotKey: slotKey, LocalPath: statePath, ThumbPath: thumbPath, Core: activeCore, FileMD5: sum,
				})
				log.Printf("mid-game sync state queued (offline) rom=%d slot=%s", rom.ID, slotKey)
				return
			}
			existingID := 0
			existingName := ""
			if ledger, _ := m.store.GetStateLedger(rom.ID, slotKey); ledger != nil && ledger.LastSyncedServerID > 0 {
				existingID = ledger.LastSyncedServerID
			}
			if srvStates, sErr := m.client.ListStates(sCtx, rom.ID); sErr == nil {
				latest := pickLatestRemoteBySlotForCore(srvStates, lr.RomStem, activeCore)
				if rs, ok := latest[slotKey]; ok {
					existingID = rs.ID
					existingName = rs.FileName
				}
			}
			cfg := StateSyncConfig{
				DeviceID: m.cfg.DeviceID, DeviceName: m.cfg.DeviceName,
				CoreVersion: rocknix.ReadCoreVersion(rocknix.InstalledCoresDir, activeCore),
				BackupKeepCount: m.cfg.BackupKeepCount, ForceNoBIOS: forceNoBIOS,
				SyncPolicy: m.cfg.SyncPolicy, Paths: paths,
			}
			if err := pushState(sCtx, m.client, m.store, *rom, ls, activeCore, existingID, existingName, cfg); err != nil {
				_ = m.store.UpsertPendingOp(store.PendingOp{
					Kind: "state", RomID: rom.ID, PlatformDir: lr.PlatformDir,
					SlotKey: slotKey, LocalPath: statePath, ThumbPath: thumbPath, Core: activeCore, FileMD5: sum,
					LastError: err.Error(),
				})
				log.Printf("mid-game sync state failed (queued) rom=%d slot=%s: %v", rom.ID, slotKey, err)
				return
			}
			_ = m.store.DeletePendingOpByKey("state", rom.ID, slotKey)
			log.Printf("mid-game sync state uploaded rom=%d slot=%s core=%s", rom.ID, slotKey, activeCore)
		}
		onSaveChanged = func(savePath, activeCore string) {
			bgSyncWG.Add(1)
			defer bgSyncWG.Done()
			bgMu.Lock()
			defer bgMu.Unlock()

			slot := effectiveActiveSlot(*lr, m.cfg.DefaultSaveSlot)
			sum, err := MD5File(savePath)
			if err != nil {
				return
			}
			if ledger, _ := m.store.GetSaveLedger(rom.ID, slot, filepath.Base(savePath)); ledger != nil && ledger.LastSyncedLocalMD5 == sum {
				return
			}
			sCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			on, _ := m.CheckOnline(sCtx)
			if !on {
				_ = m.store.UpsertPendingOp(store.PendingOp{
					Kind: "save", RomID: rom.ID, PlatformDir: lr.PlatformDir,
					SlotKey: slot, LocalPath: savePath, Core: activeCore, FileMD5: sum,
				})
				log.Printf("mid-game sync save queued (offline) rom=%d slot=%s", rom.ID, slot)
				return
			}
			forceNoBIOS := m.cfg.BIOSCompatMode == "hle" && rocknix.CoreSupportsHLE(activeCore)
			res := SyncSavesForRom(sCtx, m.client, m.store, *rom, *lr, activeCore, SaveSyncConfig{
				DeviceID: m.cfg.DeviceID, DeviceName: m.cfg.DeviceName,
				DefaultSlot: m.cfg.DefaultSaveSlot, BackupKeepCount: m.cfg.BackupKeepCount,
				ForceNoBIOS: forceNoBIOS, SyncPolicy: m.cfg.SyncPolicy, Paths: paths,
			})
			if len(res.Errors) > 0 {
				_ = m.store.UpsertPendingOp(store.PendingOp{
					Kind: "save", RomID: rom.ID, PlatformDir: lr.PlatformDir,
					SlotKey: slot, LocalPath: savePath, Core: activeCore, FileMD5: sum,
					LastError: res.Errors[0],
				})
				log.Printf("mid-game sync save failed (queued) rom=%d slot=%s: %v", rom.ID, slot, res.Errors)
				return
			}
			log.Printf("mid-game sync save rom=%d slot=%s up=%d dl=%d", rom.ID, slot, res.Uploaded, res.Downloaded)
		}
	}

	for {
		var menuFn rocknix.InGameMenuFunc
		if req.OnInGameMenuWithCore != nil {
			eff := curCore
			menuFn = func(sess rocknix.SessionStateContext) rocknix.InGameChoice {
				return req.OnInGameMenuWithCore(eff, sess)
			}
		} else {
			menuFn = req.OnInGameMenu
		}
		autoMode := strings.EqualFold(strings.TrimSpace(m.cfg.BIOSCompatMode), "auto") || strings.TrimSpace(m.cfg.BIOSCompatMode) == ""
		canRetryBIOS := rocknix.CoreSupportsHLE(curCore) && !triedBIOSForCore && autoMode && req.BIOSModeOverride == ""
		autoAbort := curLoadPath != "" && (canRetryBIOS || len(fallbackCores) > 0)
		_ = m.store.TouchRomPlayed(rom.ID)
		launchSlot := effectiveActiveSlot(*lr, m.cfg.DefaultSaveSlot)
		launchTs := time.Now().UTC()
		func() {
			pctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			defer cancel()
			m.RecordPlaySession(pctx, rom.ID, launchSlot, launchTs, launchTs.Add(time.Second), m.IsOnline())
		}()
		launchRes, launchErr = rocknix.LaunchGame(rocknix.LaunchOptions{
			RunEmuPath:           m.cfg.RunEmuPath,
			RomPath:              lr.LocalPath,
			Platform:             lr.PlatformDir,
			Core:                 curCore,
			Emulator:             "retroarch",
			SaveStatesDir:        m.cfg.SaveStatesDir,
			SaveDir:              saveDir,
			RomStem:              lr.RomStem,
			StateSlot:            curSlot,
			LoadStatePath:        curLoadPath,
			IsAutoState:          curIsAuto,
			AutoLoad:             curAutoLoad,
			AutoSave:             curAutoSave,
			DisableBIOS:          curBIOSMode == "hle",
			BIOSModeOverride:     curBIOSMode,
			AutoAbortOnStateFail: autoAbort,
			VerboseLog:           m.cfg.LogLevel == "verbose",
			InitialSession:       curSession,
			Player1Index:         req.Player1Index,
			Player1Name:          req.Player1Name,
			Player1SDLMapping:    req.Player1SDLMapping,
			Player1NavMap:         func() map[string]string { return m.cfg.EffectiveInputProfile(req.ControllerNames).NavMap }(),
			Player1OverrideInGame: func() bool { return m.cfg.EffectiveInputProfile(req.ControllerNames).OverrideInGameControls }(),
			Player1SwapAB:         req.Player1SwapAB,
			CustomMenuKeycode:    func() uint16 { p := m.cfg.EffectiveInputProfile(req.ControllerNames); if b := p.Hotkeys["open_menu"]; b.Code != 0 { return b.Code }; return uint16(m.cfg.CustomMenuKeycode) }(),
			CustomHotkeys:        func() map[string]rocknix.HotkeyBinding { p := m.cfg.EffectiveInputProfile(req.ControllerNames); out := make(map[string]rocknix.HotkeyBinding, len(p.Hotkeys)); for k, v := range p.Hotkeys { out[k] = rocknix.HotkeyBinding{Code: v.Code, Modifier: v.Modifier} }; return out }(),
			OnInGameMenu:         menuFn,
			OnStateSaved:         onStateSaved,
			OnSaveChanged:        onSaveChanged,
		})
		if launchErr == nil && launchRes.RelaunchRequest == nil && launchRes.StateLoadError != "" && curLoadPath != "" {
			afterFailSaves := rocknix.SnapshotMatchingFiles(saveDir, func(name string) bool {
				return IsSaveFileForStem(name, lr.RomStem)
			})
			restoreSavesAfterStateError(beforeSaves, afterFailSaves, preLaunchSaveBytes)
			if !launchRes.StateSizeMismatch && canRetryBIOS {
				if curBIOSMode == "hle" {
					curBIOSMode = "official"
				} else {
					curBIOSMode = "hle"
				}
				triedBIOSForCore = true
				log.Printf("LaunchWithSync: silent auto-retry state load with biosMode=%s (core=%s)", curBIOSMode, curCore)
				continue
			}
			if len(fallbackCores) > 0 {
				nextCore := fallbackCores[0]
				fallbackCores = fallbackCores[1:]
				triedCores[strings.ToLower(nextCore)] = true
				curCore = nextCore
				outcome.EffectiveCore = nextCore
				triedBIOSForCore = false
				curBIOSMode = resolveInitialBIOSMode(curCore, req.LoadState, m.cfg.BIOSDir, m.cfg.BIOSCompatMode)
				log.Printf("LaunchWithSync: silent auto-retry state load with fallback core=%s (sizeMismatch=%v)", curCore, launchRes.StateSizeMismatch)
				continue
			}
		}
		if launchErr != nil || launchRes.RelaunchRequest == nil {
			break
		}
		rr := launchRes.RelaunchRequest
		if oldC, newC, sw := m.AutoSwitchCoreForName(rom.ID, rr.TargetCore); sw {
			outcome.SwitchedCoreFrom = oldC
			outcome.SwitchedCoreTo = newC
			curCore = newC
			outcome.EffectiveCore = newC
		} else if rr.TargetCore != "" {
			curCore = rr.TargetCore
			outcome.EffectiveCore = curCore
		}
		curLoadPath = rr.LoadStatePath
		curIsAuto = rr.StateSlot == rocknix.StateSlotAuto && !rr.LoadedCustom
		curAutoLoad = true
		curAutoSave = curIsAuto
		if rr.StateSlot >= 0 {
			s := rr.StateSlot
			curSlot = &s
		} else {
			curSlot = nil
		}
		curSession = rocknix.SessionStateContext{
			TargetSlot:          rr.StateSlot,
			LoadedLabel:         rr.LoadedLabel,
			LoadedServerStateID: rr.LoadedServerStateID,
			LoadedCustom:        rr.LoadedCustom,
			UserChangedSlot:     false,
		}
	}
	prevCore := core
	core = curCore
	playEnd := time.Now()
	outcome.Result = launchRes
	outcome.StateLoadError = launchRes.StateLoadError
	outcome.UsedHLE = curBIOSMode == "hle"

	if launchErr == nil && launchRes.StateLoadError == "" && !strings.EqualFold(curCore, prevCore) {
		_ = m.store.SetRomCoreOverride(rom.ID, curCore)
		outcome.SwitchedCoreFrom = prevCore
		outcome.SwitchedCoreTo = curCore
		if req.LoadState != nil && IsCanonicalSlotKey(req.LoadState.SlotKey) {
			if ledger, lErr := m.store.GetStateLedger(rom.ID, req.LoadState.SlotKey); lErr == nil && ledger != nil {
				ledger.Core = curCore
				_ = m.store.UpsertStateLedger(*ledger)
			}
		}
	}

	if req.AfterLaunch != nil {
		req.AfterLaunch()
	}
	if launchErr != nil {
		return outcome, launchErr
	}

	_ = m.store.TouchRomPlayed(rom.ID)

	if launchRes.UserQuitNoSave {
		slot := effectiveActiveSlot(*lr, m.cfg.DefaultSaveSlot)
		bgSyncWG.Add(1)
		go func() {
			defer bgSyncWG.Done()
			qctx, qcancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer qcancel()
			onlineQuit, _ := m.CheckOnline(qctx)
			m.RecordPlaySession(qctx, rom.ID, slot, playStart, playEnd, onlineQuit)
		}()
		waitCh := make(chan struct{})
		go func() {
			bgSyncWG.Wait()
			close(waitCh)
		}()
		select {
		case <-waitCh:
		case <-time.After(3 * time.Second):
		}
		log.Printf("post-play: user quit without save/sync rom=%d (%s)", rom.ID, rom.Name)
		return outcome, nil
	}

	bgSyncWG.Wait()

	afterSaves := rocknix.SnapshotMatchingFiles(saveDir, func(name string) bool {
		return IsSaveFileForStem(name, lr.RomStem)
	})
	afterStates := rocknix.SnapshotMatchingFiles(stateDir, func(name string) bool {
		_, _, ok := IsStateFileForStem(name, lr.RomStem)
		return ok
	})

	// Protect .srm battery saves from corruption when a savestate fails to load
	// (e.g. mGBA writes partial savedata before failing on BIOS mismatch).
	if launchRes.StateLoadError != "" {
		restoreSavesAfterStateError(beforeSaves, afterSaves, preLaunchSaveBytes)
		log.Printf("post-play: restored pre-launch .srm after state load failure rom=%d (%s); skipping corrupt save upload", rom.ID, rom.Name)
		return outcome, nil
	}

	changedSaves := rocknix.DiffSnapshots(beforeSaves, afterSaves)
	changedStates := rocknix.DiffSnapshots(beforeStates, afterStates)

	// Capture freshest session screenshot next to local .srm so Battery Saves sync with thumbnails.
	if len(afterSaves) > 0 {
		var bestThumb string
		var bestMod time.Time
		if launchRes.FinalStatePath != "" {
			if fi, err := os.Stat(launchRes.FinalStatePath + ".png"); err == nil && fi.Size() > 0 && !fi.ModTime().Before(playStart) {
				bestThumb = launchRes.FinalStatePath + ".png"
				bestMod = fi.ModTime()
			}
		}
		for _, stSnap := range afterStates {
			tp := stSnap.Path + ".png"
			if fi, err := os.Stat(tp); err == nil && fi.Size() > 0 && !fi.ModTime().Before(playStart) && fi.ModTime().After(bestMod) {
				bestThumb = tp
				bestMod = fi.ModTime()
			}
		}
		if bestThumb != "" {
			for _, svSnap := range afterSaves {
				_ = rocknix.CopyFileAtomic(bestThumb, svSnap.Path+".png")
			}
		}
	}

	// Re-probe network after exit (Wi-Fi may have dropped or returned during play).
	onlineAfter, _ := m.CheckOnline(ctx)
	outcome.Offline = !onlineAfter

	slot := lr.SaveSlot
	if slot == "" {
		slot = m.cfg.DefaultSaveSlot
	}
	m.RecordPlaySession(ctx, rom.ID, slot, playStart, playEnd, onlineAfter)

	// If Save & Quit saved back into a historical/custom server state, push that update directly.
	if launchRes.SavedToLoadedServerID > 0 && launchRes.FinalStatePath != "" {
		if onlineAfter && m.cfg.AutoSyncOnPlay {
			thumb := ""
			if _, err := os.Stat(launchRes.FinalStatePath + ".png"); err == nil {
				thumb = launchRes.FinalStatePath + ".png"
			}
			uploaded, upErr := m.client.UpdateState(ctx, launchRes.SavedToLoadedServerID, m.cfg.DeviceID, launchRes.FinalStatePath, thumb)
			if romm.IsConflict(upErr) || romm.IsNotFound(upErr) {
				uploaded, upErr = m.client.UploadState(ctx, romm.UploadStateParams{
					RomID: rom.ID, StatePath: launchRes.FinalStatePath,
					StateFileName: fmt.Sprintf("%s.state", lr.RomStem), ScreenshotPath: thumb,
					Emulator: "retroarch", Core: core,
					CoreVersion: rocknix.ReadCoreVersion(rocknix.InstalledCoresDir, core),
					DeviceID:    m.cfg.DeviceID,
				})
			}
			if upErr != nil {
				log.Printf("post-play custom server state update failed rom=%d srvID=%d: %v", rom.ID, launchRes.SavedToLoadedServerID, upErr)
				outcome.SyncResult.Errors = append(outcome.SyncResult.Errors, fmt.Sprintf("update server state #%d: %v", launchRes.SavedToLoadedServerID, upErr))
				_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "upload", RomID: rom.ID, RomName: rom.Name, Detail: upErr.Error(), OK: false})
			} else {
				log.Printf("post-play custom server state updated rom=%d srvID=%d", rom.ID, uploaded.ID)
				m.tagStateLabelsBestEffort(ctx, uploaded.ID, core, outcome.UsedHLE)
				outcome.SyncResult.Uploaded++
				_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "upload", RomID: rom.ID, RomName: rom.Name, Detail: fmt.Sprintf("server#%d", uploaded.ID), OK: true})
			}
		} else {
			sum, _ := MD5File(launchRes.FinalStatePath)
			thumb := ""
			if _, err := os.Stat(launchRes.FinalStatePath + ".png"); err == nil {
				thumb = launchRes.FinalStatePath + ".png"
			}
			_ = m.store.UpsertPendingOp(store.PendingOp{
				Kind: "state", RomID: rom.ID, PlatformDir: lr.PlatformDir,
				SlotKey: fmt.Sprintf("custom:srv-%d", launchRes.SavedToLoadedServerID),
				LocalPath: launchRes.FinalStatePath, ThumbPath: thumb, Core: core, FileMD5: sum,
			})
			outcome.Queued++
		}
	}

	hasUnsynced := m.hasUnsyncedLocalFiles(rom.ID, *lr, slot)
	log.Printf("post-play rom=%d (%s) online=%v autoSync=%v changedSaves=%d changedStates=%d hasUnsynced=%v",
		rom.ID, rom.Name, onlineAfter, m.cfg.AutoSyncOnPlay, len(changedSaves), len(changedStates), hasUnsynced)

	if len(changedSaves) == 0 && len(changedStates) == 0 && !hasUnsynced {
		return outcome, nil
	}

	if onlineAfter && m.cfg.AutoSyncOnPlay {
		res := m.SyncRom(ctx, rom.ID)
		outcome.SyncResult.Merge(res)
		log.Printf("post-play sync rom=%d uploaded=%d downloaded=%d conflicts=%d errors=%v",
			rom.ID, res.Uploaded, res.Downloaded, len(res.Conflicts), res.Errors)
		if len(res.Errors) == 0 {
			return outcome, nil
		}
		// If upload failed (e.g. server unreachable), enqueue changed files so nothing is lost.
	}
	for _, cs := range changedSaves {
		_ = m.store.UpsertPendingOp(store.PendingOp{
			Kind: "save", RomID: rom.ID, PlatformDir: lr.PlatformDir,
			SlotKey: slot, LocalPath: cs.Path, Core: core, FileMD5: cs.MD5,
		})
		outcome.Queued++
	}
	if m.cfg.SyncStates {
		for _, cst := range changedStates {
			sk, _, ok := IsStateFileForStem(filepath.Base(cst.Path), lr.RomStem)
			if !ok {
				continue
			}
			thumb := ""
			if _, err := os.Stat(cst.Path + ".png"); err == nil {
				thumb = cst.Path + ".png"
			}
			_ = m.store.UpsertPendingOp(store.PendingOp{
				Kind: "state", RomID: rom.ID, PlatformDir: lr.PlatformDir,
				SlotKey: sk, LocalPath: cst.Path, ThumbPath: thumb, Core: core, FileMD5: cst.MD5,
			})
			outcome.Queued++
		}
	}
	return outcome, nil
}

func (m *Manager) hasUnsyncedLocalFiles(romID int, lr store.LocalRom, slot string) bool {
	if ops, err := m.store.ListPendingOps(); err == nil {
		for _, op := range ops {
			if op.RomID == romID {
				return true
			}
		}
	}
	paths := m.Paths()
	for _, ls := range ScanLocalSaves(paths.PlatformRomDir(lr.PlatformDir), lr.RomStem) {
		ledger, _ := m.store.GetSaveLedger(romID, slot, ls.FileName)
		if ledger == nil || ledger.LastSyncedLocalMD5 != ls.MD5 {
			return true
		}
	}
	if m.cfg.SyncStates {
		for _, lst := range ScanLocalStates(paths.PlatformSaveStatesDir(lr.PlatformDir), lr.RomStem) {
			if !IsCanonicalSlotKey(lst.SlotKey) {
				continue
			}
			ledger, _ := m.store.GetStateLedger(romID, lst.SlotKey)
			if ledger == nil || ledger.LastSyncedLocalMD5 != lst.MD5 {
				return true
			}
		}
	}
	return false
}
