package syncer

import (
	"testing"

	"romm-sync/internal/store"
)

func TestShouldSkipIdenticalSaveUpload(t *testing.T) {
	strPtr := func(v string) *string { return &v }
	intPtr := func(v int) *int { return &v }

	ledger := &store.SaveLedgerEntry{
		RomID:              414,
		Slot:               "autosave",
		FileName:           "game.srm",
		LastSyncedLocalMD5: "acc4ec57cffc00ba5914185c010b49c7",
		LastSyncedServerID: 114,
		LastSyncedSrvMD5:   "acc4ec57cffc00ba5914185c010b49c7",
	}

	if skip, _ := shouldSkipIdenticalSaveUpload("acc4ec57cffc00ba5914185c010b49c7", strPtr("ACC4EC57CFFC00BA5914185C010B49C7"), intPtr(114), nil, false); !skip {
		t.Fatal("expected skip when server hash matches local MD5")
	}
	if skip, _ := shouldSkipIdenticalSaveUpload("acc4ec57cffc00ba5914185c010b49c7", nil, intPtr(114), ledger, false); !skip {
		t.Fatal("expected skip when ledger matches save id and MD5s")
	}
	if skip, _ := shouldSkipIdenticalSaveUpload("acc4ec57cffc00ba5914185c010b49c7", nil, nil, ledger, false); !skip {
		t.Fatal("expected skip when ledger matches local/server MD5 and op SaveID is nil")
	}
	if skip, _ := shouldSkipIdenticalSaveUpload("acc4ec57cffc00ba5914185c010b49c7", strPtr("d8f29ffd55cb1e4f77987a1e07472d66"), intPtr(55), ledger, true); !skip {
		t.Fatal("expected skip for rom=414 loop when same slot+ext had identical no_op and ledger matches")
	}
	if skip, _ := shouldSkipIdenticalSaveUpload("deadbeef000000000000000000000000", nil, intPtr(114), ledger, true); skip {
		t.Fatal("must not skip when local MD5 changed")
	}
	if skip, _ := shouldSkipIdenticalSaveUpload("acc4ec57cffc00ba5914185c010b49c7", strPtr("cafebabe"), intPtr(114), ledger, false); skip {
		t.Fatal("must not skip when server content hash differs and no identical no_op")
	}
	if skip, _ := shouldSkipIdenticalSaveUpload("acc4ec57cffc00ba5914185c010b49c7", nil, intPtr(55), ledger, false); skip {
		t.Fatal("must not skip when op SaveID points to a different server save and no identical no_op")
	}
}
