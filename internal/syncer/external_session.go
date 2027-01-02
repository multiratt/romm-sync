package syncer

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"romm-sync/internal/emu"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/romm"
	"romm-sync/internal/store"
)

// ExternalLaunchSpec describes everything an external frontend (such as Android RetroArch)
// needs to launch a prepared game session and keep saves/states synced.
type ExternalLaunchSpec struct {
	SessionID           string         `json:"session_id"`
	RomID               int            `json:"rom_id"`
	RomName             string         `json:"rom_name"`
	PlatformDir         string         `json:"platform_dir"`
	RomPath             string         `json:"rom_path"`
	RomStem             string         `json:"rom_stem"`
	CoreName            string         `json:"core_name"`
	CoreLibretroFile    string         `json:"core_libretro_file"`
	ConfigFilePath      string         `json:"config_file_path"`
	SaveDir             string         `json:"save_dir"`
	StateDir            string         `json:"state_dir"`
	ActiveSaveSlot      string         `json:"active_save_slot"`
	StagedAutoStatePath string         `json:"staged_auto_state_path,omitempty"`
	SwitchedCoreFrom    string         `json:"switched_core_from,omitempty"`
	SwitchedCoreTo      string         `json:"switched_core_to,omitempty"`
	Offline             bool           `json:"offline"`
	Warnings            []string       `json:"warnings,omitempty"`
	CompatWarning       *CompatWarning `json:"compat_warning,omitempty"`
}

// RetroArchSessionDiag captures state-load failures or missing-core errors parsed from retroarch.log.
type RetroArchSessionDiag struct {
	StateLoadFailed  bool     `json:"state_load_failed"`
	CoreMissing      bool     `json:"core_missing"`
	LoadedCorePath   string   `json:"loaded_core_path,omitempty"`
	LoadedStateBytes int64    `json:"loaded_state_bytes"`
	CoreStateBytes   int64    `json:"core_state_bytes"`
	Message          string   `json:"message"`
	SuggestedCores   []string `json:"suggested_cores,omitempty"`
}

// PollResult summarizes changes detected and synced while an external emulator session runs.
type PollResult struct {
	SessionID      string `json:"session_id"`
	Active         bool   `json:"active"`
	UploadedSaves  int    `json:"uploaded_saves"`
	UploadedStates int    `json:"uploaded_states"`
	Queued         int    `json:"queued"`
	Online         bool   `json:"online"`
	Error          string `json:"error,omitempty"`
}

type optFileBackup struct {
	path    string
	hadPrev bool
	prev    []byte
}

type stagedSaveBackup struct {
	path      string
	bakPath   string
	decompMD5 string
}

type externalSession struct {
	mu                  sync.Mutex
	id                  string
	rom                 store.Rom
	lr                  store.LocalRom
	core                string
	activeSlot          string
	saveDir             string
	stateDir            string
	stagedAutoStatePath string
	autoBakPath         string
	autoImgBakPath      string
	hadAutoFile         bool
	hadAutoImg          bool
	contentDirAutoPath  string
	contentDirAutoBak   string
	hadContentDirAuto   bool
	stagedSaveBackups   []stagedSaveBackup
	usedHLE             bool
	startTime           time.Time
	beforeSaveSnap      map[string]emu.FileSnapshot
	beforeStateSnap     map[string]emu.FileSnapshot
	lastSaveSnap        map[string]emu.FileSnapshot
	lastStateSnap       map[string]emu.FileSnapshot
	raRoot              string
	raLogDir            string
	raCoreDisplayName   string
	raSaveSnap          map[string]emu.FileSnapshot
	raStateSnap         map[string]emu.FileSnapshot
	raOverridePath      string
	raOverrideBakPath   string
	hadRaOverride       bool
	raOptBackups        []optFileBackup
	loadedServerStateID int
}

func newSessionID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// AndroidCoreLibretroFile returns the standard Android libretro shared object filename.
func AndroidCoreLibretroFile(core string) string {
	c := strings.TrimSpace(core)
	if c == "" {
		return ""
	}
	c = strings.TrimSuffix(c, "_libretro_android.so")
	c = strings.TrimSuffix(c, "_libretro.so")
	c = strings.TrimSuffix(c, "_libretro")
	switch strings.ToLower(c) {
	case "pcsx_rearmed32":
		c = "pcsx_rearmed"
	case "mupen64plus_next":
		c = "mupen64plus_next_gles3"
	}
	return c + "_libretro_android.so"
}

// RetroArchCoreDisplayName maps a libretro core short name to RetroArch's display folder name
// used under /storage/emulated/0/RetroArch/{saves,states,config}/<DisplayName>/.
func RetroArchCoreDisplayName(core string) string {
	c := strings.ToLower(strings.TrimSpace(core))
	c = strings.TrimSuffix(c, "_libretro_android.so")
	c = strings.TrimSuffix(c, "_libretro.so")
	c = strings.TrimSuffix(c, "_libretro")
	switch c {
	case "mgba":
		return "mGBA"
	case "gpsp":
		return "gpSP"
	case "vba_next":
		return "VBA Next"
	case "vbam":
		return "VBA-M"
	case "gambatte":
		return "Gambatte"
	case "sameboy":
		return "SameBoy"
	case "snes9x":
		return "Snes9x"
	case "bsnes":
		return "bsnes"
	case "fceumm":
		return "FCEUmm"
	case "nestopia":
		return "Nestopia"
	case "pcsx_rearmed", "pcsx_rearmed32":
		return "PCSX-ReARMed"
	case "swanstation":
		return "SwanStation"
	case "duckstation":
		return "DuckStation"
	case "genesis_plus_gx":
		return "Genesis Plus GX"
	case "picodrive":
		return "PicoDrive"
	case "melondsds":
		return "melonDS DS"
	case "melonds":
		return "melonDS"
	case "desmume":
		return "DeSmuME"
	case "desmume2015":
		return "DeSmuME 2015"
	case "mupen64plus_next", "mupen64plus_next_gles3":
		return "Mupen64Plus-Next"
	case "parallel_n64":
		return "ParaLLEl N64"
	case "ppsspp":
		return "PPSSPP"
	case "flycast":
		return "Flycast"
	case "fbneo":
		return "FinalBurn Neo"
	case "mame2003_plus":
		return "MAME 2003-Plus"
	case "mednafen_pce_fast":
		return "Beetle PCE Fast"
	case "mednafen_pce":
		return "Beetle PCE"
	case "mednafen_supergrafx":
		return "Beetle SuperGrafx"
	case "mednafen_wswan":
		return "Beetle WonderSwan"
	case "mednafen_ngp":
		return "Beetle NeoPop"
	case "mednafen_vb":
		return "Beetle VB"
	case "mednafen_pcfx":
		return "Beetle PC-FX"
	case "yabasanshiro":
		return "YabaSanshiro"
	case "dosbox_pure":
		return "DOSBox-pure"
	case "stella":
		return "Stella"
	case "handy":
		return "Handy"
	case "prosystem":
		return "ProSystem"
	case "opera":
		return "Opera"
	case "cap32":
		return "Caprice32"
	case "bluemsx":
		return "blueMSX"
	case "fuse":
		return "Fuse"
	case "vecx":
		return "vecx"
	case "pokemini":
		return "PokeMini"
	case "fake08":
		return "FAKE-08"
	case "neocd":
		return "NeoCD"
	default:
		return ""
	}
}

// AndroidRetroArchOptions configures optional overrides for the Android RetroArch session cfg.
type AndroidRetroArchOptions struct {
	MenuScale            string // e.g. "1.250000", "1.500000", "2.000000"
	AndroidRetroArchRoot string // defaults to "/storage/emulated/0/RetroArch" on Android host
	InputOverrides       string // Optional input_player1_* overrides written before #include
}

// WriteManagedAndroidRetroArchConfig delegates to WriteManagedAndroidRetroArchConfigWithOpts
// with default Android options (inherit RetroArch's own video driver and menu scale).
func WriteManagedAndroidRetroArchConfig(cfgPath, saveDir, stateDir, biosDir, retroarchPkg string, autoLoadState bool) error {
	return WriteManagedAndroidRetroArchConfigWithOpts(cfgPath, saveDir, stateDir, biosDir, retroarchPkg, autoLoadState, AndroidRetroArchOptions{})
}

// WriteManagedAndroidRetroArchConfigWithOpts writes a first-key-wins overlay config for Android
// RetroArch: ALL RomM-Sync overrides appear BEFORE #include so they win in config_file.c,
// while #include at the bottom supplies RetroArch's real video/audio/input/assets settings.
func WriteManagedAndroidRetroArchConfigWithOpts(cfgPath, saveDir, stateDir, biosDir, retroarchPkg string, autoLoadState bool, opts AndroidRetroArchOptions) error {
	if retroarchPkg == "" {
		retroarchPkg = "com.retroarch.aarch64"
	}
	baseCfg := fmt.Sprintf("/storage/emulated/0/Android/data/%s/files/retroarch.cfg", retroarchPkg)
	if _, err := os.Stat(baseCfg); err != nil {
		raRoot := strings.TrimSpace(opts.AndroidRetroArchRoot)
		if raRoot == "" {
			raRoot = "/storage/emulated/0/RetroArch"
		}
		altCfg := filepath.Join(raRoot, "retroarch.cfg")
		if _, err2 := os.Stat(altCfg); err2 == nil {
			baseCfg = altCfg
		}
	}
	autoLoad := "false"
	if autoLoadState {
		autoLoad = "true"
	}
	logDir := filepath.Join(filepath.Dir(filepath.Dir(cfgPath)), "logs")
	if IsSessionConfigUserEdited(cfgPath) {
		if existing, rErr := os.ReadFile(cfgPath); rErr == nil && strings.TrimSpace(string(existing)) != "" {
			dynamic := map[string]string{
				"savefile_directory":  saveDir,
				"savestate_directory": stateDir,
				"system_directory":    biosDir,
				"savestate_auto_load": autoLoad,
				"log_dir":             logDir,
			}
			merged := mergeSessionConfigDynamicKeys(string(existing), dynamic, baseCfg)
			storageRoot := filepath.Dir(filepath.Dir(cfgPath))
			merged = mergeMissingOverridesBeforeInclude(merged, ReadUserOverridesLines(storageRoot))
			return emu.WriteFileAtomic(cfgPath, []byte(merged), 0o644)
		}
	}
	lines := []string{
		`# RomM-Sync session overrides (RetroArch config_file.c is FIRST-key-wins, so these MUST precede #include)`,
		`config_save_on_exit = "false"`,
		`savefiles_in_content_dir = "true"`,
		fmt.Sprintf(`savefile_directory = "%s"`, saveDir),
		`sort_savefiles_enable = "false"`,
		`sort_savefiles_by_content_enable = "false"`,
		`savestates_in_content_dir = "false"`,
		fmt.Sprintf(`savestate_directory = "%s"`, stateDir),
		`sort_savestates_enable = "false"`,
		`sort_savestates_by_content_enable = "false"`,
		fmt.Sprintf(`system_directory = "%s"`, biosDir),
		`savestate_thumbnail_enable = "true"`,
		`savestate_file_compression = "false"`,
		fmt.Sprintf(`savestate_auto_load = "%s"`, autoLoad),
		`savestate_auto_save = "false"`,
		`autosave_interval = "5"`,
		`quit_on_close_content = "1"`,
		`network_cmd_enable = "true"`,
		`network_cmd_port = "55355"`,
		`log_to_file = "true"`,
		`log_to_file_timestamp = "false"`,
		`log_verbosity = "true"`,
		`frontend_log_level = "0"`,
		`libretro_log_level = "0"`,
		fmt.Sprintf(`log_dir = "%s"`, filepath.Join(filepath.Dir(filepath.Dir(cfgPath)), "logs")),
	}
	if menuScale := strings.TrimSpace(opts.MenuScale); menuScale != "" {
		lines = append(lines,
			`dpi_override_enable = "false"`,
			fmt.Sprintf(`menu_scale_factor = "%s"`, menuScale),
		)
	}
	inputCount := 0
	if inp := strings.TrimSpace(opts.InputOverrides); inp != "" {
		lines = append(lines, ``, `# RomM-Sync controller input overrides`)
		for _, ln := range strings.Split(inp, "\n") {
			trim := strings.TrimSpace(ln)
			if trim == "" || strings.HasPrefix(trim, "#") {
				continue
			}
			lines = append(lines, trim)
			inputCount++
		}
	}
	log.Printf("WriteManagedAndroidRetroArchConfig: baseCfg=%q inputOverrides=%d autoLoad=%s", baseCfg, inputCount, autoLoad)
	// Append any user-edited overrides from <storageRoot>/retroarch/user-overrides.cfg
	// BEFORE #include so they override RetroArch's base retroarch.cfg.
	storageRoot := filepath.Dir(filepath.Dir(cfgPath))
	if userLines := ReadUserOverridesLines(storageRoot); len(userLines) > 0 {
		lines = append(lines, ``, `# User overrides from RomM-Sync/retroarch/user-overrides.cfg`)
		lines = append(lines, userLines...)
	}
	lines = append(lines,
		``,
		`# Inherit remaining drivers, audio, input, overlays, and gamepad autoconfig from RetroArch`,
		fmt.Sprintf(`#include "%s"`, baseCfg),
		``,
	)
	return emu.WriteFileAtomic(cfgPath, []byte(strings.Join(lines, "\n")), 0o644)
}

// PrepareExternalLaunch syncs saves/states, stages an optional state to .state.auto,
// optionally writes a managed RetroArch config file, and registers an active session.
func (m *Manager) PrepareExternalLaunch(ctx context.Context, req LaunchRequest, retroarchPkg string, manageConfig bool) (*ExternalLaunchSpec, error) {
	rom, err := m.store.GetRom(req.RomID)
	if err != nil || rom == nil {
		return nil, fmt.Errorf("rom %d not found", req.RomID)
	}
	lr, err := m.store.GetLocalRom(req.RomID)
	if err != nil || lr == nil {
		return nil, fmt.Errorf("rom %s not downloaded", rom.Name)
	}
	if _, err := os.Stat(lr.LocalPath); err != nil {
		return nil, fmt.Errorf("rom file missing at %s: %w", lr.LocalPath, err)
	}

	paths := m.Paths()
	saveDir := paths.PlatformRomDir(lr.PlatformDir)
	stateDir := paths.PlatformSaveStatesDir(lr.PlatformDir)
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir save dir: %w", err)
	}
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir state dir: %w", err)
	}
	_ = os.MkdirAll(paths.BIOSDir, 0o755)

	core := m.ActiveCoreFor(lr.PlatformDir, filepath.Base(lr.LocalPath), firstNonEmpty(req.CoreOverride, lr.CoreOverride))
	online, _ := m.CheckOnline(ctx)

	spec := &ExternalLaunchSpec{
		SessionID:        newSessionID(),
		RomID:            rom.ID,
		RomName:          rom.Name,
		PlatformDir:      lr.PlatformDir,
		RomPath:          lr.LocalPath,
		RomStem:          lr.RomStem,
		CoreName:         core,
		CoreLibretroFile: AndroidCoreLibretroFile(core),
		SaveDir:          saveDir,
		StateDir:         stateDir,
		ActiveSaveSlot:   effectiveActiveSlot(*lr, m.cfg.DefaultSaveSlot),
		Offline:          !online,
	}

	biosMode := resolveInitialBIOSMode(core, req.LoadState, m.cfg.BIOSDir, m.cfg.BIOSCompatMode)
	if req.BIOSModeOverride != "" {
		biosMode = req.BIOSModeOverride
	} else if req.DisableBIOS {
		biosMode = "hle"
	}
	usedHLE := biosMode == "hle" && emu.CoreSupportsHLE(core)

	if online && m.cfg.AutoSyncOnPlay && !req.SkipPreLaunchSaveSync {
		res := SyncSavesForRom(ctx, m.client, m.store, *rom, *lr, core, SaveSyncConfig{
			DeviceID: m.cfg.DeviceID, DeviceName: m.cfg.DeviceName, DefaultSlot: m.cfg.DefaultSaveSlot,
			BackupKeepCount: m.cfg.BackupKeepCount, ForceNoBIOS: usedHLE,
			SyncPolicy: m.cfg.SyncPolicy, Paths: paths,
		})
		spec.Warnings = append(spec.Warnings, res.Errors...)
	}

	var loadStatePath string
	loadedServerStateID := 0
	if req.LoadState != nil {
		if req.CoreOverride == "" {
			var wantedCore string
			if ShouldDownloadServerStateForLoad(*req.LoadState) {
				wantedCore = firstNonEmpty(req.LoadState.ServerCore, req.LoadState.LocalCore)
			} else {
				wantedCore = firstNonEmpty(req.LoadState.LocalCore, req.LoadState.ServerCore)
			}
			if wantedCore != "" {
				if oldC, newC, sw := m.AutoSwitchCoreForName(rom.ID, wantedCore); sw {
					core = newC
					spec.CoreName = newC
					spec.CoreLibretroFile = AndroidCoreLibretroFile(newC)
					spec.SwitchedCoreFrom = oldC
					spec.SwitchedCoreTo = newC
				}
			}
		}

		isCustom := req.LoadState.IsHistorical || !IsCanonicalSlotKey(req.LoadState.SlotKey)
		if isCustom && req.LoadState.HasServer && req.LoadState.ServerRaw != nil {
			if !online {
				return nil, fmt.Errorf("offline: server state is only on server")
			}
			dlPath, dlErr := DownloadStateForStaging(ctx, m.client, rom.ID, *req.LoadState, m.cfg.CacheDir())
			if dlErr != nil {
				if romm.IsNotFound(dlErr) {
					if req.LoadState.HasLocal && req.LoadState.LocalPath != "" {
						if _, statErr := os.Stat(req.LoadState.LocalPath); statErr == nil {
							loadStatePath = req.LoadState.LocalPath
						}
					}
					if loadStatePath == "" {
						return nil, &MissingServerStateError{
							RomID: rom.ID, StateID: req.LoadState.ServerID,
							Label: req.LoadState.DisplayName, Err: dlErr,
						}
					}
				} else {
					return nil, fmt.Errorf("download server state: %w", dlErr)
				}
			} else {
				loadStatePath = dlPath
				loadedServerStateID = req.LoadState.ServerID
			}
		} else if ShouldDownloadServerStateForLoad(*req.LoadState) {
			if online {
				dlPath, dlErr := DownloadSingleState(ctx, m.client, m.store, rom.ID, lr.PlatformDir, lr.RomStem, *req.LoadState, StateSyncConfig{
					DeviceID: m.cfg.DeviceID, BackupKeepCount: m.cfg.BackupKeepCount, Paths: paths,
				})
				if dlErr != nil {
					if req.LoadState.HasLocal {
						loadStatePath = req.LoadState.LocalPath
					} else if romm.IsNotFound(dlErr) {
						return nil, &MissingServerStateError{
							RomID: rom.ID, StateID: req.LoadState.ServerID,
							Label: req.LoadState.DisplayName, Err: dlErr,
						}
					} else {
						return nil, fmt.Errorf("download state: %w", dlErr)
					}
				} else {
					loadStatePath = dlPath
				}
			} else if req.LoadState.HasLocal {
				loadStatePath = req.LoadState.LocalPath
			} else {
				return nil, fmt.Errorf("offline: state is only on server")
			}
		} else {
			loadStatePath = req.LoadState.LocalPath
		}
	} else if online && m.cfg.AutoSyncOnPlay && m.cfg.SyncStates {
		stRes := SyncStatesForRom(ctx, m.client, m.store, *rom, *lr, core, StateSyncConfig{
			DeviceID: m.cfg.DeviceID, DeviceName: m.cfg.DeviceName,
			BackupKeepCount: m.cfg.BackupKeepCount, ForceNoBIOS: usedHLE,
			SyncPolicy: m.cfg.SyncPolicy, Paths: paths,
		})
		spec.Warnings = append(spec.Warnings, stRes.Errors...)
	}

	// Re-compute biosMode/usedHLE against the final core (may have changed via AutoSwitchCoreForName).
	biosMode = resolveInitialBIOSMode(core, req.LoadState, m.cfg.BIOSDir, m.cfg.BIOSCompatMode)
	if req.BIOSModeOverride != "" {
		biosMode = req.BIOSModeOverride
	} else if req.DisableBIOS {
		biosMode = "hle"
	}
	usedHLE = biosMode == "hle" && emu.CoreSupportsHLE(core)

	var stagedAuto, autoBak, autoImgBak string
	var hadAutoFile, hadAutoImg bool
	if loadStatePath != "" {
		autoFile := filepath.Join(stateDir, lr.RomStem+".state.auto")
		autoImg := autoFile + ".png"
		absLoad, _ := filepath.Abs(loadStatePath)
		absAuto, _ := filepath.Abs(autoFile)
		_, isRZIP := emu.DetectRZIPVersion(loadStatePath)
		if absLoad != absAuto || isRZIP {
			autoBak = autoFile + ".romm.bak"
			autoImgBak = autoImg + ".romm.bak"
			if _, err := os.Stat(autoFile); err == nil {
				hadAutoFile = true
				_ = emu.CopyFileAtomicPreserveTime(autoFile, autoBak)
			}
			if _, err := os.Stat(autoImg); err == nil {
				hadAutoImg = true
				_ = emu.CopyFileAtomicPreserveTime(autoImg, autoImgBak)
			}
			stageSrc := loadStatePath
			if absLoad == absAuto && hadAutoFile {
				// Avoid reading from the same file path we are replacing atomically.
				stageSrc = autoBak
			}
			if err := stageStateFileForAndroid(stageSrc, autoFile); err != nil {
				return nil, fmt.Errorf("stage load state: %w", err)
			}
			if absLoad != absAuto {
				if _, err := os.Stat(loadStatePath + ".png"); err == nil {
					_ = emu.CopyFileAtomic(loadStatePath+".png", autoImg)
				}
			}
		}
		stagedAuto = autoFile
		spec.StagedAutoStatePath = stagedAuto
	}

	var contentDirAutoPath, contentDirAutoBak string
	var hadContentDirAuto bool
	if stagedAuto != "" && saveDir != stateDir {
		contentDirAutoPath = filepath.Join(saveDir, lr.RomStem+".state.auto")
		contentDirAutoBak = contentDirAutoPath + ".romm.bak"
		if _, err := os.Stat(contentDirAutoPath); err == nil {
			hadContentDirAuto = true
			_ = emu.CopyFileAtomicPreserveTime(contentDirAutoPath, contentDirAutoBak)
		}
		if err := emu.CopyFileAtomicPreserveTime(stagedAuto, contentDirAutoPath); err != nil {
			log.Printf("stage content-dir auto state failed: %s -> %s: %v", stagedAuto, contentDirAutoPath, err)
			contentDirAutoPath = ""
			contentDirAutoBak = ""
			hadContentDirAuto = false
		}
	}

	// Pre-launch GB/GBC state-size heuristic: run BEFORE writing configs, overrides,
	// or mirroring saves/states so everything lands under the effective core folder (mGBA).
	if stagedAuto != "" && req.CoreOverride == "" &&
		(req.LoadState == nil || strings.TrimSpace(req.LoadState.ServerCore) == "") &&
		(lr.PlatformDir == "gb" || lr.PlatformDir == "gbc") &&
		strings.EqualFold(core, "gambatte") {
		if sfi, sErr := os.Stat(stagedAuto); sErr == nil && sfi.Size() > 150000 {
			log.Printf("PrepareExternalLaunch: GB/GBC state size %d > 150KB with no server core; auto-switching gambatte -> mgba", sfi.Size())
			core = "mgba"
			spec.CoreName = core
			spec.CoreLibretroFile = AndroidCoreLibretroFile(core)
			spec.SwitchedCoreFrom = "gambatte"
			spec.SwitchedCoreTo = "mgba"
		}
	}

	raOpts := m.getAndroidRetroArchOptions()
	if manageConfig {
		// Write to shared storage (never app-private AppDir) so RetroArch can read it.
		sharedRoot := filepath.Dir(paths.RomsDir)
		cfgPath := filepath.Join(sharedRoot, "retroarch", "retroarch-session.cfg")
		if err := WriteManagedAndroidRetroArchConfigWithOpts(cfgPath, saveDir, stateDir, paths.BIOSDir, retroarchPkg, loadStatePath != "", raOpts); err != nil {
			spec.Warnings = append(spec.Warnings, fmt.Sprintf("write retroarch config: %v", err))
		} else {
			spec.ConfigFilePath = cfgPath
		}
	}

	// Mirror saves/states/BIOS with RetroArch's shared storage root so RetroArch can run
	// with its own untouched retroarch.cfg (zero black screen / zero config errors).
	raRoot := strings.TrimSpace(raOpts.AndroidRetroArchRoot)
	if raRoot == "" && m.HostPlatform() == "android" {
		raRoot = "/storage/emulated/0/RetroArch"
	}
	var stagedSaveBackups []stagedSaveBackup
	if raRoot != "" || m.HostPlatform() == "android" {
		stagedSaveBackups = stageSaveFilesForAndroid(saveDir, lr.RomStem)
	}
	var raLogDir string
	coreDisp := RetroArchCoreDisplayName(core)
	var raOverridePath, raOverrideBak string
	var hadRaOverride bool
	var raOptBackups []optFileBackup
	if raRoot != "" {
		raLogDir = filepath.Join(filepath.Dir(paths.RomsDir), "logs")
		_ = os.MkdirAll(raLogDir, 0o755)
		mirrorSavesToRetroArch(saveDir, lr.RomStem, raRoot, coreDisp, lr.PlatformDir)
		mirrorStatesToRetroArch(stateDir, lr.RomStem, raRoot, coreDisp, lr.PlatformDir, stagedAuto)
		mirrorBIOSToRetroArch(paths.BIOSDir, raRoot)
		if coreDisp != "" {
			raOverridePath = filepath.Join(raRoot, "config", coreDisp, lr.RomStem+".cfg")
			raOverrideBak = raOverridePath + ".romm.bak"
			if _, err := os.Stat(raOverridePath); err == nil {
				hadRaOverride = true
				_ = emu.CopyFileAtomicPreserveTime(raOverridePath, raOverrideBak)
			}
			autoLoadVal := "false"
			if loadStatePath != "" {
				autoLoadVal = "true"
			}
			overrideLines := []string{
				`savefiles_in_content_dir = "true"`,
				fmt.Sprintf(`savefile_directory = "%s"`, saveDir),
				`sort_savefiles_enable = "false"`,
				`sort_savefiles_by_content_enable = "false"`,
				`savestates_in_content_dir = "false"`,
				fmt.Sprintf(`savestate_directory = "%s"`, stateDir),
				`sort_savestates_enable = "false"`,
				`sort_savestates_by_content_enable = "false"`,
				fmt.Sprintf(`system_directory = "%s"`, paths.BIOSDir),
				`savestate_thumbnail_enable = "true"`,
				`savestate_file_compression = "false"`,
				fmt.Sprintf(`savestate_auto_load = "%s"`, autoLoadVal),
				`savestate_auto_save = "false"`,
				`autosave_interval = "5"`,
				`quit_on_close_content = "1"`,
				`log_to_file = "true"`,
				`log_to_file_timestamp = "false"`,
				`log_verbosity = "true"`,
				`frontend_log_level = "0"`,
				`libretro_log_level = "0"`,
				fmt.Sprintf(`log_dir = "%s"`, raLogDir),
			}
			overrideBody := strings.Join(overrideLines, "\n") + "\n"
			wErr := emu.WriteFileAtomic(raOverridePath, []byte(overrideBody), 0o644)
			log.Printf("write per-game override: path=%q autoLoad=%v err=%v", raOverridePath, loadStatePath != "", wErr)
			if wErr != nil {
				spec.Warnings = append(spec.Warnings, fmt.Sprintf("write per-game override: %v", wErr))
				raOverridePath = ""
				raOverrideBak = ""
				hadRaOverride = false
			}
		}
		if biosMode != "" {
			foundBIOS, hasLocalBIOS := FindLocalBIOSForCore(paths.BIOSDir, core)
			if biosMode == "official" && !hasLocalBIOS {
				msg := fmt.Sprintf("No local BIOS found for %s; core may fall back to HLE", core)
				log.Printf("bios_detect=official (warning: %s)", msg)
				spec.Warnings = append(spec.Warnings, msg)
			} else if biosMode == "official" && hasLocalBIOS {
				log.Printf("bios_detect=official (found %s, cfg=%s)", foundBIOS, m.cfg.BIOSCompatMode)
			} else {
				log.Printf("bios_detect=%s (cfg=%s, localFound=%v)", biosMode, m.cfg.BIOSCompatMode, hasLocalBIOS)
			}
			raOptBackups = applyAndroidCoreOptOverride(raRoot, core, biosMode)
		}
	}

	localSaves := ScanLocalSaves(saveDir, lr.RomStem)
	var romSize int64
	if rfi, rErr := os.Stat(lr.LocalPath); rErr == nil {
		romSize = rfi.Size()
	}
	log.Printf("PrepareExternalLaunch: romFile=%q romSize=%d localSaves=%d saveDir=%q stateDir=%q raRoot=%q coreDisp=%q autoLoad=%v",
		filepath.Base(lr.LocalPath), romSize, len(localSaves), saveDir, stateDir, raRoot, coreDisp, loadStatePath != "")
	for _, ls := range localSaves {
		nonEmpty := countNonEmptySaveBytes(ls.Path)
		diag := inspectSaveDiagnostics(ls.Path)
		log.Printf("PrepareExternalLaunch: save=%q size=%d nonEmptyBytes=%d md5=%s %s", ls.FileName, ls.Size, nonEmpty, ls.MD5, diag)
	}
	if stagedAuto != "" {
		if sfi, sErr := os.Stat(stagedAuto); sErr == nil {
			magic := readFileMagicHex(stagedAuto, 8)
			if req.LoadState != nil && req.LoadState.ServerRaw != nil && len(req.LoadState.ServerRaw.Labels) > 0 {
				log.Printf("PrepareExternalLaunch: stagedState=%q size=%d magic=%s biosMode=%q usedHLE=%v labels=%v",
					filepath.Base(stagedAuto), sfi.Size(), magic, biosMode, usedHLE, req.LoadState.ServerRaw.Labels)
			} else {
				log.Printf("PrepareExternalLaunch: stagedState=%q size=%d magic=%s biosMode=%q usedHLE=%v",
					filepath.Base(stagedAuto), sfi.Size(), magic, biosMode, usedHLE)
			}
		}
	}

	spec.CompatWarning = m.CheckLaunchCompatibility(ctx, rom.ID, req.LoadState, online)

	beforeSaves := emu.SnapshotMatchingFiles(saveDir, func(name string) bool {
		return IsSaveFileForStem(name, lr.RomStem)
	})
	beforeStates := emu.SnapshotMatchingFiles(stateDir, func(name string) bool {
		sk, _, ok := IsStateFileForStem(name, lr.RomStem)
		return ok && sk != "auto"
	})
	var raSaveSnap, raStateSnap map[string]emu.FileSnapshot
	if raRoot != "" {
		raSaveSnap = snapshotRetroArchMirrorDir(filepath.Join(raRoot, "saves"), func(name string) bool {
			return IsSaveFileForStem(name, lr.RomStem)
		})
		raStateSnap = snapshotRetroArchMirrorDir(filepath.Join(raRoot, "states"), func(name string) bool {
			sk, _, ok := IsStateFileForStem(name, lr.RomStem)
			return ok && sk != "auto"
		})
	}

	sess := &externalSession{
		id:                  spec.SessionID,
		rom:                 *rom,
		lr:                  *lr,
		core:                core,
		activeSlot:          spec.ActiveSaveSlot,
		saveDir:             saveDir,
		stateDir:            stateDir,
		stagedAutoStatePath: stagedAuto,
		autoBakPath:         autoBak,
		autoImgBakPath:      autoImgBak,
		hadAutoFile:         hadAutoFile,
		hadAutoImg:          hadAutoImg,
		contentDirAutoPath:  contentDirAutoPath,
		contentDirAutoBak:   contentDirAutoBak,
		hadContentDirAuto:   hadContentDirAuto,
		stagedSaveBackups:   stagedSaveBackups,
		usedHLE:             usedHLE,
		startTime:           time.Now().UTC(),
		beforeSaveSnap:      beforeSaves,
		beforeStateSnap:     beforeStates,
		lastSaveSnap:        copySnapshots(beforeSaves),
		lastStateSnap:       copySnapshots(beforeStates),
		raRoot:              raRoot,
		raLogDir:            raLogDir,
		raCoreDisplayName:   coreDisp,
		raSaveSnap:          raSaveSnap,
		raStateSnap:         raStateSnap,
		raOverridePath:      raOverridePath,
		raOverrideBakPath:   raOverrideBak,
		hadRaOverride:       hadRaOverride,
		raOptBackups:        raOptBackups,
		loadedServerStateID: loadedServerStateID,
	}

	m.mu.Lock()
	if m.activeSessions == nil {
		m.activeSessions = map[string]*externalSession{}
	}
	m.activeSessions[spec.SessionID] = sess
	m.mu.Unlock()

	_ = m.store.TouchRomPlayed(rom.ID)
	launchNow := time.Now().UTC()
	func() {
		pctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		defer cancel()
		m.RecordPlaySession(pctx, rom.ID, spec.ActiveSaveSlot, launchNow, launchNow.Add(time.Second), online)
	}()

	log.Printf("PrepareExternalLaunch: session=%s rom=%d (%s) core=%s state=%q manageCfg=%v",
		spec.SessionID, rom.ID, rom.Name, core, stagedAuto, manageConfig)
	return spec, nil
}

// PollExternalSession detects mid-game save/state changes and syncs them to RomM (or queues offline).
func (m *Manager) PollExternalSession(ctx context.Context, sessionID string) (PollResult, error) {
	m.mu.Lock()
	sess := m.activeSessions[sessionID]
	m.mu.Unlock()
	if sess == nil {
		return PollResult{SessionID: sessionID, Active: false}, nil
	}

	sess.mu.Lock()
	defer sess.mu.Unlock()

	harvestRetroArchMirrorChanges(sess)

	res := PollResult{SessionID: sessionID, Active: true}
	afterSaves := emu.SnapshotMatchingFiles(sess.saveDir, func(name string) bool {
		return IsSaveFileForStem(name, sess.lr.RomStem)
	})
	afterStates := emu.SnapshotMatchingFiles(sess.stateDir, func(name string) bool {
		sk, _, ok := IsStateFileForStem(name, sess.lr.RomStem)
		return ok && sk != "auto"
	})

	changedSaves := emu.DiffSnapshots(sess.lastSaveSnap, afterSaves)
	changedStates := emu.DiffSnapshots(sess.lastStateSnap, afterStates)
	if len(changedSaves) == 0 && len(changedStates) == 0 {
		res.Online = m.IsOnline()
		return res, nil
	}

	online, _ := m.CheckOnline(ctx)
	res.Online = online
	paths := m.Paths()

	if len(changedSaves) > 0 && m.cfg.AutoSyncOnPlay {
		if !online {
			for _, cs := range changedSaves {
				_ = m.store.UpsertPendingOp(store.PendingOp{
					Kind: "save", RomID: sess.rom.ID, PlatformDir: sess.lr.PlatformDir,
					SlotKey: sess.activeSlot, LocalPath: cs.Path, Core: sess.core, FileMD5: cs.MD5,
				})
				res.Queued++
			}
		} else {
			syncRes := SyncSavesForRom(ctx, m.client, m.store, sess.rom, sess.lr, sess.core, SaveSyncConfig{
				DeviceID: m.cfg.DeviceID, DeviceName: m.cfg.DeviceName,
				DefaultSlot: m.cfg.DefaultSaveSlot, BackupKeepCount: m.cfg.BackupKeepCount,
				ForceNoBIOS: sess.usedHLE, SyncPolicy: m.cfg.SyncPolicy, Paths: paths,
			})
			res.UploadedSaves += syncRes.Uploaded
			if len(syncRes.Errors) > 0 {
				res.Error = syncRes.Errors[0]
			}
		}
		sess.lastSaveSnap = afterSaves
	}

	if len(changedStates) > 0 && m.cfg.AutoSyncOnPlay && m.cfg.SyncStates {
		// Brief settle window so RetroArch finishes writing the .png thumbnail next to the state.
		for _, cst := range changedStates {
			if time.Since(cst.ModTime) < 150*time.Millisecond {
				time.Sleep(150 * time.Millisecond)
				break
			}
		}
		if !online {
			for _, cst := range changedStates {
				sk, _, ok := IsStateFileForStem(filepath.Base(cst.Path), sess.lr.RomStem)
				if !ok || sk == "auto" {
					continue
				}
				thumb := ""
				if fi, err := os.Stat(cst.Path + ".png"); err == nil && fi.Size() > 0 {
					thumb = cst.Path + ".png"
				}
				_ = m.store.UpsertPendingOp(store.PendingOp{
					Kind: "state", RomID: sess.rom.ID, PlatformDir: sess.lr.PlatformDir,
					SlotKey: sk, LocalPath: cst.Path, ThumbPath: thumb, Core: sess.core, FileMD5: cst.MD5,
				})
				res.Queued++
			}
		} else {
			stRes := SyncStatesForRom(ctx, m.client, m.store, sess.rom, sess.lr, sess.core, StateSyncConfig{
				DeviceID: m.cfg.DeviceID, DeviceName: m.cfg.DeviceName,
				BackupKeepCount: m.cfg.BackupKeepCount, ForceNoBIOS: sess.usedHLE,
				SkipAutoSlot: true,
				SyncPolicy:   m.cfg.SyncPolicy, Paths: paths,
			})
			res.UploadedStates += stRes.Uploaded
			if len(stRes.Errors) > 0 && res.Error == "" {
				res.Error = stRes.Errors[0]
			}
		}
		sess.lastStateSnap = afterStates
	}

	return res, nil
}

// FinishExternalSession cleans up staged auto-state backups, runs final save/state sync,
// and always records the play session for accurate Recent Play device attribution.
func (m *Manager) FinishExternalSession(ctx context.Context, sessionID string) (*LaunchOutcome, error) {
	return m.FinishExternalSessionWithOpts(ctx, sessionID, false)
}

// FinishExternalSessionWithOpts cleans up staged backups and diffs changed files; when deferSync
// is true, all network work is skipped and changed files/play session are queued for background sync.
func (m *Manager) FinishExternalSessionWithOpts(ctx context.Context, sessionID string, deferSync bool) (*LaunchOutcome, error) {
	m.mu.Lock()
	sess := m.activeSessions[sessionID]
	delete(m.activeSessions, sessionID)
	m.mu.Unlock()
	if sess == nil {
		return nil, fmt.Errorf("session %s not found", sessionID)
	}

	sess.mu.Lock()
	defer sess.mu.Unlock()

	harvestRetroArchMirrorChanges(sess)

	for i := len(sess.raOptBackups) - 1; i >= 0; i-- {
		b := sess.raOptBackups[i]
		if b.hadPrev {
			_ = os.WriteFile(b.path, b.prev, 0o644)
		} else {
			_ = os.Remove(b.path)
		}
	}

	if sess.contentDirAutoPath != "" {
		if sess.hadContentDirAuto && sess.contentDirAutoBak != "" {
			_ = os.Rename(sess.contentDirAutoBak, sess.contentDirAutoPath)
		} else {
			_ = os.Remove(sess.contentDirAutoPath)
		}
	}

	if sess.raOverridePath != "" {
		if sess.hadRaOverride && sess.raOverrideBakPath != "" {
			_ = os.Rename(sess.raOverrideBakPath, sess.raOverridePath)
		} else {
			_ = os.Remove(sess.raOverridePath)
		}
	}

	if sess.stagedAutoStatePath != "" {
		if sess.autoBakPath != "" {
			if sess.hadAutoFile {
				_ = os.Rename(sess.autoBakPath, sess.stagedAutoStatePath)
			} else {
				_ = os.Remove(sess.stagedAutoStatePath)
				if sess.raRoot != "" {
					base := filepath.Base(sess.stagedAutoStatePath)
					for _, dir := range mirrorTargetDirs(filepath.Join(sess.raRoot, "states"), sess.raCoreDisplayName, sess.lr.PlatformDir) {
						_ = os.Remove(filepath.Join(dir, base))
						_ = os.Remove(filepath.Join(dir, base+".png"))
					}
				}
			}
		}
		if sess.autoImgBakPath != "" {
			autoImg := sess.stagedAutoStatePath + ".png"
			if sess.hadAutoImg {
				_ = os.Rename(sess.autoImgBakPath, autoImg)
			} else {
				_ = os.Remove(autoImg)
			}
		}
	}

	playEnd := time.Now().UTC()
	_ = m.store.TouchRomPlayed(sess.rom.ID)

	online := false
	if !deferSync {
		online, _ = m.CheckOnline(ctx)
	}
	outcome := &LaunchOutcome{
		Offline:       !online,
		EffectiveCore: sess.core,
		UsedHLE:       sess.usedHLE,
		Result: rocknix.LaunchResult{
			CleanExit: true,
			Duration:  playEnd.Sub(sess.startTime),
		},
	}

	// Always record play session so Recent Play latest device attribution stays accurate (v0.3.6 parity).
	m.RecordPlaySession(ctx, sess.rom.ID, sess.activeSlot, sess.startTime, playEnd, online && !deferSync)

	// Restore any in-place decompressed RZIP saves if unmodified during gameplay so
	// original compressed MD5 stays intact and avoids false uploads.
	for _, sb := range sess.stagedSaveBackups {
		curMD5, err := MD5File(sb.path)
		if err == nil && curMD5 == sb.decompMD5 {
			if os.Rename(sb.bakPath, sb.path) == nil {
				if fi, sErr := os.Stat(sb.path); sErr == nil {
					if origMD5, hErr := MD5File(sb.path); hErr == nil {
						sess.beforeSaveSnap[sb.path] = emu.FileSnapshot{
							Path:    sb.path,
							Size:    fi.Size(),
							ModTime: fi.ModTime(),
							MD5:     origMD5,
						}
					}
				}
			}
		} else {
			_ = os.Remove(sb.bakPath)
		}
	}

	if sess.raRoot != "" || sess.raLogDir != "" {
		diag := harvestRetroArchLogDiagnostics(sess.raLogDir, sess.raRoot, sess.startTime, sess.lr.PlatformDir, sess.core)
		if !diag.CoreMissing && diag.LoadedCorePath != "" && m.HostPlatform() == "android" {
			RecordAndroidRetroArchCoreLoaded(m.detectedCoresCachePath(), sess.core, m.ReadLocalCoreVersion(sess.core))
		}
		if diag.StateLoadFailed || diag.CoreMissing {
			outcome.SessionDiag = &diag
		}
	}

	afterSaves := emu.SnapshotMatchingFiles(sess.saveDir, func(name string) bool {
		return IsSaveFileForStem(name, sess.lr.RomStem)
	})
	afterStates := emu.SnapshotMatchingFiles(sess.stateDir, func(name string) bool {
		sk, _, ok := IsStateFileForStem(name, sess.lr.RomStem)
		return ok && sk != "auto"
	})

	changedSaves := emu.DiffSnapshots(sess.beforeSaveSnap, afterSaves)
	changedStates := emu.DiffSnapshots(sess.beforeStateSnap, afterStates)

	// Attach newest session thumbnail next to changed battery saves so saves carry fresh thumbnails.
	if len(afterSaves) > 0 {
		var bestThumb string
		var bestMod time.Time
		for _, stSnap := range afterStates {
			tp := stSnap.Path + ".png"
			if fi, err := os.Stat(tp); err == nil && fi.Size() > 0 && !fi.ModTime().Before(sess.startTime) && fi.ModTime().After(bestMod) {
				bestThumb = tp
				bestMod = fi.ModTime()
			}
		}
		if bestThumb != "" {
			for _, svSnap := range afterSaves {
				_ = emu.CopyFileAtomic(bestThumb, svSnap.Path+".png")
			}
		}
	}

	paths := m.Paths()
	if deferSync || m.cfg.AutoSyncOnPlay {
		if len(changedSaves) > 0 {
			if !deferSync && online {
				res := SyncSavesForRom(ctx, m.client, m.store, sess.rom, sess.lr, sess.core, SaveSyncConfig{
					DeviceID: m.cfg.DeviceID, DeviceName: m.cfg.DeviceName,
					DefaultSlot: m.cfg.DefaultSaveSlot, BackupKeepCount: m.cfg.BackupKeepCount,
					ForceNoBIOS: sess.usedHLE, SyncPolicy: m.cfg.SyncPolicy, Paths: paths,
				})
				outcome.SyncResult.Merge(res)
			} else {
				for _, cs := range changedSaves {
					_ = m.store.UpsertPendingOp(store.PendingOp{
						Kind: "save", RomID: sess.rom.ID, PlatformDir: sess.lr.PlatformDir,
						SlotKey: sess.activeSlot, LocalPath: cs.Path, Core: sess.core, FileMD5: cs.MD5,
					})
					outcome.Queued++
				}
			}
		}

		if len(changedStates) > 0 && m.cfg.SyncStates {
			if !deferSync && online {
				stRes := SyncStatesForRom(ctx, m.client, m.store, sess.rom, sess.lr, sess.core, StateSyncConfig{
					DeviceID: m.cfg.DeviceID, DeviceName: m.cfg.DeviceName,
					BackupKeepCount: m.cfg.BackupKeepCount, ForceNoBIOS: sess.usedHLE,
					SkipAutoSlot: true,
					SyncPolicy:   m.cfg.SyncPolicy, Paths: paths,
				})
				outcome.SyncResult.Merge(stRes)
			} else {
				for _, cst := range changedStates {
					sk, _, ok := IsStateFileForStem(filepath.Base(cst.Path), sess.lr.RomStem)
					if !ok || sk == "auto" {
						continue
					}
					thumb := ""
					if fi, err := os.Stat(cst.Path + ".png"); err == nil && fi.Size() > 0 {
						thumb = cst.Path + ".png"
					}
					_ = m.store.UpsertPendingOp(store.PendingOp{
						Kind: "state", RomID: sess.rom.ID, PlatformDir: sess.lr.PlatformDir,
						SlotKey: sk, LocalPath: cst.Path, ThumbPath: thumb, Core: sess.core, FileMD5: cst.MD5,
					})
					outcome.Queued++
				}
			}
		}
	}

	log.Printf("FinishExternalSession: session=%s rom=%d online=%v changedSaves=%d changedStates=%d up=%d dl=%d queued=%d",
		sessionID, sess.rom.ID, online, len(changedSaves), len(changedStates), outcome.SyncResult.Uploaded, outcome.SyncResult.Downloaded, outcome.Queued)
	return outcome, nil
}

func inspectSaveDiagnostics(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "inspectErr=" + err.Error()
	}
	var rzipVer byte
	if v, ok := emu.DetectRZIPVersion(path); ok {
		rzipVer = v
	}
	magicLen := 8
	if len(data) < magicLen {
		magicLen = len(data)
	}
	parts := []string{
		fmt.Sprintf("rzip=%d", rzipVer),
		fmt.Sprintf("magic=%s", hex.EncodeToString(data[:magicLen])),
	}
	firstOff := -1
	for i, b := range data {
		if b != 0x00 && b != 0xFF {
			firstOff = i
			break
		}
	}
	if firstOff >= 0 {
		end := firstOff + 8
		if end > len(data) {
			end = len(data)
		}
		parts = append(parts, fmt.Sprintf("firstNonEmptyOff=%d firstNonEmpty=%s", firstOff, hex.EncodeToString(data[firstOff:end])))
	}
	if len(data) == 131072 || len(data) == 131088 {
		gen3Sectors := 0
		sig := []byte{0x25, 0x20, 0x01, 0x08}
		for s := 0; s < 32; s++ {
			off := s*4096 + 0xFF8
			if off+4 <= len(data) && bytes.Equal(data[off:off+4], sig) {
				gen3Sectors++
			}
		}
		if gen3Sectors > 0 || strings.Contains(strings.ToLower(filepath.Base(path)), "pokemon") {
			parts = append(parts, fmt.Sprintf("gen3Sectors=%d", gen3Sectors))
		}
	}
	return strings.Join(parts, " ")
}

func stageSaveFilesForAndroid(saveDir, romStem string) []stagedSaveBackup {
	entries, err := os.ReadDir(saveDir)
	if err != nil {
		return nil
	}
	var backups []stagedSaveBackup
	for _, e := range entries {
		if e.IsDir() || !IsSaveFileForStem(e.Name(), romStem) {
			continue
		}
		src := filepath.Join(saveDir, e.Name())
		ver, ok := emu.DetectRZIPVersion(src)
		if !ok {
			continue
		}
		bak := src + ".romm.bak"
		if err := emu.CopyFileAtomicPreserveTime(src, bak); err != nil {
			log.Printf("stageSaveFileForAndroid: backup failed %s: %v", src, err)
			continue
		}
		was, decVer, n, err := emu.DecompressRZIPFile(bak, src)
		if err != nil || !was {
			log.Printf("stageSaveFileForAndroid: RZIP v%d decompress failed %s: %v", ver, src, err)
			_ = os.Rename(bak, src)
			continue
		}
		md5, _ := MD5File(src)
		log.Printf("stageSaveFileForAndroid: decompressed RZIP v%d %s (%d bytes, magic=%s)",
			decVer, e.Name(), n, readFileMagicHex(src, 8))
		backups = append(backups, stagedSaveBackup{
			path:      src,
			bakPath:   bak,
			decompMD5: md5,
		})
	}
	return backups
}

var (
	reRALoadStateBytes = regexp.MustCompile(`Loading state "[^"]*",\s*(\d+)\s*bytes`)
	reRASaveRAMBytes   = regexp.MustCompile(`Saving state "RAM",\s*(\d+)\s*bytes`)
)

func parseRetroArchDiagLines(lines []string, platformDir, core string) RetroArchSessionDiag {
	var diag RetroArchSessionDiag
	pdir := strings.ToLower(strings.TrimSpace(platformDir))
	c := emu.CanonicalCoreName(core)
	for _, line := range lines {
		low := strings.ToLower(line)
		if m := reRALoadingCoreLine.FindStringSubmatch(line); len(m) == 2 {
			diag.LoadedCorePath = m[1]
		}
		if m := reRALoadStateBytes.FindStringSubmatch(line); len(m) == 2 {
			if n, err := strconv.ParseInt(m[1], 10, 64); err == nil {
				diag.LoadedStateBytes = n
			}
		}
		if m := reRASaveRAMBytes.FindStringSubmatch(line); len(m) == 2 {
			if n, err := strconv.ParseInt(m[1], 10, 64); err == nil {
				diag.CoreStateBytes = n
			}
		}
		if strings.Contains(low, "failed to load state") {
			diag.StateLoadFailed = true
		}
		if strings.Contains(low, "failed to open libretro core") ||
			(strings.Contains(low, "cannot open shared object") && strings.Contains(low, "_libretro")) ||
			(strings.Contains(low, "--libretro argument") && strings.Contains(low, "is not a file")) ||
			strings.Contains(low, "dynamic libretro cores, but path is not set") ||
			strings.Contains(low, "init_libretro_symbols") {
			diag.CoreMissing = true
		}
	}
	if diag.CoreMissing {
		diag.Message = fmt.Sprintf("Core %s is not installed in RetroArch. Update/install it via Online Updater or download .so in Settings.", AndroidCoreLibretroFile(c))
		return diag
	}
	if diag.StateLoadFailed {
		if (pdir == "gb" || pdir == "gbc") && diag.LoadedStateBytes > 150000 && c == "gambatte" {
			diag.SuggestedCores = []string{"mgba", "sameboy"}
			diag.Message = fmt.Sprintf("State (%d bytes) appears to be from mGBA or SameBoy instead of Gambatte (%d bytes).", diag.LoadedStateBytes, diag.CoreStateBytes)
		} else if (pdir == "gb" || pdir == "gbc") && diag.LoadedStateBytes > 30000 && diag.LoadedStateBytes < 90000 && c != "gambatte" {
			diag.SuggestedCores = []string{"gambatte"}
			diag.Message = fmt.Sprintf("State (%d bytes) appears to be from Gambatte instead of %s.", diag.LoadedStateBytes, c)
		} else if diag.LoadedStateBytes > 0 && diag.CoreStateBytes > 0 && diag.LoadedStateBytes != diag.CoreStateBytes {
			diag.Message = fmt.Sprintf("State size mismatch (%d B vs core %d B) — created with a different core version. Update cores on both devices or continue from Battery Save (.srm).", diag.LoadedStateBytes, diag.CoreStateBytes)
		} else {
			diag.Message = "RetroArch could not load this save state (different core or core version). Try another core or continue from Battery Save (.srm)."
		}
	}
	return diag
}

func harvestRetroArchLogDiagnostics(raLogDir, raRoot string, startTime time.Time, platformDir, core string) RetroArchSessionDiag {
	type candidate struct {
		path   string
		remove bool
	}
	var cands []candidate
	if raLogDir != "" {
		cands = append(cands, candidate{path: filepath.Join(raLogDir, "retroarch.log"), remove: true})
	}
	if raRoot != "" {
		cands = append(cands, candidate{path: filepath.Join(raRoot, "logs", "retroarch.log"), remove: false})
	}
	keywords := []string{"sram", "save", "state", "override", "mgba", "pcsx", "gambatte", "bios", "error", "warn", "libretro", "init_libretro_symbols", "fatal"}
	for _, c := range cands {
		fi, err := os.Stat(c.path)
		if err != nil || fi.IsDir() {
			continue
		}
		if fi.ModTime().Before(startTime.Add(-2 * time.Second)) {
			continue
		}
		f, err := os.Open(c.path)
		if err != nil {
			continue
		}
		var matched []string
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 16*1024), 256*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			low := strings.ToLower(line)
			for _, kw := range keywords {
				if strings.Contains(low, kw) {
					matched = append(matched, line)
					break
				}
			}
			if len(matched) > 60 {
				matched = matched[len(matched)-60:]
			}
		}
		_ = f.Close()
		diag := parseRetroArchDiagLines(matched, platformDir, core)
		if len(matched) > 30 {
			matched = matched[len(matched)-30:]
		}
		for _, line := range matched {
			log.Printf("RA-Android: %s", line)
		}
		if c.remove {
			_ = os.Remove(c.path)
		}
		return diag
	}
	return RetroArchSessionDiag{}
}

func countNonEmptySaveBytes(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return -1
	}
	n := 0
	for _, b := range data {
		if b != 0x00 && b != 0xFF {
			n++
		}
	}
	return n
}

func copySnapshots(src map[string]emu.FileSnapshot) map[string]emu.FileSnapshot {
	out := make(map[string]emu.FileSnapshot, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func readFileMagicHex(path string, n int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, n)
	read, err := f.Read(buf)
	if read <= 0 {
		return ""
	}
	return hex.EncodeToString(buf[:read])
}

func applyAndroidCoreOptOverride(raRoot, core, mode string) []optFileBackup {
	spec, ok := emu.LookupCoreBIOSSpec(core)
	if !ok {
		return nil
	}
	var targetVal string
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "hle":
		targetVal = spec.HLEVal
	case "official":
		targetVal = spec.OfficialVal
	default:
		return nil
	}
	var backups []optFileBackup
	optPath := filepath.Join(raRoot, "config", spec.CoreName, spec.CoreName+".opt")
	if b, ok := applyOptOverrideWithBackup(optPath, spec.OptionKey, targetVal, mode); ok {
		backups = append(backups, b)
	}
	globalPath := filepath.Join(raRoot, "config", "retroarch-core-options.cfg")
	if _, err := os.Stat(globalPath); err == nil {
		if b, ok := applyOptOverrideWithBackup(globalPath, spec.OptionKey, targetVal, mode); ok {
			backups = append(backups, b)
		}
	}
	return backups
}

func applyOptOverrideWithBackup(optPath, key, val, biosMode string) (optFileBackup, bool) {
	prev, err := os.ReadFile(optPath)
	hadPrev := err == nil
	if err := os.MkdirAll(filepath.Dir(optPath), 0o755); err != nil {
		return optFileBackup{}, false
	}
	var lines []string
	found := false
	prefix := key + " ="
	if hadPrev {
		for _, line := range strings.Split(string(prev), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, prefix) || strings.HasPrefix(trimmed, key+"=") {
				lines = append(lines, fmt.Sprintf(`%s = "%s"`, key, val))
				found = true
			} else {
				lines = append(lines, line)
			}
		}
	}
	if !found {
		lines = append(lines, fmt.Sprintf(`%s = "%s"`, key, val))
	}
	updated := strings.Join(lines, "\n")
	if !strings.HasSuffix(updated, "\n") {
		updated += "\n"
	}
	if err := emu.WriteFileAtomic(optPath, []byte(updated), 0o644); err != nil {
		log.Printf("apply core opt override failed: path=%q %s=%q biosMode=%s err=%v", optPath, key, val, biosMode, err)
		return optFileBackup{}, false
	}
	log.Printf("apply core opt override: path=%q %s=%q biosMode=%s", optPath, key, val, biosMode)
	return optFileBackup{path: optPath, hadPrev: hadPrev, prev: prev}, true
}

func mirrorTargetDirs(base, coreDisplayName, platformDir string) []string {
	seen := map[string]struct{}{}
	var dirs []string
	add := func(d string) {
		if d == "" {
			return
		}
		if _, ok := seen[d]; ok {
			return
		}
		seen[d] = struct{}{}
		dirs = append(dirs, d)
	}
	add(base)
	if coreDisplayName != "" {
		add(filepath.Join(base, coreDisplayName))
	}
	if platformDir != "" {
		add(filepath.Join(base, platformDir))
	}
	if coreDisplayName != "" && platformDir != "" {
		add(filepath.Join(base, coreDisplayName, platformDir))
	}
	return dirs
}

func stageStateFileForAndroid(srcPath, dstPath string) error {
	if ver, ok := emu.DetectRZIPVersion(srcPath); ok {
		_, decVer, n, err := emu.DecompressRZIPFile(srcPath, dstPath)
		if err != nil {
			log.Printf("stageStateFileForAndroid: RZIP v%d decompress failed for %s: %v; falling back to raw copy", ver, srcPath, err)
			return emu.CopyFileAtomic(srcPath, dstPath)
		}
		log.Printf("stageStateFileForAndroid: decompressed RZIP v%d %s -> %s (%d bytes, magic=%s)",
			decVer, srcPath, dstPath, n, readFileMagicHex(dstPath, 8))
		return nil
	}
	return emu.CopyFileAtomic(srcPath, dstPath)
}

func mirrorSavesToRetroArch(saveDir, romStem, raRoot, coreDisplayName, platformDir string) {
	entries, err := os.ReadDir(saveDir)
	if err != nil {
		return
	}
	hasSRM := false
	for _, e := range entries {
		if e.IsDir() || !IsSaveFileForStem(e.Name(), romStem) {
			continue
		}
		if strings.ToLower(filepath.Ext(e.Name())) == ".srm" {
			hasSRM = true
			break
		}
	}
	targets := mirrorTargetDirs(filepath.Join(raRoot, "saves"), coreDisplayName, platformDir)
	for _, e := range entries {
		if e.IsDir() || !IsSaveFileForStem(e.Name(), romStem) {
			continue
		}
		src := filepath.Join(saveDir, e.Name())
		copySrc := src
		var tmpDecomp string
		if ver, ok := emu.DetectRZIPVersion(src); ok {
			tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("romm_save_%d_%s", time.Now().UnixNano(), e.Name()))
			if was, _, n, dErr := emu.DecompressRZIPFile(src, tmpPath); dErr == nil && was {
				log.Printf("mirror save: decompressed RZIP v%d %s (%d bytes)", ver, e.Name(), n)
				copySrc = tmpPath
				tmpDecomp = tmpPath
			}
		}
		for _, dir := range targets {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				log.Printf("mirror save mkdir failed %s: %v", dir, err)
				continue
			}
			dst := filepath.Join(dir, e.Name())
			err := emu.CopyFileAtomicPreserveTime(copySrc, dst)
			log.Printf("mirror save: %s -> %s (err=%v)", src, dst, err)
		}
		// PCSX-ReARMed expects .srm on RetroArch; if only .mcd exists locally, mirror a .srm alias too.
		if !hasSRM && strings.ToLower(filepath.Ext(e.Name())) == ".mcd" {
			srmName := romStem + ".srm"
			for _, dir := range targets {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					continue
				}
				dst := filepath.Join(dir, srmName)
				err := emu.CopyFileAtomicPreserveTime(copySrc, dst)
				log.Printf("mirror save (.mcd->.srm alias): %s -> %s (err=%v)", src, dst, err)
			}
		}
		if tmpDecomp != "" {
			_ = os.Remove(tmpDecomp)
		}
	}
}

func mirrorStatesToRetroArch(stateDir, romStem, raRoot, coreDisplayName, platformDir, stagedAutoPath string) {
	targets := mirrorTargetDirs(filepath.Join(raRoot, "states"), coreDisplayName, platformDir)
	if stagedAutoPath == "" {
		autoName := romStem + ".state.auto"
		for _, dir := range targets {
			_ = os.Remove(filepath.Join(dir, autoName))
			_ = os.Remove(filepath.Join(dir, autoName+".png"))
		}
	}
	entries, err := os.ReadDir(stateDir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			isThumb := strings.HasSuffix(strings.ToLower(name), ".png")
			checkName := name
			if isThumb {
				checkName = name[:len(name)-4]
			}
			sk, _, ok := IsStateFileForStem(checkName, romStem)
			if !ok {
				continue
			}
			if stagedAutoPath == "" && sk == "auto" {
				continue
			}
			src := filepath.Join(stateDir, name)
			copySrc := src
			var tmpDecomp string
			if !isThumb {
				if ver, ok := emu.DetectRZIPVersion(src); ok && ver == emu.RZIPVersionZstd {
					tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("romm_state_%d_%s", time.Now().UnixNano(), name))
					if was, _, n, dErr := emu.DecompressRZIPFile(src, tmpPath); dErr == nil && was {
						log.Printf("mirror state: decompressed RZIP v%d %s (%d bytes, magic=%s)", ver, name, n, readFileMagicHex(tmpPath, 8))
						copySrc = tmpPath
						tmpDecomp = tmpPath
					}
				}
			}
			for _, dir := range targets {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					log.Printf("mirror state mkdir failed %s: %v", dir, err)
					continue
				}
				dst := filepath.Join(dir, name)
				err := emu.CopyFileAtomicPreserveTime(copySrc, dst)
				log.Printf("mirror state: %s -> %s (err=%v)", src, dst, err)
			}
			if tmpDecomp != "" {
				_ = os.Remove(tmpDecomp)
			}
		}
	}
	if stagedAutoPath != "" {
		if _, err := os.Stat(stagedAutoPath); err == nil {
			base := filepath.Base(stagedAutoPath)
			copySrc := stagedAutoPath
			var tmpDecomp string
			if ver, ok := emu.DetectRZIPVersion(stagedAutoPath); ok && ver == emu.RZIPVersionZstd {
				tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("romm_staged_%d_%s", time.Now().UnixNano(), base))
				if was, _, n, dErr := emu.DecompressRZIPFile(stagedAutoPath, tmpPath); dErr == nil && was {
					log.Printf("mirror staged state: decompressed RZIP v%d %s (%d bytes, magic=%s)", ver, base, n, readFileMagicHex(tmpPath, 8))
					copySrc = tmpPath
					tmpDecomp = tmpPath
				}
			}
			for _, dir := range targets {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					log.Printf("mirror staged state mkdir failed %s: %v", dir, err)
					continue
				}
				dst := filepath.Join(dir, base)
				err := emu.CopyFileAtomicPreserveTime(copySrc, dst)
				log.Printf("mirror staged state: %s -> %s (err=%v)", stagedAutoPath, dst, err)
				if _, tErr := os.Stat(stagedAutoPath + ".png"); tErr == nil {
					_ = emu.CopyFileAtomicPreserveTime(stagedAutoPath+".png", filepath.Join(dir, base+".png"))
				}
			}
			if tmpDecomp != "" {
				_ = os.Remove(tmpDecomp)
			}
		}
	}
}

func mirrorBIOSToRetroArch(biosDir, raRoot string) {
	entries, err := os.ReadDir(biosDir)
	if err != nil {
		return
	}
	dstDir := filepath.Join(raRoot, "system")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		src := filepath.Join(biosDir, e.Name())
		sfi, err := e.Info()
		if err != nil {
			continue
		}
		dst := filepath.Join(dstDir, e.Name())
		if dfi, err := os.Stat(dst); err == nil {
			if dfi.Size() == sfi.Size() && !sfi.ModTime().After(dfi.ModTime()) {
				continue
			}
		}
		_ = emu.CopyFileAtomicPreserveTime(src, dst)
	}
}

func snapshotRetroArchMirrorDir(base string, match func(name string) bool) map[string]emu.FileSnapshot {
	out := emu.SnapshotMatchingFiles(base, match)
	entries, err := os.ReadDir(base)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		child := filepath.Join(base, e.Name())
		sub := emu.SnapshotMatchingFiles(child, match)
		for k, v := range sub {
			out[k] = v
		}
		grandEntries, gErr := os.ReadDir(child)
		if gErr != nil {
			continue
		}
		for _, ge := range grandEntries {
			if !ge.IsDir() {
				continue
			}
			gsub := emu.SnapshotMatchingFiles(filepath.Join(child, ge.Name()), match)
			for k, v := range gsub {
				out[k] = v
			}
		}
	}
	return out
}

func harvestRetroArchMirrorChanges(sess *externalSession) {
	if sess.raRoot == "" {
		return
	}
	afterRaSaves := snapshotRetroArchMirrorDir(filepath.Join(sess.raRoot, "saves"), func(name string) bool {
		return IsSaveFileForStem(name, sess.lr.RomStem)
	})
	changedSaves := emu.DiffSnapshots(sess.raSaveSnap, afterRaSaves)
	if len(changedSaves) > 0 {
		// Pick the newest changed save per filename in case both flat and core subdir exist.
		bestByName := map[string]emu.FileSnapshot{}
		for _, s := range changedSaves {
			name := filepath.Base(s.Path)
			prev, ok := bestByName[name]
			if !ok || s.ModTime.After(prev.ModTime) {
				bestByName[name] = s
			}
		}
		for name, s := range bestByName {
			dst := filepath.Join(sess.saveDir, name)
			_ = emu.CopyFileAtomicPreserveTime(s.Path, dst)
			log.Printf("harvestRetroArchMirrorChanges: save %s -> %s", s.Path, dst)
		}
		sess.raSaveSnap = afterRaSaves
	}

	afterRaStates := snapshotRetroArchMirrorDir(filepath.Join(sess.raRoot, "states"), func(name string) bool {
		sk, _, ok := IsStateFileForStem(name, sess.lr.RomStem)
		return ok && sk != "auto"
	})
	changedStates := emu.DiffSnapshots(sess.raStateSnap, afterRaStates)
	if len(changedStates) > 0 {
		bestByName := map[string]emu.FileSnapshot{}
		for _, s := range changedStates {
			name := filepath.Base(s.Path)
			prev, ok := bestByName[name]
			if !ok || s.ModTime.After(prev.ModTime) {
				bestByName[name] = s
			}
		}
		for name, s := range bestByName {
			dst := filepath.Join(sess.stateDir, name)
			_ = emu.CopyFileAtomicPreserveTime(s.Path, dst)
			if _, err := os.Stat(s.Path + ".png"); err == nil {
				_ = emu.CopyFileAtomicPreserveTime(s.Path+".png", dst+".png")
			}
			log.Printf("harvestRetroArchMirrorChanges: state %s -> %s", s.Path, dst)
		}
		sess.raStateSnap = afterRaStates
	}
}
