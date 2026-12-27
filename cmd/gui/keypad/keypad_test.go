package keypad

import (
	"image"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/device"
)

// TestLayout checks that every key is on the panel once, fits its label,
// and overlaps nothing.
func TestLayout(t *testing.T) {
	seen := map[device.PanelKey]bool{}
	knob := image.Rectangle{Min: Knob, Max: Knob}.Inset(-KnobRadius)
	for i, k := range Keys {
		if seen[k.PanelKey] {
			t.Errorf("%s: key %d is there twice", k.Label, k.PanelKey)
		}
		seen[k.PanelKey] = true
		if !k.Rect.In(image.Rect(0, 0, Width, Height)) || k.Rect.Overlaps(knob) {
			t.Errorf("%s at %v is outside the panel or on the knob", k.Label, k.Rect)
		}
		if 6*len(k.Label) > k.Rect.Dx() {
			t.Errorf("%s is wider than its key", k.Label)
		}
		for _, o := range Keys[:i] {
			if k.Rect.Overlaps(o.Rect) {
				t.Errorf("%s overlaps %s", k.Label, o.Label)
			}
		}
	}
	if len(seen) != device.NumPanelKeys {
		t.Errorf("%d keys, want %d", len(seen), device.NumPanelKeys)
	}
}
