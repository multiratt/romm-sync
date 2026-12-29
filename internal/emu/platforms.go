package emu

import "strings"

// RomMToPlatformDir maps RomM platform slugs (slug or fs_slug) to standard ROM folder names.
var RomMToPlatformDir = map[string]string{
	"3do":                        "3do",
	"3ds":                        "3ds",
	"acpc":                       "amstradcpc",
	"amiga":                      "amiga",
	"amigacd32":                  "amigacd32",
	"arcade":                     "arcade",
	"arduboy":                    "arduboy",
	"atari-st":                   "atarist",
	"atari2600":                  "atari2600",
	"atari5200":                  "atari5200",
	"atari7800":                  "atari7800",
	"atari800":                   "atari800",
	"atari8bit":                  "atari800",
	"c128":                       "c128",
	"c16":                        "c16",
	"c64":                        "c64",
	"colecovision":               "coleco",
	"cps1":                       "cps1",
	"cps2":                       "cps2",
	"cps3":                       "cps3",
	"dc":                         "dreamcast",
	"dos":                        "pc",
	"dreamcast":                  "dreamcast",
	"fairchild-channel-f":        "channelf",
	"famicom":                    "famicom",
	"fbneo":                      "fbneo",
	"fds":                        "fds",
	"g-and-w":                    "gameandwatch",
	"gamegear":                   "gamegear",
	"gb":                         "gb",
	"gamecube":                   "gamecube",
	"gba":                        "gba",
	"gbc":                        "gbc",
	"gc":                         "gamecube",
	"genesis":                    "megadrive",
	"intellivision":              "intellivision",
	"j2me":                       "j2me",
	"jaguar":                     "atarijaguar",
	"lynx":                       "atarilynx",
	"mame":                       "mame",
	"mega-duck-slash-cougar-boy": "megaduck",
	"megadrive":                  "megadrive",
	"msx":                        "msx",
	"msx2":                       "msx2",
	"n64":                        "n64",
	"nds":                        "nds",
	"nintendo-ds":                "nds",
	"nintendo-3ds":               "3ds",
	"nintendo-64":                "n64",
	"nintendo-switch":            "switch",
	"neo-geo-cd":                 "neocd",
	"neo-geo-pocket":             "ngp",
	"neo-geo-pocket-color":       "ngpc",
	"neogeo":                     "neogeo",
	"neogeoaes":                  "neogeo",
	"neogeomvs":                  "neogeo",
	"nes":                        "nes",
	"ngc":                        "gamecube",
	"odyssey":                    "odyssey",
	"openbor":                    "openbor",
	"pc-8000":                    "pc88",
	"pc-9800-series":             "pc98",
	"pc-fx":                      "pcfx",
	"pcengine":                   "pcengine",
	"pcenginecd":                 "pcenginecd",
	"philips-cd-i":               "cdi",
	"pico":                       "pico-8",
	"pico-8":                     "pico-8",
	"pokemon-mini":               "pokemini",
	"ps1":                        "psx",
	"ps2":                        "ps2",
	"ps3":                        "ps3",
	"psp":                        "psp",
	"psvita":                     "psvita",
	"psx":                        "psx",
	"saturn":                     "saturn",
	"scummvm":                    "scummvm",
	"sega32":                     "sega32x",
	"sega32x":                    "sega32x",
	"segacd":                     "segacd",
	"sfam":                       "snes",
	"sg1000":                     "sg-1000",
	"sharp-x68000":               "x68000",
	"sms":                        "mastersystem",
	"snes":                       "snes",
	"supergrafx":                 "sgfx",
	"supervision":                "supervision",
	"switch":                     "switch",
	"tg16":                       "pcengine",
	"tic-80":                     "tic-80",
	"turbografx-cd":              "pcenginecd",
	"vectrex":                    "vectrex",
	"vic20":                      "vic20",
	"videopac":                   "videopac",
	"virtualboy":                 "virtualboy",
	"vita":                       "psvita",
	"wii":                        "wii",
	"wiiu":                       "wiiu",
	"wonderswan":                 "wonderswan",
	"wonderswan-color":           "wonderswancolor",
	"x1":                         "x1",
	"xbox":                       "xbox",
	"xbox360":                    "xbox360",
	"zx81":                       "zx81",
	"zxs":                        "zxspectrum",
}

// ArchiveKeepPlatforms MUST keep .zip ROMs compressed (arcade ROM sets, NeoGeo, FBNeo, etc.).
var ArchiveKeepPlatforms = map[string]bool{
	"arcade": true,
	"mame":   true,
	"fbneo":  true,
	"neogeo": true,
	"cps1":   true,
	"cps2":   true,
	"cps3":   true,
}

func ResolvePlatformDir(slug, fsSlug string, overrides map[string]string) string {
	s := strings.ToLower(strings.TrimSpace(slug))
	fs := strings.ToLower(strings.TrimSpace(fsSlug))
	if overrides != nil {
		if v := strings.TrimSpace(overrides[s]); v != "" {
			return v
		}
		if fs != "" {
			if v := strings.TrimSpace(overrides[fs]); v != "" {
				return v
			}
		}
	}
	if v, ok := RomMToPlatformDir[s]; ok {
		return v
	}
	if fs != "" {
		if v, ok := RomMToPlatformDir[fs]; ok {
			return v
		}
		return fs
	}
	return s
}

func KeepArchive(platformDir string) bool {
	return ArchiveKeepPlatforms[strings.ToLower(strings.TrimSpace(platformDir))]
}

// ResolvePlatformDirWithProfile resolves a platform folder name using explicit user overrides
// first, then CFW profile aliases, then RomMToPlatformDir defaults.
func ResolvePlatformDirWithProfile(slug, fsSlug string, userOverrides, profileAliases map[string]string) string {
	s := strings.ToLower(strings.TrimSpace(slug))
	fs := strings.ToLower(strings.TrimSpace(fsSlug))
	if userOverrides != nil {
		if v := strings.TrimSpace(userOverrides[s]); v != "" {
			return v
		}
		if fs != "" {
			if v := strings.TrimSpace(userOverrides[fs]); v != "" {
				return v
			}
		}
	}
	if profileAliases != nil {
		if v := strings.TrimSpace(profileAliases[s]); v != "" {
			return v
		}
		if fs != "" {
			if v := strings.TrimSpace(profileAliases[fs]); v != "" {
				return v
			}
		}
	}
	return ResolvePlatformDir(slug, fsSlug, nil)
}
