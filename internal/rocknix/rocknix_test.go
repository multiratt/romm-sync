package rocknix

import (
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPlatformAndCoreResolution(t *testing.T) {
	if got := ResolvePlatformDir("genesis", "genesis", nil); got != "megadrive" {
		t.Fatalf("genesis -> %q", got)
	}
	if got := ResolvePlatformDir("sfam", "sfam", nil); got != "snes" {
		t.Fatalf("sfam -> %q", got)
	}
	if got := ResolvePlatformDir("gba", "gba", map[string]string{"gba": "gba-custom"}); got != "gba-custom" {
		t.Fatalf("override -> %q", got)
	}
	t.Setenv("ROMM_PLATFORM", "onion")
	if got := ResolvePlatformDir("psx", "psx", nil); got != "PS" {
		t.Fatalf("onion psx -> %q, want PS", got)
	}
	if got := ResolvePlatformDir("megadrive", "megadrive", nil); got != "MD" {
		t.Fatalf("onion megadrive -> %q, want MD", got)
	}
	if got := ResolvePlatformDir("psx", "psx", map[string]string{"psx": "custom-ps"}); got != "custom-ps" {
		t.Fatalf("onion override psx -> %q, want custom-ps", got)
	}
	t.Setenv("ROMM_PLATFORM", "")
	if !KeepArchive("arcade") || !KeepArchive("fbneo") || KeepArchive("gba") {
		t.Fatal("unexpected KeepArchive behavior")
	}

	tmp := t.TempDir()
	esXML := `<?xml version="1.0"?>
<systemList>
  <system>
    <name>gba</name>
    <emulators>
      <emulator name="retroarch">
        <cores>
          <core default="true">mgba</core>
          <core>gpsp</core>
        </cores>
      </emulator>
    </emulators>
  </system>
</systemList>`
	esPath := filepath.Join(tmp, "es_systems.cfg")
	_ = os.WriteFile(esPath, []byte(esXML), 0o644)
	systems, err := ParseESSystems(esPath)
	if err != nil {
		t.Fatalf("ParseESSystems: %v", err)
	}
	if systems["gba"].DefaultCore != "mgba" || len(systems["gba"].Cores) != 2 {
		t.Fatalf("unexpected ES systems: %+v", systems)
	}

	cfgPath := filepath.Join(tmp, "system.cfg")
	_ = os.WriteFile(cfgPath, []byte("gba.core=gpsp\ngba[\"Emerald.gba\"].core=vbam\n"), 0o644)
	sysCfg := ParseSystemCfg(cfgPath)

	if c := ResolveCore("gba", "Emerald.gba", "", nil, systems, sysCfg); c != "vbam" {
		t.Fatalf("expected per-game core vbam, got %q", c)
	}
	if c := ResolveCore("gba", "Other.gba", "", nil, systems, sysCfg); c != "gpsp" {
		t.Fatalf("expected per-platform core gpsp, got %q", c)
	}
	if c := ResolveCore("gba", "Other.gba", "mgba", nil, systems, sysCfg); c != "mgba" {
		t.Fatalf("expected local override mgba, got %q", c)
	}
}

func TestGamelistAndBackupPruning(t *testing.T) {
	tmp := t.TempDir()
	gl := filepath.Join(tmp, "gamelist.xml")
	if err := UpsertGamelistEntry(gl, "Emerald.gba", "Pokemon Emerald", "RPG", "images/Emerald-image.png"); err != nil {
		t.Fatalf("UpsertGamelistEntry: %v", err)
	}
	if err := UpsertGamelistEntry(gl, "Emerald.gba", "Pokemon Emerald DX", "", ""); err != nil {
		t.Fatalf("UpsertGamelistEntry update: %v", err)
	}
	data, _ := os.ReadFile(gl)
	if !strings.Contains(string(data), "Pokemon Emerald DX") || !strings.Contains(string(data), "images/Emerald-image.png") {
		t.Fatalf("unexpected gamelist:\n%s", string(data))
	}
	if err := RemoveGamelistEntry(gl, "Emerald.gba"); err != nil {
		t.Fatalf("RemoveGamelistEntry: %v", err)
	}
	data, _ = os.ReadFile(gl)
	if strings.Contains(string(data), "Emerald.gba") {
		t.Fatalf("expected removed entry, got:\n%s", string(data))
	}

	src := filepath.Join(tmp, "Emerald.srm")
	bakDir := filepath.Join(tmp, ".backup")
	for i := 0; i < 4; i++ {
		_ = os.WriteFile(src, []byte{byte(i)}, 0o644)
		if _, err := BackupFile(src, bakDir, 2); err != nil {
			t.Fatalf("BackupFile: %v", err)
		}
	}
	entries, _ := os.ReadDir(bakDir)
	if len(entries) != 2 {
		t.Fatalf("expected 2 kept backups, got %d", len(entries))
	}
}

func TestLaunchGameStagesAndRestoresState(t *testing.T) {
	tmp := t.TempDir()
	romsDir := filepath.Join(tmp, "roms")
	statesDir := filepath.Join(tmp, "savestates")
	statePlatDir := filepath.Join(statesDir, "gba")
	_ = os.MkdirAll(filepath.Join(romsDir, "gba"), 0o755)
	_ = os.MkdirAll(statePlatDir, 0o755)

	romPath := filepath.Join(romsDir, "gba", "Emerald.gba")
	_ = os.WriteFile(romPath, []byte("ROM"), 0o644)

	autoPath := filepath.Join(statePlatDir, "Emerald.state.auto")
	_ = os.WriteFile(autoPath, []byte("OLD_AUTO"), 0o644)
	slot1Path := filepath.Join(statePlatDir, "Emerald.state1")
	_ = os.WriteFile(slot1Path, []byte("SLOT1_STATE"), 0o644)

	argsLog := filepath.Join(tmp, "args.txt")
	seenAuto := filepath.Join(tmp, "seen_auto.txt")
	fakeRunEmu := filepath.Join(tmp, "runemu.sh")
	script := "#!/bin/sh\necho \"$@\" > " + argsLog + "\ncat \"" + autoPath + "\" > " + seenAuto + "\nexit 143\n"
	if err := os.WriteFile(fakeRunEmu, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	slot := 1
	res, err := LaunchGame(LaunchOptions{
		RunEmuPath:    fakeRunEmu,
		RomPath:       romPath,
		Platform:      "gba",
		Core:          "mgba",
		SaveStatesDir: statesDir,
		RomStem:       "Emerald",
		StateSlot:     &slot,
		LoadStatePath: slot1Path,
		IsAutoState:   false,
	})
	if err != nil {
		t.Fatalf("LaunchGame: %v", err)
	}
	if !res.CleanExit || res.RawExitCode != 143 {
		t.Fatalf("expected clean exit 143, got %+v", res)
	}
	seen, _ := os.ReadFile(seenAuto)
	if string(seen) != "SLOT1_STATE" {
		t.Fatalf("expected runemu to see staged SLOT1_STATE, got %q", string(seen))
	}
	restored, _ := os.ReadFile(autoPath)
	if string(restored) != "OLD_AUTO" {
		t.Fatalf("expected OLD_AUTO restored, got %q", string(restored))
	}
	args, _ := os.ReadFile(argsLog)
	if !strings.Contains(string(args), "-autosave 1") || !strings.Contains(string(args), "-state_slot 1") {
		t.Fatalf("unexpected runemu args: %s", string(args))
	}
}

func TestBuildRetroArchAppendOverrides(t *testing.T) {
	hk := hotkeyConfig{hotkeyBtn: "10", exitBtn: "9", saveBtn: "5", loadBtn: "4"}
	out := buildRetroArchAppendOverrides("/storage/roms/savestates", "gba", 2, true, false, hk, true)
	checks := []string{
		`savestate_directory = "/storage/roms/savestates/gba"`,
		`savestate_auto_load = "true"`,
		`savestate_auto_save = "false"`,
		`state_slot = "2"`,
		`network_cmd_enable = "true"`,
		`network_cmd_port = "55355"`,
		`input_player1_joypad_index = "0"`,
		`input_enable_hotkey_btn = "10"`,
		`input_menu_toggle = "nul"`,
		`input_menu_toggle_btn = "nul"`,
		`quit_on_close_content = "1"`,
		`menu_show_quit_retroarch = "true"`,
		`quick_menu_show_save_load_state = "true"`,
		`quit_press_twice = "false"`,
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in overrides:\n%s", want, out)
		}
	}
}

func TestEvdevParseAndMenuTrigger(t *testing.T) {
	// Mix of real RG353V and RG35XX SP devices
	sample := `I: Bus=0019 Vendor=0000 Product=0000 Version=0000
N: Name="pwm-vibrator"
H: Handlers=event0

I: Bus=0019 Vendor=0000 Product=0000 Version=0000
N: Name="rk805 pwrkey"
H: Handlers=kbd event1

I: Bus=0018 Vendor=0000 Product=0000 Version=0000
N: Name="Hynitron cst3xx Touchscreen"
H: Handlers=event2

I: Bus=0019 Vendor=0001 Product=0001 Version=0100
N: Name="adc-keys-home"
H: Handlers=event3

I: Bus=0000 Vendor=0000 Product=0000 Version=0000
N: Name="rk817_int Headphones"
H: Handlers=event4

I: Bus=0019 Vendor=0001 Product=0001 Version=0100
N: Name="gpio-keys-control"
H: Handlers=js1 event6

I: Bus=0019 Vendor=0001 Product=0001 Version=0100
N: Name="gpio-keys-vol"
H: Handlers=kbd event7

I: Bus=0003 Vendor=1234 Product=5678 Version=0111
N: Name="InputPlumber Keyboard"
H: Handlers=sysrq kbd event8

I: Bus=0003 Vendor=054c Product=0ce6 Version=8111
N: Name="Sony Interactive Entertainment DualSense Wireless Controller"
H: Handlers=js2 event9

I: Bus=0003 Vendor=054c Product=0ce6 Version=8111
N: Name="Sony Interactive Entertainment DualSense Wireless Controller Motion Sensors"
H: Handlers=js3 event10

I: Bus=0003 Vendor=054c Product=0ce6 Version=8111
N: Name="Sony Interactive Entertainment DualSense Wireless Controller Touchpad"
H: Handlers=event11

I: Bus=0003 Vendor=484b Product=14df Version=0100
N: Name="H700 Gamepad"
H: Handlers=js0 event12
`
	paths := ParseGamepadEventPaths(sample)
	wantPaths := []string{"/dev/input/event3", "/dev/input/event6", "/dev/input/event8", "/dev/input/event9", "/dev/input/event12"}
	if strings.Join(paths, ",") != strings.Join(wantPaths, ",") {
		t.Fatalf("unexpected input paths:\n got: %+v\nwant: %+v", paths, wantPaths)
	}

	makeEv := func(code uint16, val int32) evdevEvent {
		var raw [inputEventSize64]byte
		binary.LittleEndian.PutUint16(raw[16:18], evKey)
		binary.LittleEndian.PutUint16(raw[18:20], code)
		binary.LittleEndian.PutUint32(raw[20:24], uint32(val))
		ev, ok := decodeInputEvent(raw[:])
		if !ok {
			t.Fatal("decodeInputEvent failed")
		}
		return ev
	}

	var st menuTriggerState
	t0 := time.Now()
	if !st.feed(makeEv(btnMode, 1), t0) {
		t.Fatal("expected standalone BTN_MODE (RG35XX SP M) to trigger menu")
	}
	// Debounced
	if st.feed(makeEv(btnMode, 1), t0.Add(100*time.Millisecond)) {
		t.Fatal("expected debounce within 450ms")
	}
	// RG353V F button via InputPlumber Keyboard (KEY_F1) and raw adc-keys-home (BTN_BACK)
	t1 := t0.Add(1 * time.Second)
	if !st.feed(makeEv(keyF1, 1), t1) {
		t.Fatal("expected KEY_F1 (RG353V F) to trigger menu")
	}
	t2 := t1.Add(1 * time.Second)
	if !st.feed(makeEv(btnBack, 1), t2) {
		t.Fatal("expected BTN_BACK (adc-keys-home F/Back) to trigger menu")
	}
	// Retroid / Odin / InputPlumber QuickAccess keys
	for i, code := range []uint16{keyHomepage, keyMenu, keyF15 + 1} {
		if !st.feed(makeEv(code, 1), t2.Add(time.Duration(i+1)*time.Second)) {
			t.Fatalf("expected special key %d to trigger menu", code)
		}
	}
	// Select-alias guard: BTN_SELECT + BTN_MODE emitted together on RG353V/Powkiddy MUST NOT trigger!
	t3 := t2.Add(10 * time.Second)
	if st.feed(makeEv(btnSelect, 1), t3) {
		t.Fatal("select alone should not trigger")
	}
	if st.feed(makeEv(btnMode, 1), t3.Add(5*time.Millisecond)) {
		t.Fatal("BTN_MODE paired with BTN_SELECT must NOT trigger menu")
	}
	// Select + X combo fallback
	if !st.feed(makeEv(btnNorth, 1), t3.Add(15*time.Millisecond)) {
		t.Fatal("expected Select+X fallback to trigger menu")
	}
	st.feed(makeEv(btnSelect, 0), t3.Add(50*time.Millisecond))

	// Deferred BTN_MODE cancelled if BTN_SELECT arrives 5ms later
	var dst menuTriggerState
	dst.deferMode = true
	t4 := t3.Add(2 * time.Second)
	if dst.feed(makeEv(btnMode, 1), t4) {
		t.Fatal("deferred BTN_MODE should wait for Select check")
	}
	dst.feed(makeEv(btnSelect, 1), t4.Add(5*time.Millisecond))
	if dst.flushPendingMode(t4.Add(40 * time.Millisecond)) {
		t.Fatal("pending BTN_MODE must be cancelled when BTN_SELECT arrives")
	}

	// L3 + R3 combo fallback
	t5 := t4.Add(2 * time.Second)
	if st.feed(makeEv(btnThumbL, 1), t5) {
		t.Fatal("L3 alone should not trigger")
	}
	if !st.feed(makeEv(btnThumbR, 1), t5.Add(10*time.Millisecond)) {
		t.Fatal("expected L3+R3 combo to trigger menu")
	}

	// Custom user-bound keycode
	var cst menuTriggerState
	cst.customCode = 240
	if !cst.feed(makeEv(240, 1), t5.Add(time.Second)) {
		t.Fatal("expected custom keycode 240 to trigger menu")
	}

	// Friendly button labels per device model
	if got := MenuButtonLabelForModel("Anbernic RG353V", 0); got != "F" {
		t.Fatalf("expected F for RG353V, got %q", got)
	}
	if got := MenuButtonLabelForModel("Anbernic RG35XX SP", 0); got != "M" {
		t.Fatalf("expected M for RG35XX SP, got %q", got)
	}
	if got := MenuButtonLabelForModel("Retroid Pocket 4", 0); got != "Menu" {
		t.Fatalf("expected Menu for Retroid, got %q", got)
	}
	if got := MenuButtonLabelForModel("Anbernic RG353V", keyF15+1); got != "F16" {
		t.Fatalf("expected F16 for custom keyF16, got %q", got)
	}
}

func TestRetroArchUDP(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()

	var mu sync.Mutex
	var cmds []string
	status := "PLAYING"
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, rerr := pc.ReadFrom(buf)
			if rerr != nil {
				return
			}
			cmd := strings.TrimSpace(string(buf[:n]))
			mu.Lock()
			cmds = append(cmds, cmd)
			st := status
			mu.Unlock()
			if cmd == "GET_STATUS" {
				_, _ = pc.WriteTo([]byte("GET_STATUS "+st+"\n"), addr)
			} else if cmd == "PAUSE_TOGGLE" {
				mu.Lock()
				if status == "PLAYING" {
					status = "PAUSED"
				} else {
					status = "PLAYING"
				}
				mu.Unlock()
			}
		}
	}()

	ra := NewRetroArchUDP(pc.LocalAddr().String())
	if err := ra.EnsurePaused(); err != nil {
		t.Fatal(err)
	}
	if err := ra.EnsurePlaying(); err != nil {
		t.Fatal(err)
	}
	_ = ra.StepStateSlot(0, 2)
	_ = ra.SaveState()
	_ = ra.LoadState()
	_ = ra.MenuToggle()
	_ = ra.Quit()
	time.Sleep(50 * time.Millisecond)

	// Verify SaveStateAndWait detects updated state file on disk
	tmp := t.TempDir()
	stPath := filepath.Join(tmp, "game.state")
	_ = os.WriteFile(stPath, []byte("OLD"), 0o644)
	prevMod, prevSize := statModAndSize(stPath)
	go func() {
		time.Sleep(80 * time.Millisecond)
		_ = os.WriteFile(stPath, []byte("NEW_STATE_BYTES"), 0o644)
	}()
	if !ra.SaveStateAndWait(stPath, prevMod, prevSize, time.Second) {
		t.Fatal("expected SaveStateAndWait to detect updated file")
	}

	mu.Lock()
	joined := strings.Join(cmds, ",")
	mu.Unlock()
	for _, want := range []string{"GET_STATUS", "PAUSE_TOGGLE", "STATE_SLOT_PLUS", "SAVE_STATE", "LOAD_STATE", "MENU_TOGGLE", "QUIT"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing UDP command %q in %s", want, joined)
		}
	}
}

func TestMergeRetroArchConfigDeduplicatesKeys(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, ".retroarch.cfg")
	existing := `input_player1_joypad_index = "0"
false = ""
menu_driver = "ozone"
state_slot = "gba /storage/roms/gba/Crash.gba mgba --autosave=0 --controllers= -p1index 0"
savestate_auto_load = "false"
savestate_auto_save = "false"
video_shader_enable = "true"
`
	if err := os.WriteFile(cfgPath, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	hk := hotkeyConfig{hotkeyBtn: "10", exitBtn: "9", saveBtn: "5", loadBtn: "4"}
	overrides := buildRetroArchAppendOverrides("/storage/roms/savestates", "gba", 0, true, false, hk, true)
	if err := mergeRetroArchConfig(cfgPath, overrides); err != nil {
		t.Fatalf("mergeRetroArchConfig: %v", err)
	}
	gotBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(gotBytes)
	if strings.Count(got, "savestate_auto_load =") != 1 {
		t.Fatalf("expected exactly 1 savestate_auto_load line, got:\n%s", got)
	}
	if !strings.Contains(got, `savestate_auto_load = "true"`) {
		t.Fatalf("expected savestate_auto_load = true, got:\n%s", got)
	}
	if strings.Count(got, "state_slot =") != 1 || !strings.Contains(got, `state_slot = "0"`) {
		t.Fatalf("expected single clean state_slot = 0, got:\n%s", got)
	}
	if strings.Contains(got, `false = ""`) {
		t.Fatalf("expected malformed false = \"\" stripped, got:\n%s", got)
	}
	if !strings.Contains(got, `menu_driver = "ozone"`) || !strings.Contains(got, `video_shader_enable = "true"`) {
		t.Fatalf("expected unrelated keys preserved, got:\n%s", got)
	}
}

func TestResolveInstalledCore(t *testing.T) {
	installed := map[string]bool{
		"mgba":           true,
		"gambatte":       true,
		"pcsx_rearmed32": true,
		"snes9x":         true,
	}
	cases := []struct {
		raw  string
		want string
	}{
		{"mgba", "mgba"},
		{"mGBA", "mgba"},
		{"gambatte_libretro.so", "gambatte"},
		{"pcsx_rearmed", "pcsx_rearmed32"},
		{"PCSX-ReARMed", "pcsx_rearmed32"},
		{"retroarch", ""},
		{"builtin", ""},
		{"argosy", ""},
		{"nonexistent_core", ""},
	}
	for _, tc := range cases {
		if got := ResolveInstalledCore(tc.raw, installed); got != tc.want {
			t.Fatalf("ResolveInstalledCore(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	if got := ResolveInstalledCore("pcsx_rearmed32", map[string]bool{"pcsx_rearmed": true}); got != "pcsx_rearmed" {
		t.Fatalf("ResolveInstalledCore(pcsx_rearmed32) = %q, want pcsx_rearmed", got)
	}
}

func TestReadCoreInfoAndNoiseFilter(t *testing.T) {
	tmp := t.TempDir()
	infoContent := `display_name = "Nintendo - Game Boy Advance (mGBA)"
display_version = "0.10-dev"
firmware_count = 2
firmware0_desc = "gba_bios.bin (GBA BIOS)"
firmware0_path = "gba_bios.bin"
firmware0_opt = "true"
firmware1_desc = "gb_bios.bin (GB BIOS)"
firmware1_path = "gb_bios.bin"
firmware1_opt = "true"
`
	if err := os.WriteFile(filepath.Join(tmp, "mgba_libretro.info"), []byte(infoContent), 0o644); err != nil {
		t.Fatal(err)
	}
	ci := ReadCoreInfo(tmp, "mgba")
	if ci.Version != "0.10-dev" || len(ci.Firmwares) != 2 || ci.Firmwares[0].Path != "gba_bios.bin" {
		t.Fatalf("unexpected CoreInfo: %+v", ci)
	}
	if v := ParseRetroArchVersion("RetroArch - Frontend for libretro\nVersion: 1.22.2 Dec 1 2026\n"); v != "1.22.2" {
		t.Fatalf("unexpected ParseRetroArchVersion: %q", v)
	}
	if shouldLogRetroArchLine(`[ERROR] [SoftFilter] Did not find config`, false) {
		t.Fatal("expected SoftFilter noise filtered in normal mode")
	}
	if shouldLogRetroArchLine(`[WARN] [Audio] Sink rate: foo`, false) {
		t.Fatal("expected Audio Sink rate noise filtered in normal mode")
	}
	if !shouldLogRetroArchLine(`[ERROR] [State] Failed to load state`, false) {
		t.Fatal("expected State failure logged in normal mode")
	}
}

func TestLookupCoreBIOSSpecAndTempOverride(t *testing.T) {
	cases := []struct {
		core string
		key  string
		hle  string
		off  string
	}{
		{"mgba", "mgba_use_bios", "OFF", "ON"},
		{"gpsp", "gpsp_bios", "builtin", "official"},
		{"vba_next", "vbanext_bios", "disabled", "enabled"},
		{"gambatte", "gambatte_gb_bootloader", "disabled", "enabled"},
		{"pcsx_rearmed", "pcsx_rearmed_bios", "hle", "auto"},
		{"pcsx_rearmed32", "pcsx_rearmed_bios", "hle", "auto"},
		{"genesis_plus_gx", "genesis_plus_gx_bios", "disabled", "enabled"},
		{"flycast", "reicast_hle_bios", "enabled", "disabled"},
		{"desmume", "desmume_use_external_bios", "disabled", "enabled"},
		{"desmume2015", "desmume_use_external_bios", "disabled", "enabled"},
	}
	for _, tc := range cases {
		spec, ok := LookupCoreBIOSSpec(tc.core)
		if !ok {
			t.Fatalf("expected HLE spec for %q", tc.core)
		}
		if spec.OptionKey != tc.key || spec.HLEVal != tc.hle || spec.OfficialVal != tc.off {
			t.Fatalf("unexpected spec for %q: %+v", tc.core, spec)
		}
	}
	if CoreSupportsHLE("swanstation") {
		t.Fatal("expected swanstation not marked HLE-toggleable")
	}

	tmp := t.TempDir()
	optPath := filepath.Join(tmp, "mGBA.opt")
	orig := "mgba_skip_bios = \"OFF\"\nmgba_use_bios = \"ON\"\n"
	if err := os.WriteFile(optPath, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	restore := applyTemporaryOptOverride(optPath, "mgba_use_bios", "OFF")
	if restore == nil {
		t.Fatal("expected restore func")
	}
	modified, _ := os.ReadFile(optPath)
	if !strings.Contains(string(modified), `mgba_use_bios = "OFF"`) {
		t.Fatalf("expected temp override applied, got %q", string(modified))
	}
	restore()
	after, _ := os.ReadFile(optPath)
	if string(after) != orig {
		t.Fatalf("expected exact original .opt restored, got %q", string(after))
	}
}

func TestInGameMenuDisablesAutoSaveAndSizeMismatchParsing(t *testing.T) {
	hk := hotkeyConfig{hotkeyBtn: "10", exitBtn: "9", saveBtn: "5", loadBtn: "4"}
	// Even if autoSave=true is passed, inGameMenuEnabled=true must disable RetroArch auto-save on quit.
	out := buildRetroArchAppendOverrides("/storage/roms/savestates", "gb", 0, true, true, hk, true)
	if !strings.Contains(out, `savestate_auto_save = "false"`) {
		t.Fatalf("expected savestate_auto_save = false with in-game menu enabled:\n%s", out)
	}
	if n, ok := parseLoadedStateBytes(`[INFO] [State] Loading state "/storage/roms/savestates/gb/Adventure Island.state.auto", 26912 bytes.`); !ok || n != 26912 {
		t.Fatalf("expected 26912 parsed, got n=%d ok=%v", n, ok)
	}
	if n, ok := parseCoreStateRAMBytes(`[INFO] [State] Saving state "RAM", 202840 bytes.`); !ok || n != 202840 {
		t.Fatalf("expected 202840 parsed, got n=%d ok=%v", n, ok)
	}
}

func TestCopyFileAtomicPreserveTimeAndHelpers(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src.state")
	dst := filepath.Join(tmp, "dst.state")
	wantTime := time.Date(2026, 5, 10, 12, 30, 0, 0, time.UTC)
	if err := os.WriteFile(src, []byte("STATE_DATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(src, wantTime, wantTime); err != nil {
		t.Fatal(err)
	}
	if err := CopyFileAtomicPreserveTime(src, dst); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Equal(wantTime) {
		t.Fatalf("expected preserved ModTime %v, got %v", wantTime, fi.ModTime())
	}
	if sk, ok := canonicalStateSlotKey("Game.state", "Game"); !ok || sk != "slot0" {
		t.Fatalf("expected slot0, got sk=%q ok=%v", sk, ok)
	}
	if sk, ok := canonicalStateSlotKey("Game.state.auto", "Game"); !ok || sk != "auto" {
		t.Fatalf("expected auto, got sk=%q ok=%v", sk, ok)
	}
	if sk, ok := canonicalStateSlotKey("Game.state3", "Game"); !ok || sk != "slot3" {
		t.Fatalf("expected slot3, got sk=%q ok=%v", sk, ok)
	}
	if _, ok := canonicalStateSlotKey("Game.state.png", "Game"); ok {
		t.Fatal("expected .png ignored")
	}
	if !isBatterySaveFile("Game.srm", "Game") || isBatterySaveFile("Game.srm.png", "Game") {
		t.Fatal("unexpected isBatterySaveFile result")
	}
}
