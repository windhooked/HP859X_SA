package rtltcp

import (
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"
)

// Settings are what a client asked for.
type Settings struct {
	FrequencyHz uint32
	RateHz      int
	GainDB      float64
	ManualGain  bool
	PPM         int
	BiasTee     bool
}

// Source makes the samples of a simulated receiver.
type Source interface {
	// Samples fills iq with the next pairs of I and Q.
	Samples(iq []byte, s Settings)
}

// Server is a simulated receiver that programs for rtl_tcp can use.
type Server struct {
	listener net.Listener
	source   Source

	mu   sync.Mutex
	set  Settings
	conn net.Conn
}

const (
	r828d       = 6
	gainSteps   = 29
	pace        = 20 * time.Millisecond
	mostBehind  = 500 * time.Millisecond
	defaultRate = 2_048_000
	defaultHz   = 100_000_000
)

// Listen starts a simulated receiver at address.
func Listen(address string, source Source) (*Server, error) {
	l, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	s := &Server{listener: l, source: source}
	go s.accept()
	return s, nil
}

func (s *Server) Addr() string { return s.listener.Addr().String() }

// Settings returns the present settings.
func (s *Server) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set
}

// Close stops the receiver.
func (s *Server) Close() error {
	err := s.listener.Close()
	s.Hangup()
	return err
}

// Hangup ends the connection to the client, as unplugging the receiver would.
func (s *Server) Hangup() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		s.conn.Close()
	}
}

// accept serves one client after another, as rtl_tcp does.
func (s *Server) accept() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conn, s.set = conn, Settings{FrequencyHz: defaultHz, RateHz: defaultRate}
		s.mu.Unlock()
		go s.obey(conn)
		s.send(conn)
		conn.Close()
	}
}

func (s *Server) obey(conn net.Conn) {
	defer conn.Close()
	var b [5]byte
	for {
		if _, err := io.ReadFull(conn, b[:]); err != nil {
			return
		}
		v := binary.BigEndian.Uint32(b[1:])
		s.mu.Lock()
		switch b[0] {
		case cmdFrequency:
			s.set.FrequencyHz = v
		case cmdRate:
			s.set.RateHz = int(v)
		case cmdManualGain:
			s.set.ManualGain = v != 0
		case cmdGain:
			s.set.GainDB = float64(v) / 10
		case cmdCorrection:
			s.set.PPM = int(int32(v))
		case cmdBiasTee:
			s.set.BiasTee = v != 0
		}
		s.mu.Unlock()
	}
}

// send supplies samples at the rate that was asked for.
func (s *Server) send(conn net.Conn) {
	h := binary.BigEndian.AppendUint32([]byte(magic), r828d)
	if _, err := conn.Write(binary.BigEndian.AppendUint32(h, gainSteps)); err != nil {
		return
	}
	var iq []byte
	next := time.Now()
	for {
		set := s.Settings()
		n := 2 * int(int64(set.RateHz)*int64(pace)/int64(time.Second))
		if cap(iq) < n {
			iq = make([]byte, n)
		}
		s.source.Samples(iq[:n], set)
		conn.SetWriteDeadline(time.Now().Add(writeTimeout))
		if _, err := conn.Write(iq[:n]); err != nil {
			return
		}
		if next = next.Add(pace); time.Since(next) > mostBehind {
			next = time.Now()
		}
		time.Sleep(time.Until(next))
	}
}
