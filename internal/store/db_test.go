package store

import (
	"path/filepath"
	"testing"
)

func TestStoreCRUDAndPendingQueue(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "romm-sync.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	// Verify DELETE journal mode (critical for exFAT SD cards)
	var mode string
	if err := st.db.QueryRow("PRAGMA journal_mode;").Scan(&mode); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	if mode != "delete" {
		t.Fatalf("expected journal_mode=delete, got %q", mode)
	}

	if err := st.UpsertPlatforms([]Platform{
		{ID: 1, Slug: "gba", FSSlug: "gba", Name: "Game Boy Advance", RocknixDir: "gba", RomCount: 10},
		{ID: 2, Slug: "snes", FSSlug: "snes", Name: "SNES", RocknixDir: "snes", RomCount: 5},
	}); err != nil {
		t.Fatalf("UpsertPlatforms: %v", err)
	}

	if err := st.UpsertRoms([]Rom{
		{
			ID:           100,
			PlatformID:   1,
			PlatformSlug: "gba",
			Name:         "Pokemon Emerald",
			FSName:       "Pokemon Emerald.zip",
			FSNameNoExt:  "Pokemon Emerald",
			FSSizeBytes:  16777216,
			Files:        []RomFileInfo{{ID: 10, FileName: "Pokemon Emerald.zip", FileSizeBytes: 16777216}},
		},
		{
			ID:           101,
			PlatformID:   1,
			PlatformSlug: "gba",
			Name:         "Metroid Fusion",
			FSName:       "Metroid Fusion.gba",
			FSNameNoExt:  "Metroid Fusion",
			FSSizeBytes:  8388608,
		},
	}); err != nil {
		t.Fatalf("UpsertRoms: %v", err)
	}

	if err := st.UpsertLocalRom(LocalRom{
		RomID:       100,
		PlatformDir: "gba",
		LocalPath:   "/storage/roms/gba/Pokemon Emerald.gba",
		RomStem:     "Pokemon Emerald",
	}); err != nil {
		t.Fatalf("UpsertLocalRom: %v", err)
	}

	plats, err := st.ListPlatforms()
	if err != nil {
		t.Fatalf("ListPlatforms: %v", err)
	}
	if len(plats) != 2 || plats[0].LocalCount != 1 {
		t.Fatalf("unexpected platforms: %+v", plats)
	}

	roms, err := st.ListRoms(RomFilter{PlatformID: 1, DownloadedOnly: true})
	if err != nil {
		t.Fatalf("ListRoms downloaded: %v", err)
	}
	if len(roms) != 1 || roms[0].ID != 100 || !roms[0].IsLocal {
		t.Fatalf("unexpected downloaded roms: %+v", roms)
	}

	// Pending ops upsert deduplication
	if err := st.UpsertPendingOp(PendingOp{
		Kind: "state", RomID: 100, PlatformDir: "gba", SlotKey: "auto",
		LocalPath: "/states/gba/Pokemon Emerald.state.auto", Core: "mgba", FileMD5: "aaa",
	}); err != nil {
		t.Fatalf("UpsertPendingOp 1: %v", err)
	}
	if err := st.UpsertPendingOp(PendingOp{
		Kind: "state", RomID: 100, PlatformDir: "gba", SlotKey: "auto",
		LocalPath: "/states/gba/Pokemon Emerald.state.auto", Core: "mgba", FileMD5: "bbb",
	}); err != nil {
		t.Fatalf("UpsertPendingOp 2: %v", err)
	}
	ops, err := st.ListPendingOps()
	if err != nil {
		t.Fatalf("ListPendingOps: %v", err)
	}
	if len(ops) != 1 || ops[0].FileMD5 != "bbb" {
		t.Fatalf("expected deduplicated pending op with md5 bbb, got %+v", ops)
	}

	// Ledgers
	if err := st.UpsertSaveLedger(SaveLedgerEntry{
		RomID: 100, Slot: "autosave", FileName: "Pokemon Emerald.srm",
		LastSyncedLocalMD5: "s1", LastSyncedServerID: 42, LastSyncedSrvMD5: "s1",
	}); err != nil {
		t.Fatalf("UpsertSaveLedger: %v", err)
	}
	sl, err := st.GetSaveLedger(100, "autosave", "Pokemon Emerald.srm")
	if err != nil || sl == nil || sl.LastSyncedServerID != 42 {
		t.Fatalf("GetSaveLedger: %+v err=%v", sl, err)
	}

	if err := st.UpsertStateLedger(StateLedgerEntry{
		RomID: 100, SlotKey: "auto", FileName: "Pokemon Emerald.state.auto",
		Core: "mgba", LastSyncedLocalMD5: "st1", LastSyncedServerID: 77, LastSyncedSrvMD5: "st1",
	}); err != nil {
		t.Fatalf("UpsertStateLedger: %v", err)
	}
	stl, err := st.GetStateLedger(100, "auto")
	if err != nil || stl == nil || stl.LastSyncedServerID != 77 {
		t.Fatalf("GetStateLedger: %+v err=%v", stl, err)
	}

	// History
	if err := st.AddHistory(SyncHistoryEntry{Kind: "state", Action: "upload", RomID: 100, RomName: "Pokemon Emerald", Detail: "auto", OK: true}); err != nil {
		t.Fatalf("AddHistory: %v", err)
	}
	hist, err := st.ListHistory(10)
	if err != nil || len(hist) != 1 || !hist[0].OK {
		t.Fatalf("ListHistory: %+v err=%v", hist, err)
	}

	// Delete local ROM
	if err := st.DeleteLocalRom(100); err != nil {
		t.Fatalf("DeleteLocalRom: %v", err)
	}
	cnt, err := st.CountLocalRoms()
	if err != nil || cnt != 0 {
		t.Fatalf("expected 0 local roms, got %d (err=%v)", cnt, err)
	}

	// Universal search by platform name matches both GBA ROMs (100 and 101).
	hits, err := st.ListRoms(RomFilter{Search: "game boy advance"})
	if err != nil || len(hits) != 2 {
		t.Fatalf("expected universal platform search to match 2 GBA roms, got %+v err=%v", hits, err)
	}
}
