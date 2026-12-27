package gpib

import (
	"bufio"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// adapter plays the adapter's side of a connection. answer returns what follows a
// read command, given the last message.
func adapter(t *testing.T, answer func(msg string) string) (*Prologix, <-chan string) {
	t.Helper()
	ours, theirs := net.Pipe()
	lines := make(chan string, 100)
	go func() {
		defer close(lines)
		r := bufio.NewReader(theirs)
		msg := ""
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSuffix(line, "\n")
			lines <- line
			if line == "++read eoi" {
				io.WriteString(theirs, answer(msg))
			} else if !strings.HasPrefix(line, "++") {
				msg = line
			}
		}
	}()
	p, err := newPrologix(tcpPort{ours}, 7)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	return p, lines
}

func TestPrologix(t *testing.T) {
	block := "#A\x00\x04\x04\x01\x04\x02" // holds the end mark twice
	p, lines := adapter(t, func(msg string) string {
		return map[string]string{"ID?;": "HP8593E\r\n\x04", "TRA?;": block + "\x04", "HALF?;": "12"}[msg]
	})
	for msg, want := range map[string]string{"ID?;": "HP8593E\r\n", "TRA?;": block} {
		if err := p.Write(msg, time.Second); err != nil {
			t.Fatal(err)
		}
		if got, err := p.Read(time.Second); err != nil || string(got) != want {
			t.Errorf("%s got %q, %v", msg, got, err)
		}
	}
	p.Write("NOTHING?;", time.Second)
	if _, err := p.Read(50 * time.Millisecond); !errors.Is(err, ErrTimeout) {
		t.Errorf("silence gave %v", err)
	}
	p.Write("HALF?;", time.Second)
	if _, err := p.Read(50 * time.Millisecond); err == nil || !strings.Contains(err.Error(), "2 bytes") {
		t.Errorf("half a reply gave %v", err)
	}
	if err := p.Write("ID?;\n++rst", time.Second); err == nil {
		t.Error("an adapter command got through")
	}
	p.Close()
	var got []string
	for l := range lines {
		got = append(got, l)
	}
	if got[0] != "++savecfg 0" || got[3] != "++addr 7" {
		t.Errorf("the adapter was set up with %q", got[:9])
	}
}

func TestNetworkAddress(t *testing.T) {
	for where, want := range map[string]string{
		"192.168.1.50": "192.168.1.50:1234", "192.168.1.50:99": "192.168.1.50:99", "localhost:1234": "localhost:1234",
		"[::1]": "[::1]:1234", "::1": "[::1]:1234", "COM5": "", "/dev/ttyUSB0": "", "/dev/cu.usbserial-A1": "",
	} {
		got, ok := networkAddress(where)
		if ok != (want != "") || ok && got != want {
			t.Errorf("%s: %q, %v", where, got, ok)
		}
	}
	if _, err := OpenPrologix("COM5", 31); err == nil {
		t.Error("address 31 was accepted")
	}
}
