package config

import "strings"

// DefaultCustomMenuItems preserves the classic in-game menu layout by default.
var DefaultCustomMenuItems = []string{
	"resume",
	"save_state",
	"load_state",
	"retroarch_menu",
	"save_and_quit",
	"quit",
}

// AllCustomMenuItems lists every supported item that can be toggled and ordered in the in-game menu.
var AllCustomMenuItems = []string{
	"resume",
	"save_state",
	"load_state",
	"fast_forward",
	"screenshot",
	"retroarch_menu",
	"save_and_quit",
	"quit",
}

// InputBinding represents a single evdev keycode or modifier+keycode combo.
type InputBinding struct {
	Code     uint16 `json:"code,omitempty"`
	Modifier uint16 `json:"mod,omitempty"`
}

func (b InputBinding) IsSet() bool {
	return b.Code != 0
}

// InputProfile stores button layout, UI nav remapping, evdev hotkeys, and custom in-game menu layout
// for either "default" (built-in handheld controls) or a named external USB/BT controller.
type InputProfile struct {
	ButtonLayout           string                  `json:"button_layout,omitempty"` // "auto" | "nintendo" | "xbox"
	OverrideInGameControls bool                    `json:"override_in_game_controls,omitempty"`
	NavMap                 map[string]string       `json:"nav_map,omitempty"`
	Hotkeys                map[string]InputBinding `json:"hotkeys,omitempty"`
	CustomMenuItems        []string                `json:"custom_menu_items,omitempty"`
}

func DefaultInputProfile() InputProfile {
	return InputProfile{
		ButtonLayout:    "auto",
		NavMap:          map[string]string{},
		Hotkeys:         map[string]InputBinding{},
		CustomMenuItems: append([]string(nil), DefaultCustomMenuItems...),
	}
}

func (p InputProfile) Normalized(fallbackLayout string, fallbackMenuCode int) InputProfile {
	out := InputProfile{
		ButtonLayout:           p.ButtonLayout,
		OverrideInGameControls: p.OverrideInGameControls,
		NavMap:                 map[string]string{},
		Hotkeys:                map[string]InputBinding{},
	}
	if out.ButtonLayout == "" {
		out.ButtonLayout = fallbackLayout
	}
	switch strings.ToLower(strings.TrimSpace(out.ButtonLayout)) {
	case "nintendo", "xbox":
		out.ButtonLayout = strings.ToLower(strings.TrimSpace(out.ButtonLayout))
	default:
		out.ButtonLayout = "auto"
	}
	for k, v := range p.NavMap {
		kk := strings.ToLower(strings.TrimSpace(k))
		vv := strings.ToLower(strings.TrimSpace(v))
		if kk != "" && vv != "" && vv != "auto" {
			out.NavMap[kk] = vv
		}
	}
	for k, v := range p.Hotkeys {
		kk := strings.ToLower(strings.TrimSpace(k))
		if kk != "" && v.Code != 0 {
			out.Hotkeys[kk] = v
		}
	}
	if fallbackMenuCode > 0 {
		if _, exists := out.Hotkeys["open_menu"]; !exists {
			out.Hotkeys["open_menu"] = InputBinding{Code: uint16(fallbackMenuCode)}
		}
	}
	out.CustomMenuItems = NormalizeCustomMenuItems(p.CustomMenuItems)
	return out
}

// NormalizeCustomMenuItems filters unknown items, deduplicates, guarantees "resume" exists,
// and falls back to DefaultCustomMenuItems when empty.
func NormalizeCustomMenuItems(items []string) []string {
	valid := make(map[string]bool, len(AllCustomMenuItems))
	for _, id := range AllCustomMenuItems {
		valid[id] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, raw := range items {
		id := strings.ToLower(strings.TrimSpace(raw))
		if !valid[id] || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return append([]string(nil), DefaultCustomMenuItems...)
	}
	if !seen["resume"] {
		out = append([]string{"resume"}, out...)
	}
	return out
}

// EffectiveProfileKey returns the active profile key matching a connected controller name,
// falling back to "default" when no controller-specific profile exists.
func (c *Config) EffectiveProfileKey(controllerNames []string) string {
	if c.ActiveInputProfile != "" && c.ActiveInputProfile != "auto" {
		if _, ok := c.InputProfiles[c.ActiveInputProfile]; ok {
			return c.ActiveInputProfile
		}
	}
	// Prefer external controllers (higher indices) before built-in handheld slot 0.
	for i := len(controllerNames) - 1; i >= 0; i-- {
		name := strings.TrimSpace(controllerNames[i])
		if name == "" {
			continue
		}
		if _, ok := c.InputProfiles[name]; ok {
			return name
		}
	}
	return "default"
}

// EffectiveInputProfile returns a normalized InputProfile for controllerNames.
func (c *Config) EffectiveInputProfile(controllerNames []string) InputProfile {
	key := c.EffectiveProfileKey(controllerNames)
	raw := c.InputProfiles[key]
	if key != "default" {
		def := c.InputProfiles["default"].Normalized(c.ButtonLayout, c.CustomMenuKeycode)
		if raw.ButtonLayout == "" {
			raw.ButtonLayout = def.ButtonLayout
		}
		if len(raw.CustomMenuItems) == 0 {
			raw.CustomMenuItems = def.CustomMenuItems
		}
		return raw.Normalized(def.ButtonLayout, 0)
	}
	return raw.Normalized(c.ButtonLayout, c.CustomMenuKeycode)
}

// SetInputProfile saves profile under key and syncs legacy top-level fields when key == "default".
func (c *Config) SetInputProfile(key string, prof InputProfile) {
	if c.InputProfiles == nil {
		c.InputProfiles = map[string]InputProfile{}
	}
	key = strings.TrimSpace(key)
	if key == "" {
		key = "default"
	}
	norm := prof.Normalized(c.ButtonLayout, 0)
	c.InputProfiles[key] = norm
	if key == "default" {
		c.ButtonLayout = norm.ButtonLayout
		c.CustomMenuKeycode = int(norm.Hotkeys["open_menu"].Code)
	}
}

// IsBuiltInHandheldController returns true for common embedded handheld gamepad device names.
func IsBuiltInHandheldController(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return false
	}
	for _, kw := range []string{
		"h700 gamepad", "retrogame_joypad", "rg_arc_joypad", "rg552_joypad",
		"anbernic", "rocknix", "powkiddy", "miyoo", "trimui",
	} {
		if strings.Contains(n, kw) {
			return true
		}
	}
	return false
}

// SelectPlayer1Controller picks which controller index RetroArch should assign to Player 1.
// In "auto" mode (or empty), external USB/Bluetooth controllers are preferred over built-in slot 0.
func SelectPlayer1Controller(mode string, names []string) (int, string) {
	if len(names) == 0 {
		return 0, ""
	}
	m := strings.ToLower(strings.TrimSpace(mode))
	if m != "" && m != "auto" {
		idx := 0
		valid := true
		for _, ch := range m {
			if ch < '0' || ch > '9' {
				valid = false
				break
			}
			idx = idx*10 + int(ch-'0')
		}
		if valid && idx >= 0 && idx < len(names) {
			return idx, strings.TrimSpace(names[idx])
		}
	}
	// Prefer the most recently attached external controller (scanning backwards).
	if len(names) > 1 {
		for i := len(names) - 1; i >= 0; i-- {
			nm := strings.TrimSpace(names[i])
			if nm != "" && !IsBuiltInHandheldController(nm) {
				return i, nm
			}
		}
		// If all look generic/built-in, still prefer slot > 0 when user plugged a second pad.
		return len(names) - 1, strings.TrimSpace(names[len(names)-1])
	}
	return 0, strings.TrimSpace(names[0])
}

// NavActionKeys lists UI navigation actions checked for duplicate bindings.
var NavActionKeys = []string{
	"confirm", "back", "x", "y", "l1", "r1", "l2", "r2", "l3", "r3", "start", "select", "guide",
}

// DefaultNavToken returns the effective default SDL button token for a UI action key.
func DefaultNavToken(actionKey string, swapAB bool) string {
	switch strings.ToLower(strings.TrimSpace(actionKey)) {
	case "confirm":
		if swapAB {
			return "b"
		}
		return "a"
	case "back":
		if swapAB {
			return "a"
		}
		return "b"
	case "x", "y", "l1", "r1", "l2", "r2", "l3", "r3", "start", "select", "guide":
		return strings.ToLower(strings.TrimSpace(actionKey))
	default:
		return ""
	}
}

// EffectiveNavToken returns the currently active token for actionKey ("" if cleared with "none").
func EffectiveNavToken(prof InputProfile, actionKey string, swapAB bool) string {
	if raw := strings.ToLower(strings.TrimSpace(prof.NavMap[actionKey])); raw != "" && raw != "auto" {
		if raw == "none" {
			return ""
		}
		return raw
	}
	return DefaultNavToken(actionKey, swapAB)
}

// FindNavConflict returns the conflicting UI action key if token is already bound to another action.
// Users must explicitly clear the conflicting action first ("none") before rebinding its button.
func FindNavConflict(prof InputProfile, targetAction, token string, swapAB bool) string {
	tok := strings.ToLower(strings.TrimSpace(token))
	if tok == "" || tok == "none" || tok == "auto" {
		return ""
	}
	target := strings.ToLower(strings.TrimSpace(targetAction))
	for _, other := range NavActionKeys {
		if other == target {
			continue
		}
		if EffectiveNavToken(prof, other, swapAB) == tok {
			return other
		}
	}
	return ""
}

// FindHotkeyConflict returns the conflicting hotkey action key if b matches another hotkey exactly.
func FindHotkeyConflict(prof InputProfile, targetKey string, b InputBinding) string {
	if b.Code == 0 {
		return ""
	}
	target := strings.ToLower(strings.TrimSpace(targetKey))
	for other, ob := range prof.Hotkeys {
		if strings.ToLower(strings.TrimSpace(other)) == target || ob.Code == 0 {
			continue
		}
		if ob.Code == b.Code && ob.Modifier == b.Modifier {
			return other
		}
	}
	return ""
}
