package gpib

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"go.bug.st/serial"
)

// port is the link to the adapter.
type port interface {
	io.ReadWriteCloser
	// SetReadTimeout limits each Read. When it passes, Read returns no data and
	// either no error or a timeout.
	SetReadTimeout(time.Duration) error
}

type tcpPort struct{ net.Conn }

func (p tcpPort) SetReadTimeout(d time.Duration) error { return p.SetReadDeadline(time.Now().Add(d)) }

const (
	prologixPort = "1234"
	// eot is the byte that the adapter adds where the instrument asserted EOI.
	eot = 4
	// adapterTimeout is how long the adapter waits for each byte. It is the most
	// that a Prologix accepts; longer waits repeat the read.
	adapterTimeout = 3000 * time.Millisecond
	// quietTime is how long after a read command nothing can still arrive from it.
	quietTime = adapterTimeout + time.Second
	// arduinoReset is how long an Arduino-based adapter takes to restart after its
	// port is opened.
	arduinoReset = 2 * time.Second
)

// Prologix is a Prologix GPIB-USB or GPIB-ETHERNET adapter, or a compatible one
// such as the AR488. The emulator's HP-IB server is compatible too.
type Prologix struct {
	port port
	rest []byte // received after the end of the last message
}

// networkAddress completes a network address with the usual port. ok is false for
// the name of a serial port.
func networkAddress(where string) (address string, ok bool) {
	if ip := net.ParseIP(strings.Trim(where, "[]")); ip != nil {
		return net.JoinHostPort(ip.String(), prologixPort), true
	}
	_, _, err := net.SplitHostPort(where)
	return where, err == nil
}

// OpenPrologix connects to an adapter and addresses an instrument through it.
// where is a serial port, such as COM5 or /dev/ttyUSB0, or a network address with
// an optional port.
func OpenPrologix(where string, address int) (*Prologix, error) {
	if address < 0 || address > 30 {
		return nil, fmt.Errorf("HP-IB address %d is not in 0-30", address)
	}
	var link port
	if address, ok := networkAddress(where); ok {
		c, err := net.DialTimeout("tcp", address, 10*time.Second)
		if err != nil {
			return nil, err
		}
		link = tcpPort{c}
	} else {
		p, err := serial.Open(where, &serial.Mode{BaudRate: 115200})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", where, err)
		}
		time.Sleep(arduinoReset)
		p.ResetInputBuffer()
		link = p
	}
	return newPrologix(link, address)
}

func newPrologix(link port, address int) (*Prologix, error) {
	p := &Prologix{port: link}
	for _, c := range []string{
		"savecfg 0", // first: the rest must not wear out the adapter's memory
		"mode 1", "auto 0", fmt.Sprintf("addr %d", address), "eoi 1", "eos 3",
		fmt.Sprintf("read_tmo_ms %d", adapterTimeout.Milliseconds()),
		fmt.Sprintf("eot_char %d", eot), "eot_enable 1", "ifc",
	} {
		if err := p.adapter(c); err != nil {
			link.Close()
			return nil, err
		}
	}
	return p, nil
}

func (p *Prologix) adapter(cmd string) error {
	_, err := io.WriteString(p.port, "++"+cmd+"\n")
	return err
}

// Write sends a message. The adapter buffers it, so timeout is not needed.
func (p *Prologix) Write(msg string, _ time.Duration) error {
	if strings.ContainsAny(msg, "\r\n\x1b+") {
		return fmt.Errorf("message %q has characters the adapter would act on", msg)
	}
	_, err := io.WriteString(p.port, msg+"\n")
	return err
}

// Read returns the next message.
func (p *Prologix) Read(timeout time.Duration) ([]byte, error) {
	msg := p.rest
	p.rest = nil
	if err := p.adapter("read eoi"); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	quiet := time.Now().Add(quietTime)
	buf := make([]byte, 4096)
	for {
		if n := messageEnd(msg); n >= 0 {
			p.rest = append([]byte(nil), msg[n+1:]...)
			return msg[:n], nil
		}
		if err := p.port.SetReadTimeout(100 * time.Millisecond); err != nil {
			return nil, err
		}
		n, err := p.port.Read(buf)
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the adapter closed the connection")
		}
		if err != nil && !isTimeout(err) {
			return nil, err
		}
		now := time.Now()
		if n > 0 {
			msg = append(msg, buf[:n]...)
			quiet = now.Add(quietTime)
			continue
		}
		if now.After(deadline) {
			if len(msg) > 0 {
				return nil, fmt.Errorf("the reply stopped after %d bytes", len(msg))
			}
			return nil, ErrTimeout
		}
		if now.After(quiet) { // the adapter has given up
			if err := p.adapter("read eoi"); err != nil {
				return nil, err
			}
			quiet = now.Add(quietTime)
		}
	}
}

func isTimeout(err error) bool {
	var t net.Error
	return errors.Is(err, os.ErrDeadlineExceeded) || errors.As(err, &t) && t.Timeout()
}

// messageEnd returns the position of the end mark, or -1. The mark's value can
// occur inside a binary block, whose length is known from its header.
func messageEnd(msg []byte) int {
	from := 0
	if len(msg) > 0 && msg[0] == '#' {
		if len(msg) < blockHeader {
			return -1
		}
		if msg[1] == 'A' {
			from = blockHeader + int(msg[2])<<8 + int(msg[3])
		}
	}
	if from > len(msg) {
		return -1
	}
	if n := bytes.IndexByte(msg[from:], eot); n >= 0 {
		return from + n
	}
	return -1
}

// blockHeader is the length of an A-block's header: "#A" and two length bytes.
const blockHeader = 4

func (p *Prologix) Clear() error {
	p.rest = nil
	return p.adapter("clr")
}

func (p *Prologix) Local() error { return p.adapter("loc") }

func (p *Prologix) Close() error { return p.port.Close() }
