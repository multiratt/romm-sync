package platform

import "testing"

func mapStat(paths ...string) func(string) bool {
	m := make(map[string]bool, len(paths))
	for _, p := range paths {
		m[p] = true
	}
	return func(p string) bool { return m[p] }
}

func mapEnv(kv map[string]string) func(string) string {
	return func(k string) string { return kv[k] }
}

func mapFiles(files map[string]string) func(string) string {
	return func(p string) string { return files[p] }
}

func TestDetectExplicitOverride(t *testing.T) {
	cases := []struct {
		envVal  string
		wantID  string
		wantKey string
	}{
		{"rocknix", IDROCKNIX, "rocknix"},
		{"knulli", IDKnulli, "knulli"},
		{"batocera", IDBatocera, "knulli"},
		{"arkos", IDArkOS, "arkos"},
		{"dArkOS", IDArkOS, "arkos"},
		{"muos", IDMuOS, "muos"},
		{"nextui", IDNextUI, "nextui"},
		{"trimui", IDNextUI, "nextui"},
		{"onion", IDOnion, "onion"},
		{"allium", IDAllium, "onion"},
		{"minui", IDMinUI, "onion"},
		{"spruce", IDSpruce, "onion"},
		{"koriki", IDKoriki, "onion"},
		{"anbernic", IDAnbernicStock, "anbernic"},
	}
	for _, tc := range cases {
		p := DetectWith(Env{Getenv: mapEnv(map[string]string{"ROMM_PLATFORM": tc.envVal})})
		if p.ID != tc.wantID || p.AssetKey != tc.wantKey {
			t.Errorf("ROMM_PLATFORM=%q -> id=%q asset=%q, want %q/%q", tc.envVal, p.ID, p.AssetKey, tc.wantID, tc.wantKey)
		}
	}
}

func TestDetectOSReleaseAndSignatures(t *testing.T) {
	// muOS via os-release + dual-SD selection
	mu := DetectWith(Env{
		AppDir:   "/mnt/sdcard/MUOS/application/RomM-Sync",
		ReadFile: mapFiles(map[string]string{"/etc/os-release": "NAME=\"MustardOS\"\nID=muos\n"}),
		Stat:     mapStat("/mnt/sdcard/ROMS", "/mnt/mmc/MUOS/bios", "/mnt/mmc/MUOS/save/state"),
	})
	if mu.ID != IDMuOS || mu.RomsDir != "/mnt/sdcard/ROMS" || mu.BIOSDir != "/mnt/mmc/MUOS/bios" {
		t.Fatalf("unexpected muOS profile: %+v", mu)
	}

	// Knulli via signature
	kn := DetectWith(Env{
		Stat: mapStat("/usr/share/knulli"),
	})
	if kn.ID != IDKnulli || kn.RomsDir != "/userdata/roms" || kn.BIOSDir != "/userdata/bios" || !kn.GamelistSupport {
		t.Fatalf("unexpected Knulli profile: %+v", kn)
	}

	// ArkOS dual-SD via /roms2/ports
	ark := DetectWith(Env{
		Stat: mapStat("/home/ark/.config/retroarch", "/roms2/ports", "/usr/local/bin/retroarch"),
	})
	if ark.ID != IDArkOS || ark.RomsDir != "/roms2" || ark.RetroArchBin != "/usr/local/bin/retroarch" {
		t.Fatalf("unexpected ArkOS profile: %+v", ark)
	}

	// ROCKNIX dual-SD via app placement
	rk := DetectWith(Env{
		AppDir: "/games-external/roms/ports/RomM-Sync",
		Stat:   mapStat("/usr/bin/runemu.sh", "/games-external/roms"),
	})
	if rk.ID != IDROCKNIX || rk.RomsDir != "/games-external/roms" || rk.LauncherPath != "/usr/bin/runemu.sh" {
		t.Fatalf("unexpected ROCKNIX profile: %+v", rk)
	}

	// NextUI / TrimUI via signature
	nx := DetectWith(Env{
		Stat: mapStat("/mnt/SDCARD/.system"),
	})
	if nx.ID != IDNextUI || nx.RomsDir != "/mnt/SDCARD/Roms" || nx.AssetKey != "nextui" || len(nx.JoypadDirs) == 0 {
		t.Fatalf("unexpected NextUI profile: %+v", nx)
	}

	// Onion OS via signature + platform folder aliases
	on := DetectWith(Env{
		Stat: mapStat("/mnt/SDCARD/RetroArch/.retroarch"),
	})
	if on.ID != IDOnion || on.AssetKey != "onion" || on.PlatformAliases["psx"] != "PS" || on.GamelistSupport {
		t.Fatalf("unexpected Onion profile: %+v", on)
	}

	// Anbernic Stock OS dual-SD detection
	anb := DetectWith(Env{
		AppDir: "/mnt/sdcard/Roms/APPS/RomM-Sync",
		Stat:   mapStat("/mnt/mmc/anbernic", "/mnt/sdcard/Roms"),
	})
	if anb.ID != IDAnbernicStock || anb.RomsDir != "/mnt/sdcard/Roms" || anb.PlatformAliases["megadrive"] != "MD" {
		t.Fatalf("unexpected Anbernic Stock profile: %+v", anb)
	}

	// Default fallback preserves ROCKNIX compatibility
	def := DetectWith(Env{})
	if def.ID != IDROCKNIX || def.RomsDir != "/storage/roms" {
		t.Fatalf("unexpected default profile: %+v", def)
	}
}
