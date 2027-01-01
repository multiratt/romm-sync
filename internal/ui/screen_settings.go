package ui

import (
	"context"
	"fmt"
	"image/color"
	"path/filepath"
	"strings"
	"time"

	"romm-sync/internal/logging"
	"romm-sync/internal/version"
	"romm-sync/internal/platform"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/store"
	"romm-sync/internal/ui/gfx"
)

var settingsTabNames = []string{"Sync", "Play & BIOS", "Display & Input", "Account & Logs"}

type settingsState struct {
	tab              int
	cursor           int
	scroll           int
	showHistory      bool
	history          []store.SyncHistoryEntry
	showLogs         bool
	logLines         []string
	logTotalBytes    int64
	logScroll        int
	logFilter        int // 0=ALL, 1=ERR/WARN, 2=STATE/SYNC
	confirmClearLogs bool
	confirmLogout    time.Time
	learningKey      bool
	learnCancel      context.CancelFunc
	learnDeadline    time.Time
}

type settingItem struct {
	id    string
	label string
	val   string
	warn  bool
}

func (a *App) openSettings() {
	a.settings = &settingsState{}
	a.pushScreen(ScreenSettings)
}

func (a *App) settingsVisibleRows() int {
	return maxInt(4, (a.canvas.H-186)/36)
}

func (a *App) logVisibleRows() int {
	return maxInt(8, (a.canvas.H-96)/18)
}

func (a *App) loadLogViewerLines() {
	s := a.settings
	logPath := filepath.Join(a.cfg.LogsDir(), "app.log")
	raw, total, err := logging.ReadTailLines(logPath, 500)
	if err != nil {
		s.logLines = []string{"Failed to read log: " + err.Error()}
		s.logTotalBytes = 0
		s.logScroll = 0
		return
	}
	var filtered []string
	for _, line := range raw {
		if logMatchesFilter(line, s.logFilter) {
			filtered = append(filtered, line)
		}
	}
	s.logLines = filtered
	s.logTotalBytes = total
	visible := a.logVisibleRows()
	if len(filtered) > visible {
		s.logScroll = len(filtered) - visible
	} else {
		s.logScroll = 0
	}
}

func logMatchesFilter(line string, filter int) bool {
	if filter == 0 {
		return true
	}
	upper := strings.ToUpper(line)
	if filter == 1 {
		return strings.Contains(upper, "ERROR") ||
			strings.Contains(upper, "FAIL") ||
			strings.Contains(upper, "WARN") ||
			strings.Contains(upper, "CONFLICT") ||
			strings.Contains(upper, "BIOS")
	}
	// filter == 2: STATE/SYNC
	return strings.Contains(upper, "LAUNCHGAME") ||
		strings.Contains(upper, "AUTO-SWITCH") ||
		strings.Contains(upper, "[STATE]") ||
		strings.Contains(upper, "[CORE]") ||
		strings.Contains(upper, "[OVERRIDE]") ||
		strings.Contains(upper, "SAVESTATE") ||
		strings.Contains(upper, "SAVEDATA") ||
		strings.Contains(upper, "SYNC") ||
		strings.Contains(upper, "POST-PLAY") ||
		strings.Contains(upper, "IN-GAME")
}

func logFilterLabel(filter int) string {
	switch filter {
	case 1:
		return "ERR/WARN"
	case 2:
		return "STATE/SYNC"
	default:
		return "ALL"
	}
}

func logLineColor(line string) color.RGBA {
	upper := strings.ToUpper(line)
	switch {
	case strings.Contains(upper, "ERROR") || strings.Contains(upper, "FAIL") || strings.Contains(upper, "CONFLICT"):
		return colDanger
	case strings.Contains(upper, "WARN") || strings.Contains(upper, "BIOS") || strings.Contains(upper, "MISMATCH"):
		return colWarn
	case strings.Contains(upper, "LAUNCHGAME") || strings.Contains(upper, "AUTO-SWITCH") || strings.Contains(upper, "[STATE]") || strings.Contains(upper, "[CORE]") || strings.Contains(upper, "[OVERRIDE]"):
		return colAccent
	case strings.Contains(upper, "UPLOADED") || strings.Contains(upper, "DOWNLOADED") || strings.Contains(upper, "SUCCEEDED"):
		return colSuccess
	default:
		return colText
	}
}

func (a *App) settingsItems() []settingItem {
	boolTxt := func(b bool) string {
		if b {
			return "ON"
		}
		return "OFF"
	}
	bk := "Unlimited"
	if a.cfg.BackupKeepCount > 0 {
		bk = fmt.Sprintf("Keep %d", a.cfg.BackupKeepCount)
	}
	a.mu.Lock()
	pend := a.pendingCnt
	a.mu.Unlock()

	layoutVal := "Grid (Icons)"
	if a.cfg.HomeLayout == "list" {
		layoutVal = "List"
	}
	btnLayoutVal := "Auto (Match Shell)"
	switch a.cfg.ButtonLayout {
	case "nintendo":
		btnLayoutVal = "Nintendo (East=A)"
	case "xbox":
		btnLayoutVal = "Xbox / PS (South=A)"
	}
	biosModeVal := "2-Way Smart"
	switch a.cfg.BIOSSyncMode {
	case "download":
		biosModeVal = "Download Only"
	case "off":
		biosModeVal = "OFF"
	}
	menuBtnVal := "Auto (" + rocknix.DetectMenuButtonLabel(0) + "/F/M/Home)"
	if a.cfg.CustomMenuKeycode > 0 {
		menuBtnVal = fmt.Sprintf("Custom (%s)", rocknix.KeyCodeName(uint16(a.cfg.CustomMenuKeycode)))
	}
	logLevelVal := "Normal"
	if a.cfg.LogLevel == "verbose" {
		logLevelVal = "Verbose"
	}
	logSizeVal := fmt.Sprintf("%d KB", a.cfg.LogMaxSizeKB)
	if a.cfg.LogMaxSizeKB >= 1024 {
		logSizeVal = fmt.Sprintf("%d MB", a.cfg.LogMaxSizeKB/1024)
	}
	curLogBytes := logging.TotalLogBytes(a.cfg.LogsDir())
	viewLogVal := fmt.Sprintf("%s / %s", formatBytes(curLogBytes), logSizeVal)

	logoutVal := "Keep local ROMs"
	if !a.settings.confirmLogout.IsZero() && time.Since(a.settings.confirmLogout) < 3*time.Second {
		logoutVal = "Press A Again!"
	}
	saveModeVal := "Saves + States"
	if a.cfg.SaveMode == "srm_only" {
		saveModeVal = "Battery (.srm) Only"
	}
	playBtnVal := "Sync Save (.srm)"
	switch a.cfg.PlayButtonMode {
	case "latest_state_all":
		playBtnVal = "Latest State (All)"
	case "latest_state_local":
		playBtnVal = "Latest Local State"
	}
	biosCompatVal := "Auto"
	switch a.cfg.BIOSCompatMode {
	case "official":
		biosCompatVal = "Official"
	case "hle":
		biosCompatVal = "HLE"
	}
	conflictVal := "Newest"
	if a.cfg.SyncPolicy == "manual" {
		conflictVal = "Ask Me"
	}
	tab := 0
	if a.settings != nil {
		tab = a.settings.tab
	}
	switch tab {
	case 1: // Play & BIOS
		return []settingItem{
			{id: "play_mode", label: "Play Button Action", val: playBtnVal},
			{id: "bios_compat", label: "BIOS Compatibility Mode", val: biosCompatVal},
			{id: "bios_sync", label: "BIOS Sync Mode", val: biosModeVal},
			{id: "bios_status", label: "BIOS, Cores & Emulator", val: "Open Status"},
			{id: "dl_missing_bios", label: "Download Missing BIOS", val: "All Platforms"},
			{id: "extract_archives", label: "Extract .zip / .7z Downloads", val: boolTxt(a.cfg.ExtractArchives)},
		}
	case 2: // Display & Input
		return []settingItem{
			{id: "home_layout", label: "Home Screen Layout", val: layoutVal},
			{id: "button_layout", label: "Button Layout (A/B)", val: btnLayoutVal},
			{id: "menu_btn", label: "In-Game Menu Button", val: menuBtnVal},
			{id: "show_clock", label: "Show Clock in Header", val: boolTxt(a.cfg.ShowHeaderClock)},
			{id: "show_battery", label: "Show Battery in Header", val: boolTxt(a.cfg.ShowHeaderBattery)},
			{id: "platform_info", label: "Detected CFW Profile", val: platform.Detect().DisplayName},
			{id: "input_controls", label: "Input & Controls (Bind / Menu)", val: "Open"},
		}
	case 3: // Account & Logs
		return []settingItem{
			{id: "setup", label: "Server / Login Setup (QR or Device)", val: "Open Setup"},
			{id: "skip_tls", label: "Skip TLS Verification", val: boolTxt(a.cfg.InsecureSkipVerify)},
			{id: "log_level", label: "Debug Log Level", val: logLevelVal},
			{id: "check_update", label: "Check / Update App", val: "v" + version.AppVersion},
			{id: "view_logs", label: "View App & Debug Logs", val: viewLogVal},
			{id: "logout", label: "Logout from Server", val: logoutVal, warn: true},
		}
	default: // Sync
		localCnt, _ := a.store.CountLocalRoms()
		syncModeVal := "Diff (Fast)"
		if a.cfg.SyncMode == "full" {
			syncModeVal = "Full (All)"
		}
		return []settingItem{
			{id: "auto_sync_startup", label: "Auto-Sync on App Start", val: boolTxt(a.cfg.AutoSyncOnStartup)},
			{id: "auto_sync_reconnect", label: "Auto-Sync on Reconnect", val: boolTxt(a.cfg.AutoSyncOnReconnect)},
			{id: "auto_sync_play", label: "Auto-Sync While Playing", val: boolTxt(a.cfg.AutoSyncOnPlay)},
			{id: "sync_mode", label: "Sync Method", val: syncModeVal},
			{id: "conflict_policy", label: "Conflict Resolution", val: conflictVal},
			{id: "save_mode", label: "Cross-Device Save Mode", val: saveModeVal},
			{id: "backup_keep", label: "Backup Retention", val: bk},
			{id: "refresh_local", label: "Refresh Local Library", val: fmt.Sprintf("%d local", localCnt)},
			{id: "manual_sync", label: "Manual Sync Now", val: fmt.Sprintf("%d queued", pend)},
			{id: "sync_history", label: "Sync History", val: "Open Log"},
		}
	}
}

func (a *App) handleSettings(act Action) {
	s := a.settings
	if s.learningKey {
		if act == ActionBack {
			a.stopLearnMenuKey()
			a.showToast("Cancelled menu button bind", colMuted, 2*time.Second)
		}
		return
	}
	if s.showLogs {
		if s.confirmClearLogs {
			switch act {
			case ActionBack:
				s.confirmClearLogs = false
			case ActionConfirm:
				s.confirmClearLogs = false
				a.mu.Lock()
				lw := a.logWriter
				a.mu.Unlock()
				var err error
				if lw != nil {
					err = lw.Clear()
				} else {
					err = logging.ClearLogs(a.cfg.LogsDir())
				}
				if err != nil {
					a.showToast("Clear logs failed: "+err.Error(), colDanger, 3*time.Second)
				} else {
					a.showToast("Logs cleared", colSuccess, 2*time.Second)
				}
				a.loadLogViewerLines()
			}
			return
		}
		visible := a.logVisibleRows()
		maxScroll := maxInt(0, len(s.logLines)-visible)
		switch act {
		case ActionBack:
			s.showLogs = false
		case ActionUp:
			if s.logScroll > 0 {
				s.logScroll--
			}
		case ActionDown:
			if s.logScroll < maxScroll {
				s.logScroll++
			}
		case ActionL1:
			s.logScroll = maxInt(0, s.logScroll-visible)
		case ActionR1:
			s.logScroll = minInt(maxScroll, s.logScroll+visible)
		case ActionY:
			s.logFilter = (s.logFilter + 1) % 3
			a.loadLogViewerLines()
		case ActionX:
			s.confirmClearLogs = true
		case ActionConfirm:
			a.loadLogViewerLines()
		}
		return
	}
	if s.showHistory {
		if act == ActionBack || act == ActionConfirm {
			s.showHistory = false
		}
		return
	}
	items := a.settingsItems()
	visible := a.settingsVisibleRows()
	switch act {
	case ActionBack:
		_ = a.cfg.Save()
		a.popScreen()
	case ActionL1:
		s.tab = (s.tab + len(settingsTabNames) - 1) % len(settingsTabNames)
		s.cursor = 0
		s.scroll = 0
	case ActionR1:
		s.tab = (s.tab + 1) % len(settingsTabNames)
		s.cursor = 0
		s.scroll = 0
	case ActionUp:
		if s.cursor > 0 {
			s.cursor--
			if s.cursor < s.scroll {
				s.scroll = s.cursor
			}
			if s.cursor >= s.scroll+visible {
				s.scroll = s.cursor - visible + 1
			}
		}
	case ActionDown:
		if s.cursor < len(items)-1 {
			s.cursor++
			if s.cursor >= s.scroll+visible {
				s.scroll = s.cursor - visible + 1
			}
			if s.cursor < s.scroll {
				s.scroll = s.cursor
			}
		}
	case ActionX:
		if s.cursor >= 0 && s.cursor < len(items) && items[s.cursor].id == "menu_btn" {
			a.cfg.CustomMenuKeycode = 0
			if def, ok := a.cfg.InputProfiles["default"]; ok {
				delete(def.Hotkeys, "open_menu")
				a.cfg.SetInputProfile("default", def)
			}
			_ = a.cfg.Save()
			a.showToast("Menu button reset to Auto", colAccent, 2*time.Second)
		}
	case ActionLeft, ActionRight, ActionConfirm:
		if s.cursor >= 0 && s.cursor < len(items) {
			a.activateSettingByID(items[s.cursor].id)
		}
	}
}

func (a *App) stopLearnMenuKey() {
	a.mu.Lock()
	cancel := a.settings.learnCancel
	a.settings.learningKey = false
	a.settings.learnCancel = nil
	a.dirty = true
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) startLearnMenuKey() {
	a.stopLearnMenuKey()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	a.mu.Lock()
	a.settings.learningKey = true
	a.settings.learnCancel = cancel
	a.settings.learnDeadline = time.Now().Add(5 * time.Second)
	a.dirty = true
	a.mu.Unlock()

	go func() {
		defer cancel()
		paths := rocknix.DiscoverGamepadEventPaths()
		code, err := rocknix.CaptureSpecialKey(ctx, paths)
		a.mu.Lock()
		stillLearning := a.settings.learningKey
		a.settings.learningKey = false
		a.settings.learnCancel = nil
		a.dirty = true
		a.mu.Unlock()
		if !stillLearning {
			return
		}
		if err != nil {
			a.showToast("No special button detected (kept previous)", colWarn, 3*time.Second)
			return
		}
		a.cfg.CustomMenuKeycode = int(code)
		_ = a.cfg.Save()
		a.showToast("Bound menu button: "+rocknix.KeyCodeName(code), colSuccess, 3*time.Second)
	}()
}

func (a *App) activateSetting(idx int) {
	items := a.settingsItems()
	if idx < 0 || idx >= len(items) {
		return
	}
	a.activateSettingByID(items[idx].id)
}

func (a *App) activateSettingByID(id string) {
	switch id {
	case "home_layout":
		if a.cfg.HomeLayout == "list" {
			a.cfg.HomeLayout = "grid"
		} else {
			a.cfg.HomeLayout = "list"
		}
		a.home.scroll = 0
	case "button_layout":
		switch a.cfg.ButtonLayout {
		case "auto":
			a.cfg.ButtonLayout = "nintendo"
		case "nintendo":
			a.cfg.ButtonLayout = "xbox"
		default:
			a.cfg.ButtonLayout = "auto"
		}
		if def, ok := a.cfg.InputProfiles["default"]; ok {
			def.ButtonLayout = a.cfg.ButtonLayout
			a.cfg.SetInputProfile("default", def)
		}
		a.refreshInputLayout()
	case "menu_btn":
		a.startLearnMenuKey()
		return
	case "input_controls":
		a.openInputControls()
		return
	case "play_mode":
		switch a.cfg.PlayButtonMode {
		case "save":
			a.cfg.PlayButtonMode = "latest_state_all"
		case "latest_state_all":
			a.cfg.PlayButtonMode = "latest_state_local"
		default:
			a.cfg.PlayButtonMode = "save"
		}
	case "auto_sync_startup":
		a.cfg.AutoSyncOnStartup = !a.cfg.AutoSyncOnStartup
	case "auto_sync_reconnect":
		a.cfg.AutoSyncOnReconnect = !a.cfg.AutoSyncOnReconnect
	case "auto_sync_play":
		a.cfg.AutoSyncOnPlay = !a.cfg.AutoSyncOnPlay
	case "sync_mode":
		if a.cfg.SyncMode == "full" {
			a.cfg.SyncMode = "diff"
		} else {
			a.cfg.SyncMode = "full"
		}
	case "conflict_policy":
		if a.cfg.SyncPolicy == "manual" {
			a.cfg.SyncPolicy = "newest_wins"
		} else {
			a.cfg.SyncPolicy = "manual"
		}
	case "bios_compat":
		switch a.cfg.BIOSCompatMode {
		case "auto":
			a.cfg.BIOSCompatMode = "official"
		case "official":
			a.cfg.BIOSCompatMode = "hle"
		default:
			a.cfg.BIOSCompatMode = "auto"
		}
	case "bios_sync":
		switch a.cfg.BIOSSyncMode {
		case "2way":
			a.cfg.BIOSSyncMode = "download"
		case "download":
			a.cfg.BIOSSyncMode = "off"
		default:
			a.cfg.BIOSSyncMode = "2way"
		}
		a.cfg.AutoSyncBIOSOnStartup = a.cfg.BIOSSyncMode != "off"
	case "bios_status":
		a.openBIOSCompat()
		return
	case "dl_missing_bios":
		a.runCancellableTask("BIOS Download", "Checking missing firmware across platforms...", true, func(ctx context.Context, progress func(string, string, float64)) {
			online, _ := a.mgr.CheckOnline(ctx)
			if !online {
				a.showToast("Offline: cannot download BIOS", colWarn, 3*time.Second)
				return
			}
			plats, err := a.store.ListPlatforms()
			if err != nil {
				a.showToast("BIOS error: "+err.Error(), colDanger, 4*time.Second)
				return
			}
			totalDL := 0
			for idx, p := range plats {
				if ctx.Err() != nil {
					a.showToast("BIOS download cancelled", colWarn, 3*time.Second)
					return
				}
				progress("BIOS Download", p.Name, float64(idx)/float64(maxInt(1, len(plats))))
				n, dErr := a.dl.DownloadMissingBIOS(ctx, p.ID, func(name string, done, total int) {
					progress("BIOS: "+p.Name, name, float64(done)/float64(maxInt(1, total)))
				})
				if dErr == nil {
					totalDL += n
				}
			}
			a.showToast(fmt.Sprintf("Downloaded %d missing BIOS file(s)", totalDL), colSuccess, 3*time.Second)
		})
		return
	case "save_mode":
		if a.cfg.SaveMode == "srm_only" {
			a.cfg.SaveMode = "both"
		} else {
			a.cfg.SaveMode = "srm_only"
		}
		a.cfg.SyncStates = a.cfg.SaveMode != "srm_only"
	case "extract_archives":
		a.cfg.ExtractArchives = !a.cfg.ExtractArchives
	case "backup_keep":
		switch a.cfg.BackupKeepCount {
		case 5:
			a.cfg.BackupKeepCount = 10
		case 10:
			a.cfg.BackupKeepCount = 15
		case 15:
			a.cfg.BackupKeepCount = 0
		default:
			a.cfg.BackupKeepCount = 5
		}
	case "skip_tls":
		a.cfg.InsecureSkipVerify = !a.cfg.InsecureSkipVerify
	case "show_clock":
		a.cfg.ShowHeaderClock = !a.cfg.ShowHeaderClock
	case "show_battery":
		a.cfg.ShowHeaderBattery = !a.cfg.ShowHeaderBattery
	case "log_level":
		if a.cfg.LogLevel == "verbose" {
			a.cfg.LogLevel = "normal"
		} else {
			a.cfg.LogLevel = "verbose"
		}
	case "log_size":
		switch a.cfg.LogMaxSizeKB {
		case 256:
			a.cfg.LogMaxSizeKB = 512
		case 512:
			a.cfg.LogMaxSizeKB = 1024
		case 1024:
			a.cfg.LogMaxSizeKB = 2048
		default:
			a.cfg.LogMaxSizeKB = 256
		}
		a.mu.Lock()
		lw := a.logWriter
		a.mu.Unlock()
		if lw != nil {
			lw.SetMaxBytes(int64(a.cfg.LogMaxSizeKB) * 1024)
		}
	case "view_logs":
		a.settings.logFilter = 0
		a.settings.showLogs = true
		a.loadLogViewerLines()
		return
	case "refresh_local":
		a.triggerScanLocalLibrary()
		return
	case "manual_sync":
		a.triggerSyncAll()
		return
	case "sync_history":
		hist, _ := a.store.ListHistory(20)
		a.settings.history = hist
		a.settings.showHistory = true
		return
	case "check_update":
		a.showToast("Checking GitHub for updates...", colMuted, 2*time.Second)
		go a.checkForAppUpdate(true)
		return
	case "setup":
		a.openSetup()
		return
	case "logout":
		if !a.settings.confirmLogout.IsZero() && time.Since(a.settings.confirmLogout) < 3*time.Second {
			a.cfg.ClearAuth()
			_ = a.cfg.Save()
			a.client.SetBearerToken("")
			a.stack = nil
			a.settings.confirmLogout = time.Time{}
			a.setup = newSetupState(a.cfg)
			a.startPhoneSetupServer()
			a.screen = ScreenSetup
			a.showToast("Logged out (local ROMs & saves kept)", colWarn, 3*time.Second)
			return
		}
		a.settings.confirmLogout = time.Now()
		a.showToast("Press A again to logout from server", colWarn, 3*time.Second)
		return
	}
	if err := a.cfg.Save(); err != nil {
		a.showToast("Save config failed: "+err.Error(), colDanger, 3*time.Second)
	}
}

func (a *App) renderSettings(c *gfx.Canvas) {
	s := a.settings
	if s.showLogs {
		a.drawHeader("App & Debug Logs")
		// Filter & size bar
		fLabel := "Filter: " + logFilterLabel(s.logFilter)
		c.DrawPill(16, 52, fLabel, colCardSel, colAccent, 10)
		info := fmt.Sprintf("Size: %s / %d KB   Lines: %d", formatBytes(s.logTotalBytes), a.cfg.LogMaxSizeKB, len(s.logLines))
		iw := a.fonts.MeasureWidth(info, 10.5, false)
		c.DrawText(c.W-16-iw, 65, info, 10.5, false, colMuted)

		top := 78
		boxH := c.H - top - 38
		c.FillRoundRect(12, top, c.W-24, boxH, 8, colPanel)
		c.StrokeRoundRect(12, top, c.W-24, boxH, 8, colBorder)
		visible := a.logVisibleRows()
		if len(s.logLines) == 0 {
			c.DrawText(24, top+36, "No matching log entries.", 12.5, false, colMuted)
		} else {
			end := minInt(len(s.logLines), s.logScroll+visible)
			for i := s.logScroll; i < end; i++ {
				line := s.logLines[i]
				y := top + 18 + (i-s.logScroll)*18
				if y+4 > top+boxH {
					break
				}
				c.DrawTextClipped(20, y, c.W-40, line, 10, false, logLineColor(line))
			}
		}

		if s.confirmClearLogs {
			c.FillRect(0, 0, c.W, c.H, colOverlay)
			mw := minInt(420, c.W-48)
			mh := 124
			mx := (c.W - mw) / 2
			my := (c.H - mh) / 2
			c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
			c.StrokeRoundRect(mx, my, mw, mh, 12, colDanger)
			c.DrawTextClipped(mx+22, my+34, mw-44, "Clear App Logs?", 16, true, colDanger)
			c.DrawTextClipped(mx+22, my+62, mw-44, "Delete app.log and rotated backup app.log.1.", 12, false, colText)
			c.DrawTextClipped(mx+22, my+102, mw-44, "A: Confirm Clear    B: Cancel", 12, true, colAccent)
		}

		a.drawFooter("Up/Dn/L1/R1: Scroll  Y: Filter  X: Clear  A: Refresh  B: Back")
		return
	}
	if s.showHistory {
		a.drawHeader("Sync History")
		if len(s.history) == 0 {
			c.DrawText(24, 100, "No sync history recorded yet.", 14, false, colMuted)
		} else {
			for i, h := range s.history {
				y := 58 + i*28
				if y+24 > c.H-38 {
					break
				}
				col := colSuccess
				if !h.OK {
					col = colDanger
				}
				c.DrawTextClipped(20, y+16, c.W-40, fmt.Sprintf("%s  [%s/%s] %s - %s", shortStr(h.TS, 16), h.Kind, h.Action, h.RomName, h.Detail), 11.5, false, col)
			}
		}
		a.drawFooter("A/B: Back to Settings")
		return
	}

	a.drawHeader("Settings")

	// Account info banner
	c.FillRoundRect(16, 54, c.W-32, 46, 8, colPanel)
	c.StrokeRoundRect(16, 54, c.W-32, 46, 8, colBorder)
	srv := a.cfg.ServerURL
	if srv == "" {
		srv = "(not configured)"
	}
	user := a.cfg.Username
	if user == "" {
		user = "token-auth"
	}
	c.DrawTextClipped(28, 74, c.W-60, fmt.Sprintf("Server: %s", srv), 12, true, colAccent)
	c.DrawTextClipped(28, 92, c.W-60, fmt.Sprintf("User: %s  |  Device: %s", user, a.cfg.DeviceName), 11, false, colMuted)

	// Category tab bar (fits neatly on 640x480 and wider screens)
	tabY := 108
	tabH := 28
	tx := 16
	tabGap := 6
	totalGap := tabGap * (len(settingsTabNames) - 1)
	tabW := (c.W - 32 - totalGap) / len(settingsTabNames)
	for ti, name := range settingsTabNames {
		active := ti == s.tab
		bg := colCard
		fg := colMuted
		if active {
			bg = colCardSel
			fg = colAccent
		}
		c.FillRoundRect(tx, tabY, tabW, tabH, 6, bg)
		if active {
			c.StrokeRoundRect(tx, tabY, tabW, tabH, 6, colAccent)
		}
		tw := a.fonts.MeasureWidth(name, 11.5, true)
		textX := tx + (tabW-tw)/2
		if textX < tx+4 {
			textX = tx + 4
		}
		c.DrawTextClipped(textX, tabY+19, tabW-8, name, 11.5, true, fg)
		tx += tabW + tabGap
	}

	items := a.settingsItems()
	visible := a.settingsVisibleRows()
	end := minInt(len(items), s.scroll+visible)
	for i := s.scroll; i < end; i++ {
		it := items[i]
		y := 146 + (i-s.scroll)*36
		sel := i == s.cursor
		bg := colCard
		if sel {
			bg = colCardSel
		}
		c.FillRoundRect(16, y, c.W-32, 32, 6, bg)
		if sel {
			border := colAccent
			if it.warn {
				border = colDanger
			}
			c.StrokeRoundRect(16, y, c.W-32, 32, 6, border)
		}
		labelCol := colText
		if it.warn {
			labelCol = colDanger
		}
		c.DrawTextClipped(30, y+21, c.W-200, it.label, 13, true, labelCol)
		tw := a.fonts.MeasureWidth(it.val, 12, false)
		valCol := colAccent
		if it.warn {
			valCol = colWarn
		}
		c.DrawTextClipped(c.W-32-tw, y+21, 180, it.val, 12, false, valCol)
	}
	a.mu.Lock()
	learning := s.learningKey
	deadline := s.learnDeadline
	a.mu.Unlock()
	if learning {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(460, c.W-48)
		mh := 138
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, colAccent)
		c.DrawTextClipped(mx+22, my+34, mw-44, "Bind Special Menu Button", 16.5, true, colAccent)
		rem := int(time.Until(deadline).Seconds()) + 1
		if rem < 0 {
			rem = 0
		}
		c.DrawWrappedText(mx+22, my+64, mw-44, 2, fmt.Sprintf("Press your F / M / Home / QuickAccess button now (%ds left).", rem), 12.5, false, colText)
		c.DrawTextClipped(mx+22, my+116, mw-44, "B: Cancel    (Face/D-Pad/Vol buttons ignored)", 11.5, false, colMuted)
	}

	footer := "L1/R1: Tab  A/L/R: Toggle or Open  B: Back"
	if s.cursor >= 0 && s.cursor < len(items) && items[s.cursor].id == "menu_btn" {
		footer = "L1/R1: Tab  A: Bind  X: Reset Auto  B: Back"
	}
	a.drawFooter(footer)
}
