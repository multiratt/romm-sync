package syncer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"romm-sync/internal/config"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

func TestBIOSCatalogCompareAndSelectiveSync(t *testing.T) {
	var mu sync.Mutex
	var uploadedFW []string
	matchBytes := []byte("MATCH_BIOS_1234")
	diffLocalBytes := []byte("LOCAL_BIOS_OLD")
	diffSrvBytes := []byte("SERVER_BIOS_NEW")
	srvOnlyBytes := []byte("SERVER_ONLY_BIOS")
	localOnlyBytes := []byte("LOCAL_ONLY_BIOS")

	matchCRC := crc32HexBytes(matchBytes)
	diffSrvCRC := crc32HexBytes(diffSrvBytes)
	srvOnlyCRC := crc32HexBytes(srvOnlyBytes)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/firmware", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.Firmware{
			{ID: 1, PlatformID: 1, FileName: "gb_bios.bin", FileSizeBytes: int64(len(matchBytes)), MD5Hash: md5Hex(matchBytes), CRCHash: matchCRC, IsVerified: true},
			{ID: 2, PlatformID: 1, FileName: "gba_bios.bin", FileSizeBytes: int64(len(diffSrvBytes)), MD5Hash: md5Hex(diffSrvBytes), CRCHash: diffSrvCRC, IsVerified: true},
			{ID: 3, PlatformID: 1, FileName: "gbc_bios.bin", FileSizeBytes: int64(len(srvOnlyBytes)), MD5Hash: md5Hex(srvOnlyBytes), CRCHash: srvOnlyCRC, IsVerified: true},
		})
	})
	mux.HandleFunc("GET /api/firmware/2/content/gba_bios.bin", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(diffSrvBytes)
	})
	mux.HandleFunc("GET /api/firmware/3/content/gbc_bios.bin", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(srvOnlyBytes)
	})
	mux.HandleFunc("POST /api/firmware", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		f, hdr, err := r.FormFile("files")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.ReadAll(f)
		_ = f.Close()
		mu.Lock()
		uploadedFW = append(uploadedFW, hdr.Filename)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode([]romm.Firmware{{ID: 4, PlatformID: 1, FileName: hdr.Filename}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	cfg.RomsDir = filepath.Join(tmp, "roms")
	_ = os.MkdirAll(cfg.BIOSDir, 0o755)
	_ = os.WriteFile(filepath.Join(cfg.BIOSDir, "gb_bios.bin"), matchBytes, 0o644)
	_ = os.WriteFile(filepath.Join(cfg.BIOSDir, "gba_bios.bin"), diffLocalBytes, 0o644)
	_ = os.WriteFile(filepath.Join(cfg.BIOSDir, "psx_local.bin"), localOnlyBytes, 0o644)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertPlatforms([]store.Platform{{ID: 1, Slug: "gba", Name: "GBA", RocknixDir: "gba"}})
	_ = st.UpsertRoms([]store.Rom{{ID: 10, PlatformID: 1, PlatformSlug: "gba", Name: "Test"}})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 10, PlatformDir: "gba", LocalPath: filepath.Join(cfg.RomsDir, "gba", "Test.gba"), RomStem: "Test"})

	client := romm.NewClient(srv.URL, false)
	mgr := NewManager(cfg, client, st)
	ctx := context.Background()

	cat, err := mgr.BuildBIOSCatalog(ctx, true)
	if err != nil {
		t.Fatalf("BuildBIOSCatalog: %v", err)
	}
	statusByName := map[string]BIOSStatus{}
	entryByName := map[string]BIOSEntry{}
	for _, e := range cat {
		statusByName[e.FileName] = e.Status
		entryByName[e.FileName] = e
	}
	if statusByName["gb_bios.bin"] != BIOSMatch {
		t.Fatalf("expected gb_bios.bin MATCH, got %s", statusByName["gb_bios.bin"])
	}
	if statusByName["gba_bios.bin"] != BIOSDiff {
		t.Fatalf("expected gba_bios.bin BIOS DIFF, got %s", statusByName["gba_bios.bin"])
	}
	if statusByName["gbc_bios.bin"] != BIOSServerOnly {
		t.Fatalf("expected gbc_bios.bin SERVER ONLY, got %s", statusByName["gbc_bios.bin"])
	}
	if statusByName["psx_local.bin"] != BIOSLocalOnly {
		t.Fatalf("expected psx_local.bin LOCAL ONLY, got %s", statusByName["psx_local.bin"])
	}

	// Pre-launch compatibility check no longer interrupts launch for BIOS/version diffs.
	if warn := mgr.CheckLaunchCompatibility(ctx, 10, nil, true); warn != nil {
		t.Fatalf("expected no blocking pre-launch warning for BIOS diff, got %+v", warn)
	}

	// SyncAllBIOSFromServer(overwriteDiff=false) only fetches SERVER ONLY (gbc_bios.bin).
	dl, skip, errs := mgr.SyncAllBIOSFromServer(ctx, false, nil)
	if dl != 1 || skip != 2 || len(errs) != 0 {
		t.Fatalf("unexpected SyncAll(false): dl=%d skip=%d errs=%v", dl, skip, errs)
	}

	// Selective sync of gba_bios.bin overwrites diff & keeps backup.
	if err := mgr.SyncSingleBIOSFromServer(ctx, entryByName["gba_bios.bin"]); err != nil {
		t.Fatalf("SyncSingleBIOSFromServer: %v", err)
	}
	gotGBA, _ := os.ReadFile(filepath.Join(cfg.BIOSDir, "gba_bios.bin"))
	if string(gotGBA) != string(diffSrvBytes) {
		t.Fatalf("expected gba_bios.bin updated to server bytes, got %q", string(gotGBA))
	}

	// Upload local-only BIOS.
	locEntry := entryByName["psx_local.bin"]
	locEntry.PlatformID = 1
	if err := mgr.UploadSingleBIOSToServer(ctx, locEntry); err != nil {
		t.Fatalf("UploadSingleBIOSToServer: %v", err)
	}
	mu.Lock()
	joined := strings.Join(uploadedFW, ",")
	mu.Unlock()
	if !strings.Contains(joined, "psx_local.bin") {
		t.Fatalf("expected psx_local.bin uploaded, got %q", joined)
	}

	// Labels compute & parse round-trip.
	labels := ComputeCompatLabels(cfg.BIOSDir, "mgba", "0.10-dev", "1.22.2", []rocknix.CoreFirmwareSpec{{Path: "gba_bios.bin"}})
	meta := ParseCompatLabels(labels)
	if meta.Core != "mgba" || meta.CoreVersion != "0.10-dev" || meta.RetroArchVersion != "1.22.2" || meta.BIOSCRCs["gba_bios.bin"] != diffSrvCRC {
		t.Fatalf("unexpected compat metadata round-trip: %+v (labels=%v)", meta, labels)
	}
}

func crc32HexBytes(b []byte) string {
	tmp := filepath.Join(os.TempDir(), "romm-crc-test.bin")
	_ = os.WriteFile(tmp, b, 0o644)
	defer os.Remove(tmp)
	c, _ := CRC32File(tmp)
	return c
}

func TestSyncSavesForRomIgnoresOtherSlots(t *testing.T) {
	var downloadedIDs []int
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/sync/negotiate", func(w http.ResponseWriter, r *http.Request) {
		id1, id2 := 1, 2
		sOther := "other-slot"
		sActive := "autosave"
		_ = json.NewEncoder(w).Encode(romm.SyncNegotiateResponse{
			SessionID: 1,
			Operations: []romm.SyncOperation{
				{Action: "download", RomID: 5, SaveID: &id1, FileName: "Game.srm", Slot: &sOther},
				{Action: "download", RomID: 5, SaveID: &id2, FileName: "Game.srm", Slot: &sActive},
			},
		})
	})
	mux.HandleFunc("POST /api/sync/sessions/1/complete", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/saves/1/content", func(w http.ResponseWriter, r *http.Request) {
		downloadedIDs = append(downloadedIDs, 1)
		_, _ = w.Write([]byte("WRONG_SLOT"))
	})
	mux.HandleFunc("GET /api/saves/2/content", func(w http.ResponseWriter, r *http.Request) {
		downloadedIDs = append(downloadedIDs, 2)
		_, _ = w.Write([]byte("ACTIVE_SLOT"))
	})
	mux.HandleFunc("POST /api/saves/2/downloaded", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	_ = os.MkdirAll(filepath.Join(cfg.RomsDir, "gb"), 0o755)
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	client := romm.NewClient(srv.URL, false)
	rom := store.Rom{ID: 5, Name: "Game"}
	lr := store.LocalRom{RomID: 5, PlatformDir: "gb", RomStem: "Game", SaveSlot: "autosave"}

	res := SyncSavesForRom(context.Background(), client, st, rom, lr, "mgba", SaveSyncConfig{
		DeviceID: "dev-1", DefaultSlot: "autosave", BackupKeepCount: 3, Paths: cfgPaths(cfg),
	})
	if res.Downloaded != 1 || len(downloadedIDs) != 1 || downloadedIDs[0] != 2 {
		t.Fatalf("expected only active slot save #2 downloaded, got ids=%v res=%+v", downloadedIDs, res)
	}
	got, _ := os.ReadFile(filepath.Join(cfg.RomsDir, "gb", "Game.srm"))
	if string(got) != "ACTIVE_SLOT" {
		t.Fatalf("expected ACTIVE_SLOT on disk, got %q", string(got))
	}
}

func TestConflictDeleteLocalAndDeleteServer(t *testing.T) {
	var deletedSaves, deletedStates []int
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/saves/delete", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Saves []int `json:"saves"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		deletedSaves = append(deletedSaves, body.Saves...)
		_ = json.NewEncoder(w).Encode(body.Saves)
	})
	mux.HandleFunc("POST /api/states/delete", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			States []int `json:"states"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		deletedStates = append(deletedStates, body.States...)
		_ = json.NewEncoder(w).Encode(body.States)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	_ = os.MkdirAll(filepath.Join(cfg.RomsDir, "gba"), 0o755)
	_ = os.MkdirAll(filepath.Join(cfg.SaveStatesDir, "gba"), 0o755)
	savePath := filepath.Join(cfg.RomsDir, "gba", "Game.srm")
	statePath := filepath.Join(cfg.SaveStatesDir, "gba", "Game.state")
	_ = os.WriteFile(savePath, []byte("SAV"), 0o644)
	_ = os.WriteFile(statePath, []byte("STA"), 0o644)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	client := romm.NewClient(srv.URL, false)
	mgr := NewManager(cfg, client, st)
	ctx := context.Background()

	cSave := SyncConflict{Kind: "save", RomID: 1, RomName: "Game", PlatformDir: "gba", SlotKey: "autosave", FileName: "Game.srm", LocalPath: savePath, ServerID: 11}
	cState := SyncConflict{Kind: "state", RomID: 1, RomName: "Game", PlatformDir: "gba", SlotKey: "slot0", FileName: "Game.state", LocalPath: statePath, ServerID: 22}

	if err := mgr.ResolveConflict(ctx, cSave, ChoiceDeleteLocal); err != nil {
		t.Fatalf("save ChoiceDeleteLocal: %v", err)
	}
	if _, err := os.Stat(savePath); !os.IsNotExist(err) {
		t.Fatal("expected local save removed")
	}
	if err := mgr.ResolveConflict(ctx, cSave, ChoiceDeleteServer); err != nil {
		t.Fatalf("save ChoiceDeleteServer: %v", err)
	}
	if len(deletedSaves) != 1 || deletedSaves[0] != 11 {
		t.Fatalf("expected server save #11 deleted, got %v", deletedSaves)
	}
	if err := mgr.ResolveConflict(ctx, cState, ChoiceDeleteLocal); err != nil {
		t.Fatalf("state ChoiceDeleteLocal: %v", err)
	}
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatal("expected local state removed")
	}
	if err := mgr.ResolveConflict(ctx, cState, ChoiceDeleteServer); err != nil {
		t.Fatalf("state ChoiceDeleteServer: %v", err)
	}
	if len(deletedStates) != 1 || deletedStates[0] != 22 {
		t.Fatalf("expected server state #22 deleted, got %v", deletedStates)
	}
}

func TestSmartBIOSSyncDecisionsAnd2Way(t *testing.T) {
	now := time.Now().UTC()
	older := now.Add(-2 * time.Hour)

	if got := DecideSmartBIOSSync(BIOSEntry{Status: BIOSServerOnly}, "2way"); got != "download" {
		t.Fatalf("SERVER ONLY -> %s", got)
	}
	if got := DecideSmartBIOSSync(BIOSEntry{Status: BIOSLocalOnly, IsKnownBIOS: true, PlatformID: 1}, "2way"); got != "upload" {
		t.Fatalf("LOCAL ONLY known -> %s", got)
	}
	if got := DecideSmartBIOSSync(BIOSEntry{Status: BIOSLocalOnly, IsKnownBIOS: false, PlatformID: 1}, "2way"); got != "none" {
		t.Fatalf("LOCAL ONLY unknown junk -> %s", got)
	}
	if got := DecideSmartBIOSSync(BIOSEntry{Status: BIOSLocalOnly, IsKnownBIOS: true, PlatformID: 1}, "download"); got != "none" {
		t.Fatalf("LOCAL ONLY download mode -> %s", got)
	}
	if got := DecideSmartBIOSSync(BIOSEntry{Status: BIOSDiff, LocalVerified: true, ServerVerified: false}, "2way"); got != "replace_server" {
		t.Fatalf("DIFF local verified -> %s", got)
	}
	if got := DecideSmartBIOSSync(BIOSEntry{Status: BIOSDiff, LocalVerified: false, ServerVerified: true}, "2way"); got != "download" {
		t.Fatalf("DIFF server verified -> %s", got)
	}
	if got := DecideSmartBIOSSync(BIOSEntry{Status: BIOSDiff, LocalModTime: now, ServerUpdatedAt: older}, "2way"); got != "replace_server" {
		t.Fatalf("DIFF local newer -> %s", got)
	}
	if got := DecideSmartBIOSSync(BIOSEntry{Status: BIOSDiff, LocalModTime: older, ServerUpdatedAt: now}, "2way"); got != "download" {
		t.Fatalf("DIFF server newer -> %s", got)
	}
	if got := DecideSmartBIOSSync(BIOSEntry{Status: BIOSServerOnly}, "off"); got != "none" {
		t.Fatalf("off mode -> %s", got)
	}

	// End-to-end SmartSyncAllBIOS: auto-uploads known gba_bios.bin when server has none,
	// ignores unknown junk.rom and Glide64mk2.ini.
	var uploaded []string
	var deleted []int
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/firmware", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.Firmware{})
	})
	mux.HandleFunc("POST /api/firmware", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		_, hdr, err := r.FormFile("files")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		uploaded = append(uploaded, hdr.Filename)
		_ = json.NewEncoder(w).Encode([]romm.Firmware{{ID: 10, PlatformID: 3, FileName: hdr.Filename}})
	})
	mux.HandleFunc("POST /api/firmware/delete", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Firmware []int `json:"firmware"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		deleted = append(deleted, body.Firmware...)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	_ = os.MkdirAll(cfg.BIOSDir, 0o755)
	_ = os.WriteFile(filepath.Join(cfg.BIOSDir, "gba_bios.bin"), []byte("OFFICIAL_GBA_STUB"), 0o644)
	_ = os.WriteFile(filepath.Join(cfg.BIOSDir, "Glide64mk2.ini"), []byte("cfg=1"), 0o644)
	_ = os.WriteFile(filepath.Join(cfg.BIOSDir, "unknown_junk.rom"), []byte("junk"), 0o644)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Platform exists in catalog even with NO downloaded GBA ROM!
	_ = st.UpsertPlatforms([]store.Platform{{ID: 3, Slug: "gba", Name: "Game Boy Advance", RocknixDir: "gba"}})

	client := romm.NewClient(srv.URL, false)
	mgr := NewManager(cfg, client, st)
	dl, up, _, errs := mgr.SmartSyncAllBIOS(context.Background(), "2way", nil)
	if len(errs) != 0 || dl != 0 || up != 1 {
		t.Fatalf("expected dl=0 up=1 errs=0, got dl=%d up=%d errs=%v", dl, up, errs)
	}
	if len(uploaded) != 1 || uploaded[0] != "gba_bios.bin" {
		t.Fatalf("expected only gba_bios.bin uploaded, got %v", uploaded)
	}
	if len(deleted) != 0 {
		t.Fatalf("unexpected deletes: %v", deleted)
	}
}

func TestDeviceLabelsHLEAnd403ShortCircuit(t *testing.T) {
	if got := FormatDeviceLabel("Handheld A", "ROCKNIX", "romm-rocknix"); got != "Handheld A" {
		t.Fatalf("expected Handheld A, got %q", got)
	}
	if got := FormatDeviceLabel("Handheld B", "ROCKNIX", "romm-rocknix"); got != "Handheld B" {
		t.Fatalf("expected Handheld B, got %q", got)
	}
	if got := FormatDeviceLabel("Chrome on Windows", "Web", "web"); got != "Web (Chrome)" {
		t.Fatalf("expected Web (Chrome), got %q", got)
	}

	tmp := t.TempDir()
	biosDir := filepath.Join(tmp, "bios")
	_ = os.MkdirAll(biosDir, 0o755)
	_ = os.WriteFile(filepath.Join(biosDir, "gba_bios.bin"), []byte("OFFICIAL"), 0o644)

	// forceNoBIOS must emit dev: + bios:none even if gba_bios.bin exists on disk.
	labels := ComputeCompatLabelsWithOpts(biosDir, "mgba", "0.10-dev", "1.22.2", "Handheld A", true, []rocknix.CoreFirmwareSpec{{Path: "gba_bios.bin"}})
	meta := ParseCompatLabels(labels)
	if !meta.NoBIOS || len(meta.BIOSCRCs) != 0 || meta.DeviceName != "Handheld A" {
		t.Fatalf("unexpected forceNoBIOS labels: %+v (%v)", meta, labels)
	}

	// resolveInitialBIOSMode honors explicit force modes and prefers official in auto mode.
	stHLE := &StateEntry{ServerRaw: &romm.StateSchema{Labels: []string{"bios:none"}}}
	if got := resolveInitialBIOSMode("mgba", stHLE, biosDir, "auto"); got != "hle" {
		t.Fatalf("auto: expected hle for bios:none state, got %q", got)
	}
	if got := resolveInitialBIOSMode("mgba", stHLE, biosDir, "official"); got != "official" {
		t.Fatalf("force official: expected official even on bios:none state, got %q", got)
	}
	stOff := &StateEntry{ServerRaw: &romm.StateSchema{Labels: []string{"bios:gba_bios.bin=12345678"}}}
	if got := resolveInitialBIOSMode("mgba", stOff, biosDir, "auto"); got != "official" {
		t.Fatalf("auto: expected official when referenced BIOS exists, got %q", got)
	}
	if got := resolveInitialBIOSMode("mgba", stOff, biosDir, "hle"); got != "hle" {
		t.Fatalf("force hle: expected hle even on official state, got %q", got)
	}
	if got := resolveInitialBIOSMode("mgba", nil, biosDir, "auto"); got != "official" {
		t.Fatalf("auto: expected official when local gba_bios.bin exists, got %q", got)
	}
	if got := resolveInitialBIOSMode("mgba", nil, t.TempDir(), "auto"); got != "hle" {
		t.Fatalf("auto: expected hle fallback when no local BIOS exists, got %q", got)
	}

	// HTTP 403 on BIOS upload must short-circuit silently after 1 attempt.
	var uploadCalls int
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/firmware", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.Firmware{})
	})
	mux.HandleFunc("POST /api/firmware", func(w http.ResponseWriter, r *http.Request) {
		uploadCalls++
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"detail":"Forbidden"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	_ = os.WriteFile(filepath.Join(biosDir, "scph5501.bin"), []byte("PSX"), 0o644)
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.BIOSDir = biosDir
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertPlatforms([]store.Platform{
		{ID: 1, Slug: "gba", Name: "GBA", RocknixDir: "gba"},
		{ID: 2, Slug: "psx", Name: "PSX", RocknixDir: "psx"},
	})
	mgr := NewManager(cfg, romm.NewClient(srv.URL, false), st)
	_, up, _, errs := mgr.SmartSyncAllBIOS(context.Background(), "2way", nil)
	if uploadCalls != 1 || up != 0 || len(errs) != 0 {
		t.Fatalf("expected 403 short-circuit after 1 call with 0 errs, got calls=%d up=%d errs=%v", uploadCalls, up, errs)
	}
}
