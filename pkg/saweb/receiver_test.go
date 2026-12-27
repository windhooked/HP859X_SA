package saweb

import (
	"archive/tar"
	"bufio"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/rtltcp"
	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

// toneAt is a source with one carrier, this far above the middle.
type toneAt float64

func (hz toneAt) Samples(iq []byte, s rtltcp.Settings) {
	for i := range len(iq) / 2 {
		sin, cos := math.Sincos(2 * math.Pi * math.Mod(float64(hz)*float64(i)/float64(s.RateHz), 1))
		iq[2*i], iq[2*i+1] = byte(127.5+60*cos), byte(127.5+60*sin)
	}
}

const testToneHz = 24_000 // whole periods in every part that the receiver sends

func newReceiverSite(t *testing.T) (*site, *rtltcp.Server) {
	return newReceiverSiteWith(t, toneAt(testToneHz))
}

func newReceiverSiteWith(t *testing.T, source rtltcp.Source) (*site, *rtltcp.Server) {
	t.Helper()
	radio, err := rtltcp.Listen("127.0.0.1:0", source)
	if err != nil {
		t.Fatal(err)
	}
	s := newSiteWith(t, func(c *Config) {
		c.ReceiverLink = "test"
		c.Receiver = func() (*rtltcp.Client, error) { return rtltcp.Dial(radio.Addr()) }
	})
	t.Cleanup(func() { radio.Close() })
	return s, radio
}

func (s *site) receiver() ReceiverState { return *s.engine.State().Receiver }

// next returns the next reception that ok accepts.
func (s *site) next(ok func(Reception) bool) Reception {
	s.t.Helper()
	resp, err := http.Get(s.URL + "/api/events")
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewReader(resp.Body)
	for range 2000 {
		line, err := lines.ReadString('\n')
		if err != nil {
			s.t.Fatal(err)
		}
		data, found := strings.CutPrefix(line, "data: ")
		var v Reception
		if found && json.Unmarshal([]byte(data), &v) == nil && len(v.Spectrum) == sdr.Bins && ok(v) {
			return v
		}
	}
	s.t.Fatal("no such reception")
	return Reception{}
}

func (r Reception) strongestHz() float64 {
	at := 0
	for i, v := range r.Spectrum {
		if v > r.Spectrum[at] {
			at = i
		}
	}
	return r.CenterHz + (float64(at)/sdr.Bins-0.5)*float64(r.RateHz)
}

func TestReceiverViaIF(t *testing.T) {
	s, radio := newReceiverSite(t)
	s.want(204, "POST", "/api/settings", `{"startHz":1e8,"stopHz":2e8,"rbwHz":1e5}`)
	s.want(204, "POST", "/api/receiver", `{"on":true,"centerHz":4.35e8,"rateHz":240000,"mode":"USB"}`)
	if st := s.engine.State(); st.Running || st.Settings.SpanHz != 0 || st.Settings.CenterHz != 435e6 || st.Settings.RBWHz != 3e6 {
		t.Errorf("the analyzer does not stand still: %+v", st)
	}
	// The IF is mirrored, so a carrier above its middle is below the center frequency.
	v := s.next(func(Reception) bool { return true })
	if f := v.strongestHz(); math.Abs(f-(435e6-testToneHz)) > 100 {
		t.Errorf("the carrier is at %g", f)
	}
	if got := radio.Settings(); got.FrequencyHz != 21_400_000 || got.RateHz != 240_000 || got.ManualGain || got.BiasTee {
		t.Errorf("receiver settings: %+v", got)
	}
	s.want(204, "POST", "/api/receiver", `{"mirrored":false,"autoGain":false,"gainDb":28}`)
	s.next(func(v Reception) bool { return math.Abs(v.strongestHz()-(435e6+testToneHz)) < 100 })
	s.eventually("set the gain", func() bool { g := radio.Settings(); return g.ManualGain && g.GainDB == 28 })

	// Tuning the analyzer takes the receiver along.
	s.want(204, "POST", "/api/receiver", `{"listenHz":435020000}`)
	s.want(204, "POST", "/api/settings", `{"centerHz":5e8}`)
	s.eventually("follow", func() bool { r := s.receiver(); return r.CenterHz == 5e8 && r.ListenHz == 5e8+20e3 })

	s.want(204, "POST", "/api/receiver", `{"on":false}`)
	st := s.engine.State()
	if set := st.Settings; !st.Running || set.StartHz != 1e8 || set.StopHz != 2e8 || set.RBWHz != 1e5 {
		t.Errorf("the analyzer's settings are not back: %+v", st)
	}
	if st.Receiver.Connected || st.Receiver.On {
		t.Errorf("still on: %+v", st.Receiver)
	}
}

func TestReceiverViaAntenna(t *testing.T) {
	s, radio := newReceiverSite(t)
	before := s.engine.State().Settings
	s.want(204, "POST", "/api/receiver", `{"on":true,"path":"antenna","centerHz":1e8,"listenHz":100024000,"rateHz":240000,"mode":"AM"}`)
	v := s.next(func(v Reception) bool { return v.LevelDB > -10 })
	if f := v.strongestHz(); math.Abs(f-(1e8+testToneHz)) > 100 || !v.Open || v.Overload {
		t.Errorf("the carrier is at %g: %+v", f, v.LevelDB)
	}
	if st := s.engine.State(); st.Settings != before || !st.Running || radio.Settings().FrequencyHz != 1e8 {
		t.Errorf("the analyzer changed: %+v", st)
	}
	// Outside the band the receiver moves.
	s.want(204, "POST", "/api/receiver", `{"listenHz":1.2e8}`)
	if r := s.receiver(); r.CenterHz != 1.2e8 || r.ListenHz != 1.2e8 {
		t.Errorf("%+v", r)
	}

	resp, err := http.Get(s.URL + "/api/receiver/audio")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadFull(resp.Body, make([]byte, sdr.AudioRate/5*2)); err != nil {
		t.Errorf("no sound: %v", err)
	}

	radio.Hangup()
	s.eventually("notice the loss", func() bool { return s.receiver().Error != "" })
	s.eventually("connect again", func() bool { return s.receiver().Connected })
}

func TestReceiverChecks(t *testing.T) {
	s, _ := newReceiverSite(t)
	for _, body := range []string{
		`{"path":"bias"}`, `{"centerHz":-37}`, `{"path":"antenna","centerHz":2e9}`, `{"rateHz":1}`, `{"mode":"PM"}`,
		`{"bandwidthHz":1}`, `{"gainDb":99}`, `{"ppm":1000}`, `{"biasTee":true}`,
	} {
		s.want(400, "POST", "/api/receiver", body)
	}
	s.want(400, "POST", "/api/receiver/recording", `""`)
	plain := newSite(t)
	plain.want(400, "POST", "/api/receiver", `{"on":true}`)
	plain.want(400, "GET", "/api/receiver/audio", "")
	plain.want(400, "POST", "/api/receiver/recording", `""`)
}

func TestIQRecording(t *testing.T) {
	s, _ := newReceiverSite(t)
	s.want(204, "POST", "/api/receiver", `{"on":true,"path":"antenna","centerHz":1e8,"rateHz":240000}`)
	s.eventually("receive", func() bool { return s.receiver().Connected })
	s.want(204, "POST", "/api/receiver/recording", `"my signal"`)
	s.want(400, "POST", "/api/receiver", `{"rateHz":2400000}`)
	s.next(func(Reception) bool { return true })
	name := s.receiver().Recording.Name
	s.want(400, "DELETE", "/api/files/iq/"+name, "")
	s.want(400, "GET", "/api/files/iq/"+name, "")
	s.want(204, "POST", "/api/receiver", `{"centerHz":1.1e8}`)
	s.next(func(v Reception) bool { return v.CenterHz == 1.1e8 })
	s.want(204, "DELETE", "/api/receiver/recording", "")

	list := s.want(200, "GET", "/api/files/iq", "")
	if !strings.Contains(list, name) || !strings.HasSuffix(name, "_my-signal") {
		t.Errorf("%s is not in %s", name, list)
	}
	body := s.want(200, "GET", "/api/files/iq/"+name, "")
	archive := tar.NewReader(strings.NewReader(body))
	var meta sigMF
	h, err := archive.Next()
	if err != nil || h.Name != name+"/"+name+".sigmf-meta" || json.NewDecoder(archive).Decode(&meta) != nil {
		t.Fatalf("the description: %v %v", h, err)
	}
	c := meta.Captures
	if meta.Global.Datatype != "cu8" || meta.Global.SampleRate != 240_000 || len(c) != 2 || c[0].FrequencyHz != 1e8 || c[1].FrequencyHz != 1.1e8 {
		t.Errorf("%+v", meta)
	}
	h, err = archive.Next()
	if err != nil || h.Name != name+"/"+name+".sigmf-data" || h.Size < c[1].SampleStart*2 || c[1].SampleStart == 0 {
		t.Errorf("the samples: %+v %v", h, err)
	}
	s.want(404, "PUT", "/api/files/iq/x", `{}`)
	s.want(204, "DELETE", "/api/files/iq/"+name, "")
	s.want(404, "GET", "/api/files/iq/"+name, "")
}

func TestIQLimit(t *testing.T) {
	r, err := newIQRecorder(t.TempDir(), "", 240_000, "R828D")
	if err != nil {
		t.Fatal(err)
	}
	r.limit = 100
	if err := r.add(make([]byte, 100), 1e8); err != nil {
		t.Error(err)
	}
	if r.add(make([]byte, 2), 1e8) == nil {
		t.Error("it goes on past the limit")
	}
	if err := r.close(); err != nil {
		t.Error(err)
	}
}
