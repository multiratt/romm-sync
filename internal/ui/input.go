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
	ActionStart   // Start
	ActionSelect  // Select
	ActionGuide   // M / Guide / Menu
	ActionQuit
)

type InputMapper struct {
	SwapAB      bool
	heldAction  Action
	heldSinceMS uint32
	lastRepMS   uint32
	lastHat     uint8
	axisXState  int // -1, 0, 1
	axisYState  int // -1, 0, 1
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
func ResolveSwapAB(mode, deviceModel string, controllerNames, controllerMappings []string) bool {
	pos := isPositionalMapping(controllerNames, controllerMappings)
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "nintendo":
		return pos
	case "xbox":
		return !pos
	default: // "auto"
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
		act := mapControllerButton(ev.Button, m.SwapAB)
		if act != ActionNone {
			m.trackHold(act, nowMS)
		}
		return act

	case sdl2.CONTROLLERBUTTONUP:
		if m.heldAction == mapControllerButton(ev.Button, m.SwapAB) {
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
		act := mapRawJoyButton(ev.Button)
		if act != ActionNone {
			m.trackHold(act, nowMS)
		}
		return act

	case sdl2.JOYBUTTONUP:
		if hasGameController {
			return ActionNone
		}
		if m.heldAction == mapRawJoyButton(ev.Button) {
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
