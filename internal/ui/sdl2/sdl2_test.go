package sdl2

import (
	"image"
	"image/color"
	"os"
	"testing"
)

func TestHeadlessSDL2PureGo(t *testing.T) {
	if os.Getenv("SDL_VIDEODRIVER") == "" {
		t.Setenv("SDL_VIDEODRIVER", "dummy")
	}
	d, err := OpenDisplay("RomM-Sync Test", 640, 480, true)
	if err != nil {
		t.Fatalf("OpenDisplay failed: %v", err)
	}
	defer d.Close()

	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 20, G: 28, B: 45, A: 255})
		}
	}
	if err := d.Present(img); err != nil {
		t.Fatalf("Present failed: %v", err)
	}
	_, _ = d.Lib.PollEvent()
}

func TestComputeLogicalSize(t *testing.T) {
	cases := []struct {
		ww, wh, wantW, wantH int
	}{
		{0, 0, 640, 480},
		{640, 480, 640, 480},
		{720, 480, 720, 480},
		{720, 720, 540, 540},
		{1280, 720, 853, 480},
		{1920, 1080, 853, 480},
	}
	for _, tc := range cases {
		gw, gh := ComputeLogicalSize(tc.ww, tc.wh)
		if gw != tc.wantW || gh != tc.wantH {
			t.Fatalf("ComputeLogicalSize(%d,%d) = (%d,%d), want (%d,%d)", tc.ww, tc.wh, gw, gh, tc.wantW, tc.wantH)
		}
	}
}
