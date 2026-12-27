package saweb

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/analyzer"
)

// ScanRequest asks for a wide scan: the range is split into equal sweeps, which
// are joined, so that the result has far more than one sweep's points.
type ScanRequest struct {
	StartHz float64 `json:"startHz"`
	StopHz  float64 `json:"stopHz"`
	Sweeps  int     `json:"sweeps"`
	// RBWHz is the resolution bandwidth, or 0 to leave it as it is.
	RBWHz float64 `json:"rbwHz,omitempty"`
}

// ScanProgress says how far the scan is.
type ScanProgress struct {
	ScanRequest
	Done int `json:"done"`
}

// Scan is a finished scan. Point i is at StartHz + i*StepHz.
type Scan struct {
	StartHz  float64           `json:"startHz"`
	StepHz   float64           `json:"stepHz"`
	TimeMs   int64             `json:"t"`
	Settings analyzer.Settings `json:"settings"` // of the last sweep
	Levels   []float64         `json:"levels"`
}

// ScanPart is one sweep of the scan in progress, starting at point First.
type ScanPart struct {
	First  int       `json:"first"`
	StepHz float64   `json:"stepHz"`
	Levels []float64 `json:"levels"`
}

const maxScanSweeps = 250 // 100,001 points

func (r ScanRequest) check() error {
	const minStepHz = 1
	switch steps := float64(r.Sweeps * (analyzer.Points - 1)); {
	case r.Sweeps < 1 || r.Sweeps > maxScanSweeps:
		return fmt.Errorf("a scan takes 1 to %d sweeps", maxScanSweeps)
	case r.StopHz-r.StartHz < steps*minStepHz:
		return errors.New("the range is too narrow for that many sweeps")
	}
	return nil
}

// StartScan begins a wide scan. The settings it changes are put back at the end.
func (e *Engine) StartScan(ctx context.Context, r ScanRequest) error {
	if err := r.check(); err != nil {
		return err
	}
	if err := e.idle(); err != nil {
		return err
	}
	jobCtx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		defer cancel()
		finished <- e.ask(ctx, func(a *analyzer.Analyzer) error {
			e.mu.Lock()
			if e.state.Scan != nil {
				e.mu.Unlock()
				return errScanning
			}
			e.scan, e.cancelJob = nil, cancel
			e.state.Scan = &ScanProgress{ScanRequest: r}
			e.sendState()
			e.mu.Unlock()
			close(started)
			scan, err := e.runScan(jobCtx, a, r)
			e.update(func(s *State) {
				s.Scan, s.Settings = nil, a.Settings()
				e.cancelJob = nil
				if err == nil {
					e.scan = scan
				} else if !errors.Is(err, context.Canceled) {
					s.Error = "scan stopped: " + err.Error()
				}
			})
			return nil
		})
	}()
	select {
	case <-started:
		return nil
	case err := <-finished:
		return err
	}
}

func (e *Engine) runScan(ctx context.Context, a *analyzer.Analyzer, r ScanRequest) (scan *Scan, err error) {
	before := a.Settings()
	defer func() {
		back := analyzer.Change{StartHz: &before.StartHz, StopHz: &before.StopHz}
		if r.RBWHz > 0 {
			back.RBWHz = &before.RBWHz
		}
		if e := a.Apply(back); err == nil {
			err = e
		}
	}()
	const steps = analyzer.Points - 1
	width := (r.StopHz - r.StartHz) / float64(r.Sweeps)
	scan = &Scan{StartHz: r.StartHz, StepHz: width / steps}
	for i := range r.Sweeps {
		start := r.StartHz + float64(i)*width
		stop := start + width
		c := analyzer.Change{StartHz: &start, StopHz: &stop}
		if i == 0 && r.RBWHz > 0 {
			c.RBWHz = &r.RBWHz
		}
		if err := a.Apply(c); err != nil {
			return nil, err
		}
		// A point's width is the most that rounding may move a sweep.
		if got := a.Settings(); abs(got.StartHz-start) > scan.StepHz+1 || abs(got.StopHz-stop) > scan.StepHz+1 {
			return nil, fmt.Errorf("the analyzer cannot sweep %.0f to %.0f Hz", start, stop)
		}
		levels, err := a.Sweep(ctx)
		if err != nil {
			return nil, err
		}
		first := len(scan.Levels)
		if i > 0 { // the first point repeats the last one of the previous sweep
			first--
			levels[0] = max(levels[0], scan.Levels[first])
			scan.Levels = scan.Levels[:first]
		}
		scan.Levels = append(scan.Levels, levels...)
		part := &ScanPart{First: first, StepHz: scan.StepHz, Levels: levels}
		e.mu.Lock()
		e.state.Scan = &ScanProgress{ScanRequest: r, Done: i + 1}
		e.sendState()
		for s := range e.subs {
			s.putPart(part)
		}
		e.mu.Unlock()
	}
	scan.TimeMs, scan.Settings = time.Now().UnixMilli(), a.Settings()
	return scan, nil
}

func abs(x float64) float64 { return max(x, -x) }

// CancelScan stops a scan in progress.
func (e *Engine) CancelScan() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cancelJob != nil {
		e.cancelJob()
	}
}

// LastScan returns the last finished scan, or nil.
func (e *Engine) LastScan() *Scan {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.scan
}
