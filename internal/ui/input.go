package ui

import (
	"strings"

	"romm-sync/internal/ui/sdl2"
)

type Action int

const (
	ActionNone Action = iota
	ActionUp
	ActionDown
	ActionLeft
	ActionRight
	ActionConfirm // A
	ActionBack    // B
	ActionX       // X (Sync / Search)
	ActionY       // Y (Filter / Refresh)
	ActionL1      // L1
	ActionR1      // R1
	ActionL2      // L2
	ActionR2      // R2
	ActionL3      // L3
	ActionR3      // R3
	ActionStart   // Start
	ActionSelect  // Select
	ActionGuide   // M / Guide / Menu
	ActionQuit
)

type InputMapper struct {
	SwapAB      bool
	NavMap      map[string]string
	heldAction  Action
	heldSinceMS uint32
	lastRepMS   uint32
	lastHat     uint8
	axisXState  int // -1, 0, 1
	axisYState  int // -1, 0, 1
	trigLHeld   bool
	trigRHeld   bool
}

// isPositionalMapping detects SDL gamecontroller mappings that bind
// South (b0) -> a and East (b1) -> b (Xbox/PlayStation/InputPlumber convention),
// as opposed to Nintendo/Anbernic printed label mappings (a:b1, b:b0).
func isPositionalMapping(names, mappings []string) bool {
	for _, raw := range mappings {
		m := strings.ToLower(raw)
		if strings.Contains(m, ",a:b0") && strings.Contains(m, ",b:b1") {
			return true
		}
		if strings.Contains(m, ",a:b1") && strings.Contains(m, ",b:b0") {
			return false
		}
	}
	for _, raw := range names {
		n := strings.ToLower(raw)
		if strings.Contains(n, "inputplumber") ||
			strings.Contains(n, "dualsense") ||
			strings.Contains(n, "dualshock") ||
			strings.Contains(n, "xbox") ||
			strings.Contains(n, "retrogame_joypad") {
			return true
		}
	}
	return false
}

// isNintendoHandheld returns true for handhelds whose physical shell prints
// East=A (Confirm) and South=B (Back) like Anbernic, Powkiddy, Miyoo, Retroid, etc.
func isNintendoHandheld(deviceModel string) bool {
	m := strings.ToLower(deviceModel)
	if m == "" {
		return false
	}
	for _, pc := range []string{"steam deck", "rog ally", "legion go", "ayaneo", "gpd win", "xbox"} {
		if strings.Contains(m, pc) {
			return false
		}
	}
	for _, hh := range []string{"anbernic", "rg35", "rg40", "rg50", "rg55", "rgcube", "rg cube", "rg arc", "powkiddy", "rgb", "miyoo", "trimui", "retroid", "odin", "rk3566", "rk3326", "h700", "a133", "rocknix"} {
		if strings.Contains(m, hh) {
			return true
		}
	}
	return false
}

// ResolveSwapAB returns whether SDL_CONTROLLER_BUTTON_A and _B should be swapped
// so button confirmation matches the desired face button layout.
func isExternalPadOnly(controllerNames []string) bool {
	if len(controllerNames) == 0 {
		return false
	}
	for _, raw := range controllerNames {
		n := strings.ToLower(strings.TrimSpace(raw))
		if n == "" {
			continue
		}
		if strings.Contains(n, "inputplumber") ||
			strings.Contains(n, "h700 gamepad") ||
			strings.Contains(n, "retrogame_joypad") ||
			strings.Contains(n, "rg_arc_joypad") ||
			strings.Contains(n, "rg552_joypad") ||
			strings.Contains(n, "anbernic") ||
			strings.Contains(n, "powkiddy") ||
			strings.Contains(n, "miyoo") ||
			strings.Contains(n, "trimui") ||
			strings.Contains(n, "steam deck") {
			return false
		}
	}
	return true
}

func ResolveSwapAB(mode, deviceModel string, controllerNames, controllerMappings []string) bool {
	pos := isPositionalMapping(controllerNames, controllerMappings)
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "nintendo":
		return pos
	case "xbox":
		return !pos
	default: // "auto"
		if isExternalPadOnly(controllerNames) {
			return false
		}
		return isNintendoHandheld(deviceModel) && pos
	}
}

const (
	repeatDelayMS    = 350
	repeatIntervalMS = 85
	axisDeadzone     = 18000
)

func (m *InputMapper) MapEvent(ev sdl2.Event, nowMS uint32, hasGameController bool) Action {
	switch ev.Type {
	case sdl2.QUIT:
		return ActionQuit

	case sdl2.KEYDOWN:
		act := mapKey(ev.Sym)
		if act != ActionNone && ev.Repeat == 0 {
			m.trackHold(act, nowMS)
		}
		return act

	case sdl2.KEYUP:
		if m.heldAction == mapKey(ev.Sym) {
			m.heldAction = ActionNone
		}

	case sdl2.CONTROLLERBUTTONDOWN:
		act := mapTokenWithNavMap(SDLControllerButtonToken(ev.Button), m.SwapAB, m.NavMap, true)
		if act != ActionNone {
			m.trackHold(act, nowMS)
		}
		return act

	case sdl2.CONTROLLERBUTTONUP:
		if m.heldAction == mapTokenWithNavMap(SDLControllerButtonToken(ev.Button), m.SwapAB, m.NavMap, true) {
			m.heldAction = ActionNone
		}

	case sdl2.JOYHATMOTION:
		if hasGameController {
			return ActionNone
		}
		val := uint8(ev.Value)
		prev := m.lastHat
		m.lastHat = val
		act := ActionNone
		switch {
		case val&sdl2.HAT_UP != 0 && prev&sdl2.HAT_UP == 0:
			act = ActionUp
		case val&sdl2.HAT_DOWN != 0 && prev&sdl2.HAT_DOWN == 0:
			act = ActionDown
		case val&sdl2.HAT_LEFT != 0 && prev&sdl2.HAT_LEFT == 0:
			act = ActionLeft
		case val&sdl2.HAT_RIGHT != 0 && prev&sdl2.HAT_RIGHT == 0:
			act = ActionRight
		case val == 0:
			m.heldAction = ActionNone
		}
		if act != ActionNone {
			m.trackHold(act, nowMS)
		}
		return act

	case sdl2.JOYBUTTONDOWN:
		if hasGameController {
			return ActionNone
		}
		act := mapTokenWithNavMap(RawJoyButtonToken(ev.Button), false, m.NavMap, false)
		if act != ActionNone {
			m.trackHold(act, nowMS)
		}
		return act

	case sdl2.JOYBUTTONUP:
		if hasGameController {
			return ActionNone
		}
		if m.heldAction == mapTokenWithNavMap(RawJoyButtonToken(ev.Button), false, m.NavMap, false) {
			m.heldAction = ActionNone
		}

	case sdl2.CONTROLLERAXISMOTION:
		if ev.Axis == sdl2.CONTROLLER_AXIS_LEFTY {
			s := 0
			if ev.Value < -axisDeadzone {
				s = -1
			} else if ev.Value > axisDeadzone {
				s = 1
			}
			if s != m.axisYState {
				m.axisYState = s
				if s == -1 {
					m.trackHold(ActionUp, nowMS)
					return ActionUp
				} else if s == 1 {
					m.trackHold(ActionDown, nowMS)
					return ActionDown
				} else if m.heldAction == ActionUp || m.heldAction == ActionDown {
					m.heldAction = ActionNone
				}
			}
		} else if ev.Axis == sdl2.CONTROLLER_AXIS_LEFTX {
			s := 0
			if ev.Value < -axisDeadzone {
				s = -1
			} else if ev.Value > axisDeadzone {
				s = 1
			}
			if s != m.axisXState {
				m.axisXState = s
				if s == -1 {
					m.trackHold(ActionLeft, nowMS)
					return ActionLeft
				} else if s == 1 {
					m.trackHold(ActionRight, nowMS)
					return ActionRight
				} else if m.heldAction == ActionLeft || m.heldAction == ActionRight {
					m.heldAction = ActionNone
				}
			}
		} else if ev.Axis == sdl2.CONTROLLER_AXIS_TRIGGERLEFT {
			pressed := ev.Value > 16000
			if pressed && !m.trigLHeld {
				m.trigLHeld = true
				return mapTokenWithNavMap("l2", m.SwapAB, m.NavMap, true)
			} else if !pressed {
				m.trigLHeld = false
			}
		} else if ev.Axis == sdl2.CONTROLLER_AXIS_TRIGGERRIGHT {
			pressed := ev.Value > 16000
			if pressed && !m.trigRHeld {
				m.trigRHeld = true
				return mapTokenWithNavMap("r2", m.SwapAB, m.NavMap, true)
			} else if !pressed {
				m.trigRHeld = false
			}
		}
	}
	return ActionNone
}

func (m *InputMapper) PollRepeat(nowMS uint32) Action {
	switch m.heldAction {
	case ActionUp, ActionDown, ActionLeft, ActionRight:
		if nowMS-m.heldSinceMS >= repeatDelayMS && nowMS-m.lastRepMS >= repeatIntervalMS {
			m.lastRepMS = nowMS
			return m.heldAction
		}
	}
	return ActionNone
}

func (m *InputMapper) trackHold(act Action, nowMS uint32) {
	switch act {
	case ActionUp, ActionDown, ActionLeft, ActionRight:
		m.heldAction = act
		m.heldSinceMS = nowMS
		m.lastRepMS = nowMS
	}
}

func mapKey(sym int32) Action {
	switch sym {
	case sdl2.K_UP, sdl2.K_w:
		return ActionUp
	case sdl2.K_DOWN, sdl2.K_s:
		return ActionDown
	case sdl2.K_LEFT, sdl2.K_a:
		return ActionLeft
	case sdl2.K_RIGHT, sdl2.K_d:
		return ActionRight
	case sdl2.K_RETURN, sdl2.K_z:
		return ActionConfirm
	case sdl2.K_ESCAPE, sdl2.K_x, sdl2.K_BACKSPACE:
		return ActionBack
	case sdl2.K_y:
		return ActionX
	case sdl2.K_f:
		return ActionY
	case sdl2.K_q:
		return ActionL1
	case sdl2.K_e:
		return ActionR1
	case sdl2.K_SPACE:
		return ActionStart
	case sdl2.K_TAB:
		return ActionSelect
	case sdl2.K_F1, sdl2.K_HOME, sdl2.K_MENU, sdl2.K_AC_HOME,
		sdl2.K_F15, sdl2.K_F16, sdl2.K_F17, sdl2.K_F18, sdl2.K_F19,
		sdl2.K_F20, sdl2.K_F21, sdl2.K_F22, sdl2.K_F23, sdl2.K_F24:
		return ActionGuide
	}
	return ActionNone
}

func mapControllerButton(btn uint8, swapAB bool) Action {
	switch btn {
	case sdl2.CONTROLLER_BUTTON_DPAD_UP:
		return ActionUp
	case sdl2.CONTROLLER_BUTTON_DPAD_DOWN:
		return ActionDown
	case sdl2.CONTROLLER_BUTTON_DPAD_LEFT:
		return ActionLeft
	case sdl2.CONTROLLER_BUTTON_DPAD_RIGHT:
		return ActionRight
	case sdl2.CONTROLLER_BUTTON_A:
		if swapAB {
			return ActionBack
		}
		return ActionConfirm
	case sdl2.CONTROLLER_BUTTON_B:
		if swapAB {
			return ActionConfirm
		}
		return ActionBack
	case sdl2.CONTROLLER_BUTTON_X:
		return ActionX
	case sdl2.CONTROLLER_BUTTON_Y:
		return ActionY
	case sdl2.CONTROLLER_BUTTON_LEFTSHOULDER:
		return ActionL1
	case sdl2.CONTROLLER_BUTTON_RIGHTSHOULDER:
		return ActionR1
	case sdl2.CONTROLLER_BUTTON_START:
		return ActionStart
	case sdl2.CONTROLLER_BUTTON_BACK:
		return ActionSelect
	case sdl2.CONTROLLER_BUTTON_GUIDE:
		return ActionGuide
	}
	return ActionNone
}

// Fallback mapping for raw RG35XX/Linux joysticks without a gamecontrollerdb entry.
func mapRawJoyButton(btn uint8) Action {
	switch btn {
	case 0:
		return ActionConfirm
	case 1:
		return ActionBack
	case 2:
		return ActionY
	case 3:
		return ActionX
	case 4:
		return ActionL1
	case 5:
		return ActionR1
	case 6:
		return ActionSelect
	case 7:
		return ActionStart
	}
	return ActionNone
}

func SDLControllerButtonToken(btn uint8) string {
	switch btn {
	case sdl2.CONTROLLER_BUTTON_A:
		return "a"
	case sdl2.CONTROLLER_BUTTON_B:
		return "b"
	case sdl2.CONTROLLER_BUTTON_X:
		return "x"
	case sdl2.CONTROLLER_BUTTON_Y:
		return "y"
	case sdl2.CONTROLLER_BUTTON_LEFTSHOULDER:
		return "l1"
	case sdl2.CONTROLLER_BUTTON_RIGHTSHOULDER:
		return "r1"
	case sdl2.CONTROLLER_BUTTON_LEFTSTICK:
		return "l3"
	case sdl2.CONTROLLER_BUTTON_RIGHTSTICK:
		return "r3"
	case sdl2.CONTROLLER_BUTTON_START:
		return "start"
	case sdl2.CONTROLLER_BUTTON_BACK:
		return "select"
	case sdl2.CONTROLLER_BUTTON_GUIDE:
		return "guide"
	case sdl2.CONTROLLER_BUTTON_DPAD_UP:
		return "dpup"
	case sdl2.CONTROLLER_BUTTON_DPAD_DOWN:
		return "dpdown"
	case sdl2.CONTROLLER_BUTTON_DPAD_LEFT:
		return "dpleft"
	case sdl2.CONTROLLER_BUTTON_DPAD_RIGHT:
		return "dpright"
	default:
		return ""
	}
}

func RawJoyButtonToken(btn uint8) string {
	switch btn {
	case 0:
		return "a"
	case 1:
		return "b"
	case 2:
		return "y"
	case 3:
		return "x"
	case 4:
		return "l1"
	case 5:
		return "r1"
	case 6:
		return "select"
	case 7:
		return "start"
	case 8:
		return "guide"
	case 9:
		return "l3"
	case 10:
		return "r3"
	case 11:
		return "l2"
	case 12:
		return "r2"
	default:
		return ""
	}
}

func TokenToLabel(tok string) string {
	switch strings.ToLower(strings.TrimSpace(tok)) {
	case "", "auto":
		return "Auto"
	case "a":
		return "A / South"
	case "b":
		return "B / East"
	case "x":
		return "X / North"
	case "y":
		return "Y / West"
	case "l1":
		return "L1"
	case "r1":
		return "R1"
	case "l2":
		return "L2"
	case "r2":
		return "R2"
	case "l3":
		return "L3"
	case "r3":
		return "R3"
	case "start":
		return "Start"
	case "select":
		return "Select"
	case "guide":
		return "Guide / M"
	case "dpup":
		return "D-Pad Up"
	case "dpdown":
		return "D-Pad Down"
	case "dpleft":
		return "D-Pad Left"
	case "dpright":
		return "D-Pad Right"
	default:
		return strings.ToUpper(tok)
	}
}

func actionKeyToAction(k string) Action {
	switch k {
	case "confirm":
		return ActionConfirm
	case "back":
		return ActionBack
	case "x":
		return ActionX
	case "y":
		return ActionY
	case "l1":
		return ActionL1
	case "r1":
		return ActionR1
	case "l2":
		return ActionL2
	case "r2":
		return ActionR2
	case "l3":
		return ActionL3
	case "r3":
		return ActionR3
	case "start":
		return ActionStart
	case "select":
		return ActionSelect
	case "guide":
		return ActionGuide
	default:
		return ActionNone
	}
}

func mapTokenWithNavMap(tok string, swapAB bool, navMap map[string]string, isGameController bool) Action {
	if tok == "" {
		return ActionNone
	}
	clearedActions := map[Action]bool{}
	if len(navMap) > 0 {
		// Deterministic priority check so custom bindings override defaults cleanly.
		for _, ak := range []string{"confirm", "back", "x", "y", "l1", "r1", "l2", "r2", "l3", "r3", "start", "select", "guide"} {
			bound := strings.ToLower(strings.TrimSpace(navMap[ak]))
			if bound == "none" {
				clearedActions[actionKeyToAction(ak)] = true
				continue
			}
			if bound != "" && bound != "auto" && bound == tok {
				return actionKeyToAction(ak)
			}
		}
	}
	var def Action
	if isGameController {
		switch tok {
		case "dpup":
			return ActionUp
		case "dpdown":
			return ActionDown
		case "dpleft":
			return ActionLeft
		case "dpright":
			return ActionRight
		case "a":
			if swapAB {
				def = ActionBack
			} else {
				def = ActionConfirm
			}
		case "b":
			if swapAB {
				def = ActionConfirm
			} else {
				def = ActionBack
			}
		case "x":
			def = ActionX
		case "y":
			def = ActionY
		case "l1":
			def = ActionL1
		case "r1":
			def = ActionR1
		case "l2":
			def = ActionL2
		case "r2":
			def = ActionR2
		case "l3":
			def = ActionL3
		case "r3":
			def = ActionR3
		case "start":
			def = ActionStart
		case "select":
			def = ActionSelect
		case "guide":
			def = ActionGuide
		}
		if clearedActions[def] {
			return ActionNone
		}
		return def
	}
	_ = def
	switch tok {
	case "a":
		def = ActionConfirm
	case "b":
		def = ActionBack
	case "x":
		def = ActionX
	case "y":
		def = ActionY
	case "l1":
		def = ActionL1
	case "r1":
		def = ActionR1
	case "l2":
		def = ActionL2
	case "r2":
		def = ActionR2
	case "l3":
		def = ActionL3
	case "r3":
		def = ActionR3
	case "select":
		def = ActionSelect
	case "start":
		def = ActionStart
	case "guide":
		def = ActionGuide
	}
	if clearedActions[def] {
		return ActionNone
	}
	return def
}

// HasHeldRepeat returns true when a directional button is currently held for auto-repeat.
func (m *InputMapper) HasHeldRepeat() bool {
	switch m.heldAction {
	case ActionUp, ActionDown, ActionLeft, ActionRight:
		return true
	default:
		return false
	}
}
