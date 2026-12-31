package platform

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	IDROCKNIX  = "rocknix"
	IDKnulli   = "knulli"
	IDBatocera = "batocera"
	IDArkOS    = "arkos"
	IDMuOS          = "muos"
	IDNextUI        = "nextui"
	IDOnion         = "onion"
	IDAllium        = "allium"
	IDMinUI         = "minui"
	IDSpruce        = "spruce"
	IDKoriki        = "koriki"
	IDAnbernicStock = "anbernic"
)

// Profile describes host CFW paths, launcher behavior, and updater asset matching.
type Profile struct {
	ID              string
	DisplayName     string
	AssetKey        string
	RomsDir         string
	SaveStatesDir   string
	BIOSDir         string
	LauncherPath    string
	RetroArchBin    string
	RetroArch32Bin  string
	RetroArchCfg    string
	CoresDirs       []string
	ESSystemsPaths  []string
	JoypadDirs      []string
	ControllerDB    string
	PlatformAliases map[string]string
	GamelistSupport bool
}

// Env abstracts host filesystem/env probing so detection rules are unit-testable.
type Env struct {
	AppDir    string
	Getenv    func(string) string
	Stat      func(string) bool
	ReadFile  func(string) string
}

func defaultEnv(appDir string) Env {
	return Env{
		AppDir: appDir,
		Getenv: os.Getenv,
		Stat: func(p string) bool {
			_, err := os.Stat(p)
			return err == nil
		},
		ReadFile: func(p string) string {
			b, err := os.ReadFile(p)
			if err != nil {
				return ""
			}
			return string(b)
		},
	}
}

// Detect returns the detected CFW profile for the current host.
func Detect() Profile {
	return DetectForApp(os.Getenv("ROMM_APP_DIR"))
}

// DetectForApp returns the detected CFW profile using appDir as a dual-SD placement hint.
func DetectForApp(appDir string) Profile {
	return DetectWith(defaultEnv(appDir))
}

// DetectWith selects a CFW profile deterministically using explicit env override,
// /etc/os-release metadata, and CFW signature files/directories.
func DetectWith(env Env) Profile {
	if env.Getenv == nil {
		env.Getenv = func(string) string { return "" }
	}
	if env.Stat == nil {
		env.Stat = func(string) bool { return false }
	}
	if env.ReadFile == nil {
		env.ReadFile = func(string) string { return "" }
	}

	// 1. Explicit override (also set by each CFW launcher script).
	switch normalizeID(env.Getenv("ROMM_PLATFORM")) {
	case IDOnion:
		return onionFamilyProfile(IDOnion, "Onion OS")
	case IDAllium:
		return onionFamilyProfile(IDAllium, "Allium")
	case IDMinUI:
		return onionFamilyProfile(IDMinUI, "MinUI")
	case IDSpruce:
		return onionFamilyProfile(IDSpruce, "spruce")
	case IDKoriki:
		return onionFamilyProfile(IDKoriki, "Koriki")
	case IDAnbernicStock:
		return anbernicStockProfile(env)
	case IDNextUI:
		return nextUIProfile(env)
	case IDMuOS:
		return muOSProfile(env)
	case IDKnulli:
		return knulliProfile(env, IDKnulli, "Knulli")
	case IDBatocera:
		return knulliProfile(env, IDBatocera, "Batocera")
	case IDArkOS:
		return arkOSProfile(env)
	case IDROCKNIX:
		return rocknixProfile(env)
	}

	// 2. /etc/os-release identification.
	osRel := strings.ToLower(env.ReadFile("/etc/os-release"))
	if strings.Contains(osRel, "onion") {
		return onionFamilyProfile(IDOnion, "Onion OS")
	}
	if strings.Contains(osRel, "allium") {
		return onionFamilyProfile(IDAllium, "Allium")
	}
	if strings.Contains(osRel, "spruce") {
		return onionFamilyProfile(IDSpruce, "spruce")
	}
	if strings.Contains(osRel, "koriki") {
		return onionFamilyProfile(IDKoriki, "Koriki")
	}
	if strings.Contains(osRel, "nextui") || strings.Contains(osRel, "trimui") {
		return nextUIProfile(env)
	}
	if strings.Contains(osRel, "muos") || strings.Contains(osRel, "mustardos") {
		return muOSProfile(env)
	}
	if strings.Contains(osRel, "knulli") {
		return knulliProfile(env, IDKnulli, "Knulli")
	}
	if strings.Contains(osRel, "batocera") {
		return knulliProfile(env, IDBatocera, "Batocera")
	}
	if strings.Contains(osRel, "arkos") || strings.Contains(osRel, "darkos") {
		return arkOSProfile(env)
	}
	if strings.Contains(osRel, "rocknix") {
		return rocknixProfile(env)
	}

	// 3. Filesystem signatures.
	if env.Stat("/mnt/SDCARD/.tmp_update/onion") || env.Stat("/mnt/SDCARD/RetroArch/.retroarch") {
		return onionFamilyProfile(IDOnion, "Onion OS")
	}
	if env.Stat("/mnt/SDCARD/.allium") {
		return onionFamilyProfile(IDAllium, "Allium")
	}
	if env.Stat("/mnt/mmc/anbernic") || (env.Stat("/mnt/mmc/Roms") && !env.Stat("/mnt/mmc/MUOS")) {
		return anbernicStockProfile(env)
	}
	if env.Stat("/mnt/SDCARD/.system") || env.Stat("/usr/trimui") {
		return nextUIProfile(env)
	}
	if env.Stat("/opt/muos") || env.Stat("/mnt/mmc/MUOS") {
		return muOSProfile(env)
	}
	if env.Stat("/usr/share/knulli") || env.Stat("/etc/knulli-version") {
		return knulliProfile(env, IDKnulli, "Knulli")
	}
	if env.Stat("/userdata/system/batocera.conf") || env.Stat("/usr/share/batocera") {
		if strings.Contains(strings.ToLower(env.ReadFile("/boot/boot.conf")), "knulli") {
			return knulliProfile(env, IDKnulli, "Knulli")
		}
		return knulliProfile(env, IDBatocera, "Batocera")
	}
	if env.Stat("/home/ark/.config/retroarch") || env.Stat("/usr/local/bin/perfmax") {
		return arkOSProfile(env)
	}
	if env.Stat("/usr/bin/runemu.sh") || env.Stat("/storage/.config/system/configs/system.cfg") {
		return rocknixProfile(env)
	}

	// 4. Safe default preserving backward compatibility with existing ROCKNIX installs.
	return rocknixProfile(env)
}

func normalizeID(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "rocknix":
		return IDROCKNIX
	case "knulli":
		return IDKnulli
	case "batocera":
		return IDBatocera
	case "arkos", "darkos":
		return IDArkOS
	case "muos", "mustardos":
		return IDMuOS
	case "nextui", "trimui":
		return IDNextUI
	case "onion", "onionos":
		return IDOnion
	case "allium":
		return IDAllium
	case "minui":
		return IDMinUI
	case "spruce", "sprigui", "twigui":
		return IDSpruce
	case "koriki":
		return IDKoriki
	case "anbernic", "stock":
		return IDAnbernicStock
	default:
		return ""
	}
}

func rocknixProfile(env Env) Profile {
	romsDir := "/storage/roms"
	if strings.HasPrefix(filepath.ToSlash(env.AppDir), "/games-external/") && env.Stat("/games-external/roms") {
		romsDir = "/games-external/roms"
	} else if strings.HasPrefix(filepath.ToSlash(env.AppDir), "/games-internal/") && env.Stat("/games-internal/roms") {
		romsDir = "/games-internal/roms"
	}
	return Profile{
		ID:              IDROCKNIX,
		DisplayName:     "ROCKNIX",
		AssetKey:        "rocknix",
		RomsDir:         romsDir,
		SaveStatesDir:   filepath.Join(romsDir, "savestates"),
		BIOSDir:         filepath.Join(romsDir, "bios"),
		LauncherPath:    "/usr/bin/runemu.sh",
		RetroArchBin:    "/usr/bin/retroarch",
		RetroArch32Bin:  "/usr/bin/retroarch32",
		RetroArchCfg:    "/storage/.config/retroarch/retroarch.cfg",
		// Prefer OS-bundled Mali/GLES cores (/tmp/cores) over generic desktop Buildbot downloads.
		CoresDirs:       []string{"/tmp/cores", "/storage/.config/retroarch/cores"},
		ESSystemsPaths:  []string{"/storage/.config/emulationstation/es_systems.cfg", "/etc/emulationstation/es_systems.cfg"},
		JoypadDirs:      []string{"/tmp/joypads"},
		ControllerDB:    "/storage/.config/SDL-GameControllerDB/gamecontrollerdb.txt",
		GamelistSupport: true,
	}
}

func knulliProfile(_ Env, id, displayName string) Profile {
	return Profile{
		ID:              id,
		DisplayName:     displayName,
		AssetKey:        "knulli",
		RomsDir:         "/userdata/roms",
		SaveStatesDir:   "/userdata/saves",
		BIOSDir:         "/userdata/bios",
		LauncherPath:    "",
		RetroArchBin:    "/usr/bin/retroarch",
		RetroArch32Bin:  "/usr/bin/retroarch32",
		RetroArchCfg:    "/userdata/system/configs/retroarch/retroarch.cfg",
		CoresDirs:       []string{"/userdata/system/configs/retroarch/cores", "/usr/lib/libretro"},
		ESSystemsPaths:  []string{"/userdata/system/configs/emulationstation/es_systems.cfg", "/usr/share/emulationstation/es_systems.cfg"},
		JoypadDirs:      []string{"/userdata/system/configs/retroarch/autoconfig", "/tmp/joypads"},
		ControllerDB:    "/userdata/system/configs/SDL-GameControllerDB/gamecontrollerdb.txt",
		GamelistSupport: true,
	}
}

func arkOSProfile(env Env) Profile {
	romsDir := "/roms"
	appSlash := filepath.ToSlash(env.AppDir)
	if strings.HasPrefix(appSlash, "/roms2/") || (env.Stat("/roms2/ports") && !strings.HasPrefix(appSlash, "/roms/")) {
		romsDir = "/roms2"
	}
	raBin := "/usr/local/bin/retroarch"
	if !env.Stat(raBin) && env.Stat("/usr/bin/retroarch") {
		raBin = "/usr/bin/retroarch"
	}
	return Profile{
		ID:              IDArkOS,
		DisplayName:     "ArkOS",
		AssetKey:        "arkos",
		RomsDir:         romsDir,
		SaveStatesDir:   filepath.Join(romsDir, "savestates"),
		BIOSDir:         filepath.Join(romsDir, "bios"),
		LauncherPath:    "",
		RetroArchBin:    raBin,
		RetroArch32Bin:  "/usr/local/bin/retroarch32",
		RetroArchCfg:    "/home/ark/.config/retroarch/retroarch.cfg",
		CoresDirs:       []string{"/home/ark/.config/retroarch/cores", "/home/ark/.config/retroarch32/cores"},
		ESSystemsPaths:  []string{"/etc/emulationstation/es_systems.cfg"},
		JoypadDirs:      []string{"/home/ark/.config/retroarch/autoconfig", "/tmp/joypads"},
		ControllerDB:    "/roms/ports/PortMaster/gamecontrollerdb.txt",
		GamelistSupport: true,
	}
}

func muOSProfile(env Env) Profile {
	sdRoot := "/mnt/mmc"
	appSlash := filepath.ToSlash(env.AppDir)
	if strings.HasPrefix(appSlash, "/mnt/sdcard/") || (env.Stat("/mnt/sdcard/ROMS") && !strings.HasPrefix(appSlash, "/mnt/mmc/")) {
		sdRoot = "/mnt/sdcard"
	}
	biosDir := filepath.Join(sdRoot, "MUOS", "bios")
	if !env.Stat(biosDir) && env.Stat("/mnt/mmc/MUOS/bios") {
		biosDir = "/mnt/mmc/MUOS/bios"
	}
	statesDir := filepath.Join(sdRoot, "MUOS", "save", "state")
	if !env.Stat(statesDir) && env.Stat("/mnt/mmc/MUOS/save/state") {
		statesDir = "/mnt/mmc/MUOS/save/state"
	}
	return Profile{
		ID:              IDMuOS,
		DisplayName:     "muOS",
		AssetKey:        "muos",
		RomsDir:         filepath.Join(sdRoot, "ROMS"),
		SaveStatesDir:   statesDir,
		BIOSDir:         biosDir,
		LauncherPath:    "",
		RetroArchBin:    "/usr/bin/retroarch",
		RetroArch32Bin:  "/usr/bin/retroarch32",
		RetroArchCfg:    "/mnt/mmc/MUOS/retroarch/retroarch.cfg",
		CoresDirs:       []string{"/mnt/mmc/MUOS/core", "/mnt/sdcard/MUOS/core", "/usr/lib/libretro"},
		ESSystemsPaths:  nil,
		JoypadDirs:      []string{"/mnt/mmc/MUOS/retroarch/autoconfig", "/tmp/joypads"},
		ControllerDB:    "/opt/muos/device/current/control/gamecontrollerdb.txt",
		GamelistSupport: false,
	}
}

func nextUIProfile(_ Env) Profile {
	return Profile{
		ID:              IDNextUI,
		DisplayName:     "NextUI / TrimUI",
		AssetKey:        "nextui",
		RomsDir:         "/mnt/SDCARD/Roms",
		SaveStatesDir:   "/mnt/SDCARD/Saves",
		BIOSDir:         "/mnt/SDCARD/Bios",
		LauncherPath:    "",
		RetroArchBin:    "/usr/bin/retroarch",
		RetroArch32Bin:  "",
		RetroArchCfg:    "/mnt/SDCARD/.config/retroarch/retroarch.cfg",
		CoresDirs:       []string{"/mnt/SDCARD/Cores", "/usr/trimui/lib/libretro", "/usr/lib/libretro"},
		ESSystemsPaths:  nil,
		JoypadDirs:      []string{"/mnt/SDCARD/.config/retroarch/autoconfig", "/tmp/joypads"},
		ControllerDB:    "/mnt/SDCARD/Tools/gamecontrollerdb.txt",
		GamelistSupport: false,
	}
}

func onionFamilyProfile(id, displayName string) Profile {
	return Profile{
		ID:             id,
		DisplayName:    displayName,
		AssetKey:       "onion",
		RomsDir:        "/mnt/SDCARD/Roms",
		SaveStatesDir:  "/mnt/SDCARD/Saves/CurrentProfile/states",
		BIOSDir:        "/mnt/SDCARD/BIOS",
		LauncherPath:   "",
		RetroArchBin:   "/mnt/SDCARD/RetroArch/retroarch",
		RetroArch32Bin: "/mnt/SDCARD/RetroArch/retroarch",
		RetroArchCfg:   "/mnt/SDCARD/RetroArch/.retroarch/retroarch.cfg",
		CoresDirs:      []string{"/mnt/SDCARD/RetroArch/.retroarch/cores"},
		ESSystemsPaths: nil,
		JoypadDirs:     []string{"/mnt/SDCARD/RetroArch/.retroarch/autoconfig", "/tmp/joypads"},
		ControllerDB:   "/mnt/SDCARD/RetroArch/.retroarch/gamecontrollerdb.txt",
		PlatformAliases: map[string]string{
			"gb":        "GB",
			"gbc":       "GBC",
			"gba":       "GBA",
			"nes":       "FC",
			"snes":      "SFC",
			"megadrive": "MD",
			"genesis":   "MD",
			"psx":       "PS",
			"gamegear":  "GG",
			"pce":       "PCE",
			"ngp":       "NGP",
			"ngpc":      "NGPC",
			"sms":       "MS",
		},
		GamelistSupport: false,
	}
}

func anbernicStockProfile(env Env) Profile {
	sdRoot := "/mnt/mmc"
	appSlash := filepath.ToSlash(env.AppDir)
	if strings.HasPrefix(appSlash, "/mnt/sdcard/") || (env.Stat("/mnt/sdcard/Roms") && !strings.HasPrefix(appSlash, "/mnt/mmc/")) {
		sdRoot = "/mnt/sdcard"
	}
	return Profile{
		ID:             IDAnbernicStock,
		DisplayName:    "Anbernic Stock OS",
		AssetKey:       "anbernic",
		RomsDir:        filepath.Join(sdRoot, "Roms"),
		SaveStatesDir:  filepath.Join(sdRoot, "saves_RA", "states"),
		BIOSDir:        filepath.Join(sdRoot, "Roms", "BIOS"),
		LauncherPath:   "",
		RetroArchBin:   "/usr/bin/retroarch",
		RetroArch32Bin: "/usr/bin/retroarch32",
		RetroArchCfg:   "/.config/retroarch/retroarch.cfg",
		CoresDirs:      []string{"/.config/retroarch/cores", "/usr/lib/libretro"},
		ESSystemsPaths: nil,
		JoypadDirs:     []string{"/.config/retroarch/autoconfig", "/tmp/joypads"},
		ControllerDB:   "/mnt/mmc/Roms/APPS/gamecontrollerdb.txt",
		PlatformAliases: map[string]string{
			"gb":        "GB",
			"gbc":       "GBC",
			"gba":       "GBA",
			"nes":       "FC",
			"snes":      "SFC",
			"megadrive": "MD",
			"genesis":   "MD",
			"psx":       "PS",
			"n64":       "N64",
			"psp":       "PSP",
			"nds":       "NDS",
			"dreamcast": "DC",
		},
		GamelistSupport: false,
	}
}
