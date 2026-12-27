package analyzer_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/analyzer"
	"github.com/windhooked/HP859X_SA/pkg/analyzer/analyzertest"
)

func ptr[T any](v T) *T { return &v }

func open(t *testing.T, f *analyzertest.Fake) *analyzer.Analyzer {
	t.Helper()
	a, err := analyzer.New(f, 10)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestApply(t *testing.T) {
	for want, c := range map[string]analyzer.Change{
		"CF 300000000HZ;SP 10000000HZ;":     {CenterHz: ptr(300e6), SpanHz: ptr(10e6)},
		"FA 0HZ;FB 2900000000HZ;":           {StartHz: ptr(0.0), StopHz: ptr(2.9e9)},
		"RL -12.50DM;LG 5DB;AUNITS DBM;":    {RefLevel: ptr(-12.5), DBPerDiv: ptr(5.0)},
		"LN;AUNITS DBM;":                    {DBPerDiv: ptr(0.0)},
		"AT 10DB;RB 30000HZ;":               {AttenDB: ptr(10.0), RBWHz: ptr(30e3)},
		"AT AUTO;RB AUTO;VB AUTO;ST AUTO;":  {AttenDB: ptr(-1.0), RBWHz: ptr(-1.0), VBWHz: ptr(-1.0), SweepS: ptr(-1.0)},
		"ST 20000US;DET SMP;":               {SweepS: ptr(0.02), Detector: ptr("SMP")},
		"IP;SNGLS;CLRW TRA;AUNITS DBM;":     {Preset: true},
		"CF 26500000000HZ;VB 30HZ;DET NEG;": {CenterHz: ptr(26.5e9), VBWHz: ptr(30.0), Detector: ptr("NEG")},
	} {
		f := analyzertest.New()
		a := open(t, f)
		if err := a.Apply(c); err != nil {
			t.Errorf("%s %v", want, err)
		}
		if sent := f.Status().Sent; !slices.Contains(sent, want) {
			t.Errorf("want %q among %q", want, sent)
		}
	}
}

// Nothing reaches the instrument from a change that is wrong or unsafe.
func TestApplyRefuses(t *testing.T) {
	for name, c := range map[string]analyzer.Change{
		"negative center":    {CenterHz: ptr(-37.0)},
		"negative start":     {StartHz: ptr(-1.0)},
		"center not finite":  {CenterHz: ptr(math.NaN())},
		"span infinite":      {SpanHz: ptr(math.Inf(1))},
		"start above stop":   {StartHz: ptr(2e9), StopHz: ptr(1e9)},
		"no attenuation":     {AttenDB: ptr(0.0)},
		"attenuation step":   {AttenDB: ptr(15.0)},
		"attenuation range":  {AttenDB: ptr(80.0)},
		"reference level":    {RefLevel: ptr(99.0)},
		"bandwidth":          {RBWHz: ptr(0.0)},
		"sweep time":         {SweepS: ptr(1000.0)},
		"scale":              {DBPerDiv: ptr(-1.0)},
		"detector":           {Detector: ptr("POS;CAL INIT")},
		"good, then wrong":   {CenterHz: ptr(1e9), RBWHz: ptr(1e9)},
		"wrong, then a good": {SpanHz: ptr(-5.0), Detector: ptr("POS")},
	} {
		f := analyzertest.New()
		a := open(t, f)
		before := len(f.Status().Sent)
		if err := a.Apply(c); err == nil {
			t.Errorf("%s was accepted", name)
		}
		if sent := f.Status().Sent[before:]; len(sent) > 0 {
			t.Errorf("%s: sent %q", name, sent)
		}
	}
}

func TestZeroAttenuationWhereAllowed(t *testing.T) {
	f := analyzertest.New()
	a, err := analyzer.New(f, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(analyzer.Change{AttenDB: ptr(0.0)}); err != nil || a.Settings().AttenDB != 0 {
		t.Errorf("attenuation %g, %v", a.Settings().AttenDB, err)
	}
}

func TestSweep(t *testing.T) {
	for _, ascii := range []bool{false, true} {
		f := analyzertest.New()
		f.ASCII = ascii
		a := open(t, f)
		check := func(what string, c analyzer.Change, first, last float64) {
			t.Helper()
			if err := a.Apply(c); err != nil {
				t.Fatal(err)
			}
			l, err := a.Sweep(context.Background())
			if err != nil || len(l) != analyzer.Points {
				t.Fatalf("%s: %d points, %v", what, len(l), err)
			}
			if math.Abs(l[0]-first) > 0.01 || math.Abs(l[400]-last) > 0.01 {
				t.Errorf("%s (ascii %v): %g to %g dBm, want %g to %g", what, ascii, l[0], l[400], first, last)
			}
		}
		half := analyzer.Change{StartHz: ptr(0.5e9)} // 4000 to 8000 units
		check("log", half, -40, 0)
		// The trace's units are hundredths of a dB on every log scale.
		check("5 dB per division", analyzer.Change{DBPerDiv: ptr(5.0), RefLevel: ptr(-10.0)}, -50, -10)
		check("linear", analyzer.Change{DBPerDiv: ptr(0.0)}, -16.02, -10)
		check("linear, no signal", analyzer.Change{StartHz: ptr(0.0)}, -200, -10)
	}
}

func interrupt(t *testing.T, a *analyzer.Analyzer) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := a.Sweep(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
}

// Abandoning a sweep presets the instrument, which must not show.
func TestInterruptedSweepKeepsSettings(t *testing.T) {
	for name, c := range map[string]analyzer.Change{
		"log": {StartHz: ptr(1e8), StopHz: ptr(2e8), RefLevel: ptr(-20.0), DBPerDiv: ptr(5.0), AttenDB: ptr(30.0),
			RBWHz: ptr(1e4), VBWHz: ptr(3e3), SweepS: ptr(100.0), Detector: ptr("SMP")},
		"linear, zero span": {CenterHz: ptr(3e8), SpanHz: ptr(0.0), DBPerDiv: ptr(0.0), SweepS: ptr(50.0)},
	} {
		f := analyzertest.New()
		a := open(t, f)
		if err := a.Apply(c); err != nil {
			t.Fatal(err)
		}
		want := a.Settings()
		interrupt(t, a)
		if err := a.Refresh(); err != nil || a.Settings() != want {
			t.Errorf("%s: %+v, want %+v (%v)", name, a.Settings(), want, err)
		}
		if f.Status().Clears != 1 {
			t.Errorf("%s: %d clears", name, f.Status().Clears)
		}
	}
}

func TestShortSweepIsNotAbandoned(t *testing.T) {
	f := analyzertest.New()
	a := open(t, f)
	if err := a.Apply(analyzer.Change{SweepS: ptr(0.05)}); err != nil {
		t.Fatal(err)
	}
	interrupt(t, a)
	if n := f.Status().Clears; n != 0 {
		t.Errorf("%d clears", n)
	}
}

// Connecting leaves what was set at the front panel alone.
func TestConnectKeepsSettings(t *testing.T) {
	f := analyzertest.New()
	if err := open(t, f).Apply(analyzer.Change{CenterHz: ptr(7e8), SpanHz: ptr(1e6)}); err != nil {
		t.Fatal(err)
	}
	if got := open(t, f).Settings(); got.CenterHz != 7e8 || f.Status().Clears != 0 {
		t.Errorf("%+v after %d clears", got, f.Status().Clears)
	}
}

func TestOtherInstrument(t *testing.T) {
	f := analyzertest.New()
	f.Model = "HP8563E"
	if _, err := analyzer.New(f, 10); err == nil || !strings.Contains(err.Error(), "8563") {
		t.Errorf("got %v", err)
	}
	if sent := f.Status().Sent; slices.ContainsFunc(sent, func(m string) bool { return m != "ID?;" }) {
		t.Errorf("sent %q to the wrong instrument", sent)
	}
}

func TestRelease(t *testing.T) {
	f := analyzertest.New()
	a := open(t, f)
	if err := a.Release(); err != nil || !f.Status().InLocal {
		t.Errorf("not in local: %v", err)
	}
	if err := a.Take(); err != nil || f.Status().InLocal {
		t.Errorf("still in local: %v", err)
	}
	if err := a.Close(); err != nil {
		t.Error(err)
	}
	if s := f.Status(); !s.InLocal || !s.Closed || s.Sent[len(s.Sent)-1] != "TDF P;CONTS;" {
		t.Errorf("left as %+v", s)
	}
}
