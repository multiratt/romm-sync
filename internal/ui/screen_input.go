package ui

import (
	"context"
	"fmt"
	"image/color"
	"strings"
	"time"

	"romm-sync/internal/config"
	"romm-sync/internal/rocknix"
	"romm-sync/internal/ui/gfx"
	"romm-sync/internal/ui/sdl2"
)

var inputTabNames = []string{"Profile", "Nav Map", "Hotkeys", "Game Menu"}

type inputNavSpec struct {
	key   string
	label string
}

var inputNavSpecs = []inputNavSpec{
	{"confirm", "Confirm (A)"},
	{"back", "Back (B)"},
	{"x", "Sync / X"},
	{"y", "Filter / Y"},
	{"l1", "L1 (Prev Tab)"},
	{"r1", "R1 (Next Tab)"},
	{"l2", "L2 Trigger"},
	{"r2", "R2 Trigger"},
	{"l3", "L3 Stick Click"},
	{"r3", "R3 Stick Click"},
	{"start", "Start"},
	{"select", "Select"},
	{"guide", "Guide / Menu"},
}

var inputHotkeySpecs = []inputNavSpec{
	{"open_menu", "RomM-Sync In-Game Menu"},
	{"save_state", "Quick Save State"},
	{"load_state", "Quick Load State"},
	{"fast_forward", "Toggle Fast Forward"},
	{"rewind", "Rewind"},
	{"screenshot", "Take Screenshot"},
	{"retroarch_menu", "Toggle RetroArch Menu"},
	{"save_and_quit", "Save & Quit Game"},
	{"exit_game", "Quit Game (No Save)"},
}

var customMenuLabels = map[string]string{
	"resume":         "Resume Game",
	"save_state":     "Save State",
	"load_state":     "Load State",
	"fast_forward":   "Fast Forward",
	"screenshot":     "Screenshot",
	"retroarch_menu": "RetroArch Settings",
	"save_and_quit":  "Save & Quit",
	"quit":           "Quit Game",
}

type inputScreenState struct {
	tab              int
	cursor           int
	scroll           int
	editingKey       string // active profile key being edited ("default" or controller name)
	capturingNavKey  string // non-empty when waiting for SDL button press
	capturingHotkey  bool
	captureCancel    context.CancelFunc
	captureLabel     string
	testingInput     bool
	lastTestText     string
	lastTestAt       time.Time
}

func (a *App) openInputControls() {
	names := a.connectedControllerNames()
	profKey := a.cfg.EffectiveProfileKey(names)
	a.inputUI = &inputScreenState{
		editingKey: profKey,
	}
	a.pushScreen(ScreenInputControls)
}

func (a *App) connectedControllerNames() []string {
	if a.display == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, n := range a.display.ControllerNames {
		s := strings.TrimSpace(n)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (a *App) editingInputProfile() (string, config.InputProfile) {
	if a.inputUI == nil {
		return "default", a.cfg.EffectiveInputProfile(a.connectedControllerNames())
	}
	key := strings.TrimSpace(a.inputUI.editingKey)
	if key == "" {
		key = "default"
	}
	if p, ok := a.cfg.InputProfiles[key]; ok {
		if key == "default" {
			return key, p.Normalized(a.cfg.ButtonLayout, a.cfg.CustomMenuKeycode)
		}
		return key, p.Normalized(a.cfg.ButtonLayout, 0)
	}
	if key == "default" {
		return key, a.cfg.EffectiveInputProfile(nil)
	}
	return key, config.DefaultInputProfile()
}

func (a *App) saveEditingInputProfile(key string, prof config.InputProfile) {
	a.cfg.SetInputProfile(key, prof)
	_ = a.cfg.Save()
	a.refreshInputLayout()
}

func (a *App) stopInputCaptures() {
	if a.inputUI == nil {
		return
	}
	if a.inputUI.captureCancel != nil {
		a.inputUI.captureCancel()
		a.inputUI.captureCancel = nil
	}
	a.inputUI.capturingHotkey = false
	a.inputUI.capturingNavKey = ""
	a.inputUI.testingInput = false
}

func (a *App) startCaptureHotkey(hkKey, label string) {
	s := a.inputUI
	if s == nil {
		return
	}
	a.stopInputCaptures()
	paths := rocknix.DiscoverGamepadEventPaths()
	if len(paths) == 0 {
		a.showToast("No input devices found", colDanger, 2*time.Second)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	s.capturingHotkey = true
	s.captureLabel = label
	s.captureCancel = cancel
	a.markDirty()

	go func(editKey string) {
		defer cancel()
		b, err := rocknix.CaptureBinding(ctx, paths)
		a.mu.Lock()
		still := a.inputUI != nil && a.inputUI.capturingHotkey
		if a.inputUI != nil {
			a.inputUI.capturingHotkey = false
			a.inputUI.captureCancel = nil
		}
		a.mu.Unlock()
		if !still {
			return
		}
		if err != nil {
			a.showToast("Bind cancelled / timed out", colMuted, 2*time.Second)
			a.markDirty()
			return
		}
		_, prof := a.editingInputProfile()
		if prof.Hotkeys == nil {
			prof.Hotkeys = map[string]config.InputBinding{}
		}
		prof.Hotkeys[hkKey] = config.InputBinding{Code: b.Code, Modifier: b.Modifier}
		a.saveEditingInputProfile(editKey, prof)
		a.showToast(label+": "+rocknix.HotkeyBindingLabel(b), colSuccess, 2*time.Second)
		a.markDirty()
	}(s.editingKey)
}

func (a *App) interceptInputControlsSDLEvent(ev sdl2.Event) bool {
	s := a.inputUI
	if s == nil {
		return false
	}
	if s.capturingNavKey != "" {
		if ev.Type == sdl2.KEYDOWN && ev.Sym == sdl2.K_ESCAPE {
			s.capturingNavKey = ""
			a.showToast("Cancelled", colMuted, 1*time.Second)
			return true
		}
		tok := ""
		if ev.Type == sdl2.CONTROLLERBUTTONDOWN {
			tok = SDLControllerButtonToken(ev.Button)
		} else if ev.Type == sdl2.JOYBUTTONDOWN && (a.display == nil || len(a.display.Controllers) == 0) {
			tok = RawJoyButtonToken(ev.Button)
		} else if ev.Type == sdl2.CONTROLLERAXISMOTION && ev.Value > 16000 {
			if ev.Axis == sdl2.CONTROLLER_AXIS_TRIGGERLEFT {
				tok = "l2"
			} else if ev.Axis == sdl2.CONTROLLER_AXIS_TRIGGERRIGHT {
				tok = "r2"
			}
		}
		if tok != "" {
			navKey := s.capturingNavKey
			s.capturingNavKey = ""
			editKey, prof := a.editingInputProfile()
			if prof.NavMap == nil {
				prof.NavMap = map[string]string{}
			}
			prof.NavMap[navKey] = tok
			a.saveEditingInputProfile(editKey, prof)
			a.showToast("Bound "+navKey+" -> "+TokenToLabel(tok), colSuccess, 2*time.Second)
			return true
		}
		return true
	}
	if s.testingInput {
		switch ev.Type {
		case sdl2.KEYDOWN:
			if ev.Sym == sdl2.K_ESCAPE || ev.Sym == sdl2.K_x || ev.Sym == sdl2.K_BACKSPACE {
				s.testingInput = false
				return true
			}
			s.lastTestText = fmt.Sprintf("Key sym=%d", ev.Sym)
			s.lastTestAt = time.Now()
			return true
		case sdl2.CONTROLLERBUTTONDOWN:
			tok := SDLControllerButtonToken(ev.Button)
			if tok == "b" && time.Since(s.lastTestAt) < 400*time.Millisecond && strings.Contains(s.lastTestText, "B / East") {
				s.testingInput = false
				return true
			}
			s.lastTestText = fmt.Sprintf("Controller btn=%d (%s)", ev.Button, TokenToLabel(tok))
			s.lastTestAt = time.Now()
			return true
		case sdl2.JOYBUTTONDOWN:
			tok := RawJoyButtonToken(ev.Button)
			if tok == "b" && time.Since(s.lastTestAt) < 400*time.Millisecond && strings.Contains(s.lastTestText, "B / East") {
				s.testingInput = false
				return true
			}
			s.lastTestText = fmt.Sprintf("Joystick btn=%d (%s)", ev.Button, TokenToLabel(tok))
			s.lastTestAt = time.Now()
			return true
		case sdl2.CONTROLLERAXISMOTION:
			if ev.Value > 16000 || ev.Value < -16000 {
				s.lastTestText = fmt.Sprintf("Axis=%d val=%d", ev.Axis, ev.Value)
				s.lastTestAt = time.Now()
			}
			return true
		}
		return true
	}
	return false
}

func (a *App) inputMenuItemCount(prof config.InputProfile) int {
	if a.inputUI == nil {
		return 0
	}
	switch a.inputUI.tab {
	case 0:
		return 5
	case 1:
		return len(inputNavSpecs)
	case 2:
		return len(inputHotkeySpecs)
	case 3:
		return len(config.AllCustomMenuItems)
	}
	return 0
}

func (a *App) orderedCustomMenuIDs(prof config.InputProfile) ([]string, map[string]bool) {
	enabled := map[string]bool{}
	var ordered []string
	for _, id := range prof.CustomMenuItems {
		enabled[id] = true
		ordered = append(ordered, id)
	}
	for _, id := range config.AllCustomMenuItems {
		if !enabled[id] {
			ordered = append(ordered, id)
		}
	}
	return ordered, enabled
}

func (a *App) handleInputControls(act Action) {
	s := a.inputUI
	if s == nil {
		a.popScreen()
		return
	}
	if s.capturingHotkey {
		if act == ActionBack {
			a.stopInputCaptures()
		}
		return
	}
	editKey, prof := a.editingInputProfile()
	n := a.inputMenuItemCount(prof)
	switch act {
	case ActionBack:
		a.stopInputCaptures()
		a.popScreen()
	case ActionL1:
		s.tab = (s.tab + len(inputTabNames) - 1) % len(inputTabNames)
		s.cursor = 0
		s.scroll = 0
	case ActionR1:
		s.tab = (s.tab + 1) % len(inputTabNames)
		s.cursor = 0
		s.scroll = 0
	case ActionUp:
		if s.cursor > 0 {
			s.cursor--
		}
	case ActionDown:
		if s.cursor < n-1 {
			s.cursor++
		}
	case ActionX:
		switch s.tab {
		case 1:
			spec := inputNavSpecs[s.cursor]
			delete(prof.NavMap, spec.key)
			a.saveEditingInputProfile(editKey, prof)
			a.showToast(spec.label+" reset to Auto", colMuted, 2*time.Second)
		case 2:
			spec := inputHotkeySpecs[s.cursor]
			delete(prof.Hotkeys, spec.key)
			a.saveEditingInputProfile(editKey, prof)
			a.showToast(spec.label+" cleared", colMuted, 2*time.Second)
		case 3:
			prof.CustomMenuItems = append([]string(nil), config.DefaultCustomMenuItems...)
			a.saveEditingInputProfile(editKey, prof)
			a.showToast("Game menu reset", colMuted, 2*time.Second)
		}
	case ActionLeft, ActionRight:
		if s.tab == 3 {
			ordered, enabled := a.orderedCustomMenuIDs(prof)
			if s.cursor >= 0 && s.cursor < len(ordered) {
				id := ordered[s.cursor]
				if enabled[id] {
					// Move among enabled items only.
					pos := -1
					for i, eid := range prof.CustomMenuItems {
						if eid == id {
							pos = i
							break
						}
					}
					if pos >= 0 {
						next := pos - 1
						if act == ActionRight {
							next = pos + 1
						}
						if next >= 0 && next < len(prof.CustomMenuItems) {
							prof.CustomMenuItems[pos], prof.CustomMenuItems[next] = prof.CustomMenuItems[next], prof.CustomMenuItems[pos]
							a.saveEditingInputProfile(editKey, prof)
							s.cursor = next
						}
					}
				}
			}
		}
	case ActionConfirm:
		switch s.tab {
		case 0:
			switch s.cursor {
			case 0: // cycle active/editing profile across default + connected controllers
				opts := append([]string{"default"}, a.connectedControllerNames()...)
				idx := 0
				for i, k := range opts {
					if k == editKey {
						idx = i
						break
					}
				}
				next := opts[(idx+1)%len(opts)]
				s.editingKey = next
				if next == "default" {
					a.cfg.ActiveInputProfile = ""
				} else {
					a.cfg.ActiveInputProfile = next
					if _, exists := a.cfg.InputProfiles[next]; !exists {
						a.cfg.SetInputProfile(next, config.DefaultInputProfile())
					}
				}
				_ = a.cfg.Save()
				a.refreshInputLayout()
			case 1: // cycle button layout
				switch prof.ButtonLayout {
				case "auto":
					prof.ButtonLayout = "nintendo"
				case "nintendo":
					prof.ButtonLayout = "xbox"
				default:
					prof.ButtonLayout = "auto"
				}
				a.saveEditingInputProfile(editKey, prof)
			case 2: // toggle auto-detect vs locked profile
				if a.cfg.ActiveInputProfile == "" {
					a.cfg.ActiveInputProfile = editKey
				} else {
					a.cfg.ActiveInputProfile = ""
				}
				_ = a.cfg.Save()
				a.refreshInputLayout()
			case 3: // live Test Input overlay
				s.testingInput = true
				s.lastTestText = "Press any button (B twice / Esc to exit)"
				s.lastTestAt = time.Now()
			case 4: // reset profile
				a.saveEditingInputProfile(editKey, config.DefaultInputProfile())
				a.showToast("Profile reset to defaults", colSuccess, 2*time.Second)
			}
		case 1:
			spec := inputNavSpecs[s.cursor]
			s.capturingNavKey = spec.key
			s.captureLabel = spec.label
		case 2:
			spec := inputHotkeySpecs[s.cursor]
			a.startCaptureHotkey(spec.key, spec.label)
		case 3:
			ordered, enabled := a.orderedCustomMenuIDs(prof)
			if s.cursor >= 0 && s.cursor < len(ordered) {
				id := ordered[s.cursor]
				if id == "resume" {
					a.showToast("Resume Game is always enabled", colMuted, 2*time.Second)
					return
				}
				if enabled[id] {
					var kept []string
					for _, eid := range prof.CustomMenuItems {
						if eid != id {
							kept = append(kept, eid)
						}
					}
					prof.CustomMenuItems = kept
				} else {
					prof.CustomMenuItems = append(prof.CustomMenuItems, id)
				}
				a.saveEditingInputProfile(editKey, prof)
			}
		}
	}
}

func (a *App) renderInputControls(c *gfx.Canvas) {
	s := a.inputUI
	if s == nil {
		return
	}
	editKey, prof := a.editingInputProfile()
	a.drawHeader("Input & Controls")

	// Tab strip
	tw := (c.W - 32) / len(inputTabNames)
	for i, name := range inputTabNames {
		tx := 16 + i*tw
		bg := colCard
		fg := colMuted
		if i == s.tab {
			bg = colAccent
			fg = color.RGBA{10, 14, 24, 255}
		}
		c.FillRoundRect(tx, 54, tw-6, 28, 6, bg)
		nw := a.fonts.MeasureWidth(name, 11.5, true)
		c.DrawText(tx+(tw-6-nw)/2, 73, name, 11.5, true, fg)
	}

	type row struct {
		label string
		val   string
		col   color.RGBA
	}
	var rows []row
	switch s.tab {
	case 0:
		ctrlText := "None (Handheld Built-in)"
		if ns := a.connectedControllerNames(); len(ns) > 0 {
			ctrlText = ns[0]
			if len(ns) > 1 {
				ctrlText = fmt.Sprintf("%s (+%d)", ns[0], len(ns)-1)
			}
		}
		modeText := "Auto-Match"
		if a.cfg.ActiveInputProfile != "" {
			modeText = "Locked"
		}
		rows = []row{
			{"Active Profile", editKey, colAccent},
			{"Button Layout", strings.ToUpper(prof.ButtonLayout), colText},
			{"Profile Selection (" + ctrlText + ")", modeText, colText},
			{"Test Input", "Live Readout", colSuccess},
			{"Reset Profile Defaults", "Reset", colWarn},
		}
	case 1:
		for _, spec := range inputNavSpecs {
			rows = append(rows, row{spec.label, TokenToLabel(prof.NavMap[spec.key]), colText})
		}
	case 2:
		for _, spec := range inputHotkeySpecs {
			b := prof.Hotkeys[spec.key]
			rows = append(rows, row{spec.label, rocknix.HotkeyBindingLabel(rocknix.HotkeyBinding{Code: b.Code, Modifier: b.Modifier}), colAccent})
		}
	case 3:
		ordered, enabled := a.orderedCustomMenuIDs(prof)
		for _, id := range ordered {
			lbl := customMenuLabels[id]
			if lbl == "" {
				lbl = id
			}
			val := "OFF"
			col := colMuted
			if enabled[id] {
				val = "ON"
				col = colSuccess
			}
			if id == "resume" {
				val = "LOCKED"
				col = colAccent
			}
			rows = append(rows, row{lbl, val, col})
		}
	}

	listTop := 92
	rowH := 38
	visible := maxInt(4, (c.H-listTop-44)/(rowH+5))
	if s.cursor < s.scroll {
		s.scroll = s.cursor
	}
	if s.cursor >= s.scroll+visible {
		s.scroll = s.cursor - visible + 1
	}
	end := minInt(len(rows), s.scroll+visible)
	for i := s.scroll; i < end; i++ {
		y := listTop + (i-s.scroll)*(rowH+5)
		sel := i == s.cursor
		bg := colCard
		if sel {
			bg = colCardSel
		}
		c.FillRoundRect(16, y, c.W-32, rowH, 7, bg)
		if sel {
			c.StrokeRoundRect(16, y, c.W-32, rowH, 7, colAccent)
		}
		c.DrawTextClipped(28, y+24, c.W-240, rows[i].label, 12.5, true, colText)
		vw := a.fonts.MeasureWidth(rows[i].val, 11.5, true)
		maxVW := minInt(vw, 190)
		c.DrawTextClipped(c.W-28-maxVW, y+24, maxVW, rows[i].val, 11.5, true, rows[i].col)
	}

	if s.capturingHotkey || s.capturingNavKey != "" || s.testingInput {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(460, c.W-48)
		mh := 148
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, colAccent)
		switch {
		case s.testingInput:
			c.DrawText(mx+20, my+32, "Test Input (Live)", 16, true, colAccent)
			c.DrawTextClipped(mx+20, my+78, mw-40, s.lastTestText, 13.5, true, colSuccess)
			c.DrawText(mx+20, my+122, "Press B twice or Esc to exit", 11, false, colMuted)
		case s.capturingHotkey:
			c.DrawText(mx+20, my+32, "Bind Hotkey: "+s.captureLabel, 15, true, colAccent)
			c.DrawWrappedText(mx+20, my+58, mw-40, 2, "Press one button, OR hold a modifier (e.g. Select) and press a second button for a combo.", 11.5, false, colText)
			c.DrawText(mx+20, my+122, "Volume / Power keys ignored · waits 10s", 11, false, colMuted)
		default:
			c.DrawText(mx+20, my+32, "Bind UI Button: "+s.captureLabel, 15, true, colAccent)
			c.DrawText(mx+20, my+78, "Press the button you want to assign...", 12.5, false, colText)
			c.DrawText(mx+20, my+122, "Esc to cancel", 11, false, colMuted)
		}
	}

	legend := "L1/R1: Tab  A: Select/Bind  X: Reset  B: Back"
	if s.tab == 3 {
		legend = "L1/R1: Tab  A: Toggle  Left/Right: Reorder  X: Reset  B: Back"
	}
	a.drawFooter(legend)
}
