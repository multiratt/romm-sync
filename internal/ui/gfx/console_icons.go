package gfx

import (
	"image/color"
	"strings"
)

func normalizeConsoleKey(slug string) string {
	s := strings.ToLower(strings.TrimSpace(slug))
	switch s {
	case "__recent", "__search", "__downloaded", "__settings":
		return s
	case "gb", "gameboy", "game-boy", "dmg":
		return "gb"
	case "gbc", "gameboycolor", "game-boy-color":
		return "gbc"
	case "gba", "gameboyadvance", "game-boy-advance":
		return "gba"
	case "nds", "ds", "nintendo-ds", "3ds", "n3ds":
		return "nds"
	case "nes", "fc", "famicom", "fds":
		return "nes"
	case "snes", "sfc", "superfamicom", "super-nintendo":
		return "snes"
	case "n64", "nintendo64", "nintendo-64":
		return "n64"
	case "gc", "ngc", "gamecube":
		return "gc"
	case "wii", "wiiu":
		return "wii"
	case "psx", "ps1", "ps", "psone", "playstation":
		return "psx"
	case "ps2", "playstation2":
		return "ps2"
	case "psp", "psp-minis", "pspminis", "psvita", "vita":
		return "psp"
	case "md", "megadrive", "genesis", "sega-genesis", "segacd", "sega-cd", "32x", "sega32x":
		return "md"
	case "sms", "mastersystem", "master-system", "gg", "gamegear", "game-gear":
		return "gg"
	case "saturn", "dreamcast", "dc":
		return "dc"
	case "arcade", "mame", "fbneo", "fba", "neogeo", "cps", "cps1", "cps2", "cps3", "naomi", "atomiswave":
		return "arcade"
	case "pce", "pcengine", "tg16", "turbografx", "turbografx16":
		return "pce"
	case "atari", "atari2600", "atari5200", "atari7800", "lynx", "jaguar":
		return "atari"
	case "ws", "wsc", "wonderswan", "ngp", "ngpc":
		return "gbc"
	case "pico8", "pico-8", "ports":
		return "ports"
	}
	switch {
	case strings.Contains(s, "gba"):
		return "gba"
	case strings.Contains(s, "gbc"):
		return "gbc"
	case strings.Contains(s, "game-boy") || strings.Contains(s, "gb"):
		return "gb"
	case strings.Contains(s, "snes") || strings.Contains(s, "sfc"):
		return "snes"
	case strings.Contains(s, "nes") || strings.Contains(s, "famicom"):
		return "nes"
	case strings.Contains(s, "n64"):
		return "n64"
	case strings.Contains(s, "psp") || strings.Contains(s, "vita"):
		return "psp"
	case strings.Contains(s, "psx") || strings.Contains(s, "ps1") || strings.Contains(s, "playstation"):
		return "psx"
	case strings.Contains(s, "nds") || strings.Contains(s, "3ds"):
		return "nds"
	case strings.Contains(s, "genesis") || strings.Contains(s, "mega"):
		return "md"
	case strings.Contains(s, "arcade") || strings.Contains(s, "mame") || strings.Contains(s, "neo") || strings.Contains(s, "fb"):
		return "arcade"
	case strings.Contains(s, "dreamcast") || strings.Contains(s, "saturn"):
		return "dc"
	case strings.Contains(s, "atari"):
		return "atari"
	case strings.Contains(s, "pce") || strings.Contains(s, "turbo"):
		return "pce"
	case strings.Contains(s, "pico") || strings.Contains(s, "port"):
		return "ports"
	default:
		return "generic"
	}
}

// ConsoleAccentColor returns the signature accent color for a platform slug.
func ConsoleAccentColor(slug string) color.RGBA {
	switch normalizeConsoleKey(slug) {
	case "__recent":
		return color.RGBA{245, 166, 35, 255}
	case "__search":
		return color.RGBA{56, 189, 248, 255}
	case "__downloaded":
		return color.RGBA{46, 186, 118, 255}
	case "__settings":
		return color.RGBA{120, 148, 184, 255}
	case "gb":
		return color.RGBA{155, 188, 15, 255}
	case "gbc":
		return color.RGBA{149, 98, 232, 255}
	case "gba":
		return color.RGBA{99, 102, 241, 255}
	case "nds":
		return color.RGBA{96, 179, 240, 255}
	case "nes":
		return color.RGBA{229, 72, 77, 255}
	case "snes":
		return color.RGBA{139, 92, 246, 255}
	case "n64":
		return color.RGBA{245, 194, 66, 255}
	case "gc":
		return color.RGBA{126, 87, 194, 255}
	case "wii":
		return color.RGBA{72, 202, 228, 255}
	case "psx":
		return color.RGBA{168, 176, 190, 255}
	case "ps2":
		return color.RGBA{56, 118, 242, 255}
	case "psp":
		return color.RGBA{88, 196, 221, 255}
	case "md":
		return color.RGBA{224, 79, 95, 255}
	case "gg":
		return color.RGBA{59, 130, 246, 255}
	case "dc":
		return color.RGBA{249, 115, 22, 255}
	case "arcade":
		return color.RGBA{245, 158, 11, 255}
	case "pce":
		return color.RGBA{234, 179, 8, 255}
	case "atari":
		return color.RGBA{239, 68, 68, 255}
	case "ports":
		return color.RGBA{20, 184, 166, 255}
	default:
		return color.RGBA{88, 196, 221, 255}
	}
}

func scalePx(size, num, den int) int {
	v := (size * num) / den
	if v < 1 && num > 0 {
		return 1
	}
	return v
}

func drawDPad(c *Canvas, cx, cy, arm int, col color.RGBA) {
	t := arm * 2 / 3
	if t < 2 {
		t = 2
	}
	c.FillRect(cx-arm, cy-t/2, arm*2, t, col)
	c.FillRect(cx-t/2, cy-arm, t, arm*2, col)
}

// DrawConsoleIcon draws a crisp, pure-Go retro console silhouette inside (x, y, size, size).
func DrawConsoleIcon(c *Canvas, slug string, x, y, size int) {
	if c == nil || size < 12 {
		return
	}
	px := func(n int) int { return scalePx(size, n, 48) }
	key := normalizeConsoleKey(slug)

	switch key {
	case "__recent":
		// Clock ring + play triangle badge
		ring := color.RGBA{245, 166, 35, 255}
		inner := color.RGBA{34, 28, 18, 255}
		hand := color.RGBA{255, 244, 214, 255}
		cyan := color.RGBA{88, 196, 221, 255}
		c.FillRoundRect(x+px(6), y+px(6), px(36), px(36), px(18), ring)
		c.FillRoundRect(x+px(10), y+px(10), px(28), px(28), px(14), inner)
		// Clock hands
		c.FillRect(x+px(22), y+px(14), px(3), px(11), hand)
		c.FillRect(x+px(22), y+px(22), px(9), px(3), hand)
		// Small play accent badge bottom-right
		c.FillRoundRect(x+px(27), y+px(27), px(16), px(16), px(8), cyan)
		c.FillRect(x+px(33), y+px(31), px(2), px(8), inner)
		c.FillRect(x+px(35), y+px(32), px(2), px(6), inner)
		c.FillRect(x+px(37), y+px(33), px(2), px(4), inner)

	case "__search":
		// Crisp magnifying glass icon
		ring := color.RGBA{56, 189, 248, 255}
		glass := color.RGBA{18, 38, 56, 255}
		shine := color.RGBA{186, 230, 253, 255}
		handle := color.RGBA{148, 163, 184, 255}
		// Lens circle
		c.FillRoundRect(x+px(6), y+px(6), px(26), px(26), px(13), ring)
		c.FillRoundRect(x+px(10), y+px(10), px(18), px(18), px(9), glass)
		// Highlight glint
		c.FillRoundRect(x+px(13), y+px(13), px(5), px(3), px(1), shine)
		c.FillRect(x+px(13), y+px(16), px(3), px(3), shine)
		// Diagonal handle
		for i := 0; i < 12; i++ {
			col := handle
			if i < 3 {
				col = ring
			}
			c.FillRoundRect(x+px(27+i), y+px(27+i), px(6), px(6), px(2), col)
		}

	case "__downloaded":
		// SD Card / Download badge
		bg := color.RGBA{22, 92, 58, 255}
		shell := color.RGBA{46, 186, 118, 255}
		dark := color.RGBA{13, 46, 30, 255}
		white := color.RGBA{235, 250, 242, 255}
		c.FillRoundRect(x+px(9), y+px(5), px(30), px(38), px(5), shell)
		c.FillRect(x+px(30), y+px(5), px(9), px(8), bg)
		c.FillRoundRect(x+px(13), y+px(13), px(22), px(24), px(3), dark)
		// Download arrow inside
		c.FillRect(x+px(22), y+px(16), px(4), px(11), white)
		c.FillRect(x+px(18), y+px(24), px(12), px(3), white)
		c.FillRect(x+px(20), y+px(27), px(8), px(3), white)
		c.FillRect(x+px(22), y+px(30), px(4), px(2), white)
		c.FillRect(x+px(17), y+px(33), px(14), px(2), shell)

	case "__settings":
		// Settings gear + sliders
		metal := color.RGBA{142, 162, 188, 255}
		bright := color.RGBA{210, 224, 240, 255}
		inner := color.RGBA{26, 34, 48, 255}
		accent := color.RGBA{88, 196, 221, 255}
		c.FillRoundRect(x+px(20), y+px(4), px(8), px(40), px(2), metal)
		c.FillRoundRect(x+px(4), y+px(20), px(40), px(8), px(2), metal)
		c.FillRoundRect(x+px(10), y+px(10), px(28), px(28), px(10), bright)
		c.FillRoundRect(x+px(17), y+px(17), px(14), px(14), px(7), inner)
		c.FillRoundRect(x+px(20), y+px(20), px(8), px(8), px(4), accent)

	case "gb":
		// Classic DMG Game Boy
		shell := color.RGBA{204, 202, 192, 255}
		bezel := color.RGBA{92, 95, 102, 255}
		lcd := color.RGBA{139, 172, 15, 255}
		lcdDark := color.RGBA{48, 98, 48, 255}
		btn := color.RGBA{154, 38, 86, 255}
		dark := color.RGBA{38, 40, 46, 255}
		c.FillRoundRect(x+px(11), y+px(3), px(26), px(42), px(4), shell)
		c.FillRoundRect(x+px(14), y+px(7), px(20), px(16), px(2), bezel)
		c.FillRect(x+px(17), y+px(9), px(14), px(12), lcd)
		c.FillRect(x+px(19), y+px(12), px(5), px(4), lcdDark)
		drawDPad(c, x+px(18), y+px(31), px(4), dark)
		c.FillRoundRect(x+px(30), y+px(29), px(4), px(4), px(2), btn)
		c.FillRoundRect(x+px(26), y+px(33), px(4), px(4), px(2), btn)
		c.FillRect(x+px(20), y+px(39), px(4), px(2), bezel)
		c.FillRect(x+px(26), y+px(39), px(4), px(2), bezel)

	case "gbc":
		// Atomic Purple Game Boy Color
		shell := color.RGBA{128, 78, 214, 255}
		bezel := color.RGBA{40, 42, 54, 255}
		lcd := color.RGBA{90, 200, 240, 255}
		lcdBar := color.RGBA{250, 204, 21, 255}
		dark := color.RGBA{28, 28, 36, 255}
		btnA := color.RGBA{236, 72, 153, 255}
		btnB := color.RGBA{56, 189, 248, 255}
		c.FillRoundRect(x+px(11), y+px(4), px(26), px(40), px(5), shell)
		c.FillRoundRect(x+px(14), y+px(7), px(20), px(16), px(2), bezel)
		c.FillRect(x+px(17), y+px(9), px(14), px(11), lcd)
		c.FillRect(x+px(17), y+px(16), px(14), px(4), lcdBar)
		drawDPad(c, x+px(18), y+px(31), px(4), dark)
		c.FillRoundRect(x+px(30), y+px(28), px(4), px(4), px(2), btnA)
		c.FillRoundRect(x+px(26), y+px(32), px(4), px(4), px(2), btnB)

	case "gba":
		// Wide Indigo Game Boy Advance
		shell := color.RGBA{88, 92, 206, 255}
		shoulder := color.RGBA{190, 198, 214, 255}
		bezel := color.RGBA{34, 38, 48, 255}
		lcd := color.RGBA{112, 212, 246, 255}
		btn := color.RGBA{214, 220, 232, 255}
		c.FillRoundRect(x+px(6), y+px(11), px(10), px(4), px(2), shoulder)
		c.FillRoundRect(x+px(32), y+px(11), px(10), px(4), px(2), shoulder)
		c.FillRoundRect(x+px(3), y+px(13), px(42), px(23), px(8), shell)
		c.FillRoundRect(x+px(13), y+px(16), px(22), px(16), px(2), bezel)
		c.FillRect(x+px(16), y+px(18), px(16), px(12), lcd)
		drawDPad(c, x+px(9), y+px(24), px(3), btn)
		c.FillRoundRect(x+px(38), y+px(21), px(4), px(4), px(2), btn)
		c.FillRoundRect(x+px(35), y+px(25), px(4), px(4), px(2), btn)

	case "nds":
		// Dual-screen clamshell DS / 3DS
		shell := color.RGBA{72, 168, 228, 255}
		inner := color.RGBA{30, 38, 52, 255}
		lcd := color.RGBA{148, 226, 252, 255}
		hinge := color.RGBA{28, 86, 130, 255}
		c.FillRoundRect(x+px(10), y+px(4), px(28), px(18), px(3), shell)
		c.FillRect(x+px(15), y+px(7), px(18), px(12), lcd)
		c.FillRoundRect(x+px(9), y+px(22), px(30), px(4), px(2), hinge)
		c.FillRoundRect(x+px(10), y+px(26), px(28), px(18), px(3), shell)
		c.FillRect(x+px(17), y+px(29), px(14), px(11), lcd)
		drawDPad(c, x+px(14), y+px(34), px(2), inner)
		c.FillRoundRect(x+px(33), y+px(31), px(3), px(3), px(1), inner)
		c.FillRoundRect(x+px(33), y+px(36), px(3), px(3), px(1), inner)

	case "nes":
		// Classic NES rectangular controller
		shell := color.RGBA{210, 212, 216, 255}
		face := color.RGBA{48, 50, 56, 255}
		stripe := color.RGBA{216, 52, 58, 255}
		red := color.RGBA{229, 57, 53, 255}
		dark := color.RGBA{24, 24, 28, 255}
		c.FillRoundRect(x+px(3), y+px(14), px(42), px(20), px(3), shell)
		c.FillRect(x+px(5), y+px(17), px(38), px(14), face)
		c.FillRect(x+px(18), y+px(17), px(11), px(4), stripe)
		c.FillRect(x+px(18), y+px(27), px(11), px(4), dark)
		drawDPad(c, x+px(11), y+px(24), px(4), dark)
		c.FillRoundRect(x+px(31), y+px(23), px(5), px(5), px(2), red)
		c.FillRoundRect(x+px(37), y+px(23), px(5), px(5), px(2), red)

	case "snes":
		// SNES rounded controller with 4-color ABXY
		shell := color.RGBA{196, 198, 208, 255}
		face := color.RGBA{148, 152, 166, 255}
		dark := color.RGBA{42, 46, 56, 255}
		c.FillRoundRect(x+px(4), y+px(14), px(40), px(20), px(9), shell)
		c.FillRoundRect(x+px(27), y+px(16), px(14), px(16), px(7), face)
		drawDPad(c, x+px(12), y+px(24), px(4), dark)
		c.FillRoundRect(x+px(32), y+px(18), px(4), px(4), px(2), color.RGBA{59, 130, 246, 255}) // X blue
		c.FillRoundRect(x+px(36), y+px(22), px(4), px(4), px(2), color.RGBA{239, 68, 68, 255})  // A red
		c.FillRoundRect(x+px(32), y+px(26), px(4), px(4), px(2), color.RGBA{245, 194, 66, 255}) // B yellow
		c.FillRoundRect(x+px(28), y+px(22), px(4), px(4), px(2), color.RGBA{46, 186, 118, 255}) // Y green

	case "n64":
		// Iconic 3-prong N64 controller
		shell := color.RGBA{102, 112, 148, 255}
		dark := color.RGBA{42, 48, 66, 255}
		c.FillRoundRect(x+px(6), y+px(12), px(36), px(14), px(7), shell)
		c.FillRoundRect(x+px(6), y+px(20), px(8), px(18), px(4), shell)  // left prong
		c.FillRoundRect(x+px(20), y+px(22), px(8), px(20), px(4), shell) // middle prong
		c.FillRoundRect(x+px(34), y+px(20), px(8), px(18), px(4), shell) // right prong
		drawDPad(c, x+px(11), y+px(18), px(3), dark)
		c.FillRoundRect(x+px(22), y+px(26), px(4), px(4), px(2), color.RGBA{220, 224, 232, 255}) // analog
		c.FillRoundRect(x+px(22), y+px(16), px(4), px(4), px(2), color.RGBA{239, 68, 68, 255})   // start
		c.FillRoundRect(x+px(34), y+px(15), px(4), px(4), px(2), color.RGBA{245, 194, 66, 255})  // C
		c.FillRoundRect(x+px(32), y+px(21), px(3), px(3), px(1), color.RGBA{46, 186, 118, 255})  // B
		c.FillRoundRect(x+px(36), y+px(20), px(3), px(3), px(1), color.RGBA{59, 130, 246, 255})  // A

	case "gc":
		// GameCube purple cube
		shell := color.RGBA{108, 72, 186, 255}
		lid := color.RGBA{48, 36, 78, 255}
		front := color.RGBA{196, 200, 212, 255}
		c.FillRoundRect(x+px(10), y+px(10), px(28), px(28), px(4), shell)
		c.FillRoundRect(x+px(14), y+px(12), px(20), px(14), px(7), lid)
		c.FillRect(x+px(12), y+px(29), px(24), px(7), front)
		c.FillRect(x+px(15), y+px(31), px(4), px(3), lid)
		c.FillRect(x+px(22), y+px(31), px(4), px(3), lid)
		c.FillRect(x+px(29), y+px(31), px(4), px(3), lid)

	case "wii":
		// Slim white Wii console
		shell := color.RGBA{232, 238, 244, 255}
		slot := color.RGBA{56, 189, 248, 255}
		base := color.RGBA{130, 142, 158, 255}
		c.FillRoundRect(x+px(16), y+px(6), px(16), px(34), px(3), shell)
		c.FillRect(x+px(27), y+px(10), px(2), px(22), slot)
		c.FillRect(x+px(12), y+px(39), px(24), px(3), base)

	case "psx":
		// Classic gray PlayStation 1 console with round disc lid
		shell := color.RGBA{182, 186, 194, 255}
		lid := color.RGBA{152, 156, 166, 255}
		lidRing := color.RGBA{112, 118, 128, 255}
		btn := color.RGBA{214, 218, 224, 255}
		c.FillRoundRect(x+px(5), y+px(12), px(38), px(26), px(4), shell)
		c.FillRoundRect(x+px(13), y+px(14), px(22), px(20), px(10), lidRing)
		c.FillRoundRect(x+px(15), y+px(16), px(18), px(16), px(8), lid)
		// Tiny PS logo colors inside lid center
		c.FillRect(x+px(21), y+px(22), px(3), px(4), color.RGBA{229, 72, 77, 255})
		c.FillRect(x+px(24), y+px(20), px(3), px(6), color.RGBA{59, 130, 246, 255})
		// Power & Open buttons
		c.FillRoundRect(x+px(7), y+px(28), px(5), px(5), px(2), btn)
		c.FillRoundRect(x+px(36), y+px(28), px(5), px(5), px(2), btn)
		c.FillRect(x+px(9), y+px(16), px(3), px(3), color.RGBA{46, 186, 118, 255})

	case "ps2":
		// Matte black PS2 console with blue accent strip
		shell := color.RGBA{34, 38, 48, 255}
		rib := color.RGBA{54, 60, 74, 255}
		blue := color.RGBA{56, 118, 242, 255}
		c.FillRoundRect(x+px(6), y+px(10), px(36), px(28), px(3), shell)
		for row := 0; row < 4; row++ {
			c.FillRect(x+px(10), y+px(14+row*4), px(28), px(2), rib)
		}
		c.FillRect(x+px(8), y+px(32), px(32), px(3), blue)

	case "psp":
		// Sleek black widescreen PSP handheld
		shell := color.RGBA{30, 34, 44, 255}
		rim := color.RGBA{104, 118, 140, 255}
		lcd := color.RGBA{72, 186, 224, 255}
		btn := color.RGBA{176, 190, 210, 255}
		c.FillRoundRect(x+px(3), y+px(12), px(42), px(24), px(11), shell)
		c.StrokeRect(x+px(11), y+px(15), px(26), px(18), 1, rim)
		c.FillRect(x+px(12), y+px(16), px(24), px(16), lcd)
		drawDPad(c, x+px(7), y+px(24), px(3), btn)
		c.FillRoundRect(x+px(39), y+px(20), px(3), px(3), px(1), btn)
		c.FillRoundRect(x+px(39), y+px(26), px(3), px(3), px(1), btn)
		c.FillRoundRect(x+px(36), y+px(23), px(3), px(3), px(1), btn)
		c.FillRoundRect(x+px(42), y+px(23), px(3), px(3), px(1), btn)

	case "md":
		// Sega Mega Drive / Genesis console
		shell := color.RGBA{30, 32, 38, 255}
		ring := color.RGBA{224, 79, 95, 255}
		inner := color.RGBA{64, 68, 80, 255}
		c.FillRoundRect(x+px(5), y+px(13), px(38), px(24), px(4), shell)
		c.FillRoundRect(x+px(14), y+px(15), px(20), px(18), px(9), ring)
		c.FillRoundRect(x+px(17), y+px(18), px(14), px(12), px(6), shell)
		c.FillRect(x+px(8), y+px(30), px(8), px(3), inner)
		c.FillRect(x+px(34), y+px(31), px(6), px(3), ring)

	case "gg":
		// Game Gear / Master System
		shell := color.RGBA{40, 48, 66, 255}
		lcd := color.RGBA{96, 165, 250, 255}
		btn := color.RGBA{203, 213, 225, 255}
		c.FillRoundRect(x+px(4), y+px(12), px(40), px(24), px(8), shell)
		c.FillRect(x+px(15), y+px(16), px(18), px(16), lcd)
		drawDPad(c, x+px(9), y+px(24), px(3), btn)
		c.FillRoundRect(x+px(36), y+px(21), px(4), px(4), px(2), color.RGBA{239, 68, 68, 255})
		c.FillRoundRect(x+px(39), y+px(25), px(4), px(4), px(2), color.RGBA{59, 130, 246, 255})

	case "dc":
		// Dreamcast / Saturn
		shell := color.RGBA{226, 230, 236, 255}
		lid := color.RGBA{196, 202, 210, 255}
		swirl := color.RGBA{249, 115, 22, 255}
		c.FillRoundRect(x+px(6), y+px(12), px(36), px(26), px(5), shell)
		c.FillRoundRect(x+px(14), y+px(14), px(20), px(20), px(10), lid)
		c.FillRoundRect(x+px(20), y+px(20), px(8), px(8), px(4), swirl)
		c.FillRoundRect(x+px(22), y+px(22), px(4), px(4), px(2), lid)

	case "arcade":
		// Classic Arcade Cabinet
		body := color.RGBA{56, 48, 86, 255}
		marquee := color.RGBA{245, 158, 11, 255}
		crt := color.RGBA{88, 196, 221, 255}
		deck := color.RGBA{84, 72, 122, 255}
		red := color.RGBA{239, 68, 68, 255}
		c.FillRoundRect(x+px(10), y+px(4), px(28), px(40), px(4), body)
		c.FillRect(x+px(12), y+px(6), px(24), px(6), marquee)
		c.FillRoundRect(x+px(13), y+px(14), px(22), px(14), px(2), crt)
		c.FillRect(x+px(8), y+px(29), px(32), px(6), deck)
		c.FillRect(x+px(14), y+px(25), px(2), px(5), color.RGBA{226, 232, 240, 255})
		c.FillRoundRect(x+px(13), y+px(23), px(4), px(4), px(2), red)
		c.FillRoundRect(x+px(27), y+px(30), px(4), px(4), px(2), red)
		c.FillRoundRect(x+px(32), y+px(30), px(4), px(4), px(2), marquee)

	case "pce":
		// PC Engine / TurboGrafx
		shell := color.RGBA{228, 226, 220, 255}
		slot := color.RGBA{46, 52, 64, 255}
		accent := color.RGBA{234, 179, 8, 255}
		c.FillRoundRect(x+px(8), y+px(10), px(32), px(28), px(4), shell)
		c.FillRect(x+px(12), y+px(16), px(24), px(6), slot)
		c.FillRect(x+px(12), y+px(28), px(24), px(4), accent)

	case "atari":
		// Atari woody console
		body := color.RGBA{36, 38, 44, 255}
		wood := color.RGBA{180, 108, 48, 255}
		accent := color.RGBA{239, 68, 68, 255}
		c.FillRoundRect(x+px(5), y+px(12), px(38), px(24), px(4), body)
		c.FillRect(x+px(7), y+px(28), px(34), px(6), wood)
		c.FillRect(x+px(18), y+px(16), px(12), px(5), accent)

	case "ports":
		// Terminal / Ports icon
		box := color.RGBA{20, 62, 64, 255}
		rim := color.RGBA{45, 212, 191, 255}
		c.FillRoundRect(x+px(6), y+px(8), px(36), px(32), px(6), box)
		c.StrokeRect(x+px(7), y+px(9), px(34), px(30), 2, rim)
		c.FillRect(x+px(13), y+px(17), px(4), px(3), rim)
		c.FillRect(x+px(16), y+px(20), px(4), px(3), rim)
		c.FillRect(x+px(13), y+px(23), px(4), px(3), rim)
		c.FillRect(x+px(23), y+px(25), px(10), px(3), rim)

	default:
		// Generic retro gamepad
		shell := color.RGBA{84, 96, 118, 255}
		accent := color.RGBA{88, 196, 221, 255}
		dark := color.RGBA{28, 34, 44, 255}
		c.FillRoundRect(x+px(4), y+px(14), px(40), px(20), px(10), shell)
		drawDPad(c, x+px(14), y+px(24), px(4), dark)
		c.FillRoundRect(x+px(33), y+px(19), px(4), px(4), px(2), accent)
		c.FillRoundRect(x+px(37), y+px(23), px(4), px(4), px(2), color.RGBA{239, 68, 68, 255})
		c.FillRoundRect(x+px(33), y+px(27), px(4), px(4), px(2), color.RGBA{46, 186, 118, 255})
		c.FillRoundRect(x+px(29), y+px(23), px(4), px(4), px(2), color.RGBA{245, 194, 66, 255})
	}
}
