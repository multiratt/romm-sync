package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"romm-sync/internal/config"
	"romm-sync/internal/downloader"
	"romm-sync/internal/logging"
	"romm-sync/internal/platform"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
	"romm-sync/internal/updater"
	"romm-sync/internal/version"
	"romm-sync/internal/ui/gfx"
	"romm-sync/internal/ui/sdl2"
)

const (
	DefaultScreenW = 640
	DefaultScreenH = 480
)

var (
	colBg       = color.RGBA{13, 17, 23, 255}
	colPanel    = color.RGBA{22, 27, 36, 255}
	colCard     = color.RGBA{33, 40, 52, 255}
	colCardSel  = color.RGBA{46, 64, 92, 255}
	colBorder   = color.RGBA{56, 68, 88, 255}
	colAccent   = color.RGBA{88, 196, 221, 255}
	colBlue     = color.RGBA{37, 99, 235, 255}
	colSuccess  = color.RGBA{46, 160, 102, 255}
	colWarn     = color.RGBA{227, 165, 58, 255}
	colWarnDim  = color.RGBA{120, 72, 42, 255}
	colDanger   = color.RGBA{218, 79, 73, 255}
	colText     = color.RGBA{235, 240, 246, 255}
	colMuted    = color.RGBA{142, 155, 174, 255}
	colOverlay  = color.RGBA{0, 0, 0, 195}
	colHeaderBg = color.RGBA{18, 23, 31, 255}
)

type ScreenID int

const (
	ScreenSetup ScreenID = iota
	ScreenHome
	ScreenRecent
	ScreenSearch
	ScreenGames
	ScreenDetail
	ScreenStates
	ScreenSaves
	ScreenConflicts
	ScreenSettings
	ScreenBIOSCompat
	ScreenInputControls
)

type compatLaunchModal struct {
	req    syncer.LaunchRequest
	warn   *syncer.CompatWarning
	cursor int
}

type stateErrModalState struct {
	Title               string
	Reason              string
	LastReq             syncer.LaunchRequest
	CanRetryHLE         bool
	HideContinueSave    bool
	BrokenServerStateID int
	BrokenRomID         int
	Cursor              int
}

type deleteRomModal struct {
	rom    store.Rom
	cursor int // 0=ROM only (keep saves), 1=ROM+local saves, 2=Cancel
}

type App struct {
	cfg    *config.Config
	store  *store.Store
	client *romm.Client
	dl        *downloader.Downloader
	mgr       *syncer.Manager
	logWriter *logging.RotatingFileWriter

	display *sdl2.Display
	canvas  *gfx.Canvas
	fonts   *gfx.FontBank
	input   InputMapper

	screen  ScreenID
	stack   []ScreenID
	osk     *OSK
	running bool

	mu             sync.Mutex
	busy           bool
	busyTitle      string
	busyDetail     string
	busyFrac       float64
	busyCancel     context.CancelFunc
	toastText      string
	toastUntil     time.Time
	toastColor     color.RGBA
	pendingCnt     int
	bgSyncing      bool
	bgSyncPending  bool
	imgCache       map[string]image.Image
	inFlightCovers map[int]bool
	coverSem       chan struct{}
	lastProbe       time.Time
	lastStatusTick  time.Time
	lastUpdateCheck time.Time
	battery        *rocknix.BatteryMonitor
	dirty          bool

	// Thread-safe UI transitions requested by background goroutines
	pendingPop               bool
	pendingOpenConflicts     bool
	pendingRefreshHome       bool
	pendingRefreshActiveView bool
	conflictPrompt           bool
	conflictPromptCount  int
	conflictPromptDetail string

	// Screens
	setup    *setupState
	home     *homeState
	recent   *recentState
	search   *searchState
	games    *gamesState
	detail   *detailState
	states   *statesState
	saves    *savesState
	conflict *conflictState
	settings *settingsState
	inputUI  *inputScreenState
	bios     *biosState

	// Shared modals
	deleteModal   *deleteRomModal
	romFileModal  *romFileModalState
	compatModal   *compatLaunchModal
	stateErrModal *stateErrModalState
	updateModal   *updateModalState
	lastUpdateInfo *updater.ReleaseInfo
	pendingUpdateBin string

	// Launch handoff (executed on main locked OS thread)
	pendingLaunch *syncer.LaunchRequest
}

func NewApp(cfg *config.Config, st *store.Store, client *romm.Client, mgr *syncer.Manager) (*App, error) {
	fonts, err := gfx.LoadEmbeddedFonts()
	if err != nil {
		return nil, err
	}
	dl := downloader.New(client, st, downloader.Options{
		ExtractArchives: cfg.ExtractArchives,
		Paths:           mgr.Paths(),
		SkipGamelist:    !platform.Detect().GamelistSupport,
	})
	a := &App{
		cfg:            cfg,
		store:          st,
		client:         client,
		dl:             dl,
		mgr:            mgr,
		fonts:          fonts,
		canvas:         gfx.NewCanvas(DefaultScreenW, DefaultScreenH, fonts),
		imgCache:       map[string]image.Image{},
		inFlightCovers: map[int]bool{},
		coverSem:       make(chan struct{}, 2),
		battery:        rocknix.NewBatteryMonitor(10 * time.Second),
		dirty:          true,
		setup:          newSetupState(cfg),
		home:           &homeState{},
		recent:         &recentState{},
		search:         &searchState{},
		games:          &gamesState{},
		detail:         &detailState{},
		states:         &statesState{},
		saves:          &savesState{},
		conflict:       &conflictState{},
		settings:       &settingsState{},
		bios:           &biosState{},
	}
	if cfg.IsConfigured() {
		a.screen = ScreenHome
		a.reloadHome()
	} else {
		a.screen = ScreenSetup
		a.startPhoneSetupServer()
	}
	a.refreshPendingCount()
	return a, nil
}

func (a *App) SetLogWriter(w *logging.RotatingFileWriter) {
	a.mu.Lock()
	a.logWriter = w
	a.mu.Unlock()
}

func (a *App) openDisplayAndSyncCanvas() (*sdl2.Display, error) {
	windowed := os.Getenv("ROMM_WINDOWED") == "1"
	disp, err := sdl2.OpenDisplay("RomM-Sync", DefaultScreenW, DefaultScreenH, windowed)
	if err != nil {
		return nil, err
	}
	lw, lh := int(disp.Width), int(disp.Height)
	if a.canvas == nil || a.canvas.W != lw || a.canvas.H != lh {
		a.canvas = gfx.NewCanvas(lw, lh, a.fonts)
	}
	a.display = disp
	a.refreshInputLayout()
	return disp, nil
}

func (a *App) refreshInputLayout() {
	var names, mappings []string
	if a.display != nil {
		names = a.display.ControllerNames
		mappings = a.display.ControllerMappings
	}
	prof := a.cfg.EffectiveInputProfile(names)
	layoutMode := prof.ButtonLayout
	if layoutMode == "" {
		layoutMode = a.cfg.ButtonLayout
	}
	swap := ResolveSwapAB(layoutMode, a.cfg.DeviceName, names, mappings)
	a.input.SwapAB = swap
	a.input.NavMap = prof.NavMap
	log.Printf("Input layout: profile=%s mode=%s model=%q swapAB=%v navBinds=%d controllers=%v", a.cfg.EffectiveProfileKey(names), layoutMode, a.cfg.DeviceName, swap, len(prof.NavMap), names)
}

func (a *App) Run() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	disp, err := a.openDisplayAndSyncCanvas()
	if err != nil {
		return err
	}
	a.display = disp
	defer func() {
		a.stopSetupServer()
		a.stopSetupPoll()
		if a.display != nil {
			a.display.Close()
			a.display = nil
		}
	}()

	a.running = true
	a.render()
	if err := a.display.Present(a.canvas.Img); err != nil {
		log.Printf("ERROR: initial Present failed: %v", err)
	} else {
		log.Printf("First frame presented (%dx%d)", a.canvas.W, a.canvas.H)
	}
	a.dirty = false

	// Initial non-blocking probe + optional auto-sync on startup.
	if a.cfg.IsConfigured() {
		go a.probeAndMaybeSync(true)
	}
	a.lastUpdateCheck = time.Now()
	go a.checkForAppUpdate(false)

	for a.running {
		// Apply any thread-safe navigation requests from background goroutines.
		a.drainPendingNav()

		// Handle pending synchronous game launch on main locked OS thread.
		if a.pendingLaunch != nil {
			req := *a.pendingLaunch
			a.pendingLaunch = nil
			if !req.SkipCompatCheck {
				if warn := a.mgr.CheckLaunchCompatibility(context.Background(), req.RomID, req.LoadState, a.mgr.IsOnline()); warn != nil {
					a.compatModal = &compatLaunchModal{req: req, warn: warn, cursor: 0}
					a.dirty = true
					continue
				}
			}
			a.runGameSync(req)
			a.dirty = true
			continue
		}

		// Background connectivity probe: 45s when already online, 15s when offline to reconnect promptly.
		probeInterval := 45 * time.Second
		if !a.mgr.IsOnline() {
			probeInterval = 15 * time.Second
		}
		if a.cfg.IsConfigured() && time.Since(a.lastProbe) >= probeInterval && !a.isBusy() {
			a.lastProbe = time.Now()
			go a.probeAndMaybeSync(false)
		}

		// Refresh clock/battery every 30s even when idle (saves handheld CPU wakeups).
		if (a.cfg.ShowHeaderClock || a.cfg.ShowHeaderBattery) && time.Since(a.lastStatusTick) >= 30*time.Second {
			a.lastStatusTick = time.Now()
			a.markDirty()
		}

		// Background update check every 15 minutes while app stays open.
		if time.Since(a.lastUpdateCheck) >= 15*time.Minute && !a.isBusy() && a.updateModal == nil {
			a.lastUpdateCheck = time.Now()
			go a.checkForAppUpdate(false)
		}

		now := a.display.Lib.GetTicks()
		waitMS := int32(250)
		a.mu.Lock()
		activeAnim := a.busy || (a.toastText != "" && time.Now().Before(a.toastUntil))
		a.mu.Unlock()
		if activeAnim || a.input.HasHeldRepeat() {
			waitMS = 33
		}
		ev, ok := a.display.Lib.WaitEventTimeout(waitMS)
		if ok {
			a.processSDLEvent(ev, now)
			for {
				nev, nok := a.display.Lib.PollEvent()
				if !nok {
					break
				}
				a.processSDLEvent(nev, a.display.Lib.GetTicks())
			}
		} else if act := a.input.PollRepeat(now); act != ActionNone {
			a.handleAction(act)
			a.dirty = true
		}

		a.mu.Lock()
		toastActive := a.toastText != "" && time.Now().Before(a.toastUntil)
		if a.toastText != "" && !toastActive {
			a.toastText = ""
			a.dirty = true
		}
		needDraw := a.dirty || a.busy
		a.dirty = false
		a.mu.Unlock()

		if needDraw {
			a.render()
			if err := a.display.Present(a.canvas.Img); err != nil {
				log.Printf("ERROR: Present failed: %v", err)
			}
		}
	}
	return nil
}

func (a *App) processSDLEvent(ev sdl2.Event, now uint32) {
	switch ev.Type {
	case sdl2.WINDOWEVENT:
		a.dirty = true
	case sdl2.CONTROLLERDEVICEADDED, sdl2.CONTROLLERDEVICEREMOVED, sdl2.JOYDEVICEADDED, sdl2.JOYDEVICEREMOVED:
		if a.display != nil && a.display.HandleDeviceEvent(ev) {
			a.refreshInputLayout()
			a.dirty = true
		}
		return
	}
	if a.screen == ScreenInputControls && a.interceptInputControlsSDLEvent(ev) {
		a.dirty = true
		return
	}
	hasGC := a.display != nil && len(a.display.Controllers) > 0
	act := a.input.MapEvent(ev, now, hasGC)
	if act != ActionNone {
		a.handleAction(act)
		a.dirty = true
	}
}

func (a *App) runGameSync(req syncer.LaunchRequest) {
	romObj, _ := a.store.GetRom(req.RomID)
	lrObj, _ := a.store.GetLocalRom(req.RomID)
	platDir := ""
	core := ""
	if lrObj != nil {
		platDir = lrObj.PlatformDir
		core = a.mgr.ActiveCoreFor(lrObj.PlatformDir, filepath.Base(lrObj.LocalPath), lrObj.CoreOverride)
	}

	if a.display != nil {
		names := append([]string(nil), a.display.ControllerNames...)
		mappings := append([]string(nil), a.display.ControllerMappings...)
		p1Idx, p1Name := config.SelectPlayer1Controller(a.cfg.P1ControllerMode, names)
		req.ControllerNames = names
		req.Player1Index = p1Idx
		req.Player1Name = p1Name
		p1Names := names
		p1Maps := mappings
		if p1Idx >= 0 && p1Idx < len(mappings) {
			req.Player1SDLMapping = mappings[p1Idx]
			p1Names = []string{p1Name}
			p1Maps = []string{mappings[p1Idx]}
		}
		req.Player1SwapAB = ResolveSwapAB(a.cfg.EffectiveInputProfile(names).ButtonLayout, a.cfg.DeviceName, p1Names, p1Maps)
	}
	req.BeforeLaunch = func() {
		if a.display != nil {
			a.display.Close()
			a.display = nil
		}
	}
	req.AfterLaunch = func() {
		for attempt := 0; attempt < 5; attempt++ {
			d, err := a.openDisplayAndSyncCanvas()
			if err == nil {
				a.display = d
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
		log.Printf("ERROR: failed to reopen SDL2 display after game exit")
		a.running = false
	}
	if romObj != nil && lrObj != nil {
		req.OnInGameMenuWithCore = func(effectiveCore string, session rocknix.SessionStateContext) rocknix.InGameChoice {
			c := effectiveCore
			if c == "" {
				c = core
			}
			return a.showInGameMenu(*romObj, platDir, c, session)
		}
	}

	req.DeferPostExitSync = true
	outcome, err := a.mgr.LaunchWithSync(context.Background(), req)
	a.refreshPendingCount()
	a.reloadHome()
	if a.detail != nil && a.detail.rom != nil {
		a.openDetail(a.detail.rom.ID, false)
	}
	if a.screen == ScreenStates && a.states != nil {
		a.refreshStatesList()
	}
	if a.screen == ScreenSaves && a.saves != nil {
		a.refreshSavesList()
	}
	if err != nil {
		var miss *syncer.MissingServerStateError
		if errors.As(err, &miss) {
			log.Printf("launch missing server state rom=%d state=%d: %v", miss.RomID, miss.StateID, err)
			a.mu.Lock()
			a.stateErrModal = &stateErrModalState{
				Title:               "Save State Missing on Server",
				Reason:              fmt.Sprintf("Server state #%d no longer exists on RomM's disk. Remove this broken entry or continue from your game save.", miss.StateID),
				LastReq:             req,
				BrokenServerStateID: miss.StateID,
				BrokenRomID:         miss.RomID,
				Cursor:              0,
			}
			a.dirty = true
			a.mu.Unlock()
			return
		}
		log.Printf("launch failed rom=%d: %v", req.RomID, err)
		a.mu.Lock()
		a.stateErrModal = &stateErrModalState{
			Title:            "Could Not Launch Game",
			Reason:           err.Error(),
			LastReq:          req,
			HideContinueSave: req.LoadState == nil,
			Cursor:           0,
		}
		a.dirty = true
		a.mu.Unlock()
		return
	}
	corePrefix := ""
	if outcome.SwitchedCoreTo != "" {
		corePrefix = "Core->" + outcome.SwitchedCoreTo + " | "
	}
	switch {
	case outcome.StateLoadError != "":
		log.Printf("state load failed after retry: %s", outcome.StateLoadError)
		a.mu.Lock()
		a.stateErrModal = &stateErrModalState{
			Reason:  "This save state isn't compatible with the current emulator setup. You can continue from your normal game save instead.",
			LastReq: req,
			Cursor:  0,
		}
		a.dirty = true
		a.mu.Unlock()
	case outcome.Result.UserQuitNoSave:
		a.showToast("Quit game (no save/sync)", colMuted, 2*time.Second)
	case outcome.Queued > 0:
		if a.cfg.AutoSyncOnPlay {
			a.startBackgroundQueueSync()
		} else {
			a.showToast(fmt.Sprintf("%sQueued %d save/state change(s)", corePrefix, outcome.Queued), colWarn, 3*time.Second)
		}
	case len(outcome.SyncResult.Conflicts) > 0:
		a.notifyConflicts(outcome.SyncResult.Conflicts)
	case len(outcome.SyncResult.Errors) > 0:
		a.showToast(corePrefix+"Sync error: "+outcome.SyncResult.Errors[0], colDanger, 5*time.Second)
	case outcome.SyncResult.Uploaded > 0 || outcome.SyncResult.Downloaded > 0:
		a.showToast(fmt.Sprintf("%sSynced: ↑%d ↓%d", corePrefix, outcome.SyncResult.Uploaded, outcome.SyncResult.Downloaded), colSuccess, 3*time.Second)
	case outcome.SwitchedCoreTo != "":
		a.showToast("Core auto-switched to "+outcome.SwitchedCoreTo, colAccent, 3*time.Second)
	case outcome.Offline:
		a.showToast("Played offline (no changes)", colMuted, 2*time.Second)
	default:
		if a.cfg.AutoSyncOnPlay {
			pend, _ := a.store.CountPendingOps()
			pendSessions, _ := a.store.CountPendingPlaySessions()
			if pend > 0 || pendSessions > 0 {
				a.startBackgroundQueueSync()
				return
			}
		}
		a.showToast("Returned from game", colSuccess, 2*time.Second)
	}
}

func (a *App) startBackgroundQueueSync() {
	a.mu.Lock()
	if a.bgSyncing {
		a.bgSyncPending = true
		a.mu.Unlock()
		return
	}
	a.bgSyncing = true
	a.dirty = true
	a.mu.Unlock()

	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			res := a.mgr.SyncPendingQueue(ctx)
			cancel()
			a.refreshPendingCount()

			a.mu.Lock()
			a.pendingRefreshHome = true
			a.pendingRefreshActiveView = true
			again := a.bgSyncPending
			a.bgSyncPending = false
			if !again {
				a.bgSyncing = false
			}
			a.dirty = true
			a.mu.Unlock()

			if len(res.Conflicts) > 0 {
				a.notifyConflicts(res.Conflicts)
			} else if len(res.Errors) > 0 {
				a.showToast("Queue sync error: "+res.Errors[0], colDanger, 4*time.Second)
			}
			if !again {
				return
			}
		}
	}()
}

func (a *App) probeAndMaybeSync(startup bool) {
	ctx := context.Background()
	online, transitioned := a.mgr.CheckOnline(ctx)
	a.refreshPendingCount()
	if online {
		a.prefetchCurrentScreenCovers()
	}
	a.markDirty()

	shouldSync := false
	if online {
		if startup {
			// When Auto-Sync on App Start is OFF, never fall through to Auto-Sync on Reconnect on cold start.
			shouldSync = a.cfg.AutoSyncOnStartup
		} else if transitioned && a.cfg.AutoSyncOnReconnect {
			pending, _ := a.store.CountPendingOps()
			shouldSync = pending > 0
		}
	}
	if shouldSync {
		a.runTask("Auto Sync", "Syncing with RomM...", func(progress func(string, float64)) {
				if startup {
					progress("Refreshing catalog & platforms...", -1)
					if err := a.mgr.RefreshCatalog(ctx, func(msg string) {
						progress(msg, -1)
					}); err != nil {
						log.Printf("startup catalog refresh error: %v", err)
					} else {
						a.scanLocalLibrary(ctx, func(msg string) {
							progress(msg, -1)
						})
						a.requestReloadHome()
					}
				}
				if startup && a.cfg.BIOSSyncMode != "off" {
					progress("Smart Syncing BIOS / Firmware...", -1)
					dl, up, _, bErrs := a.mgr.SmartSyncAllBIOS(ctx, a.cfg.BIOSSyncMode, func(msg string) {
						progress(msg, -1)
					})
					if len(bErrs) > 0 {
						log.Printf("startup BIOS sync errors: %v", bErrs)
					}
					if dl > 0 || up > 0 {
						a.showToast(fmt.Sprintf("BIOS synced: ↓%d ↑%d", dl, up), colAccent, 2*time.Second)
					}
				}
				res := a.mgr.SyncAll(ctx, func(msg string) {
					progress(msg, -1)
				})
				a.refreshPendingCount()
				a.requestReloadHome()
				if len(res.Conflicts) > 0 {
					a.notifyConflicts(res.Conflicts)
				} else if res.Uploaded > 0 || res.Downloaded > 0 {
					a.showToast(fmt.Sprintf("Auto-sync: ↑%d ↓%d", res.Uploaded, res.Downloaded), colSuccess, 3*time.Second)
				} else if len(res.Errors) > 0 {
					a.showToast("Auto-sync error: "+res.Errors[0], colDanger, 4*time.Second)
				}
			})
	}
}

func (a *App) requestPopScreen() {
	a.mu.Lock()
	a.pendingPop = true
	a.dirty = true
	a.mu.Unlock()
}

func (a *App) requestReloadHome() {
	a.mu.Lock()
	a.pendingRefreshHome = true
	a.dirty = true
	a.mu.Unlock()
}

func (a *App) notifyConflicts(conflicts []syncer.SyncConflict) {
	if len(conflicts) == 0 {
		return
	}
	first := conflicts[0]
	detail := fmt.Sprintf("[%s] %s (%s)", strings.ToUpper(first.Kind), first.RomName, first.SlotKey)
	if len(conflicts) > 1 {
		detail += fmt.Sprintf(" +%d more", len(conflicts)-1)
	}
	a.mu.Lock()
	if a.screen != ScreenConflicts {
		a.conflictPrompt = true
		a.conflictPromptCount = len(conflicts)
		a.conflictPromptDetail = detail
		a.dirty = true
	}
	a.mu.Unlock()
}

func (a *App) drainPendingNav() {
	a.mu.Lock()
	doPop := a.pendingPop
	doRefreshHome := a.pendingRefreshHome
	doRefreshActive := a.pendingRefreshActiveView
	doOpenConflicts := a.pendingOpenConflicts
	a.pendingPop = false
	a.pendingRefreshHome = false
	a.pendingRefreshActiveView = false
	a.pendingOpenConflicts = false
	a.mu.Unlock()

	if doRefreshHome {
		a.reloadHome()
		if a.games != nil {
			a.reloadGames()
		}
		if a.search != nil {
			a.reloadSearch(false)
		}
	}
	if doRefreshActive {
		if a.screen == ScreenDetail && a.detail != nil && a.detail.rom != nil {
			a.openDetail(a.detail.rom.ID, false)
		}
		if a.screen == ScreenStates && a.states != nil {
			a.refreshStatesList()
		}
		if a.screen == ScreenSaves && a.saves != nil {
			a.refreshSavesList()
		}
	}
	if doPop {
		a.popScreen()
	}
	if doOpenConflicts {
		a.openConflicts()
	}
}

func (a *App) isBusy() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.busy
}

func (a *App) markDirty() {
	a.mu.Lock()
	a.dirty = true
	a.mu.Unlock()
}

func (a *App) showToast(msg string, col color.RGBA, dur time.Duration) {
	a.mu.Lock()
	a.toastText = msg
	a.toastColor = col
	a.toastUntil = time.Now().Add(dur)
	a.dirty = true
	a.mu.Unlock()
}

func (a *App) refreshPendingCount() {
	n, _ := a.store.CountPendingOps()
	a.mu.Lock()
	a.pendingCnt = n
	a.dirty = true
	a.mu.Unlock()
}

func (a *App) runTask(title, detail string, fn func(progress func(string, float64))) {
	a.runCancellableTask(title, detail, false, func(_ context.Context, progress func(string, string, float64)) {
		fn(func(msg string, frac float64) {
			progress("", msg, frac)
		})
	})
}

func (a *App) runCancellableTask(title, detail string, cancellable bool, fn func(ctx context.Context, progress func(title, detail string, frac float64))) {
	a.mu.Lock()
	if a.busy {
		active := a.busyTitle
		a.mu.Unlock()
		log.Printf("runCancellableTask skipped (busy=%q): %s", active, title)
		return
	}
	var ctx context.Context
	var cancel context.CancelFunc
	if cancellable {
		ctx, cancel = context.WithCancel(context.Background())
	} else {
		ctx = context.Background()
	}
	a.busy = true
	a.busyTitle = title
	a.busyDetail = detail
	a.busyFrac = -1
	a.busyCancel = cancel
	a.dirty = true
	a.mu.Unlock()

	go func() {
		defer func() {
			if cancel != nil {
				cancel()
			}
			a.mu.Lock()
			a.busy = false
			a.busyCancel = nil
			a.dirty = true
			a.mu.Unlock()
		}()
		fn(ctx, func(newTitle, msg string, frac float64) {
			a.mu.Lock()
			if newTitle != "" {
				a.busyTitle = newTitle
			}
			a.busyDetail = msg
			a.busyFrac = frac
			a.dirty = true
			a.mu.Unlock()
		})
	}()
}

func (a *App) pushScreen(id ScreenID) {
	a.stack = append(a.stack, a.screen)
	a.screen = id
	a.dirty = true
}

func (a *App) popScreen() {
	if len(a.stack) == 0 {
		a.running = false
		return
	}
	a.screen = a.stack[len(a.stack)-1]
	a.stack = a.stack[:len(a.stack)-1]
	if a.screen == ScreenHome {
		a.reloadHome()
	} else if a.screen == ScreenRecent {
		a.refreshRecentList()
	} else if a.screen == ScreenGames {
		a.reloadGames()
	}
	a.dirty = true
}

func (a *App) openOSK(title, initial string, mask bool, onDone func(string)) {
	a.osk = &OSK{
		Title:    title,
		Value:    initial,
		Mask:     mask,
		OnDone:   func(v string) { a.osk = nil; onDone(v); a.dirty = true },
		OnCancel: func() { a.osk = nil; a.dirty = true },
	}
	a.dirty = true
}

func (a *App) cachedImage(path string) image.Image {
	if path == "" {
		return nil
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	key := fmt.Sprintf("%s|%d|%d", path, fi.ModTime().UnixNano(), fi.Size())
	a.mu.Lock()
	img, ok := a.imgCache[key]
	a.mu.Unlock()
	if ok {
		return img
	}
	loaded, err := gfx.LoadImage(path)
	if err != nil {
		return nil
	}
	// Pre-scale oversized cover/thumbnail images once so per-frame BlitImageFit uses fast memcpy.
	scaled := gfx.ScaleImageFit(loaded, 240, 240)
	a.mu.Lock()
	if len(a.imgCache) >= 64 {
		a.imgCache = map[string]image.Image{}
	}
	a.imgCache[key] = scaled
	a.mu.Unlock()
	return scaled
}

// ensureCoverAsync fetches missing ROM cover art into cache/covers/ in the
// background (max 2 concurrent) so covers show immediately when browsing online
// and persist offline.
func (a *App) ensureCoverAsync(r store.Rom) {
	if r.LocalCoverPath != "" {
		if fi, err := os.Stat(r.LocalCoverPath); err == nil && fi.Size() > 0 {
			return
		} else if err == nil && fi.Size() == 0 {
			_ = os.Remove(r.LocalCoverPath)
		}
	}
	if r.CoverURL == "" {
		return
	}
	ext := coverExt(r.CoverURL)
	cachePath := filepath.Join(a.cfg.CacheDir(), "covers", fmt.Sprintf("rom_%d%s", r.ID, ext))
	if fi, err := os.Stat(cachePath); err == nil {
		if fi.Size() > 0 {
			_ = a.store.SetRomLocalCover(r.ID, cachePath)
			a.patchRomCoverInMemory(r.ID, cachePath)
			return
		}
		_ = os.Remove(cachePath)
	}
	if !a.mgr.IsOnline() {
		return
	}

	a.mu.Lock()
	if a.inFlightCovers[r.ID] {
		a.mu.Unlock()
		return
	}
	a.inFlightCovers[r.ID] = true
	a.mu.Unlock()

	go func() {
		a.coverSem <- struct{}{}
		defer func() {
			<-a.coverSem
			a.mu.Lock()
			delete(a.inFlightCovers, r.ID)
			a.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := a.client.DownloadCover(ctx, r.CoverURL, cachePath); err != nil {
			log.Printf("cover download failed for rom %d (%s): %v", r.ID, r.CoverURL, err)
			return
		}
		_ = a.store.SetRomLocalCover(r.ID, cachePath)
		a.patchRomCoverInMemory(r.ID, cachePath)
		a.markDirty()
	}()
}

func (a *App) prefetchCurrentScreenCovers() {
	a.mu.Lock()
	scr := a.screen
	var toFetch []store.Rom
	switch scr {
	case ScreenRecent:
		if a.recent != nil && len(a.recent.entries) > 0 {
			start := maxInt(0, a.recent.cursor-1)
			end := minInt(len(a.recent.entries), a.recent.cursor+3)
			for i := start; i < end; i++ {
				toFetch = append(toFetch, a.recent.entries[i].Rom)
			}
		}
	case ScreenSearch:
		if a.search != nil && len(a.search.roms) > 0 {
			start := maxInt(0, a.search.cursor-1)
			end := minInt(len(a.search.roms), a.search.cursor+3)
			toFetch = append(toFetch, a.search.roms[start:end]...)
		}
	case ScreenGames:
		if a.games != nil && len(a.games.roms) > 0 {
			start := maxInt(0, a.games.cursor-1)
			end := minInt(len(a.games.roms), a.games.cursor+3)
			toFetch = append(toFetch, a.games.roms[start:end]...)
		}
	case ScreenDetail:
		if a.detail != nil && a.detail.rom != nil {
			toFetch = append(toFetch, *a.detail.rom)
		}
	}
	a.mu.Unlock()
	for _, r := range toFetch {
		a.ensureCoverAsync(r)
	}
}

func (a *App) getLocalCoverPath(romID int, fallback string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.detail != nil && a.detail.rom != nil && a.detail.rom.ID == romID && a.detail.rom.LocalCoverPath != "" {
		return a.detail.rom.LocalCoverPath
	}
	if a.games != nil {
		for i := range a.games.roms {
			if a.games.roms[i].ID == romID && a.games.roms[i].LocalCoverPath != "" {
				return a.games.roms[i].LocalCoverPath
			}
		}
	}
	if a.search != nil {
		for i := range a.search.roms {
			if a.search.roms[i].ID == romID && a.search.roms[i].LocalCoverPath != "" {
				return a.search.roms[i].LocalCoverPath
			}
		}
	}
	return fallback
}

func (a *App) patchRomCoverInMemory(romID int, path string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.imgCache, path)
	prefix := path + "|"
	for k := range a.imgCache {
		if strings.HasPrefix(k, prefix) {
			delete(a.imgCache, k)
		}
	}
	if a.games != nil {
		for i := range a.games.roms {
			if a.games.roms[i].ID == romID {
				a.games.roms[i].LocalCoverPath = path
			}
		}
	}
	if a.search != nil {
		for i := range a.search.roms {
			if a.search.roms[i].ID == romID {
				a.search.roms[i].LocalCoverPath = path
			}
		}
	}
	if a.recent != nil {
		for i := range a.recent.entries {
			if a.recent.entries[i].Rom.ID == romID {
				a.recent.entries[i].Rom.LocalCoverPath = path
			}
		}
	}
	if a.detail != nil && a.detail.rom != nil && a.detail.rom.ID == romID {
		a.detail.rom.LocalCoverPath = path
	}
}

func coverExt(u string) string {
	clean := strings.Split(u, "?")[0]
	ext := strings.ToLower(filepath.Ext(clean))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp":
		return ext
	default:
		return ".png"
	}
}

func (a *App) handleAction(act Action) {
	if act == ActionQuit {
		a.running = false
		return
	}
	if a.isBusy() {
		if act == ActionBack {
			a.mu.Lock()
			cancel := a.busyCancel
			if cancel != nil {
				a.busyDetail = "Cancelling..."
				a.dirty = true
			}
			a.mu.Unlock()
			if cancel != nil {
				cancel()
			}
		}
		return
	}
	if a.osk != nil {
		a.osk.Handle(act)
		return
	}
	a.mu.Lock()
	prompt := a.conflictPrompt
	a.mu.Unlock()
	if prompt {
		switch act {
		case ActionConfirm:
			a.mu.Lock()
			a.conflictPrompt = false
			a.mu.Unlock()
			a.openConflicts()
		case ActionBack:
			a.mu.Lock()
			a.conflictPrompt = false
			a.mu.Unlock()
		}
		return
	}
	if a.updateModal != nil {
		a.handleUpdateModal(act)
		return
	}
	if a.stateErrModal != nil {
		a.handleStateErrModal(act)
		return
	}
	if a.compatModal != nil {
		a.handleCompatModal(act)
		return
	}
	if a.deleteModal != nil {
		a.handleDeleteRomModal(act)
		return
	}
	a.mu.Lock()
	rfm := a.romFileModal
	a.mu.Unlock()
	if rfm != nil {
		a.handleRomFileModal(act)
		return
	}
	switch a.screen {
	case ScreenSetup:
		a.handleSetup(act)
	case ScreenHome:
		a.handleHome(act)
	case ScreenRecent:
		a.handleRecent(act)
	case ScreenSearch:
		a.handleSearch(act)
	case ScreenGames:
		a.handleGames(act)
	case ScreenDetail:
		a.handleDetail(act)
	case ScreenStates:
		a.handleStates(act)
	case ScreenSaves:
		a.handleSaves(act)
	case ScreenConflicts:
		a.handleConflicts(act)
	case ScreenSettings:
		a.handleSettings(act)
	case ScreenBIOSCompat:
		a.handleBIOSCompat(act)
	case ScreenInputControls:
		a.handleInputControls(act)
	}
}

func (a *App) stateErrModalOptions() []string {
	if a.stateErrModal == nil {
		return nil
	}
	if a.stateErrModal.BrokenServerStateID > 0 {
		return []string{"Delete Broken Server Entry", "Continue from Game Save", "Close"}
	}
	if a.stateErrModal.HideContinueSave {
		return []string{"Close"}
	}
	return []string{"Continue from Game Save", "Close"}
}

func (a *App) handleStateErrModal(act Action) {
	sm := a.stateErrModal
	opts := a.stateErrModalOptions()
	if sm == nil || len(opts) == 0 {
		a.stateErrModal = nil
		return
	}
	switch act {
	case ActionBack:
		a.stateErrModal = nil
	case ActionUp:
		if sm.Cursor > 0 {
			sm.Cursor--
		}
	case ActionDown:
		if sm.Cursor < len(opts)-1 {
			sm.Cursor++
		}
	case ActionConfirm:
		choice := opts[sm.Cursor]
		req := sm.LastReq
		brokenID := sm.BrokenServerStateID
		a.stateErrModal = nil
		switch choice {
		case "Delete Broken Server Entry":
			if brokenID > 0 {
				a.runTask("Removing Broken Entry", fmt.Sprintf("Deleting server state #%d...", brokenID), func(progress func(string, float64)) {
					if err := a.client.DeleteState(context.Background(), brokenID); err != nil {
						a.showToast("Delete failed: "+err.Error(), colDanger, 4*time.Second)
						return
					}
					if a.saves != nil {
						a.refreshSavesList()
					}
					a.showToast(fmt.Sprintf("Deleted broken server state #%d", brokenID), colSuccess, 3*time.Second)
				})
			}
		case "Continue from Game Save":
			req.LoadState = nil
			req.DisableBIOS = false
			req.BIOSModeOverride = ""
			req.SkipCompatCheck = true
			a.pendingLaunch = &req
		}
	}
}

func (a *App) compatModalOptions() []string {
	cm := a.compatModal
	if cm == nil || cm.warn == nil {
		return nil
	}
	if len(cm.warn.SyncableBIOS) > 0 && a.mgr.IsOnline() {
		return []string{"Sync BIOS from Server & Play", "Play Anyway", "Cancel"}
	}
	return []string{"Play Anyway", "Cancel"}
}

func (a *App) handleCompatModal(act Action) {
	cm := a.compatModal
	opts := a.compatModalOptions()
	if cm == nil || len(opts) == 0 {
		a.compatModal = nil
		return
	}
	switch act {
	case ActionBack:
		a.compatModal = nil
	case ActionUp:
		if cm.cursor > 0 {
			cm.cursor--
		}
	case ActionDown:
		if cm.cursor < len(opts)-1 {
			cm.cursor++
		}
	case ActionConfirm:
		choice := opts[cm.cursor]
		req := cm.req
		warn := cm.warn
		a.compatModal = nil
		req.SkipCompatCheck = true
		switch choice {
		case "Sync BIOS from Server & Play":
			a.runTask("Syncing BIOS", "Downloading matching BIOS...", func(progress func(string, float64)) {
				ctx := context.Background()
				for _, b := range warn.SyncableBIOS {
					progress("Downloading "+b.FileName, -1)
					if err := a.mgr.SyncSingleBIOSFromServer(ctx, b); err != nil {
						a.showToast("BIOS sync failed: "+err.Error(), colDanger, 4*time.Second)
						return
					}
				}
				a.mu.Lock()
				a.pendingLaunch = &req
				a.dirty = true
				a.mu.Unlock()
			})
		case "Play Anyway":
			a.pendingLaunch = &req
		}
	}
}

func (a *App) drawHeaderClockAndBattery(c *gfx.Canvas, rightX int) int {
	x := rightX
	if a.cfg.ShowHeaderClock {
		nowStr := time.Now().Local().Format("15:04")
		tw := a.fonts.MeasureWidth(nowStr, 12, true)
		x -= tw
		c.DrawText(x, 28, nowStr, 12, true, colText)
		x -= 10
	}
	if a.cfg.ShowHeaderBattery {
		if a.battery == nil {
			a.battery = rocknix.NewBatteryMonitor(10 * time.Second)
		}
		info := a.battery.Read()
		if info.Present {
			pctTxt := fmt.Sprintf("%d%%", info.Capacity)
			if info.Charging {
				pctTxt = fmt.Sprintf("+%d%%", info.Capacity)
			}
			tw := a.fonts.MeasureWidth(pctTxt, 11, true)
			x -= tw
			fillCol := colSuccess
			if info.Charging {
				fillCol = colAccent
			} else if info.Capacity < 20 {
				fillCol = colDanger
			} else if info.Capacity <= 40 {
				fillCol = colWarn
			}
			c.DrawText(x, 28, pctTxt, 11, true, fillCol)
			// Battery icon to the left of percentage text
			const iconW = 20
			const iconH = 11
			ix := x - iconW - 6
			iy := 18
			c.StrokeRect(ix, iy, iconW, iconH, 1, colMuted)
			c.FillRect(ix+iconW, iy+3, 2, 5, colMuted)
			innerW := iconW - 4
			fw := innerW * info.Capacity / 100
			if fw < 2 && info.Capacity > 0 {
				fw = 2
			}
			c.FillRect(ix+2, iy+2, fw, iconH-4, fillCol)
			x = ix - 10
		}
	}
	return x
}

func (a *App) drawHeader(title string) {
	c := a.canvas
	c.FillRect(0, 0, c.W, 46, colHeaderBg)
	c.FillRect(0, 45, c.W, 1, colBorder)

	x := a.drawHeaderClockAndBattery(c, c.W-14)
	conflicts := len(a.mgr.Conflicts())
	a.mu.Lock()
	pend := a.pendingCnt
	bgSyncing := a.bgSyncing
	a.mu.Unlock()
	compactBadges := c.W <= 680 && (conflicts > 0 || pend > 0 || bgSyncing)
	if conflicts > 0 {
		label := fmt.Sprintf("CONFLICT %d", conflicts)
		if compactBadges {
			label = fmt.Sprintf("C:%d", conflicts)
		}
		tw := a.fonts.MeasureWidth(label, 11, true) + 14
		x -= tw
		c.DrawPill(x, 12, label, colDanger, colText, 11)
		x -= 6
	}
	if bgSyncing {
		label := "SYNCING"
		if compactBadges {
			label = "SYNC..."
		}
		tw := a.fonts.MeasureWidth(label, 11, true) + 14
		x -= tw
		c.DrawPill(x, 12, label, colCardSel, colAccent, 11)
		x -= 6
	}
	if pend > 0 {
		label := fmt.Sprintf("QUEUE %d", pend)
		if compactBadges {
			label = fmt.Sprintf("Q:%d", pend)
		}
		tw := a.fonts.MeasureWidth(label, 11, true) + 14
		x -= tw
		c.DrawPill(x, 12, label, colWarnDim, colWarn, 11)
		x -= 6
	}
	if a.cfg.IsConfigured() {
		if a.mgr.IsOnline() {
			label := "ONLINE"
			if compactBadges {
				label = "ON"
			}
			tw := a.fonts.MeasureWidth(label, 11, true) + 14
			x -= tw
			c.DrawPill(x, 12, label, colSuccess, colText, 11)
		} else {
			label := "OFFLINE"
			if compactBadges {
				label = "OFF"
			}
			tw := a.fonts.MeasureWidth(label, 11, true) + 14
			x -= tw
			c.DrawPill(x, 12, label, colWarnDim, colWarn, 11)
		}
		x -= 6
	}
	maxTitleW := maxInt(0, x-16)
	if maxTitleW > 12 {
		c.DrawTextClipped(16, 30, maxTitleW, title, 18, true, colText)
	}
}

func (a *App) drawFooter(legend string) {
	c := a.canvas
	c.FillRect(0, c.H-34, c.W, 34, colHeaderBg)
	c.FillRect(0, c.H-34, c.W, 1, colBorder)
	c.DrawTextClipped(16, c.H-12, c.W-32, legend, 11.5, false, colMuted)
}

func (a *App) render() {
	c := a.canvas
	c.Clear(colBg)
	switch a.screen {
	case ScreenSetup:
		a.renderSetup(c)
	case ScreenHome:
		a.renderHome(c)
	case ScreenRecent:
		a.renderRecent(c)
	case ScreenSearch:
		a.renderSearch(c)
	case ScreenGames:
		a.renderGames(c)
	case ScreenDetail:
		a.renderDetail(c)
	case ScreenStates:
		a.renderStates(c)
	case ScreenSaves:
		a.renderSaves(c)
	case ScreenConflicts:
		a.renderConflicts(c)
	case ScreenSettings:
		a.renderSettings(c)
	case ScreenBIOSCompat:
		a.renderBIOSCompat(c)
	case ScreenInputControls:
		a.renderInputControls(c)
	}

	if a.deleteModal != nil {
		a.renderDeleteRomModal(c)
	}
	a.mu.Lock()
	rfm := a.romFileModal
	a.mu.Unlock()
	if rfm != nil {
		a.renderRomFileModal(c)
	}
	if a.compatModal != nil {
		a.renderCompatModal(c)
	}
	if a.updateModal != nil {
		a.renderUpdateModal(c)
	}
	if a.stateErrModal != nil {
		sm := a.stateErrModal
		opts := a.stateErrModalOptions()
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(500, c.W-36)
		mh := 124 + len(opts)*36 + 14
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, colDanger)
		title := sm.Title
		if title == "" {
			title = "Could Not Load Save State"
		}
		c.DrawTextClipped(mx+20, my+30, mw-40, title, 16.5, true, colWarn)
		c.DrawWrappedText(mx+20, my+54, mw-40, 3, sm.Reason, 11, false, colText)
		for i, opt := range opts {
			oy := my + 112 + i*36
			bg := colCard
			if i == sm.Cursor {
				bg = colCardSel
			}
			c.FillRoundRect(mx+16, oy, mw-32, 30, 6, bg)
			if i == sm.Cursor {
				c.StrokeRoundRect(mx+16, oy, mw-32, 30, 6, colAccent)
			}
			c.DrawTextClipped(mx+28, oy+20, mw-56, opt, 12, true, colText)
		}
	}

	if a.osk != nil {
		a.osk.Render(c)
	}

	a.mu.Lock()
	busy := a.busy
	bTitle := a.busyTitle
	bDetail := a.busyDetail
	bFrac := a.busyFrac
	cancellable := a.busyCancel != nil
	toast := a.toastText
	tCol := a.toastColor
	cPrompt := a.conflictPrompt
	cPromptCnt := a.conflictPromptCount
	cPromptDetail := a.conflictPromptDetail
	a.mu.Unlock()

	if cPrompt && !busy && a.osk == nil {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(480, c.W-48)
		mh := 148
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, colDanger)
		c.DrawTextClipped(mx+22, my+34, mw-44, fmt.Sprintf("Sync Conflict Detected (%d)", cPromptCnt), 17, true, colDanger)
		c.DrawWrappedText(mx+22, my+62, mw-44, 2, cPromptDetail, 12.5, false, colText)
		c.DrawTextClipped(mx+22, my+100, mw-44, "Choose Replace, Remove, or Split to New Slot.", 11.5, false, colMuted)
		c.DrawTextClipped(mx+22, my+128, mw-44, "A: Resolve Now    B: Later (Start on Home)", 12.5, true, colAccent)
	}

	if toast != "" && !busy {
		tw := a.fonts.MeasureWidth(toast, 13, true) + 32
		if tw > c.W-40 {
			tw = c.W - 40
		}
		tx := (c.W - tw) / 2
		c.FillRoundRect(tx, c.H-74, tw, 30, 8, tCol)
		c.DrawTextClipped(tx+16, c.H-54, tw-32, toast, 13, true, colBg)
	}

	if busy {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(460, c.W-60)
		mh := 132
		if cancellable {
			mh = 152
		}
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, colAccent)
		c.DrawTextClipped(mx+22, my+34, mw-44, bTitle, 17, true, colText)
		c.DrawTextClipped(mx+22, my+62, mw-44, bDetail, 12.5, false, colMuted)
		if bFrac >= 0 {
			c.DrawProgressBar(mx+22, my+82, mw-44, 16, bFrac, colCard, colAccent)
		} else {
			pulse := float64(time.Now().UnixMilli()%1200) / 1200.0
			c.DrawProgressBar(mx+22, my+82, mw-44, 12, pulse, colCard, colAccent)
		}
		if cancellable {
			hint := "Press B to Cancel"
			tw := a.fonts.MeasureWidth(hint, 12, true)
			c.DrawText(mx+(mw-tw)/2, my+mh-18, hint, 12, true, colWarn)
		}
	}
}

func (a *App) renderCompatModal(c *gfx.Canvas) {
	cm := a.compatModal
	if cm == nil || cm.warn == nil {
		return
	}
	opts := a.compatModalOptions()
	c.FillRect(0, 0, c.W, c.H, colOverlay)
	mw := minInt(490, c.W-40)
	mh := 124 + len(opts)*38 + 14
	mx := (c.W - mw) / 2
	my := (c.H - mh) / 2
	c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
	c.StrokeRoundRect(mx, my, mw, mh, 12, colWarn)
	c.DrawTextClipped(mx+20, my+32, mw-40, cm.warn.Title, 16, true, colWarn)
	c.DrawWrappedText(mx+20, my+56, mw-40, 3, cm.warn.Detail, 11.5, false, colText)
	for i, opt := range opts {
		y := my + 112 + i*38
		bg := colCard
		if i == cm.cursor {
			bg = colCardSel
		}
		c.FillRoundRect(mx+16, y, mw-32, 32, 6, bg)
		if i == cm.cursor {
			c.StrokeRoundRect(mx+16, y, mw-32, 32, 6, colAccent)
		}
		c.DrawTextClipped(mx+28, y+21, mw-56, opt, 12.5, true, colText)
	}
}

func formatBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(b)/(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func badgeColors(b syncer.SyncBadge) (color.RGBA, color.RGBA) {
	switch b {
	case syncer.BadgeSynced:
		return colSuccess, colText
	case syncer.BadgeLocalNewer, syncer.BadgeLocalOnly, syncer.BadgeQueued, syncer.BadgeOffline:
		return colWarnDim, colWarn
	case syncer.BadgeServerNewer, syncer.BadgeServerOnly:
		return colCardSel, colAccent
	case syncer.BadgeConflict:
		return colDanger, colText
	default:
		return colCard, colMuted
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}


type updateModalState struct {
	Info   *updater.ReleaseInfo
	Cursor int // 0: Download & Install, 1: Skip this version, 2: Later
}

func (a *App) PendingUpdateBinary() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pendingUpdateBin
}

func (a *App) checkForAppUpdate(manual bool) {
	repoSlug := a.cfg.UpdateRepo
	if updater.ResolveRepo(repoSlug) == "" {
		if manual {
			a.showToast("Update repo not configured", colWarn, 3*time.Second)
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	info, err := updater.CheckLatest(ctx, repoSlug, version.AppVersion, platform.Detect().AssetKey, a.cfg.SkippedUpdateVersion)
	if err != nil {
		log.Printf("app update check failed: %v", err)
		if !manual {
			// Retry in ~60s instead of waiting 15m after a transient boot/DNS error.
			a.mu.Lock()
			a.lastUpdateCheck = time.Now().Add(-14 * time.Minute)
			a.mu.Unlock()
		} else {
			a.showToast("Update check failed: "+err.Error(), colDanger, 4*time.Second)
		}
		return
	}
	a.mu.Lock()
	a.lastUpdateInfo = info
	a.mu.Unlock()
	if info.HasUpdate && (manual || !info.Skipped) {
		a.mu.Lock()
		a.updateModal = &updateModalState{Info: info, Cursor: 0}
		a.dirty = true
		a.mu.Unlock()
		return
	}
	if manual {
		if info.HasUpdate && info.Skipped {
			a.showToast("Update v"+info.LatestVersion+" available (skipped)", colWarn, 3*time.Second)
		} else {
			a.showToast("Up to date (v"+info.CurrentVersion+")", colSuccess, 3*time.Second)
		}
	}
}

func (a *App) handleUpdateModal(act Action) {
	um := a.updateModal
	if um == nil || um.Info == nil {
		return
	}
	switch act {
	case ActionUp:
		if um.Cursor > 0 {
			um.Cursor--
		}
	case ActionDown:
		if um.Cursor < 2 {
			um.Cursor++
		}
	case ActionBack:
		a.updateModal = nil
	case ActionConfirm:
		info := um.Info
		switch um.Cursor {
		case 0:
			a.updateModal = nil
			a.startROCKNIXUpdate(info)
		case 1:
			a.cfg.SkippedUpdateVersion = info.LatestVersion
			_ = a.cfg.Save()
			a.updateModal = nil
			a.showToast("Skipped v"+info.LatestVersion, colMuted, 2*time.Second)
		case 2:
			a.updateModal = nil
		}
	}
}

func (a *App) startROCKNIXUpdate(info *updater.ReleaseInfo) {
	a.runTask("App Update", "Downloading v"+info.LatestVersion+"...", func(progress func(string, float64)) {
		zipPath := filepath.Join(a.cfg.AppDir(), "update.tmp.zip")
		defer os.Remove(zipPath)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		err := updater.DownloadAsset(ctx, info, zipPath, func(done, total int64) {
			frac := -1.0
			msg := fmt.Sprintf("Downloading v%s (%.1f MB)", info.LatestVersion, float64(done)/(1024*1024))
			if total > 0 {
				frac = float64(done) / float64(total)
				msg = fmt.Sprintf("Downloading v%s (%d%%)", info.LatestVersion, int(frac*100))
			}
			progress(msg, frac)
		})
		if err != nil {
			a.showToast("Update download failed: "+err.Error(), colDanger, 4*time.Second)
			return
		}
		progress("Installing update...", -1)
		binPath, err := updater.ApplyROCKNIXZip(zipPath, a.cfg.AppDir())
		if err != nil {
			a.showToast("Update install failed: "+err.Error(), colDanger, 4*time.Second)
			return
		}
		a.cfg.SkippedUpdateVersion = ""
		_ = a.cfg.Save()
		a.showToast("Updated to v"+info.LatestVersion+"! Restarting...", colSuccess, 2*time.Second)
		a.mu.Lock()
		a.pendingUpdateBin = binPath
		a.running = false
		a.dirty = true
		a.mu.Unlock()
	})
}

func (a *App) renderUpdateModal(c *gfx.Canvas) {
	um := a.updateModal
	if um == nil || um.Info == nil {
		return
	}
	info := um.Info
	opts := []string{"Download & Install", "Skip v" + info.LatestVersion, "Later"}
	c.FillRect(0, 0, c.W, c.H, colOverlay)
	mw := minInt(500, c.W-36)
	mh := 148 + len(opts)*36 + 14
	mx := (c.W - mw) / 2
	my := (c.H - mh) / 2
	c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
	c.StrokeRoundRect(mx, my, mw, mh, 12, colAccent)
	c.DrawTextClipped(mx+20, my+30, mw-40, fmt.Sprintf("Update Available: v%s -> v%s", info.CurrentVersion, info.LatestVersion), 16, true, colAccent)
	notes := ""
	if len(info.ShortNotes) > 0 {
		lines := make([]string, 0, minInt(4, len(info.ShortNotes)))
		for i := 0; i < len(info.ShortNotes) && i < 4; i++ {
			lines = append(lines, "• "+info.ShortNotes[i])
		}
		notes = strings.Join(lines, "\n")
	} else {
		notes = strings.TrimSpace(info.Notes)
	}
	if notes == "" {
		notes = "A newer release is available on GitHub."
	}
	c.DrawWrappedText(mx+20, my+54, mw-40, 4, notes, 11, false, colText)
	for i, opt := range opts {
		oy := my + 132 + i*36
		bg := colCard
		fg := colText
		if i == um.Cursor {
			bg = colCardSel
			fg = colAccent
		}
		c.FillRoundRect(mx+16, oy, mw-32, 30, 6, bg)
		if i == um.Cursor {
			c.StrokeRoundRect(mx+16, oy, mw-32, 30, 6, colAccent)
		}
		c.DrawTextClipped(mx+28, oy+20, mw-56, opt, 12.5, i == um.Cursor, fg)
	}
}
