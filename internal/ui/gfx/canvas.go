package gfx

import (
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"os"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type Canvas struct {
	Img   *image.RGBA
	W, H  int
	Fonts *FontBank
}

func NewCanvas(w, h int, fonts *FontBank) *Canvas {
	return &Canvas{
		Img:   image.NewRGBA(image.Rect(0, 0, w, h)),
		W:     w,
		H:     h,
		Fonts: fonts,
	}
}

func (c *Canvas) Clear(col color.RGBA) {
	draw.Draw(c.Img, c.Img.Bounds(), &image.Uniform{C: col}, image.Point{}, draw.Src)
}

func (c *Canvas) FillRect(x, y, w, h int, col color.RGBA) {
	if w <= 0 || h <= 0 {
		return
	}
	r := image.Rect(x, y, x+w, y+h).Intersect(c.Img.Bounds())
	if r.Empty() {
		return
	}
	if col.A == 255 {
		draw.Draw(c.Img, r, &image.Uniform{C: col}, image.Point{}, draw.Src)
	} else {
		draw.Draw(c.Img, r, &image.Uniform{C: col}, image.Point{}, draw.Over)
	}
}

func (c *Canvas) StrokeRect(x, y, w, h, thickness int, col color.RGBA) {
	if thickness <= 0 {
		thickness = 1
	}
	c.FillRect(x, y, w, thickness, col)
	c.FillRect(x, y+h-thickness, w, thickness, col)
	c.FillRect(x, y, thickness, h, col)
	c.FillRect(x+w-thickness, y, thickness, h, col)
}

func (c *Canvas) FillRoundRect(x, y, w, h, rad int, col color.RGBA) {
	if rad <= 0 {
		c.FillRect(x, y, w, h, col)
		return
	}
	if rad*2 > w {
		rad = w / 2
	}
	if rad*2 > h {
		rad = h / 2
	}
	c.FillRect(x+rad, y, w-2*rad, h, col)
	c.FillRect(x, y+rad, rad, h-2*rad, col)
	c.FillRect(x+w-rad, y+rad, rad, h-2*rad, col)
	// Corner circles
	r2 := rad * rad
	for dy := 0; dy < rad; dy++ {
		for dx := 0; dx < rad; dx++ {
			ox := rad - 1 - dx
			oy := rad - 1 - dy
			if ox*ox+oy*oy <= r2 {
				c.blendPixel(x+dx, y+dy, col)
				c.blendPixel(x+w-1-dx, y+dy, col)
				c.blendPixel(x+dx, y+h-1-dy, col)
				c.blendPixel(x+w-1-dx, y+h-1-dy, col)
			}
		}
	}
}

func (c *Canvas) StrokeRoundRect(x, y, w, h, rad int, col color.RGBA) {
	c.StrokeRect(x, y, w, h, 2, col)
}

func (c *Canvas) blendPixel(x, y int, col color.RGBA) {
	if x < 0 || y < 0 || x >= c.W || y >= c.H {
		return
	}
	off := c.Img.PixOffset(x, y)
	if col.A == 255 {
		c.Img.Pix[off] = col.R
		c.Img.Pix[off+1] = col.G
		c.Img.Pix[off+2] = col.B
		c.Img.Pix[off+3] = 255
		return
	}
	a := uint32(col.A)
	inv := 255 - a
	c.Img.Pix[off] = uint8((uint32(col.R)*a + uint32(c.Img.Pix[off])*inv) / 255)
	c.Img.Pix[off+1] = uint8((uint32(col.G)*a + uint32(c.Img.Pix[off+1])*inv) / 255)
	c.Img.Pix[off+2] = uint8((uint32(col.B)*a + uint32(c.Img.Pix[off+2])*inv) / 255)
	c.Img.Pix[off+3] = 255
}

func (c *Canvas) VerticalGradient(x, y, w, h int, top, bottom color.RGBA) {
	if h <= 0 {
		return
	}
	for row := 0; row < h; row++ {
		t := float64(row) / float64(h)
		col := color.RGBA{
			R: uint8(float64(top.R)*(1-t) + float64(bottom.R)*t),
			G: uint8(float64(top.G)*(1-t) + float64(bottom.G)*t),
			B: uint8(float64(top.B)*(1-t) + float64(bottom.B)*t),
			A: 255,
		}
		c.FillRect(x, y+row, w, 1, col)
	}
}

func (c *Canvas) DrawProgressBar(x, y, w, h int, frac float64, track, fill color.RGBA) {
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	rad := h / 2
	c.FillRoundRect(x, y, w, h, rad, track)
	fw := int(float64(w) * frac)
	if fw > 0 {
		c.FillRoundRect(x, y, fw, h, rad, fill)
	}
}

func (c *Canvas) DrawPill(x, y int, text string, bg, fg color.RGBA, size float64) int {
	if c.Fonts == nil {
		return 0
	}
	tw := c.Fonts.MeasureWidth(text, size, true)
	pw := tw + 16
	ph := int(size) + 8
	c.FillRoundRect(x, y, pw, ph, ph/2, bg)
	c.Fonts.DrawText(c.Img, x+8, y+ph/2+int(size*0.35), text, size, true, fg)
	return pw
}

func (c *Canvas) DrawText(x, y int, text string, size float64, bold bool, col color.RGBA) {
	if c.Fonts == nil {
		return
	}
	c.Fonts.DrawText(c.Img, x, y, text, size, bold, col)
}

func (c *Canvas) DrawTextClipped(x, y, maxWidth int, text string, size float64, bold bool, col color.RGBA) {
	if c.Fonts == nil {
		return
	}
	clipped := c.Fonts.Truncate(text, size, bold, maxWidth)
	c.Fonts.DrawText(c.Img, x, y, clipped, size, bold, col)
}

func (c *Canvas) DrawWrappedText(x, y, maxWidth, maxLines int, text string, size float64, bold bool, col color.RGBA) {
	if c.Fonts == nil || text == "" {
		return
	}
	lines := c.Fonts.Wrap(text, size, bold, maxWidth, maxLines)
	lineH := int(size * 1.35)
	for i, line := range lines {
		c.Fonts.DrawText(c.Img, x, y+i*lineH, line, size, bold, col)
	}
}

// ScaleImageFit returns a pre-scaled RGBA copy fitting inside (maxW, maxH) preserving aspect ratio.
// If src already fits within (maxW, maxH), src is returned unchanged.
func ScaleImageFit(src image.Image, maxW, maxH int) image.Image {
	if src == nil || maxW <= 0 || maxH <= 0 {
		return src
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 || (sw <= maxW && sh <= maxH) {
		return src
	}
	scaleW := float64(maxW) / float64(sw)
	scaleH := float64(maxH) / float64(sh)
	scale := scaleW
	if scaleH < scale {
		scale = scaleH
	}
	dw := int(float64(sw) * scale)
	dh := int(float64(sh) * scale)
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	xdraw.BiLinear.Scale(dst, dst.Bounds(), src, sb, draw.Src, nil)
	return dst
}

func (c *Canvas) BlitImageFit(src image.Image, x, y, w, h int) {
	if src == nil || w <= 0 || h <= 0 {
		return
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return
	}
	scaleW := float64(w) / float64(sw)
	scaleH := float64(h) / float64(sh)
	scale := scaleW
	if scaleH < scale {
		scale = scaleH
	}
	dw := int(float64(sw) * scale)
	dh := int(float64(sh) * scale)
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	dx := x + (w-dw)/2
	dy := y + (h-dh)/2
	dstRect := image.Rect(dx, dy, dx+dw, dy+dh)
	if dstRect.Intersect(c.Img.Bounds()).Empty() {
		return
	}
	// Fast memcpy path when src is already the exact target size.
	if sw == dw && sh == dh {
		draw.Draw(c.Img, dstRect, src, sb.Min, draw.Over)
		return
	}
	xdraw.BiLinear.Scale(c.Img, dstRect, src, sb, draw.Over, nil)
}

func LoadImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}
