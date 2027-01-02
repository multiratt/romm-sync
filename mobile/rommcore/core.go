package rommcore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"romm-sync/internal/config"
	"romm-sync/internal/downloader"
	"romm-sync/internal/emu"
	"romm-sync/internal/logging"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
	"romm-sync/internal/syncer"
	"romm-sync/internal/updater"
	"romm-sync/internal/version"
)

// Engine is the single gomobile-exported facade wrapping RomM-Sync's shared Go core.
type Engine struct {
	mu           sync.Mutex
	appDir       string
	storageRoot  string
	deviceName   string
	cfg          *config.Config
	client       *romm.Client
	store        *store.Store
	mgr          *syncer.Manager
	dl           *downloader.Downloader
	logWriter    *logging.RotatingFileWriter
	dlCancel     context.CancelFunc
	raVersionStr     string
	raMenuScale      string
	raInputOverrides string
}

// SetTimeZone configures Go's process-wide local timezone so log timestamps
// and formatted times match the host device on Android.
func SetTimeZone(tzID string, offsetSeconds int) {
	tzID = strings.TrimSpace(tzID)
	if tzID != "" {
		if loc, err := time.LoadLocation(tzID); err == nil && loc != nil {
			time.Local = loc
			return
		}
	}
	name := tzID
	if name == "" {
		name = "LOCAL"
	}
	time.Local = time.FixedZone(name, offsetSeconds)
}

// NewEngine initializes the shared Go core for Android (or any host).
func NewEngine(appDir, storageRoot, deviceName string) (*Engine, error) {
	if strings.TrimSpace(appDir) == "" {
		return nil, fmt.Errorf("appDir is required")
	}
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir appDir: %w", err)
	}
	tmpDir := filepath.Join(appDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err == nil {
		_ = os.Setenv("TMPDIR", tmpDir)
	}
	_, cfgStatErr := os.Stat(filepath.Join(appDir, "config.json"))
	cfg, err := config.Load(appDir)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	if strings.TrimSpace(storageRoot) != "" && cfg.RomsDir == config.DefaultRomsDir {
		cfg.RomsDir = filepath.Join(storageRoot, "roms")
		cfg.SaveStatesDir = filepath.Join(storageRoot, "savestates")
		cfg.BIOSDir = filepath.Join(storageRoot, "bios")
		cfg.RunEmuPath = "android-retroarch"
	}
	if strings.TrimSpace(deviceName) != "" && (os.IsNotExist(cfgStatErr) || cfg.DeviceName == "" || cfg.DeviceName == config.DefaultDeviceName) {
		cfg.DeviceName = strings.TrimSpace(deviceName)
	}
	_ = os.MkdirAll(cfg.RomsDir, 0o755)
	_ = os.MkdirAll(cfg.SaveStatesDir, 0o755)
	_ = os.MkdirAll(cfg.BIOSDir, 0o755)
	_ = os.MkdirAll(cfg.CacheDir(), 0o755)
	_ = os.MkdirAll(cfg.LogsDir(), 0o755)

	logPath := filepath.Join(cfg.LogsDir(), "romm-sync.log")
	lw, lErr := logging.NewRotatingFileWriter(logPath, int64(cfg.LogMaxSizeKB)*1024)
	if lErr == nil {
		log.SetOutput(lw)
		// gomobile's mobileinit resets log flags to 0; restore standard YYYY/MM/DD HH:MM:SS timestamps.
		log.SetFlags(log.LstdFlags)
	}

	// Android app-private storage is ext4/f2fs, so WAL+NORMAL is safe and significantly faster.
	st, err := store.OpenWithOptions(cfg.DBPath(), true)
	if err != nil {
		if lw != nil {
			_ = lw.Close()
		}
		return nil, fmt.Errorf("open db: %w", err)
	}

	e := &Engine{
		appDir:       appDir,
		storageRoot:  storageRoot,
		deviceName:   cfg.DeviceName,
		cfg:          cfg,
		store:        st,
		logWriter:    lw,
		raVersionStr: "android",
	}
	e.rebuildClientsLocked()
	log.Printf("rommcore.NewEngine initialized appDir=%s storageRoot=%s device=%q", appDir, storageRoot, cfg.DeviceName)
	return e, nil
}

func (e *Engine) rebuildClientsLocked() {
	client := romm.NewClient(e.cfg.ServerURL, e.cfg.InsecureSkipVerify)
	if e.cfg.AuthType == "basic" && e.cfg.Username != "" && e.cfg.Password != "" {
		client.SetBasicAuth(e.cfg.Username, e.cfg.Password)
	} else if e.cfg.Token != "" {
		client.SetBearerToken(e.cfg.Token)
	}
	client.SetAuthRefresher(func(ctx context.Context) error {
		e.mu.Lock()
		u, p, at := e.cfg.Username, e.cfg.Password, e.cfg.AuthType
		e.mu.Unlock()
		if at == "basic" || u == "" || p == "" {
			return fmt.Errorf("no saved credentials to refresh token")
		}
		tok, newType, err := client.LoginPassword(ctx, u, p)
		if err != nil {
			return err
		}
		e.mu.Lock()
		e.cfg.Token = tok
		e.cfg.AuthType = newType
		if newType == "basic" {
			client.SetBasicAuth(u, p)
		} else {
			client.SetBearerToken(tok)
		}
		_ = e.cfg.Save()
		e.mu.Unlock()
		return nil
	})
	mgr := syncer.NewManager(e.cfg, client, e.store)
	mgr.SetHostRuntime(syncer.HostRuntime{
		Platform:     "android",
		SkipGamelist: true,
		InstalledCoresFunc: func() map[string]bool {
			// On Android, RetroArch cores live inside RetroArch's sandboxed app dir.
			return nil
		},
		RetroArchVersionFunc: func() string {
			e.mu.Lock()
			defer e.mu.Unlock()
			return e.raVersionStr
		},
	})
	mgr.SetAndroidRetroArchOptions(syncer.AndroidRetroArchOptions{
		MenuScale:      e.raMenuScale,
		InputOverrides: e.raInputOverrides,
	})
	dl := downloader.New(client, e.store, downloader.Options{
		ExtractArchives: e.cfg.ExtractArchives,
		SkipGamelist:    true,
		Paths: emu.Paths{
			RomsDir:       e.cfg.RomsDir,
			SaveStatesDir: e.cfg.SaveStatesDir,
			BIOSDir:       e.cfg.BIOSDir,
			RunEmuPath:    e.cfg.RunEmuPath,
		},
	})
	e.client = client
	e.mgr = mgr
	e.dl = dl
}

func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.dlCancel != nil {
		e.dlCancel()
		e.dlCancel = nil
	}
	if e.store != nil {
		_ = e.store.Close()
	}
	if e.logWriter != nil {
		_ = e.logWriter.Close()
	}
}

func (e *Engine) SetRetroArchVersion(version string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if strings.TrimSpace(version) != "" {
		e.raVersionStr = strings.TrimSpace(version)
	}
}

func (e *Engine) SetAndroidRetroArchPrefs(menuScale string) {
	e.mu.Lock()
	e.raMenuScale = strings.TrimSpace(menuScale)
	mgr := e.mgr
	opts := syncer.AndroidRetroArchOptions{
		MenuScale:      e.raMenuScale,
		InputOverrides: e.raInputOverrides,
	}
	e.mu.Unlock()
	if mgr != nil {
		mgr.SetAndroidRetroArchOptions(opts)
	}
}

func (e *Engine) SetAndroidInputOverrides(lines string) {
	e.mu.Lock()
	e.raInputOverrides = strings.TrimSpace(lines)
	mgr := e.mgr
	opts := syncer.AndroidRetroArchOptions{
		MenuScale:      e.raMenuScale,
		InputOverrides: e.raInputOverrides,
	}
	e.mu.Unlock()
	if mgr != nil {
		mgr.SetAndroidRetroArchOptions(opts)
	}
}

func marshalJSON(v any) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (e *Engine) GetConfigJSON() (string, error) {
	e.mu.Lock()
	c := e.cfg
	dto := ConfigDTO{
		ServerURL:           c.ServerURL,
		AuthType:            c.AuthType,
		Username:            c.Username,
		DeviceID:            c.DeviceID,
		DeviceName:          c.DeviceName,
		InsecureSkipVerify:  c.InsecureSkipVerify,
		IsConfigured:        c.IsConfigured(),
		RomsDir:             c.RomsDir,
		SaveStatesDir:       c.SaveStatesDir,
		BIOSDir:             c.BIOSDir,
		AutoSyncOnStartup:   c.AutoSyncOnStartup,
		AutoSyncOnReconnect: c.AutoSyncOnReconnect,
		AutoSyncOnPlay:      c.AutoSyncOnPlay,
		SyncMode:            c.SyncMode,
		SyncPolicy:          c.SyncPolicy,
		SaveMode:            c.SaveMode,
		SyncStates:          c.SyncStates,
		ExtractArchives:     c.ExtractArchives,
		BackupKeepCount:     c.BackupKeepCount,
		DefaultSaveSlot:     c.DefaultSaveSlot,
		PlayButtonMode:      c.PlayButtonMode,
		BIOSCompatMode:      c.BIOSCompatMode,
		BIOSSyncMode:        c.BIOSSyncMode,
		ShowHeaderClock:     c.ShowHeaderClock,
		ShowHeaderBattery:   c.ShowHeaderBattery,
		HomeLayout:          c.HomeLayout,
		ButtonLayout:        c.ButtonLayout,
		LogMaxSizeKB:        c.LogMaxSizeKB,
		LogLevel:            c.LogLevel,
		AutoCheckUpdates:    c.AutoCheckUpdates,
		SkippedUpdateVer:    c.SkippedUpdateVersion,
		UpdateRepo:          updater.ResolveRepo(c.UpdateRepo),
		CoreOverrides:       c.CoreOverrides,
	}
	e.mu.Unlock()
	return marshalJSON(dto)
}

func (e *Engine) UpdateConfigJSON(patchJSON string) (string, error) {
	var p ConfigPatchDTO
	if err := json.Unmarshal([]byte(patchJSON), &p); err != nil {
		return "", fmt.Errorf("invalid config patch: %w", err)
	}
	e.mu.Lock()
	if p.DeviceName != nil && strings.TrimSpace(*p.DeviceName) != "" {
		e.cfg.DeviceName = strings.TrimSpace(*p.DeviceName)
	}
	if p.AutoSyncOnStartup != nil {
		e.cfg.AutoSyncOnStartup = *p.AutoSyncOnStartup
	}
	if p.AutoSyncOnReconnect != nil {
		e.cfg.AutoSyncOnReconnect = *p.AutoSyncOnReconnect
	}
	if p.AutoSyncOnPlay != nil {
		e.cfg.AutoSyncOnPlay = *p.AutoSyncOnPlay
	}
	if p.SyncMode != nil {
		e.cfg.SyncMode = *p.SyncMode
	}
	if p.SyncPolicy != nil {
		e.cfg.SyncPolicy = *p.SyncPolicy
	}
	if p.SaveMode != nil {
		e.cfg.SaveMode = *p.SaveMode
		e.cfg.SyncStates = *p.SaveMode != "srm_only"
	}
	if p.ExtractArchives != nil {
		e.cfg.ExtractArchives = *p.ExtractArchives
	}
	if p.BackupKeepCount != nil {
		e.cfg.BackupKeepCount = *p.BackupKeepCount
	}
	if p.DefaultSaveSlot != nil {
		e.cfg.DefaultSaveSlot = strings.TrimSpace(*p.DefaultSaveSlot)
	}
	if p.PlayButtonMode != nil {
		e.cfg.PlayButtonMode = *p.PlayButtonMode
	}
	if p.BIOSCompatMode != nil {
		e.cfg.BIOSCompatMode = *p.BIOSCompatMode
	}
	if p.BIOSSyncMode != nil {
		e.cfg.BIOSSyncMode = *p.BIOSSyncMode
		e.cfg.AutoSyncBIOSOnStartup = *p.BIOSSyncMode != "off"
	}
	if p.ShowHeaderClock != nil {
		e.cfg.ShowHeaderClock = *p.ShowHeaderClock
	}
	if p.ShowHeaderBattery != nil {
		e.cfg.ShowHeaderBattery = *p.ShowHeaderBattery
	}
	if p.HomeLayout != nil {
		e.cfg.HomeLayout = *p.HomeLayout
	}
	if p.ButtonLayout != nil {
		e.cfg.ButtonLayout = *p.ButtonLayout
	}
	if p.LogMaxSizeKB != nil {
		e.cfg.LogMaxSizeKB = *p.LogMaxSizeKB
		if e.logWriter != nil {
			e.logWriter.SetMaxBytes(int64(*p.LogMaxSizeKB) * 1024)
		}
	}
	if p.LogLevel != nil {
		e.cfg.LogLevel = *p.LogLevel
	}
	if p.AutoCheckUpdates != nil {
		e.cfg.AutoCheckUpdates = *p.AutoCheckUpdates
	}
	if p.SkippedUpdateVer != nil {
		e.cfg.SkippedUpdateVersion = strings.TrimSpace(*p.SkippedUpdateVer)
	}
	err := e.cfg.Save()
	e.rebuildClientsLocked()
	e.mu.Unlock()
	if err != nil {
		return "", err
	}
	return e.GetConfigJSON()
}

func (e *Engine) LoginPassword(serverURL, username, password string, insecureSkipVerify bool) (string, error) {
	serverURL = strings.TrimRight(strings.TrimSpace(serverURL), "/")
	username = strings.TrimSpace(username)
	if serverURL == "" || username == "" || password == "" {
		return "", fmt.Errorf("server URL, username, and password are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tmpClient := romm.NewClient(serverURL, insecureSkipVerify)
	tok, authType, err := tmpClient.LoginPassword(ctx, username, password)
	if err != nil {
		return "", fmt.Errorf("login failed: %w", err)
	}
	if authType == "basic" {
		tmpClient.SetBasicAuth(username, password)
	} else {
		tmpClient.SetBearerToken(tok)
	}
	devID := e.registerDeviceBestEffort(ctx, tmpClient)

	e.mu.Lock()
	e.cfg.ServerURL = serverURL
	e.cfg.AuthType = authType
	e.cfg.Token = tok
	e.cfg.Username = username
	e.cfg.Password = password
	e.cfg.InsecureSkipVerify = insecureSkipVerify
	if devID != "" {
		e.cfg.DeviceID = devID
	}
	err = e.cfg.Save()
	e.rebuildClientsLocked()
	e.mu.Unlock()
	if err != nil {
		return "", err
	}
	return e.GetConfigJSON()
}

func (e *Engine) LoginToken(serverURL, token string, insecureSkipVerify bool) (string, error) {
	serverURL = strings.TrimRight(strings.TrimSpace(serverURL), "/")
	token = strings.TrimSpace(token)
	if serverURL == "" || token == "" {
		return "", fmt.Errorf("server URL and token are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tmpClient := romm.NewClient(serverURL, insecureSkipVerify)
	tmpClient.SetBearerToken(token)
	if _, err := tmpClient.Heartbeat(ctx); err != nil {
		return "", fmt.Errorf("connect failed: %w", err)
	}
	if _, err := tmpClient.GetCurrentUser(ctx); err != nil {
		return "", fmt.Errorf("token rejected: %w", err)
	}
	devID := e.registerDeviceBestEffort(ctx, tmpClient)

	e.mu.Lock()
	e.cfg.ServerURL = serverURL
	e.cfg.AuthType = "bearer"
	e.cfg.Token = token
	e.cfg.Username = ""
	e.cfg.Password = ""
	e.cfg.InsecureSkipVerify = insecureSkipVerify
	if devID != "" {
		e.cfg.DeviceID = devID
	}
	err := e.cfg.Save()
	e.rebuildClientsLocked()
	e.mu.Unlock()
	if err != nil {
		return "", err
	}
	return e.GetConfigJSON()
}

func (e *Engine) registerDeviceBestEffort(ctx context.Context, c *romm.Client) string {
	e.mu.Lock()
	name := e.cfg.DeviceName
	e.mu.Unlock()
	resp, err := c.RegisterDevice(ctx, romm.DeviceCreatePayload{
		Name:          name,
		Platform:      "android",
		Client:        "romm-sync",
		ClientVersion: version.AppVersion + "-android",
		AllowExisting: true,
	})
	if err != nil || resp == nil {
		return ""
	}
	return resp.DeviceID
}

// ApplyQRSetup parses either a JSON payload or URL query string containing server/login credentials.
func (e *Engine) ApplyQRSetup(qrPayload string) (string, error) {
	raw := strings.TrimSpace(qrPayload)
	if raw == "" {
		return "", fmt.Errorf("empty QR payload")
	}
	var payload struct {
		ServerURL          string `json:"server_url"`
		URL                string `json:"url"`
		Username           string `json:"username"`
		Password           string `json:"password"`
		Token              string `json:"token"`
		InsecureSkipVerify bool   `json:"insecure_skip_verify"`
	}
	if strings.HasPrefix(raw, "{") {
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			return "", fmt.Errorf("invalid QR JSON: %w", err)
		}
		if payload.ServerURL == "" {
			payload.ServerURL = payload.URL
		}
	} else if u, err := url.Parse(raw); err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "romm") {
		q := u.Query()
		if q.Get("server_url") != "" {
			payload.ServerURL = q.Get("server_url")
		} else if u.Scheme == "http" || u.Scheme == "https" {
			payload.ServerURL = u.Scheme + "://" + u.Host
		}
		payload.Username = q.Get("username")
		payload.Password = q.Get("password")
		payload.Token = q.Get("token")
		payload.InsecureSkipVerify = q.Get("insecure") == "1" || strings.EqualFold(q.Get("insecure"), "true")
	} else {
		return "", fmt.Errorf("unrecognized QR code format")
	}
	if payload.ServerURL == "" {
		return "", fmt.Errorf("QR code missing server_url")
	}
	if payload.Token != "" {
		return e.LoginToken(payload.ServerURL, payload.Token, payload.InsecureSkipVerify)
	}
	if payload.Username != "" && payload.Password != "" {
		return e.LoginPassword(payload.ServerURL, payload.Username, payload.Password, payload.InsecureSkipVerify)
	}
	return "", fmt.Errorf("QR code missing token or username/password")
}

func (e *Engine) Logout() error {
	e.mu.Lock()
	e.cfg.ClearAuth()
	err := e.cfg.Save()
	e.rebuildClientsLocked()
	e.mu.Unlock()
	return err
}

func (e *Engine) CheckOnlineJSON() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	online, changed := e.mgr.CheckOnline(ctx)
	return marshalJSON(OnlineStatusDTO{
		Online:        online,
		Changed:       changed,
		ServerVersion: e.mgr.ServerVersion(),
	})
}

func (e *Engine) GetDashboardStatusJSON() (string, error) {
	plats, _ := e.store.ListPlatforms()
	dlCount, _ := e.store.CountLocalRoms()
	pendingCount, _ := e.store.CountPendingOps()
	pendingSessionCount, _ := e.store.CountPendingPlaySessions()
	return marshalJSON(DashboardStatusDTO{
		Online:              e.mgr.IsOnline(),
		ServerURL:           e.cfg.ServerURL,
		ServerVersion:       e.mgr.ServerVersion(),
		DeviceName:          e.cfg.DeviceName,
		PlatformCount:       len(plats),
		DownloadedCount:     dlCount,
		PendingCount:        pendingCount,
		PendingSessionCount: pendingSessionCount,
		ConflictCount:       len(e.mgr.Conflicts()),
	})
}

func (e *Engine) ListSyncHistoryJSON(limit int) (string, error) {
	if limit <= 0 {
		limit = 30
	}
	entries, err := e.store.ListHistory(limit)
	if err != nil {
		return "", err
	}
	out := make([]SyncHistoryEntryDTO, 0, len(entries))
	for _, h := range entries {
		out = append(out, SyncHistoryEntryDTO{
			ID:      h.ID,
			TS:      h.TS,
			Kind:    h.Kind,
			Action:  h.Action,
			RomID:   h.RomID,
			RomName: h.RomName,
			Detail:  h.Detail,
			OK:      h.OK,
		})
	}
	return marshalJSON(out)
}

func (e *Engine) localPlatDirs() map[int]string {
	plats, _ := e.store.ListPlatforms()
	m := make(map[int]string, len(plats))
	for _, p := range plats {
		m[p.ID] = emu.ResolvePlatformDir(p.Slug, p.FSSlug, e.cfg.PlatformOverrides)
	}
	return m
}

func (e *Engine) ScanLocalLibraryJSON(listener ProgressListener) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	sum := e.dl.ScanAndSyncLocalRoms(ctx, e.localPlatDirs(), func(msg string) {
		if listener != nil {
			listener.OnProgress("local_scan", -1, -1, msg)
		}
	})
	return marshalJSON(sum)
}

func (e *Engine) RefreshCatalog(listener ProgressListener) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	err := e.mgr.RefreshCatalog(ctx, func(msg string) {
		if listener != nil {
			listener.OnProgress("catalog", -1, -1, msg)
		}
	})
	if err != nil {
		return err
	}
	_ = e.dl.ScanAndSyncLocalRoms(ctx, e.localPlatDirs(), func(msg string) {
		if listener != nil {
			listener.OnProgress("local_scan", -1, -1, msg)
		}
	})
	return nil
}

func (e *Engine) ListPlatformsJSON() (string, error) {
	plats, err := e.store.ListPlatforms()
	if err != nil {
		return "", err
	}
	out := make([]PlatformDTO, 0, len(plats))
	for _, p := range plats {
		out = append(out, PlatformDTO{
			ID:              p.ID,
			Slug:            p.Slug,
			FSSlug:          p.FSSlug,
			PlatformDir:     emu.ResolvePlatformDir(p.Slug, p.FSSlug, e.cfg.PlatformOverrides),
			Name:            p.Name,
			RomCount:        p.RomCount,
			DownloadedCount: p.LocalCount,
			PendingCount:    p.PendingCount,
		})
	}
	return marshalJSON(out)
}

func (e *Engine) ListRomsJSON(platformID int, query string, downloadedOnly bool) (string, error) {
	roms, err := e.store.ListRoms(store.RomFilter{
		PlatformID:     platformID,
		Search:         strings.TrimSpace(query),
		DownloadedOnly: downloadedOnly,
	})
	if err != nil {
		return "", err
	}
	plats, _ := e.store.ListPlatforms()
	platNames := map[int]store.Platform{}
	for _, p := range plats {
		platNames[p.ID] = p
	}
	locals, _ := e.store.ListLocalRoms()
	localMap := map[int]store.LocalRom{}
	for _, lr := range locals {
		localMap[lr.RomID] = lr
	}
	pendingOps, _ := e.store.ListPendingOps()
	pendingSave := map[int]bool{}
	pendingState := map[int]bool{}
	for _, op := range pendingOps {
		if op.Kind == "save" {
			pendingSave[op.RomID] = true
		} else if op.Kind == "state" {
			pendingState[op.RomID] = true
		}
	}
	conflicts := e.mgr.Conflicts()
	confSave := map[int]bool{}
	confState := map[int]bool{}
	for _, c := range conflicts {
		if c.Kind == "save" {
			confSave[c.RomID] = true
		} else if c.Kind == "state" {
			confState[c.RomID] = true
		}
	}

	out := make([]RomSummaryDTO, 0, len(roms))
	for _, r := range roms {
		p := platNames[r.PlatformID]
		lr, isDL := localMap[r.ID]
		pdir := emu.ResolvePlatformDir(r.PlatformSlug, p.FSSlug, e.cfg.PlatformOverrides)
		saveBadge, stateBadge := "", ""
		if confSave[r.ID] {
			saveBadge = "CONFLICT"
		} else if pendingSave[r.ID] {
			saveBadge = "QUEUE"
		}
		if confState[r.ID] {
			stateBadge = "CONFLICT"
		} else if pendingState[r.ID] {
			stateBadge = "QUEUE"
		}
		var lpMs int64
		if isDL && lr.LastPlayedAt != "" {
			for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
				if t, err := time.Parse(layout, lr.LastPlayedAt); err == nil {
					lpMs = t.UnixMilli()
					break
				}
			}
		}
		coverURL := r.CoverURL
		if coverURL != "" && e.client != nil {
			coverURL = e.client.ResolveURL(coverURL)
		}
		out = append(out, RomSummaryDTO{
			ID:           r.ID,
			PlatformID:   r.PlatformID,
			PlatformSlug: r.PlatformSlug,
			PlatformDir:  pdir,
			PlatformName: p.Name,
			Name:         r.Name,
			FSName:       r.FSName,
			FSSizeBytes:  r.FSSizeBytes,
			CoverURL:     coverURL,
			LocalCover:   r.LocalCoverPath,
			Downloaded:   isDL,
			LocalPath:    lr.LocalPath,
			SaveBadge:    saveBadge,
			StateBadge:   stateBadge,
			LastPlayedMs: lpMs,
		})
	}
	return marshalJSON(out)
}

func (e *Engine) GetRomDetailJSON(romID int) (string, error) {
	rom, err := e.store.GetRom(romID)
	if err != nil || rom == nil {
		return "", fmt.Errorf("rom %d not found", romID)
	}
	lr, _ := e.store.GetLocalRom(romID)
	plat, _ := e.store.GetPlatformByID(rom.PlatformID)
	platName := rom.PlatformSlug
	fsSlug := ""
	if plat != nil {
		platName = plat.Name
		fsSlug = plat.FSSlug
	}
	pdir := emu.ResolvePlatformDir(rom.PlatformSlug, fsSlug, e.cfg.PlatformOverrides)
	var localFiles []downloader.LocalRomFileInfo
	lr, localFiles, _ = e.dl.AutoLinkMatchingLocalRom(pdir, *rom, lr)
	override := ""
	if lr != nil {
		override = lr.CoreOverride
	}
	activeCore := e.mgr.ActiveCoreFor(pdir, rom.FSName, override)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	online := e.mgr.IsOnline()
	status := e.mgr.InspectRomStatus(ctx, romID, online)

	saveBadge := syncer.ShortBadgeLabel(status.SaveBadge)
	stateBadge := syncer.ShortBadgeLabel(status.StateBadge)
	latestSaveLine := ""
	if status.SaveBadge == syncer.BadgeSynced || status.SaveBadge == syncer.BadgeServerNewer || status.SaveBadge == syncer.BadgeServerOnly {
		if status.ServerSaveName != "" {
			latestSaveLine = formatMetaLine(status.ServerSaveName, status.ServerSaveTime, status.LatestSaveDevice)
		}
	} else if status.LocalSaveName != "" {
		latestSaveLine = formatMetaLine(status.LocalSaveName, status.LocalSaveTime, status.LocalDeviceName)
	}
	latestStateLine := ""
	if status.StateBadge == syncer.BadgeSynced || status.StateBadge == syncer.BadgeServerNewer || status.StateBadge == syncer.BadgeServerOnly {
		if status.ServerLatestStateLabel != "" {
			latestStateLine = formatMetaLine(status.ServerLatestStateLabel, status.ServerLatestStateTime, status.ServerLatestStateDevice)
		}
	} else if status.LocalLatestStateLabel != "" {
		latestStateLine = formatMetaLine(status.LocalLatestStateLabel, status.LocalLatestStateTime, status.LocalDeviceName)
	}

	coverURL := rom.CoverURL
	if coverURL != "" && e.client != nil {
		coverURL = e.client.ResolveURL(coverURL)
	}
	dto := RomDetailDTO{
		ID:              rom.ID,
		PlatformID:      rom.PlatformID,
		PlatformSlug:    rom.PlatformSlug,
		PlatformDir:     pdir,
		PlatformName:    platName,
		Name:            rom.Name,
		Summary:         rom.Summary,
		FSName:          rom.FSName,
		FSSizeBytes:     rom.FSSizeBytes,
		CoverURL:        coverURL,
		LocalCover:      rom.LocalCoverPath,
		Downloaded:      lr != nil,
		ActiveCore:      activeCore,
		CoreOverride:    override,
		ActiveSaveSlot:  status.ActiveSaveSlot,
		SaveBadge:       saveBadge,
		SaveReason:      status.SaveReason,
		StateBadge:      stateBadge,
		StateReason:     status.StateReason,
		LatestSaveLine:  latestSaveLine,
		LatestStateLine: latestStateLine,
		CheckedOnline:   status.CheckedOnline,
		LocalStateCount: status.LocalStateCount,
		ServerStateCnt:  status.ServerStateCount,
	}
	if lr != nil {
		dto.LocalPath = lr.LocalPath
		dto.RomStem = lr.RomStem
	}
	dto.MultiFile = rom.MultiFile
	localByName := map[string]string{}
	for _, lf := range localFiles {
		localByName[strings.ToLower(lf.FileName)] = lf.Path
		dto.LocalFiles = append(dto.LocalFiles, LocalRomFileDTO{
			Path:      lf.Path,
			FileName:  lf.FileName,
			SizeBytes: lf.SizeBytes,
			IsActive:  lf.IsActive,
		})
	}
	for _, f := range rom.Files {
		lp, ok := localByName[strings.ToLower(filepath.Base(f.FileName))]
		dto.Files = append(dto.Files, RomFileDTO{
			ID:            f.ID,
			FileName:      f.FileName,
			FilePath:      f.FilePath,
			FileSizeBytes: f.FileSizeBytes,
			IsLocal:       ok,
			LocalPath:     lp,
		})
	}
	return marshalJSON(dto)
}

func (e *Engine) RefreshRomDetailJSON(romID int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := e.dl.RefreshRomMetadata(ctx, romID); err != nil {
		return "", err
	}
	return e.GetRomDetailJSON(romID)
}

func (e *Engine) SetActiveLocalRomFile(romID int, filePath string) error {
	rom, err := e.store.GetRom(romID)
	if err != nil || rom == nil {
		return fmt.Errorf("rom %d not found", romID)
	}
	plat, _ := e.store.GetPlatformByID(rom.PlatformID)
	fsSlug := ""
	if plat != nil {
		fsSlug = plat.FSSlug
	}
	pdir := emu.ResolvePlatformDir(rom.PlatformSlug, fsSlug, e.cfg.PlatformOverrides)
	return e.dl.SetActiveLocalRomFile(romID, pdir, filePath)
}

func (e *Engine) DeleteLocalRomFile(romID int, filePath string) error {
	rom, err := e.store.GetRom(romID)
	if err != nil || rom == nil {
		return fmt.Errorf("rom %d not found", romID)
	}
	plat, _ := e.store.GetPlatformByID(rom.PlatformID)
	fsSlug := ""
	if plat != nil {
		fsSlug = plat.FSSlug
	}
	pdir := emu.ResolvePlatformDir(rom.PlatformSlug, fsSlug, e.cfg.PlatformOverrides)
	return e.dl.DeleteSingleLocalRomFile(romID, pdir, filePath)
}

func formatMetaLine(name string, ts time.Time, device string) string {
	parts := []string{name}
	if !ts.IsZero() {
		parts = append(parts, ts.Local().Format("2006-01-02 15:04"))
	}
	if device != "" {
		parts = append(parts, device)
	}
	return strings.Join(parts, " · ")
}

func (e *Engine) ListRecentGamesJSON(limit int) (string, error) {
	return e.listRecentGamesInternal(limit, e.mgr.IsOnline())
}

// ListRecentGamesOnlineJSON probes connectivity when offline, then fetches recent games.
func (e *Engine) ListRecentGamesOnlineJSON(limit int) (string, error) {
	online := e.mgr.IsOnline()
	if !online {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		online, _ = e.mgr.CheckOnline(ctx)
		cancel()
	}
	return e.listRecentGamesInternal(limit, online)
}

// ListRecentGamesCachedJSON returns locally cached recent games instantly with zero network calls.
func (e *Engine) ListRecentGamesCachedJSON(limit int) (string, error) {
	return e.listRecentGamesInternal(limit, false)
}

func (e *Engine) listRecentGamesInternal(limit int, online bool) (string, error) {
	if limit <= 0 {
		limit = 30
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	entries, err := e.mgr.BuildRecentGames(ctx, online, limit)
	if err != nil {
		return "", err
	}
	plats, _ := e.store.ListPlatforms()
	platMap := map[int]store.Platform{}
	for _, p := range plats {
		platMap[p.ID] = p
	}
	out := make([]RecentGameDTO, 0, len(entries))
	for _, rg := range entries {
		p := platMap[rg.Rom.PlatformID]
		coverURL := rg.Rom.CoverURL
		if coverURL != "" && e.client != nil {
			coverURL = e.client.ResolveURL(coverURL)
		}
		platName := p.Name
		if platName == "" {
			platName = rg.Rom.PlatformSlug
		}
		isLocal := !rg.IsFromOtherDevice
		badge := "SYNC"
		if rg.CachedOffline {
			badge = "OFFLINE"
		} else if rg.IsFromOtherDevice {
			badge = "OTHER"
		} else if !rg.IsLocal {
			badge = "CLOUD"
		}
		kind := "play"
		if rg.HasServerState {
			kind = "state"
		} else if rg.HasServerSave {
			kind = "save"
		}
		reason := rg.SourceDevice
		if rg.CachedOffline {
			reason = strings.TrimSpace(reason + " (cached)")
		}
		out = append(out, RecentGameDTO{
			RomID:         rg.Rom.ID,
			PlatformID:    rg.Rom.PlatformID,
			PlatformSlug:  rg.Rom.PlatformSlug,
			PlatformDir:   emu.ResolvePlatformDir(rg.Rom.PlatformSlug, p.FSSlug, e.cfg.PlatformOverrides),
			PlatformName:  platName,
			RomName:       rg.Rom.Name,
			CoverURL:      coverURL,
			LocalCover:    rg.Rom.LocalCoverPath,
			Downloaded:    rg.IsLocal,
			LastPlayedMs:  rg.PlayedAt.UnixMilli(),
			SourceDevice:  rg.SourceDevice,
			IsLocalDevice: isLocal,
			SaveSlot:      rg.SaveSlot,
			LatestKind:    kind,
			Badge:         badge,
			BadgeReason:   reason,
		})
	}
	return marshalJSON(out)
}

func (e *Engine) EnsureCoverPath(romID int) (string, error) {
	rom, err := e.store.GetRom(romID)
	if err != nil || rom == nil {
		return "", fmt.Errorf("rom %d not found", romID)
	}
	if rom.LocalCoverPath != "" {
		if _, err := os.Stat(rom.LocalCoverPath); err == nil {
			return rom.LocalCoverPath, nil
		}
	}
	if rom.CoverURL == "" {
		return "", nil
	}
	coverDir := filepath.Join(e.cfg.CacheDir(), "covers")
	_ = os.MkdirAll(coverDir, 0o755)
	dest := filepath.Join(coverDir, fmt.Sprintf("rom_%d.jpg", romID))
	if _, err := os.Stat(dest); err == nil {
		return dest, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := e.client.DownloadCover(ctx, rom.CoverURL, dest); err != nil {
		return "", err
	}
	_ = e.store.SetRomLocalCover(romID, dest)
	return dest, nil
}

func (e *Engine) DownloadRom(romID int, listener ProgressListener) (string, error) {
	return e.DownloadRomFile(romID, 0, false, false, listener)
}

func (e *Engine) DownloadRomFile(romID int, fileID int, downloadAll bool, replaceExisting bool, listener ProgressListener) (string, error) {
	rom, err := e.store.GetRom(romID)
	if err != nil || rom == nil {
		return "", fmt.Errorf("rom %d not found", romID)
	}
	plat, _ := e.store.GetPlatformByID(rom.PlatformID)
	fsSlug := ""
	if plat != nil {
		fsSlug = plat.FSSlug
	}
	pdir := emu.ResolvePlatformDir(rom.PlatformSlug, fsSlug, e.cfg.PlatformOverrides)

	ctx, cancel := context.WithCancel(context.Background())
	e.mu.Lock()
	if e.dlCancel != nil {
		e.dlCancel()
	}
	e.dlCancel = cancel
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.dlCancel = nil
		e.mu.Unlock()
		cancel()
	}()

	opts := downloader.RomDownloadOptions{
		SelectedFileID:  fileID,
		DownloadAll:     downloadAll,
		ReplaceExisting: replaceExisting,
	}
	res, err := e.dl.DownloadRomWithOptions(ctx, *rom, pdir, opts, func(p downloader.StageProgress) {
		if listener != nil {
			cur := int64(0)
			tot := int64(1000)
			if p.Fraction >= 0 {
				cur = int64(p.Fraction * 1000)
			} else {
				cur = -1
			}
			listener.OnProgress(p.Title, cur, tot, p.Detail)
		}
	})
	if err != nil {
		return "", err
	}
	// Pull latest saves/states right after download when online.
	if e.mgr.IsOnline() && e.cfg.AutoSyncOnPlay {
		sCtx, sCancel := context.WithTimeout(context.Background(), 30*time.Second)
		_ = e.mgr.SyncRom(sCtx, romID)
		sCancel()
	}
	return res.LocalPath, nil
}

func (e *Engine) CancelDownload() {
	e.mu.Lock()
	if e.dlCancel != nil {
		e.dlCancel()
		e.dlCancel = nil
	}
	e.mu.Unlock()
}

func (e *Engine) DeleteLocalRom(romID int, deleteSaves bool) error {
	return e.dl.DeleteLocalRomWithOptions(romID, deleteSaves)
}

func (e *Engine) SyncAll(listener ProgressListener) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	res := e.mgr.SyncAll(ctx, func(msg string) {
		if listener != nil {
			listener.OnProgress("sync", -1, -1, msg)
		}
	})
	_ = e.dl.ScanAndSyncLocalRoms(ctx, e.localPlatDirs(), func(msg string) {
		if listener != nil {
			listener.OnProgress("local_scan", -1, -1, msg)
		}
	})
	return marshalJSON(fromSyncResult(res))
}

func (e *Engine) SyncRomJSON(romID int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res := e.mgr.SyncRom(ctx, romID)
	return marshalJSON(fromSyncResult(res))
}

func toConflictDTO(c syncer.SyncConflict) SyncConflictDTO {
	raw, _ := json.Marshal(c)
	return SyncConflictDTO{
		Kind:            c.Kind,
		RomID:           c.RomID,
		RomName:         c.RomName,
		PlatformDir:     c.PlatformDir,
		SlotKey:         c.SlotKey,
		FileName:        c.FileName,
		LocalPath:       c.LocalPath,
		LocalMD5:        c.LocalMD5,
		LocalSize:       c.LocalSize,
		LocalModTimeMs:  c.LocalModTime.UnixMilli(),
		LocalCore:       c.LocalCore,
		LocalThumb:      c.LocalThumb,
		ServerID:        c.ServerID,
		ServerMD5:       c.ServerMD5,
		ServerSize:      c.ServerSize,
		ServerModTimeMs: c.ServerModTime.UnixMilli(),
		ServerCore:      c.ServerCore,
		ServerDevice:    c.ServerDevice,
		ServerThumbURL:  c.ServerThumbURL,
		Reason:          c.Reason,
		RawJSON:         string(raw),
	}
}

func (e *Engine) ListConflictsJSON() (string, error) {
	list := e.mgr.Conflicts()
	out := make([]SyncConflictDTO, 0, len(list))
	for _, c := range list {
		out = append(out, toConflictDTO(c))
	}
	return marshalJSON(out)
}

func (e *Engine) ResolveConflict(conflictJSON, choice, newSlotName string) error {
	var c syncer.SyncConflict
	if err := json.Unmarshal([]byte(conflictJSON), &c); err != nil {
		return fmt.Errorf("invalid conflict payload: %w", err)
	}
	var cc syncer.ConflictChoice
	switch strings.ToLower(strings.TrimSpace(choice)) {
	case "keep_local":
		cc = syncer.ChoiceKeepLocal
	case "use_server":
		cc = syncer.ChoiceUseServer
	case "new_slot":
		cc = syncer.ChoiceNewSlot
	case "remove":
		cc = syncer.ChoiceRemove
	case "delete_local":
		cc = syncer.ChoiceDeleteLocal
	case "delete_server":
		cc = syncer.ChoiceDeleteServer
	default:
		cc = syncer.ChoiceSkip
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return e.mgr.ResolveConflictWithOpts(ctx, c, cc, syncer.ConflictResolveOptions{
		NewSlotName: strings.TrimSpace(newSlotName),
	})
}

func (e *Engine) BuildSaveCatalogJSON(romID int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	entries, err := e.mgr.BuildSaveCatalogForRom(ctx, romID, e.mgr.IsOnline())
	if err != nil {
		return "", err
	}
	out := make([]SaveEntryDTO, 0, len(entries))
	for _, en := range entries {
		raw, _ := json.Marshal(en)
		var ltMs, stMs int64
		if !en.LocalModTime.IsZero() {
			ltMs = en.LocalModTime.UnixMilli()
		}
		if !en.ServerModTime.IsZero() {
			stMs = en.ServerModTime.UnixMilli()
		}
		thumbURL := ""
		if en.ServerRaw != nil && en.ServerRaw.Screenshot != nil {
			rawThumb := en.ServerRaw.Screenshot.DownloadPath
			if rawThumb == "" {
				rawThumb = en.ServerRaw.Screenshot.FullPath
			}
			if rawThumb != "" {
				thumbURL = rawThumb
				if e.client != nil {
					thumbURL = e.client.ResolveURL(thumbURL)
				}
			}
		}
		displayName := en.Slot
		if displayName == "" {
			if en.IsBrowserSave {
				displayName = "Browser Save"
			} else {
				displayName = en.LocalFileName
			}
		}
		devLabel := en.DeviceLabel
		if devLabel == "" {
			devLabel = en.ServerDevice
		}
		out = append(out, SaveEntryDTO{
			SlotName:        en.Slot,
			DisplayName:     displayName,
			Location:        string(en.Location),
			Badge:           syncer.ShortBadgeLabel(en.Badge),
			Reason:          en.Reason,
			IsActive:        en.IsActive,
			HasLocal:        en.HasLocal,
			HasServer:       en.HasServer,
			IsHistorical:    en.IsHistorical,
			LocalPath:       en.LocalPath,
			LocalSize:       en.LocalSize,
			LocalTimeMs:     ltMs,
			LocalCore:       en.LocalCore,
			LocalThumb:      en.LocalThumbPath,
			ServerID:        en.ServerID,
			ServerSize:      en.ServerSize,
			ServerTimeMs:    stMs,
			ServerCore:      en.ServerCore,
			ServerDevice:    devLabel,
			ServerThumbURL:  thumbURL,
			EffectiveTimeMs: en.EffectiveTime().UnixMilli(),
			CompatStatus:    en.CompatBadge,
			RawJSON:         string(raw),
		})
	}
	return marshalJSON(out)
}

func (e *Engine) BuildStateCatalogJSON(romID int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	entries, err := e.mgr.BuildStateCatalogForRom(ctx, romID, e.mgr.IsOnline())
	if err != nil {
		return "", err
	}
	out := make([]StateEntryDTO, 0, len(entries))
	for _, en := range entries {
		raw, _ := json.Marshal(en)
		var ltMs, stMs int64
		if !en.LocalModTime.IsZero() {
			ltMs = en.LocalModTime.UnixMilli()
		}
		if !en.ServerModTime.IsZero() {
			stMs = en.ServerModTime.UnixMilli()
		}
		thumbURL := en.ServerThumbURL
		if thumbURL != "" && e.client != nil {
			thumbURL = e.client.ResolveURL(thumbURL)
		}
		devLabel := en.DeviceLabel
		if devLabel == "" {
			devLabel = en.ServerDevice
		}
		out = append(out, StateEntryDTO{
			SlotKey:         en.SlotKey,
			DisplayName:     en.DisplayName,
			Location:        string(en.Location),
			Badge:           syncer.ShortBadgeLabel(en.Badge),
			Reason:          en.Reason,
			HasLocal:        en.HasLocal,
			HasServer:       en.HasServer,
			IsHistorical:    en.IsHistorical,
			LocalPath:       en.LocalPath,
			LocalSize:       en.LocalSize,
			LocalTimeMs:     ltMs,
			LocalCore:       en.LocalCore,
			LocalThumb:      en.LocalThumbPath,
			ServerID:        en.ServerID,
			ServerSize:      en.ServerSize,
			ServerTimeMs:    stMs,
			ServerCore:      en.ServerCore,
			ServerDevice:    devLabel,
			ServerThumbURL:  thumbURL,
			EffectiveTimeMs: en.EffectiveTime().UnixMilli(),
			CompatStatus:    en.CompatBadge,
			RawJSON:         string(raw),
		})
	}
	return marshalJSON(out)
}

func (e *Engine) GetAuthHeader() string {
	e.mu.Lock()
	c := e.client
	e.mu.Unlock()
	if c == nil {
		return ""
	}
	return c.AuthHeader()
}

func (e *Engine) EnsureStateThumbPath(romID int, entryJSON string) (string, error) {
	var en syncer.StateEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return "", err
	}
	if en.LocalThumbPath != "" {
		if _, err := os.Stat(en.LocalThumbPath); err == nil {
			return en.LocalThumbPath, nil
		}
	}
	if en.ServerRaw == nil || en.ServerRaw.Screenshot == nil {
		return "", nil
	}
	thumbDir := filepath.Join(e.cfg.CacheDir(), "thumbs")
	_ = os.MkdirAll(thumbDir, 0o755)
	dest := filepath.Join(thumbDir, fmt.Sprintf("state_%d_%d.png", romID, en.ServerID))
	if _, err := os.Stat(dest); err == nil {
		return dest, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := e.client.DownloadStateScreenshot(ctx, *en.ServerRaw, dest); err != nil {
		return "", err
	}
	return dest, nil
}

func (e *Engine) SwitchSaveSlot(romID int, entryJSON string) error {
	var en syncer.SaveSlotEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return e.mgr.SwitchSaveSlot(ctx, romID, en)
}

func (e *Engine) DuplicateSaveToSlot(romID int, entryJSON, newSlot string, switchToNew bool) error {
	var en syncer.SaveSlotEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return e.mgr.DuplicateSaveToSlot(ctx, romID, en, newSlot, switchToNew)
}

func (e *Engine) UploadSaveSlot(romID int, entryJSON string, overwrite bool) error {
	var en syncer.SaveSlotEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return e.mgr.UploadSaveSlot(ctx, romID, en, overwrite)
}

func (e *Engine) DeleteLocalSave(romID int, entryJSON string) error {
	var en syncer.SaveSlotEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return err
	}
	return e.mgr.DeleteLocalSave(romID, en)
}

func (e *Engine) DeleteServerSave(romID int, entryJSON string) error {
	var en syncer.SaveSlotEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return e.mgr.DeleteServerSave(ctx, romID, en)
}

func (e *Engine) UploadLocalState(romID int, entryJSON string) error {
	var en syncer.StateEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return e.mgr.UploadLocalState(ctx, romID, en)
}

func (e *Engine) DownloadServerStateToSlot(romID int, entryJSON, targetSlot string) (string, error) {
	var en syncer.StateEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return e.mgr.DownloadServerStateToSlot(ctx, romID, en, targetSlot)
}

func (e *Engine) DeleteLocalState(romID int, entryJSON string) error {
	var en syncer.StateEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return err
	}
	return e.mgr.DeleteLocalState(romID, en)
}

func (e *Engine) DeleteServerState(romID int, entryJSON string) error {
	var en syncer.StateEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return e.mgr.DeleteServerState(ctx, romID, en)
}

func (e *Engine) findStateEntry(ctx context.Context, romID int, stateKeyOrJSON string) (*syncer.StateEntry, error) {
	key := strings.TrimSpace(stateKeyOrJSON)
	if key == "" {
		return nil, nil
	}
	if strings.HasPrefix(key, "{") {
		var parsed syncer.StateEntry
		if err := json.Unmarshal([]byte(key), &parsed); err == nil {
			return &parsed, nil
		}
	}
	entries, err := e.mgr.BuildStateCatalogForRom(ctx, romID, e.mgr.IsOnline())
	if err != nil {
		return nil, err
	}
	for i := range entries {
		if entries[i].EntryID == key || entries[i].SlotKey == key {
			return &entries[i], nil
		}
	}
	return nil, nil
}

func (e *Engine) CheckLaunchCompatJSON(romID int, stateSlotKey string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	st, _ := e.findStateEntry(ctx, romID, stateSlotKey)
	warn := e.mgr.CheckLaunchCompatibility(ctx, romID, st, e.mgr.IsOnline())
	return marshalJSON(warn)
}

func (e *Engine) PrepareLaunchJSON(romID int, stateSlotKey, coreOverride, retroarchPkg string, manageConfig bool) (string, error) {
	return e.PrepareLaunchWithBIOSJSON(romID, stateSlotKey, coreOverride, "", retroarchPkg, manageConfig)
}

func (e *Engine) PrepareLaunchWithBIOSJSON(romID int, stateSlotKey, coreOverride, biosModeOverride, retroarchPkg string, manageConfig bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var loadState *syncer.StateEntry
	skipSaveSync := false
	trimmedStateKey := strings.TrimSpace(stateSlotKey)
	switch {
	case trimmedStateKey == "__SAVE_ONLY_NOSYNC__":
		// Boot directly from the selected battery save without pre-launch sync overwriting it.
		loadState = nil
		skipSaveSync = true
	case trimmedStateKey == "__SAVE_ONLY__":
		// Explicitly boot from battery save (.srm), ignoring PlayButtonMode = latest_state_*.
		loadState = nil
	case trimmedStateKey != "":
		st, err := e.findStateEntry(ctx, romID, trimmedStateKey)
		if err != nil {
			return "", err
		}
		loadState = st
	case e.cfg.PlayButtonMode == "latest_state_all" || e.cfg.PlayButtonMode == "latest_state_local":
		localOnly := e.cfg.PlayButtonMode == "latest_state_local"
		if st, err := e.mgr.ResolveLatestStateForPlay(ctx, romID, localOnly); err == nil && st != nil {
			loadState = st
		}
	}
	spec, err := e.mgr.PrepareExternalLaunch(ctx, syncer.LaunchRequest{
		RomID:                 romID,
		CoreOverride:          strings.TrimSpace(coreOverride),
		LoadState:             loadState,
		BIOSModeOverride:      strings.TrimSpace(biosModeOverride),
		SkipPreLaunchSaveSync: skipSaveSync,
	}, retroarchPkg, manageConfig)
	if err != nil {
		var mse *syncer.MissingServerStateError
		if errors.As(err, &mse) {
			j, _ := json.Marshal(MissingStateErrorDTO{
				Kind:    "missing_server_state",
				RomID:   mse.RomID,
				StateID: mse.StateID,
				Label:   mse.Label,
				Message: mse.Error(),
			})
			return "", errors.New("MISSING_STATE:" + string(j))
		}
		return "", err
	}
	return marshalJSON(spec)
}

func (e *Engine) PollActiveSessionJSON(sessionID string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := e.mgr.PollExternalSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	return marshalJSON(res)
}

func (e *Engine) FinishActiveSessionJSON(sessionID string) (string, error) {
	return e.finishActiveSession(sessionID, false)
}

func (e *Engine) FinishActiveSessionDeferredJSON(sessionID string) (string, error) {
	return e.finishActiveSession(sessionID, true)
}

func (e *Engine) finishActiveSession(sessionID string, deferSync bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	out, err := e.mgr.FinishExternalSessionWithOpts(ctx, sessionID, deferSync)
	if err != nil {
		return "", err
	}
	res := FinishSessionDTO{
		Offline:       out.Offline,
		EffectiveCore: out.EffectiveCore,
		Uploaded:      out.SyncResult.Uploaded,
		Downloaded:    out.SyncResult.Downloaded,
		Queued:        out.Queued,
		ConflictCount: len(out.SyncResult.Conflicts),
		Errors:        out.SyncResult.Errors,
	}
	if out.SessionDiag != nil {
		res.StateLoadFailed = out.SessionDiag.StateLoadFailed
		res.CoreMissing = out.SessionDiag.CoreMissing
		res.DiagMessage = out.SessionDiag.Message
		res.SuggestedCores = out.SessionDiag.SuggestedCores
	}
	return marshalJSON(res)
}

func (e *Engine) FlushPendingQueueJSON() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	res := e.mgr.SyncPendingQueue(ctx)
	return marshalJSON(fromSyncResult(res))
}

func (e *Engine) ListRequiredCoresJSON() (string, error) {
	coresDir := filepath.Join(e.storageRoot, "cores")
	if strings.TrimSpace(e.storageRoot) == "" {
		coresDir = filepath.Join(filepath.Dir(e.cfg.RomsDir), "cores")
	}
	entries := e.mgr.BuildRequiredCoresForPlatforms(coresDir, true)
	out := make([]RequiredCoreDTO, 0, len(entries))
	for _, en := range entries {
		out = append(out, RequiredCoreDTO{
			CoreName:           en.CoreName,
			DisplayName:        en.DisplayName,
			SoFileName:         en.SoFileName,
			Platforms:          en.Platforms,
			LocalVersion:       en.LocalVersion,
			Downloaded:         en.Downloaded,
			InRetroArch:        en.InRetroArch,
			Status:             en.Status,
			LocalPath:          en.DownloadedPath,
			Detected:           en.Detected,
			DetectedPaths:      en.DetectedPaths,
			ActivePath:         en.ActivePath,
			HasOSBundled:       en.HasOSBundled,
			HasBackup:          en.HasBackup,
			BackupOriginalPath: en.BackupOriginalPath,
			BackupCreatedAt:    en.BackupCreatedAt,
		})
	}
	return marshalJSON(out)
}

func (e *Engine) PrepareRetroArchCoreProbeJSON(retroarchPkg string) (string, error) {
	sharedRoot := e.storageRoot
	if strings.TrimSpace(sharedRoot) == "" {
		sharedRoot = filepath.Dir(e.cfg.RomsDir)
	}
	coresDir := filepath.Join(sharedRoot, "cores")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	entries := e.mgr.BuildRequiredCoresForPlatforms(coresDir, true)
	coreNames := make([]string, 0, len(entries))
	for _, en := range entries {
		coreNames = append(coreNames, en.CoreName)
		if strings.TrimSpace(en.LocalVersion) == "" {
			_ = emu.FetchCoreInfoMetadata(ctx, en.CoreName, coresDir)
		}
		_ = emu.FetchAndroidCoreInfoMetadata(ctx, en.CoreName, coresDir)
	}
	cfgPath, cachePath, err := syncer.PrepareRetroArchCoreProbe(sharedRoot, retroarchPkg, coreNames)
	if err != nil {
		return "", err
	}
	return marshalJSON(struct {
		ConfigPath string `json:"config_path"`
		CachePath  string `json:"cache_path"`
	}{
		ConfigPath: cfgPath,
		CachePath:  cachePath,
	})
}

func (e *Engine) PrepareRetroArchManageConfig(retroarchPkg string) (string, error) {
	sharedRoot := e.storageRoot
	if strings.TrimSpace(sharedRoot) == "" {
		sharedRoot = filepath.Dir(e.cfg.RomsDir)
	}
	return syncer.WriteRetroArchManageConfig(sharedRoot, retroarchPkg)
}

func (e *Engine) SyncRequiredCoresJSON() (string, error) {
	sharedRoot := e.storageRoot
	if strings.TrimSpace(sharedRoot) == "" {
		sharedRoot = filepath.Dir(e.cfg.RomsDir)
	}
	coresDir := filepath.Join(sharedRoot, "cores")
	probeCache := filepath.Join(sharedRoot, "retroarch", "probe_info", "core_info.cache")
	if cached, err := syncer.ParseRetroArchCoreInfoCache(probeCache); err == nil && len(cached) > 0 {
		syncer.SaveDetectedAndroidCores(filepath.Join(e.cfg.AppDir(), "detected_retroarch_cores.json"), cached)
		log.Printf("SyncRequiredCoresJSON: parsed %d installed core(s) from RetroArch core_info.cache", len(cached))
	} else if err != nil && !os.IsNotExist(err) {
		log.Printf("SyncRequiredCoresJSON: parse probe cache failed: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if plats, err := e.store.ListPlatforms(); err == nil && len(plats) == 0 && e.mgr.IsOnline() {
		_ = e.mgr.RefreshCatalog(ctx, nil)
	}
	entries := e.mgr.BuildRequiredCoresForPlatforms(coresDir, true)
	for _, en := range entries {
		if strings.TrimSpace(en.LocalVersion) == "" {
			_ = emu.FetchCoreInfoMetadata(ctx, en.CoreName, coresDir)
		}
	}
	return e.ListRequiredCoresJSON()
}

func (e *Engine) IsInsecureSkipVerify() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg != nil && e.cfg.InsecureSkipVerify
}

func (e *Engine) InspectCoreJSON(coreName string) (string, error) {
	insp := e.mgr.InspectCore(coreName)
	return marshalJSON(insp)
}

func (e *Engine) InstallAndroidCoreWithBackupJSON(coreName string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	insp, err := e.mgr.InstallCoreWithBackup(ctx, coreName, "")
	if err != nil {
		return "", err
	}
	return marshalJSON(insp)
}

func (e *Engine) RollbackAndroidCoreJSON(coreName string) (string, error) {
	insp, err := e.mgr.RollbackCore(coreName)
	if err != nil {
		return "", err
	}
	return marshalJSON(insp)
}

func (e *Engine) DownloadAndroidCore(coreName string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	insp, err := e.mgr.InstallCoreWithBackup(ctx, coreName, "")
	if err != nil {
		return "", err
	}
	if insp.Backup != nil && insp.Backup.InstalledPath != "" {
		return insp.Backup.InstalledPath, nil
	}
	if insp.ActivePath != "" && !insp.HasOSBundled {
		return insp.ActivePath, nil
	}
	coresDir := filepath.Join(e.storageRoot, "cores")
	if strings.TrimSpace(e.storageRoot) == "" {
		coresDir = filepath.Join(filepath.Dir(e.cfg.RomsDir), "cores")
	}
	return filepath.Join(coresDir, insp.SoFileName), nil
}

func (e *Engine) DownloadAllAndroidCores(listener ProgressListener) (string, error) {
	return e.DownloadAllAndroidCoresWithOpts(false, listener)
}

func (e *Engine) DownloadAllAndroidCoresWithOpts(reinstallExisting bool, listener ProgressListener) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	updated, skipped, errs := e.mgr.UpdateAllCoresWithOpts(ctx, reinstallExisting, func(msg string) {
		if listener != nil {
			listener.OnProgress("cores", -1, -1, msg)
		}
	})
	if errs == nil {
		errs = []string{}
	}
	return marshalJSON(CoreDownloadSummaryDTO{
		Downloaded: updated,
		Skipped:    skipped,
		Errors:     errs,
	})
}

// BuildSettingsBundleJSON fetches BIOS entries, required cores, and unified overview
// in a single scan pass to eliminate redundant hashing and HTTP calls.
func (e *Engine) BuildSettingsBundleJSON() (string, error) {
	coresDir := filepath.Join(e.storageRoot, "cores")
	if strings.TrimSpace(e.storageRoot) == "" {
		coresDir = filepath.Join(filepath.Dir(e.cfg.RomsDir), "cores")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	bundle, _ := e.mgr.BuildBIOSCompatBundle(ctx, coresDir, true, e.mgr.IsOnline())
	ov := &syncer.BIOSOverview{Emulators: []syncer.EmulatorReadinessEntry{}, OtherBIOS: []syncer.BIOSEntry{}}
	biosEntries := []syncer.BIOSEntry{}
	reqDTOs := []RequiredCoreDTO{}
	if bundle != nil {
		if bundle.Overview != nil {
			ov = bundle.Overview
			if ov.Emulators == nil {
				ov.Emulators = []syncer.EmulatorReadinessEntry{}
			}
			if ov.OtherBIOS == nil {
				ov.OtherBIOS = []syncer.BIOSEntry{}
			}
		}
		if bundle.BIOSEntries != nil {
			biosEntries = bundle.BIOSEntries
		}
		for _, en := range bundle.RequiredCores {
			reqDTOs = append(reqDTOs, RequiredCoreDTO{
				CoreName:           en.CoreName,
				DisplayName:        en.DisplayName,
				SoFileName:         en.SoFileName,
				Platforms:          en.Platforms,
				LocalVersion:       en.LocalVersion,
				Downloaded:         en.Downloaded,
				InRetroArch:        en.InRetroArch,
				Status:             en.Status,
				LocalPath:          en.DownloadedPath,
				Detected:           en.Detected,
				DetectedPaths:      en.DetectedPaths,
				ActivePath:         en.ActivePath,
				HasOSBundled:       en.HasOSBundled,
				HasBackup:          en.HasBackup,
				BackupOriginalPath: en.BackupOriginalPath,
				BackupCreatedAt:    en.BackupCreatedAt,
			})
		}
	}
	return marshalJSON(struct {
		Overview      *syncer.BIOSOverview `json:"overview"`
		BIOSEntries   []syncer.BIOSEntry   `json:"bios_entries"`
		RequiredCores []RequiredCoreDTO    `json:"required_cores"`
	}{
		Overview:      ov,
		BIOSEntries:   biosEntries,
		RequiredCores: reqDTOs,
	})
}

func (e *Engine) BuildBIOSCatalogJSON() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	items, err := e.mgr.BuildBIOSCatalog(ctx, e.mgr.IsOnline())
	if err != nil {
		return "", err
	}
	return marshalJSON(items)
}

func (e *Engine) BuildCoreCompatCatalogJSON() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	items, err := e.mgr.BuildCoreCompatCatalog(ctx, e.mgr.IsOnline())
	if err != nil {
		return "", err
	}
	return marshalJSON(items)
}

func (e *Engine) SmartSyncAllBIOS(mode string, listener ProgressListener) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	dl, up, skip, errs := e.mgr.SmartSyncAllBIOS(ctx, mode, func(msg string) {
		if listener != nil {
			listener.OnProgress("bios", -1, -1, msg)
		}
	})
	if errs == nil {
		errs = []string{}
	}
	return marshalJSON(BIOSSyncAllDTO{
		Downloaded: dl,
		Uploaded:   up,
		Skipped:    skip,
		Errors:     errs,
	})
}

func (e *Engine) SyncSingleBIOS(entryJSON string) error {
	var en syncer.BIOSEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return e.mgr.SyncSingleBIOSFromServer(ctx, en)
}

func (e *Engine) UploadSingleBIOS(entryJSON string) error {
	var en syncer.BIOSEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return e.mgr.UploadSingleBIOSToServer(ctx, en)
}

func (e *Engine) DeleteLocalBIOS(entryJSON string) error {
	var en syncer.BIOSEntry
	if err := json.Unmarshal([]byte(entryJSON), &en); err != nil {
		return err
	}
	return e.mgr.DeleteLocalBIOS(en)
}

func (e *Engine) BuildBIOSOverviewJSON() (string, error) {
	coresDir := filepath.Join(e.storageRoot, "cores")
	if strings.TrimSpace(e.storageRoot) == "" {
		coresDir = filepath.Join(filepath.Dir(e.cfg.RomsDir), "cores")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ov, err := e.mgr.BuildBIOSOverview(ctx, coresDir, true, e.mgr.IsOnline())
	if ov == nil {
		ov = &syncer.BIOSOverview{Emulators: []syncer.EmulatorReadinessEntry{}, OtherBIOS: []syncer.BIOSEntry{}}
	}
	if ov.Emulators == nil {
		ov.Emulators = []syncer.EmulatorReadinessEntry{}
	}
	if ov.OtherBIOS == nil {
		ov.OtherBIOS = []syncer.BIOSEntry{}
	}
	// Return partial local overview even if server fetch had a transient error.
	_ = err
	return marshalJSON(ov)
}

func (e *Engine) ImportBIOSFileJSON(srcPath, displayName string, platformID int, subDir string, uploadToServer, allowUnverifiedOverwrite, allowCustom bool) (string, error) {
	f, err := os.Open(srcPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	name := strings.TrimSpace(displayName)
	if name == "" {
		name = filepath.Base(srcPath)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	res, err := e.mgr.ImportBIOSFileFromStreamWithOpts(ctx, name, f, platformID, subDir, uploadToServer, allowUnverifiedOverwrite, allowCustom)
	if err != nil {
		return "", err
	}
	return marshalJSON(res)
}

func (e *Engine) GetAvailableCoresJSON(platformDir string) (string, error) {
	cores := e.mgr.AvailableCores(platformDir)
	if len(cores) == 0 {
		if def := emu.DefaultCores[strings.ToLower(strings.TrimSpace(platformDir))]; def != "" {
			cores = []string{def}
		}
	}
	sort.Strings(cores)
	return marshalJSON(cores)
}

func (e *Engine) SetRomCoreOverride(romID int, core string) error {
	return e.store.SetRomCoreOverride(romID, strings.TrimSpace(core))
}

func (e *Engine) ReadLogs(maxLines int) (string, error) {
	if maxLines <= 0 {
		maxLines = 200
	}
	logPath := filepath.Join(e.cfg.LogsDir(), "romm-sync.log")
	lines, _, err := logging.ReadTailLines(logPath, maxLines)
	if err != nil {
		return "", err
	}
	return strings.Join(lines, "\n"), nil
}

func (e *Engine) ReadLogsFull() (string, error) {
	logPath := filepath.Join(e.cfg.LogsDir(), "romm-sync.log")
	lines, _, err := logging.ReadAllLines(logPath)
	if err != nil {
		return "", err
	}
	return strings.Join(lines, "\n"), nil
}

func (e *Engine) ReadLogsCompact(maxLines int) (string, error) {
	if maxLines <= 0 {
		maxLines = 100
	}
	logPath := filepath.Join(e.cfg.LogsDir(), "romm-sync.log")
	lines, totalSize, totalRaw, err := logging.ReadCompactLines(logPath, maxLines)
	if err != nil {
		return "", err
	}
	header := fmt.Sprintf("# RomM-Sync Compact Log (showing latest %d of %d total lines, %.1f KB on disk)", len(lines), totalRaw, float64(totalSize)/1024.0)
	if len(lines) == 0 {
		return header, nil
	}
	return header + "\n" + strings.Join(lines, "\n"), nil
}

func (e *Engine) ReadLogsCompactWithRetroArchConfig(maxLines int, retroarchPkg, androidSummary string) (string, error) {
	e.mu.Lock()
	appDir := e.appDir
	storageRoot := e.storageRoot
	if storageRoot == "" && e.cfg != nil && e.cfg.RomsDir != "" {
		storageRoot = filepath.Dir(e.cfg.RomsDir)
	}
	serverHost := ""
	if e.cfg != nil && strings.TrimSpace(e.cfg.ServerURL) != "" {
		if u, err := url.Parse(e.cfg.ServerURL); err == nil {
			if u.Scheme != "" && u.Host != "" {
				serverHost = u.Scheme + "://" + u.Host
			} else if u.Host != "" {
				serverHost = u.Host
			}
		}
	}
	var cfgLines []string
	if e.cfg != nil {
		cfgLines = []string{
			fmt.Sprintf("server_origin=%s", serverHost),
			fmt.Sprintf("play_button_mode=%s", e.cfg.PlayButtonMode),
			fmt.Sprintf("sync_policy=%s", e.cfg.SyncPolicy),
			fmt.Sprintf("auto_sync_on_play=%v", e.cfg.AutoSyncOnPlay),
			fmt.Sprintf("sync_states=%v", e.cfg.SyncStates),
			fmt.Sprintf("bios_compat_mode=%s", e.cfg.BIOSCompatMode),
			fmt.Sprintf("bios_sync_mode=%s", e.cfg.BIOSSyncMode),
			fmt.Sprintf("roms_dir=%s", e.cfg.RomsDir),
			fmt.Sprintf("savestates_dir=%s", e.cfg.SaveStatesDir),
			fmt.Sprintf("bios_dir=%s", e.cfg.BIOSDir),
			fmt.Sprintf("device_name=%s", e.cfg.DeviceName),
			fmt.Sprintf("device_id=%s", e.cfg.DeviceID),
		}
	}
	e.mu.Unlock()

	diagHeader := syncer.BuildRetroArchDiagHeader(syncer.RetroArchDiagOptions{
		AppDir:         appDir,
		StorageRoot:    storageRoot,
		RetroArchRoot:  "/storage/emulated/0/RetroArch",
		RetroArchPkg:   retroarchPkg,
		AndroidSummary: androidSummary,
		ConfigSummary:  strings.Join(cfgLines, "\n"),
	})
	compactLog, err := e.ReadLogsCompact(maxLines)
	if err != nil {
		return diagHeader + "\n\n# RomM-Sync Compact Log (unavailable: " + err.Error() + ")", nil
	}
	return diagHeader + "\n\n" + compactLog, nil
}

func (e *Engine) LogMessage(msg string) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return
	}
	log.Printf("[android] %s", msg)
}

func (e *Engine) ClearLogs() error {
	if e.logWriter != nil {
		return e.logWriter.Clear()
	}
	return logging.ClearLogs(e.cfg.LogsDir())
}

func (e *Engine) resolvedStorageRoot() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if strings.TrimSpace(e.storageRoot) != "" {
		return e.storageRoot
	}
	if e.cfg != nil && strings.TrimSpace(e.cfg.RomsDir) != "" {
		return filepath.Dir(e.cfg.RomsDir)
	}
	return ""
}

func (e *Engine) ListRetroArchConfigFilesJSON() (string, error) {
	files := syncer.ListRetroArchConfigFiles(e.resolvedStorageRoot(), "/storage/emulated/0/RetroArch")
	return marshalJSON(files)
}

func (e *Engine) ReadRetroArchConfigFile(targetPath string) (string, error) {
	return syncer.ReadRetroArchConfigFile(e.resolvedStorageRoot(), "/storage/emulated/0/RetroArch", targetPath)
}

func (e *Engine) SaveRetroArchConfigFile(targetPath, content string) error {
	return syncer.SaveRetroArchConfigFile(e.resolvedStorageRoot(), "/storage/emulated/0/RetroArch", targetPath, content)
}

func (e *Engine) RestoreRetroArchConfigBackup(targetPath string) (string, error) {
	return syncer.RestoreRetroArchConfigBackup(e.resolvedStorageRoot(), "/storage/emulated/0/RetroArch", targetPath)
}

func (e *Engine) DeleteRetroArchConfigFile(targetPath string) error {
	return syncer.DeleteRetroArchConfigFile(e.resolvedStorageRoot(), "/storage/emulated/0/RetroArch", targetPath)
}

func (e *Engine) CreateRetroArchConfigFile(coreDisplayName, fileKind string) (string, error) {
	return syncer.CreateRetroArchConfigFile(e.resolvedStorageRoot(), "/storage/emulated/0/RetroArch", coreDisplayName, fileKind)
}

func (e *Engine) PreviewRetroArchZipImportJSON(zipPath, mode string) (string, error) {
	preview, err := syncer.PreviewRetroArchZipImport(zipPath, e.resolvedStorageRoot(), "/storage/emulated/0/RetroArch", mode)
	if err != nil {
		return "", err
	}
	return marshalJSON(preview)
}

func (e *Engine) ApplyRetroArchZipImportJSON(zipPath, mode string) (string, error) {
	res, err := syncer.ApplyRetroArchZipImport(zipPath, e.resolvedStorageRoot(), "/storage/emulated/0/RetroArch", mode)
	if err != nil {
		return "", err
	}
	return marshalJSON(res)
}

func (e *Engine) ResetRetroArchSessionConfig(retroarchPkg string) (string, error) {
	e.mu.Lock()
	menuScale := e.raMenuScale
	e.mu.Unlock()
	return syncer.ResetRetroArchSessionConfig(e.resolvedStorageRoot(), retroarchPkg, syncer.AndroidRetroArchOptions{
		MenuScale:      menuScale,
		InputOverrides: e.raInputOverrides,
	})
}

func (e *Engine) ExportRetroArchConfigZipJSON(outZipPath, mode string) (string, error) {
	res, err := syncer.ExportRetroArchConfigZip(e.resolvedStorageRoot(), "/storage/emulated/0/RetroArch", outZipPath, mode)
	if err != nil {
		return "", err
	}
	return marshalJSON(res)
}


func (e *Engine) CheckForUpdateJSON(currentVersion string) (string, error) {
	e.mu.Lock()
	repoSlug := e.cfg.UpdateRepo
	skipped := e.cfg.SkippedUpdateVersion
	e.mu.Unlock()
	if strings.TrimSpace(currentVersion) == "" {
		currentVersion = version.AppVersion + "-android"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	info, err := updater.CheckLatest(ctx, repoSlug, currentVersion, "android", skipped)
	if err != nil {
		return "", err
	}
	return marshalJSON(info)
}

func (e *Engine) DownloadUpdate(releaseJSON, destPath string, listener ProgressListener) error {
	var info updater.ReleaseInfo
	if err := json.Unmarshal([]byte(releaseJSON), &info); err != nil {
		return fmt.Errorf("invalid release info: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return updater.DownloadAsset(ctx, &info, destPath, func(done, total int64) {
		if listener != nil {
			msg := fmt.Sprintf("Downloading %s...", info.AssetName)
			listener.OnProgress("update", done, total, msg)
		}
	})
}


func (e *Engine) ApplyRecommendedSaveConfig(retroarchPkg string) (string, error) {
	e.mu.Lock()
	menuScale := e.raMenuScale
	e.mu.Unlock()
	return syncer.ApplyRecommendedSaveConfig(e.resolvedStorageRoot(), "/storage/emulated/0/RetroArch", retroarchPkg, syncer.AndroidRetroArchOptions{
		MenuScale:      menuScale,
		InputOverrides: e.raInputOverrides,
	})
}
