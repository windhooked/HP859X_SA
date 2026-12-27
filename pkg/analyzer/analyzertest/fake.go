// Package analyzertest has a simulated analyzer for tests.
package analyzertest

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/gpib"
)

const points = 401

// Fake is a gpib.Conn with a simple analyzer behind it. Its trace is a straight
// line from 0 at the start frequency to 8000 units at 1 GHz.
type Fake struct {
	mu     sync.Mutex
	Model  string
	ASCII  bool  // it answers binary trace requests with something else
	Fail   error // returned from now on
	values map[string]float64
	det    string
	linear bool
	format string
	sweeps int
	sent   []string
	reply  []byte
	local  bool
	clears int
	closed bool
}

// New returns a preset analyzer.
func New() *Fake {
	f := &Fake{Model: "HP8593E"}
	f.preset()
	return f
}

func (f *Fake) preset() {
	f.values = map[string]float64{"FA": 0, "FB": 1e9, "RL": 0, "LG": 10, "AT": 10, "RB": 3e6, "VB": 1e6, "ST": 0.001}
	f.det, f.linear, f.format = "POS", false, "P"
}

func (f *Fake) Write(msg string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return f.Fail
	}
	f.local = false
	f.sent = append(f.sent, msg)
	for _, c := range strings.Split(strings.TrimSuffix(msg, ";"), ";") {
		f.command(c)
	}
	return nil
}

func (f *Fake) command(c string) {
	v := f.values
	if name, ok := strings.CutSuffix(c, "?"); ok {
		f.query(name)
		return
	}
	name, arg, _ := strings.Cut(c, " ")
	number, _ := strconv.ParseFloat(strings.TrimRight(arg, "HZUSDBM"), 64)
	switch name {
	case "CF", "SP":
		center, span := (v["FA"]+v["FB"])/2, v["FB"]-v["FA"]
		if name == "CF" {
			center = number
		} else {
			span = number
		}
		v["FA"], v["FB"] = center-span/2, center+span/2
	case "FA", "FB", "RL", "LG", "AT", "RB", "VB", "ST":
		if arg == "AUTO" {
			return
		}
		if name == "ST" {
			number /= 1e6
		}
		v[name] = number
		f.linear = f.linear && name != "LG"
	case "LN":
		f.linear = true
	case "DET":
		f.det = arg
	case "TDF":
		f.format = arg
	case "TS":
		f.sweeps++
	case "IP":
		f.preset()
	}
}

func (f *Fake) query(name string) {
	v := f.values
	text := map[string]string{"ID": f.Model, "SER": "1", "REV": "980615", "DET": f.det, "AUNITS": "DBM"}
	switch {
	case text[name] != "":
		f.reply = []byte(text[name] + "\r\n")
	case name == "CF":
		f.number((v["FA"] + v["FB"]) / 2)
	case name == "SP":
		f.number(v["FB"] - v["FA"])
	case name == "LG" && f.linear:
		f.number(0)
	case name == "TRA":
		f.trace()
	default:
		f.number(v[name])
	}
}

func (f *Fake) number(x float64) { f.reply = []byte(strconv.FormatFloat(x, 'g', -1, 64) + "\r\n") }

func (f *Fake) trace() {
	var units [points]int
	for i := range units {
		hz := f.values["FA"] + float64(i)*(f.values["FB"]-f.values["FA"])/(points-1)
		units[i] = int(math.Round(8000 * hz / 1e9))
	}
	if f.format == "A" && !f.ASCII {
		f.reply = []byte{'#', 'A', 2 * points >> 8, 2 * points & 0xFF}
		for _, u := range units {
			f.reply = append(f.reply, byte(u>>8), byte(u))
		}
		return
	}
	f.reply = []byte(strings.Trim(strings.ReplaceAll(fmt.Sprint(units), " ", ","), "[]"))
}

func (f *Fake) Read(time.Duration) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return nil, f.Fail
	}
	if f.reply == nil {
		return nil, gpib.ErrTimeout
	}
	r := f.reply
	f.reply = nil
	return r, nil
}

func (f *Fake) Clear() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reply = nil
	f.clears++
	f.preset() // as the instrument does
	return f.Fail
}

func (f *Fake) Local() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.local = true
	return f.Fail
}

func (f *Fake) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return errors.New("closed twice")
	}
	f.closed = true
	return nil
}

// Break makes every operation from now on fail.
func (f *Fake) Break(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Fail = err
}

// Status is what tests look at.
type Status struct {
	Sent    []string
	Sweeps  int
	Clears  int
	InLocal bool
	Closed  bool
}

// Status returns what has happened so far.
func (f *Fake) Status() Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return Status{append([]string(nil), f.sent...), f.sweeps, f.clears, f.local, f.closed}
}
