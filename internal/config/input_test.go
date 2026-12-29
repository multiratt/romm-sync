package config

import "testing"

func TestInputProfilesLegacyAndAutoMatch(t *testing.T) {
	cfg := Default(t.TempDir())
	cfg.ButtonLayout = "nintendo"
	cfg.CustomMenuKeycode = 316

	eff := cfg.EffectiveInputProfile(nil)
	if eff.ButtonLayout != "nintendo" || eff.Hotkeys["open_menu"].Code != 316 {
		t.Fatalf("expected legacy fields migrated into effective profile, got %+v", eff)
	}

	// Controller-specific profile auto-matches by name.
	padProf := DefaultInputProfile()
	padProf.ButtonLayout = "xbox"
	padProf.NavMap["x"] = "r2"
	padProf.Hotkeys["save_state"] = InputBinding{Modifier: 314, Code: 311}
	cfg.SetInputProfile("External Pad", padProf)

	if key := cfg.EffectiveProfileKey([]string{"External Pad"}); key != "External Pad" {
		t.Fatalf("expected External Pad profile key, got %q", key)
	}
	if key := cfg.EffectiveProfileKey([]string{"Unknown Pad"}); key != "default" {
		t.Fatalf("expected default fallback, got %q", key)
	}
	ep := cfg.EffectiveInputProfile([]string{"External Pad"})
	if ep.ButtonLayout != "xbox" || ep.NavMap["x"] != "r2" || ep.Hotkeys["save_state"].Modifier != 314 {
		t.Fatalf("unexpected controller profile: %+v", ep)
	}

	// Default profile syncs back to legacy top-level fields.
	def := DefaultInputProfile()
	def.ButtonLayout = "xbox"
	def.Hotkeys["open_menu"] = InputBinding{Code: 318}
	cfg.SetInputProfile("default", def)
	if cfg.ButtonLayout != "xbox" || cfg.CustomMenuKeycode != 318 {
		t.Fatalf("expected default profile synced to top-level fields, got layout=%q code=%d", cfg.ButtonLayout, cfg.CustomMenuKeycode)
	}
}

func TestNormalizeCustomMenuItems(t *testing.T) {
	got := NormalizeCustomMenuItems([]string{"save_state", "bogus", "save_state", "fast_forward"})
	if len(got) != 3 || got[0] != "resume" || got[1] != "save_state" || got[2] != "fast_forward" {
		t.Fatalf("unexpected normalized menu items: %v", got)
	}
	def := NormalizeCustomMenuItems(nil)
	if len(def) != len(DefaultCustomMenuItems) {
		t.Fatalf("expected default menu items when empty, got %v", def)
	}
}
