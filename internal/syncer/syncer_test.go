package syncer

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"romm-sync/internal/config"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

type mockState struct {
	id   int
	data []byte
	md5  string
	core string
	name string
	ts   time.Time
}

type mockSave struct {
	id   int
	data []byte
	md5  string
	name string
	slot string
	ts   time.Time
}

func md5Hex(b []byte) string {
	s := md5.Sum(b)
	return hex.EncodeToString(s[:])
}

func TestOfflinePlayQueueReconnectAndConflicts(t *testing.T) {
	var mu sync.Mutex
	online := true
	saves := map[int]*mockSave{}
	states := map[int]*mockState{}
	nextSaveID, nextStateID := 1, 1

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ok := online
		mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"SYSTEM": map[string]string{"VERSION": "5.5.2"}})
	})
	mux.HandleFunc("POST /api/sync/negotiate", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !online {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		var req romm.SyncNegotiatePayload
		_ = json.NewDecoder(r.Body).Decode(&req)
		var ops []romm.SyncOperation
		if len(req.Saves) == 0 {
			for _, sv := range saves {
				id := sv.id
				slot := sv.slot
				hash := sv.md5
				ops = append(ops, romm.SyncOperation{Action: "download", RomID: 10, SaveID: &id, FileName: sv.name, Slot: &slot, ServerContentHash: &hash})
			}
		} else {
			cs := req.Saves[0]
			var latest *mockSave
			for _, sv := range saves {
				latest = sv
			}
			if latest == nil || latest.md5 != cs.ContentHash {
				ops = append(ops, romm.SyncOperation{Action: "upload", RomID: cs.RomID, FileName: cs.FileName, Slot: &cs.Slot})
			} else {
				ops = append(ops, romm.SyncOperation{Action: "no_op", RomID: cs.RomID, FileName: cs.FileName})
			}
		}
		_ = json.NewEncoder(w).Encode(romm.SyncNegotiateResponse{SessionID: 1, Operations: ops})
	})
	mux.HandleFunc("POST /api/sync/sessions/1/complete", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		f, hdr, err := r.FormFile("saveFile")
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(f)
		_ = f.Close()
		mu.Lock()
		id := nextSaveID
		nextSaveID++
		hash := md5Hex(data)
		saves[id] = &mockSave{id: id, data: data, md5: hash, name: hdr.Filename, slot: "autosave", ts: time.Now()}
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(romm.SaveSchema{ID: id, RomID: 10, FileName: hdr.Filename, ContentHash: hash})
	})
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !online {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		var out []romm.StateSchema
		for _, st := range states {
			core := st.core
			out = append(out, romm.StateSchema{
				ID: st.id, RomID: 10, FileName: st.name, ContentHash: st.md5,
				FileSizeBytes: int64(len(st.data)), Core: &core, UpdatedAt: st.ts,
			})
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("POST /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		f, hdr, _ := r.FormFile("stateFile")
		data, _ := io.ReadAll(f)
		_ = f.Close()
		core := r.URL.Query().Get("core")
		mu.Lock()
		id := nextStateID
		nextStateID++
		hash := md5Hex(data)
		ts := time.Now()
		states[id] = &mockState{id: id, data: data, md5: hash, core: core, name: hdr.Filename, ts: ts}
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(romm.StateSchema{ID: id, RomID: 10, FileName: hdr.Filename, ContentHash: hash, Core: &core, UpdatedAt: ts})
	})
	mux.HandleFunc("PUT /api/states/{id}", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		f, hdr, _ := r.FormFile("stateFile")
		data, _ := io.ReadAll(f)
		_ = f.Close()
		mu.Lock()
		st := states[1]
		st.data = data
		st.md5 = md5Hex(data)
		st.ts = time.Now()
		mu.Unlock()
		core := st.core
		_ = json.NewEncoder(w).Encode(romm.StateSchema{ID: st.id, RomID: 10, FileName: hdr.Filename, ContentHash: st.md5, Core: &core, UpdatedAt: st.ts})
	})
	mux.HandleFunc("GET /api/states/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		st := states[1]
		mu.Unlock()
		_, _ = w.Write(st.data)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	cfg.DeviceID = "dev-1"
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.RunEmuPath = filepath.Join(tmp, "runemu.sh")

	gbaDir := filepath.Join(cfg.RomsDir, "gba")
	gbaStates := filepath.Join(cfg.SaveStatesDir, "gba")
	_ = os.MkdirAll(gbaDir, 0o755)
	_ = os.MkdirAll(gbaStates, 0o755)

	romPath := filepath.Join(gbaDir, "Emerald.gba")
	savePath := filepath.Join(gbaDir, "Emerald.srm")
	autoStatePath := filepath.Join(gbaStates, "Emerald.state.auto")
	_ = os.WriteFile(romPath, []byte("ROM"), 0o644)

	// Fake runemu writes a new save + auto state on exit!
	fakeEmu := "#!/bin/sh\necho -n \"SAVE_V1\" > \"" + savePath + "\"\necho -n \"STATE_V1\" > \"" + autoStatePath + "\"\nexit 0\n"
	_ = os.WriteFile(cfg.RunEmuPath, []byte(fakeEmu), 0o755)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertPlatforms([]store.Platform{{ID: 1, Slug: "gba", FSSlug: "gba", Name: "GBA", RocknixDir: "gba"}})
	_ = st.UpsertRoms([]store.Rom{{ID: 10, PlatformID: 1, PlatformSlug: "gba", Name: "Emerald", FSName: "Emerald.gba", FSNameNoExt: "Emerald"}})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 10, PlatformDir: "gba", LocalPath: romPath, RomStem: "Emerald"})

	client := romm.NewClient(srv.URL, false)
	client.SetBearerToken("tok")
	mgr := NewManager(cfg, client, st)
	ctx := context.Background()

	// 1. Go OFFLINE and play! Expect both save & state queued in pending_ops.
	mu.Lock()
	online = false
	mu.Unlock()

	outcome, err := mgr.LaunchWithSync(ctx, LaunchRequest{RomID: 10})
	if err != nil {
		t.Fatalf("offline LaunchWithSync: %v", err)
	}
	if !outcome.Offline || outcome.Queued != 2 {
		t.Fatalf("expected offline + 2 queued ops, got %+v", outcome)
	}
	pending, _ := st.CountPendingOps()
	if pending != 2 {
		t.Fatalf("expected 2 pending ops in DB, got %d", pending)
	}

	// 2. Come back ONLINE -> verify transition detected and flush uploads both!
	mu.Lock()
	online = true
	mu.Unlock()
	isOnline, transitioned := mgr.CheckOnline(ctx)
	if !isOnline || !transitioned {
		t.Fatalf("expected offline->online transition, got online=%v transitioned=%v", isOnline, transitioned)
	}
	syncRes := mgr.SyncAll(ctx, nil)
	if syncRes.Uploaded != 2 || len(syncRes.Errors) != 0 {
		t.Fatalf("expected 2 uploaded after reconnect, got %+v", syncRes)
	}
	pending, _ = st.CountPendingOps()
	if pending != 0 {
		t.Fatalf("expected 0 pending ops after flush, got %d", pending)
	}

	// 3. Simulate BOTH local and server modifying the state -> 3-way conflict in manual mode!
	cfg.SyncPolicy = "manual"
	_ = os.WriteFile(autoStatePath, []byte("STATE_LOCAL_V2"), 0o644)
	mu.Lock()
	states[1].data = []byte("STATE_SERVER_V2")
	states[1].md5 = md5Hex(states[1].data)
	states[1].ts = time.Now().Add(time.Minute)
	mu.Unlock()

	res := mgr.SyncRom(ctx, 10)
	if len(res.Conflicts) != 1 || res.Conflicts[0].Kind != "state" {
		t.Fatalf("expected 1 state conflict, got %+v", res)
	}

	// Resolve choosing server -> local file updated to STATE_SERVER_V2
	if err := mgr.ResolveConflict(ctx, res.Conflicts[0], ChoiceUseServer); err != nil {
		t.Fatalf("ResolveConflict UseServer: %v", err)
	}
	gotState, _ := os.ReadFile(autoStatePath)
	if string(gotState) != "STATE_SERVER_V2" {
		t.Fatalf("expected STATE_SERVER_V2 after conflict resolve, got %q", string(gotState))
	}

	// 4. Core compatibility classification
	installed := map[string]bool{"mgba": true, "gpsp": true}
	if ClassifyCoreCompatibility("mgba", "mgba", installed) != CompatMatch {
		t.Fatal("expected match")
	}
	if ClassifyCoreCompatibility("gpsp", "mgba", installed) != CompatSwitchable {
		t.Fatal("expected switchable")
	}
	if ClassifyCoreCompatibility("vba_next", "mgba", installed) != CompatMismatch {
		t.Fatal("expected mismatch")
	}

	// 5. Status badge classification
	now := time.Now()
	if got := classifyPair("aaa", "aaa", false, nil, nil, now, now); got != BadgeSynced {
		t.Fatalf("expected SYNCED, got %s", got)
	}
	if got := classifyPair("local2", "srv1", true, func() bool { return true }, func() bool { return false }, now, now); got != BadgeLocalNewer {
		t.Fatalf("expected LOCAL NEWER, got %s", got)
	}
	if got := classifyPair("local1", "srv2", true, func() bool { return false }, func() bool { return true }, now, now); got != BadgeServerNewer {
		t.Fatalf("expected SERVER NEWER, got %s", got)
	}
	if got := classifyPair("local2", "srv2", true, func() bool { return true }, func() bool { return true }, now, now); got != BadgeConflict {
		t.Fatalf("expected CONFLICT, got %s", got)
	}
}

func TestSaveConflictChoicesAndSaveCatalog(t *testing.T) {
	var mu sync.Mutex
	saves := map[int]*mockSave{}
	nextSaveID := 1

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var out []romm.SaveSchema
		for _, sv := range saves {
			slot := sv.slot
			out = append(out, romm.SaveSchema{
				ID: sv.id, RomID: 10, FileName: sv.name, ContentHash: sv.md5,
				FileSizeBytes: int64(len(sv.data)), Slot: &slot, UpdatedAt: sv.ts,
			})
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("POST /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		f, hdr, err := r.FormFile("saveFile")
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(f)
		_ = f.Close()
		slot := r.URL.Query().Get("slot")
		if slot == "" {
			slot = "autosave"
		}
		overwrite := r.URL.Query().Get("overwrite") == "true"
		mu.Lock()
		var target *mockSave
		if overwrite {
			for _, sv := range saves {
				if sv.slot == slot {
					target = sv
					break
				}
			}
		}
		hash := md5Hex(data)
		if target != nil {
			target.data = data
			target.md5 = hash
			target.ts = time.Now()
		} else {
			id := nextSaveID
			nextSaveID++
			target = &mockSave{id: id, data: data, md5: hash, name: hdr.Filename, slot: slot, ts: time.Now()}
			saves[id] = target
		}
		respSlot := target.slot
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(romm.SaveSchema{ID: target.id, RomID: 10, FileName: target.name, ContentHash: target.md5, Slot: &respSlot})
	})
	mux.HandleFunc("GET /api/saves/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		id := 0
		_, _ = json.Marshal(0)
		for _, sv := range saves {
			if r.URL.Path == "/api/saves/"+string(rune('0'+sv.id))+"/content" {
				id = sv.id
				break
			}
		}
		mu.Lock()
		sv := saves[id]
		mu.Unlock()
		if sv == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(sv.data)
	})
	mux.HandleFunc("POST /api/saves/{id}/downloaded", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /api/saves/delete", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Saves []int `json:"saves"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		for _, id := range body.Saves {
			delete(saves, id)
		}
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(body.Saves)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	cfg.DeviceID = "dev-1"
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	gbaDir := filepath.Join(cfg.RomsDir, "gba")
	_ = os.MkdirAll(gbaDir, 0o755)

	romPath := filepath.Join(gbaDir, "Emerald.gba")
	savePath := filepath.Join(gbaDir, "Emerald.srm")
	_ = os.WriteFile(romPath, []byte("ROM"), 0o644)
	_ = os.WriteFile(savePath, []byte("LOCAL_OFFLINE_SAVE"), 0o644)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertRoms([]store.Rom{{ID: 10, PlatformID: 1, PlatformSlug: "gba", Name: "Emerald", FSName: "Emerald.gba", FSNameNoExt: "Emerald"}})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 10, PlatformDir: "gba", LocalPath: romPath, RomStem: "Emerald", SaveSlot: "autosave"})

	// Seed existing server save on autosave slot
	saves[1] = &mockSave{id: 1, data: []byte("SERVER_AUTOSAVE"), md5: md5Hex([]byte("SERVER_AUTOSAVE")), name: "Emerald.srm", slot: "autosave", ts: time.Now()}
	nextSaveID = 2

	client := romm.NewClient(srv.URL, false)
	client.SetBearerToken("tok")
	mgr := NewManager(cfg, client, st)
	ctx := context.Background()

	// 1. ChoiceNewSlot keeps original server save intact & switches ROM active slot
	conflict := SyncConflict{
		Kind: "save", RomID: 10, RomName: "Emerald", PlatformDir: "gba",
		SlotKey: "autosave", FileName: "Emerald.srm", LocalPath: savePath,
		LocalMD5: md5Hex([]byte("LOCAL_OFFLINE_SAVE")), ServerID: 1,
		ServerMD5: saves[1].md5, Reason: "both modified",
	}
	mgr.mergeConflicts([]SyncConflict{conflict})
	if err := mgr.ResolveConflictWithOpts(ctx, conflict, ChoiceNewSlot, ConflictResolveOptions{NewSlotName: "Offline Run 1!"}); err != nil {
		t.Fatalf("ChoiceNewSlot: %v", err)
	}
	if string(saves[1].data) != "SERVER_AUTOSAVE" {
		t.Fatalf("original server autosave must stay intact, got %q", string(saves[1].data))
	}
	if saves[2] == nil || saves[2].slot != "offline-run-1" {
		t.Fatalf("expected new sanitized slot offline-run-1, got %+v", saves[2])
	}
	lr, _ := st.GetLocalRom(10)
	if lr.SaveSlot != "offline-run-1" {
		t.Fatalf("expected active save slot switched to offline-run-1, got %q", lr.SaveSlot)
	}

	// 2. ChoiceRemove dismisses conflict so same MD5 pair won't re-appear
	c2 := SyncConflict{
		Kind: "save", RomID: 10, RomName: "Emerald", PlatformDir: "gba",
		SlotKey: "offline-run-1", FileName: "Emerald.srm", LocalPath: savePath,
		LocalMD5: "aaa", ServerID: 2, ServerMD5: "bbb", Reason: "test dismiss",
	}
	mgr.mergeConflicts([]SyncConflict{c2})
	if err := mgr.ResolveConflictWithOpts(ctx, c2, ChoiceRemove, ConflictResolveOptions{}); err != nil {
		t.Fatalf("ChoiceRemove: %v", err)
	}
	mgr.mergeConflicts([]SyncConflict{c2})
	if len(mgr.Conflicts()) != 0 {
		t.Fatalf("expected dismissed conflict ignored, got %+v", mgr.Conflicts())
	}
	// Changed MD5 pair MUST re-appear
	c2Changed := c2
	c2Changed.LocalMD5 = "ccc"
	mgr.mergeConflicts([]SyncConflict{c2Changed})
	if len(mgr.Conflicts()) != 1 {
		t.Fatalf("expected changed conflict to re-appear, got %+v", mgr.Conflicts())
	}
	mgr.RemoveConflictByKey("save", 10, "offline-run-1")

	// 3. BuildSaveCatalog shows LocServerOnly for autosave and LocBoth + Synced for offline-run-1
	catalog, err := mgr.BuildSaveCatalogForRom(ctx, 10, true)
	if err != nil {
		t.Fatalf("BuildSaveCatalogForRom: %v", err)
	}
	if len(catalog) != 2 {
		t.Fatalf("expected 2 slots in catalog, got %+v", catalog)
	}
	if !catalog[0].IsActive || catalog[0].Slot != "offline-run-1" || catalog[0].Location != LocBoth || catalog[0].Badge != BadgeSynced {
		t.Fatalf("unexpected active catalog entry: %+v", catalog[0])
	}
	if catalog[1].Slot != "autosave" || catalog[1].Location != LocServerOnly || catalog[1].Reason == "" {
		t.Fatalf("unexpected server-only catalog entry: %+v", catalog[1])
	}

	// 4. DuplicateSaveToSlot creates a 3rd slot without removing existing saves
	if err := mgr.DuplicateSaveToSlot(ctx, 10, catalog[0], "backup-slot", false); err != nil {
		t.Fatalf("DuplicateSaveToSlot: %v", err)
	}
	if len(saves) != 3 {
		t.Fatalf("expected 3 server saves after duplicate, got %d", len(saves))
	}

	// 5. DeleteServerSave & DeleteLocalSave
	if err := mgr.DeleteServerSave(ctx, 10, catalog[1]); err != nil {
		t.Fatalf("DeleteServerSave: %v", err)
	}
	if saves[1] != nil {
		t.Fatalf("expected server save #1 deleted")
	}
	if err := mgr.DeleteLocalSave(10, catalog[0]); err != nil {
		t.Fatalf("DeleteLocalSave: %v", err)
	}
	if _, err := os.Stat(savePath); !os.IsNotExist(err) {
		t.Fatalf("expected local save file removed after DeleteLocalSave")
	}
}

func TestRecentGamesOnlineOfflineAndPlaySessions(t *testing.T) {
	var mu sync.Mutex
	posted := 0
	otherDevID := "dev-handheld-a"
	otherRomID := 20
	now := time.Now().UTC()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/devices", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.DeviceSchema{{DeviceID: otherDevID, Name: "Handheld A"}})
	})
	mux.HandleFunc("GET /api/play-sessions", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.PlaySessionSchema{{
			ID: 1, RomID: &otherRomID, DeviceID: &otherDevID,
			StartTime: now.Add(-10 * time.Minute), EndTime: now.Add(-5 * time.Minute), DurationMS: 300000,
		}})
	})
	mux.HandleFunc("POST /api/play-sessions", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		posted++
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.SaveSchema{{
			ID: 8, RomID: otherRomID, FileName: "Zelda.srm", OriginDeviceID: &otherDevID, UpdatedAt: now.Add(-5 * time.Minute),
		}})
	})
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{})
	})
	mux.HandleFunc("GET /api/roms/20", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(romm.Rom{
			ID: 20, PlatformID: 1, PlatformSlug: "gba", Name: "Zelda Minish Cap", FSName: "Zelda.gba", FSNameNoExt: "Zelda",
		})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	cfg.DeviceID = "dev-sp"
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertRoms([]store.Rom{{ID: 10, PlatformID: 1, PlatformSlug: "gba", Name: "Emerald", FSName: "Emerald.gba", FSNameNoExt: "Emerald"}})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 10, PlatformDir: "gba", LocalPath: filepath.Join(tmp, "Emerald.gba"), RomStem: "Emerald"})
	_ = st.TouchRomPlayed(10)

	client := romm.NewClient(srv.URL, false)
	mgr := NewManager(cfg, client, st)
	ctx := context.Background()

	// Online merge resolves device name and fetches ROM #20 metadata
	list, err := mgr.BuildRecentGames(ctx, true, 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("expected 2 recent games, got %+v err=%v", list, err)
	}
	foundOther := false
	for _, e := range list {
		if e.Rom.ID == 20 {
			foundOther = true
			if !e.IsFromOtherDevice || e.SourceDevice != "Handheld A" || e.IsLocal || !e.HasServerSave {
				t.Fatalf("unexpected other-device recent entry: %+v", e)
			}
		}
	}
	if !foundOther {
		t.Fatalf("expected ROM #20 from Handheld A in recent list: %+v", list)
	}

	// Offline view preserves cached server entry marked CachedOffline
	offList, err := mgr.BuildRecentGames(ctx, false, 10)
	if err != nil || len(offList) != 2 {
		t.Fatalf("expected 2 cached offline recent games, got %+v err=%v", offList, err)
	}
	for _, e := range offList {
		if e.Rom.ID == 20 && !e.CachedOffline {
			t.Fatalf("expected ROM #20 marked CachedOffline when offline")
		}
	}

	// Queue offline play session then flush online
	mgr.RecordPlaySession(ctx, 10, "autosave", now.Add(-time.Minute), now, false)
	queued, _ := st.ListPendingPlaySessions()
	if len(queued) != 1 {
		t.Fatalf("expected 1 queued play session, got %d", len(queued))
	}
	mgr.FlushPendingPlaySessions(ctx)
	mu.Lock()
	p := posted
	mu.Unlock()
	if p != 1 {
		t.Fatalf("expected 1 flushed play session, got %d", p)
	}
	queued, _ = st.ListPendingPlaySessions()
	if len(queued) != 0 {
		t.Fatalf("expected 0 queued sessions after flush, got %d", len(queued))
	}
}

func TestNormalizeRemoteSlotKeyAndNoSlot0Clobber(t *testing.T) {
	stem := "Adventure Island (USA, Europe)"
	cases := []struct {
		file string
		want string
	}{
		{"Adventure Island (USA, Europe).state [2026-12-26_07-30-53-171].auto", "auto"},
		{"Adventure Island (USA, Europe) [2026-06-27_10-32-21].autosave.state.auto", "auto"},
		{"Adventure Island (USA, Europe) [2026-07-21_14-51-37].autosave.state0", "slot0"},
		{"Adventure Island (USA, Europe) [2026-09-12_21-29-39].autosave.state1", "slot1"},
		{"Adventure Island (USA, Europe) [2026-12-26_07-30-53-252].state", "slot0"},
		{"Adventure Island (USA, Europe) [2026-12-26_07-30-53-266].state1", "slot1"},
		{"Adventure Island (USA, Europe) [2026-12-26_07-30-53-171].state [extra].auto", "auto"},
		{"Adventure Island (USA, Europe) custom_checkpoint.bin", "custom:Adventure Island (USA, Europe) custom_checkpoint"},
	}
	for _, tc := range cases {
		got, _ := NormalizeRemoteSlotKey(stem, tc.file)
		if got != tc.want {
			t.Fatalf("NormalizeRemoteSlotKey(%q) = %q, want %q", tc.file, got, tc.want)
		}
	}
	if fn := LocalStateFileName(stem, "custom:foo"); fn != "" {
		t.Fatalf("expected empty filename for custom slot key so Slot 0 is never clobbered, got %q", fn)
	}
	if fn := LocalStateFileName(stem, "auto"); fn != stem+".state.auto" {
		t.Fatalf("unexpected auto filename: %q", fn)
	}
	if fn := LocalStateFileName(stem, "slot0"); fn != stem+".state" {
		t.Fatalf("unexpected slot0 filename: %q", fn)
	}
	if fn := LocalStateFileName(stem, "slot3"); fn != stem+".state3" {
		t.Fatalf("unexpected slot3 filename: %q", fn)
	}

	// Verify SyncStatesForRom does NOT download custom or mismatched-core states onto local Slot 0!
	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	gbStates := filepath.Join(cfg.SaveStatesDir, "gb")
	_ = os.MkdirAll(gbStates, 0o755)
	slot0Path := filepath.Join(gbStates, stem+".state")
	_ = os.WriteFile(slot0Path, []byte("USER_SLOT0"), 0o644)

	coreGambatte := "gambatte"
	now := time.Now().UTC()
	var pulled int
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{
			// Different core (gambatte vs active mgba) -> must NOT overwrite local mgba Slot 0
			{ID: 100, RomID: 5, FileName: stem + ".state", Emulator: "retroarch", Core: &coreGambatte, ContentHash: md5Hex([]byte("OTHER_CORE")), UpdatedAt: now},
			// Legacy builtin/argosy state with no explicit core -> must NOT overwrite local Slot 0
			{ID: 101, RomID: 5, FileName: stem + " [2026-07-19_06-11-07].autosave.state.auto", Emulator: "builtin", ContentHash: md5Hex([]byte("BUILTIN_AUTO")), UpdatedAt: now},
			// Custom non-canonical state -> must NOT overwrite Slot 0
			{ID: 102, RomID: 5, FileName: stem + "_special.bin", Emulator: "mgba", ContentHash: md5Hex([]byte("CUSTOM_BIN")), UpdatedAt: now},
		})
	})
	mux.HandleFunc("GET /api/states/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		pulled++
		_, _ = w.Write([]byte("CLOBBER"))
	})
	mux.HandleFunc("POST /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		f, hdr, _ := r.FormFile("stateFile")
		data, _ := io.ReadAll(f)
		_ = f.Close()
		core := r.URL.Query().Get("core")
		_ = json.NewEncoder(w).Encode(romm.StateSchema{ID: 200, RomID: 5, FileName: hdr.Filename, ContentHash: md5Hex(data), Core: &core, UpdatedAt: now})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	client := romm.NewClient(srv.URL, false)
	rom := store.Rom{ID: 5, Name: stem}
	lr := store.LocalRom{RomID: 5, PlatformDir: "gb", RomStem: stem}
	res := SyncStatesForRom(context.Background(), client, st, rom, lr, "mgba", StateSyncConfig{
		DeviceID: "dev-1", BackupKeepCount: 3, Paths: cfgPaths(cfg),
	})
	if pulled != 0 {
		t.Fatalf("expected 0 incompatible/custom states downloaded, got %d", pulled)
	}
	got, _ := os.ReadFile(slot0Path)
	if string(got) != "USER_SLOT0" {
		t.Fatalf("Slot 0 was clobbered: got %q", string(got))
	}
	if res.Uploaded != 1 || len(res.Conflicts) != 0 {
		t.Fatalf("expected local mgba Slot 0 uploaded cleanly with 0 conflicts, got %+v", res)
	}
}

func cfgPaths(cfg *config.Config) rocknix.Paths {
	return rocknix.Paths{RomsDir: cfg.RomsDir, SaveStatesDir: cfg.SaveStatesDir, BIOSDir: cfg.BIOSDir, RunEmuPath: cfg.RunEmuPath}
}

func TestBuildStateCatalogShowsAllServerStates(t *testing.T) {
	stem := "Adventure Island (USA, Europe)"
	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	gbStates := filepath.Join(cfg.SaveStatesDir, "gb")
	_ = os.MkdirAll(gbStates, 0o755)
	localAuto := filepath.Join(gbStates, stem+".state.auto")
	_ = os.WriteFile(localAuto, []byte("AUTO_MATCH"), 0o644)

	coreMGBA := "mgba"
	coreGambatte := "gambatte"
	t0 := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{
			{ID: 1, RomID: 5, FileName: stem + ".state.auto", Emulator: "retroarch", Core: &coreMGBA, ContentHash: md5Hex([]byte("AUTO_MATCH")), UpdatedAt: t0},
			{ID: 2, RomID: 5, FileName: stem + ".state [2026-12-26_07-30-53-171].auto", Emulator: "libretro", Core: &coreMGBA, ContentHash: "old1", UpdatedAt: t0.Add(-time.Hour)},
			{ID: 3, RomID: 5, FileName: stem + ".state", Emulator: "retroarch", Core: &coreGambatte, ContentHash: "old2", UpdatedAt: t0.Add(-2 * time.Hour)},
			{ID: 4, RomID: 5, FileName: stem + " [2025-08-19 16-44-15-400].state", Emulator: "gambatte", Core: nil, ContentHash: "old3", UpdatedAt: t0.Add(-24 * time.Hour)},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := romm.NewClient(srv.URL, false)
	entries, err := BuildStateCatalog(context.Background(), client, true, 5, "gb", stem, "mgba", map[string]bool{"mgba": true, "gambatte": true}, cfgPaths(cfg))
	if err != nil {
		t.Fatalf("BuildStateCatalog: %v", err)
	}
	if len(entries) != 4 {
		t.Fatalf("expected ALL 4 states returned without collapsing, got %d: %+v", len(entries), entries)
	}
	if !entries[0].HasLocal || !entries[0].InSync || entries[0].ServerID != 1 {
		t.Fatalf("expected matched local Auto State first, got %+v", entries[0])
	}
	// Check core fallback from emulator field for legacy state #4
	foundLegacy := false
	for _, e := range entries {
		if e.ServerID == 4 {
			foundLegacy = true
			if e.ServerCore != "gambatte" || e.Compatibility != CompatSwitchable || !e.IsHistorical {
				t.Fatalf("unexpected legacy server state #4: %+v", e)
			}
		}
	}
	if !foundLegacy {
		t.Fatal("missing legacy server state #4 in catalog")
	}
}

func TestSaveCatalogShowsCoreAndPostPlayAutoUpload(t *testing.T) {
	var uploadedEmulator string
	var uploadedCount int
	var mu sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"SYSTEM": map[string]string{"VERSION": "5.5.2"}})
	})
	mux.HandleFunc("POST /api/sync/negotiate", func(w http.ResponseWriter, r *http.Request) {
		// Simulate negotiate returning empty ops (e.g. emulator mismatch) -> fallback must catch unsynced local save!
		_ = json.NewEncoder(w).Encode(romm.SyncNegotiateResponse{SessionID: 1, Operations: []romm.SyncOperation{}})
	})
	mux.HandleFunc("POST /api/sync/sessions/1/complete", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		slot := "autosave"
		_ = json.NewEncoder(w).Encode([]romm.SaveSchema{{
			ID: 7, RomID: 10, FileName: "Emerald.srm", Emulator: "gambatte", Slot: &slot,
			ContentHash: md5Hex([]byte("OLD_SERVER")), UpdatedAt: time.Now().Add(-time.Hour),
		}})
	})
	mux.HandleFunc("POST /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		f, hdr, _ := r.FormFile("saveFile")
		data, _ := io.ReadAll(f)
		_ = f.Close()
		mu.Lock()
		uploadedEmulator = r.URL.Query().Get("emulator")
		uploadedCount++
		mu.Unlock()
		slot := r.URL.Query().Get("slot")
		_ = json.NewEncoder(w).Encode(romm.SaveSchema{ID: 8, RomID: 10, FileName: hdr.Filename, Emulator: uploadedEmulator, Slot: &slot, ContentHash: md5Hex(data)})
	})
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{})
	})
	mux.HandleFunc("POST /api/play-sessions", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	cfg.DeviceID = "dev-1"
	cfg.AutoSyncOnPlay = true
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.RunEmuPath = filepath.Join(tmp, "runemu.sh")
	gbaDir := filepath.Join(cfg.RomsDir, "gba")
	_ = os.MkdirAll(gbaDir, 0o755)
	romPath := filepath.Join(gbaDir, "Emerald.gba")
	savePath := filepath.Join(gbaDir, "Emerald.srm")
	_ = os.WriteFile(romPath, []byte("ROM"), 0o644)
	_ = os.WriteFile(savePath, []byte("UNSYNCED_LOCAL"), 0o644)
	_ = os.WriteFile(cfg.RunEmuPath, []byte("#!/bin/sh\nexit 0\n"), 0o755)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertRoms([]store.Rom{{ID: 10, PlatformID: 1, PlatformSlug: "gba", Name: "Emerald", FSName: "Emerald.gba", FSNameNoExt: "Emerald"}})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 10, PlatformDir: "gba", LocalPath: romPath, RomStem: "Emerald", CoreOverride: "mgba", SaveSlot: "autosave"})

	client := romm.NewClient(srv.URL, false)
	mgr := NewManager(cfg, client, st)
	ctx := context.Background()

	// Check SaveCatalog includes LocalCore & ServerCore
	cat, err := mgr.BuildSaveCatalogForRom(ctx, 10, true)
	if err != nil || len(cat) != 1 {
		t.Fatalf("BuildSaveCatalogForRom: %+v err=%v", cat, err)
	}
	if cat[0].LocalCore != "mgba" || cat[0].ServerCore != "gambatte" {
		t.Fatalf("expected LocalCore=mgba ServerCore=gambatte, got %+v", cat[0])
	}

	// Simulate pre-existing unsynced ledger entry; launch exits with NO byte change during run -> must STILL upload via fallback!
	_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
		RomID: 10, Slot: "autosave", FileName: "Emerald.srm", LocalPath: savePath,
		LastSyncedLocalMD5: "old_local_md5", LastSyncedServerID: 7, LastSyncedSrvMD5: md5Hex([]byte("OLD_SERVER")),
	})
	outcome, err := mgr.LaunchWithSync(ctx, LaunchRequest{RomID: 10})
	if err != nil {
		t.Fatalf("LaunchWithSync: %v", err)
	}
	mu.Lock()
	emu, cnt := uploadedEmulator, uploadedCount
	mu.Unlock()
	if cnt == 0 || emu != "mgba" || outcome.SyncResult.Uploaded == 0 {
		t.Fatalf("expected unsynced save uploaded with emulator=mgba, got cnt=%d emu=%q outcome=%+v", cnt, emu, outcome)
	}
}

func TestCanonicalLocalSaveNameStripsTimestamp(t *testing.T) {
	got := canonicalLocalSaveName("Crash Nitro Kart (USA)", "Crash Nitro Kart (USA) [2026-12-26_17-30-24-237].srm", ".srm")
	if got != "Crash Nitro Kart (USA).srm" {
		t.Fatalf("expected canonical save name without timestamp, got %q", got)
	}
	gotMcd := canonicalLocalSaveName("Biohazard", "Biohazard [2026-06-27_11-02-40].mcd", ".srm")
	if gotMcd != "Biohazard.mcd" {
		t.Fatalf("expected .mcd extension preserved, got %q", gotMcd)
	}
	gotFallback := canonicalLocalSaveName("Game", "Game [ts].unknownext", ".sav")
	if gotFallback != "Game.sav" {
		t.Fatalf("expected fallback .sav, got %q", gotFallback)
	}
}

func TestAutoSwitchCoreOnSaveSlotAndStateLoad(t *testing.T) {
	slotName := "autosave"
	srvSaveBytes := []byte("REAL_SAVE_DATA")
	srvStateBytes := []byte("REAL_STATE_DATA")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"SYSTEM": map[string]string{"VERSION": "5.5.2"}})
	})
	mux.HandleFunc("POST /api/sync/negotiate", func(w http.ResponseWriter, r *http.Request) {
		id := 99
		s := slotName
		h := md5Hex(srvSaveBytes)
		_ = json.NewEncoder(w).Encode(romm.SyncNegotiateResponse{
			SessionID: 1,
			Operations: []romm.SyncOperation{{
				Action: "download", RomID: 44, SaveID: &id,
				FileName: "Crash Nitro Kart (USA) [2026-12-26_17-30-24-237].srm",
				Slot: &s, Emulator: "gambatte", ServerContentHash: &h,
			}},
		})
	})
	mux.HandleFunc("POST /api/sync/sessions/1/complete", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/saves/99/content", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(srvSaveBytes)
	})
	mux.HandleFunc("POST /api/saves/99/downloaded", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.SaveSchema{{
			ID: 99, RomID: 44, FileName: "Crash Nitro Kart (USA) [2026-12-26_17-30-24-237].srm",
			Emulator: "gambatte", Slot: &slotName, ContentHash: md5Hex(srvSaveBytes), UpdatedAt: time.Now(),
		}})
	})
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{})
	})
	mux.HandleFunc("GET /api/states/77/content", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(srvStateBytes)
	})
	mux.HandleFunc("POST /api/play-sessions", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	cfg.DeviceID = "dev-1"
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.RunEmuPath = filepath.Join(tmp, "runemu.sh")

	gbDir := filepath.Join(cfg.RomsDir, "gb")
	_ = os.MkdirAll(gbDir, 0o755)
	_ = os.MkdirAll(filepath.Join(cfg.SaveStatesDir, "gb"), 0o755)
	romPath := filepath.Join(gbDir, "Crash Nitro Kart (USA).gb")
	_ = os.WriteFile(romPath, []byte("ROM"), 0o644)
	_ = os.WriteFile(cfg.RunEmuPath, []byte("#!/bin/sh\nexit 0\n"), 0o755)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertRoms([]store.Rom{{ID: 44, PlatformID: 1, PlatformSlug: "gb", Name: "Crash", FSName: "Crash Nitro Kart (USA).gb", FSNameNoExt: "Crash Nitro Kart (USA)"}})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 44, PlatformDir: "gb", LocalPath: romPath, RomStem: "Crash Nitro Kart (USA)", SaveSlot: "autosave"})

	client := romm.NewClient(srv.URL, false)
	mgr := NewManager(cfg, client, st)
	mgr.installed = map[string]bool{"mgba": true, "gambatte": true}
	ctx := context.Background()

	// 1. Verify SyncSavesForRom writes canonical .srm (NO timestamp in filename!)
	rom, _ := st.GetRom(44)
	lr, _ := st.GetLocalRom(44)
	res := SyncSavesForRom(ctx, client, st, *rom, *lr, "mgba", SaveSyncConfig{
		DeviceID: "dev-1", DefaultSlot: "autosave", BackupKeepCount: 3, Paths: cfgPaths(cfg),
	})
	if res.Downloaded != 1 {
		t.Fatalf("expected 1 save downloaded, got %+v", res)
	}
	canonPath := filepath.Join(gbDir, "Crash Nitro Kart (USA).srm")
	if _, err := os.Stat(canonPath); err != nil {
		t.Fatalf("expected canonical save %s on disk: %v", canonPath, err)
	}
	if _, err := os.Stat(filepath.Join(gbDir, "Crash Nitro Kart (USA) [2026-12-26_17-30-24-237].srm")); !os.IsNotExist(err) {
		t.Fatal("timestamped save filename must NOT be written to disk")
	}

	// 2. SwitchSaveSlot auto-switches core_override to save's ServerCore (gb default gambatte -> mgba)
	if err := mgr.SwitchSaveSlot(ctx, 44, SaveSlotEntry{
		Slot: "autosave", HasServer: true, ServerID: 99,
		ServerFileName: "Crash Nitro Kart (USA) [2026-12-26_17-30-24-237].srm",
		ServerCore: "mgba", ServerMD5: md5Hex(srvSaveBytes),
	}); err != nil {
		t.Fatalf("SwitchSaveSlot: %v", err)
	}
	lr, _ = st.GetLocalRom(44)
	if lr.CoreOverride != "mgba" {
		t.Fatalf("expected core_override switched to mgba, got %q", lr.CoreOverride)
	}

	// 3. LaunchWithSync with LoadState auto-switches core_override to state's ServerCore (mgba -> Gambatte -> gambatte)
	coreGambatte := "Gambatte"
	entry := StateEntry{
		EntryID: "srv:77", SlotKey: "slot0", HasServer: true, ServerID: 77,
		ServerCore: "Gambatte", ServerRaw: &romm.StateSchema{ID: 77, RomID: 44, FileName: "Crash Nitro Kart (USA).state", Core: &coreGambatte},
	}
	outcome, err := mgr.LaunchWithSync(ctx, LaunchRequest{RomID: 44, LoadState: &entry})
	if err != nil {
		t.Fatalf("LaunchWithSync: %v", err)
	}
	if outcome.SwitchedCoreTo != "gambatte" || outcome.EffectiveCore != "gambatte" {
		t.Fatalf("expected auto-switch to gambatte, got %+v", outcome)
	}
	lr, _ = st.GetLocalRom(44)
	if lr.CoreOverride != "gambatte" {
		t.Fatalf("expected persisted core_override gambatte, got %q", lr.CoreOverride)
	}
}

func TestSyncSavesFallbackConflict409(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.SaveSchema{})
	})
	mux.HandleFunc("POST /api/saves", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"detail":"Slot has a newer save since your last sync"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.RomsDir = filepath.Join(tmp, "roms")
	gbaDir := filepath.Join(cfg.RomsDir, "gba")
	_ = os.MkdirAll(gbaDir, 0o755)
	savePath := filepath.Join(gbaDir, "Crash Nitro Kart (USA).srm")
	_ = os.WriteFile(savePath, []byte("LOCAL_SRM"), 0o644)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	rom := store.Rom{ID: 44, PlatformID: 1, PlatformSlug: "gba", Name: "Crash Nitro Kart"}
	lr := store.LocalRom{RomID: 44, PlatformDir: "gba", LocalPath: filepath.Join(gbaDir, "Crash Nitro Kart (USA).gba"), RomStem: "Crash Nitro Kart (USA)"}
	localMD5, _ := MD5File(savePath)
	localSaves := []LocalSave{{Path: savePath, FileName: "Crash Nitro Kart (USA).srm", MD5: localMD5, Size: 9}}

	client := romm.NewClient(srv.URL, false)
	res := syncSavesFallback(context.Background(), client, st, rom, lr, "autosave", "mgba", localSaves, SaveSyncConfig{
		DeviceID: "dev-1", DefaultSlot: "autosave", BackupKeepCount: 3, SyncPolicy: "manual", Paths: cfgPaths(cfg),
	})
	if len(res.Errors) != 0 {
		t.Fatalf("expected HTTP 409 converted to conflict, not error: %v", res.Errors)
	}
	if len(res.Conflicts) != 1 || res.Conflicts[0].Kind != "save" {
		t.Fatalf("expected 1 save conflict, got %+v", res.Conflicts)
	}
}

func TestRestoreSavesAfterStateError(t *testing.T) {
	dir := t.TempDir()
	goodPath := filepath.Join(dir, "Crash Nitro Kart (USA).srm")
	newCorruptPath := filepath.Join(dir, "Crash Nitro Kart (USA).sav")
	goodBytes := []byte("GOOD_512_BYTE_SRM")
	if err := os.WriteFile(goodPath, goodBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	before := rocknix.SnapshotMatchingFiles(dir, func(name string) bool {
		return IsSaveFileForStem(name, "Crash Nitro Kart (USA)")
	})
	backup := snapshotSaveBytes(before, 4<<20)

	// Simulate mGBA corrupting .srm during a failed savestate load and creating an extra save file.
	corruptBytes := make([]byte, 131072)
	if err := os.WriteFile(goodPath, corruptBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newCorruptPath, []byte("STRAY"), 0o644); err != nil {
		t.Fatal(err)
	}
	after := rocknix.SnapshotMatchingFiles(dir, func(name string) bool {
		return IsSaveFileForStem(name, "Crash Nitro Kart (USA)")
	})

	restoreSavesAfterStateError(before, after, backup)

	got, err := os.ReadFile(goodPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(goodBytes) {
		t.Fatalf("expected .srm restored to %q (%d bytes), got %d bytes", goodBytes, len(goodBytes), len(got))
	}
	if _, err := os.Stat(newCorruptPath); !os.IsNotExist(err) {
		t.Fatalf("expected stray new save file removed after state load failure")
	}
}

func TestSyncSavesDownloadsNewerBrowserSaveOnNegotiateNoOp(t *testing.T) {
	localBytes := []byte("OLD_LOCAL_512")
	browserBytes := []byte("NEW_BROWSER_512_FROM_EMULATORJS")
	browserMD5 := md5Hex(browserBytes)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/sync/negotiate", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(romm.SyncNegotiateResponse{
			SessionID:  1,
			Operations: nil, // simulates silent no_op while Browser uploaded slot:null
		})
	})
	mux.HandleFunc("POST /api/sync/sessions/1/complete", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
	})
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.SaveSchema{
			{
				ID:            98,
				RomID:         44,
				FileName:      "Crash Nitro Kart (USA) [2026-12-27_01-16-27-221].srm",
				FileExtension: ".srm",
				FileSizeBytes: int64(len(browserBytes)),
				ContentHash:   browserMD5,
				Emulator:      "mgba",
				Slot:          nil, // RomM Web Browser / EmulatorJS save
				UpdatedAt:     time.Now().UTC(),
			},
		})
	})
	mux.HandleFunc("GET /api/saves/98/content", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(browserBytes)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.RomsDir = filepath.Join(tmp, "roms")
	gbaDir := filepath.Join(cfg.RomsDir, "gba")
	_ = os.MkdirAll(gbaDir, 0o755)
	srmPath := filepath.Join(gbaDir, "Crash Nitro Kart (USA).srm")
	_ = os.WriteFile(srmPath, localBytes, 0o644)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Mark local as already synced to an older hash so negotiate no_op previously skipped checking /api/saves!
	_ = st.UpsertSaveLedger(store.SaveLedgerEntry{
		RomID: 44, Slot: "autosave", FileName: "Crash Nitro Kart (USA).srm", LocalPath: srmPath,
		LastSyncedLocalMD5: md5Hex(localBytes), LastSyncedServerID: 96, LastSyncedSrvMD5: md5Hex(localBytes),
	})

	rom := store.Rom{ID: 44, PlatformID: 1, PlatformSlug: "gba", Name: "Crash Nitro Kart"}
	lr := store.LocalRom{RomID: 44, PlatformDir: "gba", LocalPath: filepath.Join(gbaDir, "Crash Nitro Kart (USA).gba"), RomStem: "Crash Nitro Kart (USA)"}

	client := romm.NewClient(srv.URL, false)
	res := SyncSavesForRom(context.Background(), client, st, rom, lr, "mgba", SaveSyncConfig{
		DeviceID: "dev-1", DefaultSlot: "autosave", BackupKeepCount: 3, Paths: cfgPaths(cfg),
	})
	if res.Downloaded != 1 || len(res.Errors) != 0 {
		t.Fatalf("expected 1 browser save downloaded with 0 errors, got %+v", res)
	}
	got, _ := os.ReadFile(srmPath)
	if string(got) != string(browserBytes) {
		t.Fatalf("expected canonical .srm updated to browser save %q, got %q", browserBytes, got)
	}
}

func TestSyncStatesForRomUpdatesMissingAndChangedThumbnailWhenInSync(t *testing.T) {
	stateBytes := []byte("MATCHING_STATE_BYTES")
	stateMD5 := md5Hex(stateBytes)
	newThumb := []byte("\x89PNG\r\n\x1a\nNEW_THUMB_BYTES_LONGER")

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{
			{
				ID:            245,
				RomID:         44,
				FileName:      "Game.state",
				ContentHash:   stateMD5,
				FileSizeBytes: int64(len(stateBytes)),
				Emulator:      "retroarch",
				UpdatedAt:     time.Now().UTC().Add(1 * time.Minute),
				Screenshot: &romm.AssetScreenshot{
					ID:            156,
					FileName:      "Game.state.png",
					FileSizeBytes: int64(len(newThumb)),
					DownloadPath:  "/api/screenshots/156/content",
				},
			},
		})
	})
	mux.HandleFunc("GET /api/screenshots/156/content", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(newThumb)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.SaveStatesDir = filepath.Join(tmp, "states")
	stDir := filepath.Join(cfg.SaveStatesDir, "gba")
	_ = os.MkdirAll(stDir, 0o755)
	_ = os.WriteFile(filepath.Join(stDir, "Game.state"), stateBytes, 0o644)
	_ = os.WriteFile(filepath.Join(stDir, "Game.state.png"), []byte("OLD"), 0o644)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rom := store.Rom{ID: 44, PlatformID: 1, PlatformSlug: "gba", Name: "Game"}
	lr := store.LocalRom{RomID: 44, PlatformDir: "gba", LocalPath: filepath.Join(tmp, "Game.gba"), RomStem: "Game"}

	client := romm.NewClient(srv.URL, false)
	res := SyncStatesForRom(context.Background(), client, st, rom, lr, "mgba", StateSyncConfig{
		DeviceID: "dev-1", BackupKeepCount: 3, Paths: cfgPaths(cfg),
	})
	if len(res.Errors) != 0 {
		t.Fatalf("unexpected sync errors: %v", res.Errors)
	}
	got, _ := os.ReadFile(filepath.Join(stDir, "Game.state.png"))
	if string(got) != string(newThumb) {
		t.Fatalf("expected state thumbnail updated even when state MD5 matched, got %q", string(got))
	}
}

func TestShortBadgeLabelAndQueuePreservedOnline(t *testing.T) {
	labels := map[SyncBadge]string{
		BadgeSynced:      "SYNC",
		BadgeServerNewer: "SERVER",
		BadgeServerOnly:  "SERVER",
		BadgeLocalNewer:  "LOCAL",
		BadgeLocalOnly:   "LOCAL",
		BadgeQueued:      "QUEUE",
		BadgeConflict:    "CONFLICT",
		BadgeOffline:     "OFFLINE",
		BadgeNoSave:      "NO SAVE",
	}
	for b, want := range labels {
		if got := ShortBadgeLabel(b); got != want {
			t.Fatalf("ShortBadgeLabel(%q) = %q, want %q", b, got, want)
		}
	}

	saveBytes := []byte("MATCHING_SRM")
	saveMD5 := md5Hex(saveBytes)
	stateBytes := []byte("MATCHING_STATE")
	stateMD5 := md5Hex(stateBytes)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.SaveSchema{{
			ID: 1, RomID: 77, FileName: "Game.srm", Slot: strPtr("autosave"),
			ContentHash: saveMD5, FileSizeBytes: int64(len(saveBytes)), UpdatedAt: time.Now().UTC(),
		}})
	})
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		core := "mgba"
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{{
			ID: 2, RomID: 77, FileName: "Game.state.auto", Core: &core,
			ContentHash: stateMD5, FileSizeBytes: int64(len(stateBytes)), UpdatedAt: time.Now().UTC(),
		}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "states")
	romDir := filepath.Join(cfg.RomsDir, "gba")
	stDir := filepath.Join(cfg.SaveStatesDir, "gba")
	_ = os.MkdirAll(romDir, 0o755)
	_ = os.MkdirAll(stDir, 0o755)
	_ = os.WriteFile(filepath.Join(romDir, "Game.gba"), []byte("ROM"), 0o644)
	_ = os.WriteFile(filepath.Join(romDir, "Game.srm"), saveBytes, 0o644)
	_ = os.WriteFile(filepath.Join(stDir, "Game.state.auto"), stateBytes, 0o644)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertRoms([]store.Rom{{ID: 77, PlatformID: 1, PlatformSlug: "gba", Name: "Game"}})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 77, PlatformDir: "gba", LocalPath: filepath.Join(romDir, "Game.gba"), RomStem: "Game", SaveSlot: "autosave"})
	_ = st.UpsertPendingOp(store.PendingOp{Kind: "save", RomID: 77, PlatformDir: "gba", SlotKey: "autosave", LocalPath: filepath.Join(romDir, "Game.srm")})
	_ = st.UpsertPendingOp(store.PendingOp{Kind: "state", RomID: 77, PlatformDir: "gba", SlotKey: "auto", LocalPath: filepath.Join(stDir, "Game.state.auto")})

	mgr := NewManager(cfg, romm.NewClient(srv.URL, false), st)
	status := mgr.InspectRomStatus(context.Background(), 77, true)
	if status.SaveBadge != BadgeQueued {
		t.Fatalf("expected SaveBadge=QUEUE while pending op exists, got %s", status.SaveBadge)
	}
	if status.StateBadge != BadgeQueued {
		t.Fatalf("expected StateBadge=QUEUE while pending op exists, got %s", status.StateBadge)
	}
	cat, err := mgr.BuildStateCatalogForRom(context.Background(), 77, true)
	if err != nil || len(cat) == 0 || cat[0].Badge != BadgeQueued {
		t.Fatalf("expected state catalog entry marked QUEUED, got err=%v cat=%+v", err, cat)
	}
}

func TestNewestWinsAutoSyncAndCustomPendingFlush(t *testing.T) {
	var mu sync.Mutex
	srvSaveData := []byte("SRV_SAVE_OLD")
	srvSaveTime := time.Now().UTC().Add(-10 * time.Minute)
	srvSaveUploads := 0
	srvStateData := []byte("SRV_STATE_OLD")
	srvStateTime := time.Now().UTC().Add(-10 * time.Minute)
	srvStateUploads := 0
	customUpdated := false

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/sync/negotiate", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode([]romm.SaveSchema{{
			ID: 50, RomID: 88, FileName: "Game.srm", Slot: strPtr("autosave"),
			ContentHash: md5Hex(srvSaveData), FileSizeBytes: int64(len(srvSaveData)), UpdatedAt: srvSaveTime,
		}})
	})
	mux.HandleFunc("POST /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(4 << 20)
		f, _, err := r.FormFile("saveFile")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		data, _ := io.ReadAll(f)
		_ = f.Close()
		mu.Lock()
		srvSaveData = data
		srvSaveTime = time.Now().UTC()
		srvSaveUploads++
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(romm.SaveSchema{ID: 51, RomID: 88, FileName: "Game.srm", Slot: strPtr("autosave"), ContentHash: md5Hex(data), UpdatedAt: srvSaveTime})
	})
	mux.HandleFunc("GET /api/saves/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		data := srvSaveData
		mu.Unlock()
		_, _ = w.Write(data)
	})
	mux.HandleFunc("POST /api/saves/{id}/mark-downloaded", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		core := "mgba"
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{{
			ID: 60, RomID: 88, FileName: "Game.state.auto", Core: &core,
			ContentHash: md5Hex(srvStateData), FileSizeBytes: int64(len(srvStateData)), UpdatedAt: srvStateTime,
		}})
	})
	mux.HandleFunc("PUT /api/states/{id}", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(4 << 20)
		f, _, err := r.FormFile("stateFile")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		data, _ := io.ReadAll(f)
		_ = f.Close()
		mu.Lock()
		if r.PathValue("id") == "999" {
			customUpdated = true
		} else {
			srvStateData = data
			srvStateTime = time.Now().UTC()
			srvStateUploads++
		}
		mu.Unlock()
		core := "mgba"
		_ = json.NewEncoder(w).Encode(romm.StateSchema{ID: 60, RomID: 88, FileName: "Game.state.auto", Core: &core, ContentHash: md5Hex(data), UpdatedAt: time.Now().UTC()})
	})
	mux.HandleFunc("GET /api/states/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		data := srvStateData
		mu.Unlock()
		_, _ = w.Write(data)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "states")
	cfg.SyncPolicy = "newest_wins"
	romDir := filepath.Join(cfg.RomsDir, "gba")
	stDir := filepath.Join(cfg.SaveStatesDir, "gba")
	_ = os.MkdirAll(romDir, 0o755)
	_ = os.MkdirAll(stDir, 0o755)
	savePath := filepath.Join(romDir, "Game.srm")
	statePath := filepath.Join(stDir, "Game.state.auto")
	customPath := filepath.Join(tmp, "staged.state")
	_ = os.WriteFile(filepath.Join(romDir, "Game.gba"), []byte("ROM"), 0o644)
	_ = os.WriteFile(savePath, []byte("LOCAL_SAVE_NEW"), 0o644)
	_ = os.WriteFile(statePath, []byte("LOCAL_STATE_NEW"), 0o644)
	_ = os.WriteFile(customPath, []byte("CUSTOM_OFFLINE_STATE"), 0o644)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertRoms([]store.Rom{{ID: 88, PlatformID: 1, PlatformSlug: "gba", Name: "Game"}})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 88, PlatformDir: "gba", LocalPath: filepath.Join(romDir, "Game.gba"), RomStem: "Game", SaveSlot: "autosave"})
	// Seed older ledgers so both sides look changed.
	_ = st.UpsertSaveLedger(store.SaveLedgerEntry{RomID: 88, Slot: "autosave", FileName: "Game.srm", LocalPath: savePath, LastSyncedLocalMD5: "old", LastSyncedServerID: 49, LastSyncedSrvMD5: "old"})
	_ = st.UpsertStateLedger(store.StateLedgerEntry{RomID: 88, SlotKey: "auto", FileName: "Game.state.auto", LocalPath: statePath, LastSyncedLocalMD5: "old", LastSyncedServerID: 59, LastSyncedSrvMD5: "old"})
	_ = st.UpsertPendingOp(store.PendingOp{Kind: "save", RomID: 88, PlatformDir: "gba", SlotKey: "autosave", LocalPath: savePath})
	_ = st.UpsertPendingOp(store.PendingOp{Kind: "state", RomID: 88, PlatformDir: "gba", SlotKey: "custom:srv-999", LocalPath: customPath, Core: "mgba"})
	_ = st.UpsertPendingOp(store.PendingOp{Kind: "state", RomID: 88, PlatformDir: "gba", SlotKey: "slot7", LocalPath: filepath.Join(stDir, "missing.state")})

	mgr := NewManager(cfg, romm.NewClient(srv.URL, false), st)
	// Verify local newer auto-uploads + custom:srv-999 flushes + missing op cleaned up!
	res := mgr.SyncRom(context.Background(), 88)
	if len(res.Conflicts) != 0 || len(res.Errors) != 0 {
		t.Fatalf("expected newest_wins sync with 0 conflicts/errors, got %+v", res)
	}
	mu.Lock()
	gotUpSave, gotUpState, gotCustom := srvSaveUploads, srvStateUploads, customUpdated
	mu.Unlock()
	if gotUpSave != 1 || gotUpState != 1 || !gotCustom {
		t.Fatalf("expected save/state/custom uploads, got save=%d state=%d custom=%v", gotUpSave, gotUpState, gotCustom)
	}
	if cnt, _ := st.CountPendingOps(); cnt != 0 {
		t.Fatalf("expected 0 pending ops remaining, got %d", cnt)
	}

	// Now make server newer on both save & state -> newest_wins auto-downloads!
	mu.Lock()
	srvSaveData = []byte("SRV_SAVE_NEWEST")
	srvSaveTime = time.Now().UTC().Add(10 * time.Minute)
	srvStateData = []byte("SRV_STATE_NEWEST")
	srvStateTime = time.Now().UTC().Add(10 * time.Minute)
	mu.Unlock()
	_ = os.WriteFile(savePath, []byte("LOCAL_SAVE_OLDER"), 0o644)
	_ = os.WriteFile(statePath, []byte("LOCAL_STATE_OLDER"), 0o644)
	_ = st.UpsertSaveLedger(store.SaveLedgerEntry{RomID: 88, Slot: "autosave", FileName: "Game.srm", LocalPath: savePath, LastSyncedLocalMD5: "old2", LastSyncedServerID: 49, LastSyncedSrvMD5: "old2"})
	_ = st.UpsertStateLedger(store.StateLedgerEntry{RomID: 88, SlotKey: "auto", FileName: "Game.state.auto", LocalPath: statePath, LastSyncedLocalMD5: "old2", LastSyncedServerID: 59, LastSyncedSrvMD5: "old2"})

	res2 := mgr.SyncRom(context.Background(), 88)
	if len(res2.Conflicts) != 0 || len(res2.Errors) != 0 || res2.Downloaded < 2 {
		t.Fatalf("expected newest_wins auto-download of save & state, got %+v", res2)
	}
	gotSave, _ := os.ReadFile(savePath)
	gotState, _ := os.ReadFile(statePath)
	if string(gotSave) != "SRV_SAVE_NEWEST" || string(gotState) != "SRV_STATE_NEWEST" {
		t.Fatalf("expected server newest files written locally, got save=%q state=%q", string(gotSave), string(gotState))
	}
}

func TestCheckLaunchCompatibilityReturnsNil(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default(tmp)
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	mgr := NewManager(cfg, romm.NewClient("http://127.0.0.1:1", false), st)
	if w := mgr.CheckLaunchCompatibility(context.Background(), 1, &StateEntry{ServerCore: "missing_core"}, true); w != nil {
		t.Fatalf("expected nil warning (no pre-launch block), got %+v", w)
	}
}

func TestBuildStateCatalogUsesLedgerLocalCoreAndPreservesFreshThumb(t *testing.T) {
	stateBytes := []byte("MATCHING_STATE")
	stateMD5 := md5Hex(stateBytes)
	freshLocalThumb := []byte("FRESH_LOCAL_PNG_BYTES")
	oldServerThumb := []byte("OLD_SRV_PNG")

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{{
			ID: 300, RomID: 55, FileName: "Game.state", ContentHash: stateMD5,
			FileSizeBytes: int64(len(stateBytes)), Emulator: "retroarch",
			UpdatedAt: time.Now().UTC().Add(-10 * time.Minute),
			Screenshot: &romm.AssetScreenshot{
				ID: 99, FileName: "Game.state.png",
				FileSizeBytes: int64(len(oldServerThumb)),
				DownloadPath:  "/api/screenshots/99/content",
			},
		}})
	})
	mux.HandleFunc("GET /api/screenshots/99/content", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(oldServerThumb)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.SaveStatesDir = filepath.Join(tmp, "states")
	stDir := filepath.Join(cfg.SaveStatesDir, "gb")
	_ = os.MkdirAll(stDir, 0o755)
	statePath := filepath.Join(stDir, "Game.state")
	thumbPath := statePath + ".png"
	_ = os.WriteFile(statePath, stateBytes, 0o644)
	_ = os.WriteFile(thumbPath, freshLocalThumb, 0o644)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertRoms([]store.Rom{{ID: 55, PlatformID: 1, PlatformSlug: "gb", Name: "Game"}})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 55, PlatformDir: "gb", LocalPath: filepath.Join(tmp, "Game.gb"), RomStem: "Game", CoreOverride: "mgba"})
	_ = st.UpsertStateLedger(store.StateLedgerEntry{
		RomID: 55, SlotKey: "slot0", FileName: "Game.state", LocalPath: statePath, Core: "gambatte",
	})

	mgr := NewManager(cfg, romm.NewClient(srv.URL, false), st)
	cat, err := mgr.BuildStateCatalogForRom(context.Background(), 55, true)
	if err != nil || len(cat) == 0 {
		t.Fatalf("BuildStateCatalogForRom: err=%v cat=%+v", err, cat)
	}
	if cat[0].LocalCore != "gambatte" {
		t.Fatalf("expected LocalCore=gambatte from ledger, got %q", cat[0].LocalCore)
	}

	// Older server screenshot must NOT overwrite a freshly written local thumbnail.
	rom := store.Rom{ID: 55, PlatformID: 1, PlatformSlug: "gb", Name: "Game"}
	lr := store.LocalRom{RomID: 55, PlatformDir: "gb", LocalPath: filepath.Join(tmp, "Game.gb"), RomStem: "Game"}
	_ = SyncStatesForRom(context.Background(), romm.NewClient(srv.URL, false), st, rom, lr, "gambatte", StateSyncConfig{
		DeviceID: "dev-1", BackupKeepCount: 3, Paths: cfgPaths(cfg),
	})
	got, _ := os.ReadFile(thumbPath)
	if string(got) != string(freshLocalThumb) {
		t.Fatalf("expected fresh local thumbnail preserved, got %q", string(got))
	}
}

func TestShouldDownloadServerStateForLoadAndSameCoreVersionCompat(t *testing.T) {
	now := time.Now().UTC()
	raw := &romm.StateSchema{ID: 1}
	if ShouldDownloadServerStateForLoad(StateEntry{HasLocal: true, HasServer: true, ServerRaw: raw, Badge: BadgeLocalNewer, LocalModTime: now, ServerModTime: now.Add(-time.Hour)}) {
		t.Fatal("must not overwrite newer local state with older server state")
	}
	if ShouldDownloadServerStateForLoad(StateEntry{HasLocal: true, HasServer: true, ServerRaw: raw, Badge: BadgeQueued, LocalModTime: now, ServerModTime: now.Add(time.Hour)}) {
		t.Fatal("must not overwrite queued local state")
	}
	if !ShouldDownloadServerStateForLoad(StateEntry{HasLocal: false, HasServer: true, ServerRaw: raw}) {
		t.Fatal("expected server-only state downloaded")
	}
	if !ShouldDownloadServerStateForLoad(StateEntry{HasLocal: true, HasServer: true, ServerRaw: raw, Badge: BadgeServerNewer, LocalModTime: now.Add(-time.Hour), ServerModTime: now}) {
		t.Fatal("expected newer server state downloaded")
	}

	coresDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(coresDir, "mgba_libretro.info"), []byte(`display_version = "0.10-dev"`), 0o644)
	_ = os.WriteFile(filepath.Join(coresDir, "gambatte_libretro.info"), []byte(`display_version = "v0.5.0-netlink"`), 0o644)
	// mgba state inspected while activeCore is gambatte must NOT raise CORE VER DIFF.
	if b, d := evaluateLabelCompat([]string{"core:mgba", "cver:0.10-dev"}, "gambatte", "", coresDir); b != "" {
		t.Fatalf("unexpected cross-core version diff badge=%q detail=%q", b, d)
	}
	// mgba state with genuinely different version against installed mgba MUST raise CORE VER DIFF.
	if b, _ := evaluateLabelCompat([]string{"core:mgba", "cver:0.9.3"}, "gambatte", "", coresDir); b != "CORE VER DIFF" {
		t.Fatalf("expected CORE VER DIFF for same-core mismatch, got %q", b)
	}
}

func TestPullStatePreservesServerModTime(t *testing.T) {
	wantTime := time.Date(2026, 6, 15, 8, 20, 0, 0, time.UTC)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/states/401/content", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("SRV_STATE_BYTES"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.SaveStatesDir = filepath.Join(tmp, "states")
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c := romm.NewClient(srv.URL, false)
	dest, err := pullState(context.Background(), c, st, 9, "gb", "Game", "slot0", romm.StateSchema{
		ID: 401, FileName: "Game.state", UpdatedAt: wantTime,
	}, StateSyncConfig{DeviceID: "dev-1", BackupKeepCount: 3, Paths: cfgPaths(cfg)})
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Equal(wantTime) {
		t.Fatalf("expected downloaded state ModTime %v, got %v", wantTime, fi.ModTime())
	}
}

func TestBuildSaveCatalogShowsAllServerVersionsAndSortsNewestFirst(t *testing.T) {
	tNow := time.Now().UTC().Truncate(time.Second)
	tMid := tNow.Add(-10 * time.Minute)
	tOld := tNow.Add(-60 * time.Minute)

	localData := []byte("LOCAL_SRM_MID")
	localMD5 := md5Hex(localData)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.SaveSchema{
			{ID: 101, RomID: 12, FileName: "Game [old].srm", Slot: strPtr("autosave"), ContentHash: "oldhash", UpdatedAt: tOld},
			{ID: 103, RomID: 12, FileName: "Game [new].srm", Slot: strPtr("slot-b"), ContentHash: "newhash", UpdatedAt: tNow},
			{ID: 102, RomID: 12, FileName: "Game [mid].srm", Slot: strPtr("autosave"), ContentHash: localMD5, UpdatedAt: tMid},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.RomsDir = filepath.Join(tmp, "roms")
	romDir := filepath.Join(cfg.RomsDir, "gba")
	_ = os.MkdirAll(romDir, 0o755)
	srmPath := filepath.Join(romDir, "Game.srm")
	_ = os.WriteFile(srmPath, localData, 0o644)
	_ = os.Chtimes(srmPath, tMid, tMid)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lr := store.LocalRom{RomID: 12, PlatformDir: "gba", LocalPath: filepath.Join(romDir, "Game.gba"), RomStem: "Game", SaveSlot: "autosave"}

	entries, err := BuildSaveCatalog(context.Background(), romm.NewClient(srv.URL, false), st, true, 12, lr, "mgba", "autosave", "dev-1", nil, cfgPaths(cfg))
	if err != nil {
		t.Fatalf("BuildSaveCatalog: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected ALL 3 server saves shown (no collapsing), got %d: %+v", len(entries), entries)
	}
	if entries[0].ServerID != 103 || entries[1].ServerID != 102 || entries[2].ServerID != 101 {
		t.Fatalf("expected sorted newest-first [103,102,101], got [%d,%d,%d]", entries[0].ServerID, entries[1].ServerID, entries[2].ServerID)
	}
	if !entries[2].IsHistorical {
		t.Fatalf("expected older duplicate autosave #101 marked IsHistorical=true")
	}
}

func TestBuildStateCatalogSortsNewestFirstAcrossLocalAndServer(t *testing.T) {
	tNow := time.Now().UTC().Truncate(time.Second)
	tMid := tNow.Add(-15 * time.Minute)
	tOld := tNow.Add(-90 * time.Minute)
	core := "mgba"

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{
			{ID: 201, RomID: 15, FileName: "Game.state.auto", Core: &core, ContentHash: "oldhash", UpdatedAt: tOld},
			{ID: 202, RomID: 15, FileName: "Game.state2", Core: &core, ContentHash: "newhash", UpdatedAt: tNow},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.SaveStatesDir = filepath.Join(tmp, "states")
	stDir := filepath.Join(cfg.SaveStatesDir, "gba")
	_ = os.MkdirAll(stDir, 0o755)
	localPath := filepath.Join(stDir, "Game.state")
	_ = os.WriteFile(localPath, []byte("LOCAL_MID_STATE"), 0o644)
	_ = os.Chtimes(localPath, tMid, tMid)

	entries, err := BuildStateCatalog(context.Background(), romm.NewClient(srv.URL, false), true, 15, "gba", "Game", "mgba", map[string]bool{"mgba": true}, cfgPaths(cfg))
	if err != nil {
		t.Fatalf("BuildStateCatalog: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}
	// Order must be: #202 (tNow), local slot0 (tMid), #201 (tOld).
	if entries[0].ServerID != 202 || entries[1].SlotKey != "slot0" || entries[2].ServerID != 201 {
		t.Fatalf("expected newest-first [#202, slot0, #201], got [(id=%d slot=%s), (id=%d slot=%s), (id=%d slot=%s)]",
			entries[0].ServerID, entries[0].SlotKey,
			entries[1].ServerID, entries[1].SlotKey,
			entries[2].ServerID, entries[2].SlotKey)
	}
}

func TestInspectRomStatusPopulatesServerAndLocalSummary(t *testing.T) {
	saveBytes := []byte("SYNC_SRM")
	saveMD5 := md5Hex(saveBytes)
	stateBytes := []byte("SYNC_STATE")
	stateMD5 := md5Hex(stateBytes)
	core := "mgba"
	srvTime := time.Now().UTC().Truncate(time.Second)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.SaveSchema{{
			ID: 1, RomID: 21, FileName: "Game.srm", Slot: strPtr("autosave"),
			ContentHash: saveMD5, UpdatedAt: srvTime, Labels: []string{"dev:Handheld A"},
		}})
	})
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{{
			ID: 2, RomID: 21, FileName: "Game.state.auto", Core: &core,
			ContentHash: stateMD5, UpdatedAt: srvTime, Labels: []string{"dev:Handheld A"},
		}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.DeviceName = "Handheld B"
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "states")
	romDir := filepath.Join(cfg.RomsDir, "gba")
	stDir := filepath.Join(cfg.SaveStatesDir, "gba")
	_ = os.MkdirAll(romDir, 0o755)
	_ = os.MkdirAll(stDir, 0o755)
	_ = os.WriteFile(filepath.Join(romDir, "Game.gba"), []byte("ROM"), 0o644)
	_ = os.WriteFile(filepath.Join(romDir, "Game.srm"), saveBytes, 0o644)
	_ = os.WriteFile(filepath.Join(stDir, "Game.state.auto"), stateBytes, 0o644)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertRoms([]store.Rom{{ID: 21, PlatformID: 1, PlatformSlug: "gba", Name: "Game"}})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 21, PlatformDir: "gba", LocalPath: filepath.Join(romDir, "Game.gba"), RomStem: "Game", SaveSlot: "autosave"})

	mgr := NewManager(cfg, romm.NewClient(srv.URL, false), st)
	status := mgr.InspectRomStatus(context.Background(), 21, true)
	if status.SaveBadge != BadgeSynced || status.ServerSaveName != "autosave" || status.LatestSaveDevice != "Handheld A" {
		t.Fatalf("unexpected save summary: %+v", status)
	}
	if status.StateBadge != BadgeSynced || status.ServerLatestStateLabel != "Auto State" || status.ServerLatestStateDevice != "Handheld A" {
		t.Fatalf("unexpected state summary: %+v", status)
	}
	if status.LocalDeviceName != "Handheld B" || status.LocalSaveName != "autosave" || status.LocalLatestStateLabel != "Auto State" {
		t.Fatalf("unexpected local summary: %+v", status)
	}
}

func TestBuildRecentGamesNewerServerClearsLocalDeviceAndUsesLabels(t *testing.T) {
	tLocal := time.Now().UTC().Add(-10 * time.Minute)
	tServer := time.Now().UTC()
	otherDevID := "dev-353v"

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/devices", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.DeviceSchema{
			{DeviceID: "dev-sp", Name: "Handheld B"},
			{DeviceID: otherDevID, Name: "Handheld A"},
		})
	})
	mux.HandleFunc("GET /api/play-sessions", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.PlaySessionSchema{})
	})
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.SaveSchema{
			// Newer save with EMPTY origin_device_id but dev:Handheld A label -> must clear local DeviceID!
			{ID: 10, RomID: 31, FileName: "A.srm", Slot: strPtr("autosave"), UpdatedAt: tServer, Labels: []string{"dev:Handheld A"}},
			// Newer save with explicit other origin_device_id -> must mark OTHER + formatted name.
			{ID: 11, RomID: 32, FileName: "B.srm", Slot: strPtr("autosave"), UpdatedAt: tServer, OriginDeviceID: &otherDevID},
		})
	})
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.DeviceID = "dev-sp"
	cfg.DeviceName = "Handheld B"
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertRoms([]store.Rom{
		{ID: 31, PlatformID: 1, PlatformSlug: "gba", Name: "Game A"},
		{ID: 32, PlatformID: 1, PlatformSlug: "gba", Name: "Game B"},
	})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 31, PlatformDir: "gba", LocalPath: filepath.Join(tmp, "A.gba"), RomStem: "A", LastPlayedAt: tLocal.Format(time.RFC3339)})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 32, PlatformDir: "gba", LocalPath: filepath.Join(tmp, "B.gba"), RomStem: "B", LastPlayedAt: tLocal.Format(time.RFC3339)})

	mgr := NewManager(cfg, romm.NewClient(srv.URL, false), st)
	entries, err := mgr.BuildRecentGames(context.Background(), true, 10)
	if err != nil || len(entries) != 2 {
		t.Fatalf("BuildRecentGames: err=%v entries=%+v", err, entries)
	}
	for _, e := range entries {
		if !e.IsFromOtherDevice {
			t.Fatalf("expected rom=%d IsFromOtherDevice=true, got %+v", e.Rom.ID, e)
		}
		if e.SourceDevice != "Handheld A" {
			t.Fatalf("expected rom=%d SourceDevice=Handheld A, got %q", e.Rom.ID, e.SourceDevice)
		}
	}
}

func TestBuildRecentGamesMatchesSelfByDeviceName(t *testing.T) {
	tLocal := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	tSelfOldID := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	tOther := time.Date(2026, 12, 29, 11, 0, 0, 0, time.UTC)
	oldID := "old-uuid"
	otherID := "dev-other"

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/devices", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.DeviceSchema{
			{DeviceID: oldID, Name: "Handheld B"},
			{DeviceID: otherID, Name: "Handheld A"},
		})
	})
	mux.HandleFunc("GET /api/play-sessions", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.PlaySessionSchema{})
	})
	mux.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.SaveSchema{
			{ID: 1, RomID: 41, FileName: "S.srm", Slot: strPtr("autosave"), UpdatedAt: tSelfOldID, OriginDeviceID: &oldID},
			{ID: 2, RomID: 42, FileName: "O.srm", Slot: strPtr("autosave"), UpdatedAt: tOther, OriginDeviceID: &otherID},
			{ID: 3, RomID: 43, FileName: "L2.srm", Slot: strPtr("autosave"), UpdatedAt: tSelfOldID, Labels: []string{"dev:handheld b"}},
		})
	})
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]romm.StateSchema{})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.DeviceID = "new-uuid"
	cfg.DeviceName = "Handheld B"
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertRoms([]store.Rom{
		{ID: 40, PlatformID: 1, PlatformSlug: "gba", Name: "Local Only"},
		{ID: 41, PlatformID: 1, PlatformSlug: "gba", Name: "Same Name Old ID"},
		{ID: 42, PlatformID: 1, PlatformSlug: "gba", Name: "Other Device Game"},
		{ID: 43, PlatformID: 1, PlatformSlug: "gba", Name: "Same Name Label Only"},
	})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 40, PlatformDir: "gba", LocalPath: filepath.Join(tmp, "L.gba"), RomStem: "L", LastPlayedAt: tLocal.Format(time.RFC3339)})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 41, PlatformDir: "gba", LocalPath: filepath.Join(tmp, "S.gba"), RomStem: "S", LastPlayedAt: tLocal.Format(time.RFC3339)})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 42, PlatformDir: "gba", LocalPath: filepath.Join(tmp, "O.gba"), RomStem: "O", LastPlayedAt: tLocal.Format(time.RFC3339)})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 43, PlatformDir: "gba", LocalPath: filepath.Join(tmp, "L2.gba"), RomStem: "L2", LastPlayedAt: tLocal.Format(time.RFC3339)})

	mgr := NewManager(cfg, romm.NewClient(srv.URL, false), st)
	entries, err := mgr.BuildRecentGames(context.Background(), true, 10)
	if err != nil || len(entries) != 4 {
		t.Fatalf("BuildRecentGames: err=%v entries=%+v", err, entries)
	}
	byID := map[int]RecentGameEntry{}
	for _, e := range entries {
		byID[e.Rom.ID] = e
	}
	if byID[40].IsFromOtherDevice || byID[40].SourceDevice != "Handheld B" {
		t.Fatalf("rom 40 expected self 'Handheld B', got %+v", byID[40])
	}
	if byID[41].IsFromOtherDevice || byID[41].SourceDevice != "Handheld B" {
		t.Fatalf("rom 41 expected self 'Handheld B' (matched by name), got %+v", byID[41])
	}
	if !byID[42].IsFromOtherDevice || byID[42].SourceDevice != "Handheld A" {
		t.Fatalf("rom 42 expected other 'Handheld A', got %+v", byID[42])
	}
	if byID[43].IsFromOtherDevice || byID[43].SourceDevice != "Handheld B" {
		t.Fatalf("rom 43 expected self 'Handheld B' (matched by label), got %+v", byID[43])
	}
}

func strPtr(s string) *string { return &s }
