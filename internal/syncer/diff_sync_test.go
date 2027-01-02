package syncer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"romm-sync/internal/config"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

func TestCheckOnlineTransitionOnlyAfterInitialProbe(t *testing.T) {
	var online atomic.Bool
	online.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/heartbeat" {
			if !online.Load() {
				http.Error(w, "down", http.StatusServiceUnavailable)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"SYSTEM": map[string]any{"VERSION": "5.0.0"}})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c := romm.NewClient(srv.URL, false)
	c.SetBearerToken("tok")
	mgr := NewManager(cfg, c, st)
	ctx := context.Background()

	// Cold-start first probe must NOT report transitioned=true.
	on, tr := mgr.CheckOnline(ctx)
	if !on || tr {
		t.Fatalf("first CheckOnline expected (true, false), got (%v, %v)", on, tr)
	}

	// Simulate disconnect then reconnect.
	online.Store(false)
	mgr.mu.Lock()
	mgr.lastOnlineAt = time.Time{}
	mgr.mu.Unlock()
	on, tr = mgr.CheckOnline(ctx)
	if on || tr {
		t.Fatalf("offline CheckOnline expected (false, false), got (%v, %v)", on, tr)
	}

	online.Store(true)
	on, tr = mgr.CheckOnline(ctx)
	if !on || !tr {
		t.Fatalf("reconnect CheckOnline expected (true, true), got (%v, %v)", on, tr)
	}
}

func TestSyncAllDiffSkipsUnchangedRoms(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "states")
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	cfg.SyncMode = "diff"
	cfg.SyncStates = true
	cfg.Token = "tok"

	gbaDir := filepath.Join(cfg.RomsDir, "gba")
	stDir := filepath.Join(cfg.SaveStatesDir, "gba")
	_ = os.MkdirAll(gbaDir, 0o755)
	_ = os.MkdirAll(stDir, 0o755)

	rom1Save := filepath.Join(gbaDir, "GameOne.srm")
	rom2Save := filepath.Join(gbaDir, "GameTwo.srm")
	rom1State := filepath.Join(stDir, "GameOne.state.auto")
	rom2State := filepath.Join(stDir, "GameTwo.state.auto")

	s1Data := []byte("SAVE_ONE_IDENTICAL")
	s2Old := []byte("SAVE_TWO_OLD")
	s2New := []byte("SAVE_TWO_NEW_CHANGED")
	st1Data := []byte("STATE_ONE_IDENTICAL")
	st2Old := []byte("STATE_TWO_OLD")
	st2New := []byte("STATE_TWO_NEW_CHANGED")

	_ = os.WriteFile(rom1Save, s1Data, 0o644)
	_ = os.WriteFile(rom2Save, s2New, 0o644)
	_ = os.WriteFile(rom1State, st1Data, 0o644)
	_ = os.WriteFile(rom2State, st2New, 0o644)

	now := time.Now().UTC().Truncate(time.Second)
	slot := "autosave"
	core := "mgba"

	var mu sync.Mutex
	negotiatedRomIDs := []int{}
	perRomStateCalls := []string{}
	failBulkSaves := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/sync/negotiate":
			var p romm.SyncNegotiatePayload
			_ = json.NewDecoder(r.Body).Decode(&p)
			negotiatedRomIDs = append(negotiatedRomIDs, p.RomIDs...)
			_ = json.NewEncoder(w).Encode(romm.SyncNegotiateResponse{SessionID: 1, Operations: []romm.SyncOperation{}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/saves":
			if r.URL.Query().Get("rom_id") == "" && failBulkSaves {
				http.Error(w, "unsupported", http.StatusInternalServerError)
				return
			}
			saves := []romm.SaveSchema{
				{ID: 101, RomID: 1, FileName: "GameOne.srm", Slot: &slot, ContentHash: md5Hex(s1Data), UpdatedAt: now},
				{ID: 102, RomID: 2, FileName: "GameTwo.srm", Slot: &slot, ContentHash: md5Hex(s2Old), UpdatedAt: now},
			}
			_ = json.NewEncoder(w).Encode(saves)
		case r.Method == http.MethodPost && r.URL.Path == "/api/saves":
			_ = json.NewEncoder(w).Encode(romm.SaveSchema{ID: 102, RomID: 2, FileName: "GameTwo.srm", Slot: &slot, ContentHash: md5Hex(s2New), UpdatedAt: now.Add(time.Second)})
		case r.Method == http.MethodGet && r.URL.Path == "/api/states":
			if rid := r.URL.Query().Get("rom_id"); rid != "" {
				perRomStateCalls = append(perRomStateCalls, rid)
			}
			states := []romm.StateSchema{
				{ID: 201, RomID: 1, FileName: "GameOne.state.auto", Core: &core, Emulator: "retroarch", ContentHash: md5Hex(st1Data), UpdatedAt: now},
				{ID: 202, RomID: 2, FileName: "GameTwo.state.auto", Core: &core, Emulator: "retroarch", ContentHash: md5Hex(st2Old), UpdatedAt: now},
			}
			_ = json.NewEncoder(w).Encode(states)
		case strings.HasPrefix(r.URL.Path, "/api/states/"):
			_ = json.NewEncoder(w).Encode(romm.StateSchema{ID: 202, RomID: 2, FileName: "GameTwo.state.auto", Core: &core, Emulator: "retroarch", ContentHash: md5Hex(st2New), UpdatedAt: now.Add(time.Second)})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		}
	}))
	defer srv.Close()

	cfg.ServerURL = srv.URL
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertPlatforms([]store.Platform{{ID: 1, Slug: "gba", FSSlug: "gba", Name: "GBA", RocknixDir: "gba"}})
	_ = st.UpsertRoms([]store.Rom{
		{ID: 1, PlatformID: 1, PlatformSlug: "gba", Name: "Game One", FSName: "GameOne.gba", FSNameNoExt: "GameOne"},
		{ID: 2, PlatformID: 1, PlatformSlug: "gba", Name: "Game Two", FSName: "GameTwo.gba", FSNameNoExt: "GameTwo"},
	})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 1, PlatformDir: "gba", LocalPath: filepath.Join(gbaDir, "GameOne.gba"), RomStem: "GameOne", CoreOverride: "mgba", SaveSlot: "autosave"})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 2, PlatformDir: "gba", LocalPath: filepath.Join(gbaDir, "GameTwo.gba"), RomStem: "GameTwo", CoreOverride: "mgba", SaveSlot: "autosave"})
	_ = st.UpsertSaveLedger(store.SaveLedgerEntry{RomID: 1, Slot: "autosave", FileName: "GameOne.srm", LastSyncedLocalMD5: md5Hex(s1Data), LastSyncedServerID: 101, LastSyncedSrvMD5: md5Hex(s1Data)})
	_ = st.UpsertStateLedger(store.StateLedgerEntry{RomID: 1, SlotKey: "auto", FileName: "GameOne.state.auto", LastSyncedLocalMD5: md5Hex(st1Data), LastSyncedServerID: 201, LastSyncedSrvMD5: md5Hex(st1Data), ServerUpdatedAt: now.Format(time.RFC3339)})
	_ = st.UpsertSaveLedger(store.SaveLedgerEntry{RomID: 2, Slot: "autosave", FileName: "GameTwo.srm", LastSyncedLocalMD5: md5Hex(s2Old), LastSyncedServerID: 102, LastSyncedSrvMD5: md5Hex(s2Old)})
	_ = st.UpsertStateLedger(store.StateLedgerEntry{RomID: 2, SlotKey: "auto", FileName: "GameTwo.state.auto", LastSyncedLocalMD5: md5Hex(st2Old), LastSyncedServerID: 202, LastSyncedSrvMD5: md5Hex(st2Old), ServerUpdatedAt: now.Format(time.RFC3339)})

	client := romm.NewClient(srv.URL, false)
	client.SetBearerToken("tok")
	mgr := NewManager(cfg, client, st)
	ctx := context.Background()

	// 1. Diff mode: ROM 1 must be completely skipped (0 negotiate, 0 per-ROM state calls); ROM 2 must sync.
	_ = mgr.SyncAll(ctx, nil)
	mu.Lock()
	neg1 := append([]int(nil), negotiatedRomIDs...)
	stCalls1 := append([]string(nil), perRomStateCalls...)
	negotiatedRomIDs = nil
	perRomStateCalls = nil
	mu.Unlock()
	if len(neg1) != 1 || neg1[0] != 2 {
		t.Fatalf("diff mode expected negotiate only for rom 2, got %v", neg1)
	}
	if len(stCalls1) != 0 {
		t.Fatalf("diff mode expected 0 per-ROM state calls (reused bulk), got %v", stCalls1)
	}

	// 2. Full mode: must hit BOTH ROMs.
	_ = mgr.SyncAllWithOpts(ctx, true, nil)
	mu.Lock()
	negFull := append([]int(nil), negotiatedRomIDs...)
	negotiatedRomIDs = nil
	perRomStateCalls = nil
	mu.Unlock()
	if len(negFull) != 2 {
		t.Fatalf("full mode expected negotiate for both ROMs, got %v", negFull)
	}

	// 3. Bulk failure fallback: must fall back safely and negotiate both ROMs.
	mu.Lock()
	failBulkSaves = true
	mu.Unlock()
	_ = mgr.SyncAllWithOpts(ctx, false, nil)
	mu.Lock()
	negFallback := append([]int(nil), negotiatedRomIDs...)
	mu.Unlock()
	if len(negFallback) != 2 {
		t.Fatalf("bulk failure fallback expected negotiate for both ROMs, got %v", negFallback)
	}
}

func TestRefreshCatalogDiffSkipsUnchangedPlatform(t *testing.T) {
	var mu sync.Mutex
	plat1Updated := "2026-12-01T00:00:00Z"
	plat2Updated := "2026-12-01T00:00:00Z"
	plat2Count := 1
	fetchedFull := map[int]int{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/platforms":
			_ = json.NewEncoder(w).Encode([]romm.Platform{
				{ID: 1, Slug: "gba", FSSlug: "gba", Name: "GBA", RomCount: 1, UpdatedAt: plat1Updated},
				{ID: 2, Slug: "snes", FSSlug: "snes", Name: "SNES", RomCount: plat2Count, UpdatedAt: plat2Updated},
			})
		case "/api/roms":
			pid := r.URL.Query().Get("platform_ids")
			if pid == "1" {
				fetchedFull[1]++
				_ = json.NewEncoder(w).Encode(romm.PaginatedRoms{
					Total: 1,
					Items: []romm.Rom{{ID: 10, PlatformID: 1, PlatformSlug: "gba", Name: "GBA Game", FSName: "gba.gba", FSNameNoExt: "gba", UpdatedAt: plat1Updated}},
				})
			} else {
				fetchedFull[2]++
				items := []romm.Rom{{ID: 20, PlatformID: 2, PlatformSlug: "snes", Name: "SNES Game", FSName: "snes.sfc", FSNameNoExt: "snes", UpdatedAt: plat2Updated}}
				if plat2Count > 1 {
					items = append(items, romm.Rom{ID: 21, PlatformID: 2, PlatformSlug: "snes", Name: "SNES Game 2", FSName: "snes2.sfc", FSNameNoExt: "snes2", UpdatedAt: plat2Updated})
				}
				_ = json.NewEncoder(w).Encode(romm.PaginatedRoms{Total: plat2Count, Items: items})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	cfg.SyncMode = "diff"
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	client := romm.NewClient(srv.URL, false)
	client.SetBearerToken("tok")
	mgr := NewManager(cfg, client, st)
	ctx := context.Background()

	// 1. Initial sync fetches both platforms.
	if err := mgr.RefreshCatalog(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if fetchedFull[1] != 1 || fetchedFull[2] != 1 {
		t.Fatalf("initial sync expected both platforms fetched once, got %v", fetchedFull)
	}

	// 2. Second diff sync with NO changes skips both platforms completely.
	if err := mgr.RefreshCatalog(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if fetchedFull[1] != 1 || fetchedFull[2] != 1 {
		t.Fatalf("unchanged diff sync should skip both platforms, got %v", fetchedFull)
	}

	// 3. Change only platform 2 -> only platform 2 is fetched.
	mu.Lock()
	plat2Count = 2
	plat2Updated = "2026-12-02T00:00:00Z"
	mu.Unlock()
	if err := mgr.RefreshCatalog(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if fetchedFull[1] != 1 || fetchedFull[2] != 2 {
		t.Fatalf("changed diff sync should fetch only platform 2, got %v", fetchedFull)
	}

	// 4. Full refresh fetches both platforms again.
	if err := mgr.RefreshCatalogWithOpts(ctx, true, nil); err != nil {
		t.Fatal(err)
	}
	if fetchedFull[1] != 2 || fetchedFull[2] != 3 {
		t.Fatalf("forceFull should fetch both platforms, got %v", fetchedFull)
	}
}

func TestBackupRetentionClampAndSyncPendingQueue(t *testing.T) {
	tmp := t.TempDir()
	// Verify default BackupKeepCount=3 and normalization clamps strictly to {1, 3, 5}.
	def := config.Default(tmp)
	if def.BackupKeepCount != 3 {
		t.Fatalf("expected default BackupKeepCount=3, got %d", def.BackupKeepCount)
	}
	cases := map[int]int{0: 3, -2: 3, 1: 1, 2: 3, 3: 3, 4: 5, 5: 5, 10: 5, 15: 5}
	for raw, want := range cases {
		c := config.Default(tmp)
		c.BackupKeepCount = raw
		if err := c.Save(); err != nil {
			t.Fatalf("save %d: %v", raw, err)
		}
		loaded, err := config.Load(tmp)
		if err != nil {
			t.Fatalf("load %d: %v", raw, err)
		}
		if loaded.BackupKeepCount != want {
			t.Fatalf("BackupKeepCount %d normalized to %d, want %d", raw, loaded.BackupKeepCount, want)
		}
	}

	// Verify ListPlatforms PendingCount per platform + SyncPendingQueue flushes only queued ROMs.
	gbaDir := filepath.Join(tmp, "roms", "gba")
	snesDir := filepath.Join(tmp, "roms", "snes")
	_ = os.MkdirAll(gbaDir, 0o755)
	_ = os.MkdirAll(snesDir, 0o755)
	s1Path := filepath.Join(gbaDir, "G1.srm")
	_ = os.WriteFile(s1Path, []byte("SAVE_G1_REAL_DATA"), 0o644)

	var mu sync.Mutex
	online := false
	negotiated := []int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/api/heartbeat":
			if !online {
				http.Error(w, "offline", http.StatusServiceUnavailable)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"SYSTEM": map[string]any{"VERSION": "5.0.0"}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/sync/negotiate":
			var p romm.SyncNegotiatePayload
			_ = json.NewDecoder(r.Body).Decode(&p)
			negotiated = append(negotiated, p.RomIDs...)
			_ = json.NewEncoder(w).Encode(romm.SyncNegotiateResponse{SessionID: 1, Operations: []romm.SyncOperation{}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/saves":
			_ = json.NewEncoder(w).Encode([]romm.SaveSchema{})
		case r.Method == http.MethodGet && r.URL.Path == "/api/states":
			_ = json.NewEncoder(w).Encode([]romm.StateSchema{})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		}
	}))
	defer srv.Close()

	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "states")
	cfg.BIOSDir = filepath.Join(tmp, "bios")
	cfg.SyncStates = false
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertPlatforms([]store.Platform{
		{ID: 1, Slug: "gba", FSSlug: "gba", Name: "GBA", RocknixDir: "gba", RomCount: 1},
		{ID: 2, Slug: "snes", FSSlug: "snes", Name: "SNES", RocknixDir: "snes", RomCount: 1},
	})
	_ = st.UpsertRoms([]store.Rom{
		{ID: 10, PlatformID: 1, PlatformSlug: "gba", Name: "G1", FSName: "G1.gba", FSNameNoExt: "G1"},
		{ID: 20, PlatformID: 2, PlatformSlug: "snes", Name: "S1", FSName: "S1.sfc", FSNameNoExt: "S1"},
	})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 10, PlatformDir: "gba", LocalPath: filepath.Join(gbaDir, "G1.gba"), RomStem: "G1", SaveSlot: "autosave"})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 20, PlatformDir: "snes", LocalPath: filepath.Join(snesDir, "S1.sfc"), RomStem: "S1", SaveSlot: "autosave"})
	_ = st.UpsertPendingOp(store.PendingOp{Kind: "save", RomID: 10, PlatformDir: "gba", SlotKey: "autosave", LocalPath: s1Path})

	plats, err := st.ListPlatforms()
	if err != nil {
		t.Fatal(err)
	}
	if len(plats) != 2 || plats[0].PendingCount != 1 || plats[1].PendingCount != 0 {
		t.Fatalf("expected GBA pending=1 SNES pending=0, got %+v", plats)
	}

	c := romm.NewClient(srv.URL, false)
	c.SetBearerToken("tok")
	mgr := NewManager(cfg, c, st)
	ctx := context.Background()

	// Offline: SyncPendingQueue leaves queue untouched.
	_ = mgr.SyncPendingQueue(ctx)
	if cnt, _ := st.CountPendingOps(); cnt != 1 {
		t.Fatalf("expected pending op kept while offline, got %d", cnt)
	}

	// Online: SyncPendingQueue syncs ONLY rom 10 (not rom 20) and clears pending count.
	mu.Lock()
	online = true
	mu.Unlock()
	mgr.mu.Lock()
	mgr.lastOnlineAt = time.Time{}
	mgr.mu.Unlock()
	_ = mgr.SyncPendingQueue(ctx)
	mu.Lock()
	gotNeg := append([]int(nil), negotiated...)
	mu.Unlock()
	if len(gotNeg) != 1 || gotNeg[0] != 10 {
		t.Fatalf("expected SyncPendingQueue to sync only rom 10, got %v", gotNeg)
	}
	if cnt, _ := st.CountPendingOps(); cnt != 0 {
		t.Fatalf("expected pending ops cleared, got %d", cnt)
	}
	platsAfter, _ := st.ListPlatforms()
	if platsAfter[0].PendingCount != 0 {
		t.Fatalf("expected platform PendingCount=0 after flush, got %+v", platsAfter[0])
	}
}

func TestCountPendingPlaySessionsAndWebStateRecent(t *testing.T) {
	tmp := t.TempDir()
	now := time.Now().UTC().Truncate(time.Second)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/devices":
			_ = json.NewEncoder(w).Encode([]romm.DeviceSchema{})
		case "/api/play-sessions":
			_ = json.NewEncoder(w).Encode([]romm.PlaySessionSchema{})
		case "/api/saves":
			_ = json.NewEncoder(w).Encode([]romm.SaveSchema{})
		case "/api/states":
			_ = json.NewEncoder(w).Encode([]romm.StateSchema{
				{ID: 1, RomID: 100, FileName: "web.state", UpdatedAt: now},
				{ID: 2, RomID: 200, FileName: "deck.state", Labels: []string{"dev:Steam Deck"}, UpdatedAt: now},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		}
	}))
	defer srv.Close()

	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	cfg.DeviceID = "my-device-id"
	cfg.DeviceName = "Test Handheld"
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "states")
	cfg.BIOSDir = filepath.Join(tmp, "bios")

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if n, err := st.CountPendingPlaySessions(); err != nil || n != 0 {
		t.Fatalf("initial pending sessions = %d, err=%v; want 0", n, err)
	}
	if err := st.EnqueuePlaySession(store.PendingPlaySession{
		RomID:      100,
		SaveSlot:   "autosave",
		StartTime:  now.Add(-time.Minute).Format(time.RFC3339),
		EndTime:    now.Format(time.RFC3339),
		DurationMS: 60000,
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := st.CountPendingPlaySessions(); err != nil || n != 1 {
		t.Fatalf("pending sessions after enqueue = %d, err=%v; want 1", n, err)
	}
	items, err := st.ListPendingPlaySessions()
	if err != nil || len(items) != 1 {
		t.Fatalf("ListPendingPlaySessions len=%d err=%v", len(items), err)
	}
	if err := st.DeletePendingPlaySession(items[0].ID); err != nil {
		t.Fatal(err)
	}
	if n, err := st.CountPendingPlaySessions(); err != nil || n != 0 {
		t.Fatalf("pending sessions after delete = %d, err=%v; want 0", n, err)
	}

	_ = st.UpsertPlatforms([]store.Platform{{ID: 1, Slug: "gba", FSSlug: "gba", Name: "GBA", RocknixDir: "gba", RomCount: 2}})
	_ = st.UpsertRoms([]store.Rom{
		{ID: 100, PlatformID: 1, PlatformSlug: "gba", Name: "Web Game", FSName: "Web.gba", FSNameNoExt: "Web"},
		{ID: 200, PlatformID: 1, PlatformSlug: "gba", Name: "Deck Game", FSName: "Deck.gba", FSNameNoExt: "Deck"},
	})

	c := romm.NewClient(srv.URL, false)
	c.SetBearerToken("tok")
	mgr := NewManager(cfg, c, st)
	entries, err := mgr.BuildRecentGames(context.Background(), true, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 recent entries, got %d", len(entries))
	}
	byRom := map[int]RecentGameEntry{}
	for _, e := range entries {
		byRom[e.Rom.ID] = e
	}
	if byRom[100].SourceDevice != "Web" || !byRom[100].IsFromOtherDevice {
		t.Fatalf("expected Web state attribution, got %+v", byRom[100])
	}
	if byRom[200].SourceDevice != "Steam Deck" || !byRom[200].IsFromOtherDevice {
		t.Fatalf("expected Steam Deck state attribution, got %+v", byRom[200])
	}
}
