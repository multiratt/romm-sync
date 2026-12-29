package rocknix

import (
	"fmt"
	"strings"
)

// ParseSDLMapping parses an SDL_GameController mapping string into key->token pairs
// (e.g. "a" -> "b0", "leftshoulder" -> "b6", "dpup" -> "h0.1", "leftx" -> "a0").
func ParseSDLMapping(mapping string) map[string]string {
	out := map[string]string{}
	parts := strings.Split(strings.TrimSpace(mapping), ",")
	if len(parts) < 3 {
		return out
	}
	for _, p := range parts[2:] {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		k, v, ok := strings.Cut(p, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if k == "platform" || k == "" || v == "" {
			continue
		}
		out[k] = v
	}
	return out
}

func navTokenToSDLKey(tok string) string {
	switch strings.ToLower(strings.TrimSpace(tok)) {
	case "a":
		return "a"
	case "b":
		return "b"
	case "x":
		return "x"
	case "y":
		return "y"
	case "l1":
		return "leftshoulder"
	case "r1":
		return "rightshoulder"
	case "l2":
		return "lefttrigger"
	case "r2":
		return "righttrigger"
	case "l3":
		return "leftstick"
	case "r3":
		return "rightstick"
	case "start":
		return "start"
	case "select":
		return "back"
	case "guide":
		return "guide"
	case "dpup":
		return "dpup"
	case "dpdown":
		return "dpdown"
	case "dpleft":
		return "dpleft"
	case "dpright":
		return "dpright"
	default:
		return ""
	}
}

func sdlHatToRetroArch(val string) string {
	// SDL hat format: h<index>.<mask> (1=up, 2=right, 4=down, 8=left)
	idx, mask, ok := strings.Cut(strings.TrimPrefix(strings.ToLower(val), "h"), ".")
	if !ok || idx == "" {
		return ""
	}
	switch mask {
	case "1":
		return "h" + idx + "up"
	case "2":
		return "h" + idx + "right"
	case "4":
		return "h" + idx + "down"
	case "8":
		return "h" + idx + "left"
	default:
		return ""
	}
}

func sdlValToRetroArchBtnOrAxis(raBase, sdlVal string) string {
	v := strings.TrimSpace(sdlVal)
	if v == "" {
		return ""
	}
	// Strip inversion tilde if present
	inv := false
	if strings.HasPrefix(v, "~") {
		inv = true
		v = v[1:]
	}
	switch {
	case strings.HasPrefix(v, "b"):
		num := v[1:]
		if num != "" {
			return fmt.Sprintf(`%s_btn = "%s"`, raBase, num)
		}
	case strings.HasPrefix(v, "h"):
		if hat := sdlHatToRetroArch(v); hat != "" {
			return fmt.Sprintf(`%s_btn = "%s"`, raBase, hat)
		}
	case strings.HasPrefix(v, "+a"):
		if inv {
			return fmt.Sprintf(`%s_axis = "-%s"`, raBase, v[2:])
		}
		return fmt.Sprintf(`%s_axis = "+%s"`, raBase, v[2:])
	case strings.HasPrefix(v, "-a"):
		if inv {
			return fmt.Sprintf(`%s_axis = "+%s"`, raBase, v[2:])
		}
		return fmt.Sprintf(`%s_axis = "-%s"`, raBase, v[2:])
	case strings.HasPrefix(v, "a"):
		if inv {
			return fmt.Sprintf(`%s_axis = "-%s"`, raBase, v[1:])
		}
		return fmt.Sprintf(`%s_axis = "+%s"`, raBase, v[1:])
	}
	return ""
}

func sdlAxisPairToRetroArch(raPrefix, sdlVal string) []string {
	v := strings.TrimSpace(sdlVal)
	inv := false
	if strings.HasPrefix(v, "~") {
		inv = true
		v = v[1:]
	}
	v = strings.TrimPrefix(strings.TrimPrefix(v, "+"), "-")
	if !strings.HasPrefix(v, "a") || len(v) < 2 {
		return nil
	}
	num := v[1:]
	minusSign, plusSign := "-", "+"
	if inv {
		minusSign, plusSign = "+", "-"
	}
	return []string{
		fmt.Sprintf(`%s_minus_axis = "%s%s"`, raPrefix, minusSign, num),
		fmt.Sprintf(`%s_plus_axis = "%s%s"`, raPrefix, plusSign, num),
	}
}

// BuildRetroArchPlayer1Binds converts an SDL2 gamecontroller mapping string plus optional
// user NavMap overrides into exact RetroArch input_player1_* lines for udev/evdev numbering.
func BuildRetroArchPlayer1Binds(sdlMapping string, navMap map[string]string, swapAB bool) string {
	sdl := ParseSDLMapping(sdlMapping)
	if len(sdl) == 0 {
		return ""
	}
	resolveTok := func(actionKey, defaultTok string) string {
		if navMap != nil {
			if raw := strings.ToLower(strings.TrimSpace(navMap[actionKey])); raw != "" && raw != "auto" {
				if raw == "none" {
					return "none"
				}
				return raw
			}
		}
		return defaultTok
	}

	defConfirm, defBack := "a", "b"
	if swapAB {
		defConfirm, defBack = "b", "a"
	}

	// RetroPad button mapping:
	// User's Confirm -> RetroPad A (East / Cross on PSX)
	// User's Back    -> RetroPad B (South / Circle on PSX)
	buttonPairs := []struct {
		raKey   string
		actKey  string
		defTok  string
	}{
		{"input_player1_a", "confirm", defConfirm},
		{"input_player1_b", "back", defBack},
		{"input_player1_x", "x", "x"},
		{"input_player1_y", "y", "y"},
		{"input_player1_l", "l1", "l1"},
		{"input_player1_r", "r1", "r1"},
		{"input_player1_l2", "l2", "l2"},
		{"input_player1_r2", "r2", "r2"},
		{"input_player1_l3", "l3", "l3"},
		{"input_player1_r3", "r3", "r3"},
		{"input_player1_start", "start", "start"},
		{"input_player1_select", "select", "select"},
		{"input_player1_up", "", "dpup"},
		{"input_player1_down", "", "dpdown"},
		{"input_player1_left", "", "dpleft"},
		{"input_player1_right", "", "dpright"},
	}

	var lines []string
	for _, bp := range buttonPairs {
		tok := bp.defTok
		if bp.actKey != "" {
			tok = resolveTok(bp.actKey, bp.defTok)
		}
		if tok == "none" {
			lines = append(lines, fmt.Sprintf(`%s_btn = "nul"`, bp.raKey))
			continue
		}
		sdlKey := navTokenToSDLKey(tok)
		sdlVal := sdl[sdlKey]
		if sdlVal == "" {
			continue
		}
		if line := sdlValToRetroArchBtnOrAxis(bp.raKey, sdlVal); line != "" {
			lines = append(lines, line)
		}
	}

	// Analog sticks
	if v := sdl["leftx"]; v != "" {
		lines = append(lines, sdlAxisPairToRetroArch("input_player1_l_x", v)...)
	}
	if v := sdl["lefty"]; v != "" {
		lines = append(lines, sdlAxisPairToRetroArch("input_player1_l_y", v)...)
	}
	if v := sdl["rightx"]; v != "" {
		lines = append(lines, sdlAxisPairToRetroArch("input_player1_r_x", v)...)
	}
	if v := sdl["righty"]; v != "" {
		lines = append(lines, sdlAxisPairToRetroArch("input_player1_r_y", v)...)
	}

	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}
