package saweb

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

// digitalEvery is how often a digital signal is measured, if the computer keeps up.
const digitalEvery = 200 * time.Millisecond

// identifyWait is how long Identify may take. A Raspberry Pi needs a while.
const identifyWait = time.Minute

// DigitalSettings say what the signal that is listened to is measured as.
type DigitalSettings struct {
	Analyse    bool           `json:"analyse"`
	Modulation sdr.Modulation `json:"modulation"`
	SymbolRate float64        `json:"symbolRate"`
	// RollOff is for the linear modulations. For the others WidthHz is the width of
	// the filter.
	RollOff float64 `json:"rollOff"`
	WidthHz float64 `json:"widthHz"`
}

// DigitalChange holds settings to change; a nil field stays as it is.
type DigitalChange struct {
	Analyse    *bool           `json:"analyse"`
	Modulation *sdr.Modulation `json:"modulation"`
	SymbolRate *float64        `json:"symbolRate"`
	RollOff    *float64        `json:"rollOff"`
	WidthHz    *float64        `json:"widthHz"`
}

func (s DigitalSettings) digital() sdr.Digital {
	return sdr.Digital{Modulation: s.Modulation, SymbolRate: s.SymbolRate, RollOff: s.RollOff, WidthHz: s.WidthHz}
}

// apply returns the settings after a change; rate is that of the samples.
func (s DigitalSettings) apply(c DigitalChange, rate int) (DigitalSettings, error) {
	set(&s.Analyse, c.Analyse)
	set(&s.Modulation, c.Modulation)
	set(&s.SymbolRate, c.SymbolRate)
	set(&s.RollOff, c.RollOff)
	set(&s.WidthHz, c.WidthHz)
	if c.WidthHz == nil && c.SymbolRate != nil && s.WidthHz < 1.5*s.SymbolRate {
		s.WidthHz = 2 * s.SymbolRate // the old width was for a slower signal
	}
	if !s.Analyse && c == (DigitalChange{Analyse: c.Analyse}) {
		return s, nil // it does not matter until it is used
	}
	return s, s.digital().Check(rate)
}

// DigitalResult is a measurement, with what it was made of.
type DigitalResult struct {
	TimeMs     int64          `json:"t"`
	ListenHz   float64        `json:"listenHz"`
	Modulation sdr.Modulation `json:"modulation"`
	sdr.Measurement
}

// piece is a received block for the measurement.
type piece struct {
	number int
	set    ReceiverSettings
	iq     []byte
}

// measure measures the digital signal in pieces until there are no more. It runs apart
// from the reception, which must not wait for it, so pieces can be missing.
func (r *Receiver) measure(pieces <-chan piece) {
	type signal struct {
		sdr.Digital
		offset float64
		rate   int
	}
	var (
		meter *sdr.Meter
		of    signal
		last  int
		began time.Time // when the first piece for the next measurement came
		next  time.Time
	)
	for p := range pieces {
		if time.Now().Before(next) {
			continue
		}
		is := signal{p.set.digital(), p.set.ListenHz - p.set.CenterHz, p.set.RateHz}
		switch {
		case meter == nil || is != of:
			meter, of = sdr.NewMeter(is.rate, is.Digital, is.offset), is
		case p.number != last+1:
			meter.Restart()
		}
		if last = p.number; began.IsZero() {
			began = time.Now()
		}
		if m := meter.Add(sdr.Samples(p.iq)); m != nil {
			next, began = began.Add(digitalEvery), time.Time{}
			r.engine.measured(&DigitalResult{time.Now().UnixMilli(), p.set.ListenHz, is.Modulation, *m})
		}
	}
}

// capture collects samples for Identify.
type capture struct {
	set  ReceiverSettings
	iq   []byte
	need int
	done chan error
}

// collect adds a block to the capture, if there is one. The caller holds mu.
func (r *Receiver) collect(s ReceiverSettings, iq []byte) {
	c := r.capture
	if c == nil || c.iq == nil && s != r.state.ReceiverSettings {
		return // none, or this block is from before the last change
	}
	if c.iq == nil {
		c.set, c.need = s, int(2*sdr.IdentifySeconds*float64(s.RateHz))
	}
	if s.CenterHz != c.set.CenterHz || s.RateHz != c.set.RateHz {
		r.capture = nil
		c.done <- errMoved
		return
	}
	if c.iq = append(c.iq, iq...); len(c.iq) >= c.need {
		r.capture = nil
		c.done <- nil
	}
}

var errMoved = errors.New("the receiver was tuned meanwhile: try again")

// Identify finds out what digital signal is near the frequency listened to, and sets
// the measurement up for it.
func (r *Receiver) Identify(ctx context.Context, _ struct{}) error {
	if r == nil {
		return errNoReceiver
	}
	if !r.identifying.TryLock() {
		return errors.New("already identifying")
	}
	defer r.identifying.Unlock()
	ctx, cancel := context.WithTimeout(ctx, identifyWait)
	defer cancel()
	c := &capture{done: make(chan error, 1)}
	r.mu.Lock()
	connected := r.state.Connected
	if connected {
		r.capture = c
	}
	r.mu.Unlock()
	if !connected {
		return errNotReceiving
	}
	select {
	case err := <-c.done:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		r.mu.Lock()
		r.capture = nil
		r.mu.Unlock()
		return errors.New("the receiver sends nothing")
	}
	found, hz, err := sdr.Identify(sdr.Samples(c.iq), c.set.RateHz, c.set.ListenHz-c.set.CenterHz)
	if err != nil {
		return err
	}
	r.mu.Lock()
	now := r.state.ReceiverSettings
	r.mu.Unlock()
	if now.CenterHz != c.set.CenterHz || now.ListenHz != c.set.ListenHz || now.RateHz != c.set.RateHz {
		return errMoved
	}
	on, listen := true, math.Round(c.set.CenterHz+hz)
	change := DigitalChange{Analyse: &on, Modulation: &found.Modulation, SymbolRate: &found.SymbolRate, WidthHz: &found.WidthHz}
	if found.Modulation.Linear() {
		change.RollOff = &found.RollOff
	}
	return r.Change(ctx, ReceiverChange{ListenHz: &listen, DigitalChange: change})
}
