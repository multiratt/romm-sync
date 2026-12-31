package gfx

import "testing"

func TestNormalizeConsoleKeyAndSlugLabel(t *testing.T) {
	cases := map[string]string{
		"switch":          "switch",
		"nintendo-switch": "switch",
		"wiiu":            "wiiu",
		"3ds":             "3ds",
		"psvita":          "vita",
		"saturn":          "saturn",
		"segacd":          "segacd",
		"3do":             "3do",
		"dos":             "dos",
		"scummvm":         "scummvm",
		"amiga":           "amiga",
		"c64":             "c64",
		"msx":             "msx",
		"virtualboy":      "virtualboy",
		"future-box-99":   "generic",
	}
	for in, want := range cases {
		if got := normalizeConsoleKey(in); got != want {
			t.Errorf("normalizeConsoleKey(%q) = %q, want %q", in, got, want)
		}
	}
	if got := shortSlugLabel("future-box-99"); got != "FUTU" {
		t.Errorf("shortSlugLabel = %q, want FUTU", got)
	}
	if got := shortSlugLabel("x68"); got != "X68" {
		t.Errorf("shortSlugLabel = %q, want X68", got)
	}
}
