// Package prologix puts the emulated instrument's HP-IB connector on a TCP port,
// using the command set of the Prologix GPIB-ETHERNET adapter. A program written
// for that adapter (or the compatible AR488) can then talk to the emulator as if
// it were the real instrument.
package prologix

import (
	"bufio"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// Bus is the controller side of the HP-IB cable. device.HPIB9914 implements it.
type Bus interface {
	Address() byte
	Write(msg []byte)
	Pending() int
	StartRead()
	Received() (data []byte, end bool)
	Abort()
	Clear()
	GoToLocal()
}

const (
	version      = "HP 8593A emulator, Prologix GPIB-ETHERNET compatible"
	writeTimeout = 10 * time.Second
	// The firmware takes a while to format a trace before it sends the first
	// byte, so a read never gives up sooner than this.
	minReadTimeout = 3 * time.Second
)

// Server accepts connections on its own goroutines, but touches the Bus only
// from Poll, which the goroutine that runs the machine must call regularly.
type Server struct {
	ln   net.Listener
	bus  Bus
	jobs chan *job
	cur  *job
}

// job is one bus operation. start and step run on the machine's goroutine.
type job struct {
	start func()
	step  func() bool // true when finished
	done  chan struct{}
}

// Listen starts serving on addr, for example "127.0.0.1:1234".
func Listen(addr string, bus Bus) (*Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s := &Server{ln: ln, bus: bus, jobs: make(chan *job)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s, nil
}

// Addr is the address being served.
func (s *Server) Addr() net.Addr { return s.ln.Addr() }

// Close stops accepting connections.
func (s *Server) Close() error { return s.ln.Close() }

// Poll advances the current bus operation. It never blocks, and reports whether
// an operation is in progress.
func (s *Server) Poll() bool {
	if s.cur == nil {
		select {
		case s.cur = <-s.jobs:
			s.cur.start()
		default:
			return false
		}
	}
	if s.cur.step() {
		close(s.cur.done)
		s.cur = nil
	}
	return true
}

func (s *Server) run(start func(), step func() bool) {
	j := &job{start: start, step: step, done: make(chan struct{})}
	s.jobs <- j
	<-j.done
}

// session holds one connection's adapter settings.
type session struct {
	s         *Server
	w         net.Conn
	addr      int
	auto      bool
	eoi       int
	eos       int
	eotEnable bool
	eotChar   int
	readTmo   int // ms
}

func (s *Server) serve(c net.Conn) {
	defer c.Close()
	ses := &session{s: s, w: c, eoi: 1, readTmo: 500}
	s.run(func() { ses.addr = int(s.bus.Address()) }, func() bool { return true })
	r := bufio.NewReader(c)
	for {
		line, isCmd, err := readLine(r)
		if err != nil {
			return
		}
		switch {
		case isCmd:
			ses.command(string(line))
		case len(line) > 0:
			ses.send(line)
			if ses.auto {
				ses.read()
			}
		}
	}
}

// readLine reads up to an unescaped CR or LF. ESC makes the next byte literal.
// isCmd is true for adapter commands, which start with an unescaped "++".
func readLine(r *bufio.Reader) (line []byte, isCmd bool, err error) {
	plus := 0
	for {
		b, err := r.ReadByte()
		if err != nil {
			return nil, false, err
		}
		switch b {
		case '\r', '\n':
			if plus == 2 {
				return line[2:], true, nil
			}
			return line, false, nil
		case 27:
			if b, err = r.ReadByte(); err != nil {
				return nil, false, err
			}
		case '+':
			if plus == len(line) && plus < 2 {
				plus++
			}
		}
		line = append(line, b)
	}
}

func (c *session) send(msg []byte) {
	msg = append(msg, []string{"\r\n", "\r", "\n", ""}[c.eos]...)
	b := c.s.bus
	var deadline time.Time
	c.s.run(func() {
		deadline = time.Now().Add(writeTimeout)
		if c.addr == int(b.Address()) {
			b.Write(msg)
		}
	}, func() bool {
		if b.Pending() == 0 {
			return true
		}
		if time.Now().After(deadline) {
			b.Abort()
			return true
		}
		return false
	})
}

// read passes on what the instrument sends until EOI, or until it falls silent.
func (c *session) read() {
	b := c.s.bus
	tmo := max(time.Duration(c.readTmo)*time.Millisecond, minReadTimeout)
	var (
		data []byte
		end  bool
		n    int
		last time.Time
	)
	c.s.run(func() {
		last = time.Now()
		if c.addr == int(b.Address()) {
			b.StartRead()
		}
	}, func() bool {
		if c.addr != int(b.Address()) {
			return time.Since(last) > tmo // nobody there
		}
		if data, end = b.Received(); end {
			return true
		}
		if len(data) > n {
			n, last = len(data), time.Now()
		}
		if time.Since(last) > tmo {
			b.Abort()
			return true
		}
		return false
	})
	if end && c.eotEnable {
		data = append(data[:len(data):len(data)], byte(c.eotChar))
	}
	c.w.Write(data)
}

func (c *session) command(line string) {
	f := strings.Fields(line)
	if len(f) == 0 {
		return
	}
	reply := func(a any) { fmt.Fprintf(c.w, "%v\r\n", a) }
	number := func(v *int, lo, hi int) {
		if len(f) == 1 {
			reply(*v)
		} else if n, err := strconv.Atoi(f[1]); err == nil && n >= lo && n <= hi {
			*v = n
		}
	}
	flag := func(v *bool) {
		n := 0
		if *v {
			n = 1
		}
		number(&n, 0, 1)
		*v = n == 1
	}
	once := func(op func()) { c.s.run(op, func() bool { return c.s.bus.Pending() == 0 }) }

	switch f[0] {
	case "addr":
		number(&c.addr, 0, 30)
	case "auto":
		flag(&c.auto)
	case "eoi":
		number(&c.eoi, 0, 1) // stored only: the bus model always sends EOI
	case "eos":
		number(&c.eos, 0, 3)
	case "eot_enable":
		flag(&c.eotEnable)
	case "eot_char":
		number(&c.eotChar, 0, 255)
	case "read_tmo_ms":
		number(&c.readTmo, 1, 3000)
	case "read":
		c.read()
	case "clr":
		once(c.s.bus.Clear)
	case "loc":
		once(c.s.bus.GoToLocal)
	case "mode":
		if len(f) == 1 {
			reply(1) // always the controller
		}
	case "savecfg", "ifc":
	case "ver":
		reply(version)
	default:
		reply("Unrecognized command")
	}
}
