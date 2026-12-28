package saweb

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/analyzer"
	"github.com/windhooked/HP859X_SA/pkg/decode"
	"github.com/windhooked/HP859X_SA/pkg/rtltcp"
	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

// Where the receiver gets its signal from.
const (
	// viaIF: AUX IF OUTPUT of the analyzer, which stands still at a frequency and
	// moves everything around it to 21.4 MHz.
	viaIF = "if"
	// viaAntenna: an antenna, or any other source, without the analyzer.
	viaAntenna = "antenna"
)

const (
	ifHz          = 21.4e6
	ifMinHz       = 9e3
	ifMaxHz       = 26.5e9
	ifBandwidthHz = 3e6
	blocksPerS    = 15
	// usable is the part of the received band that is free of the filters' edges.
	usable = 0.45
	// receiverRetry is how long to wait after the receiver failed.
	receiverRetry = 2 * time.Second
	// SquelchOff is a level that everything is above.
	squelchOff = -200
)

// ReceiverState is what the interface shows about the receiver.
type ReceiverState struct {
	Link      string `json:"link"`
	On        bool   `json:"on"`
	Connected bool   `json:"connected"`
	Error     string `json:"error,omitempty"`
	Tuner     string `json:"tuner,omitempty"`
	ReceiverSettings
	Recording *IQInProcess `json:"recording,omitempty"`
	// Decoders lists what can be decoded; DecodeError says why that stopped, or what
	// is wrong with it.
	Decoders    []decode.Program `json:"decoders"`
	DecodeError string           `json:"decodeError,omitempty"`
	// TrackError says what is wrong with following a satellite.
	TrackError string `json:"trackError,omitempty"`
}

// ReceiverSettings are the user's choices.
type ReceiverSettings struct {
	Path string `json:"path"`
	// CenterHz is the middle of the received band. With viaIF it is the analyzer's
	// center frequency.
	CenterHz float64 `json:"centerHz"`
	// ListenHz is the frequency to listen to.
	ListenHz    float64  `json:"listenHz"`
	RateHz      int      `json:"rateHz"`
	Mode        sdr.Mode `json:"mode"`
	BandwidthHz float64  `json:"bandwidthHz"`
	SquelchDB   float64  `json:"squelchDb"` // -200 is off
	AutoGain    bool     `json:"autoGain"`
	GainDB      float64  `json:"gainDb"`
	// Mirrored corrects a band that arrives with its frequencies reversed, as the
	// analyzer's IF does. It applies to viaIF only.
	Mirrored bool `json:"mirrored"`
	PPM      int  `json:"ppm"`
	DigitalSettings
	// Decode is what is decoded, empty for nothing.
	Decode decode.Kind `json:"decode"`
	TrackSettings
}

// ReceiverChange holds settings to change; a nil field stays as it is.
type ReceiverChange struct {
	On          *bool     `json:"on"`
	Path        *string   `json:"path"`
	CenterHz    *float64  `json:"centerHz"`
	ListenHz    *float64  `json:"listenHz"`
	RateHz      *int      `json:"rateHz"`
	Mode        *sdr.Mode `json:"mode"`
	BandwidthHz *float64  `json:"bandwidthHz"`
	SquelchDB   *float64  `json:"squelchDb"`
	AutoGain    *bool     `json:"autoGain"`
	GainDB      *float64  `json:"gainDb"`
	Mirrored    *bool     `json:"mirrored"`
	PPM         *int      `json:"ppm"`
	DigitalChange
	Decode     *decode.Kind `json:"decode"`
	Track      *int         `json:"track"`
	RecordPass *bool        `json:"recordPass"`
}

// Reception is a short piece of what the receiver gets.
type Reception struct {
	TimeMs   int64   `json:"t"`
	CenterHz float64 `json:"centerHz"`
	RateHz   int     `json:"rateHz"`
	Spectrum []byte  `json:"spectrum"` // see sdr.Bins
	LevelDB  float64 `json:"levelDb"`
	Open     bool    `json:"open"`
	Overload bool    `json:"overload"`
	// Tracked is the satellite that is followed; nil if there is none.
	Tracked *Tracked `json:"tracked,omitempty"`
}

// overloaded is the part of the samples out of range from which to warn.
const overloaded = 1e-3

var (
	errNoReceiver   = errors.New("no receiver is set up: start saweb with -receiver")
	errNotReceiving = errors.New("the receiver is not on")
)

// Receiver runs an RTL-SDR.
type Receiver struct {
	engine *Engine
	dial   func() (*rtltcp.Client, error)

	changing sync.Mutex // held while a change is carried out

	mu        sync.Mutex
	state     ReceiverState
	stop      context.CancelFunc // ends the reception
	stopped   chan struct{}
	restore   *analyzer.Settings // the analyzer's, from before
	resume    bool               // it was sweeping
	recorder  *iqRecorder
	listeners map[*listener]bool
	capture   *capture // for Identify

	identifying sync.Mutex
}

func newReceiver(e *Engine) *Receiver {
	if e.cfg.Receiver == nil {
		return nil
	}
	usual := ReceiverSettings{
		Path: viaIF, CenterHz: 100e6, ListenHz: 100e6, RateHz: sdr.Rates[0], Mode: sdr.WFM,
		BandwidthHz: sdr.Bandwidths[sdr.WFM].Usual, SquelchDB: squelchOff, AutoGain: true, GainDB: 20, Mirrored: true,
		DigitalSettings: DigitalSettings{Modulation: sdr.QPSK, SymbolRate: 18e3, RollOff: 0.35, WidthHz: 40e3},
	}
	r := &Receiver{engine: e, dial: e.cfg.Receiver, listeners: map[*listener]bool{},
		state: ReceiverState{Link: e.cfg.ReceiverLink, ReceiverSettings: usual, Decoders: decode.Programs()}}
	r.publish()
	return r
}

// publish passes the state on. The caller holds mu, or is alone.
func (r *Receiver) publish() {
	s := r.state
	if r.recorder != nil {
		p := r.recorder.info
		s.Recording = &p
	}
	r.engine.update(func(e *State) { e.Receiver = &s })
}

// apply returns the settings after a change.
func (s ReceiverSettings) apply(c ReceiverChange) (ReceiverSettings, error) {
	set(&s.RateHz, c.RateHz)
	set(&s.SquelchDB, c.SquelchDB)
	set(&s.AutoGain, c.AutoGain)
	set(&s.GainDB, c.GainDB)
	set(&s.Mirrored, c.Mirrored)
	set(&s.PPM, c.PPM)
	set(&s.Path, c.Path)
	if c.Mode != nil && *c.Mode != s.Mode {
		s.Mode, s.BandwidthHz = *c.Mode, sdr.Bandwidths[*c.Mode].Usual
	}
	set(&s.BandwidthHz, c.BandwidthHz)

	offset := s.ListenHz - s.CenterHz
	reach := usable * float64(s.RateHz)
	if c.CenterHz != nil {
		s.CenterHz = math.Round(*c.CenterHz)
		s.ListenHz = s.CenterHz + offset
	}
	if c.ListenHz != nil {
		s.ListenHz = math.Round(*c.ListenHz)
		if c.CenterHz == nil && math.Abs(s.ListenHz-s.CenterHz) > reach {
			s.CenterHz = s.ListenHz
		}
	}
	if math.Abs(s.ListenHz-s.CenterHz) > reach {
		s.ListenHz = s.CenterHz
	}

	lo, hi := float64(rtltcp.MinHz), float64(rtltcp.MaxHz)
	switch s.Path {
	case viaIF:
		lo, hi = ifMinHz, ifMaxHz
	case viaAntenna:
	default:
		return s, fmt.Errorf("unknown connection %q", s.Path)
	}
	switch {
	case !(s.CenterHz >= lo && s.CenterHz <= hi):
		return s, fmt.Errorf("the frequency must be from %g to %g MHz", lo/1e6, hi/1e6)
	case !slices.Contains(sdr.Rates, s.RateHz):
		return s, fmt.Errorf("the width must be one of %v Hz", sdr.Rates)
	case !(s.GainDB >= 0 && s.GainDB <= rtltcp.MaxGainDB):
		return s, fmt.Errorf("the gain must be from 0 to %g dB", rtltcp.MaxGainDB)
	case s.PPM < -rtltcp.MaxPPM || s.PPM > rtltcp.MaxPPM:
		return s, fmt.Errorf("the correction must be from %d to %d ppm", -rtltcp.MaxPPM, rtltcp.MaxPPM)
	case math.IsNaN(s.SquelchDB):
		return s, errors.New("the squelch must be a number")
	}
	if err := s.channel().Check(); err != nil {
		return s, err
	}
	var err error
	if s.DigitalSettings, err = s.DigitalSettings.apply(c.DigitalChange, s.RateHz); err != nil {
		return s, err
	}
	if c.Track != nil && *c.Track != s.Track {
		s.TrackSettings = TrackSettings{Track: *c.Track}
	}
	if set(&s.RecordPass, c.RecordPass); s.Track == 0 {
		s.RecordPass = false
	}
	if set(&s.Decode, c.Decode); s.Decode != "" {
		err = s.decoding().Check()
	}
	return s, err
}

func set[T any](to, from *T) {
	if from != nil {
		*to = *from
	}
}

func (s ReceiverSettings) channel() sdr.Channel {
	return sdr.Channel{Mode: s.Mode, OffsetHz: s.ListenHz - s.CenterHz, BandwidthHz: s.BandwidthHz, SquelchDB: s.SquelchDB}
}

// Change changes settings and switches the receiver on or off.
func (r *Receiver) Change(ctx context.Context, c ReceiverChange) error {
	if r == nil {
		return errNoReceiver
	}
	r.changing.Lock()
	defer r.changing.Unlock()
	r.mu.Lock()
	was, recording := r.state, r.recorder != nil
	r.mu.Unlock()
	now, err := was.apply(c)
	if err != nil {
		return err
	}
	if c.Track != nil && *c.Track != 0 {
		if _, _, err := r.engine.satellites.find(*c.Track); err != nil {
			return err
		}
	}
	if recording && now.RateHz != was.RateHz {
		return errors.New("the width cannot change during a recording")
	}
	on := was.On
	set(&on, c.On)

	usesIF, usedIF := on && now.Path == viaIF, was.On && was.Path == viaIF
	switch {
	case usesIF && (!usedIF || c.On != nil || now.CenterHz != was.CenterHz):
		got, err := r.hold(ctx, now.CenterHz, usedIF)
		if err != nil {
			return err
		}
		now.moveTo(got)
	case usedIF && !usesIF:
		if err := r.letGo(ctx); err != nil && !errors.Is(err, errOffline) {
			return err
		}
	}

	r.mu.Lock()
	r.state.ReceiverSettings, r.state.On = now, on
	if c.Decode != nil {
		r.state.Decoders, r.state.DecodeError = decode.Programs(), ""
	}
	r.publish()
	r.mu.Unlock()
	switch {
	case on && !was.On:
		r.start()
	case !on && was.On:
		r.halt()
	}
	return nil
}

// moveTo moves the band, and what is listened to with it.
func (s *ReceiverSettings) moveTo(centerHz float64) {
	s.ListenHz += centerHz - s.CenterHz
	s.CenterHz = centerHz
}

// hold makes the analyzer stand still at a frequency, and returns the one that it
// took. Sweeps would disturb its IF output.
func (r *Receiver) hold(ctx context.Context, hz float64, held bool) (float64, error) {
	e := r.engine
	if err := e.idle(); err != nil {
		return 0, err
	}
	before := e.State()
	if before.Running {
		e.SetRunning(false)
	}
	span, rbw := 0.0, float64(ifBandwidthHz)
	if err := e.Apply(ctx, analyzer.Change{CenterHz: &hz, SpanHz: &span, RBWHz: &rbw}); err != nil {
		if before.Running {
			e.SetRunning(true)
		}
		return 0, err
	}
	if !held {
		r.mu.Lock()
		r.restore, r.resume = &before.Settings, before.Running
		r.mu.Unlock()
	}
	return e.State().Settings.CenterHz, nil
}

// letGo gives the analyzer the settings back that it had before hold, unless
// somebody changed the span since.
func (r *Receiver) letGo(ctx context.Context) error {
	r.mu.Lock()
	was, resume := r.restore, r.resume
	r.restore = nil
	r.mu.Unlock()
	e := r.engine
	if was == nil || e.State().Settings.SpanHz != 0 {
		return nil
	}
	auto := float64(analyzer.Auto)
	c := analyzer.Change{CenterHz: &was.CenterHz, SpanHz: &was.SpanHz, RBWHz: &auto}
	if was.SpanHz > 0 {
		c = analyzer.Change{StartHz: &was.StartHz, StopHz: &was.StopHz, RBWHz: &auto}
	}
	err := e.Apply(ctx, c)
	if err == nil && e.State().Settings.RBWHz != was.RBWHz {
		err = e.Apply(ctx, analyzer.Change{RBWHz: &was.RBWHz})
	}
	if err == nil && resume {
		e.SetRunning(true)
	}
	return err
}

// start begins to receive, and tries again after a failure.
func (r *Receiver) start() {
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	r.mu.Lock()
	r.stop, r.stopped = cancel, stopped
	r.mu.Unlock()
	go func() {
		defer close(stopped)
		for ctx.Err() == nil {
			err := r.session(ctx)
			r.StopRecording()
			r.mu.Lock()
			r.state.Connected, r.state.Error = false, ""
			if ctx.Err() == nil {
				r.state.Error = err.Error()
			}
			r.publish()
			r.mu.Unlock()
			select {
			case <-ctx.Done():
			case <-time.After(receiverRetry):
			}
		}
	}()
}

// halt stops receiving.
func (r *Receiver) halt() {
	if r == nil {
		return
	}
	r.mu.Lock()
	stop, stopped := r.stop, r.stopped
	r.stop = nil
	r.mu.Unlock()
	if stop != nil {
		stop()
		<-stopped
	}
}

// connect dials, which can take long, unless ctx ends first.
func (r *Receiver) connect(ctx context.Context) (*rtltcp.Client, error) {
	type result struct {
		c   *rtltcp.Client
		err error
	}
	done := make(chan result, 1)
	go func() {
		c, err := r.dial()
		done <- result{c, err}
	}()
	select {
	case d := <-done:
		return d.c, d.err
	case <-ctx.Done():
		go func() {
			if d := <-done; d.c != nil {
				d.c.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

// staleBlocks is how much was received with the old settings and is still under way
// when the receiver's settings change.
const staleBlocks = 3

// session uses one connection until it fails or ctx ends.
func (r *Receiver) session(ctx context.Context) error {
	c, err := r.connect(ctx)
	if err != nil {
		return err
	}
	defer context.AfterFunc(ctx, func() { c.Close() })()
	defer c.Close()
	r.mu.Lock()
	r.state.Connected, r.state.Error, r.state.Tuner = true, "", c.Tuner()
	r.publish()
	r.mu.Unlock()

	var (
		has   *ReceiverSettings // what the receiver was told
		hasHz uint32
		rx    *sdr.Receiver
		iq    []byte
		stale int
		block int
	)
	track := tracker{r: r, now: time.Now}
	pieces := make(chan piece, 2)
	defer close(pieces)
	go r.measure(pieces)
	undecoded, decoded := make(chan piece, blocksPerS), make(chan struct{})
	go func() {
		defer close(decoded)
		r.decode(undecoded)
	}()
	defer func() {
		close(undecoded)
		<-decoded // no message comes after the receiver is off
	}()
	for {
		want := r.follow()
		hz := uint32(ifHz)
		if want.Path == viaAntenna {
			hz = uint32(want.CenterHz)
		}
		if has == nil || has.RateHz != want.RateHz {
			if rx, err = sdr.New(want.RateHz, want.channel()); err != nil {
				return err
			}
			iq = make([]byte, 2*want.RateHz/blocksPerS)
			err = errors.Join(err, c.SetRate(want.RateHz))
			stale = staleBlocks
		}
		if has == nil || hasHz != hz {
			err = errors.Join(err, c.SetFrequency(hz))
			stale = staleBlocks
		}
		if has == nil || has.AutoGain != want.AutoGain || has.GainDB != want.GainDB {
			err = errors.Join(err, c.SetGain(want.GainDB, want.AutoGain))
		}
		if has == nil || has.PPM != want.PPM {
			err = errors.Join(err, c.SetCorrection(want.PPM))
		}
		has, hasHz = &want, hz
		if err = errors.Join(err, rx.Set(want.channel())); err != nil {
			return err
		}
		if err := c.Read(iq); err != nil {
			return err
		}
		if stale > 0 {
			stale--
			continue
		}
		if want.Path == viaIF && want.Mirrored {
			sdr.Mirror(iq)
		}
		clipped := sdr.Clipped(iq) // before the correction, which can hide it
		tracked := track.follow(want, iq)
		block++
		p := piece{number: block, set: want}
		if want.Analyse || want.Decode != "" {
			p.iq = slices.Clone(iq)
		}
		if want.Analyse {
			select {
			case pieces <- p:
			default: // the computer is too slow for all of them
			}
		}
		select {
		case undecoded <- p: // also if there is nothing to decode, to stop it
		default:
			r.decodeProblem("this computer is too slow to decode all of the signal")
		}
		b := rx.Process(iq)
		b.Clipped = clipped
		r.deliver(want, iq, b, tracked)
	}
}

// follow returns the settings. With viaIF the band is where the analyzer is, which
// can also be tuned without the receiver.
func (r *Receiver) follow() ReceiverSettings {
	at := r.engine.State()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state.Path == viaIF && at.Connected && at.Settings.CenterHz != r.state.CenterHz {
		r.state.moveTo(at.Settings.CenterHz)
		r.publish()
	}
	return r.state.ReceiverSettings
}

// deliver passes on a block that was received with settings s.
func (r *Receiver) deliver(s ReceiverSettings, iq []byte, b sdr.Block, tracked *Tracked) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.collect(s, iq)
	if r.recorder != nil {
		before := r.recorder.info.Seconds
		if err := r.recorder.add(iq, s.CenterHz); err != nil {
			r.finishRecording()
			r.state.Error = "recording stopped: " + err.Error()
			r.publish()
		} else if int(before) != int(r.recorder.info.Seconds) {
			r.publish()
		}
	}
	if len(r.listeners) > 0 {
		sound := make([]byte, 0, 2*len(b.Audio))
		for _, v := range b.Audio {
			sound = binary.LittleEndian.AppendUint16(sound, uint16(v))
		}
		for l := range r.listeners {
			select {
			case l.sound <- sound:
			default: // it is too slow
			}
		}
	}
	r.engine.receive(&Reception{
		TimeMs: time.Now().UnixMilli(), CenterHz: s.CenterHz, RateHz: s.RateHz, Spectrum: b.Spectrum,
		LevelDB: math.Round(b.LevelDB*10) / 10, Open: b.Open, Overload: b.Clipped > overloaded,
		Tracked: tracked,
	})
}

// listener is one browser page that plays the sound.
type listener struct{ sound chan []byte }

func (r *Receiver) listen() *listener {
	l := &listener{make(chan []byte, blocksPerS)}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.listeners[l] = true
	return l
}

func (r *Receiver) unlisten(l *listener) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.listeners, l)
}

// StartRecording writes the received samples from now on to a file.
func (r *Receiver) StartRecording(label string) error {
	if r == nil {
		return errNoReceiver
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.recorder != nil:
		return errors.New("already recording")
	case !r.state.Connected:
		return errNotReceiving
	}
	rec, err := newIQRecorder(r.engine.cfg.DataDir, label, r.state.RateHz, r.state.Tuner)
	if err != nil {
		return err
	}
	if x, _, err := r.engine.satellites.find(r.state.Track); err == nil {
		rec.meta.Global.Description = strings.TrimSpace(fmt.Sprintf("%s (without the Doppler shift of %s at %g MHz)",
			label, x.Name, r.state.ListenHz/1e6))
	}
	r.recorder, r.state.Error = rec, ""
	r.publish()
	return nil
}

// StopRecording finishes the recording, if there is one.
func (r *Receiver) StopRecording() error {
	if r == nil {
		return errNoReceiver
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.recorder == nil {
		return nil
	}
	err := r.finishRecording()
	r.publish()
	return err
}

// finishRecording is for callers that hold mu.
func (r *Receiver) finishRecording() error {
	err := r.recorder.close()
	r.recorder = nil
	return err
}
