package syncer

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"romm-sync/internal/emu"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

type StateCompatibility string

const (
	CompatMatch      StateCompatibility = "match"
	CompatSwitchable StateCompatibility = "switchable"
	CompatMismatch   StateCompatibility = "mismatch"
)

type StateEntry struct {
	EntryID        string
	SlotKey        string
	DisplayName    string
	HasLocal       bool
	HasServer      bool
	IsHistorical   bool
	Location       SaveLocation
	Badge          SyncBadge
	Reason         string
	LocalPath      string
	LocalThumbPath string
	LocalMD5       string
	LocalSize      int64
	LocalModTime   time.Time
	LocalCore      string
	ServerID       int
	ServerFileName string
	ServerMD5      string
	ServerSize     int64
	ServerModTime  time.Time
	ServerCore     string
	ServerDevice   string
	DeviceLabel    string
	ServerThumbURL string
	ServerRaw      *romm.StateSchema
	Compatibility  StateCompatibility
	CompatBadge    string
	CompatDetail   string
	InSync         bool
}

func (e StateEntry) SlotNumFromKey() int {
	if p := SlotNumFromKey(e.SlotKey); p != nil {
		return *p
	}
	if e.SlotKey == "auto" {
		return rocknix.StateSlotAuto
	}
	return 0
}

func (e StateEntry) EffectiveTime() time.Time {
	t := e.LocalModTime
	if !e.ServerModTime.IsZero() && e.ServerModTime.After(t) {
		t = e.ServerModTime
	}
	return t
}

type StateSyncConfig struct {
	DeviceID        string
	DeviceName      string
	CoreVersion     string
	BackupKeepCount int
	ForceNoBIOS     bool
	SkipAutoSlot    bool
	SyncPolicy      string // "newest_wins" (default) | "manual"
	Paths           rocknix.Paths
}

func ClassifyCoreCompatibility(stateCore, activeCore string, installedCores map[string]bool) StateCompatibility {
	sc := strings.ToLower(strings.TrimSpace(stateCore))
	ac := strings.ToLower(strings.TrimSpace(activeCore))
	if sc == "" || ac == "" || sc == ac {
		return CompatMatch
	}
	if resolved := rocknix.ResolveInstalledCore(stateCore, installedCores); resolved != "" {
		if strings.EqualFold(resolved, activeCore) {
			return CompatMatch
		}
		return CompatSwitchable
	}
	if len(installedCores) > 0 && installedCores[sc] {
		return CompatSwitchable
	}
	return CompatMismatch
}

func isCompatibleForAutoSync(rs romm.StateSchema, activeCore string) bool {
	if rs.Core == nil || strings.TrimSpace(*rs.Core) == "" {
		switch strings.ToLower(strings.TrimSpace(rs.Emulator)) {
		case "builtin", "argosy":
			return false
		}
	}
	sc := strings.ToLower(strings.TrimSpace(rs.CoreName()))
	ac := strings.ToLower(strings.TrimSpace(activeCore))
	if sc == "" || ac == "" {
		return true
	}
	return sc == ac
}

func pickLatestRemoteBySlotForCore(states []romm.StateSchema, romStem, activeCore string) map[string]romm.StateSchema {
	out := map[string]romm.StateSchema{}
	for _, s := range states {
		sk, _ := NormalizeRemoteSlotKey(romStem, s.FileName)
		if !IsCanonicalSlotKey(sk) {
			continue
		}
		if !isCompatibleForAutoSync(s, activeCore) {
			continue
		}
		prev, ok := out[sk]
		if !ok || s.UpdatedAt.After(prev.UpdatedAt) || (s.UpdatedAt.Equal(prev.UpdatedAt) && s.ID > prev.ID) {
			out[sk] = s
		}
	}
	return out
}

func stateScreenshotURL(rs romm.StateSchema) string {
	if rs.Screenshot == nil {
		return ""
	}
	if rs.Screenshot.DownloadPath != "" {
		return rs.Screenshot.DownloadPath
	}
	if rs.Screenshot.FullPath != "" {
		return "/assets/romm/resources/" + rs.Screenshot.FullPath
	}
	return ""
}

func bindServerState(e *StateEntry, rs romm.StateSchema, activeCore string, installedCores map[string]bool) {
	rsCopy := rs
	e.HasServer = true
	e.ServerID = rs.ID
	e.ServerFileName = rs.FileName
	e.ServerMD5 = rs.ContentHash
	e.ServerSize = rs.FileSizeBytes
	e.ServerModTime = rs.UpdatedAt
	e.ServerCore = rs.DisplayCore()
	e.ServerDevice = rs.OriginDevice()
	e.ServerRaw = &rsCopy
	e.ServerThumbURL = stateScreenshotURL(rs)
	e.Compatibility = ClassifyCoreCompatibility(rs.CoreName(), activeCore, installedCores)
	e.CompatBadge, e.CompatDetail = evaluateLabelCompat(rs.Labels, activeCore, "", "")
}

func stateSlotOrder(sk string) int {
	if sk == "auto" {
		return -1
	}
	if p := SlotNumFromKey(sk); p != nil {
		return *p
	}
	return 1000
}

// BuildStateCatalog merges local RetroArch states and ALL RomM server states (never collapsing older/other-core server states).
func BuildStateCatalog(ctx context.Context, client *romm.Client, online bool, romID int, platformDir, romStem, activeCore string, installedCores map[string]bool, paths rocknix.Paths) ([]StateEntry, error) {
	stateDir := paths.PlatformSaveStatesDir(platformDir)
	locals := ScanLocalStates(stateDir, romStem)

	var localEntries []*StateEntry
	for _, ls := range locals {
		badge := BadgeLocalOnly
		reason := "Only on device — press X or Upload to sync"
		if !online {
			badge = BadgeOffline
			reason = "Offline — cannot check server states yet"
		}
		localEntries = append(localEntries, &StateEntry{
			EntryID:        "local:" + ls.SlotKey,
			SlotKey:        ls.SlotKey,
			DisplayName:    SlotKeyDisplayName(ls.SlotKey),
			HasLocal:       true,
			Location:       LocLocalOnly,
			Badge:          badge,
			Reason:         reason,
			LocalPath:      ls.Path,
			LocalThumbPath: ls.ThumbPath,
			LocalMD5:       ls.MD5,
			LocalSize:      ls.Size,
			LocalModTime:   ls.ModTime,
			LocalCore:      activeCore,
			Compatibility:  CompatMatch,
		})
	}

	var fetchErr error
	var historical []StateEntry
	if online && client != nil {
		remote, err := client.ListStates(ctx, romID)
		if err != nil {
			fetchErr = err
		} else {
			sortedRemote := make([]romm.StateSchema, len(remote))
			copy(sortedRemote, remote)
			sort.Slice(sortedRemote, func(i, j int) bool {
				if !sortedRemote[i].UpdatedAt.Equal(sortedRemote[j].UpdatedAt) {
					return sortedRemote[i].UpdatedAt.After(sortedRemote[j].UpdatedAt)
				}
				return sortedRemote[i].ID > sortedRemote[j].ID
			})

			matchedIDs := map[int]bool{}

			// Pass 1: exact MD5 match on the same canonical slot key.
			for _, e := range localEntries {
				for _, rs := range sortedRemote {
					if matchedIDs[rs.ID] || rs.ContentHash == "" || rs.ContentHash != e.LocalMD5 {
						continue
					}
					sk, _ := NormalizeRemoteSlotKey(romStem, rs.FileName)
					if sk != e.SlotKey {
						continue
					}
					bindServerState(e, rs, activeCore, installedCores)
					e.InSync = true
					e.Location = LocBoth
					e.Badge = BadgeSynced
					e.Reason = "In sync with RomM server"
					matchedIDs[rs.ID] = true
					break
				}
			}

			// Pass 2: match remaining local entries to latest core-compatible remote state for same canonical slot.
			latestCompat := pickLatestRemoteBySlotForCore(sortedRemote, romStem, activeCore)
			for _, e := range localEntries {
				if e.HasServer {
					continue
				}
				rs, ok := latestCompat[e.SlotKey]
				if !ok || matchedIDs[rs.ID] {
					continue
				}
				bindServerState(e, rs, activeCore, installedCores)
				e.Location = LocBoth
				if e.ServerMD5 != "" && e.LocalMD5 == e.ServerMD5 {
					e.InSync = true
					e.Badge = BadgeSynced
					e.Reason = "In sync with RomM server"
				} else {
					e.InSync = false
					if e.LocalModTime.After(e.ServerModTime.Add(2 * time.Second)) {
						e.Badge = BadgeLocalNewer
						e.Reason = "Local state is newer — press X or Upload to push"
					} else if e.ServerModTime.After(e.LocalModTime.Add(2 * time.Second)) {
						e.Badge = BadgeServerNewer
						e.Reason = "Server state is newer — download or sync to pull"
					} else {
						e.Badge = BadgeConflict
						e.Reason = "Local & server differ — choose Upload or Download"
					}
				}
				matchedIDs[rs.ID] = true
			}

			// Pass 3: include EVERY unmatched server state (older snapshots, other cores, custom filenames).
			for _, rs := range sortedRemote {
				if matchedIDs[rs.ID] {
					continue
				}
				sk, _ := NormalizeRemoteSlotKey(romStem, rs.FileName)
				se := StateEntry{
					EntryID:      fmt.Sprintf("srv:%d", rs.ID),
					SlotKey:      sk,
					DisplayName:  SlotKeyDisplayName(sk),
					HasLocal:     false,
					IsHistorical: true,
					Location:     LocServerOnly,
					Badge:        BadgeServerOnly,
					Reason:       "Server state — Load & Play or Download to device",
					LocalCore:    activeCore,
				}
				bindServerState(&se, rs, activeCore, installedCores)
				historical = append(historical, se)
			}
		}
	}

	var out []StateEntry
	for _, e := range localEntries {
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
		oi, oj := stateSlotOrder(out[i].SlotKey), stateSlotOrder(out[j].SlotKey)
		if oi != oj {
			return oi < oj
		}
		return out[i].SlotKey < out[j].SlotKey
	})
	return out, fetchErr
}

// SyncStatesForRom runs a 3-way MD5 ledger sync for canonical RetroArch save states of a ROM.
// Non-canonical (custom/historical) and incompatible-core states are never auto-pulled over Slot 0.
func SyncStatesForRom(ctx context.Context, client *romm.Client, st *store.Store, rom store.Rom, lr store.LocalRom, activeCore string, cfg StateSyncConfig) SyncResult {
	var res SyncResult
	remote, err := client.ListStates(ctx, rom.ID)
	if err != nil {
		log.Printf("sync states list failed rom=%d (%s): %v", rom.ID, rom.Name, err)
		res.Errors = append(res.Errors, fmt.Sprintf("list states (%s): %v", rom.Name, err))
		return res
	}
	return SyncStatesForRomWithRemote(ctx, client, st, rom, lr, activeCore, cfg, remote)
}

// SyncStatesForRomWithRemote runs the 3-way MD5 ledger sync using a pre-fetched slice of server states
// so diff-based SyncAll can avoid redundant per-ROM GET /api/states calls.
func SyncStatesForRomWithRemote(ctx context.Context, client *romm.Client, st *store.Store, rom store.Rom, lr store.LocalRom, activeCore string, cfg StateSyncConfig, remote []romm.StateSchema) SyncResult {
	var res SyncResult
	latestRemote := pickLatestRemoteBySlotForCore(remote, lr.RomStem, activeCore)

	stateDir := cfg.Paths.PlatformSaveStatesDir(lr.PlatformDir)
	locals := ScanLocalStates(stateDir, lr.RomStem)
	localBySlot := map[string]LocalState{}
	for _, ls := range locals {
		localBySlot[ls.SlotKey] = ls
	}

	seen := map[string]bool{}
	for sk := range localBySlot {
		if IsCanonicalSlotKey(sk) && !(cfg.SkipAutoSlot && sk == "auto") {
			seen[sk] = true
		}
	}
	for sk := range latestRemote {
		if IsCanonicalSlotKey(sk) && !(cfg.SkipAutoSlot && sk == "auto") {
			seen[sk] = true
		}
	}

	for sk := range seen {
		ls, hasLocal := localBySlot[sk]
		rs, hasRemote := latestRemote[sk]
		ledger, _ := st.GetStateLedger(rom.ID, sk)

		if hasLocal && hasRemote {
			if rs.ContentHash != "" && ls.MD5 == rs.ContentHash {
				// Even when state MD5 matches, ensure thumbnail .png matches server screenshot,
				// but never overwrite a freshly captured local thumbnail with an older server one.
				if rs.Screenshot != nil {
					tp := ls.Path + ".png"
					needThumb := false
					if fi, err := os.Stat(tp); err != nil || fi.Size() == 0 {
						needThumb = true
					} else if rs.Screenshot.FileSizeBytes > 0 && fi.Size() != rs.Screenshot.FileSizeBytes && rs.UpdatedAt.After(fi.ModTime().Add(5*time.Second)) {
						needThumb = true
					}
					if needThumb {
						if err := client.DownloadStateScreenshot(ctx, rs, tp); err == nil {
							ls.ThumbPath = tp
							log.Printf("sync state thumbnail updated rom=%d slot=%s file=%s", rom.ID, sk, filepath.Base(tp))
						} else {
							log.Printf("sync state thumbnail download failed rom=%d slot=%s: %v", rom.ID, sk, err)
						}
					}
				}
				_ = st.UpsertStateLedger(store.StateLedgerEntry{
					RomID: rom.ID, SlotKey: sk, FileName: ls.FileName, LocalPath: ls.Path,
					Core: firstNonEmpty(rs.CoreName(), activeCore), Emulator: "retroarch",
					LastSyncedLocalMD5: ls.MD5, LastSyncedServerID: rs.ID, LastSyncedSrvMD5: rs.ContentHash,
					ServerUpdatedAt: rs.UpdatedAt.UTC().Format(time.RFC3339), LocalThumbPath: ls.ThumbPath,
				})
				_ = st.DeletePendingOpByKey("state", rom.ID, sk)
				continue
			}
			localChanged := ledger == nil || ls.MD5 != ledger.LastSyncedLocalMD5
			serverChanged := ledger == nil ||
				(rs.ContentHash != "" && rs.ContentHash != ledger.LastSyncedSrvMD5) ||
				rs.ID != ledger.LastSyncedServerID

			if localChanged && serverChanged {
				if isNewestWins(cfg.SyncPolicy) {
					if !rs.UpdatedAt.IsZero() && rs.UpdatedAt.After(ls.ModTime) {
						if _, err := pullState(ctx, client, st, rom.ID, lr.PlatformDir, lr.RomStem, sk, rs, cfg); err != nil {
							log.Printf("sync state newest_wins download failed rom=%d slot=%s srvID=%d: %v", rom.ID, sk, rs.ID, err)
							res.Errors = append(res.Errors, fmt.Sprintf("download state %s: %v", rs.FileName, err))
							_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "auto-download", RomID: rom.ID, RomName: rom.Name, Detail: err.Error(), OK: false})
						} else {
							log.Printf("sync state newest_wins downloaded rom=%d slot=%s srvID=%d", rom.ID, sk, rs.ID)
							res.Downloaded++
							_ = st.DeletePendingOpByKey("state", rom.ID, sk)
							_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "auto-download", RomID: rom.ID, RomName: rom.Name, Detail: sk, OK: true})
						}
					} else {
						if err := pushState(ctx, client, st, rom, ls, activeCore, rs.ID, rs.FileName, cfg); err != nil {
							log.Printf("sync state newest_wins upload failed rom=%d slot=%s: %v", rom.ID, sk, err)
							res.Errors = append(res.Errors, fmt.Sprintf("upload state %s: %v", ls.FileName, err))
							_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "auto-upload", RomID: rom.ID, RomName: rom.Name, Detail: err.Error(), OK: false})
						} else {
							log.Printf("sync state newest_wins uploaded rom=%d slot=%s file=%s", rom.ID, sk, ls.FileName)
							res.Uploaded++
							_ = st.DeletePendingOpByKey("state", rom.ID, sk)
							_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "auto-upload", RomID: rom.ID, RomName: rom.Name, Detail: sk, OK: true})
						}
					}
					continue
				}
				c := SyncConflict{
					Kind: "state", RomID: rom.ID, RomName: rom.Name, PlatformDir: lr.PlatformDir,
					SlotKey: sk, FileName: ls.FileName, LocalPath: ls.Path,
					LocalMD5: ls.MD5, LocalSize: ls.Size, LocalModTime: ls.ModTime,
					LocalCore: activeCore, LocalThumb: ls.ThumbPath,
					ServerID: rs.ID, ServerMD5: rs.ContentHash, ServerSize: rs.FileSizeBytes,
					ServerModTime: rs.UpdatedAt, ServerCore: rs.DisplayCore(), ServerDevice: rs.OriginDevice(),
					Reason: "both local and server state modified",
				}
				if rs.Screenshot != nil {
					c.ServerThumbURL = rs.Screenshot.DownloadPath
				}
				log.Printf("sync state conflict rom=%d slot=%s localMD5=%s srvID=%d srvMD5=%s", rom.ID, sk, ls.MD5, rs.ID, rs.ContentHash)
				res.Conflicts = append(res.Conflicts, c)
				continue
			}
			if localChanged {
				if err := pushState(ctx, client, st, rom, ls, activeCore, rs.ID, rs.FileName, cfg); err != nil {
					log.Printf("sync state upload failed rom=%d slot=%s: %v", rom.ID, sk, err)
					res.Errors = append(res.Errors, fmt.Sprintf("upload state %s: %v", ls.FileName, err))
					_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "upload", RomID: rom.ID, RomName: rom.Name, Detail: err.Error(), OK: false})
				} else {
					log.Printf("sync state uploaded rom=%d slot=%s file=%s", rom.ID, sk, ls.FileName)
					res.Uploaded++
					_ = st.DeletePendingOpByKey("state", rom.ID, sk)
					_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "upload", RomID: rom.ID, RomName: rom.Name, Detail: sk, OK: true})
				}
				continue
			}
			if serverChanged {
				if _, err := pullState(ctx, client, st, rom.ID, lr.PlatformDir, lr.RomStem, sk, rs, cfg); err != nil {
					log.Printf("sync state download failed rom=%d slot=%s srvID=%d: %v", rom.ID, sk, rs.ID, err)
					res.Errors = append(res.Errors, fmt.Sprintf("download state %s: %v", rs.FileName, err))
					_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "download", RomID: rom.ID, RomName: rom.Name, Detail: err.Error(), OK: false})
				} else {
					log.Printf("sync state downloaded rom=%d slot=%s srvID=%d", rom.ID, sk, rs.ID)
					res.Downloaded++
					_ = st.DeletePendingOpByKey("state", rom.ID, sk)
					_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "download", RomID: rom.ID, RomName: rom.Name, Detail: sk, OK: true})
				}
			}
		} else if hasLocal && !hasRemote {
			if err := pushState(ctx, client, st, rom, ls, activeCore, 0, "", cfg); err != nil {
				log.Printf("sync state upload new failed rom=%d slot=%s: %v", rom.ID, sk, err)
				res.Errors = append(res.Errors, fmt.Sprintf("upload new state %s: %v", ls.FileName, err))
				_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "upload", RomID: rom.ID, RomName: rom.Name, Detail: err.Error(), OK: false})
			} else {
				log.Printf("sync state uploaded new rom=%d slot=%s file=%s", rom.ID, sk, ls.FileName)
				res.Uploaded++
				_ = st.DeletePendingOpByKey("state", rom.ID, sk)
				_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "upload", RomID: rom.ID, RomName: rom.Name, Detail: sk, OK: true})
			}
		} else if !hasLocal && hasRemote {
			if _, err := pullState(ctx, client, st, rom.ID, lr.PlatformDir, lr.RomStem, sk, rs, cfg); err != nil {
				log.Printf("sync state download new failed rom=%d slot=%s srvID=%d: %v", rom.ID, sk, rs.ID, err)
				res.Errors = append(res.Errors, fmt.Sprintf("download new state %s: %v", rs.FileName, err))
			} else {
				log.Printf("sync state downloaded new rom=%d slot=%s srvID=%d", rom.ID, sk, rs.ID)
				res.Downloaded++
				_ = st.DeletePendingOpByKey("state", rom.ID, sk)
				_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "download", RomID: rom.ID, RomName: rom.Name, Detail: sk, OK: true})
			}
		}
	}
	return res
}

func pushState(ctx context.Context, client *romm.Client, st *store.Store, rom store.Rom, ls LocalState, core string, existingServerID int, existingServerFileName string, cfg StateSyncConfig) error {
	uploadPath := ls.Path
	if ver, ok := emu.DetectRZIPVersion(ls.Path); ok {
		tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("romm_upstate_%d_%s", time.Now().UnixNano(), filepath.Base(ls.Path)))
		if was, _, n, dErr := emu.DecompressRZIPFile(ls.Path, tmpPath); dErr == nil && was {
			log.Printf("pushState: decompressed RZIP v%d %s (%d bytes) for web/cross-device compatibility", ver, filepath.Base(ls.Path), n)
			uploadPath = tmpPath
			defer os.Remove(tmpPath)
		} else {
			_ = os.Remove(tmpPath)
		}
	}
	var uploaded *romm.StateSchema
	var err error
	if existingServerID > 0 {
		uploaded, err = client.UpdateStateWithFileName(ctx, existingServerID, cfg.DeviceID, uploadPath, existingServerFileName, ls.ThumbPath)
		if romm.IsConflict(err) || romm.IsNotFound(err) {
			// State may be held by a sync channel or removed — upload a fresh state entry safely.
			uploaded, err = client.UploadState(ctx, romm.UploadStateParams{
				RomID: rom.ID, StatePath: uploadPath, StateFileName: ls.FileName, ScreenshotPath: ls.ThumbPath,
				Emulator: "retroarch", Core: core, CoreVersion: cfg.CoreVersion, DeviceID: cfg.DeviceID,
			})
		}
	} else {
		uploaded, err = client.UploadState(ctx, romm.UploadStateParams{
			RomID: rom.ID, StatePath: uploadPath, StateFileName: ls.FileName, ScreenshotPath: ls.ThumbPath,
			Emulator: "retroarch", Core: core, CoreVersion: cfg.CoreVersion, DeviceID: cfg.DeviceID,
		})
	}
	if err != nil {
		return err
	}
	if uploaded.ID > 0 {
		info := rocknix.ReadCoreInfo("", core)
		if labels := ComputeCompatLabelsWithOpts(cfg.Paths.BIOSDir, core, info.Version, rocknix.DetectRetroArchVersion(), cfg.DeviceName, cfg.ForceNoBIOS, info.Firmwares); len(labels) > 0 {
			_ = client.UpdateStateLabels(ctx, uploaded.ID, labels)
		}
	}
	srvMD5 := uploaded.ContentHash
	if srvMD5 == "" {
		srvMD5 = ls.MD5
	}
	return st.UpsertStateLedger(store.StateLedgerEntry{
		RomID: rom.ID, SlotKey: ls.SlotKey, FileName: ls.FileName, LocalPath: ls.Path,
		Core: firstNonEmpty(uploaded.CoreName(), core), Emulator: "retroarch",
		LastSyncedLocalMD5: ls.MD5, LastSyncedServerID: uploaded.ID, LastSyncedSrvMD5: srvMD5,
		ServerUpdatedAt: uploaded.UpdatedAt.UTC().Format(time.RFC3339), LocalThumbPath: ls.ThumbPath,
	})
}

func pullState(ctx context.Context, client *romm.Client, st *store.Store, romID int, platformDir, romStem, slotKey string, rs romm.StateSchema, cfg StateSyncConfig) (string, error) {
	localName := LocalStateFileName(romStem, slotKey)
	if localName == "" {
		return "", fmt.Errorf("cannot write non-canonical slot %q directly to local states", slotKey)
	}
	stateDir := cfg.Paths.PlatformSaveStatesDir(platformDir)
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return "", err
	}
	destPath := filepath.Join(stateDir, localName)
	if _, err := rocknix.BackupFile(destPath, cfg.Paths.StateBackupDir(platformDir), cfg.BackupKeepCount); err != nil {
		return "", err
	}
	if _, err := client.DownloadState(ctx, rs.ID, destPath, nil); err != nil {
		return "", err
	}
	if !rs.UpdatedAt.IsZero() {
		_ = os.Chtimes(destPath, rs.UpdatedAt, rs.UpdatedAt)
	}
	thumbPath := ""
	if rs.Screenshot != nil {
		tp := destPath + ".png"
		if err := client.DownloadStateScreenshot(ctx, rs, tp); err == nil {
			if !rs.UpdatedAt.IsZero() {
				_ = os.Chtimes(tp, rs.UpdatedAt, rs.UpdatedAt)
			}
			thumbPath = tp
		} else {
			log.Printf("pullState thumbnail download failed rom=%d slot=%s srvID=%d: %v", romID, slotKey, rs.ID, err)
		}
	}
	newMD5, _ := MD5File(destPath)
	srvMD5 := rs.ContentHash
	if srvMD5 == "" {
		srvMD5 = newMD5
	}
	_ = st.UpsertStateLedger(store.StateLedgerEntry{
		RomID: romID, SlotKey: slotKey, FileName: localName, LocalPath: destPath,
		Core: rs.CoreName(), Emulator: firstNonEmpty(rs.Emulator, "retroarch"),
		LastSyncedLocalMD5: newMD5, LastSyncedServerID: rs.ID, LastSyncedSrvMD5: srvMD5,
		ServerUpdatedAt: rs.UpdatedAt.UTC().Format(time.RFC3339), LocalThumbPath: thumbPath,
	})
	return destPath, nil
}

// ShouldDownloadServerStateForLoad prevents older server states from overwriting
// freshly saved local states while still pulling newer server or server-only states.
func ShouldDownloadServerStateForLoad(e StateEntry) bool {
	if !e.HasServer || e.ServerRaw == nil {
		return false
	}
	if !e.HasLocal {
		return true
	}
	if e.InSync {
		return false
	}
	if e.Badge == BadgeLocalNewer || e.Badge == BadgeLocalOnly || e.Badge == BadgeQueued {
		return false
	}
	if !e.LocalModTime.IsZero() && !e.ServerModTime.After(e.LocalModTime) {
		return false
	}
	return true
}

// DownloadSingleState downloads a specific server state entry (used by Load State picker).
// Non-canonical slot keys are mapped to "slot0" only if explicitly downloaded via DownloadServerStateToSlot.
func DownloadSingleState(ctx context.Context, client *romm.Client, st *store.Store, romID int, platformDir, romStem string, entry StateEntry, cfg StateSyncConfig) (string, error) {
	if entry.ServerRaw == nil {
		return entry.LocalPath, fmt.Errorf("state entry has no server metadata")
	}
	targetSlot := entry.SlotKey
	if !IsCanonicalSlotKey(targetSlot) {
		targetSlot = "slot0"
	}
	return pullState(ctx, client, st, romID, platformDir, romStem, targetSlot, *entry.ServerRaw, cfg)
}

// DownloadStateForStaging downloads a historical or custom server state into cache without touching Slot 0.
func DownloadStateForStaging(ctx context.Context, client *romm.Client, romID int, entry StateEntry, cacheDir string) (string, error) {
	if entry.ServerRaw == nil || entry.ServerID <= 0 {
		return entry.LocalPath, fmt.Errorf("state entry has no server metadata")
	}
	stageDir := filepath.Join(cacheDir, "staging_states")
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return "", err
	}
	destPath := filepath.Join(stageDir, fmt.Sprintf("rom_%d_state_%d.state", romID, entry.ServerID))
	if _, err := client.DownloadState(ctx, entry.ServerID, destPath, nil); err != nil {
		return "", err
	}
	if entry.ServerRaw.Screenshot != nil {
		_ = client.DownloadStateScreenshot(ctx, *entry.ServerRaw, destPath+".png")
	}
	return destPath, nil
}

func (m *Manager) BuildStateCatalogForRom(ctx context.Context, romID int, online bool) ([]StateEntry, error) {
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
	entries, err := BuildStateCatalog(ctx, m.client, online, romID, effectiveLR.PlatformDir, effectiveLR.RomStem, core, m.InstalledCores(), m.Paths())
	queuedSlots := map[string]string{}
	if ops, pErr := m.store.ListPendingOps(); pErr == nil {
		for _, op := range ops {
			if op.RomID == romID && op.Kind == "state" {
				queuedSlots[op.SlotKey] = op.LastError
			}
		}
	}
	for i := range entries {
		e := &entries[i]
		if e.HasLocal {
			if ledger, lErr := m.store.GetStateLedger(romID, e.SlotKey); lErr == nil && ledger != nil && strings.TrimSpace(ledger.Core) != "" {
				e.LocalCore = strings.TrimSpace(ledger.Core)
				if e.ServerCore == "" {
					e.Compatibility = ClassifyCoreCompatibility(e.LocalCore, core, m.InstalledCores())
				}
			}
		}
		var labels []string
		if e.HasServer && e.ServerRaw != nil {
			labels = e.ServerRaw.Labels
			e.CompatBadge, e.CompatDetail = evaluateLabelCompat(labels, core, m.cfg.BIOSDir, "")
		}
		if e.Badge != BadgeConflict {
			if lastErr, ok := queuedSlots[e.SlotKey]; ok {
				e.Badge = BadgeQueued
				e.InSync = false
				if lastErr != "" {
					e.Reason = "Queued (retry failed): " + lastErr
				} else {
					e.Reason = "Saved offline — queued for upload"
				}
			} else if e.HasServer && e.ServerID > 0 {
				customKey := fmt.Sprintf("custom:srv-%d", e.ServerID)
				if lastErr, ok := queuedSlots[customKey]; ok {
					e.Badge = BadgeQueued
					e.InSync = false
					if lastErr != "" {
						e.Reason = "Queued (retry failed): " + lastErr
					} else {
						e.Reason = "Saved offline — queued for upload"
					}
				}
			}
		}
		e.DeviceLabel = m.ResolveDeviceLabel(ctx, e.ServerDevice, labels, false, e.HasLocal && !e.HasServer)
	}
	return entries, err
}

func (m *Manager) UploadLocalState(ctx context.Context, romID int, entry StateEntry) error {
	if !entry.HasLocal || entry.LocalPath == "" {
		return fmt.Errorf("no local state file to upload")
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
	ls := LocalState{
		Path:      entry.LocalPath,
		FileName:  filepath.Base(entry.LocalPath),
		SlotKey:   entry.SlotKey,
		ThumbPath: entry.LocalThumbPath,
		MD5:       md5,
	}
	cfg := StateSyncConfig{
		DeviceID:        m.cfg.DeviceID,
		DeviceName:      m.cfg.DeviceName,
		CoreVersion:     rocknix.ReadCoreVersion("", core),
		BackupKeepCount: m.cfg.BackupKeepCount,
		ForceNoBIOS:     m.cfg.BIOSCompatMode == "hle" && rocknix.CoreSupportsHLE(core),
		Paths:           m.Paths(),
	}
	existingID := 0
	existingName := ""
	if entry.HasServer && entry.ServerID > 0 && !entry.IsHistorical {
		existingID = entry.ServerID
		existingName = entry.ServerFileName
	}
	if err := pushState(ctx, m.client, m.store, *rom, ls, core, existingID, existingName, cfg); err != nil {
		_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "upload", RomID: romID, RomName: rom.Name, Detail: err.Error(), OK: false})
		return err
	}
	_ = m.store.DeletePendingOpByKey("state", romID, entry.SlotKey)
	m.RemoveConflictByKey("state", romID, entry.SlotKey)
	_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "upload", RomID: romID, RomName: rom.Name, Detail: entry.SlotKey, OK: true})
	return nil
}

func (m *Manager) DownloadServerStateToSlot(ctx context.Context, romID int, entry StateEntry, targetSlotKey string) (string, error) {
	if entry.ServerRaw == nil || entry.ServerID <= 0 {
		return "", fmt.Errorf("state entry has no server metadata")
	}
	lr, err := m.store.GetLocalRom(romID)
	if err != nil || lr == nil {
		return "", fmt.Errorf("rom %d not downloaded", romID)
	}
	if !IsCanonicalSlotKey(targetSlotKey) {
		targetSlotKey = "slot0"
	}
	cfg := StateSyncConfig{
		DeviceID:        m.cfg.DeviceID,
		BackupKeepCount: m.cfg.BackupKeepCount,
		Paths:           m.Paths(),
	}
	dest, err := pullState(ctx, m.client, m.store, romID, lr.PlatformDir, lr.RomStem, targetSlotKey, *entry.ServerRaw, cfg)
	if err != nil {
		return "", err
	}
	_ = m.store.DeletePendingOpByKey("state", romID, targetSlotKey)
	m.RemoveConflictByKey("state", romID, targetSlotKey)
	romName := fmt.Sprintf("ROM #%d", romID)
	if rom, rErr := m.store.GetRom(romID); rErr == nil && rom != nil {
		romName = rom.Name
	}
	_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "download", RomID: romID, RomName: romName, Detail: fmt.Sprintf("%s (#%d)", targetSlotKey, entry.ServerID), OK: true})
	return dest, nil
}

func (m *Manager) DeleteLocalState(romID int, entry StateEntry) error {
	if !entry.HasLocal || entry.LocalPath == "" {
		return fmt.Errorf("no local state file to delete")
	}
	romName := fmt.Sprintf("ROM #%d", romID)
	if rom, err := m.store.GetRom(romID); err == nil && rom != nil {
		romName = rom.Name
	}
	if lr, err := m.store.GetLocalRom(romID); err == nil && lr != nil {
		if _, err := rocknix.BackupFile(entry.LocalPath, m.Paths().StateBackupDir(lr.PlatformDir), m.cfg.BackupKeepCount); err != nil {
			return err
		}
	}
	if err := os.Remove(entry.LocalPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Remove(entry.LocalPath + ".png"); err != nil && !os.IsNotExist(err) {
		// ignore thumbnail removal error
	}
	_ = m.store.DeleteStateLedger(romID, entry.SlotKey)
	_ = m.store.DeletePendingOpByKey("state", romID, entry.SlotKey)
	m.RemoveConflictByKey("state", romID, entry.SlotKey)
	_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "delete-local", RomID: romID, RomName: romName, Detail: filepath.Base(entry.LocalPath), OK: true})
	return nil
}

func (m *Manager) DeleteServerState(ctx context.Context, romID int, entry StateEntry) error {
	if !entry.HasServer || entry.ServerID <= 0 {
		return fmt.Errorf("no server state to delete")
	}
	romName := fmt.Sprintf("ROM #%d", romID)
	if rom, err := m.store.GetRom(romID); err == nil && rom != nil {
		romName = rom.Name
	}
	if err := m.client.DeleteState(ctx, entry.ServerID); err != nil {
		_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "delete-server", RomID: romID, RomName: romName, Detail: err.Error(), OK: false})
		return err
	}
	if !entry.IsHistorical {
		_ = m.store.DeleteStateLedger(romID, entry.SlotKey)
		m.RemoveConflictByKey("state", romID, entry.SlotKey)
	} else if ledger, lErr := m.store.GetStateLedger(romID, entry.SlotKey); lErr == nil && ledger != nil && ledger.LastSyncedServerID == entry.ServerID {
		_ = m.store.DeleteStateLedger(romID, entry.SlotKey)
	}
	_ = m.store.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "delete-server", RomID: romID, RomName: romName, Detail: fmt.Sprintf("%s (#%d)", entry.SlotKey, entry.ServerID), OK: true})
	return nil
}

func ResolveStateConflict(ctx context.Context, client *romm.Client, st *store.Store, c SyncConflict, choice ConflictChoice, cfg StateSyncConfig) error {
	return ResolveStateConflictWithOpts(ctx, client, st, c, choice, cfg, ConflictResolveOptions{})
}

func ResolveStateConflictWithOpts(ctx context.Context, client *romm.Client, st *store.Store, c SyncConflict, choice ConflictChoice, cfg StateSyncConfig, opts ConflictResolveOptions) error {
	switch choice {
	case ChoiceSkip:
		return nil
	case ChoiceKeepLocal:
		md5, err := MD5File(c.LocalPath)
		if err != nil {
			return err
		}
		ls := LocalState{
			Path: c.LocalPath, FileName: c.FileName, SlotKey: c.SlotKey,
			ThumbPath: c.LocalThumb, MD5: md5,
		}
		rom := store.Rom{ID: c.RomID, Name: c.RomName}
		if err := pushState(ctx, client, st, rom, ls, c.LocalCore, c.ServerID, c.FileName, cfg); err != nil {
			return err
		}
		_ = st.DeletePendingOpByKey("state", c.RomID, c.SlotKey)
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "conflict-keep-local", RomID: c.RomID, RomName: c.RomName, Detail: c.SlotKey, OK: true})
		return nil
	case ChoiceUseServer:
		if c.ServerID <= 0 {
			return fmt.Errorf("missing server state ID for %s", c.SlotKey)
		}
		rom, err := st.GetRom(c.RomID)
		if err != nil || rom == nil {
			return fmt.Errorf("rom %d not found locally", c.RomID)
		}
		lr, err := st.GetLocalRom(c.RomID)
		if err != nil || lr == nil {
			return fmt.Errorf("local rom %d not found", c.RomID)
		}
		rs := romm.StateSchema{
			ID: c.ServerID, RomID: c.RomID, FileName: c.FileName,
			ContentHash: c.ServerMD5, FileSizeBytes: c.ServerSize, UpdatedAt: c.ServerModTime,
		}
		if c.ServerCore != "" {
			core := c.ServerCore
			rs.Core = &core
		}
		if c.ServerThumbURL != "" {
			rs.Screenshot = &romm.AssetScreenshot{DownloadPath: c.ServerThumbURL}
		}
		if _, err := pullState(ctx, client, st, c.RomID, lr.PlatformDir, lr.RomStem, c.SlotKey, rs, cfg); err != nil {
			return err
		}
		_ = st.DeletePendingOpByKey("state", c.RomID, c.SlotKey)
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "conflict-use-server", RomID: c.RomID, RomName: c.RomName, Detail: c.SlotKey, OK: true})
		return nil
	case ChoiceNewSlot:
		newSlot := SanitizeSlotName(opts.NewSlotName)
		if newSlot == "" {
			newSlot = DefaultNewSlotName("offline")
		}
		lr, err := st.GetLocalRom(c.RomID)
		if err != nil || lr == nil {
			return fmt.Errorf("local rom %d not found", c.RomID)
		}
		md5, err := MD5File(c.LocalPath)
		if err != nil {
			return err
		}
		newFileName := fmt.Sprintf("%s.state.%s", lr.RomStem, newSlot)
		uploaded, err := client.UploadState(ctx, romm.UploadStateParams{
			RomID: c.RomID, StatePath: c.LocalPath, StateFileName: newFileName,
			ScreenshotPath: c.LocalThumb, Emulator: "retroarch",
			Core: c.LocalCore, CoreVersion: cfg.CoreVersion, DeviceID: cfg.DeviceID,
		})
		if err != nil {
			return err
		}
		srvMD5 := uploaded.ContentHash
		if srvMD5 == "" {
			srvMD5 = md5
		}
		_ = st.UpsertStateLedger(store.StateLedgerEntry{
			RomID: c.RomID, SlotKey: "custom:" + newSlot, FileName: newFileName, LocalPath: c.LocalPath,
			Core: firstNonEmpty(uploaded.CoreName(), c.LocalCore), Emulator: "retroarch",
			LastSyncedLocalMD5: md5, LastSyncedServerID: uploaded.ID, LastSyncedSrvMD5: srvMD5,
			ServerUpdatedAt: uploaded.UpdatedAt.UTC().Format(time.RFC3339), LocalThumbPath: c.LocalThumb,
		})
		_ = st.DeletePendingOpByKey("state", c.RomID, c.SlotKey)
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "conflict-new-slot", RomID: c.RomID, RomName: c.RomName, Detail: fmt.Sprintf("%s -> %s", c.SlotKey, newSlot), OK: true})
		return nil
	case ChoiceRemove:
		_ = st.DeletePendingOpByKey("state", c.RomID, c.SlotKey)
		detail := fmt.Sprintf("dismissed %s", c.SlotKey)
		if opts.DiscardLocal && c.LocalPath != "" {
			if _, err := rocknix.BackupFile(c.LocalPath, cfg.Paths.StateBackupDir(c.PlatformDir), cfg.BackupKeepCount); err != nil {
				return err
			}
			if err := os.Remove(c.LocalPath); err != nil && !os.IsNotExist(err) {
				return err
			}
			if c.LocalThumb != "" {
				_ = os.Remove(c.LocalThumb)
			}
			_ = st.DeleteStateLedger(c.RomID, c.SlotKey)
			detail = fmt.Sprintf("discarded local %s (backed up)", c.FileName)
		}
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "conflict-remove", RomID: c.RomID, RomName: c.RomName, Detail: detail, OK: true})
		return nil
	case ChoiceDeleteLocal:
		if c.LocalPath != "" {
			if _, err := rocknix.BackupFile(c.LocalPath, cfg.Paths.StateBackupDir(c.PlatformDir), cfg.BackupKeepCount); err != nil {
				return err
			}
			if err := os.Remove(c.LocalPath); err != nil && !os.IsNotExist(err) {
				return err
			}
			if c.LocalThumb != "" {
				_ = os.Remove(c.LocalThumb)
			}
		}
		_ = st.DeleteStateLedger(c.RomID, c.SlotKey)
		_ = st.DeletePendingOpByKey("state", c.RomID, c.SlotKey)
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "conflict-delete-local", RomID: c.RomID, RomName: c.RomName, Detail: c.FileName, OK: true})
		return nil
	case ChoiceDeleteServer:
		if c.ServerID <= 0 {
			return fmt.Errorf("missing server state ID for %s", c.SlotKey)
		}
		if err := client.DeleteState(ctx, c.ServerID); err != nil {
			return err
		}
		_ = st.DeleteStateLedger(c.RomID, c.SlotKey)
		_ = st.DeletePendingOpByKey("state", c.RomID, c.SlotKey)
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "state", Action: "conflict-delete-server", RomID: c.RomID, RomName: c.RomName, Detail: fmt.Sprintf("%s (#%d)", c.SlotKey, c.ServerID), OK: true})
		return nil
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
