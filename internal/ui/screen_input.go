package ui

import (
	"context"
	"fmt"
	"image/color"
	"log"
	"strconv"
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

func navLabelForKey(k string) string {
	for _, s := range inputNavSpecs {
		if s.key == k {
			return s.label
		}
	}
	return k
}

func hotkeyLabelForKey(k string) string {
	for _, s := range inputHotkeySpecs {
		if s.key == k {
			return s.label
		}
	}
	return k
}

type inputScreenState struct {
	tab              int
	cursor           int
	scroll           int
	editingKey       string
	draft            config.InputProfile
	draftP1Mode      string
	draftActiveMode  string
	dirty            bool
	confirmExitModal bool
	exitCursor       int
	capturingNavKey  string
	capturingHotkey  bool
	captureCancel    context.CancelFunc
	captureLabel     string
	testingInput     bool
	lastTestText     string
	lastTestAt       time.Time
}

func cloneInputProfile(p config.InputProfile) config.InputProfile {
	out := config.InputProfile{
		ButtonLayout:           p.ButtonLayout,
		OverrideInGameControls: p.OverrideInGameControls,
		NavMap:                 make(map[string]string, len(p.NavMap)),
		Hotkeys:                make(map[string]config.InputBinding, len(p.Hotkeys)),
		CustomMenuItems:        append([]string(nil), p.CustomMenuItems...),
	}
	for k, v := range p.NavMap {
		out.NavMap[k] = v
	}
	for k, v := range p.Hotkeys {
		out.Hotkeys[k] = v
	}
	return out
}

func (a *App) loadProfileForEditing(key string) config.InputProfile {
	key = strings.TrimSpace(key)
	if key == "" {
		key = "default"
	}
	if p, ok := a.cfg.InputProfiles[key]; ok {
		if key == "default" {
			return cloneInputProfile(p.Normalized(a.cfg.ButtonLayout, a.cfg.CustomMenuKeycode))
		}
		return cloneInputProfile(p.Normalized(a.cfg.ButtonLayout, 0))
	}
	if key == "default" {
		return cloneInputProfile(a.cfg.EffectiveInputProfile(nil))
	}
	return cloneInputProfile(config.DefaultInputProfile())
}

func (a *App) openInputControls() {
	names := a.connectedControllerNames()
	profKey := a.cfg.EffectiveProfileKey(names)
	p1Mode := a.cfg.P1ControllerMode
	if p1Mode == "" {
		p1Mode = "auto"
	}
	a.inputUI = &inputScreenState{
		editingKey:      profKey,
		draft:           a.loadProfileForEditing(profKey),
		draftP1Mode:     p1Mode,
		draftActiveMode: a.cfg.ActiveInputProfile,
		dirty:           false,
	}
	a.pushScreen(ScreenInputControls)
}

func (a *App) connectedControllerNames() []string {
	if a.display == nil {
		return nil
	}
	var out []string
	for _, n := range a.display.ControllerNames {
		s := strings.TrimSpace(n)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) editingInputProfile() (string, config.InputProfile) {
	if a.inputUI == nil {
		return "default", a.cfg.EffectiveInputProfile(a.connectedControllerNames())
	}
	return a.inputUI.editingKey, a.inputUI.draft
}

func (a *App) draftSwapAB() bool {
	if a.inputUI == nil {
		return a.input.SwapAB
	}
	var names, mappings []string
	if a.display != nil {
		names = a.display.ControllerNames
		mappings = a.display.ControllerMappings
	}
	return ResolveSwapAB(a.inputUI.draft.ButtonLayout, a.cfg.DeviceName, names, mappings)
}

func (a *App) saveDraftInputProfile() bool {
	s := a.inputUI
	if s == nil {
		return false
	}
	swap := a.draftSwapAB()
	if config.EffectiveNavToken(s.draft, "confirm", swap) == "" || config.EffectiveNavToken(s.draft, "back", swap) == "" {
		a.showToast("Bind Confirm and Back before saving", colDanger, 3*time.Second)
		return false
	}
	a.cfg.P1ControllerMode = s.draftP1Mode
	a.cfg.ActiveInputProfile = s.draftActiveMode
	a.cfg.SetInputProfile(s.editingKey, s.draft)
	if err := a.cfg.Save(); err != nil {
		a.showToast("Save failed: "+err.Error(), colDanger, 3*time.Second)
		return false
	}
	s.dirty = false
	a.refreshInputLayout()
	a.showToast("Input settings saved", colSuccess, 2*time.Second)
	return true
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

	go func() {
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
		cfgBind := config.InputBinding{Code: b.Code, Modifier: b.Modifier}
		if conflict := config.FindHotkeyConflict(s.draft, hkKey, cfgBind); conflict != "" {
			a.showToast(rocknix.HotkeyBindingLabel(b)+" is used by "+hotkeyLabelForKey(conflict)+" (press X to clear first)", colDanger, 3*time.Second)
			a.markDirty()
			return
		}
		if s.draft.Hotkeys == nil {
			s.draft.Hotkeys = map[string]config.InputBinding{}
		}
		s.draft.Hotkeys[hkKey] = cfgBind
		s.dirty = true
		a.showToast(label+": "+rocknix.HotkeyBindingLabel(b)+" (unsaved)", colWarn, 2*time.Second)
		a.markDirty()
	}()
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
			if conflict := config.FindNavConflict(s.draft, navKey, tok, a.draftSwapAB()); conflict != "" {
				a.showToast(TokenToLabel(tok)+" is used by "+navLabelForKey(conflict)+" (press X to clear first)", colDanger, 3*time.Second)
				return true
			}
			if s.draft.NavMap == nil {
				s.draft.NavMap = map[string]string{}
			}
			s.draft.NavMap[navKey] = tok
			s.dirty = true
			a.showToast("Bound "+navLabelForKey(navKey)+" -> "+TokenToLabel(tok)+" (unsaved)", colWarn, 2*time.Second)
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
			s.lastTestText = fmt.Sprintf("Pad#%d btn=%d (%s)", ev.Which, ev.Button, TokenToLabel(tok))
			log.Printf("TestInput: CONTROLLERBUTTONDOWN which=%d btn=%d tok=%s", ev.Which, ev.Button, tok)
			s.lastTestAt = time.Now()
			return true
		case sdl2.JOYBUTTONDOWN:
			tok := RawJoyButtonToken(ev.Button)
			if tok == "b" && time.Since(s.lastTestAt) < 400*time.Millisecond && strings.Contains(s.lastTestText, "B / East") {
				s.testingInput = false
				return true
			}
			s.lastTestText = fmt.Sprintf("Joy#%d btn=%d (%s)", ev.Which, ev.Button, TokenToLabel(tok))
			log.Printf("TestInput: JOYBUTTONDOWN which=%d btn=%d tok=%s", ev.Which, ev.Button, tok)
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
		return 8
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
	if s.confirmExitModal {
		switch act {
		case ActionUp:
			if s.exitCursor > 0 {
				s.exitCursor--
			}
		case ActionDown:
			if s.exitCursor < 2 {
				s.exitCursor++
			}
		case ActionBack:
			s.confirmExitModal = false
		case ActionConfirm:
			switch s.exitCursor {
			case 0: // Save & Exit
				if a.saveDraftInputProfile() {
					s.confirmExitModal = false
					a.stopInputCaptures()
					a.popScreen()
				}
			case 1: // Discard Changes
				s.confirmExitModal = false
				s.dirty = false
				a.stopInputCaptures()
				a.popScreen()
			case 2: // Cancel
				s.confirmExitModal = false
			}
		}
		return
	}

	if act == ActionStart {
		a.saveDraftInputProfile()
		return
	}

	prof := s.draft
	n := a.inputMenuItemCount(prof)
	switch act {
	case ActionBack:
		if s.dirty {
			s.confirmExitModal = true
			s.exitCursor = 0
			return
		}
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
			if s.draft.NavMap == nil {
				s.draft.NavMap = map[string]string{}
			}
			s.draft.NavMap[spec.key] = "none"
			s.dirty = true
			a.showToast(spec.label+" cleared (press Start to save)", colMuted, 2*time.Second)
		case 2:
			spec := inputHotkeySpecs[s.cursor]
			delete(s.draft.Hotkeys, spec.key)
			s.dirty = true
			a.showToast(spec.label+" cleared (unsaved)", colMuted, 2*time.Second)
		case 3:
			s.draft.CustomMenuItems = append([]string(nil), config.DefaultCustomMenuItems...)
			s.dirty = true
			a.showToast("Game menu reset (unsaved)", colMuted, 2*time.Second)
		}
	case ActionLeft, ActionRight:
		if s.tab == 3 {
			ordered, enabled := a.orderedCustomMenuIDs(prof)
			if s.cursor >= 0 && s.cursor < len(ordered) {
				id := ordered[s.cursor]
				if enabled[id] {
					pos := -1
					for i, eid := range s.draft.CustomMenuItems {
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
						if next >= 0 && next < len(s.draft.CustomMenuItems) {
							s.draft.CustomMenuItems[pos], s.draft.CustomMenuItems[next] = s.draft.CustomMenuItems[next], s.draft.CustomMenuItems[pos]
							s.dirty = true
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
			case 0: // cycle active/editing profile
				opts := []string{"default"}
				seen := map[string]bool{"default": true}
				for _, nm := range a.connectedControllerNames() {
					if !seen[nm] {
						seen[nm] = true
						opts = append(opts, nm)
					}
				}
				idx := 0
				for i, k := range opts {
					if k == s.editingKey {
						idx = i
						break
					}
				}
				next := opts[(idx+1)%len(opts)]
				s.editingKey = next
				s.draft = a.loadProfileForEditing(next)
				if next == "default" {
					s.draftActiveMode = ""
				} else {
					s.draftActiveMode = next
				}
				s.dirty = true
			case 1: // cycle button layout
				switch s.draft.ButtonLayout {
				case "auto":
					s.draft.ButtonLayout = "nintendo"
				case "nintendo":
					s.draft.ButtonLayout = "xbox"
				default:
					s.draft.ButtonLayout = "auto"
				}
				s.dirty = true
			case 2: // cycle P1 Controller for RetroArch
				names := a.connectedControllerNames()
				modes := []string{"auto"}
				for i := range names {
					modes = append(modes, strconv.Itoa(i))
				}
				idx := 0
				for i, m := range modes {
					if m == s.draftP1Mode {
						idx = i
						break
					}
				}
				s.draftP1Mode = modes[(idx+1)%len(modes)]
				s.dirty = true
			case 3: // toggle auto-match vs locked profile
				if s.draftActiveMode == "" {
					s.draftActiveMode = s.editingKey
				} else {
					s.draftActiveMode = ""
				}
				s.dirty = true
			case 4: // toggle override in-game controls
				s.draft.OverrideInGameControls = !s.draft.OverrideInGameControls
				s.dirty = true
			case 5: // Save Changes
				a.saveDraftInputProfile()
			case 6: // Test Input
				s.testingInput = true
				s.lastTestText = "Press any button (B twice / Esc to exit)"
				s.lastTestAt = time.Now()
			case 7: // Reset profile draft
				s.draft = cloneInputProfile(config.DefaultInputProfile())
				s.dirty = true
				a.showToast("Profile reset (press Start to save)", colWarn, 2*time.Second)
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
					for _, eid := range s.draft.CustomMenuItems {
						if eid != id {
							kept = append(kept, eid)
						}
					}
					s.draft.CustomMenuItems = kept
				} else {
					s.draft.CustomMenuItems = append(s.draft.CustomMenuItems, id)
				}
				s.dirty = true
			}
		}
	}
}

func (a *App) renderInputControls(c *gfx.Canvas) {
	s := a.inputUI
	if s == nil {
		return
	}
	prof := s.draft
	title := "Input & Controls"
	if s.dirty {
		title = "Input & Controls *"
	}
	a.drawHeader(title)
	if s.dirty {
		uw := a.fonts.MeasureWidth("UNSAVED", 10, true) + 14
		c.DrawPill(c.W-14-uw-110, 12, "UNSAVED", colWarnDim, colWarn, 10)
	}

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
		names := a.connectedControllerNames()
		p1Idx, p1Name := config.SelectPlayer1Controller(s.draftP1Mode, names)
		p1Text := "Auto (External First)"
		if s.draftP1Mode != "" && s.draftP1Mode != "auto" {
			if p1Name != "" {
				p1Text = fmt.Sprintf("Slot %d: %s", p1Idx, p1Name)
			} else {
				p1Text = "Slot " + s.draftP1Mode
			}
		} else if p1Name != "" && len(names) > 1 {
			p1Text = fmt.Sprintf("Auto -> %s (#%d)", p1Name, p1Idx)
		}
		modeText := "Auto-Match"
		if s.draftActiveMode != "" {
			modeText = "Locked"
		}
		saveLabel := "Save Changes (Start)"
		saveVal := "Saved"
		saveCol := colSuccess
		if s.dirty {
			saveVal = "UNSAVED"
			saveCol = colWarn
		}
		overrideText := "OFF (Autoconfig)"
		overrideCol := colMuted
		if prof.OverrideInGameControls {
			overrideText = "ON (Nav Map)"
			overrideCol = colWarn
		}
		rows = []row{
			{"Active Profile", s.editingKey, colAccent},
			{"Button Layout", strings.ToUpper(prof.ButtonLayout), colText},
			{"Game P1 Controller", p1Text, colAccent},
			{"Profile Selection", modeText, colText},
			{"Override In-Game Controls", overrideText, overrideCol},
			{saveLabel, saveVal, saveCol},
			{"Test Input", "Live Readout", colSuccess},
			{"Reset Profile Defaults", "Reset", colWarn},
		}
	case 1:
		swap := a.draftSwapAB()
		for _, spec := range inputNavSpecs {
			raw := strings.ToLower(strings.TrimSpace(prof.NavMap[spec.key]))
			val := TokenToLabel(config.DefaultNavToken(spec.key, swap)) + " (Auto)"
			col := colMuted
			if raw == "none" {
				val = "Cleared"
				col = colWarn
			} else if raw != "" && raw != "auto" {
				val = TokenToLabel(raw)
				col = colAccent
			}
			rows = append(rows, row{spec.label, val, col})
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
	if s.tab == 1 {
		note := "UI menus only. Enable 'Override In-Game Controls' in Profile to apply in games."
		c.DrawTextClipped(18, 99, c.W-36, note, 10.2, false, colMuted)
		listTop = 108
	}
	rowH := 36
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
		c.DrawTextClipped(28, y+23, c.W-240, rows[i].label, 12.5, true, colText)
		vw := a.fonts.MeasureWidth(rows[i].val, 11, true)
		maxVW := minInt(vw, 200)
		c.DrawTextClipped(c.W-28-maxVW, y+23, maxVW, rows[i].val, 11, true, rows[i].col)
	}

	if s.confirmExitModal {
		c.FillRect(0, 0, c.W, c.H, colOverlay)
		mw := minInt(400, c.W-48)
		opts := []string{"Save & Exit", "Discard Changes", "Cancel"}
		mh := 66 + len(opts)*38 + 14
		mx := (c.W - mw) / 2
		my := (c.H - mh) / 2
		c.FillRoundRect(mx, my, mw, mh, 12, colPanel)
		c.StrokeRoundRect(mx, my, mw, mh, 12, colWarn)
		c.DrawText(mx+20, my+32, "Unsaved Input Changes", 16, true, colWarn)
		c.DrawText(mx+20, my+52, "Save your binding changes before leaving?", 11.5, false, colMuted)
		for i, opt := range opts {
			oy := my + 66 + i*38
			bg := colCard
			if i == s.exitCursor {
				bg = colCardSel
			}
			c.FillRoundRect(mx+16, oy, mw-32, 32, 7, bg)
			if i == s.exitCursor {
				c.StrokeRoundRect(mx+16, oy, mw-32, 32, 7, colAccent)
			}
			c.DrawText(mx+28, oy+21, opt, 13, true, colText)
		}
	} else if s.capturingHotkey || s.capturingNavKey != "" || s.testingInput {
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
			c.DrawText(mx+20, my+78, "Press the button you want to assign (must be cleared first if in use).", 11.5, false, colText)
			c.DrawText(mx+20, my+122, "Esc to cancel", 11, false, colMuted)
		}
	}

	legend := "L1/R1: Tab  A: Bind  X: Clear  Start: Save  B: Back"
	if s.tab == 3 {
		legend = "L1/R1: Tab  A: Toggle  L/R: Reorder  Start: Save  B: Back"
	} else if s.tab == 0 {
		legend = "L1/R1: Tab  A: Select  Start: Save  B: Back"
	}
	a.drawFooter(legend)
}
