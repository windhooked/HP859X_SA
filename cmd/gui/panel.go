package main

import (
	"image"
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"github.com/windhooked/HP859X_SA/cmd/gui/keypad"
	"github.com/windhooked/HP859X_SA/pkg/emu/device"
)

// minKeyHold is how long a clicked key stays down at least, in CPU cycles: 50 ms,
// because the firmware ignores shorter contacts.
const minKeyHold = 16_000_000 / 20

// panel is the state of the panel's keys and knob.
type panel struct {
	origin  image.Point
	held    *keypad.Key
	since   uint64 // CPU cycle at which held went down
	wheel   float64
	knobPos int
}

func (p *panel) update(g *game) {
	fp := &g.m.MMIO.Panel
	x, y := ebiten.CursorPosition()
	at := image.Pt(x, y).Sub(p.origin)

	if p.held != nil && !ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) && g.m.CPU.Cycles()-p.since >= minKeyHold {
		fp.Release(p.held.PanelKey)
		p.held = nil
	}

	steps := 0
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		if d := at.Sub(keypad.Knob); d.X*d.X+d.Y*d.Y <= keypad.KnobRadius*keypad.KnobRadius {
			steps = 1
			if d.X < 0 {
				steps = -1
			}
		}
		for i := range keypad.Keys {
			k := &keypad.Keys[i]
			if !at.In(k.Rect) {
				continue
			}
			if p.held != nil {
				fp.Release(p.held.PanelKey)
			}
			fp.Press(k.PanelKey)
			p.held, p.since = k, g.m.CPU.Cycles()
			g.lastKey = k.Label
		}
	}
	_, dy := ebiten.Wheel()
	p.wheel += dy
	whole := int(p.wheel)
	p.wheel -= float64(whole)
	if steps += whole; steps != 0 {
		fp.Turn(steps)
		p.knobPos += steps
		g.lastKey = "knob"
	}
}

func (p *panel) draw(screen *ebiten.Image, x int) {
	p.origin = image.Pt(x, toolbarH)
	at := func(q image.Point) (float32, float32) {
		q = q.Add(p.origin)
		return float32(q.X), float32(q.Y)
	}
	ox, oy := at(image.Point{})
	h := screen.Bounds().Dy() - toolbarH
	vector.DrawFilledRect(screen, ox, oy, keypad.Width, float32(h), color.RGBA{0x20, 0x22, 0x22, 0xFF}, false)
	for i := range keypad.Keys {
		k := &keypad.Keys[i]
		c := color.RGBA{0x50, 0x54, 0x52, 0xFF}
		switch {
		case k == p.held:
			c = color.RGBA{0xB0, 0x78, 0x10, 0xFF}
		case k.PanelKey == device.KeyPreset:
			c = color.RGBA{0x1E, 0x6E, 0x34, 0xFF}
		}
		kx, ky := at(k.Rect.Min)
		vector.DrawFilledRect(screen, kx, ky, float32(k.Rect.Dx()), float32(k.Rect.Dy()), c, false)
		tx := int(kx) + (k.Rect.Dx()-6*len(k.Label))/2
		ebitenutil.DebugPrintAt(screen, k.Label, tx, int(ky)+2)
	}
	cx, cy := at(keypad.Knob)
	vector.DrawFilledCircle(screen, cx, cy, keypad.KnobRadius, color.RGBA{0xC8, 0xC8, 0xC0, 0xFF}, true)
	// The dent shows the knob's position, 40 steps to a turn.
	sin, cos := math.Sincos(2 * math.Pi * float64(p.knobPos) / 40)
	const dent = keypad.KnobRadius * 0.65
	vector.DrawFilledCircle(screen, cx+float32(dent*sin), cy-float32(dent*cos), 6, color.RGBA{0x98, 0x98, 0x90, 0xFF}, true)
}
