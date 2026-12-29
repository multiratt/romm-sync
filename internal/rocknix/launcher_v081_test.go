package rocknix

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyPlayer1OverridesAndAutoconfigMatch(t *testing.T) {
	base := "input_player1_joypad_index = \"0\"\ninput_enable_hotkey_btn = \"10\"\n"
	out := applyPlayer1Overrides(base, 1, true)
	if !strings.Contains(out, `input_player1_joypad_index = "1"`) {
		t.Fatalf("expected p1 index 1, got:\n%s", out)
	}
	if !strings.Contains(out, `input_joypad_driver = "sdl2"`) {
		t.Fatalf("expected sdl2 fallback driver, got:\n%s", out)
	}

	tmp := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmp, "EasySMX_Wireless.cfg"), []byte("input_device = \"EasySMX Wireless Controller\"\n"), 0o644)
	if HasExactJoypadAutoconfig([]string{tmp}, "EasySMX X05") {
		t.Fatal("expected exact match to reject mismatched EasySMX Wireless Controller cfg")
	}
	if !HasExactJoypadAutoconfig([]string{tmp}, "EasySMX Wireless Controller") {
		t.Fatal("expected exact match to succeed")
	}
}
