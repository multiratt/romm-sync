package gfx

import (
	"image/color"
	"testing"

	"github.com/skip2/go-qrcode"
)

func TestCanvasFontsAndQR(t *testing.T) {
	fonts, err := LoadEmbeddedFonts()
	if err != nil {
		t.Fatalf("LoadEmbeddedFonts: %v", err)
	}
	c := NewCanvas(640, 480, fonts)
	bg := color.RGBA{R: 15, G: 20, B: 30, A: 255}
	c.Clear(bg)
	c.DrawText(24, 60, "RomM-Sync Handheld", 24, true, color.RGBA{255, 255, 255, 255})
	c.DrawText(24, 100, "ซิงก์เซฟและสเตทแบบออฟไลน์ได้", 18, false, color.RGBA{120, 220, 180, 255})
	c.DrawPill(24, 130, "ONLINE", color.RGBA{20, 130, 80, 255}, color.RGBA{255, 255, 255, 255}, 13)

	qr, err := qrcode.New("http://192.168.1.10:8080/pair/device?user_code=ABCD-1234", qrcode.Medium)
	if err != nil {
		t.Fatalf("qrcode: %v", err)
	}
	c.BlitImageFit(qr.Image(180), 400, 100, 180, 180)

	// Confirm pixels actually changed from background.
	changed := 0
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			p := c.Img.RGBAAt(x, y)
			if p != bg {
				changed++
			}
		}
	}
	if changed < 5000 {
		t.Fatalf("expected substantial rendered pixels, got %d", changed)
	}
}

func TestDrawConsoleIcons(t *testing.T) {
	bg := color.RGBA{10, 12, 16, 255}
	slugs := []string{"__recent", "__downloaded", "__settings", "gba", "gbc", "gb", "psx", "ps2", "n64", "psp-minis", "snes", "nes", "nds", "gc", "wii", "md", "gg", "dc", "arcade", "pce", "atari2600", "ports", "unknown"}
	for _, s := range slugs {
		c := NewCanvas(64, 64, nil)
		c.Clear(bg)
		DrawConsoleIcon(c, s, 8, 8, 48)
		diff := 0
		for y := 0; y < 64; y++ {
			for x := 0; x < 64; x++ {
				if c.Img.RGBAAt(x, y) != bg {
					diff++
				}
			}
		}
		if diff < 100 {
			t.Fatalf("icon %q drew too few pixels: %d", s, diff)
		}
		_ = ConsoleAccentColor(s)
	}
}
