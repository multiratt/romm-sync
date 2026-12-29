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
	ButtonLayout    string                  `json:"button_layout,omitempty"` // "auto" | "nintendo" | "xbox"
	NavMap          map[string]string       `json:"nav_map,omitempty"`
	Hotkeys         map[string]InputBinding `json:"hotkeys,omitempty"`
	CustomMenuItems []string                `json:"custom_menu_items,omitempty"`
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
		ButtonLayout: p.ButtonLayout,
		NavMap:       map[string]string{},
		Hotkeys:      map[string]InputBinding{},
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
	for _, raw := range controllerNames {
		name := strings.TrimSpace(raw)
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
