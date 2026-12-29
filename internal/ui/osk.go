package ui

import (
	"strings"

	"romm-sync/internal/ui/gfx"
)

type OSK struct {
	Title    string
	Value    string
	Mask     bool
	Shift    bool
	Row      int
	Col      int
	OnDone   func(val string)
	OnCancel func()
}

var oskRowsLower = [][]string{
	{"1", "2", "3", "4", "5", "6", "7", "8", "9", "0"},
	{"q", "w", "e", "r", "t", "y", "u", "i", "o", "p"},
	{"a", "s", "d", "f", "g", "h", "j", "k", "l", "-"},
	{"z", "x", "c", "v", "b", "n", "m", ".", ":", "/"},
	{"SHIFT", "http://", "https://", ":8080", "SPACE", "DEL", "DONE"},
}

var oskRowsUpper = [][]string{
	{"!", "@", "#", "$", "%", "^", "&", "*", "(", ")"},
	{"Q", "W", "E", "R", "T", "Y", "U", "I", "O", "P"},
	{"A", "S", "D", "F", "G", "H", "J", "K", "L", "_"},
	{"Z", "X", "C", "V", "B", "N", "M", ",", ";", "?"},
	{"SHIFT", "http://", "https://", ".local", "SPACE", "DEL", "DONE"},
}

func (o *OSK) rows() [][]string {
	if o.Shift {
		return oskRowsUpper
	}
	return oskRowsLower
}

func (o *OSK) Handle(act Action) {
	rows := o.rows()
	switch act {
	case ActionUp:
		o.Row = (o.Row + len(rows) - 1) % len(rows)
		if o.Col >= len(rows[o.Row]) {
			o.Col = len(rows[o.Row]) - 1
		}
	case ActionDown:
		o.Row = (o.Row + 1) % len(rows)
		if o.Col >= len(rows[o.Row]) {
			o.Col = len(rows[o.Row]) - 1
		}
	case ActionLeft:
		o.Col = (o.Col + len(rows[o.Row]) - 1) % len(rows[o.Row])
	case ActionRight:
		o.Col = (o.Col + 1) % len(rows[o.Row])
	case ActionX:
		o.backspace()
	case ActionY:
		o.Shift = !o.Shift
	case ActionStart:
		if o.OnDone != nil {
			o.OnDone(o.Value)
		}
	case ActionBack:
		if o.OnCancel != nil {
			o.OnCancel()
		}
	case ActionConfirm:
		key := rows[o.Row][o.Col]
		switch key {
		case "SHIFT":
			o.Shift = !o.Shift
		case "SPACE":
			o.Value += " "
		case "DEL":
			o.backspace()
		case "DONE":
			if o.OnDone != nil {
				o.OnDone(o.Value)
			}
		default:
			o.Value += key
		}
	}
}

func (o *OSK) backspace() {
	r := []rune(o.Value)
	if len(r) > 0 {
		o.Value = string(r[:len(r)-1])
	}
}

func (o *OSK) Render(c *gfx.Canvas) {
	c.FillRect(0, 0, c.W, c.H, colOverlay)

	pw := minInt(620, c.W-32)
	ph := minInt(392, c.H-48)
	px := (c.W - pw) / 2
	py := (c.H - ph) / 2

	c.FillRoundRect(px, py, pw, ph, 12, colPanel)
	c.StrokeRoundRect(px, py, pw, ph, 12, colAccent)

	c.DrawText(px+20, py+32, o.Title, 17, true, colText)

	// Input field
	inW := pw - 40
	c.FillRoundRect(px+20, py+48, inW, 42, 6, colBg)
	c.StrokeRoundRect(px+20, py+48, inW, 42, 6, colBorder)
	display := o.Value
	if o.Mask {
		display = strings.Repeat("*", len([]rune(o.Value)))
	}
	c.DrawTextClipped(px+32, py+75, inW-24, display+"_", 16, false, colText)

	rows := o.rows()
	startY := py + 106
	rowH := (ph - 144) / len(rows)
	if rowH > 46 {
		rowH = 46
	}
	keyH := rowH - 8
	for r, row := range rows {
		y := startY + r*rowH
		gap := 6
		n := len(row)
		keyW := (inW - gap*(n-1)) / n
		for col, label := range row {
			x := px + 20 + col*(keyW+gap)
			bg := colCard
			fg := colText
			if r == o.Row && col == o.Col {
				bg = colAccent
				fg = colBg
			} else if label == "DONE" {
				bg = colSuccess
			} else if label == "DEL" {
				bg = colWarnDim
			}
			c.FillRoundRect(x, y, keyW, keyH, 6, bg)
			size := 13.0
			if len(label) > 3 {
				size = 10.0
			}
			tw := c.Fonts.MeasureWidth(label, size, true)
			c.DrawText(x+(keyW-tw)/2, y+keyH/2+5, label, size, true, fg)
		}
	}

	c.DrawTextClipped(px+20, py+ph-16, inW, "A: Type  X: Backspace  Y: Shift  Start: Done  B: Cancel", 11.5, false, colMuted)
}
