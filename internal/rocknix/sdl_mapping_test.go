package rocknix

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildRetroArchPlayer1Binds(t *testing.T) {
	// Representative external controller SDL2 mapping with non-sequential raw button indices.
	m := "030013b44523000035e0000010010000,Test Pad,a:b0,b:b1,x:b3,y:b4,back:b10,guide:b12,start:b11,leftstick:b13,rightstick:b14,leftshoulder:b6,rightshoulder:b7,lefttrigger:a5,righttrigger:a4,dpup:h0.1,dpdown:h0.4,dpleft:h0.8,dpright:h0.2,leftx:a0,lefty:a1,rightx:a2,righty:a3,platform:Linux,"
	out := BuildRetroArchPlayer1Binds(m, map[string]string{
		"confirm": "b",
		"back":    "a",
	}, false)
	wants := []string{
		`input_player1_a_btn = "1"`,
		`input_player1_b_btn = "0"`,
		`input_player1_x_btn = "3"`,
		`input_player1_y_btn = "4"`,
		`input_player1_l_btn = "6"`,
		`input_player1_r_btn = "7"`,
		`input_player1_l2_axis = "+5"`,
		`input_player1_r2_axis = "+4"`,
		`input_player1_l3_btn = "13"`,
		`input_player1_r3_btn = "14"`,
		`input_player1_start_btn = "11"`,
		`input_player1_select_btn = "10"`,
		`input_player1_up_btn = "h0up"`,
		`input_player1_down_btn = "h0down"`,
		`input_player1_left_btn = "h0left"`,
		`input_player1_right_btn = "h0right"`,
		`input_player1_l_x_minus_axis = "-0"`,
		`input_player1_l_x_plus_axis = "+0"`,
	}
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\n%s", w, out)
		}
	}
}

func TestMergeRetroArchConfigCleanInputRemovesStaleSDL2(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".retroarch.cfg")
	stale := "input_joypad_driver = \"sdl2\"\ninput_autodetect_enable = \"false\"\ninput_player1_a_btn = \"99\"\ninput_player1_analog_dpad_mode = \"0\"\n"
	_ = os.WriteFile(p, []byte(stale), 0o644)

	overrides := applyPlayer1OverridesWithBinds("input_player1_joypad_index = \"0\"\n", 0, "")
	if err := mergeRetroArchConfigCleanInput(p, overrides); err != nil {
		t.Fatal(err)
	}
	gotB, _ := os.ReadFile(p)
	got := string(gotB)
	if strings.Contains(got, `"sdl2"`) || strings.Contains(got, `input_player1_a_btn = "99"`) {
		t.Fatalf("stale input lines were not cleaned:\n%s", got)
	}
	if !strings.Contains(got, `input_joypad_driver = "udev"`) || !strings.Contains(got, `input_autodetect_enable = "true"`) {
		t.Fatalf("expected clean udev autoconfig restored:\n%s", got)
	}
}
