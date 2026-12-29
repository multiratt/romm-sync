package rocknix

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	evKey uint16 = 1

	// Special keyboard / function / home keys used by ROCKNIX InputPlumber & handheld drivers
	keyF1        uint16 = 59  // InputPlumber F button on RG353V/VS/P/PS/M, RG ARC, RG DS, RGB20 Pro
	keyHome      uint16 = 102 // Home key on various handhelds
	keyMenu      uint16 = 139 // Dedicated Menu key
	keyProg1     uint16 = 148 // Armoury Crate / QuickAccess Prog1
	keyHomepage  uint16 = 172 // Android/Linux Homepage / Home button
	keyF15       uint16 = 185 // InputPlumber QuickAccess / Guide range start
	keyF24       uint16 = 194 // InputPlumber QuickAccess / Guide range end
	keyProg3     uint16 = 202 // Flow / Armoury Crate Prog3
	keyAppSelect uint16 = 580 // App Select / Menu key

	// Raw gamepad / adc-keys special buttons
	btnExtra   uint16 = 276
	btnForward uint16 = 277
	btnBack    uint16 = 278 // Raw F / Back button on adc-keys-home (RG353, RG ARC, Retroid, Odin)
	btnTask    uint16 = 279

	// Standard gamepad buttons for dedicated Guide/M and universal combos
	btnSouth  uint16 = 304
	btnEast   uint16 = 305
	btnNorth  uint16 = 307 // X on Nintendo/H700 layout
	btnWest   uint16 = 308
	btnTL     uint16 = 310
	btnTR     uint16 = 311
	btnTL2    uint16 = 312
	btnTR2    uint16 = 313
	btnSelect uint16 = 314
	btnStart  uint16 = 315
	btnMode   uint16 = 316 // Dedicated M / Guide / Menu / PS / Xbox button
	btnThumbL uint16 = 317 // L3
	btnThumbR uint16 = 318 // R3

	// Volume / Power keys to ignore during CaptureSpecialKey
	keyMute       uint16 = 113
	keyVolumeDown uint16 = 114
	keyVolumeUp   uint16 = 115
	keyPower      uint16 = 116

	btnDPadUp    uint16 = 544
	btnDPadDown  uint16 = 545
	btnDPadLeft  uint16 = 546
	btnDPadRight uint16 = 547

	inputEventSize64 = 24
	inputEventSize32 = 16

	selectAliasWindow = 40 * time.Millisecond
	modeDeferDelay    = 35 * time.Millisecond
	triggerDebounce   = 450 * time.Millisecond
)

type evdevEvent struct {
	Type  uint16
	Code  uint16
	Value int32
}

// DecodeInputEvent24 decodes a 64-bit Linux struct input_event (24 bytes).
func DecodeInputEvent24(b []byte) (evdevEvent, bool) {
	if len(b) < inputEventSize64 {
		return evdevEvent{}, false
	}
	return evdevEvent{
		Type:  binary.LittleEndian.Uint16(b[16:18]),
		Code:  binary.LittleEndian.Uint16(b[18:20]),
		Value: int32(binary.LittleEndian.Uint32(b[20:24])),
	}, true
}

// DecodeInputEvent16 decodes a 32-bit Linux struct input_event (16 bytes, e.g. ARMv7).
func DecodeInputEvent16(b []byte) (evdevEvent, bool) {
	if len(b) < inputEventSize32 {
		return evdevEvent{}, false
	}
	return evdevEvent{
		Type:  binary.LittleEndian.Uint16(b[8:10]),
		Code:  binary.LittleEndian.Uint16(b[10:12]),
		Value: int32(binary.LittleEndian.Uint32(b[12:16])),
	}, true
}

func isSpecialMenuKey(code uint16) bool {
	if code >= keyF15 && code <= keyF24 {
		return true
	}
	switch code {
	case keyF1, keyHome, keyMenu, keyProg1, keyHomepage, keyProg3, keyAppSelect,
		btnExtra, btnForward, btnBack, btnTask:
		return true
	}
	return false
}

// KeyCodeName returns a human-readable label for an evdev keycode.
func KeyCodeName(code uint16) string {
	switch code {
	case 0:
		return "Auto"
	case keyF1:
		return "F1 / F"
	case keyHome:
		return "Home"
	case keyMenu:
		return "Menu"
	case keyProg1:
		return "Prog1"
	case keyHomepage:
		return "Homepage"
	case keyProg3:
		return "Prog3"
	case keyAppSelect:
		return "AppSelect"
	case btnExtra:
		return "BTN_EXTRA"
	case btnForward:
		return "BTN_FORWARD"
	case btnBack:
		return "F / BACK"
	case btnTask:
		return "BTN_TASK"
	case btnMode:
		return "M / Guide"
	case btnSouth:
		return "South (A/B)"
	case btnEast:
		return "East (B/A)"
	case btnNorth:
		return "North (X/Y)"
	case btnWest:
		return "West (Y/X)"
	case btnTL:
		return "L1"
	case btnTR:
		return "R1"
	case btnTL2:
		return "L2"
	case btnTR2:
		return "R2"
	case btnSelect:
		return "Select"
	case btnStart:
		return "Start"
	case btnThumbL:
		return "L3"
	case btnThumbR:
		return "R3"
	case btnDPadUp:
		return "D-Pad Up"
	case btnDPadDown:
		return "D-Pad Down"
	case btnDPadLeft:
		return "D-Pad Left"
	case btnDPadRight:
		return "D-Pad Right"
	default:
		if code >= keyF15 && code <= keyF24 {
			return fmt.Sprintf("F%d", 15+int(code-keyF15))
		}
		return fmt.Sprintf("Code %d", code)
	}
}

// DetectMenuButtonLabel returns the friendly special button name for the current device model.
func DetectMenuButtonLabel(customCode uint16) string {
	data, _ := os.ReadFile("/sys/firmware/devicetree/base/model")
	model := strings.TrimSpace(strings.TrimRight(string(data), "\x00\r\n"))
	return MenuButtonLabelForModel(model, customCode)
}

func MenuButtonLabelForModel(model string, customCode uint16) string {
	if customCode > 0 {
		return KeyCodeName(customCode)
	}
	ml := strings.ToLower(model)
	switch {
	case strings.Contains(ml, "rg353") || strings.Contains(ml, "rg arc") || strings.Contains(ml, "rgb20 pro"):
		return "F"
	case strings.Contains(ml, "rg35xx") || strings.Contains(ml, "rg40xx") || strings.Contains(ml, "rg28xx") || strings.Contains(ml, "cubexx") || strings.Contains(ml, "h700"):
		return "M"
	default:
		return "Menu"
	}
}

// DiscoverGamepadEventPaths parses /proc/bus/input/devices and returns /dev/input/eventN
// paths for all gamepads and special-button/virtual-keyboard devices across ROCKNIX aarch64
// handhelds (RG353V, RG35XX SP, RG ARC, Powkiddy, Retroid, AYN, InputPlumber, USB, BT).
func DiscoverGamepadEventPaths() []string {
	data, err := os.ReadFile("/proc/bus/input/devices")
	if err != nil {
		return nil
	}
	return ParseGamepadEventPaths(string(data))
}

func ParseGamepadEventPaths(procDevices string) []string {
	var paths []string
	var name string
	var handlers string
	seen := map[string]bool{}

	flush := func() {
		if handlers == "" {
			name = ""
			handlers = ""
			return
		}
		nl := strings.ToLower(name)
		hl := strings.ToLower(handlers)

		excluded := strings.Contains(nl, "pwrkey") ||
			strings.Contains(nl, "power") ||
			strings.Contains(nl, "pek") ||
			strings.Contains(nl, "gpio-keys-vol") ||
			strings.Contains(nl, "volume") ||
			strings.Contains(nl, "touchscreen") ||
			strings.Contains(nl, "touchpad") ||
			strings.Contains(nl, "headphone") ||
			strings.Contains(nl, "headset") ||
			strings.Contains(nl, "vibrator") ||
			strings.Contains(nl, "motion sensor") ||
			strings.Contains(nl, "accel") ||
			strings.Contains(nl, "gyro") ||
			strings.Contains(nl, "mouse")

		if !excluded {
			isPad := strings.Contains(hl, "js") ||
				strings.Contains(nl, "gamepad") ||
				strings.Contains(nl, "controller") ||
				strings.Contains(nl, "joypad") ||
				strings.Contains(nl, "dualsense") ||
				strings.Contains(nl, "xbox") ||
				strings.Contains(nl, "h700") ||
				strings.Contains(nl, "anbernic") ||
				strings.Contains(nl, "powkiddy") ||
				strings.Contains(nl, "retroid") ||
				strings.Contains(nl, "ayn") ||
				strings.Contains(nl, "trimui") ||
				strings.Contains(nl, "miyoo") ||
				strings.Contains(nl, "odin") ||
				strings.Contains(nl, "inputplumber") ||
				strings.Contains(nl, "adc-keys-home") ||
				strings.Contains(nl, "adc-keys") ||
				strings.Contains(nl, "gpio-keys-control") ||
				strings.Contains(nl, "gpio-keys")
			if isPad {
				for _, tok := range strings.Fields(handlers) {
					if strings.HasPrefix(tok, "event") {
						p := "/dev/input/" + tok
						if !seen[p] {
							seen[p] = true
							paths = append(paths, p)
						}
					}
				}
			}
		}
		name = ""
		handlers = ""
	}

	sc := bufio.NewScanner(strings.NewReader(procDevices))
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "N: Name=") {
			name = strings.Trim(strings.TrimPrefix(line, "N: Name="), `"`)
		} else if strings.HasPrefix(line, "H: Handlers=") {
			handlers = strings.TrimPrefix(line, "H: Handlers=")
		}
	}
	flush()
	return paths
}

type menuTriggerState struct {
	customCode     uint16
	deferMode      bool
	selectHeld     bool
	thumbLHeld     bool
	thumbRHeld     bool
	lastSelectDown time.Time
	pendingMode    bool
	pendingModeAt  time.Time
	lastFire       time.Time
}

func (s *menuTriggerState) feed(ev evdevEvent, now time.Time) bool {
	if ev.Type != evKey {
		return false
	}

	// Track held modifier/combo buttons
	switch ev.Code {
	case btnSelect:
		s.selectHeld = ev.Value != 0
		if ev.Value != 0 {
			s.lastSelectDown = now
			// Cancel any BTN_MODE emitted as a Select alias by InputPlumber (RG353V/ARC/Powkiddy)
			s.pendingMode = false
		}
		return false
	case btnThumbL:
		s.thumbLHeld = ev.Value != 0
		if ev.Value == 1 && s.thumbRHeld {
			return s.fireDebounced(now)
		}
		return false
	case btnThumbR:
		s.thumbRHeld = ev.Value != 0
		if ev.Value == 1 && s.thumbLHeld {
			return s.fireDebounced(now)
		}
		return false
	}

	if ev.Value != 1 {
		return false
	}

	// Custom user-bound keycode
	if s.customCode != 0 && ev.Code == s.customCode {
		return s.fireDebounced(now)
	}

	// Dedicated single-press special keys (F / Home / Menu / QuickAccess / BTN_BACK / etc.)
	if isSpecialMenuKey(ev.Code) {
		return s.fireDebounced(now)
	}

	// Select + X universal fallback combo
	if ev.Code == btnNorth && s.selectHeld {
		return s.fireDebounced(now)
	}

	// BTN_MODE (M / Guide / PS / Xbox) with Select-alias guard
	if ev.Code == btnMode {
		if s.selectHeld || (!s.lastSelectDown.IsZero() && now.Sub(s.lastSelectDown) < selectAliasWindow) {
			return false
		}
		if s.deferMode {
			s.pendingMode = true
			s.pendingModeAt = now
			return false
		}
		return s.fireDebounced(now)
	}

	return false
}

func (s *menuTriggerState) flushPendingMode(now time.Time) bool {
	if !s.pendingMode {
		return false
	}
	if s.selectHeld || (!s.lastSelectDown.IsZero() && now.Sub(s.lastSelectDown) < selectAliasWindow) {
		s.pendingMode = false
		return false
	}
	if now.Sub(s.pendingModeAt) >= modeDeferDelay {
		s.pendingMode = false
		return s.fireDebounced(now)
	}
	return false
}

func (s *menuTriggerState) fireDebounced(now time.Time) bool {
	if !s.lastFire.IsZero() && now.Sub(s.lastFire) < triggerDebounce {
		return false
	}
	s.lastFire = now
	s.pendingMode = false
	return true
}

// WatchMenuTrigger monitors gamepad & special-key evdev nodes with auto detection.
func WatchMenuTrigger(ctx context.Context, paths []string, paused *atomic.Bool, triggerCh chan<- struct{}) {
	WatchMenuTriggerWithCustom(ctx, paths, paused, 0, triggerCh)
}

// WatchMenuTriggerWithCustom monitors all gamepad and special-key evdev nodes for any
// built-in special menu button (F / M / Home / Menu / Guide / BTN_BACK / QuickAccess),
// optional custom keycode, or universal combos (Select+X, L3+R3).
func WatchMenuTriggerWithCustom(ctx context.Context, paths []string, paused *atomic.Bool, customKeycode uint16, triggerCh chan<- struct{}) {
	if len(paths) == 0 {
		return
	}
	var mu sync.Mutex
	state := menuTriggerState{
		customCode: customKeycode,
		deferMode:  true,
	}
	var files []*os.File
	var wg sync.WaitGroup

	emit := func() {
		select {
		case triggerCh <- struct{}{}:
		default:
		}
	}

	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		files = append(files, f)
		wg.Add(1)
		go func(dev *os.File) {
			defer wg.Done()
			var buf [inputEventSize]byte
			for {
				if _, err := io.ReadFull(dev, buf[:]); err != nil {
					return
				}
				if ctx.Err() != nil {
					return
				}
				ev, ok := decodeInputEvent(buf[:])
				if !ok {
					continue
				}
				if paused != nil && paused.Load() {
					// Keep modifier states accurate even while overlay is open.
					mu.Lock()
					if ev.Type == evKey {
						switch ev.Code {
						case btnSelect:
							state.selectHeld = ev.Value != 0
							if ev.Value != 0 {
								state.lastSelectDown = time.Now()
								state.pendingMode = false
							}
						case btnThumbL:
							state.thumbLHeld = ev.Value != 0
						case btnThumbR:
							state.thumbRHeld = ev.Value != 0
						}
					}
					mu.Unlock()
					continue
				}
				now := time.Now()
				mu.Lock()
				fire := state.feed(ev, now)
				scheduleTimer := state.pendingMode && ev.Type == evKey && ev.Code == btnMode && ev.Value == 1
				mu.Unlock()
				if fire {
					emit()
				} else if scheduleTimer {
					time.AfterFunc(modeDeferDelay+5*time.Millisecond, func() {
						if ctx.Err() != nil || (paused != nil && paused.Load()) {
							return
						}
						mu.Lock()
						shouldFire := state.flushPendingMode(time.Now())
						mu.Unlock()
						if shouldFire {
							emit()
						}
					})
				}
			}
		}(f)
	}

	go func() {
		<-ctx.Done()
		for _, f := range files {
			_ = f.Close()
		}
		wg.Wait()
	}()
}

func isIgnoredForCapture(code uint16) bool {
	switch code {
	case btnSouth, btnEast, btnNorth, btnWest,
		btnTL, btnTR, btnTL2, btnTR2,
		btnSelect, btnStart,
		btnDPadUp, btnDPadDown, btnDPadLeft, btnDPadRight,
		keyMute, keyVolumeDown, keyVolumeUp, keyPower:
		return true
	}
	return false
}

// CaptureSpecialKey waits for the first non-directional/non-face key press across
// all discovered evdev paths (used by the Settings "Learn Menu Button" dialog).
func CaptureSpecialKey(ctx context.Context, paths []string) (uint16, error) {
	if len(paths) == 0 {
		return 0, errors.New("no input devices found")
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()

	resCh := make(chan uint16, 1)
	var files []*os.File
	var wg sync.WaitGroup

	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		files = append(files, f)
		wg.Add(1)
		go func(dev *os.File) {
			defer wg.Done()
			var buf [inputEventSize]byte
			for {
				if _, err := io.ReadFull(dev, buf[:]); err != nil {
					return
				}
				if cctx.Err() != nil {
					return
				}
				ev, ok := decodeInputEvent(buf[:])
				if !ok || ev.Type != evKey || ev.Value != 1 {
					continue
				}
				if isIgnoredForCapture(ev.Code) {
					continue
				}
				select {
				case resCh <- ev.Code:
					cancel()
				default:
				}
				return
			}
		}(f)
	}

	if len(files) == 0 {
		return 0, errors.New("could not open any input device")
	}

	closeAll := func() {
		for _, f := range files {
			_ = f.Close()
		}
		wg.Wait()
	}

	select {
	case code := <-resCh:
		cancel()
		closeAll()
		return code, nil
	case <-ctx.Done():
		cancel()
		closeAll()
		return 0, ctx.Err()
	}
}

// HotkeyBinding represents an evdev single keycode or modifier+keycode combo.
type HotkeyBinding struct {
	Code     uint16
	Modifier uint16
}

func HotkeyBindingLabel(b HotkeyBinding) string {
	if b.Code == 0 {
		return "Auto / Off"
	}
	if b.Modifier != 0 {
		return KeyCodeName(b.Modifier) + " + " + KeyCodeName(b.Code)
	}
	return KeyCodeName(b.Code)
}

type hotkeyWatcherState struct {
	bindings map[string]HotkeyBinding
	held     map[uint16]bool
	lastFire map[string]time.Time
}

func newHotkeyWatcherState(bindings map[string]HotkeyBinding) *hotkeyWatcherState {
	cp := make(map[string]HotkeyBinding, len(bindings))
	for k, v := range bindings {
		if v.Code != 0 && k != "open_menu" && k != "hotkey_enable" {
			cp[k] = v
		}
	}
	return &hotkeyWatcherState{
		bindings: cp,
		held:     map[uint16]bool{},
		lastFire: map[string]time.Time{},
	}
}

func (s *hotkeyWatcherState) feed(ev evdevEvent, now time.Time) string {
	if ev.Type != evKey || len(s.bindings) == 0 {
		return ""
	}
	if ev.Value == 0 {
		delete(s.held, ev.Code)
		return ""
	}
	if ev.Value == 2 {
		return ""
	}
	// ev.Value == 1 (key down)
	s.held[ev.Code] = true
	// Check combos first so Mod+Btn wins over a bare Btn binding.
	for action, b := range s.bindings {
		if b.Modifier != 0 && ev.Code == b.Code && s.held[b.Modifier] {
			if now.Sub(s.lastFire[action]) >= triggerDebounce {
				s.lastFire[action] = now
				return action
			}
			return ""
		}
	}
	for action, b := range s.bindings {
		if b.Modifier == 0 && ev.Code == b.Code {
			if now.Sub(s.lastFire[action]) >= triggerDebounce {
				s.lastFire[action] = now
				return action
			}
		}
	}
	return ""
}

// WatchHotkeys watches evdev devices for both the in-game menu trigger and custom single-key/combo hotkeys.
func WatchHotkeys(ctx context.Context, paths []string, paused *atomic.Bool, customMenuCode uint16, bindings map[string]HotkeyBinding, menuCh chan<- struct{}, hotkeyCh chan<- string) {
	WatchMenuTriggerWithCustom(ctx, paths, paused, customMenuCode, menuCh)
	if hotkeyCh == nil || len(paths) == 0 {
		return
	}
	st := newHotkeyWatcherState(bindings)
	if len(st.bindings) == 0 {
		return
	}
	var mu sync.Mutex
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		go func(dev *os.File) {
			defer dev.Close()
			go func() {
				<-ctx.Done()
				_ = dev.Close()
			}()
			var buf [inputEventSize]byte
			for {
				if _, err := io.ReadFull(dev, buf[:]); err != nil {
					return
				}
				if ctx.Err() != nil {
					return
				}
				if paused != nil && paused.Load() {
					continue
				}
				ev, ok := decodeInputEvent(buf[:])
				if !ok {
					continue
				}
				mu.Lock()
				action := st.feed(ev, time.Now())
				mu.Unlock()
				if action != "" {
					select {
					case hotkeyCh <- action:
					default:
					}
				}
			}
		}(f)
	}
}

// CaptureBinding listens on evdev devices and returns either a single key/button
// (pressed and released alone) or a Modifier+Code combo (first button held while pressing second).
func CaptureBinding(ctx context.Context, paths []string) (HotkeyBinding, error) {
	if len(paths) == 0 {
		return HotkeyBinding{}, errors.New("no input devices found")
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()

	resCh := make(chan HotkeyBinding, 1)
	var mu sync.Mutex
	var firstDown uint16
	held := map[uint16]bool{}
	var files []*os.File
	var wg sync.WaitGroup

	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		files = append(files, f)
		wg.Add(1)
		go func(dev *os.File) {
			defer wg.Done()
			var buf [inputEventSize]byte
			for {
				if _, err := io.ReadFull(dev, buf[:]); err != nil {
					return
				}
				if cctx.Err() != nil {
					return
				}
				ev, ok := decodeInputEvent(buf[:])
				if !ok || ev.Type != evKey || ev.Value == 2 || isIgnoredForCapture(ev.Code) {
					continue
				}
				mu.Lock()
				if ev.Value == 1 {
					held[ev.Code] = true
					if firstDown == 0 {
						firstDown = ev.Code
					} else if ev.Code != firstDown && held[firstDown] {
						b := HotkeyBinding{Modifier: firstDown, Code: ev.Code}
						mu.Unlock()
						select {
						case resCh <- b:
						default:
						}
						cancel()
						return
					}
				} else if ev.Value == 0 {
					delete(held, ev.Code)
					if firstDown != 0 && ev.Code == firstDown {
						b := HotkeyBinding{Code: firstDown}
						mu.Unlock()
						select {
						case resCh <- b:
						default:
						}
						cancel()
						return
					}
				}
				mu.Unlock()
			}
		}(f)
	}
	if len(files) == 0 {
		return HotkeyBinding{}, errors.New("could not open any input device")
	}
	go func() {
		<-cctx.Done()
		for _, f := range files {
			_ = f.Close()
		}
	}()
	select {
	case b := <-resCh:
		cancel()
		wg.Wait()
		return b, nil
	case <-ctx.Done():
		cancel()
		wg.Wait()
		return HotkeyBinding{}, ctx.Err()
	}
}
