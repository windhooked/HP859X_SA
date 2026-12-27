package saweb

import (
	"bufio"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/decode"
	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/device"
	"github.com/windhooked/HP859X_SA/pkg/emu/radio"
)

// decoded returns the first messages that the events bring.
func (s *site) decoded() []Decoded {
	s.t.Helper()
	resp, err := http.Get(s.URL + "/api/events")
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewReader(resp.Body)
	event := ""
	for range 5000 {
		line, err := lines.ReadString('\n')
		if err != nil {
			s.t.Fatal(err)
		}
		if name, found := strings.CutPrefix(line, "event: "); found {
			event = strings.TrimSpace(name)
		}
		if data, found := strings.CutPrefix(line, "data: "); found && event == "decoded" {
			var list []Decoded
			if err := json.Unmarshal([]byte(data), &list); err != nil {
				s.t.Fatal(err)
			}
			return list
		}
	}
	s.t.Fatal("nothing decoded")
	return nil
}

func TestDecode(t *testing.T) {
	const hz = 439.9875e6
	source := radio.New()
	source.Update(device.IFOutput{}, []radio.Transmission{{Name: "pager", Signal: analog.Signal{Hz: hz, DBm: -50},
		Burst: radio.Pager(2400, 1, radio.Page{Address: 777, Text: "Hello <b>"})}})
	s, _ := newReceiverSiteWith(t, source)
	s.want(204, "POST", "/api/receiver",
		`{"on":true,"path":"antenna","centerHz":439950000,"listenHz":439987500,"rateHz":240000,"decode":"pagers"}`)
	want := func(when string) {
		t.Helper()
		m := s.decoded()[0]
		var data struct{ Text string }
		if json.Unmarshal(m.Data, &data); m.Kind != decode.Pagers || m.Source != "777" || data.Text != "Hello <b>" || m.TimeMs == 0 {
			t.Errorf("%s: %+v", when, m)
		}
	}
	want("live")
	s.want(204, "POST", "/api/receiver", `{"decode":"","on":false}`)
	want("from before")
	s.want(204, "DELETE", "/api/receiver/decoded", "")
	if s.engine.mu.Lock(); len(s.engine.decoded) != 0 {
		t.Error("still there")
	}
	s.engine.mu.Unlock()

	for _, body := range []string{`{"decode":"ships"}`, `{"decode":"aircraft","rateHz":240000}`} {
		s.want(400, "POST", "/api/receiver", body)
	}
}
