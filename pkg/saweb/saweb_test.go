package saweb

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/analyzer"
	"github.com/windhooked/HP859X_SA/pkg/analyzer/analyzertest"
	"github.com/windhooked/HP859X_SA/pkg/gpib"
)

type site struct {
	t *testing.T
	*httptest.Server
	engine *Engine
	fake   *analyzertest.Fake
	dir    string
	stop   func()
}

// newSite runs the server with a simulated analyzer.
func newSite(t *testing.T) *site { return newSiteWith(t, func(*Config) {}) }

func newSiteWith(t *testing.T, adjust func(*Config)) *site {
	t.Helper()
	s := &site{t: t, fake: analyzertest.New(), dir: t.TempDir()}
	cfg := Config{Dial: func() (gpib.Conn, error) { return s.fake, nil }, MinAttenDB: 10, DataDir: s.dir}
	adjust(&cfg)
	s.engine = NewEngine(cfg)
	s.Server = httptest.NewServer(Handler(s.engine, fstest.MapFS{"index.html": {Data: []byte("page")}}))
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		s.engine.Run(ctx)
		close(finished)
	}()
	s.stop = func() {
		cancel()
		<-finished
	}
	t.Cleanup(func() {
		s.stop()
		s.CloseClientConnections()
		s.Close()
	})
	s.eventually("connect", func() bool { return s.engine.State().Connected })
	return s
}

func (s *site) eventually(what string, ok func() bool) {
	s.t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.t.Fatalf("it did not %s: %+v", what, s.engine.State())
}

func (s *site) do(method, path, body string, header ...string) (int, string) {
	s.t.Helper()
	r, _ := http.NewRequest(method, s.URL+path, strings.NewReader(body))
	for i := 0; i < len(header); i += 2 {
		if header[i] == "Host" {
			r.Host = header[i+1]
		}
		r.Header.Set(header[i], header[i+1])
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (s *site) want(code int, method, path, body string, header ...string) string {
	s.t.Helper()
	got, text := s.do(method, path, body, header...)
	if got != code {
		s.t.Errorf("%s %s %s: %d %s, want %d", method, path, body, got, text, code)
	}
	return text
}

func TestSettings(t *testing.T) {
	s := newSite(t)
	s.want(204, "POST", "/api/settings", `{"centerHz":3e8,"spanHz":1e7}`)
	var st State
	if err := json.Unmarshal([]byte(s.want(200, "GET", "/api/state", "")), &st); err != nil {
		t.Fatal(err)
	}
	if st.Settings.StartHz != 295e6 || st.Identity.Model != "HP8593E" || !st.Running {
		t.Errorf("%+v", st)
	}
	for _, body := range []string{`{"attenDb":0}`, `{"centerHz":-37}`, `{"command":"CAL INIT;"}`, `[`} {
		s.want(400, "POST", "/api/settings", body)
	}
}

// Another web page in the same browser must not be able to operate the analyzer.
func TestForeignPages(t *testing.T) {
	s := newSite(t)
	s.want(403, "POST", "/api/settings", `{"preset":true}`, "Sec-Fetch-Site", "cross-site")
	s.want(403, "POST", "/api/settings", `{"preset":true}`, "Origin", "http://evil.example")
	s.want(403, "GET", "/api/state", "", "Host", "evil.example")
	s.want(200, "GET", "/api/state", "", "Host", "localhost:8593")
	s.want(200, "GET", "/api/state", "", "Host", "192.168.1.9:8593")
}

func TestEvents(t *testing.T) {
	s := newSite(t)
	resp, err := http.Get(s.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewScanner(resp.Body)
	seen := map[string]bool{}
	for lines.Scan() && !(seen["state"] && seen["trace"]) {
		if name, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
			lines.Scan()
			var v struct{ Levels []float64 }
			if err := json.Unmarshal([]byte(strings.TrimPrefix(lines.Text(), "data: ")), &v); err != nil {
				t.Fatal(err)
			}
			if name == "trace" && len(v.Levels) != analyzer.Points {
				t.Errorf("a trace of %d points", len(v.Levels))
			}
			seen[name] = true
		}
	}
	if !seen["state"] || !seen["trace"] {
		t.Errorf("saw %v", seen)
	}
}

func TestRunAndSingle(t *testing.T) {
	s := newSite(t)
	s.eventually("sweep", func() bool { return s.fake.Status().Sweeps > 2 })
	s.want(204, "POST", "/api/run", "false")
	n := s.fake.Status().Sweeps
	time.Sleep(50 * time.Millisecond)
	if got := s.fake.Status().Sweeps; got != n {
		t.Errorf("%d more sweeps after stopping", got-n)
	}
	s.want(204, "POST", "/api/single", "")
	if got := s.fake.Status().Sweeps; got != n+1 {
		t.Errorf("single made %d sweeps", got-n)
	}
	s.want(204, "POST", "/api/run", "true")
	s.eventually("sweep again", func() bool { return s.fake.Status().Sweeps > n+2 })
}

// A change does not wait for the end of a long sweep.
func TestChangeDuringLongSweep(t *testing.T) {
	s := newSite(t)
	s.want(204, "POST", "/api/settings", `{"sweepS":100}`)
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	s.want(204, "POST", "/api/settings", `{"sweepS":0.001}`)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the change took %v", d)
	}
}

// Sweeps go on after every change, also when one follows close on another.
func TestSweepsGoOnAfterChanges(t *testing.T) {
	s := newSite(t)
	level := -20.0
	for range 300 {
		if err := s.engine.Apply(context.Background(), analyzer.Change{RefLevel: &level}); err != nil {
			t.Fatal(err)
		}
		n := s.fake.Status().Sweeps
		for start := time.Now(); s.fake.Status().Sweeps == n; time.Sleep(100 * time.Microsecond) {
			if time.Since(start) > 3*time.Second {
				t.Fatal("the sweeps stopped")
			}
		}
	}
}

func TestRelease(t *testing.T) {
	s := newSite(t)
	s.want(204, "POST", "/api/release", "true")
	if !s.fake.Status().InLocal {
		t.Error("the front panel is not in control")
	}
	s.want(409, "POST", "/api/settings", `{"preset":true}`)
	s.want(409, "POST", "/api/scan", `{"startHz":0,"stopHz":1e9,"sweeps":2}`)
	time.Sleep(30 * time.Millisecond)
	if !s.fake.Status().InLocal {
		t.Error("it sent something while the front panel is in control")
	}
	s.want(204, "POST", "/api/release", "false")
	s.want(204, "POST", "/api/settings", `{"preset":true}`)
}

func TestScan(t *testing.T) {
	s := newSite(t)
	s.want(204, "POST", "/api/settings", `{"startHz":1e8,"stopHz":2e8}`)
	s.want(204, "POST", "/api/scan", `{"startHz":0,"stopHz":1e9,"sweeps":5,"rbwHz":1e5}`)
	s.eventually("finish", func() bool { return s.engine.LastScan() != nil })
	scan := s.engine.LastScan()
	if len(scan.Levels) != 5*400+1 || scan.StepHz != 5e5 {
		t.Fatalf("%d points every %g Hz", len(scan.Levels), scan.StepHz)
	}
	for i, l := range scan.Levels { // the simulated trace is one straight line
		if want := -80 + 80*float64(i)/2000; math.Abs(l-want) > 0.02 {
			t.Fatalf("point %d: %g, want %g", i, l, want)
		}
	}
	if set := s.engine.State().Settings; set.StartHz != 1e8 || set.StopHz != 2e8 || set.RBWHz != 3e6 {
		t.Errorf("the settings were not put back: %+v", set)
	}
	for _, body := range []string{
		`{"startHz":0,"stopHz":1e9,"sweeps":0}`, `{"startHz":0,"stopHz":1e9,"sweeps":9999}`,
		`{"startHz":1e9,"stopHz":1e9,"sweeps":2}`,
	} {
		s.want(400, "POST", "/api/scan", body)
	}
}

func TestCancelScan(t *testing.T) {
	s := newSite(t)
	s.want(204, "POST", "/api/settings", `{"sweepS":50}`)
	s.want(204, "POST", "/api/scan", `{"startHz":0,"stopHz":1e9,"sweeps":5}`)
	s.want(409, "POST", "/api/settings", `{"preset":true}`)
	s.want(204, "DELETE", "/api/scan", "")
	s.eventually("stop", func() bool { return s.engine.State().Scan == nil })
	if st := s.engine.State(); st.Error != "" || st.Settings.StopHz != 1e9 || s.engine.LastScan() != nil {
		t.Errorf("after cancelling: %+v", st)
	}
}

func TestRecording(t *testing.T) {
	s := newSite(t)
	s.want(204, "POST", "/api/recording", `"My ../test"`)
	s.want(400, "POST", "/api/recording", `"again"`)
	name := s.engine.State().Recording.Name
	if !strings.HasSuffix(name, "_My-test") {
		t.Errorf("name %q", name)
	}
	s.want(400, "DELETE", "/api/files/recordings/"+name, "")
	s.eventually("record", func() bool { return s.engine.State().Recording.Sweeps > 2 })
	s.want(204, "POST", "/api/settings", `{"refLevel":-20}`)
	n := s.engine.State().Recording.Sweeps
	s.eventually("record more", func() bool { return s.engine.State().Recording.Sweeps > n+2 })
	s.want(204, "DELETE", "/api/recording", "")

	lines := strings.Split(strings.TrimSpace(s.want(200, "GET", "/api/files/recordings/"+name, "")), "\n")
	settings, sweeps := 0, 0
	for i, l := range lines {
		var v map[string]json.RawMessage
		if err := json.Unmarshal([]byte(l), &v); err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		if v["settings"] != nil {
			settings++
		}
		if v["levels"] != nil {
			sweeps++
		}
	}
	if settings != 2 || sweeps < 6 || !strings.Contains(lines[0], recordingFormat) {
		t.Errorf("%d settings and %d sweeps after %q", settings, sweeps, lines[0])
	}
	s.want(204, "DELETE", "/api/files/recordings/"+name, "")
	if got := s.want(200, "GET", "/api/files/recordings", ""); strings.TrimSpace(got) != "[]" {
		t.Errorf("still there: %s", got)
	}
}

func TestSavedItems(t *testing.T) {
	s := newSite(t)
	s.want(204, "PUT", "/api/files/limits/FM%20band", `{"a":1}`)
	s.want(204, "PUT", "/api/files/limits/FM%20band", `{"a":2}`)
	if got := s.want(200, "GET", "/api/files/limits/FM%20band", ""); got != `{"a":2}` {
		t.Errorf("got %s", got)
	}
	if got := s.want(200, "GET", "/api/files/limits", ""); !strings.Contains(got, `"FM band"`) {
		t.Errorf("list %s", got)
	}
	s.want(400, "PUT", "/api/files/limits/x", `not json`)
	s.want(404, "PUT", "/api/files/secrets/x", `1`)
	s.want(404, "PUT", "/api/files/recordings/x", `1`)
	s.want(400, "PUT", "/api/files/limits/..%2F..%2Fx", `1`)
	s.want(400, "GET", "/api/files/limits/.hidden", "")
	s.want(404, "GET", "/api/files/limits/absent", "")
	s.want(404, "DELETE", "/api/files/limits/absent", "")
	s.want(204, "DELETE", "/api/files/limits/FM%20band", "")
	left, _ := os.ReadDir(filepath.Join(s.dir, "limits"))
	if len(left) != 0 {
		t.Errorf("files left over: %v", left)
	}
}

func TestLostConnection(t *testing.T) {
	s := newSite(t)
	s.fake.Break(errors.New("cable out"))
	s.eventually("notice", func() bool { return !s.engine.State().Connected })
	if st := s.engine.State(); !strings.Contains(st.Error, "cable out") {
		t.Errorf("error %q", st.Error)
	}
	s.want(503, "POST", "/api/settings", `{"preset":true}`)
}

func TestStopLeavesFrontPanelInControl(t *testing.T) {
	s := newSite(t)
	s.want(204, "POST", "/api/recording", `""`)
	s.stop()
	if st := s.fake.Status(); !st.InLocal || !st.Closed {
		t.Errorf("left as %+v", st)
	}
	if s.engine.State().Recording != nil {
		t.Error("the recording was not finished")
	}
}

func TestPages(t *testing.T) {
	s := newSite(t)
	if got := s.want(200, "GET", "/", ""); got != "page" {
		t.Errorf("got %q", got)
	}
	s.want(404, "GET", "/api/nothing", "")
}
