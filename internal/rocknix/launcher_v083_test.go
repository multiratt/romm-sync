package rocknix

import (
	"strings"
	"testing"
)

func TestResolveExplicitPlayer1BindsSeparation(t *testing.T) {
	const sdl = "030013b44523000035e0000010010000,Test Pad,a:b0,b:b1,x:b2,y:b3,back:b8,start:b9,leftshoulder:b4,rightshoulder:b5,lefttrigger:b6,righttrigger:b7,dpup:b13,dpdown:b14,dpleft:b15,dpright:b16,platform:Linux,"
	nav := map[string]string{"confirm": "b", "back": "a"}

	// Exact autoconfig + override OFF: must return empty so RetroArch keeps udev autodetect active.
	if got := resolveExplicitPlayer1Binds(sdl, true, false, nav, false); got != "" {
		t.Fatalf("expected empty binds when autoconfigExact=true and override=false, got:\n%s", got)
	}

	// Missing autoconfig + override OFF: emit standard SDL->udev mapping WITHOUT UI navMap swaps.
	gotExt := resolveExplicitPlayer1Binds(sdl, false, false, nav, false)
	if !strings.Contains(gotExt, `input_player1_a_btn = "0"`) || !strings.Contains(gotExt, `input_player1_b_btn = "1"`) {
		t.Fatalf("expected standard SDL mapping without navMap swap, got:\n%s", gotExt)
	}

	// Override ON: apply navMap swaps even when autoconfigExact=true.
	gotOv := resolveExplicitPlayer1Binds(sdl, true, true, nav, false)
	if !strings.Contains(gotOv, `input_player1_a_btn = "1"`) || !strings.Contains(gotOv, `input_player1_b_btn = "0"`) {
		t.Fatalf("expected navMap swaps when override=true, got:\n%s", gotOv)
	}
}

func TestBuildRetroArchAppendOverridesClearsConflictingHotkeys(t *testing.T) {
	hk := hotkeyConfig{hotkeyBtn: "10", exitBtn: "9", saveBtn: "5", loadBtn: "4"}

	withMenu := buildRetroArchAppendOverrides("/tmp/states", "psx", 0, true, false, hk, true)
	for _, want := range []string{
		`input_rewind_btn = "nul"`,
		`input_toggle_fast_forward_btn = "nul"`,
		`input_pause_toggle_btn = "nul"`,
		`input_fps_toggle_btn = "nul"`,
	} {
		if !strings.Contains(withMenu, want) {
			t.Errorf("expected %q when inGameMenuEnabled=true, got:\n%s", want, withMenu)
		}
	}

	withoutMenu := buildRetroArchAppendOverrides("/tmp/states", "psx", 0, true, false, hk, false)
	if strings.Contains(withoutMenu, `input_rewind_btn = "nul"`) {
		t.Fatalf("did not expect rewind guard when inGameMenuEnabled=false, got:\n%s", withoutMenu)
	}
}
