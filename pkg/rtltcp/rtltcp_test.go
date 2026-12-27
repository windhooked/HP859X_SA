package rtltcp

import (
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// flat sends the tuned frequency in MHz as every sample.
type flat struct{}

func (flat) Samples(iq []byte, s Settings) {
	for i := range iq {
		iq[i] = byte(s.FrequencyHz / 1e6)
	}
}

// TestMain lets this program stand in for rtl_tcp, for TestStart.
func TestMain(m *testing.M) {
	switch os.Getenv("STAND_IN") {
	case "":
		os.Exit(m.Run())
	case "broken":
		println("No supported devices found.")
		os.Exit(1)
	}
	for i, a := range os.Args {
		if a == "-T" {
			panic("the bias tee was asked for")
		}
		if a == "-p" {
			if _, err := Listen("127.0.0.1:"+os.Args[i+1], flat{}); err != nil {
				panic(err)
			}
		}
	}
	select {}
}

func TestClient(t *testing.T) {
	s, err := Listen("127.0.0.1:0", flat{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := Dial(s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Tuner() != "R828D" {
		t.Errorf("the tuner is %s", c.Tuner())
	}
	for _, err := range []error{c.SetRate(240_000), c.SetFrequency(21_400_000), c.SetGain(19.7, false), c.SetCorrection(-3)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := Settings{FrequencyHz: 21_400_000, RateHz: 240_000, GainDB: 19.7, ManualGain: true, PPM: -3}
	b := make([]byte, 9600)
	for range 100 {
		if err := c.Read(b); err != nil {
			t.Fatal(err)
		}
		if s.Settings() == want && b[0] == 21 {
			break
		}
	}
	if s.Settings() != want || b[0] != 21 {
		t.Errorf("%+v, sample %d", s.Settings(), b[0])
	}
	s.Hangup()
	for range 1000 {
		if err = c.Read(b); err != nil {
			return
		}
	}
	t.Error("it does not notice that the receiver is gone")
}

func TestNotReceiver(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		if conn, err := l.Accept(); err == nil {
			conn.Write([]byte("HTTP/1.1 400 Bad Request"))
		}
	}()
	if _, err := Dial(l.Addr().String()); err == nil {
		t.Error("a web server is accepted as a receiver")
	}
}

func TestStart(t *testing.T) {
	t.Setenv("STAND_IN", "works")
	c, err := Start(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Read(make([]byte, 1000)); err != nil {
		t.Error(err)
	}
	closed := make(chan struct{})
	go func() {
		c.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Error("the program does not end")
	}

	t.Setenv("STAND_IN", "broken")
	if _, err := Start(os.Args[0]); err == nil || !strings.Contains(err.Error(), "No supported devices") {
		t.Errorf("without a receiver: %v", err)
	}
	if _, err := Start("no-such-program"); err == nil {
		t.Error("a missing program gives no error")
	}
}
