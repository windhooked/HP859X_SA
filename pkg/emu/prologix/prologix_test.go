package prologix

import (
	"bufio"
	"io"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fakeBus answers any query with its own text, one byte per Poll.
type fakeBus struct {
	written []string
	reply   string
	n       int
	reading bool
	local   int
	clear   int
}

func (b *fakeBus) Address() byte    { return 18 }
func (b *fakeBus) Write(msg []byte) { b.written = append(b.written, string(msg)) }
func (b *fakeBus) Pending() int     { return 0 }
func (b *fakeBus) StartRead()       { b.reading, b.n = true, 0 }
func (b *fakeBus) Abort()           { b.reading = false }
func (b *fakeBus) Clear()           { b.clear++ }
func (b *fakeBus) GoToLocal()       { b.local++ }
func (b *fakeBus) Received() ([]byte, bool) {
	if b.n < len(b.reply) {
		b.n++
	}
	return []byte(b.reply[:b.n]), b.n == len(b.reply)
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func equal(t *testing.T, want, got any) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func connect(t *testing.T, bus *fakeBus) (net.Conn, *bufio.Reader) {
	t.Helper()
	s, err := Listen("127.0.0.1:0", bus)
	ok(t, err)
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
				if !s.Poll() {
					time.Sleep(time.Millisecond)
				}
			}
		}
	}()
	c, err := net.Dial("tcp", s.Addr().String())
	ok(t, err)
	ok(t, c.SetDeadline(time.Now().Add(10*time.Second)))
	t.Cleanup(func() { c.Close(); s.Close(); close(stop); <-stopped })
	return c, bufio.NewReader(c)
}

func ask(t *testing.T, c net.Conn, r *bufio.Reader, s string) string {
	t.Helper()
	_, err := io.WriteString(c, s)
	ok(t, err)
	line, err := r.ReadString('\n')
	ok(t, err)
	return line
}

func TestQueryWithEOTMarker(t *testing.T) {
	bus := &fakeBus{reply: "HP8593E\r\n"}
	c, r := connect(t, bus)
	_, err := io.WriteString(c, "++eos 3\n++eot_char 4\n++eot_enable 1\nID?;\n++read eoi\n")
	ok(t, err)
	got, err := r.ReadString(4)
	ok(t, err)
	equal(t, "HP8593E\r\n\x04", got)
	equal(t, []string{"ID?;"}, bus.written)
}

func TestSettings(t *testing.T) {
	c, r := connect(t, &fakeBus{})
	equal(t, "18\r\n", ask(t, c, r, "++addr\n"))
	equal(t, "7\r\n", ask(t, c, r, "++addr 7\n++addr\n"))
	equal(t, "7\r\n", ask(t, c, r, "++addr 99\n++addr\n"))
	equal(t, "1\r\n", ask(t, c, r, "++auto 1\n++auto\n"))
	equal(t, "Unrecognized command\r\n", ask(t, c, r, "++nonsense\n"))
	if v := ask(t, c, r, "++ver\n"); !strings.Contains(v, "Prologix") {
		t.Errorf("version is %q", v)
	}
}

func TestAutoReadsAfterEveryWrite(t *testing.T) {
	c, r := connect(t, &fakeBus{reply: "0\r\n"})
	equal(t, "0\r\n", ask(t, c, r, "++auto 1\nRL?;\n"))
}

func TestEscapesAndTerminators(t *testing.T) {
	bus := &fakeBus{}
	c, r := connect(t, bus)
	// Escaped plus signs and line feeds are data, not adapter syntax.
	ask(t, c, r, "\x1b+\x1b+x\x1b\ny\nA;\n++eos 3\nB;\n++ver\n")
	equal(t, []string{"++x\ny\r\n", "A;\r\n", "B;"}, bus.written)
}

func TestOtherAddressIsNotTheInstrument(t *testing.T) {
	bus := &fakeBus{reply: "HP8593E\r\n"}
	c, r := connect(t, bus)
	start := time.Now()
	equal(t, "7\r\n", ask(t, c, r, "++addr 7\nID?;\n++read eoi\n++addr\n"))
	if len(bus.written) != 0 {
		t.Errorf("the instrument received %q", bus.written)
	}
	if d := time.Since(start); d < minReadTimeout {
		t.Errorf("the read gave up after %v, want at least %v", d, minReadTimeout)
	}
}

func TestClearAndLocal(t *testing.T) {
	bus := &fakeBus{}
	c, r := connect(t, bus)
	ask(t, c, r, "++clr\n++loc\n++ver\n")
	equal(t, 1, bus.clear)
	equal(t, 1, bus.local)
}
