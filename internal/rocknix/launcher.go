package rocknix

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"romm-sync/internal/emu"
	"romm-sync/internal/platform"
)

type InGameAction int

const (
	InGameResume InGameAction = iota
	InGameSaveState
	InGameLoadState
	InGameSaveAndQuit
	InGameRetroArchMenu
	InGameFastForward
	InGameScreenshot
	InGameQuit
)

const StateSlotAuto = -1

type SessionStateContext struct {
	TargetSlot          int    // StateSlotAuto (-1) or 0..9
	LoadedLabel         string // e.g. "Auto State", "Slot 2", "Server #240", "Slot 0"
	LoadedServerStateID int    // >0 if loaded from a specific historical/custom server state
	LoadedCustom        bool   // true if loaded from historical/custom server state (not canonical slot)
	UserChangedSlot     bool
}

type InGameChoice struct {
	Action              InGameAction
	StateSlot           int // StateSlotAuto (-1) or 0..9
	LoadStatePath       string
	LoadedLabel         string
	LoadedServerStateID int
	LoadedCustom        bool
	TargetCore          string // Non-empty if selected state needs a specific installed core
	UserChangedSlot     bool
}

type InGameMenuFunc func(ctx SessionStateContext) InGameChoice

type LaunchOptions struct {
	RunEmuPath        string
	RomPath           string
	Platform          string
	Core              string
	Emulator          string // default "retroarch"
	SaveStatesDir     string
	SaveDir           string // Optional: battery save directory for mid-game .srm change watcher
	RomStem           string
	StateSlot         *int
	LoadStatePath     string // If set, stage into .state.auto and boot with savestate_auto_load=true
	IsAutoState       bool   // True if LoadStatePath is already the .state.auto state (do not restore old .bak)
	AutoLoad          bool   // Independent auto-load flag (defaults true when LoadStatePath != "")
	AutoSave             bool   // Independent auto-save flag (true only when using Auto state)
	DisableBIOS          bool   // Backwards-compat alias for BIOSModeOverride="hle"
	BIOSModeOverride     string // "" | "hle" | "official"
	AutoAbortOnStateFail bool   // Exit early on boot-time state load error so caller can silently retry
	VerboseLog           bool
	InitialSession    SessionStateContext
	Player1Index      int
	Player1Name       string
	Player1SDLMapping     string
	Player1NavMap         map[string]string
	Player1OverrideInGame bool
	Player1SwapAB         bool
	CustomMenuKeycode uint16
	CustomHotkeys     map[string]HotkeyBinding
	OnInGameMenu      InGameMenuFunc
	OnStateSaved      func(slotKey, statePath, thumbPath, core string)
	OnSaveChanged     func(savePath, core string)
}

type LaunchResult struct {
	RawExitCode           int
	CleanExit             bool
	Duration              time.Duration
	FinalSavedSlot        *int
	SavedToLoadedServerID int
	FinalStatePath        string
	StateLoadError        string
	StateSizeMismatch     bool
	UserQuitNoSave        bool
	RelaunchRequest       *InGameChoice
}

type FileSnapshot = emu.FileSnapshot

func IsCleanExitCode(code int) bool {
	// ROCKNIX exit hotkey terminates RetroArch via SIGTERM (143) or SIGKILL (137).
	return code == 0 || code == 137 || code == 143
}

type hotkeyConfig struct {
	hotkeyBtn string
	exitBtn   string
	saveBtn   string
	loadBtn   string
}

// LaunchGame runs RetroArch synchronously (supporting RomM-Sync's M-button In-Game Menu
// via UDP network_cmd + evdev), or falls back to runemu.sh for non-RetroArch / test paths.
func LaunchGame(opts LaunchOptions) (LaunchResult, error) {
	if opts.RunEmuPath == "" {
		opts.RunEmuPath = "/usr/bin/runemu.sh"
	}
	if opts.Emulator == "" {
		opts.Emulator = "retroarch"
	}
	if opts.RomStem == "" {
		base := filepath.Base(opts.RomPath)
		opts.RomStem = strings.TrimSuffix(base, filepath.Ext(base))
	}

	var autoFile, autoBak, autoImg, autoImgBak string
	var hadAutoFile, hadAutoImg bool
	staged := false

	autoSaveFlag := "0"
	if opts.AutoSave {
		autoSaveFlag = "1"
	}

	stateDir := filepath.Join(opts.SaveStatesDir, opts.Platform)
	cleanupOrphanedTempStates(stateDir)
	if opts.LoadStatePath != "" {
		autoSaveFlag = "1"
		if err := os.MkdirAll(stateDir, 0o755); err != nil {
			return LaunchResult{}, fmt.Errorf("mkdir state dir: %w", err)
		}
		autoFile = filepath.Join(stateDir, opts.RomStem+".state.auto")
		autoBak = autoFile + ".romm.bak"
		autoImg = autoFile + ".png"
		autoImgBak = autoImg + ".romm.bak"

		absLoad, _ := filepath.Abs(opts.LoadStatePath)
		absAuto, _ := filepath.Abs(autoFile)
		if absLoad != absAuto {
			if _, err := os.Stat(autoFile); err == nil {
				hadAutoFile = true
				if err := CopyFileAtomicPreserveTime(autoFile, autoBak); err != nil {
					return LaunchResult{}, fmt.Errorf("backup auto state: %w", err)
				}
			}
			if _, err := os.Stat(autoImg); err == nil {
				hadAutoImg = true
				_ = CopyFileAtomicPreserveTime(autoImg, autoImgBak)
			}
			if err := CopyFileAtomic(opts.LoadStatePath, autoFile); err != nil {
				return LaunchResult{}, fmt.Errorf("stage load state: %w", err)
			}
			if _, err := os.Stat(opts.LoadStatePath + ".png"); err == nil {
				_ = CopyFileAtomic(opts.LoadStatePath+".png", autoImg)
			}
			staged = true
		}
	}

	slotVal := 0
	if opts.StateSlot != nil && *opts.StateSlot >= 0 {
		slotVal = *opts.StateSlot
	}
	autoLoadBool := opts.AutoLoad || opts.LoadStatePath != ""
	autoSaveBool := opts.AutoSave || opts.IsAutoState
	if autoSaveBool {
		autoSaveFlag = "1"
	}

	prof := platform.Detect()
	corePath := ResolveCoreSoPath(opts.Core)
	raBin := selectRetroArchBinary(opts.Core)
	useDirectRA := opts.Emulator == "retroarch" &&
		(opts.RunEmuPath == "" || opts.RunEmuPath == "/usr/bin/runemu.sh" || opts.RunEmuPath == prof.LauncherPath) &&
		fileExists(raBin) &&
		fileExists(corePath)

	var cmd *exec.Cmd
	var restoreKill func()
	p1Index := opts.Player1Index
	if p1Index < 0 {
		p1Index = 0
	}
	if useDirectRA {
		if prof.ID == platform.IDROCKNIX && fileExists("/usr/bin/setsettings.sh") {
			ssCmd := exec.Command("/usr/bin/setsettings.sh",
				opts.Platform,
				opts.RomPath,
				opts.Core,
				"--autosave="+boolTo01(autoSaveBool),
				"--controllers=", "-p1index", strconv.Itoa(p1Index),
			)
			_ = ssCmd.Run()
		}

		appendPath := "/tmp/.retroarch.cfg"
		hk := detectHotkeys()
		p1VID, p1PID, _ := ParseSDLMappingVIDPID(opts.Player1SDLMapping)
		udevIndex, udevResolved := ResolveUdevJoypadIndex(p1Index, opts.Player1Name, p1VID, p1PID)
		autoconfigOK := opts.Player1Name == "" || HasMatchingJoypadAutoconfig(prof.JoypadDirs, opts.Player1Name, p1VID, p1PID)
		explicitBinds := resolveExplicitPlayer1Binds(opts.Player1SDLMapping, autoconfigOK, opts.Player1OverrideInGame, opts.Player1NavMap, opts.Player1SwapAB)
		overrides := buildRetroArchAppendOverrides(opts.SaveStatesDir, opts.Platform, slotVal, autoLoadBool, autoSaveBool, hk, opts.OnInGameMenu != nil)
		overrides = applyPlayer1OverridesWithBinds(overrides, udevIndex, explicitBinds)
		biosModeLog := opts.BIOSModeOverride
		if biosModeLog == "" && opts.DisableBIOS {
			biosModeLog = "hle"
		}
		log.Printf("LaunchGame input: sdlIndex=%d udevIndex=%d(resolved=%v) vidpid=%04x:%04x p1Name=%q autoconfigMatch=%v explicitBinds=%v inGameOverride=%v navKeys=%d biosMode=%q", p1Index, udevIndex, udevResolved, p1VID, p1PID, opts.Player1Name, autoconfigOK, explicitBinds != "", opts.Player1OverrideInGame, len(opts.Player1NavMap), biosModeLog)
		if err := mergeRetroArchConfigCleanInput(appendPath, overrides); err != nil {
			if staged {
				restoreAutoBackup(autoFile, autoBak, hadAutoFile, autoImg, autoImgBak, hadAutoImg)
			}
			return LaunchResult{RawExitCode: -1}, fmt.Errorf("write retroarch overrides: %w", err)
		}

		if prof.ID == platform.IDROCKNIX {
			restoreKill = swapProcessKillData("retroarch retroarch32\n")
		}
		biosMode := opts.BIOSModeOverride
		if biosMode == "" && opts.DisableBIOS {
			biosMode = "hle"
		}
		if biosMode != "" {
			if restoreOpt := applyTemporaryBIOSMode(opts.Core, biosMode); restoreOpt != nil {
				prev := restoreKill
				restoreKill = func() {
					restoreOpt()
					if prev != nil {
						prev()
					}
				}
			}
		}
		cmd = exec.Command(raBin,
			"-v",
			"-L", corePath,
			"--config", prof.RetroArchCfg,
			"--appendconfig", appendPath,
			opts.RomPath,
		)

		log.Printf("LaunchGame: rom=%q plat=%s core=%s bin=%s loadState=%q slot=%d autoLoad=%v autoSave=%v verbose=%v",
			opts.RomPath, opts.Platform, opts.Core, filepath.Base(raBin), opts.LoadStatePath, slotVal, autoLoadBool, autoSaveBool, opts.VerboseLog)
	} else {
		args := []string{
			opts.RomPath,
			"-P" + opts.Platform,
			"--core=" + opts.Core,
			"--emulator=" + opts.Emulator,
			"-state_slot", strconv.Itoa(slotVal),
			"-autosave", autoSaveFlag,
		}
		cmd = exec.Command(opts.RunEmuPath, args...)
	}
	cmd.Stdin = os.Stdin

	var raLogMu sync.Mutex
	var stateLoadErr string
	var stateLoadWarn string
	var loadedStateBytes int64
	var coreStateBytes int64
	var stateSizeMismatch bool
	var bootWindowOpen atomic.Bool
	bootWindowOpen.Store(opts.LoadStatePath != "")
	bootFailCh := make(chan struct{}, 1)
	var pipeWG sync.WaitGroup
	var raPipes []io.ReadCloser
	start := time.Now()
	if useDirectRA {
		if stdout, err := cmd.StdoutPipe(); err == nil {
			raPipes = append(raPipes, stdout)
		}
		if stderr, err := cmd.StderrPipe(); err == nil {
			raPipes = append(raPipes, stderr)
		}
	} else {
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
	}

	startRALogReaders := func() {
		for _, p := range raPipes {
			pipeWG.Add(1)
			go func(rc io.ReadCloser) {
				defer pipeWG.Done()
				sc := bufio.NewScanner(rc)
				sc.Buffer(make([]byte, 0, 16*1024), 256*1024)
				for sc.Scan() {
					line := strings.TrimSpace(sc.Text())
					if line == "" {
						continue
					}
					if shouldLogRetroArchLine(line, opts.VerboseLog) {
						log.Printf("RA: %s", line)
					}
					if n, ok := parseLoadedStateBytes(line); ok {
						raLogMu.Lock()
						loadedStateBytes = n
						raLogMu.Unlock()
					}
					if n, ok := parseCoreStateRAMBytes(line); ok {
						raLogMu.Lock()
						coreStateBytes = n
						raLogMu.Unlock()
					}
					if isBIOSMismatchLine(line) {
						raLogMu.Lock()
						stateLoadWarn = line
						raLogMu.Unlock()
					} else if isStateLoadFailureLine(line) {
						// Only record state load failures during the initial boot window so
						// a mid-game Load State mistake never corrupts Save & Quit or rolls back .srm.
						if opts.LoadStatePath != "" && bootWindowOpen.Load() && time.Since(start) < 12*time.Second {
							raLogMu.Lock()
							if loadedStateBytes > 0 && coreStateBytes > 0 && loadedStateBytes != coreStateBytes {
								stateSizeMismatch = true
								stateLoadErr = fmt.Sprintf("state size mismatch (%d vs %d bytes)", loadedStateBytes, coreStateBytes)
							} else if stateLoadWarn != "" {
								stateLoadErr = shortenLogReason(stateLoadWarn)
							} else {
								stateLoadErr = shortenLogReason(line)
							}
							raLogMu.Unlock()
							if opts.AutoAbortOnStateFail {
								select {
								case bootFailCh <- struct{}{}:
								default:
								}
							}
						}
					}
				}
			}(p)
		}
	}

	var runErr error
	var finalSavedSlot *int
	var savedToLoadedServerID int
	var finalStatePath string
	var relaunchReq *InGameChoice
	wroteAuto := false
	userQuitNoSave := false

	session := opts.InitialSession
	if session.LoadedLabel == "" {
		if opts.IsAutoState {
			session.TargetSlot = StateSlotAuto
			session.LoadedLabel = "Auto State"
		} else {
			session.TargetSlot = slotVal
			session.LoadedLabel = fmt.Sprintf("Slot %d", slotVal)
		}
	}

	if useDirectRA && opts.OnInGameMenu != nil {
		if err := cmd.Start(); err != nil {
			if restoreKill != nil {
				restoreKill()
			}
			if staged {
				restoreAutoBackup(autoFile, autoBak, hadAutoFile, autoImg, autoImgBak, hadAutoImg)
			}
			return LaunchResult{RawExitCode: -1, Duration: time.Since(start)}, fmt.Errorf("start retroarch: %w", err)
		}
		startRALogReaders()

		doneCh := make(chan error, 1)
		go func() {
			doneCh <- cmd.Wait()
		}()

		watchCtx, watchCancel := context.WithCancel(context.Background())
		var watchPaused atomic.Bool
		menuCh := make(chan struct{}, 2)
		hotkeyCh := make(chan string, 4)
		WatchHotkeys(watchCtx, DiscoverGamepadEventPaths(), &watchPaused, opts.CustomMenuKeycode, opts.CustomHotkeys, menuCh, hotkeyCh)

		var watchMu sync.Mutex
		knownStates := snapshotFileMeta(stateDir, func(name string) bool {
			_, ok := canonicalStateSlotKey(name, opts.RomStem)
			return ok
		})
		knownSaves := map[string]fileMeta{}
		if opts.SaveDir != "" {
			knownSaves = snapshotFileMeta(opts.SaveDir, func(name string) bool {
				return isBatterySaveFile(name, opts.RomStem)
			})
		}
		recordKnownState := func(p string) {
			if m, sz := statModAndSize(p); !m.IsZero() {
				watchMu.Lock()
				knownStates[p] = fileMeta{mod: m, size: sz}
				watchMu.Unlock()
			}
		}

		// Lightweight background watcher for RetroArch hotkey save states & auto-saved .srm files.
		if opts.OnStateSaved != nil || opts.OnSaveChanged != nil {
			go startMidGameFileWatcher(watchCtx, &watchPaused, &watchMu, knownStates, knownSaves, stateDir, opts.SaveDir, opts.RomStem, opts.Core, func() bool {
				return staged && !opts.IsAutoState && !wroteAuto
			}, opts.OnStateSaved, opts.OnSaveChanged)
		}

		raCmd := NewRetroArchUDP(DefaultRetroArchUDPAddr)
		currentSlot := slotVal
		exiting := false

		for !exiting {
			select {
			case runErr = <-doneCh:
				exiting = true
			case hkAct := <-hotkeyCh:
				switch hkAct {
				case "save_state":
					targetPath := slotFilePath(stateDir, opts.RomStem, currentSlot)
					prevMod, prevSize := statModAndSize(targetPath)
					if raCmd.SaveStateAndWait(targetPath, prevMod, prevSize, 2000*time.Millisecond) {
						recordKnownState(targetPath)
						if opts.OnStateSaved != nil {
							thumb := ""
							if fi, err := os.Stat(targetPath + ".png"); err == nil && fi.Size() > 0 {
								thumb = targetPath + ".png"
							}
							go opts.OnStateSaved(fmt.Sprintf("slot%d", currentSlot), targetPath, thumb, opts.Core)
						}
					}
				case "load_state":
					_ = raCmd.LoadState()
				case "fast_forward":
					_ = raCmd.FastForwardToggle()
				case "rewind":
					_ = raCmd.Rewind()
				case "screenshot":
					_ = raCmd.Screenshot()
				case "retroarch_menu":
					_ = raCmd.MenuToggle()
				case "save_and_quit":
					targetPath := slotFilePath(stateDir, opts.RomStem, currentSlot)
					prevMod, prevSize := statModAndSize(targetPath)
					if raCmd.SaveStateAndWait(targetPath, prevMod, prevSize, 2000*time.Millisecond) {
						fs := currentSlot
						finalSavedSlot = &fs
						finalStatePath = targetPath
					}
					runErr = raCmd.GracefulQuit(cmd.Process.Pid, doneCh, 5*time.Second)
					exiting = true
				case "exit_game":
					runErr = raCmd.GracefulQuit(cmd.Process.Pid, doneCh, 5*time.Second)
					exiting = true
				}
			case <-bootFailCh:
				log.Printf("LaunchGame: boot-time state load failure detected; exiting early for silent retry")
				runErr = raCmd.GracefulQuit(cmd.Process.Pid, doneCh, 3*time.Second)
				exiting = true
			case <-menuCh:
				bootWindowOpen.Store(false)
				watchPaused.Store(true)
				_ = raCmd.EnsurePaused()
				_ = syscall.Kill(cmd.Process.Pid, syscall.SIGSTOP)

				choice := opts.OnInGameMenu(session)

				_ = syscall.Kill(cmd.Process.Pid, syscall.SIGCONT)
				time.Sleep(60 * time.Millisecond)

				switch choice.Action {
				case InGameResume:
					_ = raCmd.EnsurePlaying()

				case InGameSaveState:
					raLogMu.Lock()
					stateLoadErr = ""
					stateSizeMismatch = false
					raLogMu.Unlock()
					_ = raCmd.EnsurePlaying()
					time.Sleep(120 * time.Millisecond)
					session.TargetSlot = choice.StateSlot
					session.UserChangedSlot = session.UserChangedSlot || choice.UserChangedSlot
					var savedSlotKey, savedPath string
					var ok bool
					if choice.StateSlot == StateSlotAuto {
						destAuto := filepath.Join(stateDir, opts.RomStem+".state.auto")
						ok = saveStateIntoCustomDest(raCmd, stateDir, opts.RomStem, currentSlot, destAuto)
						if ok {
							wroteAuto = true
							session.LoadedLabel = "Auto State"
							session.LoadedCustom = false
							session.LoadedServerStateID = 0
							savedSlotKey = "auto"
							savedPath = destAuto
						}
						log.Printf("in-game save state -> auto (%s) ok=%v", destAuto, ok)
					} else {
						targetSlot := choice.StateSlot
						if targetSlot < 0 {
							targetSlot = 0
						}
						_ = raCmd.StepStateSlot(currentSlot, targetSlot)
						currentSlot = targetSlot
						targetPath := slotFilePath(stateDir, opts.RomStem, targetSlot)
						prevMod, prevSize := statModAndSize(targetPath)
						ok = raCmd.SaveStateAndWait(targetPath, prevMod, prevSize, 2500*time.Millisecond)
						session.LoadedLabel = fmt.Sprintf("Slot %d", targetSlot)
						session.LoadedCustom = false
						session.LoadedServerStateID = 0
						if ok {
							savedSlotKey = fmt.Sprintf("slot%d", targetSlot)
							savedPath = targetPath
						}
						log.Printf("in-game save state -> slot %d (%s) ok=%v", targetSlot, targetPath, ok)
					}
					if ok && savedPath != "" {
						recordKnownState(savedPath)
						if opts.OnStateSaved != nil {
							thumb := ""
							if fi, err := os.Stat(savedPath + ".png"); err == nil && fi.Size() > 0 {
								thumb = savedPath + ".png"
							}
							go opts.OnStateSaved(savedSlotKey, savedPath, thumb, opts.Core)
						}
					}

				case InGameLoadState:
					_ = raCmd.EnsurePlaying()
					if choice.TargetCore != "" && !strings.EqualFold(choice.TargetCore, opts.Core) {
						log.Printf("in-game load state requires core switch: %s -> %s (relaunching)", opts.Core, choice.TargetCore)
						choiceCopy := choice
						relaunchReq = &choiceCopy
						runErr = raCmd.GracefulQuit(cmd.Process.Pid, doneCh, 5*time.Second)
						exiting = true
						break
					}
					if choice.LoadStatePath != "" {
						if choice.StateSlot >= 0 && !choice.LoadedCustom {
							targetSlot := choice.StateSlot
							dest := slotFilePath(stateDir, opts.RomStem, targetSlot)
							absSrc, _ := filepath.Abs(choice.LoadStatePath)
							absDst, _ := filepath.Abs(dest)
							if absSrc != absDst {
								_ = CopyFileAtomic(choice.LoadStatePath, dest)
								if fileExists(choice.LoadStatePath + ".png") {
									_ = CopyFileAtomic(choice.LoadStatePath+".png", dest+".png")
								}
							}
							_ = raCmd.StepStateSlot(currentSlot, targetSlot)
							currentSlot = targetSlot
							_ = raCmd.LoadState()
							time.Sleep(350 * time.Millisecond)
						} else {
							_ = loadStateFromCustomPath(raCmd, stateDir, opts.RomStem, currentSlot, choice.LoadStatePath)
						}
						session = SessionStateContext{
							TargetSlot:          choice.StateSlot,
							LoadedLabel:         choice.LoadedLabel,
							LoadedServerStateID: choice.LoadedServerStateID,
							LoadedCustom:        choice.LoadedCustom,
							UserChangedSlot:     false,
						}
						if choice.LoadedCustom {
							opts.LoadStatePath = choice.LoadStatePath
						}
						log.Printf("in-game load state -> label=%q targetSlot=%d custom=%v srvID=%d", session.LoadedLabel, session.TargetSlot, session.LoadedCustom, session.LoadedServerStateID)
					}

				case InGameSaveAndQuit:
					raLogMu.Lock()
					stateLoadErr = ""
					stateSizeMismatch = false
					raLogMu.Unlock()
					_ = raCmd.EnsurePlaying()
					time.Sleep(120 * time.Millisecond)
					if session.LoadedCustom && session.LoadedServerStateID > 0 && !choice.UserChangedSlot && opts.LoadStatePath != "" {
						ok := saveStateIntoCustomDest(raCmd, stateDir, opts.RomStem, currentSlot, opts.LoadStatePath)
						savedToLoadedServerID = session.LoadedServerStateID
						finalStatePath = opts.LoadStatePath
						log.Printf("in-game save&quit -> custom server #%d (%s) ok=%v", savedToLoadedServerID, opts.LoadStatePath, ok)
					} else if choice.StateSlot == StateSlotAuto {
						destAuto := filepath.Join(stateDir, opts.RomStem+".state.auto")
						ok := saveStateIntoCustomDest(raCmd, stateDir, opts.RomStem, currentSlot, destAuto)
						if ok {
							wroteAuto = true
						}
						fs := StateSlotAuto
						finalSavedSlot = &fs
						finalStatePath = destAuto
						log.Printf("in-game save&quit -> auto (%s) ok=%v", destAuto, ok)
					} else {
						targetSlot := choice.StateSlot
						if targetSlot < 0 {
							targetSlot = 0
						}
						_ = raCmd.StepStateSlot(currentSlot, targetSlot)
						currentSlot = targetSlot
						targetPath := slotFilePath(stateDir, opts.RomStem, targetSlot)
						prevMod, prevSize := statModAndSize(targetPath)
						ok := raCmd.SaveStateAndWait(targetPath, prevMod, prevSize, 2500*time.Millisecond)
						fs := targetSlot
						finalSavedSlot = &fs
						finalStatePath = targetPath
						log.Printf("in-game save&quit -> slot %d (%s) ok=%v", targetSlot, targetPath, ok)
					}
					runErr = raCmd.GracefulQuit(cmd.Process.Pid, doneCh, 5*time.Second)
					exiting = true

				case InGameRetroArchMenu:
					_ = raCmd.EnsurePlaying()
					time.Sleep(80 * time.Millisecond)
					_ = raCmd.MenuToggle()

				case InGameFastForward:
					_ = raCmd.EnsurePlaying()
					time.Sleep(60 * time.Millisecond)
					_ = raCmd.FastForwardToggle()

				case InGameScreenshot:
					_ = raCmd.EnsurePlaying()
					time.Sleep(60 * time.Millisecond)
					_ = raCmd.Screenshot()

				case InGameQuit:
					userQuitNoSave = true
					_ = syscall.Kill(cmd.Process.Pid, syscall.SIGKILL)
					runErr = <-doneCh
					exiting = true
				}

				if !exiting {
					time.Sleep(250 * time.Millisecond)
					drainTrigger(menuCh)
					watchPaused.Store(false)
				}
			}
		}

		watchCancel()
	} else if len(raPipes) > 0 {
		if err := cmd.Start(); err != nil {
			runErr = err
		} else {
			startRALogReaders()
			runErr = cmd.Wait()
		}
	} else {
		runErr = cmd.Run()
	}

	if len(raPipes) > 0 {
		waitDone := make(chan struct{})
		go func() {
			pipeWG.Wait()
			close(waitDone)
		}()
		select {
		case <-waitDone:
		case <-time.After(1 * time.Second):
		}
	}

	dur := time.Since(start)
	if restoreKill != nil {
		restoreKill()
	}

	raLogMu.Lock()
	capturedStateErr := stateLoadErr
	capturedSizeMismatch := stateSizeMismatch
	raLogMu.Unlock()

	exitCode := 0
	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			if staged && !wroteAuto {
				restoreAutoBackup(autoFile, autoBak, hadAutoFile, autoImg, autoImgBak, hadAutoImg)
			}
			return LaunchResult{RawExitCode: -1, Duration: dur, StateLoadError: capturedStateErr, StateSizeMismatch: capturedSizeMismatch}, fmt.Errorf("exec %s: %w", opts.RunEmuPath, runErr)
		}
	}

	// If a numbered slot was loaded (not auto state) and user didn't intentionally save to auto, restore previous .state.auto.
	if staged && !opts.IsAutoState && !wroteAuto {
		restoreAutoBackup(autoFile, autoBak, hadAutoFile, autoImg, autoImgBak, hadAutoImg)
	}

	return LaunchResult{
		RawExitCode:           exitCode,
		CleanExit:             userQuitNoSave || IsCleanExitCode(exitCode),
		Duration:              dur,
		FinalSavedSlot:        finalSavedSlot,
		SavedToLoadedServerID: savedToLoadedServerID,
		FinalStatePath:        finalStatePath,
		StateLoadError:        capturedStateErr,
		StateSizeMismatch:     capturedSizeMismatch,
		UserQuitNoSave:        userQuitNoSave,
		RelaunchRequest:       relaunchReq,
	}, nil
}

func statModAndSize(path string) (time.Time, int64) {
	fi, err := os.Stat(path)
	if err != nil {
		return time.Time{}, 0
	}
	return fi.ModTime(), fi.Size()
}

func saveStateIntoCustomDest(raCmd *RetroArchUDP, stateDir, romStem string, currentSlot int, destPath string) bool {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return false
	}
	slotPath := slotFilePath(stateDir, romStem, currentSlot)
	slotImg := slotPath + ".png"
	bakPath := slotPath + ".romm.save.tmp"
	bakImg := slotImg + ".romm.save.tmp"
	hadSlot := fileExists(slotPath)
	hadImg := fileExists(slotImg)

	if hadSlot {
		if err := CopyFileAtomicPreserveTime(slotPath, bakPath); err != nil {
			return false
		}
	}
	if hadImg {
		_ = CopyFileAtomicPreserveTime(slotImg, bakImg)
		// Remove old thumbnail before saving so a stale image is never copied into destPath+".png".
		_ = os.Remove(slotImg)
	}

	prevMod, prevSize := statModAndSize(slotPath)
	ok := raCmd.SaveStateAndWait(slotPath, prevMod, prevSize, 2500*time.Millisecond)
	if ok || (fileExists(slotPath) && (!hadSlot || statDiff(slotPath, prevMod, prevSize))) {
		ok = CopyFileAtomic(slotPath, destPath) == nil
		if fi, err := os.Stat(slotImg); err == nil && fi.Size() > 0 {
			_ = CopyFileAtomic(slotImg, destPath+".png")
		}
	}

	if hadSlot {
		_ = os.Rename(bakPath, slotPath)
	} else {
		_ = os.Remove(slotPath)
	}
	if hadImg {
		_ = os.Rename(bakImg, slotImg)
	} else {
		_ = os.Remove(slotImg)
	}
	return ok
}

func statDiff(path string, prevMod time.Time, prevSize int64) bool {
	m, sz := statModAndSize(path)
	return m.After(prevMod) || sz != prevSize
}

func loadStateFromCustomPath(raCmd *RetroArchUDP, stateDir, romStem string, currentSlot int, srcPath string) error {
	slotPath := slotFilePath(stateDir, romStem, currentSlot)
	slotImg := slotPath + ".png"
	bakPath := slotPath + ".romm.load.tmp"
	bakImg := slotImg + ".romm.load.tmp"
	hadSlot := fileExists(slotPath)
	hadImg := fileExists(slotImg)

	if hadSlot {
		if err := CopyFileAtomicPreserveTime(slotPath, bakPath); err != nil {
			return err
		}
	}
	if hadImg {
		_ = CopyFileAtomicPreserveTime(slotImg, bakImg)
	}

	err := CopyFileAtomic(srcPath, slotPath)
	if err == nil {
		if fileExists(srcPath + ".png") {
			_ = CopyFileAtomic(srcPath+".png", slotImg)
		}
		err = raCmd.LoadState()
		time.Sleep(350 * time.Millisecond)
	}

	if hadSlot {
		_ = os.Rename(bakPath, slotPath)
	} else {
		_ = os.Remove(slotPath)
	}
	if hadImg {
		_ = os.Rename(bakImg, slotImg)
	} else {
		_ = os.Remove(slotImg)
	}
	return err
}

func cleanupOrphanedTempStates(stateDir string) {
	entries, err := os.ReadDir(stateDir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-5 * time.Minute)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := strings.ToLower(e.Name())
		if !strings.Contains(name, ".state") {
			continue
		}
		if strings.HasSuffix(name, ".tmp") || strings.HasSuffix(name, ".romm.bak") {
			if fi, err := e.Info(); err == nil && fi.ModTime().Before(cutoff) {
				_ = os.Remove(filepath.Join(stateDir, e.Name()))
			}
		}
	}
}

func waitForExit(pid int, doneCh <-chan error, timeout time.Duration) error {
	select {
	case err := <-doneCh:
		return err
	case <-time.After(timeout):
		_ = syscall.Kill(pid, syscall.SIGTERM)
		select {
		case err := <-doneCh:
			return err
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(pid, syscall.SIGKILL)
			return <-doneCh
		}
	}
}

func drainTrigger(ch <-chan struct{}) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

func slotFilePath(stateDir, romStem string, slot int) string {
	if slot <= 0 {
		return filepath.Join(stateDir, romStem+".state")
	}
	return filepath.Join(stateDir, fmt.Sprintf("%s.state%d", romStem, slot))
}

func restoreAutoBackup(autoFile, autoBak string, hadAutoFile bool, autoImg, autoImgBak string, hadAutoImg bool) {
	if hadAutoFile {
		_ = os.Rename(autoBak, autoFile)
	} else {
		_ = os.Remove(autoFile)
	}
	if hadAutoImg {
		_ = os.Rename(autoImgBak, autoImg)
	} else {
		_ = os.Remove(autoImg)
	}
}

// SnapshotMatchingFiles captures {path -> FileSnapshot} for files in dir matching predicate.
func SnapshotMatchingFiles(dir string, match func(name string) bool) map[string]FileSnapshot {
	return emu.SnapshotMatchingFiles(dir, match)
}

// DiffSnapshots returns snapshots present in after that were created or changed relative to before.
func DiffSnapshots(before, after map[string]FileSnapshot) []FileSnapshot {
	return emu.DiffSnapshots(before, after)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func boolTo01(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func selectRetroArchBinary(core string) string {
	prof := platform.Detect()
	for _, c32 := range []string{"pcsx_rearmed32", "gpsp", "yabadabadoo", "desmume"} {
		if strings.Contains(core, c32) {
			if prof.RetroArch32Bin != "" && fileExists(prof.RetroArch32Bin) {
				return prof.RetroArch32Bin
			}
			if fileExists("/usr/bin/retroarch32") {
				return "/usr/bin/retroarch32"
			}
		}
	}
	if prof.RetroArchBin != "" && fileExists(prof.RetroArchBin) {
		return prof.RetroArchBin
	}
	for _, cand := range []string{"/usr/bin/retroarch", "/usr/local/bin/retroarch"} {
		if fileExists(cand) {
			return cand
		}
	}
	if p, err := exec.LookPath("retroarch"); err == nil {
		return p
	}
	return "/usr/bin/retroarch"
}

func detectHotkeys() hotkeyConfig {
	hk := hotkeyConfig{
		hotkeyBtn: "10",
		exitBtn:   "9",
		saveBtn:   "5",
		loadBtn:   "4",
	}
	joypadDirs := platform.Detect().JoypadDirs
	if len(joypadDirs) == 0 {
		joypadDirs = []string{"/tmp/joypads"}
	}
	var candidates []string
	hasDualSense := false
	if data, err := os.ReadFile("/proc/bus/input/devices"); err == nil {
		hasDualSense = strings.Contains(string(data), "Sony Interactive Entertainment DualSense Wireless Controller")
	}
	js0Name := detectJS0Name()
	for _, dir := range joypadDirs {
		if hasDualSense {
			candidates = append(candidates, filepath.Join(dir, "Sony Interactive Entertainment DualSense Wireless Controller.cfg"))
		}
		if js0Name != "" {
			candidates = append(candidates, filepath.Join(dir, js0Name+".cfg"))
		}
		candidates = append(candidates, filepath.Join(dir, "H700 Gamepad.cfg"))
	}

	for _, cfgPath := range candidates {
		if !fileExists(cfgPath) {
			continue
		}
		if v := readCfgValue(cfgPath, "input_enable_hotkey_btn"); v != "" && v != "nul" {
			hk.hotkeyBtn = v
		}
		if v := readCfgValue(cfgPath, "input_exit_emulator_btn"); v != "" && v != "nul" {
			hk.exitBtn = v
		}
		if v := readCfgValue(cfgPath, "input_save_state_btn"); v != "" && v != "nul" {
			hk.saveBtn = v
		}
		if v := readCfgValue(cfgPath, "input_load_state_btn"); v != "" && v != "nul" {
			hk.loadBtn = v
		}
		break
	}
	return hk
}

func detectJS0Name() string {
	data, err := os.ReadFile("/proc/bus/input/devices")
	if err != nil {
		return ""
	}
	var lastName string
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "N: Name=") {
			lastName = strings.Trim(strings.TrimPrefix(line, "N: Name="), `"`)
		} else if strings.Contains(line, "js0") && lastName != "" {
			return lastName
		}
	}
	return ""
}

func readCfgValue(path, key string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, key) {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		return strings.Trim(strings.TrimSpace(v), `"`)
	}
	return ""
}

func buildRetroArchAppendOverrides(saveStatesDir, platform string, slot int, autoLoad, autoSave bool, hk hotkeyConfig, inGameMenuEnabled bool) string {
	autoLoadStr := "false"
	if autoLoad {
		autoLoadStr = "true"
	}
	autoSaveStr := "false"
	if autoSave {
		autoSaveStr = "true"
	}
	menuToggle := hk.hotkeyBtn
	menuToggleKey := "f1"
	extraHotkeyGuards := ""
	if inGameMenuEnabled {
		// Prevent RetroArch from stealing M/F/F1 and from auto-writing .state.auto on Quit Game.
		// Also clear legacy hotkey buttons that can collide with L2/R2/face buttons.
		// RomM-Sync saves state explicitly on Save State and Save & Quit.
		menuToggle = "nul"
		menuToggleKey = "nul"
		autoSaveStr = "false"
		extraHotkeyGuards = "input_rewind_btn = \"nul\"\ninput_toggle_fast_forward_btn = \"nul\"\ninput_pause_toggle_btn = \"nul\"\ninput_fps_toggle_btn = \"nul\"\n"
	}
	stateDir := filepath.Join(saveStatesDir, platform)
	return fmt.Sprintf(`savestate_directory = "%s"
savestate_thumbnail_enable = "true"
savestate_file_compression = "false"
savestate_auto_load = "%s"
savestate_auto_save = "%s"
autosave_interval = "5"
state_slot = "%d"
network_cmd_enable = "true"
network_cmd_port = "55355"
input_player1_joypad_index = "0"
input_enable_hotkey_btn = "%s"
input_menu_toggle = "%s"
input_menu_toggle_btn = "%s"
input_exit_emulator_btn = "%s"
input_save_state_btn = "%s"
input_load_state_btn = "%s"
%sinput_menu_toggle_gamepad_combo = "0"
quit_on_close_content = "1"
menu_show_quit_retroarch = "true"
quick_menu_show_save_load_state = "true"
quick_menu_show_close_content = "true"
quick_menu_show_options = "true"
quick_menu_show_controls = "true"
quit_press_twice = "false"
`, stateDir, autoLoadStr, autoSaveStr, slot, hk.hotkeyBtn, menuToggleKey, menuToggle, hk.exitBtn, hk.saveBtn, hk.loadBtn, extraHotkeyGuards)
}

func mergeRetroArchConfig(path, overrides string) error {
	overrideKeys := map[string]bool{}
	for _, line := range strings.Split(overrides, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if k, _, ok := strings.Cut(trim, "="); ok {
			key := strings.TrimSpace(k)
			if key != "" {
				overrideKeys[key] = true
			}
		}
	}

	var kept []string
	if existing, err := os.ReadFile(path); err == nil {
		for _, line := range strings.Split(string(existing), "\n") {
			trim := strings.TrimSpace(line)
			if trim == "" {
				continue
			}
			if k, _, ok := strings.Cut(trim, "="); ok {
				key := strings.TrimSpace(k)
				if key == "false" || key == "true" || overrideKeys[key] {
					continue
				}
			}
			kept = append(kept, line)
		}
	}

	var b strings.Builder
	for _, line := range kept {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	if b.Len() > 0 {
		b.WriteByte('\n')
	}
	b.WriteString(overrides)
	if !strings.HasSuffix(overrides, "\n") {
		b.WriteByte('\n')
	}
	return WriteFileAtomic(path, []byte(b.String()), 0o644)
}

func shouldLogRetroArchLine(line string, verbose bool) bool {
	if verbose {
		for _, tok := range []string{"[Core]", "[Config]", "[Override]", "[State]", "[ERROR]", "[WARN]", "[libretro", "Savestate", "Savedata", "SRAM", "BIOS", "Content"} {
			if strings.Contains(line, tok) {
				return true
			}
		}
		return false
	}
	// Filter known noisy ROCKNIX RetroArch lines in Normal mode so logs stay readable.
	for _, noise := range []string{"[SoftFilter]", "Failed to load filter", "No fullscreen configure received", "Sink rate:", "Device stopped draining"} {
		if strings.Contains(line, noise) {
			return false
		}
	}
	for _, tok := range []string{"[Core]", "[Override]", "[State]", "[ERROR]", "[WARN]", "BIOS", "Savestate", "Savedata"} {
		if strings.Contains(line, tok) {
			return true
		}
	}
	return false
}

func isBIOSMismatchLine(line string) bool {
	lower := strings.ToLower(line)
	return strings.Contains(lower, "different version of the bios") || strings.Contains(lower, "bios mismatch")
}

func isStateLoadFailureLine(line string) bool {
	lower := strings.ToLower(line)
	return strings.Contains(lower, "failed to load state") || strings.Contains(lower, "does not support save states")
}

func parseLoadedStateBytes(line string) (int64, bool) {
	if !strings.Contains(line, "Loading state ") || !strings.Contains(line, " bytes") {
		return 0, false
	}
	return parseTrailingByteCount(line)
}

func parseCoreStateRAMBytes(line string) (int64, bool) {
	if !strings.Contains(line, `Saving state "RAM"`) || !strings.Contains(line, " bytes") {
		return 0, false
	}
	return parseTrailingByteCount(line)
}

func parseTrailingByteCount(line string) (int64, bool) {
	idx := strings.LastIndex(line, ",")
	if idx < 0 {
		return 0, false
	}
	rest := strings.TrimSpace(line[idx+1:])
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return 0, false
	}
	n, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

type fileMeta struct {
	mod  time.Time
	size int64
}

func snapshotFileMeta(dir string, match func(name string) bool) map[string]fileMeta {
	out := map[string]fileMeta{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !match(e.Name()) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if fi, err := e.Info(); err == nil && fi.Size() > 0 {
			out[p] = fileMeta{mod: fi.ModTime(), size: fi.Size()}
		}
	}
	return out
}

func canonicalStateSlotKey(fileName, romStem string) (string, bool) {
	low := strings.ToLower(fileName)
	if strings.HasSuffix(low, ".png") || strings.HasSuffix(low, ".tmp") || strings.HasSuffix(low, ".bak") {
		return "", false
	}
	if fileName == romStem+".state" {
		return "slot0", true
	}
	if fileName == romStem+".state.auto" {
		return "auto", true
	}
	pfx := romStem + ".state"
	if strings.HasPrefix(fileName, pfx) {
		suf := strings.TrimPrefix(fileName, pfx)
		if len(suf) == 1 && suf[0] >= '0' && suf[0] <= '9' {
			return "slot" + suf, true
		}
	}
	return "", false
}

func isBatterySaveFile(fileName, romStem string) bool {
	low := strings.ToLower(fileName)
	stemLow := strings.ToLower(romStem)
	for _, ext := range []string{".srm", ".sav", ".mcr", ".mcd", ".eep", ".fla", ".dsv"} {
		if low == stemLow+ext {
			return true
		}
	}
	return false
}

func startMidGameFileWatcher(
	ctx context.Context,
	paused *atomic.Bool,
	mu *sync.Mutex,
	knownStates map[string]fileMeta,
	knownSaves map[string]fileMeta,
	stateDir, saveDir, romStem, core string,
	ignoreAuto func() bool,
	onStateSaved func(slotKey, statePath, thumbPath, core string),
	onSaveChanged func(savePath, core string),
) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if paused.Load() {
				continue
			}
			if onStateSaved != nil && stateDir != "" {
				entries, err := os.ReadDir(stateDir)
				if err == nil {
					for _, e := range entries {
						if e.IsDir() {
							continue
						}
						sk, ok := canonicalStateSlotKey(e.Name(), romStem)
						if !ok {
							continue
						}
						if sk == "auto" && ignoreAuto != nil && ignoreAuto() {
							continue
						}
						p := filepath.Join(stateDir, e.Name())
						fi, err := e.Info()
						if err != nil || fi.Size() == 0 {
							continue
						}
						if time.Since(fi.ModTime()) < 600*time.Millisecond {
							continue
						}
						mu.Lock()
						prev, seen := knownStates[p]
						changed := !seen || fi.ModTime().After(prev.mod) || fi.Size() != prev.size
						if changed {
							knownStates[p] = fileMeta{mod: fi.ModTime(), size: fi.Size()}
						}
						mu.Unlock()
						if changed {
							thumb := ""
							if tfi, tErr := os.Stat(p + ".png"); tErr == nil && tfi.Size() > 0 {
								thumb = p + ".png"
							}
							go onStateSaved(sk, p, thumb, core)
						}
					}
				}
			}
			if onSaveChanged != nil && saveDir != "" {
				entries, err := os.ReadDir(saveDir)
				if err == nil {
					for _, e := range entries {
						if e.IsDir() || !isBatterySaveFile(e.Name(), romStem) {
							continue
						}
						p := filepath.Join(saveDir, e.Name())
						fi, err := e.Info()
						if err != nil || fi.Size() == 0 {
							continue
						}
						if time.Since(fi.ModTime()) < 800*time.Millisecond {
							continue
						}
						mu.Lock()
						prev, seen := knownSaves[p]
						changed := !seen || fi.ModTime().After(prev.mod) || fi.Size() != prev.size
						if changed {
							knownSaves[p] = fileMeta{mod: fi.ModTime(), size: fi.Size()}
						}
						mu.Unlock()
						if changed {
							go onSaveChanged(p, core)
						}
					}
				}
			}
		}
	}
}

func shortenLogReason(line string) string {
	s := strings.TrimSpace(line)
	for _, prefix := range []string{"[ERROR]", "[WARN]", "[libretro WARN]", "[libretro ERROR]", "[State]"} {
		s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
	}
	if len(s) > 120 {
		s = s[:117] + "..."
	}
	return s
}

func swapProcessKillData(val string) func() {
	const killPath = "/tmp/.process-kill-data"
	prev, err := os.ReadFile(killPath)
	hadPrev := err == nil
	_ = os.WriteFile(killPath, []byte(val), 0o644)
	return func() {
		if hadPrev {
			_ = os.WriteFile(killPath, prev, 0o644)
		} else {
			_ = os.Remove(killPath)
		}
	}
}

// CoreBIOSSpec describes a libretro core's BIOS vs built-in HLE option.
type CoreBIOSSpec = emu.CoreBIOSSpec

// LookupCoreBIOSSpec returns the HLE/Official BIOS core option metadata for a core.
func LookupCoreBIOSSpec(core string) (CoreBIOSSpec, bool) {
	return emu.LookupCoreBIOSSpec(core)
}

// CoreSupportsHLE returns true if the core supports toggling between built-in HLE and official BIOS.
func CoreSupportsHLE(core string) bool {
	return emu.CoreSupportsHLE(core)
}

// applyTemporaryBIOSMode temporarily switches a core between "hle" and "official" BIOS
// mode across both the per-core .opt file and retroarch-core-options.cfg, restoring exact
// original file contents on exit.
func applyTemporaryBIOSMode(core, mode string) func() {
	spec, ok := LookupCoreBIOSSpec(core)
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
	const raCfgDir = "/storage/.config/retroarch"
	optPath := filepath.Join(raCfgDir, "config", spec.CoreName, spec.CoreName+".opt")
	globalPath := filepath.Join(raCfgDir, "retroarch-core-options.cfg")
	r1 := applyTemporaryOptOverride(optPath, spec.OptionKey, targetVal)
	var r2 func()
	if _, err := os.Stat(globalPath); err == nil {
		r2 = applyTemporaryOptOverride(globalPath, spec.OptionKey, targetVal)
	}
	return func() {
		if r2 != nil {
			r2()
		}
		if r1 != nil {
			r1()
		}
	}
}

func applyTemporaryOptOverride(optPath, key, val string) func() {
	prev, err := os.ReadFile(optPath)
	hadPrev := err == nil
	if err := os.MkdirAll(filepath.Dir(optPath), 0o755); err != nil {
		return nil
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
	if err := os.WriteFile(optPath, []byte(updated), 0o644); err != nil {
		return nil
	}
	log.Printf("applyTemporaryOptOverride: %s %s=%q", filepath.Base(optPath), key, val)
	return func() {
		if hadPrev {
			_ = os.WriteFile(optPath, prev, 0o644)
		} else {
			_ = os.Remove(optPath)
		}
	}
}

// HasExactJoypadAutoconfig checks whether any .cfg in dirs declares input_device matching deviceName exactly.
func HasExactJoypadAutoconfig(dirs []string, deviceName string) bool {
	want := strings.ToLower(strings.TrimSpace(deviceName))
	if want == "" {
		return false
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".cfg") {
				continue
			}
			val := strings.ToLower(strings.TrimSpace(readCfgValue(filepath.Join(dir, e.Name()), "input_device")))
			if val != "" && val == want {
				return true
			}
		}
	}
	return false
}

func applyPlayer1Overrides(overrides string, p1Index int, useSDLJoypad bool) string {
	if p1Index < 0 {
		p1Index = 0
	}
	lines := strings.Split(overrides, "\n")
	out := make([]string, 0, len(lines)+4)
	sawIdx := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "input_player1_joypad_index") {
			out = append(out, fmt.Sprintf(`input_player1_joypad_index = "%d"`, p1Index))
			sawIdx = true
			continue
		}
		if useSDLJoypad && (strings.HasPrefix(trim, "input_joypad_driver") || strings.HasPrefix(trim, "input_autodetect_enable")) {
			continue
		}
		out = append(out, line)
	}
	if !sawIdx {
		out = append(out, fmt.Sprintf(`input_player1_joypad_index = "%d"`, p1Index))
	}
	if useSDLJoypad {
		out = append(out, `input_joypad_driver = "sdl2"`, `input_autodetect_enable = "true"`)
	}
	return strings.Join(out, "\n")
}

func resolveExplicitPlayer1Binds(sdlMapping string, autoconfigOK, overrideInGame bool, navMap map[string]string, swapAB bool) string {
	if strings.TrimSpace(sdlMapping) == "" {
		return ""
	}
	if overrideInGame {
		return BuildRetroArchPlayer1Binds(sdlMapping, navMap, swapAB)
	}
	if !autoconfigOK {
		// External controller lacks an exact udev autoconfig: emit standard SDL->udev mapping
		// without mixing UI NavMap bindings into in-game buttons.
		return BuildRetroArchPlayer1Binds(sdlMapping, nil, swapAB)
	}
	return ""
}

func applyPlayer1OverridesWithBinds(overrides string, p1Index int, explicitBinds string) string {
	if p1Index < 0 {
		p1Index = 0
	}
	base := applyPlayer1Overrides(overrides, p1Index, false)
	if strings.TrimSpace(explicitBinds) == "" {
		return base + "\ninput_joypad_driver = \"udev\"\ninput_autodetect_enable = \"true\"\n"
	}
	// Use udev so SDL Linux button indices (b0, b1, ...) match evdev 1:1, and disable
	// autoconfig override so our explicit player1 mapping is never clobbered.
	return base + "\ninput_joypad_driver = \"udev\"\ninput_autodetect_enable = \"false\"\n" + explicitBinds
}

// mergeRetroArchConfigCleanInput merges overrides into path while stripping stale
// input_joypad_driver / input_autodetect_enable / input_player1_* keys from prior sessions.
func mergeRetroArchConfigCleanInput(path, overrides string) error {
	if existing, err := os.ReadFile(path); err == nil {
		var kept []string
		for _, line := range strings.Split(string(existing), "\n") {
			trim := strings.TrimSpace(line)
			if k, _, ok := strings.Cut(trim, "="); ok {
				key := strings.TrimSpace(k)
				if key == "input_joypad_driver" || key == "input_autodetect_enable" ||
					(strings.HasPrefix(key, "input_player1_") && key != "input_player1_analog_dpad_mode") {
					continue
				}
			}
			kept = append(kept, line)
		}
		_ = os.WriteFile(path, []byte(strings.Join(kept, "\n")), 0o644)
	}
	return mergeRetroArchConfig(path, overrides)
}
