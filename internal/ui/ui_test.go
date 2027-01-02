package ui

import (
	"bytes"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"romm-sync/internal/config"
	"romm-sync/internal/logging"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
	"romm-sync/internal/ui/gfx"
)

func TestConflictScreenNoDeadlockAndRenders(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = "http://127.0.0.1:1"
	cfg.Token = "tok"
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.ShowHeaderClock = true
	cfg.ShowHeaderBattery = true

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	client := romm.NewClient(cfg.ServerURL, false)
	mgr := syncer.NewManager(cfg, client, st)
	app, err := NewApp(cfg, st, client, mgr)
	if err != nil {
		t.Fatal(err)
	}

	c := syncer.SyncConflict{
		Kind:          "save",
		RomID:         1,
		RomName:       "Emerald",
		PlatformDir:   "gba",
		SlotKey:       "autosave",
		FileName:      "Emerald.srm",
		LocalMD5:      "aaa",
		LocalModTime:  time.Now(),
		LocalSize:     32768,
		ServerID:      5,
		ServerMD5:     "bbb",
		ServerModTime: time.Now(),
		ServerSize:    32768,
		Reason:        "both modified",
	}
	mgr.SetConflicts([]syncer.SyncConflict{c})
	app.openConflicts()

	// Render header (clock + battery) + conflict screen + saves screen (both Saves and States tabs)
	app.render()
	app.saves = &savesState{
		rom: store.Rom{ID: 1, Name: "Emerald"},
		entries: []syncer.SaveSlotEntry{{
			Slot: "autosave", IsActive: true, Location: syncer.LocBoth,
			Badge: syncer.BadgeConflict, HasLocal: true, HasServer: true,
			LocalCore: "mgba", ServerCore: "gambatte",
			LocalModTime: time.Now(), ServerModTime: time.Now(),
			Reason: "Both local and server modified",
		}},
		stateEntries: []syncer.StateEntry{
			{
				EntryID: "local:auto", SlotKey: "auto", DisplayName: "Auto State",
				HasLocal: true, HasServer: true, InSync: true, LocalCore: "mgba", ServerCore: "mgba",
				ServerID: 241, ServerModTime: time.Now(), LocalModTime: time.Now(),
				Compatibility: syncer.CompatMatch,
			},
			{
				EntryID: "srv:238", SlotKey: "auto", DisplayName: "Auto State",
				HasServer: true, IsHistorical: true, LocalCore: "mgba", ServerCore: "gambatte",
				ServerID: 238, ServerModTime: time.Now().Add(-24 * time.Hour),
				Compatibility: syncer.CompatSwitchable, Reason: "Server state — Load & Play or Download",
			},
		},
	}
	app.screen = ScreenSaves
	app.render()
	app.handleSaves(ActionR1)
	if app.saves.tab != 1 {
		t.Fatalf("expected tab switched to States (1), got %d", app.saves.tab)
	}
	app.render()
	app.screen = ScreenConflicts

	// Select Remove and Apply All via confirm modal; ensure zero deadlock!
	app.conflict.choices[0] = syncer.ChoiceRemove
	app.handleConflicts(ActionStart)
	if app.conflict.confirmMode != confirmApplyAll {
		t.Fatalf("expected confirmApplyAll modal, got %v", app.conflict.confirmMode)
	}
	app.handleConflicts(ActionConfirm)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.drainPendingNav()
		if !app.isBusy() && app.screen == ScreenHome {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if app.isBusy() {
		t.Fatal("applyConflicts deadlocked / stayed busy")
	}
	if app.screen != ScreenHome {
		t.Fatalf("expected popped back to ScreenHome, got screen=%v", app.screen)
	}
	if len(mgr.Conflicts()) != 0 {
		t.Fatalf("expected conflict removed, got %+v", mgr.Conflicts())
	}

	// Verify B exits ScreenConflicts cleanly
	app.openConflicts()
	app.handleConflicts(ActionBack)
	if app.screen != ScreenHome {
		t.Fatalf("expected B to exit ScreenConflicts, got %v", app.screen)
	}
}

func TestHomeGridAndListNavigationAndMultiResRender(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = "http://127.0.0.1:1"
	cfg.Token = "tok"
	if cfg.HomeLayout != "grid" {
		t.Fatalf("expected default HomeLayout=grid, got %q", cfg.HomeLayout)
	}

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertPlatforms([]store.Platform{
		{ID: 1, Slug: "gba", Name: "Game Boy Advance", RocknixDir: "gba", RomCount: 234},
		{ID: 2, Slug: "psx", Name: "PlayStation", RocknixDir: "psx", RomCount: 2},
		{ID: 3, Slug: "gb", Name: "Game Boy", RocknixDir: "gb", RomCount: 1},
		{ID: 4, Slug: "n64", Name: "Nintendo 64", RocknixDir: "n64", RomCount: 1},
		{ID: 5, Slug: "psp-minis", Name: "PSP Minis", RocknixDir: "psp-minis", RomCount: 0},
		{ID: 6, Slug: "gbc", Name: "Game Boy Color", RocknixDir: "gbc", RomCount: 174},
	})

	client := romm.NewClient(cfg.ServerURL, false)
	mgr := syncer.NewManager(cfg, client, st)
	app, err := NewApp(cfg, st, client, mgr)
	if err != nil {
		t.Fatal(err)
	}

	// Default 640x480 Grid (3 cols x 3 rows, 10 total tiles: Recent + Search + 6 platforms + Downloaded + Settings -> 4 rows scrollable!)
	app.canvas = gfx.NewCanvas(640, 480, app.fonts)
	if app.homeGridCols() != 3 || app.homeGridVisibleRows() != 3 {
		t.Fatalf("expected 3x3 grid on 640x480, got %dx%d", app.homeGridCols(), app.homeGridVisibleRows())
	}
	tiles := app.buildHomeTiles()
	if len(tiles) != 10 || !tiles[0].isRecent || !tiles[1].isSearch || !tiles[8].isDown || !tiles[9].isSet {
		t.Fatalf("unexpected Home tile order: first=%+v second=%+v beforeLast=%+v last=%+v len=%d", tiles[0], tiles[1], tiles[len(tiles)-2], tiles[len(tiles)-1], len(tiles))
	}
	app.render()
	// Scrolling to tile 9 (row 3) must advance scroll to 1
	app.home.cursor = 9
	app.clampHomeScroll()
	if app.home.scroll != 1 {
		t.Fatalf("expected scroll=1 for cursor=9 on 3x3 grid, got %d", app.home.scroll)
	}
	app.render()
	app.home.cursor = 0
	app.home.scroll = 0
	app.screen = ScreenSearch
	app.search = &searchState{
		query:    "poke",
		platByID: map[int]store.Platform{1: {ID: 1, Slug: "gba", Name: "Game Boy Advance", RocknixDir: "gba"}},
		roms:     []store.Rom{{ID: 10, PlatformID: 1, PlatformSlug: "gba", Name: "Pokemon Emerald", FSName: "Pokemon Emerald.gba"}},
	}
	app.render()
	app.screen = ScreenHome
	app.handleHome(ActionRight) // 0 -> 1
	if app.home.cursor != 1 {
		t.Fatalf("expected cursor=1 after Right, got %d", app.home.cursor)
	}
	app.handleHome(ActionDown) // 1 -> 4
	if app.home.cursor != 4 {
		t.Fatalf("expected cursor=4 after Down, got %d", app.home.cursor)
	}
	app.handleHome(ActionLeft) // 4 -> 3
	if app.home.cursor != 3 {
		t.Fatalf("expected cursor=3 after Left, got %d", app.home.cursor)
	}
	app.handleHome(ActionUp) // 3 -> 0
	if app.home.cursor != 0 {
		t.Fatalf("expected cursor=0 after Up, got %d", app.home.cursor)
	}

	// 720x720 (1:1) Grid -> 3x3
	app.canvas = gfx.NewCanvas(720, 720, app.fonts)
	if app.homeGridCols() != 3 || app.homeGridVisibleRows() != 3 {
		t.Fatalf("expected 3x3 grid on 720x720, got %dx%d", app.homeGridCols(), app.homeGridVisibleRows())
	}

	// 1280x720 & 1920x1080 (16:9) Grid -> 4x3
	for _, res := range [][2]int{{1280, 720}, {1920, 1080}} {
		app.canvas = gfx.NewCanvas(res[0], res[1], app.fonts)
		if app.homeGridCols() != 4 || app.homeGridVisibleRows() != 3 {
			t.Fatalf("expected 4x3 grid on %dx%d, got %dx%d", res[0], res[1], app.homeGridCols(), app.homeGridVisibleRows())
		}
		app.render()
	}

	// Render ScreenRecent & Delete ROM modal cleanly
	app.canvas = gfx.NewCanvas(640, 480, app.fonts)
	app.recent = &recentState{
		entries: []syncer.RecentGameEntry{{
			Rom: store.Rom{ID: 10, Name: "Pokemon Emerald", PlatformSlug: "gba"},
			SourceDevice: "Handheld A", IsFromOtherDevice: true, IsLocal: false, HasServerSave: true,
		}},
		menuOpen:  true,
		menuItems: []recentPopupItem{{id: "dl_and_play", label: "Download + Sync Latest Save & Play"}},
	}
	app.screen = ScreenRecent
	app.render()
	app.openDeleteRomModal(store.Rom{ID: 10, Name: "Pokemon Emerald"})
	app.render()
	app.handleDeleteRomModal(ActionBack)
	if app.deleteModal != nil {
		t.Fatal("expected delete modal closed on Back")
	}

	// List mode
	cfg.HomeLayout = "list"
	app.screen = ScreenHome
	app.home.scroll = 0
	app.render()
	app.handleHome(ActionDown)
	if app.home.cursor != 1 {
		t.Fatalf("expected cursor=1 in list mode, got %d", app.home.cursor)
	}

	// Settings Log Viewer render, filter cycle (Y), scroll, and back (B)
	_ = os.MkdirAll(cfg.LogsDir(), 0o755)
	logPath := filepath.Join(cfg.LogsDir(), "app.log")
	lw, err := logging.NewRotatingFileWriter(logPath, 256*1024)
	if err != nil {
		t.Fatal(err)
	}
	defer lw.Close()
	_, _ = lw.Write([]byte("2026/12/27 06:40:00 LaunchGame: rom=\"Crash.gba\" core=mgba\n2026/12/27 06:40:01 RA: [ERROR] [State] Failed to load state\n2026/12/27 06:40:02 sync state uploaded rom=44 slot=slot0\n"))
	app.SetLogWriter(lw)
	app.openSettings()
	app.render()
	// Tab 0: Sync (non-overlapping Auto-Sync controls + Sync Method + Conflict Resolution)
	syncItems := app.settingsItems()
	if len(syncItems) != 10 || syncItems[0].id != "auto_sync_startup" || syncItems[1].id != "auto_sync_reconnect" || syncItems[2].id != "auto_sync_play" || syncItems[3].id != "sync_mode" || syncItems[4].id != "conflict_policy" {
		t.Fatalf("unexpected Sync tab items: %+v", syncItems)
	}
	if syncItems[2].label != "Auto-Sync After Exit Game" {
		t.Fatalf("expected Auto-Sync After Exit Game label, got %q", syncItems[2].label)
	}
	if syncItems[3].val != "Diff (Fast)" {
		t.Fatalf("expected default Sync Method to be Diff (Fast), got %q", syncItems[3].val)
	}
	if syncItems[6].id != "backup_keep" || syncItems[6].val != "Keep 3" {
		t.Fatalf("expected default Backup Retention Keep 3, got %+v", syncItems[6])
	}
	app.settings.cursor = 6
	app.handleSettings(ActionConfirm) // 3 -> 5
	if app.cfg.BackupKeepCount != 5 {
		t.Fatalf("expected 3->5, got %d", app.cfg.BackupKeepCount)
	}
	app.handleSettings(ActionConfirm) // 5 -> 1
	if app.cfg.BackupKeepCount != 1 {
		t.Fatalf("expected 5->1, got %d", app.cfg.BackupKeepCount)
	}
	app.handleSettings(ActionConfirm) // 1 -> 3
	if app.cfg.BackupKeepCount != 3 {
		t.Fatalf("expected 1->3, got %d", app.cfg.BackupKeepCount)
	}
	for _, it := range syncItems {
		if it.label == "Auto-Sync Mode" {
			t.Fatalf("expected overlapping 'Auto-Sync Mode' removed")
		}
	}
	// Tab 1: Play & BIOS
	app.handleSettings(ActionR1)
	if app.settings.tab != 1 || app.settingsItems()[0].id != "play_mode" {
		t.Fatalf("unexpected Play & BIOS tab: tab=%d items=%+v", app.settings.tab, app.settingsItems())
	}
	app.render()
	// Tab 2: Display & Input
	app.handleSettings(ActionR1)
	if app.settings.tab != 2 || app.settingsItems()[1].id != "button_layout" {
		t.Fatalf("unexpected Display & Input tab: tab=%d items=%+v", app.settings.tab, app.settingsItems())
	}
	app.render()
	// Tab 3: Account & Logs
	app.handleSettings(ActionR1)
	accItems := app.settingsItems()
	if app.settings.tab != 3 || accItems[4].id != "view_logs" {
		t.Fatalf("unexpected Account & Logs tab: tab=%d items=%+v", app.settings.tab, accItems)
	}
	app.render()
	app.activateSettingByID("view_logs") // View App & Debug Logs
	if !app.settings.showLogs || len(app.settings.logLines) != 3 {
		t.Fatalf("expected 3 log lines in viewer, got show=%v lines=%d", app.settings.showLogs, len(app.settings.logLines))
	}
	app.render()
	app.handleSettings(ActionY) // ERR/WARN filter
	if app.settings.logFilter != 1 || len(app.settings.logLines) != 1 {
		t.Fatalf("expected 1 ERR/WARN line after Y filter, got filter=%d lines=%d", app.settings.logFilter, len(app.settings.logLines))
	}
	app.render()
	app.handleSettings(ActionBack)
	if app.settings.showLogs {
		t.Fatal("expected B to close log viewer")
	}

	// Render BIOS & Cores screen (both tabs)
	app.bios = &biosState{
		tab: 0,
		biosEntries: []syncer.BIOSEntry{
			{FileName: "gba_bios.bin", PlatformName: "GBA", Status: syncer.BIOSDiff, HasLocal: true, LocalCRC: "BAAE187F", HasServer: true, ServerCRC: "B6FA50C5", UsedByCores: []string{"mgba"}},
		},
		coreEntries: []syncer.CoreCompatEntry{
			{Core: "mgba", PlatformName: "GBA", LocalVersion: "0.10-dev", ServerVersion: "0.10-dev", LocalRAVersion: "1.22.2", Installed: true, BIOSStatus: syncer.BIOSDiff, BIOSDetail: "gba_bios.bin", Status: "BIOS DIFF"},
		},
	}
	app.screen = ScreenBIOSCompat
	app.render()
	app.handleBIOSCompat(ActionR1)
	if app.bios.tab != 1 {
		t.Fatalf("expected BIOS tab switched to Cores (1), got %d", app.bios.tab)
	}
	app.render()

	// Conflict detailed confirm popup for SKIP (must NOT silently switch to REPLACE SERVER!)
	app.mgr.SetConflicts([]syncer.SyncConflict{{
		Kind: "save", RomID: 1, RomName: "Emerald", PlatformDir: "gba",
		SlotKey: "autosave", FileName: "Emerald.srm", LocalSize: 32768, ServerID: 5, ServerSize: 32768,
	}})
	app.openConflicts()
	app.handleConflicts(ActionConfirm) // default choice is SKIP
	if app.conflict.confirmMode != confirmSingle || app.conflict.choices[0] != syncer.ChoiceSkip {
		t.Fatalf("expected SKIP confirm popup, got mode=%v choice=%v", app.conflict.confirmMode, app.conflict.choices[0])
	}
	app.render()
	app.handleConflicts(ActionBack)

	// Render pre-launch BIOS compat modal & state load error modal
	app.compatModal = &compatLaunchModal{
		warn: &syncer.CompatWarning{
			Severity: "bios_syncable", Badge: "BIOS DIFF", Title: "BIOS Mismatch",
			Detail: "gba_bios.bin differs on server.", SyncableBIOS: []syncer.BIOSEntry{{FileName: "gba_bios.bin"}},
		},
	}
	app.render()
	app.compatModal = nil
	app.stateErrModal = &stateErrModalState{Reason: "Friendly error"}
	app.render()
	app.stateErrModal = &stateErrModalState{
		Title:               "Save State Missing on Server",
		Reason:              "Server state #205 no longer exists.",
		BrokenServerStateID: 205,
		BrokenRomID:         5,
	}
	if opts := app.stateErrModalOptions(); len(opts) != 3 || opts[0] != "Delete Broken Server Entry" {
		t.Fatalf("unexpected broken server state modal options: %+v", opts)
	}
	app.render()
	app.stateErrModal = nil

	// Home exit confirmation modal: B opens modal, B cancels, B+A exits.
	app.running = true
	app.screen = ScreenHome
	app.handleHome(ActionBack)
	if !app.home.confirmExit || !app.running {
		t.Fatalf("expected B on Home to open exit confirm modal without quitting immediately")
	}
	app.render()
	app.handleHome(ActionBack)
	if app.home.confirmExit || !app.running {
		t.Fatalf("expected B in exit modal to cancel")
	}
	app.handleHome(ActionBack)
	app.handleHome(ActionConfirm)
	if app.running {
		t.Fatalf("expected A in exit modal to exit app")
	}

	// Play Button Mode reflects in Game Detail top action label.
	_ = st.UpsertRoms([]store.Rom{{ID: 99, PlatformID: 1, PlatformSlug: "gba", Name: "Test ROM"}})
	_ = st.UpsertLocalRom(store.LocalRom{RomID: 99, PlatformDir: "gba", LocalPath: filepath.Join(tmp, "Test ROM.gba"), RomStem: "Test ROM"})
	app.cfg.PlayButtonMode = "latest_state_all"
	app.openDetail(99, false)
	if len(app.detail.actions) == 0 || app.detail.actions[0].label != "Play (Latest State)" {
		t.Fatalf("expected Play (Latest State), got %+v", app.detail.actions)
	}
	app.cfg.PlayButtonMode = "latest_state_local"
	app.openDetail(99, false)
	if app.detail.actions[0].label != "Play (Local State)" {
		t.Fatalf("expected Play (Local State), got %+v", app.detail.actions[0])
	}
	for _, act := range app.detail.actions {
		if act.id == "states" {
			t.Fatalf("expected legacy 'states' action removed from Game Detail, got %+v", app.detail.actions)
		}
	}
	if acts := buildSavePopupActions(syncer.SaveSlotEntry{Slot: "autosave", HasLocal: true}); len(acts) == 0 || acts[0].id != "load_play" || acts[0].label != "Load & Play Save" {
		t.Fatalf("expected 'Load & Play Save' as #1 battery save popup action, got %+v", acts)
	}

	app.detail.syncStatus = &syncer.RomSyncStatus{
		SaveBadge:               syncer.BadgeSynced,
		ServerSaveName:          "autosave",
		ServerSaveTime:          time.Now(),
		LatestSaveDevice:        "Handheld A",
		StateBadge:              syncer.BadgeLocalNewer,
		LocalLatestStateLabel:   "Slot 0",
		LocalLatestStateTime:    time.Now(),
		LocalDeviceName:         "Handheld B",
		LocalSaveName:           "autosave",
		LocalSaveTime:           time.Now(),
		ServerLatestStateLabel:  "Auto State",
		ServerLatestStateTime:   time.Now().Add(-time.Hour),
		ServerLatestStateDevice: "Handheld A",
	}
	app.screen = ScreenDetail
	app.render()

	// Recent Play popup label follows PlayButtonMode.
	app.recent = &recentState{
		entries: []syncer.RecentGameEntry{{Rom: store.Rom{ID: 99, Name: "Test ROM"}, IsLocal: true}},
	}
	app.cfg.PlayButtonMode = "latest_state_all"
	app.handleRecent(ActionConfirm)
	if len(app.recent.menuItems) == 0 || app.recent.menuItems[0].label != "Continue Playing (Latest State)" {
		t.Fatalf("expected Recent popup to follow PlayButtonMode, got %+v", app.recent.menuItems)
	}
	app.recent.menuOpen = false
	app.cfg.PlayButtonMode = "save"
	app.handleRecent(ActionConfirm)
	if app.recent.menuItems[0].label != "Continue Playing (Sync Save)" {
		t.Fatalf("expected Continue Playing (Sync Save), got %+v", app.recent.menuItems[0])
	}

	// Render unified Battery Saves & Save States tabs cleanly.
	app.screen = ScreenSaves
	app.saves = &savesState{
		rom: store.Rom{ID: 99, Name: "Test ROM"},
		tab: 0,
		entries: []syncer.SaveSlotEntry{{
			Slot: "autosave", IsActive: true, HasLocal: true, HasServer: true, ServerID: 98,
			Badge: syncer.BadgeSynced, IsBrowserSave: true, DeviceLabel: "Web (Chrome)",
			LocalSize: 512, ServerSize: 512, LocalCore: "mgba", ServerCore: "mgba",
		}},
		stateEntries: []syncer.StateEntry{{
			SlotKey: "slot0", DisplayName: "Slot 0", HasLocal: true, HasServer: true, ServerID: 245,
			InSync: true, DeviceLabel: "Handheld A", LocalCore: "mgba", ServerCore: "mgba",
		}},
	}
	app.render()
	app.saves.tab = 1
	app.render()

	// cachedImage invalidates immediately when file contents change on disk.
	imgPath := filepath.Join(tmp, "thumb.png")
	writeTestPNG := func(colR uint8) {
		im := gfx.NewCanvas(8, 8, app.fonts)
		im.Clear(color.RGBA{colR, 0, 0, 255})
		var buf bytes.Buffer
		_ = png.Encode(&buf, im.Img)
		_ = os.WriteFile(imgPath, buf.Bytes(), 0o644)
	}
	writeTestPNG(10)
	im1 := app.cachedImage(imgPath)
	if im1 == nil {
		t.Fatal("expected first image loaded")
	}
	time.Sleep(5 * time.Millisecond)
	writeTestPNG(240)
	im2 := app.cachedImage(imgPath)
	if im2 == nil {
		t.Fatal("expected overwritten image loaded")
	}
	r1, _, _, _ := im1.At(0, 0).RGBA()
	r2, _, _, _ := im2.At(0, 0).RGBA()
	if r1 == r2 {
		t.Fatalf("expected cachedImage to refresh after overwrite, got same pixel R=%d", r1)
	}

	// Verify Up/Down cursors clamp at top (0) and bottom (len-1) without wrapping around.
	app.recent = &recentState{
		entries: []syncer.RecentGameEntry{
			{Rom: store.Rom{ID: 1, Name: "A"}},
			{Rom: store.Rom{ID: 2, Name: "B"}},
		},
	}
	app.screen = ScreenRecent
	app.handleRecent(ActionUp)
	if app.recent.cursor != 0 {
		t.Fatalf("expected recent cursor clamped at 0, got %d", app.recent.cursor)
	}
	app.handleRecent(ActionDown)
	app.handleRecent(ActionDown)
	if app.recent.cursor != 1 {
		t.Fatalf("expected recent cursor clamped at 1, got %d", app.recent.cursor)
	}

	app.openSettings()
	app.settings.tab = 0
	app.settings.cursor = 0
	app.handleSettings(ActionUp)
	if app.settings.cursor != 0 {
		t.Fatalf("expected settings cursor clamped at 0, got %d", app.settings.cursor)
	}
	lastSet := len(app.settingsItems()) - 1
	app.settings.cursor = lastSet
	app.handleSettings(ActionDown)
	if app.settings.cursor != lastSet {
		t.Fatalf("expected settings cursor clamped at %d, got %d", lastSet, app.settings.cursor)
	}

	app.detail = &detailState{
		rom:     &store.Rom{ID: 1, Name: "A"},
		actions: []detailAction{{id: "play", label: "Play"}, {id: "saves", label: "Saves"}},
	}
	app.handleDetail(ActionUp)
	if app.detail.cursor != 0 {
		t.Fatalf("expected detail cursor clamped at 0, got %d", app.detail.cursor)
	}
	app.handleDetail(ActionDown)
	app.handleDetail(ActionDown)
	if app.detail.cursor != 1 {
		t.Fatalf("expected detail cursor clamped at 1, got %d", app.detail.cursor)
	}

	// Verify Home Settings tile has no OPEN badge and platform tile switches QUEUE <-> LOCAL.
	app.home.platforms = []store.Platform{
		{ID: 1, Slug: "gba", Name: "GBA", RomCount: 5, LocalCount: 1, PendingCount: 2},
	}
	homeTiles := app.buildHomeTiles()
	var gbaTile, setTile homeTile
	for _, tl := range homeTiles {
		if tl.plat.ID == 1 {
			gbaTile = tl
		}
		if tl.isSet {
			setTile = tl
		}
	}
	if setTile.badge != "" {
		t.Fatalf("expected Settings tile badge empty, got %q", setTile.badge)
	}
	if gbaTile.badge != "2 QUEUE" || !gbaTile.badgeWarn || gbaTile.badgeOk {
		t.Fatalf("expected 2 QUEUE warning badge, got %+v", gbaTile)
	}
	app.home.platforms[0].PendingCount = 0
	for _, tl := range app.buildHomeTiles() {
		if tl.plat.ID == 1 {
			if tl.badge != "1 LOCAL" || !tl.badgeOk || tl.badgeWarn {
				t.Fatalf("expected 1 LOCAL ok badge after queue cleared, got %+v", tl)
			}
		}
	}
	// Render header with bgSyncing=true to verify SYNCING pill renders without panicking.
	app.mu.Lock()
	app.bgSyncing = true
	app.mu.Unlock()
	app.drawHeader("RomM-Sync")
}

func TestStartupSyncDisabledDoesNotTriggerOnColdStart(t *testing.T) {
	var syncHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/heartbeat":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"SYSTEM":{"VERSION":"5.0.0"}}`))
		case "/api/platforms", "/api/firmware", "/api/saves", "/api/states", "/api/sync/negotiate":
			syncHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	tmp := t.TempDir()
	cfg := config.Default(tmp)
	cfg.ServerURL = srv.URL
	cfg.Token = "tok"
	cfg.AutoSyncOnStartup = false
	cfg.AutoSyncOnReconnect = true
	cfg.BIOSSyncMode = "2way"
	cfg.RomsDir = filepath.Join(tmp, "roms")
	cfg.SaveStatesDir = filepath.Join(tmp, "savestates")
	cfg.BIOSDir = filepath.Join(tmp, "bios")

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Enqueue a pending op to verify even with pending ops, startup sync OFF does not fire on cold start.
	_ = st.UpsertPendingOp(store.PendingOp{Kind: "save", RomID: 1, PlatformDir: "gba", SlotKey: "autosave", LocalPath: filepath.Join(tmp, "x.srm")})

	client := romm.NewClient(srv.URL, false)
	client.SetBearerToken("tok")
	mgr := syncer.NewManager(cfg, client, st)
	app, err := NewApp(cfg, st, client, mgr)
	if err != nil {
		t.Fatal(err)
	}

	app.probeAndMaybeSync(true)
	time.Sleep(150 * time.Millisecond)

	if app.isBusy() {
		t.Fatalf("expected app not busy when AutoSyncOnStartup is false")
	}
	if got := syncHits.Load(); got != 0 {
		t.Fatalf("expected 0 catalog/BIOS/save sync calls when AutoSyncOnStartup is false, got %d", got)
	}
	if !mgr.IsOnline() {
		t.Fatalf("expected initial heartbeat probe to mark app online")
	}
}
