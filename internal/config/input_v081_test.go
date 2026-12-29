package config

import "testing"

func TestSelectP1AndExternalProfilePriority(t *testing.T) {
	names := []string{"H700 Gamepad", "External BT Pad"}
	idx, nm := SelectPlayer1Controller("auto", names)
	if idx != 1 || nm != "External BT Pad" {
		t.Fatalf("expected auto to pick external slot 1, got %d (%q)", idx, nm)
	}
	idx0, nm0 := SelectPlayer1Controller("0", names)
	if idx0 != 0 || nm0 != "H700 Gamepad" {
		t.Fatalf("expected explicit slot 0, got %d (%q)", idx0, nm0)
	}

	cfg := Default(t.TempDir())
	cfg.SetInputProfile("H700 Gamepad", DefaultInputProfile())
	cfg.SetInputProfile("External BT Pad", DefaultInputProfile())
	if key := cfg.EffectiveProfileKey(names); key != "External BT Pad" {
		t.Fatalf("expected external profile priority, got %q", key)
	}
}

func TestNavAndHotkeyConflictChecksRequireClearFirst(t *testing.T) {
	prof := DefaultInputProfile()
	// Default Confirm=a, Back=b (swapAB=false). Binding Confirm -> b must conflict with back!
	if c := FindNavConflict(prof, "confirm", "b", false); c != "back" {
		t.Fatalf("expected confirm->b conflict with back, got %q", c)
	}
	// Clear back first -> now confirm->b is allowed!
	prof.NavMap["back"] = "none"
	if c := FindNavConflict(prof, "confirm", "b", false); c != "" {
		t.Fatalf("expected no conflict after clearing back, got %q", c)
	}
	// Hotkey combo vs bare button
	prof.Hotkeys["save_state"] = InputBinding{Modifier: 314, Code: 311}
	if c := FindHotkeyConflict(prof, "load_state", InputBinding{Modifier: 314, Code: 311}); c != "save_state" {
		t.Fatalf("expected duplicate hotkey conflict with save_state, got %q", c)
	}
	if c := FindHotkeyConflict(prof, "fast_forward", InputBinding{Code: 311}); c != "" {
		t.Fatalf("bare R1 should not conflict with Select+R1 combo, got %q", c)
	}
}
