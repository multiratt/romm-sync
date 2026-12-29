package syncer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteManagedAndroidRetroArchConfigInputOverridesBeforeInclude(t *testing.T) {
	tmp := t.TempDir()
	raRoot := filepath.Join(tmp, "RetroArch")
	_ = os.MkdirAll(raRoot, 0o755)
	altCfg := filepath.Join(raRoot, "retroarch.cfg")
	_ = os.WriteFile(altCfg, []byte("video_driver = \"vulkan\"\n"), 0o644)

	cfgPath := filepath.Join(tmp, "RomM-Sync", "retroarch", "retroarch-session.cfg")
	err := WriteManagedAndroidRetroArchConfigWithOpts(
		cfgPath,
		filepath.Join(tmp, "saves"),
		filepath.Join(tmp, "states"),
		filepath.Join(tmp, "bios"),
		"com.retroarch.aarch64",
		false,
		AndroidRetroArchOptions{
			AndroidRetroArchRoot: raRoot,
			InputOverrides:       "input_autodetect_enable = \"false\"\ninput_player1_a_btn = \"96\"\n",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(cfgPath)
	s := string(data)
	idxInp := strings.Index(s, `input_player1_a_btn = "96"`)
	idxInc := strings.Index(s, `#include "`+altCfg+`"`)
	if idxInp < 0 {
		t.Fatalf("missing input override in:\n%s", s)
	}
	if idxInc < 0 {
		t.Fatalf("expected fallback #include to %s, got:\n%s", altCfg, s)
	}
	if idxInp >= idxInc {
		t.Fatalf("expected input override BEFORE #include:\n%s", s)
	}
}
