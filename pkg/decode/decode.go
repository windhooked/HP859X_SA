// Package decode turns received samples into messages. Pagers are decoded here;
// rtl_433 decodes sensors and dump1090 aircraft, as separate programs.
package decode

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"

	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

// Kind is what to decode.
type Kind string

const (
	Sensors  Kind = "sensors"  // weather stations, switches, tyres and other small devices
	Aircraft Kind = "aircraft" // ADS-B at 1090 MHz
	Pagers   Kind = "pagers"   // POCSAG
)

// aircraftRate is the only one that dump1090 takes.
const aircraftRate = 2_400_000

// Message is what a transmitter said. For aircraft it is all that is known about one.
type Message struct {
	Source string          `json:"source"` // tells the transmitters apart
	Data   json.RawMessage `json:"data"`   // an object, as the decoder gives it
}

// Settings say what is received.
type Settings struct {
	Kind     Kind
	RateHz   int
	CenterHz float64
	// OffsetHz is where the channel is, from the center. Only pagers need it.
	OffsetHz float64
}

// Program says what a kind needs.
type Program struct {
	Kind Kind `json:"kind"`
	// Name is the program to install, empty if none is needed. Found reports whether
	// it is.
	Name  string `json:"name,omitempty"`
	Found bool   `json:"found"`
}

// names lists what the programs can be called.
var names = map[Kind][]string{
	Sensors:  {"rtl_433"},
	Aircraft: {"dump1090-fa", "dump1090"},
	Pagers:   nil,
}

// Programs returns what each kind needs.
func Programs() []Program {
	var list []Program
	for _, k := range []Kind{Sensors, Aircraft, Pagers} {
		p := Program{Kind: k, Found: true}
		if n := names[k]; n != nil {
			_, err := find(k)
			p.Name, p.Found = n[0], err == nil
		}
		list = append(list, p)
	}
	return list
}

func find(k Kind) (string, error) {
	for _, n := range names[k] {
		if path, err := exec.LookPath(n); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("%s is not installed on the computer that runs saweb", names[k][0])
}

// Check reports whether decoding can start.
func (s Settings) Check() error {
	n, ok := names[s.Kind]
	switch {
	case !ok:
		return fmt.Errorf("unknown kind of data %q", s.Kind)
	case !slices.Contains(sdr.Rates, s.RateHz):
		return errors.New("unknown sample rate")
	case s.Kind == Aircraft && s.RateHz != aircraftRate:
		return errors.New("aircraft need the full width of 2.4 MHz")
	case n == nil:
		return nil
	}
	_, err := find(s.Kind)
	return err
}

// Decoder decodes a stream of samples.
type Decoder interface {
	// Write takes samples as the receiver sends them. It can block, and fails when
	// the decoder's program has ended.
	Write(iq []byte) (int, error)
	// Close ends decoding. The decoder passes nothing on after it.
	Close() error
}

// Start begins to decode. It passes messages on as they come, from any goroutine.
func Start(s Settings, got func([]Message)) (Decoder, error) {
	if err := s.Check(); err != nil {
		return nil, err
	}
	switch s.Kind {
	case Sensors:
		return startSensors(s, got)
	case Aircraft:
		return startAircraft(got)
	}
	return &pagers{sdr.NewPager(s.RateHz, s.OffsetHz), got}, nil
}

type pagers struct {
	pager *sdr.Pager
	got   func([]Message)
}

func (p *pagers) Write(iq []byte) (int, error) {
	var list []Message
	for _, m := range p.pager.Add(sdr.Samples(iq)) {
		data, err := json.Marshal(m)
		if err != nil {
			return 0, err
		}
		list = append(list, Message{Source: strconv.Itoa(int(m.Address)), Data: data})
	}
	if list != nil {
		p.got(list)
	}
	return len(iq), nil
}

func (p *pagers) Close() error { return nil }
