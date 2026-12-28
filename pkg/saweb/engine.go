// Package saweb is the server behind the browser interface for the analyzer. One
// goroutine, the engine, owns the instrument; everything else asks it.
package saweb

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/analyzer"
	"github.com/windhooked/HP859X_SA/pkg/gpib"
	"github.com/windhooked/HP859X_SA/pkg/rtltcp"
)

// Config says how to reach the instrument and where to keep files.
type Config struct {
	Dial func() (gpib.Conn, error)
	// Link describes the connection to the user.
	Link string
	// Emulator is true when no real hardware can be harmed.
	Emulator bool
	// MinAttenDB is the lowest input attenuation the user may choose.
	MinAttenDB float64
	// DataDir holds recordings and saved items.
	DataDir string

	// Receiver connects to an RTL-SDR; nil if there is none. ReceiverLink describes
	// the connection to the user.
	Receiver     func() (*rtltcp.Client, error)
	ReceiverLink string

	// SatelliteSources is where satellite data comes from; empty for the usual places.
	SatelliteSources SatelliteSources
}

// State is what the interface shows about the instrument.
type State struct {
	Connected  bool                `json:"connected"`
	Error      string              `json:"error,omitempty"`
	Link       string              `json:"link"`
	Emulator   bool                `json:"emulator"`
	MinAttenDB float64             `json:"minAttenDb"`
	Identity   analyzer.Identity   `json:"identity"`
	Settings   analyzer.Settings   `json:"settings"`
	Running    bool                `json:"running"`
	Released   bool                `json:"released"` // the front panel is in control
	Recording  *RecordingInProcess `json:"recording,omitempty"`
	Scan       *ScanProgress       `json:"scan,omitempty"`
	Receiver   *ReceiverState      `json:"receiver,omitempty"`
}

// Trace is one finished sweep.
type Trace struct {
	Seq      int               `json:"seq"`
	TimeMs   int64             `json:"t"`
	Settings analyzer.Settings `json:"settings"`
	Levels   []float64         `json:"levels"`
}

const (
	retryDelay = 3 * time.Second
	// interruptible is the sweep time from which a request abandons the sweep
	// instead of waiting for its end.
	interruptible = 0.5
)

var (
	errOffline  = errors.New("the analyzer is not connected")
	errReleased = errors.New("the front panel is in control: take control first")
	errScanning = errors.New("a wide scan is in progress")
)

type request struct {
	do   func(*analyzer.Analyzer) error
	done chan error
}

// Engine runs the instrument.
type Engine struct {
	cfg        Config
	requests   chan request
	receiver   *Receiver // nil if there is none
	satellites *satellites

	mu        sync.Mutex
	state     State
	waiting   int                // requests not yet picked up
	wake      chan struct{}      // tells the engine that waiting went down
	interrupt context.CancelFunc // abandons a long sweep
	cancelJob context.CancelFunc // stops the scan
	recorder  *recorder
	scan      *Scan
	subs      map[*subscriber]bool
	decoded   []Decoded // the last ones
	seq       int
}

// NewEngine returns an engine; Run starts it.
func NewEngine(cfg Config) *Engine {
	e := &Engine{
		cfg:      cfg,
		requests: make(chan request),
		wake:     make(chan struct{}, 1),
		subs:     map[*subscriber]bool{},
		state: State{Link: cfg.Link, Emulator: cfg.Emulator, MinAttenDB: cfg.MinAttenDB,
			Running: true, Error: "connecting"},
	}
	e.satellites = newSatellites(cfg)
	e.receiver = newReceiver(e)
	return e
}

// Run connects, and connects again after a failure, until ctx ends. It then gives
// the instrument back to its front panel.
func (e *Engine) Run(ctx context.Context) {
	for ctx.Err() == nil {
		err := e.session(ctx)
		if ctx.Err() != nil {
			break
		}
		e.update(func(s *State) {
			s.Connected, s.Released, s.Scan = false, false, nil
			s.Error = err.Error()
		})
		e.refuse(ctx, retryDelay)
	}
	e.StopRecording()
	e.receiver.halt()
}

// refuse answers requests with an error for a while.
func (e *Engine) refuse(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			return
		case r := <-e.requests:
			r.done <- errOffline
		}
	}
}

// session uses one connection until it fails or ctx ends.
func (e *Engine) session(ctx context.Context) error {
	conn, err := e.cfg.Dial()
	if err != nil {
		return err
	}
	a, err := analyzer.New(conn, e.cfg.MinAttenDB)
	if err != nil {
		conn.Close()
		return err
	}
	defer a.Close()
	e.update(func(s *State) {
		s.Connected, s.Error, s.Identity, s.Settings = true, "", a.Identity(), a.Settings()
	})
	for {
		if !e.sweeping() {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-e.wake:
			case r := <-e.requests:
				r.done <- r.do(a)
			}
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := e.sweep(ctx, a); err != nil {
			return err
		}
	}
}

// sweeping reports whether to take a sweep next, instead of waiting for a request.
func (e *Engine) sweeping() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state.Running && !e.state.Released && e.waiting == 0
}

// sweep takes one sweep and passes it on. A request can cut a long one short.
func (e *Engine) sweep(ctx context.Context, a *analyzer.Analyzer) error {
	sweepCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	e.mu.Lock()
	if a.Settings().SweepS >= interruptible {
		e.interrupt = cancel
	}
	if e.waiting > 0 {
		cancel()
	}
	e.mu.Unlock()
	levels, err := a.Sweep(sweepCtx)
	e.mu.Lock()
	e.interrupt = nil
	e.mu.Unlock()
	if errors.Is(err, context.Canceled) {
		return nil
	}
	if err != nil {
		return err
	}
	e.publish(a.Settings(), levels)
	return nil
}

func (e *Engine) publish(set analyzer.Settings, levels []float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seq++
	t := &Trace{Seq: e.seq, TimeMs: time.Now().UnixMilli(), Settings: set, Levels: levels}
	if e.recorder != nil {
		if err := e.recorder.add(t); err != nil {
			e.recorder.close()
			e.recorder, e.state.Recording = nil, nil
			e.state.Error = "recording stopped: " + err.Error()
		} else {
			r := e.recorder.progress()
			e.state.Recording = &r
		}
		e.sendState()
	}
	for s := range e.subs {
		s.putTrace(t)
	}
}

// ask runs do on the engine's goroutine, between sweeps.
func (e *Engine) ask(ctx context.Context, do func(*analyzer.Analyzer) error) error {
	e.mu.Lock()
	e.waiting++
	if e.interrupt != nil {
		e.interrupt()
	}
	e.mu.Unlock()
	picked := func() {
		e.mu.Lock()
		e.waiting--
		e.mu.Unlock()
		// The engine may already be done with the request, and be waiting for
		// another because this one still counted.
		select {
		case e.wake <- struct{}{}:
		default:
		}
	}
	r := request{do: do, done: make(chan error, 1)}
	select {
	case <-ctx.Done():
		picked()
		return ctx.Err()
	case e.requests <- r:
		picked()
		return <-r.done
	}
}

// Apply changes settings.
func (e *Engine) Apply(ctx context.Context, c analyzer.Change) error {
	if err := e.idle(); err != nil {
		return err
	}
	return e.ask(ctx, func(a *analyzer.Analyzer) error {
		err := a.Apply(c)
		e.update(func(s *State) { s.Settings = a.Settings() })
		return err
	})
}

// idle returns an error when settings cannot change now.
func (e *Engine) idle() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	switch {
	case !e.state.Connected:
		return errOffline
	case e.state.Released:
		return errReleased
	case e.state.Scan != nil:
		return errScanning
	}
	return nil
}

// SetRunning starts or stops continuous sweeps.
func (e *Engine) SetRunning(on bool) {
	e.update(func(s *State) { s.Running = on })
	// Wake the engine, which may be waiting for a request.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	e.ask(ctx, func(*analyzer.Analyzer) error { return nil })
}

// Single takes one sweep and stops.
func (e *Engine) Single(ctx context.Context) error {
	if err := e.idle(); err != nil {
		return err
	}
	e.update(func(s *State) { s.Running = false })
	return e.ask(ctx, func(a *analyzer.Analyzer) error { return e.sweep(ctx, a) })
}

// SetReleased gives control to the front panel, or takes it back.
func (e *Engine) SetReleased(ctx context.Context, on bool) error {
	e.mu.Lock()
	same, connected, scanning := e.state.Released == on, e.state.Connected, e.state.Scan != nil
	e.mu.Unlock()
	switch {
	case !connected:
		return errOffline
	case scanning:
		return errScanning
	case same:
		return nil
	}
	return e.ask(ctx, func(a *analyzer.Analyzer) error {
		do := a.Take
		if on {
			do = a.Release
		}
		if err := do(); err != nil {
			return err
		}
		e.update(func(s *State) { s.Released, s.Settings = on, a.Settings() })
		return nil
	})
}

// StartRecording writes every sweep from now on to a file.
func (e *Engine) StartRecording(label string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.recorder != nil {
		return errors.New("already recording")
	}
	r, err := newRecorder(e.cfg.DataDir, label, e.state.Identity)
	if err != nil {
		return err
	}
	e.recorder = r
	p := r.progress()
	e.state.Recording = &p
	e.sendState()
	return nil
}

// StopRecording finishes the recording, if there is one.
func (e *Engine) StopRecording() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.recorder == nil {
		return nil
	}
	err := e.recorder.close()
	e.recorder, e.state.Recording = nil, nil
	e.sendState()
	return err
}

// State returns the present state.
func (e *Engine) State() State {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state
}

func (e *Engine) update(f func(*State)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	f(&e.state)
	e.sendState()
}

// sendState passes the state on. The caller holds mu.
func (e *Engine) sendState() {
	for s := range e.subs {
		s.putState(e.state)
	}
}

// subscriber is one open browser page. A page that is too slow misses traces, but
// always gets the latest one and the latest state.
type subscriber struct {
	wake chan struct{}
	mu   sync.Mutex
	news
}

// news is what a subscriber has not seen yet.
type news struct {
	state *State
	trace *Trace
	parts []*ScanPart
	heard *Reception
	found *DigitalResult
	said  []Decoded
}

func (e *Engine) subscribe() *subscriber {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := &subscriber{wake: make(chan struct{}, 1)}
	e.subs[s] = true
	s.putState(e.state)
	s.putDecoded(e.decoded)
	return s
}

func (e *Engine) unsubscribe(s *subscriber) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.subs, s)
}

func (s *subscriber) put(f func()) {
	s.mu.Lock()
	f()
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *subscriber) putState(v State)    { s.put(func() { s.state = &v }) }
func (s *subscriber) putTrace(t *Trace)   { s.put(func() { s.trace = t }) }
func (s *subscriber) putPart(p *ScanPart) { s.put(func() { s.parts = append(s.parts, p) }) }

// take returns what is new, and forgets it.
func (s *subscriber) take() news {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.news
	s.news = news{}
	return n
}

// measured passes a measurement of a digital signal on.
func (e *Engine) measured(v *DigitalResult) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for s := range e.subs {
		s.put(func() { s.found = v })
	}
}

// receive passes a piece of reception on.
func (e *Engine) receive(v *Reception) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for s := range e.subs {
		s.put(func() { s.heard = v })
	}
}
