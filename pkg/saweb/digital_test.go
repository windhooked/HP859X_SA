package saweb

import (
	"bufio"
	"encoding/json"
	"math"
	"math/cmplx"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/rtltcp"
	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

const (
	testSymbolRate = 24_000
	testRollOff    = 0.35
	testOffsetHz   = 30_000
)

// qpsk is a source that sends a second of QPSK at 240 kHz again and again.
type qpsk struct {
	iq []byte
	at int
}

func newQPSK() *qpsk {
	const rate, each = 240_000, 240_000 / testSymbolRate
	random := rand.New(rand.NewPCG(1, 2))
	points := sdr.QPSK.Points()
	symbols := make([]complex128, testSymbolRate)
	for i := range symbols {
		symbols[i] = points[random.IntN(len(points))]
	}
	var pulse [16 * each]complex128
	for i := range pulse {
		pulse[i] = complex(sdr.RootRaisedCosine(float64(i-len(pulse)/2)/each, testRollOff), 0)
	}
	q := &qpsk{iq: make([]byte, 0, 2*rate)}
	for i := range rate {
		var v complex128
		for k := range 16 {
			v += symbols[(i/each+k)%len(symbols)] * pulse[len(pulse)-1-(k*each+each-1-i%each)]
		}
		v *= cmplx.Rect(50, 2*math.Pi*math.Mod(testOffsetHz*float64(i)/rate, 1))
		q.iq = append(q.iq, byte(math.Round(127.5+real(v))), byte(math.Round(127.5+imag(v))))
	}
	return q
}

func (q *qpsk) Samples(iq []byte, _ rtltcp.Settings) {
	for i := range iq {
		iq[i] = q.iq[q.at]
		q.at = (q.at + 1) % len(q.iq)
	}
}

// nextResult returns the next measurement that ok accepts.
func (s *site) nextResult(ok func(DigitalResult) bool) DigitalResult {
	s.t.Helper()
	resp, err := http.Get(s.URL + "/api/events")
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewReader(resp.Body)
	event := ""
	for range 2000 {
		line, err := lines.ReadString('\n')
		if err != nil {
			s.t.Fatal(err)
		}
		if name, found := strings.CutPrefix(line, "event: "); found {
			event = strings.TrimSpace(name)
		}
		data, found := strings.CutPrefix(line, "data: ")
		var v DigitalResult
		if found && event == "digital" && json.Unmarshal([]byte(data), &v) == nil && ok(v) {
			return v
		}
	}
	s.t.Fatal("no such measurement")
	return DigitalResult{}
}

func TestDigital(t *testing.T) {
	s, _ := newReceiverSiteWith(t, newQPSK())
	s.want(400, "POST", "/api/receiver/identify", "") // not on
	s.want(204, "POST", "/api/receiver", `{"on":true,"path":"antenna","centerHz":1e8,"listenHz":100029000,"rateHz":240000}`)
	s.want(204, "POST", "/api/receiver", `{"analyse":true,"modulation":"QPSK","symbolRate":24000,"rollOff":0.35}`)
	any := func(DigitalResult) bool { return true }
	v := s.nextResult(any)
	if !v.Locked || v.ErrorPct > 3 || math.Abs(v.OffsetHz-1000) > 5 || v.ListenHz != 100_029_000 || v.Modulation != sdr.QPSK ||
		len(v.Points) != 2*v.Symbols || len(v.Eye) == 0 || len(v.EyeQ) == 0 {
		t.Errorf("%+v", v)
	}
	// The wrong symbol rate must not look right.
	s.want(204, "POST", "/api/receiver", `{"symbolRate":17000}`)
	s.nextResult(func(v DigitalResult) bool { return !v.Locked })

	s.want(204, "POST", "/api/receiver", `{"analyse":false,"modulation":"2FSK","listenHz":100031000}`)
	s.want(204, "POST", "/api/receiver/identify", "")
	r := s.receiver()
	want := DigitalSettings{Analyse: true, Modulation: sdr.QPSK, SymbolRate: testSymbolRate, RollOff: testRollOff, WidthHz: r.WidthHz}
	if r.DigitalSettings != want || math.Abs(r.ListenHz-100_030_000) > 5 {
		t.Errorf("%+v at %.0f", r.DigitalSettings, r.ListenHz)
	}
	if v := s.nextResult(func(v DigitalResult) bool { return v.Locked }); math.Abs(v.OffsetHz) > 5 {
		t.Errorf("%g Hz off", v.OffsetHz)
	}
	s.want(204, "POST", "/api/receiver", `{"listenHz":99950000}`)
	if body := s.want(400, "POST", "/api/receiver/identify", ""); !strings.Contains(body, "no signal") {
		t.Error(body)
	}
}

func TestDigitalChecks(t *testing.T) {
	s, _ := newReceiverSite(t)
	s.want(204, "POST", "/api/receiver", `{"rateHz":240000}`)
	for _, body := range []string{
		`{"modulation":"PM"}`, `{"symbolRate":1}`, `{"symbolRate":1e6}`, `{"rollOff":0}`, `{"rollOff":2}`,
		`{"modulation":"2FSK","widthHz":1000}`,
	} {
		s.want(400, "POST", "/api/receiver", body)
	}
	// The channel gets wider with the signal.
	s.want(204, "POST", "/api/receiver", `{"modulation":"2FSK","symbolRate":30000}`)
	if w := s.receiver().WidthHz; w != 60e3 {
		t.Errorf("width %g", w)
	}
	newSite(t).want(400, "POST", "/api/receiver/identify", "")
}
