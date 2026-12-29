package emu

import "strings"

// DefaultCores provides sensible RetroArch libretro defaults shared across ROCKNIX and Android.
var DefaultCores = map[string]string{
	"3do":             "opera",
	"3ds":             "citra",
	"amstradcpc":      "cap32",
	"arcade":          "fbneo",
	"arduboy":         "arduous",
	"atari2600":       "stella",
	"atari5200":       "a5200",
	"atari7800":       "prosystem",
	"atari800":        "atari800",
	"atarilynx":       "handy",
	"atarist":         "hatari",
	"c64":             "vice_x64",
	"coleco":          "bluemsx",
	"cps1":            "fbneo",
	"cps2":            "fbneo",
	"cps3":            "fbneo",
	"dreamcast":       "flycast",
	"famicom":         "fceumm",
	"fbneo":           "fbneo",
	"fds":             "fceumm",
	"gameandwatch":    "gw",
	"gamecube":        "dolphin",
	"gamegear":        "genesis_plus_gx",
	"gb":              "gambatte",
	"gba":             "mgba",
	"gbc":             "gambatte",
	"intellivision":   "freeintv",
	"mame":            "mame2003_plus",
	"mastersystem":    "genesis_plus_gx",
	"megadrive":       "genesis_plus_gx",
	"msx":             "bluemsx",
	"msx2":            "bluemsx",
	"n64":             "mupen64plus_next",
	"nds":             "melondsds",
	"neocd":           "neocd",
	"neogeo":          "fbneo",
	"nes":             "fceumm",
	"ngp":             "mednafen_ngp",
	"ngpc":            "mednafen_ngp",
	"pc":              "dosbox_pure",
	"pcengine":        "mednafen_pce_fast",
	"pcenginecd":      "mednafen_pce_fast",
	"pcfx":            "mednafen_pcfx",
	"pico-8":          "fake08",
	"pokemini":        "pokemini",
	"psp":             "ppsspp",
	"psx":             "pcsx_rearmed",
	"saturn":          "yabasanshiro",
	"scummvm":         "scummvm",
	"sega32x":         "picodrive",
	"segacd":          "genesis_plus_gx",
	"sg-1000":         "genesis_plus_gx",
	"sgfx":            "mednafen_supergrafx",
	"snes":            "snes9x",
	"supervision":     "potator",
	"vectrex":         "vecx",
	"virtualboy":      "mednafen_vb",
	"wii":             "dolphin",
	"wonderswan":      "mednafen_wswan",
	"wonderswancolor": "mednafen_wswan",
	"zxspectrum":      "fuse",
}

// CoreFirmwareSpec describes a firmware/BIOS requirement parsed from a libretro .info file.
type CoreFirmwareSpec struct {
	Path     string
	Desc     string
	Optional bool
}

// CoreInfo contains parsed metadata for a libretro core.
type CoreInfo struct {
	Name        string
	DisplayName string
	Version     string
	Firmwares   []CoreFirmwareSpec
}

// CoreBIOSSpec describes a libretro core's BIOS vs built-in HLE option.
type CoreBIOSSpec struct {
	CoreName    string
	OptionKey   string
	HLEVal      string
	OfficialVal string
}

var coreBIOSSpecs = map[string]CoreBIOSSpec{
	"mgba":            {CoreName: "mGBA", OptionKey: "mgba_use_bios", HLEVal: "OFF", OfficialVal: "ON"},
	"gpsp":            {CoreName: "gpSP", OptionKey: "gpsp_bios", HLEVal: "builtin", OfficialVal: "official"},
	"vba_next":        {CoreName: "VBA Next", OptionKey: "vbanext_bios", HLEVal: "disabled", OfficialVal: "enabled"},
	"gambatte":        {CoreName: "Gambatte", OptionKey: "gambatte_gb_bootloader", HLEVal: "disabled", OfficialVal: "enabled"},
	"pcsx_rearmed":    {CoreName: "PCSX-ReARMed", OptionKey: "pcsx_rearmed_bios", HLEVal: "hle", OfficialVal: "auto"},
	"pcsx_rearmed32":  {CoreName: "PCSX-ReARMed", OptionKey: "pcsx_rearmed_bios", HLEVal: "hle", OfficialVal: "auto"},
	"genesis_plus_gx": {CoreName: "Genesis Plus GX", OptionKey: "genesis_plus_gx_bios", HLEVal: "disabled", OfficialVal: "enabled"},
	"flycast":         {CoreName: "Flycast", OptionKey: "reicast_hle_bios", HLEVal: "enabled", OfficialVal: "disabled"},
	"desmume":         {CoreName: "DeSmuME", OptionKey: "desmume_use_external_bios", HLEVal: "disabled", OfficialVal: "enabled"},
	"desmume2015":     {CoreName: "DeSmuME", OptionKey: "desmume_use_external_bios", HLEVal: "disabled", OfficialVal: "enabled"},
}

// LookupCoreBIOSSpec returns the HLE/Official BIOS core option metadata for a core.
func LookupCoreBIOSSpec(core string) (CoreBIOSSpec, bool) {
	c := strings.ToLower(strings.TrimSpace(core))
	c = strings.TrimSuffix(c, "_libretro")
	c = strings.TrimSuffix(c, "_libretro.so")
	c = strings.TrimSuffix(c, "_libretro_android.so")
	spec, ok := coreBIOSSpecs[c]
	return spec, ok
}

// CoreSupportsHLE returns true if the core supports toggling between built-in HLE and official BIOS.
func CoreSupportsHLE(core string) bool {
	_, ok := LookupCoreBIOSSpec(core)
	return ok
}
