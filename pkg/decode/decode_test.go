package decode

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/device"
	"github.com/windhooked/HP859X_SA/pkg/emu/radio"
	"github.com/windhooked/HP859X_SA/pkg/rtltcp"
)

// TestMain also is a program for the tests of program: it copies its input, or fails.
func TestMain(m *testing.M) {
	switch os.Getenv("DECODE_TEST_PROGRAM") {
	case "":
		os.Exit(m.Run())
	case "fail":
		os.Stderr.WriteString("no such\n  option")
		os.Exit(1)
	case "stuck":
		time.Sleep(time.Minute)
	}
}

// inbox collects messages.
type inbox struct {
	mu   sync.Mutex
	list []Message
}

func (b *inbox) add(m []Message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.list = append(b.list, m...)
}

func (b *inbox) all() []Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.list
}

func TestSensorLines(t *testing.T) {
	var b inbox
	l := &sensorLines{got: b.add}
	for _, part := range []string{
		"rtl_433 says hello\n{\"time\":\"@1s\",\"model\":\"Acu", "rite-Tower\",\"id\":7,\"channel\":\"A\",\"temperature_C\":18.5,\"rssi\":-12}\n",
		`{"time":"@1.1s","model":"Acurite-Tower","id":7,"channel":"A","temperature_C":18.5,"rssi":-11}` + "\n", // again
		`{"model":"Acurite-Tower","id":7,"channel":"A","temperature_C":18.6}` + "\n" + `{"model":"Other"}` + "\n{\"a\":1}\n",
	} {
		l.Write([]byte(part))
	}
	var sources, data []string
	for _, m := range b.all() {
		sources, data = append(sources, m.Source), append(data, string(m.Data))
	}
	if got := strings.Join(sources, ","); got != "Acurite-Tower 7 A,Acurite-Tower 7 A,Other" {
		t.Error(got)
	}
	if strings.Contains(data[0], "time") || !strings.Contains(data[0], "18.5") {
		t.Error(data[0])
	}
}

func TestAircraftNews(t *testing.T) {
	n := aircraftNews{}
	count := func(text string) int { return len(n.read([]byte(text))) }
	const a, b = `{"hex":"abc001","messages":5,"lat":1}`, `{"hex":"abc002","messages":1}`
	if got := []int{
		count(`{"aircraft":[` + a + `,` + b + `]}`), count(`{"aircraft":[` + a + `,{"hex":"abc002","messages":2}]}`),
		count(`{"aircraft":[`), count(`{"aircraft":[]}`), count(`{"aircraft":[` + a + `]}`),
	}; got[0] != 2 || got[1] != 1 || got[2] != 0 || got[3] != 0 || got[4] != 1 {
		t.Error(got)
	}
}

func TestProgram(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DECODE_TEST_PROGRAM", "fail")
	p, err := run(self, nil)
	if err != nil {
		t.Fatal(err)
	}
	for err == nil {
		_, err = p.Write(make([]byte, 1<<16))
	}
	if !strings.Contains(err.Error(), "no such option") {
		t.Error(err)
	}
	p.Close()

	// One that does not read must not hold anything up.
	t.Setenv("DECODE_TEST_PROGRAM", "stuck")
	if p, err = run(self, nil); err != nil {
		t.Fatal(err)
	}
	wrote := make(chan error)
	go func() {
		var err error
		for err == nil {
			_, err = p.Write(make([]byte, 1<<16))
		}
		wrote <- err
	}()
	time.Sleep(50 * time.Millisecond)
	p.Close()
	select {
	case <-wrote:
	case <-time.After(5 * time.Second):
		t.Error("Write still waits")
	}
}

func TestCheck(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, s := range []Settings{{Kind: "ships", RateHz: 240_000}, {Kind: Aircraft, RateHz: 240_000}, {Kind: Pagers, RateHz: 1}, {Kind: Sensors, RateHz: 240_000}} {
		if _, err := Start(s, nil); err == nil {
			t.Errorf("%+v is accepted", s)
		}
	}
	for _, p := range Programs() {
		if p.Found != (p.Kind == Pagers) {
			t.Errorf("%+v", p)
		}
	}
}

// Simulated transmitters come through the real programs, where they are installed, also
// 25 dB below full scale.
func TestDecode(t *testing.T) {
	plane := radio.Aircraft{Address: 0xABC123, Flight: "TEST1", Lat: -22.5, Lon: 17.5, AltitudeFeet: 10000, Knots: 300, TrackDegrees: 90}
	for _, c := range []struct {
		kind   Kind
		hz     float64
		rate   int
		burst  *radio.Burst
		source string
		want   map[string]any
	}{
		{Sensors, 433.92e6, 240_000, radio.OutdoorSensor(0x123, 1), "Acurite-Tower 291 A", map[string]any{"channel": "A", "mic": "CHECKSUM"}},
		{Sensors, 868.3e6, 960_000, radio.IndoorSensor(9, 1), "LaCrosse-TX29IT 9", map[string]any{"humidity": 45.0}},
		{Aircraft, 1090e6, 2_400_000, radio.ADSB(plane, 600), "ABC123", map[string]any{"flight": "TEST1   ", "alt_baro": 10000.0, "track": 90.0}},
		{Pagers, 439.9875e6, 240_000, radio.Pager(1200, 2, radio.Page{Address: 1234, Text: "hello"}), "1234", map[string]any{"text": "hello"}},
	} {
		t.Run(string(c.kind)+" "+c.source, func(t *testing.T) {
			t.Parallel()
			s := Settings{Kind: c.kind, RateHz: c.rate, CenterHz: c.hz - 30e3, OffsetHz: 30e3}
			if err := s.Check(); err != nil {
				t.Skip(err)
			}
			var b inbox
			d, err := Start(s, b.add)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			r := radio.New()
			r.Update(device.IFOutput{}, []radio.Transmission{{Name: "test", Signal: analog.Signal{Hz: c.hz, DBm: -60}, Burst: c.burst}})
			iq := make([]byte, 2*c.rate/15)
			for range 15 * 15 {
				r.Samples(iq, rtltcp.Settings{FrequencyHz: uint32(s.CenterHz), RateHz: c.rate, ManualGain: true, GainDB: 30})
				if _, err := d.Write(iq); err != nil {
					t.Fatal(err)
				}
				for _, m := range b.all() {
					var v map[string]any
					json.Unmarshal(m.Data, &v)
					same := m.Source == c.source
					for name, want := range c.want {
						same = same && v[name] == want
					}
					if same {
						return
					}
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Errorf("got only %s", b.all())
		})
	}
}
