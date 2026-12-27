// Package keypad places the front panel's keys and knob in the GUI, laid out like
// the front of the 8593E. Positions are in pixels from the panel's top left.
package keypad

import (
	"image"

	"github.com/windhooked/HP859X_SA/pkg/emu/device"
)

const (
	Width  = 424
	Height = 256

	keyW, keyH       = 52, 20
	keyStepX, keyRow = 56, 24
	groupX           = 144 // the keys right of the knob
)

// Key is one key on the panel.
type Key struct {
	device.PanelKey
	Label string
	Rect  image.Rectangle
}

var (
	Keys = layOut()
	Knob = image.Pt(88, 158) // center
)

const KnobRadius = 34

func layOut() []Key {
	var keys []Key
	add := func(k device.PanelKey, label string, x, y, w int) {
		keys = append(keys, Key{k, label, image.Rect(x, y, x+w, y+keyH)})
	}
	// The six keys beside the menu on the screen.
	for i := 0; i < 6; i++ {
		add(device.KeySoft1+device.PanelKey(i), "<", 6, 22+i*39, 24)
	}
	for i, l := range []string{"FREQUENCY", "SPAN", "AMPLITUDE"} {
		add(device.KeyFrequency+device.PanelKey(i), l, 48, 4+i*keyRow, 80)
	}
	add(device.KeyWindowOn, "ON", 40, 88, 30)
	add(device.KeyWindowNext, "NEXT", 72, 88, 30)
	add(device.KeyWindowZoom, "ZOOM", 104, 88, 30)
	add(device.KeyStepDown, "DOWN", 44, 210, 42)
	add(device.KeyStepUp, "UP", 90, 210, 42)

	type label struct {
		key  device.PanelKey
		text string
	}
	row := func(y int, labels ...label) {
		for i, l := range labels {
			add(l.key, l.text, groupX+i*keyStepX, y, keyW)
		}
	}
	row(4, label{device.KeyPreset, "PRESET"}, label{device.KeyConfig, "CONFIG"}, label{device.KeyCal, "CAL"},
		label{device.KeyAuxCtrl, "AUX CTRL"}, label{device.KeyCopy, "COPY"})
	row(4+keyRow, label{device.KeyMode, "MODE"}, label{device.KeySave, "SAVE"}, label{device.KeyRecall, "RECALL"},
		label{device.KeyMeasUser, "MEAS/USR"}, label{device.KeySingleSweep, "SGL SWP"})
	row(64, label{device.KeyMarker, "MKR"}, label{device.KeyMarkerTo, "MKR ->"}, label{device.KeySweep, "SWEEP"},
		label{device.KeyBW, "BW"}, label{device.KeyTrig, "TRIG"})
	row(64+keyRow, label{device.KeyMarkerFunction, "MKR FCTN"}, label{device.KeyPeakSearch, "PK SRCH"},
		label{device.KeyAutoCouple, "AUTO CPL"}, label{device.KeyTrace, "TRACE"}, label{device.KeyDisplay, "DISPLAY"})
	const data = 132
	row(data, label{device.Key7, "7"}, label{device.Key8, "8"}, label{device.Key9, "9"})
	row(data+keyRow, label{device.Key4, "4"}, label{device.Key5, "5"}, label{device.Key6, "6"})
	row(data+2*keyRow, label{device.Key1, "1"}, label{device.Key2, "2"}, label{device.Key3, "3"})
	row(data+3*keyRow, label{device.Key0, "0"}, label{device.KeyPoint, "."}, label{device.KeyBackspace, "- BK SP"})
	for i, l := range []string{"GHz +dBm dB", "MHz -dBm s", "kHz mV ms", "Hz uV us ENT"} {
		add(device.KeyGHz+device.PanelKey(i), l, groupX+3*keyStepX, data+i*keyRow, keyStepX+keyW)
	}
	return keys
}
