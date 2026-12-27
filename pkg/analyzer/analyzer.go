// Package analyzer drives an HP/Agilent 859x spectrum analyzer over HP-IB. It can
// send only the commands listed in commands.go.
package analyzer

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/gpib"
)

// Points is the number of points in a trace.
const Points = 401

// Settings are the instrument's, in Hz, dBm, dB and seconds.
type Settings struct {
	CenterHz float64 `json:"centerHz"`
	SpanHz   float64 `json:"spanHz"`
	StartHz  float64 `json:"startHz"`
	StopHz   float64 `json:"stopHz"`
	RefLevel float64 `json:"refLevel"`
	DBPerDiv float64 `json:"dbPerDiv"` // 0 on the linear scale
	AttenDB  float64 `json:"attenDb"`
	RBWHz    float64 `json:"rbwHz"`
	VBWHz    float64 `json:"vbwHz"`
	SweepS   float64 `json:"sweepS"`
	Detector string  `json:"detector"`
}

// Identity says which instrument is connected.
type Identity struct {
	Model    string `json:"model"`
	Serial   string `json:"serial"`
	Firmware string `json:"firmware"`
}

// Analyzer is a connected instrument. It is not safe for concurrent use.
type Analyzer struct {
	conn gpib.Conn
	id   Identity
	set  Settings

	minAttenDB float64
	ascii      bool // it does not send binary traces
}

const (
	replyTimeout = 10 * time.Second
	// setup makes the instrument sweep on command, into trace A, in dBm.
	setup = "SNGLS;CLRW TRA;AUNITS DBM;"
	// fullScale is the reference level in the trace's own units, on either scale.
	fullScale = 8000
	// unitsPerDB holds on the log scale, whatever the dB per division.
	unitsPerDB = 100
	// noLevel stands for a linear reading of zero, which has no level in dBm.
	noLevel = -200
)

var supported = regexp.MustCompile(`859\d`)

// New takes control of the instrument at the end of conn. minAttenDB is the lowest
// input attenuation that Apply will set.
func New(conn gpib.Conn, minAttenDB float64) (*Analyzer, error) {
	a := &Analyzer{conn: conn, minAttenDB: minAttenDB}
	identify := func() error {
		model, err := a.ask("ID?;")
		if err == nil && !supported.MatchString(model) {
			err = fmt.Errorf("this is not an 859x: it calls itself %.40q", model)
		}
		a.id.Model = model
		return err
	}
	if identify() != nil {
		// It may be in the middle of a long sweep. A clear also presets it, so this
		// is only done when it does not answer.
		if err := conn.Clear(); err != nil {
			return nil, err
		}
		if err := identify(); err != nil {
			return nil, err
		}
	}
	var err error
	if a.id.Serial, err = a.ask("SER?;"); err != nil {
		return nil, err
	}
	if a.id.Firmware, err = a.ask("REV?;"); err != nil {
		return nil, err
	}
	if err := a.send(setup); err != nil {
		return nil, err
	}
	return a, a.Refresh()
}

func (a *Analyzer) Identity() Identity { return a.id }
func (a *Analyzer) Settings() Settings { return a.set }

// send is the only way to the instrument.
func (a *Analyzer) send(msg string) error {
	if err := checkCommands(msg); err != nil {
		return err
	}
	return a.conn.Write(msg, replyTimeout)
}

func (a *Analyzer) ask(query string) (string, error) {
	if err := a.send(query); err != nil {
		return "", err
	}
	b, err := a.conn.Read(replyTimeout)
	if err != nil {
		return "", fmt.Errorf("%s %w", query, err)
	}
	return strings.TrimSpace(string(b)), nil
}

func (a *Analyzer) number(query string) (float64, error) {
	s, err := a.ask(query)
	if err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("%s expected a number, got %.40q", query, s)
	}
	return v, nil
}

// Refresh reads the settings from the instrument.
func (a *Analyzer) Refresh() error {
	var s Settings
	for _, q := range []struct {
		cmd string
		to  *float64
	}{
		{"CF?;", &s.CenterHz}, {"SP?;", &s.SpanHz}, {"FA?;", &s.StartHz}, {"FB?;", &s.StopHz},
		{"RL?;", &s.RefLevel}, {"LG?;", &s.DBPerDiv}, {"AT?;", &s.AttenDB},
		{"RB?;", &s.RBWHz}, {"VB?;", &s.VBWHz}, {"ST?;", &s.SweepS},
	} {
		v, err := a.number(q.cmd)
		if err != nil {
			return err
		}
		*q.to = v
	}
	// The 859x answers a command it does not know with some other number, so check
	// that the frequencies agree.
	if math.Abs(s.StopHz-s.StartHz-s.SpanHz) > max(1e-3*s.SpanHz, 10) {
		return fmt.Errorf("start %g, stop %g and span %g do not agree", s.StartHz, s.StopHz, s.SpanHz)
	}
	det, err := a.ask("DET?;")
	if err != nil {
		return err
	}
	s.Detector = det
	a.set = s
	return nil
}

// Apply changes settings, then reads back what the instrument made of them.
func (a *Analyzer) Apply(c Change) error {
	msg, err := c.commands(a.minAttenDB)
	if err != nil {
		return err
	}
	if msg != "" {
		if err := a.send(msg); err != nil {
			return err
		}
	}
	return a.Refresh()
}

// worthAbandoning is how much of a sweep must be left for abandoning it to be
// quicker than waiting: the settings have to be put back afterwards.
const worthAbandoning = 2 * time.Second

// Sweep takes one sweep and returns the levels in dBm. When ctx ends it abandons
// the sweep.
func (a *Analyzer) Sweep(ctx context.Context) ([]float64, error) {
	if err := a.send("TS;"); err != nil {
		return nil, err
	}
	// The instrument accepts nothing until the sweep is done, so wait here, where
	// waiting can be interrupted.
	length := time.Duration(a.set.SweepS * float64(time.Second))
	end := time.Now().Add(length)
	wait := time.NewTimer(length)
	defer wait.Stop()
	select {
	case <-wait.C:
		return a.trace()
	case <-ctx.Done():
	}
	if time.Until(end) < worthAbandoning {
		<-wait.C
	} else if err := a.abandon(); err != nil {
		return nil, err
	}
	return nil, ctx.Err()
}

// abandon ends a sweep with a device clear, the only thing that the instrument
// obeys then. That also presets it, so the settings are put back.
func (a *Analyzer) abandon() error {
	was := a.set
	if err := a.conn.Clear(); err != nil {
		return err
	}
	if err := a.send(setup); err != nil {
		return err
	}
	c := Change{RefLevel: &was.RefLevel, DBPerDiv: &was.DBPerDiv}
	if was.SpanHz == 0 {
		c.CenterHz, c.SpanHz = &was.CenterHz, &was.SpanHz
	} else {
		c.StartHz, c.StopHz = &was.StartHz, &was.StopHz
	}
	if slices.Contains(detectors, was.Detector) {
		c.Detector = &was.Detector
	}
	if err := a.Apply(c); err != nil {
		return err
	}
	// The preset couples these. One that comes out as it was stays coupled.
	for _, v := range []struct {
		now, was *float64
		c        Change
	}{
		{&a.set.AttenDB, &was.AttenDB, Change{AttenDB: &was.AttenDB}},
		{&a.set.RBWHz, &was.RBWHz, Change{RBWHz: &was.RBWHz}},
		{&a.set.VBWHz, &was.VBWHz, Change{VBWHz: &was.VBWHz}},
		{&a.set.SweepS, &was.SweepS, Change{SweepS: &was.SweepS}},
	} {
		if math.Abs(*v.now-*v.was) <= 0.01**v.was {
			continue
		}
		if v.now == &a.set.AttenDB && *v.was < a.minAttenDB {
			continue // set by hand to less than this program may use
		}
		if err := a.Apply(v.c); err != nil {
			return err
		}
	}
	return nil
}

// trace reads trace A.
func (a *Analyzer) trace() ([]float64, error) {
	if !a.ascii {
		raw, err := a.readTrace("TDF A;MDS W;TRA?;")
		if err != nil {
			return nil, err
		}
		if units, err := parseBlock(raw); err == nil {
			return a.levels(units), nil
		}
		a.ascii = true
	}
	raw, err := a.readTrace("TDF M;TRA?;")
	if err != nil {
		return nil, err
	}
	units, err := parseList(string(raw))
	if err != nil {
		return nil, err
	}
	return a.levels(units), nil
}

func (a *Analyzer) readTrace(msg string) ([]byte, error) {
	if err := a.send(msg); err != nil {
		return nil, err
	}
	return a.conn.Read(replyTimeout + time.Duration(a.set.SweepS*float64(time.Second)))
}

// parseBlock decodes "#A", a two-byte length and two bytes per point.
func parseBlock(b []byte) ([]int, error) {
	const header = 4
	if len(b) < header+2*Points || b[0] != '#' || b[1] != 'A' || int(b[2])<<8+int(b[3]) != 2*Points {
		return nil, fmt.Errorf("not a trace of %d points: %d bytes", Points, len(b))
	}
	units := make([]int, Points)
	for i := range units {
		units[i] = int(int16(uint16(b[header+2*i])<<8 | uint16(b[header+2*i+1])))
	}
	return units, nil
}

func parseList(s string) ([]int, error) {
	fields := strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(", \r\n", r) })
	if len(fields) != Points {
		return nil, fmt.Errorf("expected %d trace points, got %d", Points, len(fields))
	}
	units := make([]int, Points)
	for i, f := range fields {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil {
			return nil, fmt.Errorf("trace point %d is %.20q", i+1, f)
		}
		units[i] = int(v)
	}
	return units, nil
}

// levels converts from the trace's units, in which the reference level is 8000.
func (a *Analyzer) levels(units []int) []float64 {
	out := make([]float64, len(units))
	for i, u := range units {
		v := float64(noLevel)
		switch {
		case a.set.DBPerDiv != 0:
			v = a.set.RefLevel + float64(u-fullScale)/unitsPerDB
		case u > 0: // linear: height follows voltage
			v = a.set.RefLevel + 20*math.Log10(float64(u)/fullScale)
		}
		out[i] = math.Round(v*100) / 100
	}
	return out
}

// Release lets the instrument sweep by itself and gives control back to its front
// panel. Take takes control again.
func (a *Analyzer) Release() error {
	if err := a.send("TDF P;CONTS;"); err != nil {
		return err
	}
	return a.conn.Local()
}

// Take takes control after Release, and picks up what was changed meanwhile.
func (a *Analyzer) Take() error {
	if err := a.send(setup); err != nil {
		return err
	}
	return a.Refresh()
}

// Close releases the instrument and closes the connection.
func (a *Analyzer) Close() error {
	err := a.Release()
	if e := a.conn.Close(); err == nil {
		err = e
	}
	return err
}
