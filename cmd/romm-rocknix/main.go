package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/skip2/go-qrcode"

	"romm-sync/internal/config"
	"romm-sync/internal/downloader"
	"romm-sync/internal/logging"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
	"romm-sync/internal/ui"
	"romm-sync/internal/version"
)

var appVersion = version.AppVersion

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-h", "--help", "help":
			printUsage()
			return
		case "-v", "--version", "version":
			fmt.Println("romm-rocknix", appVersion)
			return
		case "gui":
			runGUI()
			return
		case "pair":
			runPair(os.Args[2:])
			return
		case "status":
			runStatus()
			return
		case "catalog":
			runCatalog(os.Args[2:])
			return
		case "download":
			runDownload(os.Args[2:])
			return
		case "states":
			runStates(os.Args[2:])
			return
		case "sync":
			runSync(os.Args[2:])
			return
		case "launch":
			runLaunch(os.Args[2:])
			return
		default:
			fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", os.Args[1])
			printUsage()
			os.Exit(1)
		}
	}
	runGUI()
}

func printUsage() {
	fmt.Print(`RomM-Sync for ROCKNIX OS (aarch64)

Usage:
  romm-rocknix [command] [flags]

Commands:
  gui                                   Launch SDL2 handheld interface (default)
  pair --server <url> [--skip-tls]      Pair device with RomM 5.x (QR / code)
  status                                Show config, online state, local/pending counts
  catalog [--platform <slug>]           Refresh & list RomM catalog
  download --rom-id <id>                Download a ROM locally (+ cover & gamelist)
  states --rom-id <id>                  List local and server save states for a ROM
  sync [--rom-id <id>]                  Sync saves & states (or flush offline queue)
  launch --rom-id <id> [--state-id N]   Play ROM synchronously with save/state sync
  version                               Print version
`)
}

func newConfiguredClient(cfg *config.Config) *romm.Client {
	client := romm.NewClient(cfg.ServerURL, cfg.InsecureSkipVerify)
	if cfg.AuthType == "basic" && cfg.Username != "" {
		client.SetBasicAuth(cfg.Username, cfg.Password)
	} else if cfg.Token != "" {
		client.SetBearerToken(cfg.Token)
	}
	client.SetAuthRefresher(func(ctx context.Context) error {
		if cfg.Username == "" || cfg.Password == "" || cfg.ServerURL == "" {
			return fmt.Errorf("no saved credentials to refresh token")
		}
		tmp := romm.NewClient(cfg.ServerURL, cfg.InsecureSkipVerify)
		tok, authType, err := tmp.LoginPassword(ctx, cfg.Username, cfg.Password)
		if err != nil {
			log.Printf("auth refresh failed: %v", err)
			return err
		}
		if authType == "basic" {
			client.SetBasicAuth(cfg.Username, cfg.Password)
		} else {
			client.SetBearerToken(tok)
		}
		cfg.AuthType = authType
		cfg.Token = tok
		if err := cfg.Save(); err != nil {
			log.Printf("save refreshed token failed: %v", err)
		}
		log.Printf("auth refreshed successfully (auth_type=%s)", authType)
		return nil
	})
	return client
}

func openEnv() (*config.Config, *store.Store, *romm.Client, *syncer.Manager) {
	cfg, err := config.Load("")
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	client := newConfiguredClient(cfg)
	mgr := syncer.NewManager(cfg, client, st)
	return cfg, st, client, mgr
}

func runGUI() {
	cfg, err := config.Load("")
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(1)
	}
	_ = os.MkdirAll(cfg.LogsDir(), 0o755)
	logWriter, logErr := logging.NewRotatingFileWriter(filepath.Join(cfg.LogsDir(), "app.log"), int64(cfg.LogMaxSizeKB)*1024)
	if logErr == nil {
		log.SetOutput(logWriter)
	}
	log.Printf("=== RomM-Sync %s starting (appDir=%s logLimit=%dKB level=%s) ===", appVersion, cfg.AppDir(), cfg.LogMaxSizeKB, cfg.LogLevel)

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		log.Fatalf("open db: %v", err)
	}

	client := newConfiguredClient(cfg)
	mgr := syncer.NewManager(cfg, client, st)

	app, err := ui.NewApp(cfg, st, client, mgr)
	if err != nil {
		st.Close()
		log.Fatalf("init ui: %v", err)
	}
	if logWriter != nil {
		app.SetLogWriter(logWriter)
	}
	runErr := app.Run()
	st.Close()
	if logWriter != nil {
		logWriter.Close()
	}
	if runErr != nil {
		log.Fatalf("ui error: %v", runErr)
	}
	if newBin := app.PendingUpdateBinary(); newBin != "" {
		argv := append([]string{newBin}, os.Args[1:]...)
		_ = syscall.Exec(newBin, argv, os.Environ())
	}
}

func runPair(args []string) {
	fs := flag.NewFlagSet("pair", flag.ExitOnError)
	server := fs.String("server", "", "RomM server URL (e.g. http://192.168.1.50:8080)")
	skipTLS := fs.Bool("skip-tls", false, "Skip TLS certificate verification")
	name := fs.String("name", "", "Device display name")
	_ = fs.Parse(args)

	cfg, st, _, _ := openEnv()
	defer st.Close()

	if *server == "" {
		*server = cfg.ServerURL
	}
	if *server == "" {
		log.Fatal("missing --server URL")
	}
	if *name != "" {
		cfg.DeviceName = *name
	}
	serverURL := strings.TrimRight(*server, "/")
	c := romm.NewClient(serverURL, *skipTLS)

	ctx := context.Background()
	initResp, err := c.InitDeviceAuth(ctx, romm.DeviceAuthInitRequest{
		ClientDeviceIdentifier: cfg.ClientDeviceID,
		Name:                   cfg.DeviceName,
		Client:                 "romm-rocknix",
		Platform:               "ROCKNIX",
		ClientVersion:          appVersion,
		RequestedScopes:        romm.DeviceAuthScopes,
	})
	if err != nil {
		log.Fatalf("InitDeviceAuth: %v", err)
	}

	verifyURL := serverURL + initResp.VerificationPathComplete
	fmt.Printf("\nOpen in browser or scan QR code:\n  %s\n\nCode: %s\n\n", verifyURL, initResp.UserCode)
	if q, err := qrcode.New(verifyURL, qrcode.Medium); err == nil {
		fmt.Println(q.ToSmallString(false))
	}

	interval := initResp.Interval
	if interval < 2 {
		interval = 2
	}
	deadline := time.Now().Add(time.Duration(initResp.ExpiresIn) * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(time.Duration(interval) * time.Second)
		tok, state, err := c.PollDeviceToken(ctx, initResp.DeviceCode)
		if err != nil {
			fmt.Printf("poll error: %v\n", err)
			continue
		}
		switch state {
		case romm.PollSlowDown:
			interval += 2
		case romm.PollDenied:
			log.Fatal("pairing denied by user")
		case romm.PollExpired:
			log.Fatal("pairing code expired")
		case romm.PollSuccess:
			cfg.ServerURL = serverURL
			cfg.InsecureSkipVerify = *skipTLS
			cfg.AuthType = "bearer"
			cfg.Token = tok.AccessToken
			cfg.DeviceID = tok.DeviceID
			if err := cfg.Save(); err != nil {
				log.Fatalf("save config: %v", err)
			}
			fmt.Printf("Paired successfully! device_id=%s config=%s\n", cfg.DeviceID, cfg.ConfigPath())
			return
		}
	}
	log.Fatal("pairing timed out")
}

func runStatus() {
	cfg, st, _, mgr := openEnv()
	defer st.Close()
	online, _ := mgr.CheckOnline(context.Background())
	localCnt, _ := st.CountLocalRoms()
	pendCnt, _ := st.CountPendingOps()
	fmt.Printf("App Dir:        %s\n", cfg.AppDir())
	fmt.Printf("Config:         %s (configured=%v)\n", cfg.ConfigPath(), cfg.IsConfigured())
	fmt.Printf("Server URL:     %s\n", cfg.ServerURL)
	fmt.Printf("Device ID:      %s (%s)\n", cfg.DeviceID, cfg.DeviceName)
	fmt.Printf("Online:         %v (server=%s)\n", online, mgr.ServerVersion())
	fmt.Printf("ROMs Dir:       %s\n", cfg.RomsDir)
	fmt.Printf("States Dir:     %s\n", cfg.SaveStatesDir)
	fmt.Printf("Local Games:    %d\n", localCnt)
	fmt.Printf("Pending Queue:  %d\n", pendCnt)
}

func runCatalog(args []string) {
	fs := flag.NewFlagSet("catalog", flag.ExitOnError)
	platformSlug := fs.String("platform", "", "Filter by platform slug")
	refresh := fs.Bool("refresh", true, "Refresh from server when online")
	_ = fs.Parse(args)

	_, st, _, mgr := openEnv()
	defer st.Close()
	ctx := context.Background()
	if *refresh {
		if online, _ := mgr.CheckOnline(ctx); online {
			if err := mgr.RefreshCatalog(ctx, func(msg string) { fmt.Println(msg) }); err != nil {
				log.Fatalf("RefreshCatalog: %v", err)
			}
		} else {
			fmt.Println("Offline - displaying cached catalog")
		}
	}
	plats, err := st.ListPlatforms()
	if err != nil {
		log.Fatal(err)
	}
	for _, p := range plats {
		if *platformSlug != "" && p.Slug != *platformSlug && p.RocknixDir != *platformSlug {
			continue
		}
		fmt.Printf("[%d] %s (slug=%s, dir=%s, roms=%d, local=%d)\n", p.ID, p.Name, p.Slug, p.RocknixDir, p.RomCount, p.LocalCount)
		if *platformSlug != "" {
			roms, _ := st.ListRoms(store.RomFilter{PlatformID: p.ID})
			for _, r := range roms {
				tag := " "
				if r.IsLocal {
					tag = "*"
				}
				fmt.Printf("  %s [%d] %s (%s)\n", tag, r.ID, r.Name, r.FSName)
			}
		}
	}
}

func runDownload(args []string) {
	fs := flag.NewFlagSet("download", flag.ExitOnError)
	romID := fs.Int("rom-id", 0, "RomM ROM ID to download")
	_ = fs.Parse(args)
	if *romID <= 0 {
		log.Fatal("--rom-id is required")
	}

	cfg, st, client, mgr := openEnv()
	defer st.Close()
	ctx := context.Background()

	r, err := st.GetRom(*romID)
	if err != nil || r == nil {
		// Try fetching directly from server.
		srvRom, gerr := client.GetRom(ctx, *romID)
		if gerr != nil {
			log.Fatalf("get rom %d: %v", *romID, gerr)
		}
		rr := store.Rom{
			ID: srvRom.ID, PlatformID: srvRom.PlatformID, PlatformSlug: srvRom.PlatformSlug,
			Name: srvRom.EffectiveName(), FSName: srvRom.FSName, FSNameNoExt: srvRom.FSNameNoExt,
			FSSizeBytes: srvRom.FSSizeBytes, CoverURL: srvRom.BestCover(), MultiFile: srvRom.HasMultipleFiles,
			Summary: srvRom.Summary, UpdatedAt: srvRom.UpdatedAt,
		}
		_ = st.UpsertRoms([]store.Rom{rr})
		r = &rr
	}

	platDir := rocknix.ResolvePlatformDir(r.PlatformSlug, r.PlatformSlug, cfg.PlatformOverrides)
	dl := downloader.New(client, st, downloader.Options{ExtractArchives: cfg.ExtractArchives, Paths: mgr.Paths()})
	res, err := dl.DownloadRom(ctx, *r, platDir, func(sp downloader.StageProgress) {
		fmt.Printf("\r%-32s %s", sp.Title, sp.Detail)
	})
	fmt.Println()
	if err != nil {
		log.Fatalf("download failed: %v", err)
	}
	fmt.Printf("Downloaded: %s\n", res.LocalPath)
}

func runStates(args []string) {
	fs := flag.NewFlagSet("states", flag.ExitOnError)
	romID := fs.Int("rom-id", 0, "RomM ROM ID")
	_ = fs.Parse(args)
	if *romID <= 0 {
		log.Fatal("--rom-id is required")
	}

	_, st, client, mgr := openEnv()
	defer st.Close()
	ctx := context.Background()
	lr, err := st.GetLocalRom(*romID)
	if err != nil || lr == nil {
		log.Fatalf("rom %d not downloaded locally", *romID)
	}
	online, _ := mgr.CheckOnline(ctx)
	core := mgr.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), lr.CoreOverride)
	entries, err := syncer.BuildStateCatalog(ctx, client, online, *romID, lr.PlatformDir, lr.RomStem, core, mgr.InstalledCores(), mgr.Paths())
	if err != nil {
		fmt.Printf("Warning (showing local): %v\n", err)
	}
	for _, e := range entries {
		fmt.Printf("%-12s local=%-5v server=%-5v server_id=%-5d core=%-16s compat=%s\n",
			e.SlotKey, e.HasLocal, e.HasServer, e.ServerID, e.ServerCore, e.Compatibility)
	}
}

func runSync(args []string) {
	fs := flag.NewFlagSet("sync", flag.ExitOnError)
	romID := fs.Int("rom-id", 0, "Sync only a specific ROM ID (0 = all)")
	_ = fs.Parse(args)

	_, st, _, mgr := openEnv()
	defer st.Close()
	ctx := context.Background()
	online, _ := mgr.CheckOnline(ctx)
	if !online {
		pend, _ := st.CountPendingOps()
		fmt.Printf("Offline: skipping sync (%d pending item(s) kept in queue)\n", pend)
		return
	}
	var res syncer.SyncResult
	if *romID > 0 {
		res = mgr.SyncRom(ctx, *romID)
	} else {
		res = mgr.SyncAll(ctx, func(msg string) { fmt.Println(msg) })
	}
	fmt.Printf("Sync result: uploaded=%d downloaded=%d conflicts=%d errors=%d\n",
		res.Uploaded, res.Downloaded, len(res.Conflicts), len(res.Errors))
	for _, c := range res.Conflicts {
		fmt.Printf("  CONFLICT [%s] %s (%s): %s\n", c.Kind, c.RomName, c.SlotKey, c.Reason)
	}
	for _, e := range res.Errors {
		fmt.Printf("  ERROR: %s\n", e)
	}
}

func runLaunch(args []string) {
	fs := flag.NewFlagSet("launch", flag.ExitOnError)
	romID := fs.Int("rom-id", 0, "RomM ROM ID")
	stateID := fs.Int("state-id", 0, "Optional RomM server state ID to load")
	stateSlot := fs.String("state-slot", "", "Optional slot key (auto, slot0, slot1...)")
	core := fs.String("core", "", "Optional libretro core override")
	_ = fs.Parse(args)
	if *romID <= 0 {
		log.Fatal("--rom-id is required")
	}

	_, st, client, mgr := openEnv()
	defer st.Close()
	ctx := context.Background()

	var chosen *syncer.StateEntry
	if *stateID > 0 || *stateSlot != "" {
		lr, err := st.GetLocalRom(*romID)
		if err != nil || lr == nil {
			log.Fatalf("rom %d not downloaded locally", *romID)
		}
		online, _ := mgr.CheckOnline(ctx)
		activeCore := mgr.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), lr.CoreOverride)
		entries, _ := syncer.BuildStateCatalog(ctx, client, online, *romID, lr.PlatformDir, lr.RomStem, activeCore, mgr.InstalledCores(), mgr.Paths())
		for i := range entries {
			if (*stateID > 0 && entries[i].ServerID == *stateID) || (*stateSlot != "" && entries[i].SlotKey == *stateSlot) {
				chosen = &entries[i]
				break
			}
		}
		if chosen == nil {
			log.Fatalf("requested state not found (state-id=%d slot=%s)", *stateID, *stateSlot)
		}
	}

	out, err := mgr.LaunchWithSync(ctx, syncer.LaunchRequest{
		RomID:        *romID,
		CoreOverride: *core,
		LoadState:    chosen,
	})
	if err != nil {
		log.Fatalf("launch failed: %v", err)
	}
	fmt.Printf("Exit=%d clean=%v offline=%v uploaded=%d downloaded=%d queued=%d conflicts=%d\n",
		out.Result.RawExitCode, out.Result.CleanExit, out.Offline,
		out.SyncResult.Uploaded, out.SyncResult.Downloaded, out.Queued, len(out.SyncResult.Conflicts))
}
