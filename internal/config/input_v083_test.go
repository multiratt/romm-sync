package config

import "testing"

func TestOverrideInGameControlsDefaultsFalseAndPersists(t *testing.T) {
	cfg := Default(t.TempDir())
	prof := DefaultInputProfile()
	if prof.OverrideInGameControls {
		t.Fatal("expected OverrideInGameControls default false")
	}
	prof.OverrideInGameControls = true
	cfg.SetInputProfile("H700 Gamepad", prof)
	eff := cfg.EffectiveInputProfile([]string{"H700 Gamepad"})
	if !eff.OverrideInGameControls {
		t.Fatal("expected OverrideInGameControls=true preserved through SetInputProfile/EffectiveInputProfile")
	}
	if cfg.EffectiveInputProfile([]string{"Other Pad"}).OverrideInGameControls {
		t.Fatal("expected default profile OverrideInGameControls to remain false")
	}
}
