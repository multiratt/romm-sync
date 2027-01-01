package syncer

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"romm-sync/internal/emu"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

func saveEmulatorForCore(core string) string {
	if c := strings.TrimSpace(core); c != "" {
		return c
	}
	return "retroarch"
}

// canonicalLocalSaveName always maps a RomM save filename (which may contain
// "[2026-12-26_17-30-24-237]" timestamps) to "<romStem><ext>" so RetroArch finds it.
func canonicalLocalSaveName(romStem, remoteFileName, fallbackExt string) string {
	if fallbackExt == "" {
		fallbackExt = ".srm"
	}
	if !strings.HasPrefix(fallbackExt, ".") {
		fallbackExt = "." + fallbackExt
	}
	ext := strings.ToLower(filepath.Ext(remoteFileName))
	validExt := false
	for _, se := range SaveExtensions {
		if ext == se {
			validExt = true
			break
		}
	}
	if !validExt {
		ext = strings.ToLower(fallbackExt)
	}
	return romStem + ext
}

// resolveLocalSaveForOp maps a server save filename (which may include a
// "[YYYY-MM-DD_HH-MM-SS-mmm]" timestamp suffix) back to the canonical local save.
func shouldSkipIdenticalSaveUpload(lsMD5 string, opServerHash *string, opSaveID *int, ledger *store.SaveLedgerEntry, identicalNoOpSameExt bool) (bool, string) {
	if lsMD5 == "" {
		return false, ""
	}
	if opServerHash != nil && *opServerHash != "" && strings.EqualFold(*opServerHash, lsMD5) {
		return true, "server content hash matches local MD5"
	}
	if ledger != nil &&
		strings.EqualFold(ledger.LastSyncedLocalMD5, lsMD5) &&
		strings.EqualFold(ledger.LastSyncedSrvMD5, lsMD5) {
		if (opServerHash == nil || *opServerHash == "" || strings.EqualFold(*opServerHash, lsMD5)) &&
			(opSaveID == nil || ledger.LastSyncedServerID == *opSaveID) {
			return true, fmt.Sprintf("identical to last synced save id=%d", ledger.LastSyncedServerID)
		}
		if identicalNoOpSameExt {
			return true, fmt.Sprintf("same slot+ext already reported identical no_op and ledger matches id=%d", ledger.LastSyncedServerID)
		}
	}
	return false, ""
}

func resolveLocalSaveForOp(opFileName, romStem, platDir string, localByFile map[string]LocalSave, localSaves []LocalSave) (LocalSave, bool) {
	if ls, ok := localByFile[opFileName]; ok && ls.Path != "" {
		return ls, true
	}
	canon := canonicalLocalSaveName(romStem, opFileName, ".srm")
	if ls, ok := localByFile[canon]; ok && ls.Path != "" {
		return ls, true
	}
	for _, candidate := range []string{opFileName, canon} {
		if candidate == "" {
			continue
		}
		p := filepath.Join(platDir, candidate)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			if sum, hErr := MD5File(p); hErr == nil {
				return LocalSave{Path: p, FileName: candidate, MD5: sum, Size: fi.Size(), ModTime: fi.ModTime()}, true
			}
		}
	}
	if len(localSaves) == 1 {
		return localSaves[0], true
	}
	wantExt := strings.ToLower(filepath.Ext(opFileName))
	if wantExt != "" {
		var matched *LocalSave
		for i := range localSaves {
			if strings.ToLower(filepath.Ext(localSaves[i].FileName)) == wantExt {
				if matched != nil {
					return LocalSave{}, false
				}
				matched = &localSaves[i]
			}
		}
		if matched != nil {
			return *matched, true
		}
	}
	return LocalSave{}, false
}

type ConflictChoice int

const (
	ChoiceSkip ConflictChoice = iota
	ChoiceKeepLocal
	ChoiceUseServer
	ChoiceNewSlot
	ChoiceRemove
	ChoiceDeleteLocal
	ChoiceDeleteServer
)

const ConflictChoiceCount = 7

type ConflictResolveOptions struct {
	NewSlotName  string
	DiscardLocal bool
}

func SanitizeSlotName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if len(out) > 40 {
		out = strings.TrimRight(out[:40], "-_")
	}
	return out
}

func DefaultNewSlotName(prefix string) string {
	p := SanitizeSlotName(prefix)
	if p == "" {
		p = "offline"
	}
	return SanitizeSlotName(fmt.Sprintf("%s-%s", p, time.Now().Format("0102-1504")))
}

type SyncConflict struct {
	Kind           string // "save" | "state"
	RomID          int
	RomName        string
	PlatformDir    string
	SlotKey        string // save slot name OR state slot_key
	FileName       string
	LocalPath      string
	LocalMD5       string
	LocalSize      int64
	LocalModTime   time.Time
	LocalCore      string
	LocalThumb     string
	ServerID       int
	ServerMD5      string
	ServerSize     int64
	ServerModTime  time.Time
	ServerCore     string
	ServerDevice   string
	ServerThumbURL string
	Reason         string
}

type SyncResult struct {
	Uploaded   int
	Downloaded int
	Conflicts  []SyncConflict
	Errors     []string
}

func (r *SyncResult) Merge(other SyncResult) {
	r.Uploaded += other.Uploaded
	r.Downloaded += other.Downloaded
	r.Conflicts = append(r.Conflicts, other.Conflicts...)
	r.Errors = append(r.Errors, other.Errors...)
}

type SaveSyncConfig struct {
	DeviceID        string
	DeviceName      string
	DefaultSlot     string
	BackupKeepCount int
	ForceNoBIOS     bool
	SyncPolicy      string // "newest_wins" (default) | "manual"
	Paths           rocknix.Paths
}

func isNewestWins(policy string) bool {
	return strings.ToLower(strings.TrimSpace(policy)) != "manual"
}

// IsEmptySaveFile returns true if path is missing, zero-byte, or contains only 0x00 / 0xFF filler bytes
// (such as uninitialized GBA flash SRAM created by mGBA before the user saves in-game).
func IsEmptySaveFile(path string) bool {
	if _, isRZIP := emu.DetectRZIPVersion(path); isRZIP {
		return false
	}
	return countNonEmptySaveBytes(path) <= 0
}

func tagUploadedSaveLabels(ctx context.Context, client *romm.Client, saveID int, core string, cfg SaveSyncConfig) {
	if saveID <= 0 {
		return
	}
	info := rocknix.ReadCoreInfo("", core)
	if labels := ComputeCompatLabelsWithOpts(cfg.Paths.BIOSDir, core, info.Version, rocknix.DetectRetroArchVersion(), cfg.DeviceName, cfg.ForceNoBIOS, info.Firmwares); len(labels) > 0 {
		_ = client.UpdateSaveLabels(ctx, saveID, labels)
	}
}

func resolveSaveByNewestWins(
	ctx context.Context,
	client *romm.Client,
	st *store.Store,
	rom store.Rom,
	lr store.LocalRom,
	slot, core, emu string,
	ls LocalSave,
	srv *romm.SaveSchema,
	cfg SaveSyncConfig,
) (uploaded bool, downloaded bool, err error) {
	if srv != nil && srv.ID > 0 && !srv.UpdatedAt.IsZero() && srv.UpdatedAt.After(ls.ModTime) {
		if _, err := rocknix.BackupFile(ls.Path, cfg.Paths.SaveBackupDir(lr.PlatformDir), cfg.BackupKeepCount); err != nil {
			return false, false, fmt.Errorf("backup save %s: %w", ls.Path, err)
		}
		if _, err := client.DownloadSave(ctx, srv.ID, cfg.DeviceID, "", ls.Path); err != nil {
			return false, false, fmt.Errorf("download save %s: %w", filepath.Base(ls.Path), err)
		}
		if srv.Screenshot != nil {
			_ = client.DownloadSaveScreenshot(ctx, *srv, ls.Path+".png")
		}
		newMD5, _ := MD5File(ls.Path)
		_ = client.MarkSaveDownloaded(ctx, srv.ID, cfg.DeviceID, newMD5)
		srvMD5 := srv.ContentHash
		if srvMD5 == "" {
			srvMD5 = newMD5
		}
		_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
			RomID: rom.ID, Slot: slot, FileName: filepath.Base(ls.Path), LocalPath: ls.Path,
			LastSyncedLocalMD5: newMD5, LastSyncedServerID: srv.ID, LastSyncedSrvMD5: srvMD5,
		})
		_ = st.DeletePendingOpByKey("save", rom.ID, slot)
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "auto-download", RomID: rom.ID, RomName: rom.Name, Detail: filepath.Base(ls.Path), OK: true})
		log.Printf("sync save newest_wins downloaded rom=%d slot=%s srvID=%d file=%s", rom.ID, slot, srv.ID, filepath.Base(ls.Path))
		return false, true, nil
	}
	if IsEmptySaveFile(ls.Path) {
		log.Printf("sync save newest_wins upload skipped rom=%d file=%s: empty/uninitialized save (all 0x00/0xFF)", rom.ID, ls.FileName)
		return false, false, nil
	}
	shotPath := findSaveScreenshotPath(ls.Path, cfg.Paths.PlatformSaveStatesDir(lr.PlatformDir), lr.RomStem)
	saved, err := client.UploadSave(ctx, romm.UploadSaveParams{
		RomID: rom.ID, FilePath: ls.Path, FileName: ls.FileName, ScreenshotPath: shotPath,
		Emulator: emu, Core: core, Slot: slot, DeviceID: cfg.DeviceID, ContentHash: ls.MD5,
		Overwrite: true,
	})
	if err != nil {
		return false, false, fmt.Errorf("upload save %s: %w", ls.FileName, err)
	}
	tagUploadedSaveLabels(ctx, client, saved.ID, core, cfg)
	_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
		RomID: rom.ID, Slot: slot, FileName: ls.FileName, LocalPath: ls.Path,
		LastSyncedLocalMD5: ls.MD5, LastSyncedServerID: saved.ID, LastSyncedSrvMD5: saved.ContentHash,
	})
	_ = st.DeletePendingOpByKey("save", rom.ID, slot)
	_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "auto-upload", RomID: rom.ID, RomName: rom.Name, Detail: ls.FileName, OK: true})
	log.Printf("sync save newest_wins uploaded rom=%d slot=%s id=%d file=%s", rom.ID, slot, saved.ID, ls.FileName)
	return true, false, nil
}

// SyncSavesForRom syncs battery/SRM saves for a single downloaded ROM using RomM's
// /api/sync/negotiate endpoint, falling back to a 3-way local ledger against
// GET /api/saves when the server does not implement /api/sync/negotiate (RomM < 4.9).
func SyncSavesForRom(ctx context.Context, client *romm.Client, st *store.Store, rom store.Rom, lr store.LocalRom, core string, cfg SaveSyncConfig) SyncResult {
	slot := lr.SaveSlot
	if slot == "" {
		slot = cfg.DefaultSlot
	}
	if slot == "" {
		slot = "autosave"
	}

	platDir := cfg.Paths.PlatformRomDir(lr.PlatformDir)
	localSaves := ScanLocalSaves(platDir, lr.RomStem)
	emu := saveEmulatorForCore(core)

	var clientStates []romm.ClientSaveState
	localByFile := make(map[string]LocalSave, len(localSaves))
	for _, ls := range localSaves {
		localByFile[ls.FileName] = ls
		clientStates = append(clientStates, romm.ClientSaveState{
			RomID:         rom.ID,
			FileName:      ls.FileName,
			Slot:          slot,
			Emulator:      emu,
			ContentHash:   ls.MD5,
			UpdatedAt:     ls.ModTime.UTC(),
			FileSizeBytes: ls.Size,
		})
	}

	var res SyncResult
	neg, err := client.NegotiateSync(ctx, romm.SyncNegotiatePayload{
		DeviceID: cfg.DeviceID,
		Saves:    clientStates,
		RomIDs:   []int{rom.ID},
	})
	if err != nil {
		if romm.IsNotFound(err) {
			return syncSavesFallback(ctx, client, st, rom, lr, slot, core, localSaves, cfg)
		}
		log.Printf("sync saves negotiate failed rom=%d (%s): %v", rom.ID, rom.Name, err)
		res.Errors = append(res.Errors, fmt.Sprintf("negotiate saves (%s): %v", rom.Name, err))
		return res
	}
	log.Printf("sync saves negotiate rom=%d (%s) slot=%s emu=%s ops=%d", rom.ID, rom.Name, slot, emu, len(neg.Operations))

	slotNoOpIdenticalExt := map[string]bool{}
	for _, op := range neg.Operations {
		opSlot := slot
		if op.Slot != nil && *op.Slot != "" {
			opSlot = *op.Slot
		}
		if op.Action == "no_op" && strings.Contains(strings.ToLower(op.Reason), "identical") {
			slotNoOpIdenticalExt[opSlot+"|"+strings.ToLower(filepath.Ext(op.FileName))] = true
		}
	}

	completed, failed := 0, 0
	for _, op := range neg.Operations {
		opSlot := slot
		if op.Slot != nil && *op.Slot != "" {
			opSlot = *op.Slot
		}
		saveIDStr := "<nil>"
		if op.SaveID != nil {
			saveIDStr = fmt.Sprintf("%d", *op.SaveID)
		}
		srvHashStr := ""
		if op.ServerContentHash != nil {
			srvHashStr = *op.ServerContentHash
		}
		log.Printf("sync saves negotiate op rom=%d action=%s slot=%q file=%q saveID=%s srvHash=%q reason=%q", rom.ID, op.Action, opSlot, op.FileName, saveIDStr, srvHashStr, op.Reason)
		// Only sync the active save slot — never let inactive slots overwrite local .srm!
		if opSlot != slot {
			continue
		}
		targetFileName := op.FileName
		if targetFileName == "" {
			targetFileName = lr.RomStem + ".srm"
		}
		localPath := filepath.Join(platDir, targetFileName)
		if op.Action == "download" {
			// Always save downloaded battery saves to <RomStem><ext> (never keep RomM [timestamp] suffix!).
			canonName := canonicalLocalSaveName(lr.RomStem, targetFileName, ".srm")
			localPath = filepath.Join(platDir, canonName)
			if len(localSaves) == 1 {
				localPath = localSaves[0].Path
				canonName = localSaves[0].FileName
			}
			targetFileName = canonName
		} else if ls, ok := localByFile[targetFileName]; ok {
			localPath = ls.Path
		}

		switch op.Action {
		case "upload":
			ls, ok := resolveLocalSaveForOp(op.FileName, lr.RomStem, platDir, localByFile, localSaves)
			if !ok {
				log.Printf("sync save upload skipped rom=%d slot=%s: no local save matched %q", rom.ID, opSlot, op.FileName)
				continue
			}
			if IsEmptySaveFile(ls.Path) {
				log.Printf("sync save upload skipped rom=%d slot=%s file=%s: empty/uninitialized save (all 0x00/0xFF)", rom.ID, opSlot, ls.FileName)
				continue
			}
			ledger, _ := st.GetSaveLedger(rom.ID, opSlot, ls.FileName)
			noOpSameExt := slotNoOpIdenticalExt[opSlot+"|"+strings.ToLower(filepath.Ext(ls.FileName))]
			if skip, reason := shouldSkipIdenticalSaveUpload(ls.MD5, op.ServerContentHash, op.SaveID, ledger, noOpSameExt); skip {
				log.Printf("sync save upload skipped rom=%d slot=%s file=%s: %s (md5=%s)", rom.ID, opSlot, ls.FileName, reason, ls.MD5)
				continue
			}
			shotPath := findSaveScreenshotPath(ls.Path, cfg.Paths.PlatformSaveStatesDir(lr.PlatformDir), lr.RomStem)
			saved, upErr := client.UploadSave(ctx, romm.UploadSaveParams{
				RomID:          rom.ID,
				FilePath:       ls.Path,
				FileName:       ls.FileName,
				ScreenshotPath: shotPath,
				Emulator:       emu,
				Core:           core,
				Slot:           opSlot,
				DeviceID:       cfg.DeviceID,
				ContentHash:    ls.MD5,
				SessionID:      neg.SessionID,
			})
			if romm.IsConflict(upErr) {
				if isNewestWins(cfg.SyncPolicy) {
					var latestSrv *romm.SaveSchema
					if refreshed, lerr := client.ListSaves(ctx, rom.ID, cfg.DeviceID); lerr == nil {
						for i := range refreshed {
							rs := &refreshed[i]
							if rs.SlotName() != "" && rs.SlotName() != opSlot {
								continue
							}
							if latestSrv == nil || rs.UpdatedAt.After(latestSrv.UpdatedAt) {
								latestSrv = rs
							}
						}
					}
					up, dl, rErr := resolveSaveByNewestWins(ctx, client, st, rom, lr, opSlot, core, emu, ls, latestSrv, cfg)
					if rErr != nil {
						failed++
						res.Errors = append(res.Errors, rErr.Error())
						_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "auto-sync", RomID: rom.ID, RomName: rom.Name, Detail: rErr.Error(), OK: false})
					} else {
						completed++
						if up {
							res.Uploaded++
						}
						if dl {
							res.Downloaded++
						}
					}
					continue
				}
				log.Printf("sync save upload conflict rom=%d slot=%s file=%s: %v", rom.ID, opSlot, ls.FileName, upErr)
				res.Conflicts = append(res.Conflicts, SyncConflict{
					Kind: "save", RomID: rom.ID, RomName: rom.Name, PlatformDir: lr.PlatformDir,
					SlotKey: opSlot, FileName: ls.FileName, LocalPath: ls.Path,
					LocalMD5: ls.MD5, LocalSize: ls.Size, LocalModTime: ls.ModTime, LocalCore: core,
					Reason: upErr.Error(),
				})
				continue
			}
			if upErr != nil {
				failed++
				log.Printf("sync save upload failed rom=%d slot=%s file=%s: %v", rom.ID, opSlot, ls.FileName, upErr)
				res.Errors = append(res.Errors, fmt.Sprintf("upload save %s: %v", ls.FileName, upErr))
				_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "upload", RomID: rom.ID, RomName: rom.Name, Detail: upErr.Error(), OK: false})
				continue
			}
			log.Printf("sync save uploaded rom=%d slot=%s file=%s emu=%s id=%d", rom.ID, opSlot, ls.FileName, emu, saved.ID)
			completed++
			res.Uploaded++
			if saved.ID > 0 {
				info := rocknix.ReadCoreInfo("", core)
				if labels := ComputeCompatLabelsWithOpts(cfg.Paths.BIOSDir, core, info.Version, rocknix.DetectRetroArchVersion(), cfg.DeviceName, cfg.ForceNoBIOS, info.Firmwares); len(labels) > 0 {
					_ = client.UpdateSaveLabels(ctx, saved.ID, labels)
				}
			}
			_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
				RomID: rom.ID, Slot: opSlot, FileName: ls.FileName, LocalPath: ls.Path,
				LastSyncedLocalMD5: ls.MD5, LastSyncedServerID: saved.ID, LastSyncedSrvMD5: saved.ContentHash,
			})
			_ = st.DeletePendingOpByKey("save", rom.ID, opSlot)
			_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "upload", RomID: rom.ID, RomName: rom.Name, Detail: ls.FileName, OK: true})

		case "download":
			if op.SaveID == nil {
				continue
			}
			if _, err := rocknix.BackupFile(localPath, cfg.Paths.SaveBackupDir(lr.PlatformDir), cfg.BackupKeepCount); err != nil {
				failed++
				res.Errors = append(res.Errors, fmt.Sprintf("backup save %s: %v", localPath, err))
				continue
			}
			if _, err := client.DownloadSave(ctx, *op.SaveID, cfg.DeviceID, "", localPath); err != nil {
				failed++
				res.Errors = append(res.Errors, fmt.Sprintf("download save %s: %v", targetFileName, err))
				_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "download", RomID: rom.ID, RomName: rom.Name, Detail: err.Error(), OK: false})
				continue
			}
			newMD5, _ := MD5File(localPath)
			_ = client.MarkSaveDownloaded(ctx, *op.SaveID, cfg.DeviceID, newMD5)
			srvMD5 := newMD5
			if op.ServerContentHash != nil && *op.ServerContentHash != "" {
				srvMD5 = *op.ServerContentHash
			}
			completed++
			res.Downloaded++
			_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
				RomID: rom.ID, Slot: opSlot, FileName: filepath.Base(localPath), LocalPath: localPath,
				LastSyncedLocalMD5: newMD5, LastSyncedServerID: *op.SaveID, LastSyncedSrvMD5: srvMD5,
			})
			_ = st.DeletePendingOpByKey("save", rom.ID, opSlot)
			_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "download", RomID: rom.ID, RomName: rom.Name, Detail: filepath.Base(localPath), OK: true})

		case "conflict":
			ls, _ := resolveLocalSaveForOp(op.FileName, lr.RomStem, platDir, localByFile, localSaves)
			if ls.Path != "" {
				localPath = ls.Path
				targetFileName = ls.FileName
			} else {
				canonName := canonicalLocalSaveName(lr.RomStem, targetFileName, ".srm")
				localPath = filepath.Join(platDir, canonName)
				targetFileName = canonName
			}
			if isNewestWins(cfg.SyncPolicy) {
				var srv *romm.SaveSchema
				if op.SaveID != nil && *op.SaveID > 0 {
					srv = &romm.SaveSchema{ID: *op.SaveID}
					if op.ServerContentHash != nil {
						srv.ContentHash = *op.ServerContentHash
					}
					if op.ServerUpdatedAt != nil {
						srv.UpdatedAt = *op.ServerUpdatedAt
					}
				}
				if srv != nil && (ls.Path == "" || (!srv.UpdatedAt.IsZero() && srv.UpdatedAt.After(ls.ModTime))) {
					if _, err := rocknix.BackupFile(localPath, cfg.Paths.SaveBackupDir(lr.PlatformDir), cfg.BackupKeepCount); err != nil {
						failed++
						res.Errors = append(res.Errors, fmt.Sprintf("backup save %s: %v", localPath, err))
						continue
					}
					if _, err := client.DownloadSave(ctx, srv.ID, cfg.DeviceID, "", localPath); err != nil {
						failed++
						res.Errors = append(res.Errors, fmt.Sprintf("download save %s: %v", targetFileName, err))
						_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "download", RomID: rom.ID, RomName: rom.Name, Detail: err.Error(), OK: false})
						continue
					}
					newMD5, _ := MD5File(localPath)
					_ = client.MarkSaveDownloaded(ctx, srv.ID, cfg.DeviceID, newMD5)
					srvMD5 := srv.ContentHash
					if srvMD5 == "" {
						srvMD5 = newMD5
					}
					completed++
					res.Downloaded++
					_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
						RomID: rom.ID, Slot: opSlot, FileName: filepath.Base(localPath), LocalPath: localPath,
						LastSyncedLocalMD5: newMD5, LastSyncedServerID: srv.ID, LastSyncedSrvMD5: srvMD5,
					})
					_ = st.DeletePendingOpByKey("save", rom.ID, opSlot)
					_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "auto-download", RomID: rom.ID, RomName: rom.Name, Detail: filepath.Base(localPath), OK: true})
					continue
				}
				if ls.Path != "" {
					up, dl, rErr := resolveSaveByNewestWins(ctx, client, st, rom, lr, opSlot, core, emu, ls, srv, cfg)
					if rErr != nil {
						failed++
						res.Errors = append(res.Errors, rErr.Error())
						_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "auto-sync", RomID: rom.ID, RomName: rom.Name, Detail: rErr.Error(), OK: false})
					} else {
						completed++
						if up {
							res.Uploaded++
						}
						if dl {
							res.Downloaded++
						}
					}
					continue
				}
			}
			c := SyncConflict{
				Kind: "save", RomID: rom.ID, RomName: rom.Name, PlatformDir: lr.PlatformDir,
				SlotKey: opSlot, FileName: targetFileName, LocalPath: localPath,
				LocalMD5: ls.MD5, LocalSize: ls.Size, LocalModTime: ls.ModTime, LocalCore: core,
				Reason: op.Reason,
			}
			if op.SaveID != nil {
				c.ServerID = *op.SaveID
			}
			if op.ServerContentHash != nil {
				c.ServerMD5 = *op.ServerContentHash
			}
			if op.ServerUpdatedAt != nil {
				c.ServerModTime = *op.ServerUpdatedAt
			}
			res.Conflicts = append(res.Conflicts, c)
		}
	}

	_ = client.CompleteSyncSession(ctx, neg.SessionID, completed, failed)

	// Verify against /api/saves only when negotiate returned no operations at all
	// (so newer Browser slot:null saves are still discovered), avoiding duplicate HTTP calls
	// when negotiate already confirmed every save is identical no_op.
	if completed == 0 && failed == 0 && len(res.Conflicts) == 0 && len(res.Errors) == 0 {
		allIdenticalNoOp := len(neg.Operations) > 0
		for _, op := range neg.Operations {
			if op.Action != "no_op" || !strings.Contains(strings.ToLower(op.Reason), "identical") {
				allIdenticalNoOp = false
				break
			}
		}
		if !allIdenticalNoOp {
			log.Printf("sync saves negotiate returned no action rom=%d; verifying via /api/saves", rom.ID)
			return syncSavesFallback(ctx, client, st, rom, lr, slot, core, localSaves, cfg)
		}
	}
	return res
}

func syncSavesFallback(ctx context.Context, client *romm.Client, st *store.Store, rom store.Rom, lr store.LocalRom, slot, core string, localSaves []LocalSave, cfg SaveSyncConfig) SyncResult {
	var res SyncResult
	emu := saveEmulatorForCore(core)
	remoteSaves, err := client.ListSaves(ctx, rom.ID, cfg.DeviceID)
	if err != nil {
		if romm.IsNotFound(err) {
			return res
		}
		res.Errors = append(res.Errors, fmt.Sprintf("list saves (%s): %v", rom.Name, err))
		return res
	}
	var latestRemote *romm.SaveSchema
	for i := range remoteSaves {
		rs := &remoteSaves[i]
		if rs.SlotName() != "" && rs.SlotName() != slot {
			continue
		}
		if latestRemote == nil || rs.UpdatedAt.After(latestRemote.UpdatedAt) {
			latestRemote = rs
		}
	}

	if len(localSaves) == 0 && latestRemote == nil {
		return res
	}

	platDir := cfg.Paths.PlatformRomDir(lr.PlatformDir)
	if len(localSaves) == 0 && latestRemote != nil {
		ext := strings.ToLower(latestRemote.FileExtension)
		if ext == "" {
			ext = ".srm"
		}
		localName := canonicalLocalSaveName(lr.RomStem, latestRemote.FileName, ext)
		localPath := filepath.Join(platDir, localName)
		if _, err := client.DownloadSave(ctx, latestRemote.ID, cfg.DeviceID, "", localPath); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("download save: %v", err))
			return res
		}
		if latestRemote.Screenshot != nil {
			_ = client.DownloadSaveScreenshot(ctx, *latestRemote, localPath+".png")
		}
		md5, _ := MD5File(localPath)
		res.Downloaded++
		_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
			RomID: rom.ID, Slot: slot, FileName: filepath.Base(localPath), LocalPath: localPath,
			LastSyncedLocalMD5: md5, LastSyncedServerID: latestRemote.ID, LastSyncedSrvMD5: latestRemote.ContentHash,
		})
		_ = st.DeletePendingOpByKey("save", rom.ID, slot)
		return res
	}

	for _, ls := range localSaves {
		ledger, _ := st.GetSaveLedger(rom.ID, slot, ls.FileName)
		if latestRemote == nil {
			if IsEmptySaveFile(ls.Path) {
				log.Printf("sync save upload skipped rom=%d slot=%s file=%s: empty/uninitialized save (all 0x00/0xFF)", rom.ID, slot, ls.FileName)
				continue
			}
			shotPath := findSaveScreenshotPath(ls.Path, cfg.Paths.PlatformSaveStatesDir(lr.PlatformDir), lr.RomStem)
			saved, err := client.UploadSave(ctx, romm.UploadSaveParams{
				RomID: rom.ID, FilePath: ls.Path, FileName: ls.FileName, ScreenshotPath: shotPath,
				Emulator: emu, Core: core, Slot: slot, DeviceID: cfg.DeviceID, ContentHash: ls.MD5,
			})
			if err != nil {
				if romm.IsConflict(err) {
					srv := latestRemote
					if srv == nil {
						if refreshed, lerr := client.ListSaves(ctx, rom.ID, cfg.DeviceID); lerr == nil {
							for i := range refreshed {
								rs := &refreshed[i]
								if rs.SlotName() != "" && rs.SlotName() != slot {
									continue
								}
								if srv == nil || rs.UpdatedAt.After(srv.UpdatedAt) {
									cp := *rs
									srv = &cp
								}
							}
						}
					}
					if isNewestWins(cfg.SyncPolicy) {
						up, dl, rErr := resolveSaveByNewestWins(ctx, client, st, rom, lr, slot, core, emu, ls, srv, cfg)
						if rErr != nil {
							res.Errors = append(res.Errors, rErr.Error())
						} else {
							if up {
								res.Uploaded++
							}
							if dl {
								res.Downloaded++
							}
						}
						continue
					}
					c := SyncConflict{
						Kind: "save", RomID: rom.ID, RomName: rom.Name, PlatformDir: lr.PlatformDir,
						SlotKey: slot, FileName: ls.FileName, LocalPath: ls.Path,
						LocalMD5: ls.MD5, LocalSize: ls.Size, LocalModTime: ls.ModTime, LocalCore: core,
						Reason: "server has newer save (HTTP 409)",
					}
					if srv != nil {
						c.ServerID = srv.ID
						c.ServerMD5 = srv.ContentHash
						c.ServerSize = srv.FileSizeBytes
						c.ServerModTime = srv.UpdatedAt
					}
					res.Conflicts = append(res.Conflicts, c)
					continue
				}
				res.Errors = append(res.Errors, err.Error())
				continue
			}
			res.Uploaded++
			_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
				RomID: rom.ID, Slot: slot, FileName: ls.FileName, LocalPath: ls.Path,
				LastSyncedLocalMD5: ls.MD5, LastSyncedServerID: saved.ID, LastSyncedSrvMD5: saved.ContentHash,
			})
			_ = st.DeletePendingOpByKey("save", rom.ID, slot)
			continue
		}
		if ls.MD5 == latestRemote.ContentHash && latestRemote.ContentHash != "" {
			if latestRemote.Screenshot != nil {
				tp := ls.Path + ".png"
				needThumb := false
				if fi, err := os.Stat(tp); err != nil {
					needThumb = true
				} else if latestRemote.Screenshot.FileSizeBytes > 0 && fi.Size() != latestRemote.Screenshot.FileSizeBytes {
					needThumb = true
				}
				if needThumb {
					_ = client.DownloadSaveScreenshot(ctx, *latestRemote, tp)
				}
			}
			_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
				RomID: rom.ID, Slot: slot, FileName: ls.FileName, LocalPath: ls.Path,
				LastSyncedLocalMD5: ls.MD5, LastSyncedServerID: latestRemote.ID, LastSyncedSrvMD5: latestRemote.ContentHash,
			})
			_ = st.DeletePendingOpByKey("save", rom.ID, slot)
			continue
		}
		localChanged := ledger == nil || ls.MD5 != ledger.LastSyncedLocalMD5
		serverChanged := ledger == nil || (latestRemote.ContentHash != "" && latestRemote.ContentHash != ledger.LastSyncedSrvMD5) || latestRemote.ID != ledger.LastSyncedServerID
		if localChanged && serverChanged {
			if isNewestWins(cfg.SyncPolicy) {
				up, dl, rErr := resolveSaveByNewestWins(ctx, client, st, rom, lr, slot, core, emu, ls, latestRemote, cfg)
				if rErr != nil {
					res.Errors = append(res.Errors, rErr.Error())
				} else {
					if up {
						res.Uploaded++
					}
					if dl {
						res.Downloaded++
					}
				}
				continue
			}
			res.Conflicts = append(res.Conflicts, SyncConflict{
				Kind: "save", RomID: rom.ID, RomName: rom.Name, PlatformDir: lr.PlatformDir,
				SlotKey: slot, FileName: ls.FileName, LocalPath: ls.Path,
				LocalMD5: ls.MD5, LocalSize: ls.Size, LocalModTime: ls.ModTime, LocalCore: core,
				ServerID: latestRemote.ID, ServerMD5: latestRemote.ContentHash, ServerSize: latestRemote.FileSizeBytes,
				ServerModTime: latestRemote.UpdatedAt, Reason: "both local and server modified",
			})
		} else if localChanged {
			if IsEmptySaveFile(ls.Path) {
				log.Printf("sync save upload skipped rom=%d slot=%s file=%s: empty/uninitialized save (all 0x00/0xFF)", rom.ID, slot, ls.FileName)
				continue
			}
			shotPath := findSaveScreenshotPath(ls.Path, cfg.Paths.PlatformSaveStatesDir(lr.PlatformDir), lr.RomStem)
			saved, err := client.UploadSave(ctx, romm.UploadSaveParams{
				RomID: rom.ID, FilePath: ls.Path, FileName: ls.FileName, ScreenshotPath: shotPath,
				Emulator: emu, Core: core, Slot: slot, DeviceID: cfg.DeviceID, ContentHash: ls.MD5,
			})
			if err != nil {
				if romm.IsConflict(err) {
					if isNewestWins(cfg.SyncPolicy) {
						up, dl, rErr := resolveSaveByNewestWins(ctx, client, st, rom, lr, slot, core, emu, ls, latestRemote, cfg)
						if rErr != nil {
							res.Errors = append(res.Errors, rErr.Error())
						} else {
							if up {
								res.Uploaded++
							}
							if dl {
								res.Downloaded++
							}
						}
						continue
					}
					c := SyncConflict{
						Kind: "save", RomID: rom.ID, RomName: rom.Name, PlatformDir: lr.PlatformDir,
						SlotKey: slot, FileName: ls.FileName, LocalPath: ls.Path,
						LocalMD5: ls.MD5, LocalSize: ls.Size, LocalModTime: ls.ModTime, LocalCore: core,
						Reason: "server has newer save (HTTP 409)",
					}
					if latestRemote != nil {
						c.ServerID = latestRemote.ID
						c.ServerMD5 = latestRemote.ContentHash
						c.ServerSize = latestRemote.FileSizeBytes
						c.ServerModTime = latestRemote.UpdatedAt
					} else if refreshed, lerr := client.ListSaves(ctx, rom.ID, cfg.DeviceID); lerr == nil {
						for i := range refreshed {
							rs := &refreshed[i]
							if rs.SlotName() != "" && rs.SlotName() != slot {
								continue
							}
							if c.ServerID == 0 || rs.UpdatedAt.After(c.ServerModTime) {
								c.ServerID = rs.ID
								c.ServerMD5 = rs.ContentHash
								c.ServerSize = rs.FileSizeBytes
								c.ServerModTime = rs.UpdatedAt
							}
						}
					}
					res.Conflicts = append(res.Conflicts, c)
					continue
				}
				res.Errors = append(res.Errors, err.Error())
				continue
			}
			res.Uploaded++
			_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
				RomID: rom.ID, Slot: slot, FileName: ls.FileName, LocalPath: ls.Path,
				LastSyncedLocalMD5: ls.MD5, LastSyncedServerID: saved.ID, LastSyncedSrvMD5: saved.ContentHash,
			})
			_ = st.DeletePendingOpByKey("save", rom.ID, slot)
		} else if serverChanged {
			_, _ = rocknix.BackupFile(ls.Path, cfg.Paths.SaveBackupDir(lr.PlatformDir), cfg.BackupKeepCount)
			if _, err := client.DownloadSave(ctx, latestRemote.ID, cfg.DeviceID, "", ls.Path); err != nil {
				res.Errors = append(res.Errors, err.Error())
				continue
			}
			if latestRemote.Screenshot != nil {
				_ = client.DownloadSaveScreenshot(ctx, *latestRemote, ls.Path+".png")
			}
			newMD5, _ := MD5File(ls.Path)
			res.Downloaded++
			_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
				RomID: rom.ID, Slot: slot, FileName: ls.FileName, LocalPath: ls.Path,
				LastSyncedLocalMD5: newMD5, LastSyncedServerID: latestRemote.ID, LastSyncedSrvMD5: latestRemote.ContentHash,
			})
			_ = st.DeletePendingOpByKey("save", rom.ID, slot)
		}
	}
	return res
}

func ResolveSaveConflict(ctx context.Context, client *romm.Client, st *store.Store, c SyncConflict, choice ConflictChoice, cfg SaveSyncConfig) error {
	return ResolveSaveConflictWithOpts(ctx, client, st, c, choice, cfg, ConflictResolveOptions{})
}

func ResolveSaveConflictWithOpts(ctx context.Context, client *romm.Client, st *store.Store, c SyncConflict, choice ConflictChoice, cfg SaveSyncConfig, opts ConflictResolveOptions) error {
	switch choice {
	case ChoiceSkip:
		return nil
	case ChoiceKeepLocal:
		md5, err := MD5File(c.LocalPath)
		if err != nil {
			return err
		}
		saved, err := client.UploadSave(ctx, romm.UploadSaveParams{
			RomID: c.RomID, FilePath: c.LocalPath, FileName: c.FileName,
			Emulator: saveEmulatorForCore(c.LocalCore), Core: c.LocalCore, Slot: c.SlotKey,
			DeviceID: cfg.DeviceID, ContentHash: md5, Overwrite: true,
		})
		if err != nil {
			return err
		}
		_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
			RomID: c.RomID, Slot: c.SlotKey, FileName: c.FileName, LocalPath: c.LocalPath,
			LastSyncedLocalMD5: md5, LastSyncedServerID: saved.ID, LastSyncedSrvMD5: saved.ContentHash,
		})
		_ = st.DeletePendingOpByKey("save", c.RomID, c.SlotKey)
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "conflict-keep-local", RomID: c.RomID, RomName: c.RomName, Detail: c.FileName, OK: true})
		return nil
	case ChoiceUseServer:
		if c.ServerID <= 0 {
			return fmt.Errorf("missing server save ID for %s", c.FileName)
		}
		if _, err := rocknix.BackupFile(c.LocalPath, cfg.Paths.SaveBackupDir(c.PlatformDir), cfg.BackupKeepCount); err != nil {
			return err
		}
		if _, err := client.DownloadSave(ctx, c.ServerID, cfg.DeviceID, "", c.LocalPath); err != nil {
			return err
		}
		newMD5, _ := MD5File(c.LocalPath)
		_ = client.MarkSaveDownloaded(ctx, c.ServerID, cfg.DeviceID, newMD5)
		srvMD5 := c.ServerMD5
		if srvMD5 == "" {
			srvMD5 = newMD5
		}
		_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
			RomID: c.RomID, Slot: c.SlotKey, FileName: filepath.Base(c.LocalPath), LocalPath: c.LocalPath,
			LastSyncedLocalMD5: newMD5, LastSyncedServerID: c.ServerID, LastSyncedSrvMD5: srvMD5,
		})
		_ = st.DeletePendingOpByKey("save", c.RomID, c.SlotKey)
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "conflict-use-server", RomID: c.RomID, RomName: c.RomName, Detail: c.FileName, OK: true})
		return nil
	case ChoiceNewSlot:
		newSlot := SanitizeSlotName(opts.NewSlotName)
		if newSlot == "" || newSlot == c.SlotKey {
			newSlot = DefaultNewSlotName("offline")
		}
		md5, err := MD5File(c.LocalPath)
		if err != nil {
			return err
		}
		saved, err := client.UploadSave(ctx, romm.UploadSaveParams{
			RomID: c.RomID, FilePath: c.LocalPath, FileName: c.FileName,
			Emulator: saveEmulatorForCore(c.LocalCore), Core: c.LocalCore, Slot: newSlot,
			DeviceID: cfg.DeviceID, ContentHash: md5, Overwrite: false,
		})
		if err != nil {
			return err
		}
		if err := st.SetRomSaveSlot(c.RomID, newSlot); err != nil {
			return err
		}
		srvMD5 := saved.ContentHash
		if srvMD5 == "" {
			srvMD5 = md5
		}
		_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
			RomID: c.RomID, Slot: newSlot, FileName: c.FileName, LocalPath: c.LocalPath,
			LastSyncedLocalMD5: md5, LastSyncedServerID: saved.ID, LastSyncedSrvMD5: srvMD5,
		})
		_ = st.DeletePendingOpByKey("save", c.RomID, c.SlotKey)
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "conflict-new-slot", RomID: c.RomID, RomName: c.RomName, Detail: fmt.Sprintf("%s -> %s", c.SlotKey, newSlot), OK: true})
		return nil
	case ChoiceRemove:
		_ = st.DeletePendingOpByKey("save", c.RomID, c.SlotKey)
		detail := fmt.Sprintf("dismissed %s", c.SlotKey)
		if opts.DiscardLocal && c.LocalPath != "" {
			if _, err := rocknix.BackupFile(c.LocalPath, cfg.Paths.SaveBackupDir(c.PlatformDir), cfg.BackupKeepCount); err != nil {
				return err
			}
			if err := os.Remove(c.LocalPath); err != nil && !os.IsNotExist(err) {
				return err
			}
			_ = st.DeleteSaveLedger(c.RomID, c.SlotKey)
			detail = fmt.Sprintf("discarded local %s (backed up)", c.FileName)
		}
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "conflict-remove", RomID: c.RomID, RomName: c.RomName, Detail: detail, OK: true})
		return nil
	case ChoiceDeleteLocal:
		if c.LocalPath != "" {
			if _, err := rocknix.BackupFile(c.LocalPath, cfg.Paths.SaveBackupDir(c.PlatformDir), cfg.BackupKeepCount); err != nil {
				return err
			}
			if err := os.Remove(c.LocalPath); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		_ = st.DeleteSaveLedger(c.RomID, c.SlotKey)
		_ = st.DeletePendingOpByKey("save", c.RomID, c.SlotKey)
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "conflict-delete-local", RomID: c.RomID, RomName: c.RomName, Detail: c.FileName, OK: true})
		return nil
	case ChoiceDeleteServer:
		if c.ServerID <= 0 {
			return fmt.Errorf("missing server save ID for %s", c.FileName)
		}
		if err := client.DeleteSave(ctx, c.ServerID); err != nil {
			return err
		}
		_ = st.DeleteSaveLedger(c.RomID, c.SlotKey)
		_ = st.DeletePendingOpByKey("save", c.RomID, c.SlotKey)
		_ = st.AddHistory(store.SyncHistoryEntry{Kind: "save", Action: "conflict-delete-server", RomID: c.RomID, RomName: c.RomName, Detail: fmt.Sprintf("%s (#%d)", c.SlotKey, c.ServerID), OK: true})
		return nil
	}
	return nil
}
