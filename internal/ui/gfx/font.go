package gfx

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"romm-sync/internal/ui/assets"
)

type faceKey struct {
	sizeTenths int
	bold       bool
	thai       bool
}

type FontBank struct {
	regular *opentype.Font
	bold    *opentype.Font
	thai    *opentype.Font

	mu    sync.Mutex
	faces map[faceKey]font.Face
}

func LoadEmbeddedFonts() (*FontBank, error) {
	regData, err := assets.Fonts.ReadFile("fonts/NotoSans-Regular.ttf")
	if err != nil {
		return nil, fmt.Errorf("read regular font: %w", err)
	}
	boldData, err := assets.Fonts.ReadFile("fonts/NotoSans-Bold.ttf")
	if err != nil {
		return nil, fmt.Errorf("read bold font: %w", err)
	}
	thaiData, err := assets.Fonts.ReadFile("fonts/NotoSansThai-Regular.ttf")
	if err != nil {
		return nil, fmt.Errorf("read thai font: %w", err)
	}

	reg, err := opentype.Parse(regData)
	if err != nil {
		return nil, fmt.Errorf("parse regular font: %w", err)
	}
	bold, err := opentype.Parse(boldData)
	if err != nil {
		return nil, fmt.Errorf("parse bold font: %w", err)
	}
	thai, err := opentype.Parse(thaiData)
	if err != nil {
		return nil, fmt.Errorf("parse thai font: %w", err)
	}

	return &FontBank{
		regular: reg,
		bold:    bold,
		thai:    thai,
		faces:   map[faceKey]font.Face{},
	}, nil
}

func (fb *FontBank) getFace(size float64, bold, thai bool) font.Face {
	key := faceKey{sizeTenths: int(size * 10), bold: bold && !thai, thai: thai}
	fb.mu.Lock()
	defer fb.mu.Unlock()
	if f, ok := fb.faces[key]; ok {
		return f
	}
	src := fb.regular
	if thai {
		src = fb.thai
	} else if bold {
		src = fb.bold
	}
	f, err := opentype.NewFace(src, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil
	}
	fb.faces[key] = f
	return f
}

func isThaiRune(r rune) bool {
	return unicode.In(r, unicode.Thai)
}

func (fb *FontBank) DrawText(dst *image.RGBA, x, y int, text string, size float64, bold bool, col color.RGBA) int {
	if text == "" {
		return 0
	}
	fb.mu.Lock()
	defer fb.mu.Unlock()

	dot := fixed.Point26_6{X: fixed.I(x), Y: fixed.I(y)}
	src := &image.Uniform{C: col}

	var prevFace font.Face
	var prevRune rune = -1
	for _, r := range text {
		thai := isThaiRune(r)
		face := fb.getFaceUnlocked(size, bold, thai)
		if face == nil {
			continue
		}
		if prevFace == face && prevRune >= 0 {
			dot.X += face.Kern(prevRune, r)
		}
		dr, mask, maskp, adv, ok := face.Glyph(dot, r)
		if ok {
			draw.DrawMask(dst, dr, src, image.Point{}, mask, maskp, draw.Over)
			dot.X += adv
		}
		prevFace = face
		prevRune = r
	}
	return dot.X.Round() - x
}

func (fb *FontBank) getFaceUnlocked(size float64, bold, thai bool) font.Face {
	key := faceKey{sizeTenths: int(size * 10), bold: bold && !thai, thai: thai}
	if f, ok := fb.faces[key]; ok {
		return f
	}
	src := fb.regular
	if thai {
		src = fb.thai
	} else if bold {
		src = fb.bold
	}
	f, err := opentype.NewFace(src, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil
	}
	fb.faces[key] = f
	return f
}

func (fb *FontBank) MeasureWidth(text string, size float64, bold bool) int {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	var total fixed.Int26_6
	for _, r := range text {
		face := fb.getFaceUnlocked(size, bold, isThaiRune(r))
		if face == nil {
			continue
		}
		if adv, ok := face.GlyphAdvance(r); ok {
			total += adv
		}
	}
	return total.Round()
}

func (fb *FontBank) Truncate(text string, size float64, bold bool, maxWidth int) string {
	if maxWidth <= 0 || text == "" {
		return ""
	}
	fb.mu.Lock()
	defer fb.mu.Unlock()
	ellipsis := "..."
	var ellipsisW fixed.Int26_6
	for _, r := range ellipsis {
		face := fb.getFaceUnlocked(size, bold, false)
		if face == nil {
			continue
		}
		if adv, ok := face.GlyphAdvance(r); ok {
			ellipsisW += adv
		}
	}
	limit := fixed.I(maxWidth)
	var total fixed.Int26_6
	runes := []rune(text)
	widths := make([]fixed.Int26_6, len(runes))
	for i, r := range runes {
		face := fb.getFaceUnlocked(size, bold, isThaiRune(r))
		if face == nil {
			continue
		}
		if adv, ok := face.GlyphAdvance(r); ok {
			widths[i] = adv
			total += adv
		}
	}
	if total <= limit {
		return text
	}
	budget := limit - ellipsisW
	if budget <= 0 {
		return ellipsis
	}
	var acc fixed.Int26_6
	cut := 0
	for i, w := range widths {
		if acc+w > budget {
			break
		}
		acc += w
		cut = i + 1
	}
	return string(runes[:cut]) + ellipsis
}

func (fb *FontBank) Wrap(text string, size float64, bold bool, maxWidth, maxLines int) []string {
	if maxWidth <= 0 || maxLines <= 0 {
		return nil
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := words[0]
	for i := 1; i < len(words); i++ {
		w := words[i]
		if len(lines) == maxLines-1 {
			rest := strings.Join(words[i-1:], " ")
			lines = append(lines, fb.Truncate(rest, size, bold, maxWidth))
			return lines
		}
		cand := cur + " " + w
		if fb.MeasureWidth(cand, size, bold) <= maxWidth {
			cur = cand
		} else {
			lines = append(lines, cur)
			if len(lines) == maxLines-1 {
				rest := strings.Join(words[i:], " ")
				lines = append(lines, fb.Truncate(rest, size, bold, maxWidth))
				return lines
			}
			cur = w
		}
	}
	if len(lines) < maxLines && cur != "" {
		lines = append(lines, fb.Truncate(cur, size, bold, maxWidth))
	}
	return lines
}
