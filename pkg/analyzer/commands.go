package analyzer

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// allowed lists every command that can reach the instrument. Its calibration and
// storage commands (CAL, FACTSET, INIT FLAT and so on) can destroy data that only
// a lab can restore, so anything that is not here is refused.
//
// Frequencies cannot be negative: some negative ones arm service functions.
var allowed = regexp.MustCompile(`^(` + strings.Join([]string{
	`(ID|SER|REV|CF|SP|FA|FB|RL|LG|AT|RB|VB|ST|DET|AUNITS)\?`, // queries
	`TRA\?`,
	`(CF|SP|FA|FB|RB|VB) \d+HZ`,
	`(RB|VB|ST|AT) AUTO`,
	`ST \d+US`,
	`RL -?\d+(\.\d+)?DM`,
	`LG \d+DB`, `LN`, `AUNITS DBM`,
	`AT \d?0DB`,
	`DET (POS|SMP|NEG)`,
	`IP`, `SNGLS`, `CONTS`, `TS`, `CLRW TRA`,
	`TDF [AMP]`, `MDS W`,
}, "|") + `)$`)

// checkCommands refuses a message unless every command in it is allowed.
func checkCommands(msg string) error {
	body, found := strings.CutSuffix(msg, ";")
	if !found {
		return fmt.Errorf("message %q does not end with a semicolon", msg)
	}
	for _, c := range strings.Split(body, ";") {
		if !allowed.MatchString(c) {
			return fmt.Errorf("refusing to send %q", c)
		}
	}
	return nil
}

// Limits of the settings. The instrument rounds what it cannot do exactly, so the
// settings are read back after each change.
const (
	maxHz          = 26.5e9
	minRefLevel    = -139.9
	maxRefLevel    = 60
	maxAttenDB     = 70
	attenStepDB    = 10
	minSweep       = 20e-6
	maxSweep       = 100.0
	minBandwidthHz = 1
	maxBandwidthHz = 5e6
)

// detectors are positive peak, sample and negative peak.
var detectors = []string{"POS", "SMP", "NEG"}

// Auto is the value of a setting that the instrument chooses itself.
const Auto = -1

// Change holds settings to change. A nil field stays as it is. RBWHz, VBWHz,
// SweepS and AttenDB can be Auto.
type Change struct {
	Preset   bool     `json:"preset,omitempty"`
	CenterHz *float64 `json:"centerHz,omitempty"`
	SpanHz   *float64 `json:"spanHz,omitempty"`
	StartHz  *float64 `json:"startHz,omitempty"`
	StopHz   *float64 `json:"stopHz,omitempty"`
	RefLevel *float64 `json:"refLevel,omitempty"`
	// DBPerDiv is the log scale, or 0 for the linear one.
	DBPerDiv *float64 `json:"dbPerDiv,omitempty"`
	AttenDB  *float64 `json:"attenDb,omitempty"`
	RBWHz    *float64 `json:"rbwHz,omitempty"`
	VBWHz    *float64 `json:"vbwHz,omitempty"`
	SweepS   *float64 `json:"sweepS,omitempty"`
	Detector *string  `json:"detector,omitempty"`
}

// commands turns a change into a message, or explains what is wrong with it.
// minAttenDB is the lowest input attenuation to allow.
func (c Change) commands(minAttenDB float64) (string, error) {
	var b strings.Builder
	var err error
	number := func(name string, v *float64, lo, hi float64, format func(float64) string) {
		if v == nil || err != nil {
			return
		}
		if math.IsNaN(*v) || *v < lo || *v > hi {
			err = fmt.Errorf("%s must be from %g to %g", name, lo, hi)
			return
		}
		b.WriteString(format(*v) + ";")
	}
	hz := func(cmd string) func(float64) string {
		return func(v float64) string { return fmt.Sprintf("%s %.0fHZ", cmd, v) }
	}
	orAuto := func(name, cmd string, v *float64, lo, hi float64, format func(float64) string) {
		if v != nil && *v == Auto {
			b.WriteString(cmd + " AUTO;")
			return
		}
		number(name, v, lo, hi, format)
	}

	if c.Preset {
		b.WriteString("IP;" + setup)
	}
	number("center frequency (Hz)", c.CenterHz, 0, maxHz, hz("CF"))
	number("span (Hz)", c.SpanHz, 0, maxHz, hz("SP"))
	if c.StartHz != nil && c.StopHz != nil && *c.StartHz > *c.StopHz {
		return "", fmt.Errorf("the start frequency is above the stop frequency")
	}
	number("start frequency (Hz)", c.StartHz, 0, maxHz, hz("FA"))
	number("stop frequency (Hz)", c.StopHz, 0, maxHz, hz("FB"))
	number("reference level (dBm)", c.RefLevel, minRefLevel, maxRefLevel, func(v float64) string {
		return "RL " + strconv.FormatFloat(v, 'f', 2, 64) + "DM"
	})
	if c.DBPerDiv != nil && *c.DBPerDiv == 0 {
		b.WriteString("LN;AUNITS DBM;")
	} else {
		number("scale (dB per division)", c.DBPerDiv, 1, 20, func(v float64) string {
			return fmt.Sprintf("LG %.0fDB;AUNITS DBM", v)
		})
	}
	if v := c.AttenDB; v != nil && *v != Auto && math.Mod(*v, attenStepDB) != 0 {
		return "", fmt.Errorf("attenuation goes in steps of %d dB", attenStepDB)
	}
	orAuto("attenuation (dB)", "AT", c.AttenDB, minAttenDB, maxAttenDB, func(v float64) string {
		return fmt.Sprintf("AT %.0fDB", v)
	})
	orAuto("resolution bandwidth (Hz)", "RB", c.RBWHz, minBandwidthHz, maxBandwidthHz, hz("RB"))
	orAuto("video bandwidth (Hz)", "VB", c.VBWHz, minBandwidthHz, maxBandwidthHz, hz("VB"))
	orAuto("sweep time (s)", "ST", c.SweepS, minSweep, maxSweep, func(v float64) string {
		return fmt.Sprintf("ST %.0fUS", v*1e6)
	})
	if d := c.Detector; d != nil {
		if !slices.Contains(detectors, *d) {
			return "", fmt.Errorf("unknown detector %q", *d)
		}
		b.WriteString("DET " + *d + ";")
	}
	return b.String(), err
}
