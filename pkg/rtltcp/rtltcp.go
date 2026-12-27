// Package rtltcp uses an RTL-SDR radio receiver through rtl_tcp, the program that
// comes with its driver. It can also start that program, or stand in for it.
//
// rtl_tcp first sends a 12-byte header, then samples without end: a byte for I and
// a byte for Q, 127.5 being zero. It takes commands of 5 bytes and answers none.
package rtltcp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// The commands: one byte, then a 32-bit number.
const (
	cmdFrequency  = 0x01
	cmdRate       = 0x02
	cmdManualGain = 0x03
	cmdGain       = 0x04 // in tenths of a dB
	cmdCorrection = 0x05 // in parts per million
	cmdDigitalAGC = 0x08
	cmdBiasTee    = 0x0E
)

const (
	magic        = "RTL0"
	headerBytes  = 12
	dialTimeout  = 5 * time.Second
	readTimeout  = 5 * time.Second
	writeTimeout = 2 * time.Second
)

// Limits of the receiver. Below 28.8 MHz the V4 uses its built-in converter.
const (
	MinHz     = 500_000
	MaxHz     = 1_766_000_000
	MaxGainDB = 49.6
	MaxPPM    = 200
)

var tuners = map[uint32]string{
	1: "E4000", 2: "FC0012", 3: "FC0013", 4: "FC2580", 5: "R820T", 6: "R828D",
}

// Client is a connected receiver. It is not safe for concurrent use.
type Client struct {
	conn  net.Conn
	tuner string
	stop  func() // ends the program, if Start started it
}

// Dial connects to rtl_tcp at address.
func Dial(address string) (*Client, error) {
	conn, err := net.DialTimeout("tcp", address, dialTimeout)
	if err != nil {
		return nil, err
	}
	c, err := newClient(conn)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}

func newClient(conn net.Conn) (*Client, error) {
	var h [headerBytes]byte
	conn.SetReadDeadline(time.Now().Add(readTimeout))
	if _, err := io.ReadFull(conn, h[:]); err != nil {
		return nil, fmt.Errorf("rtl_tcp does not answer; another program may be using it: %w", err)
	}
	if string(h[:4]) != magic {
		return nil, errors.New("this is not rtl_tcp")
	}
	c := &Client{conn: conn, tuner: "unknown tuner", stop: func() {}}
	if name, ok := tuners[binary.BigEndian.Uint32(h[4:])]; ok {
		c.tuner = name
	}
	// The bias tee puts 4.5 V on the connector, which could damage what is there.
	// Nothing in this package switches it on.
	return c, errors.Join(c.send(cmdBiasTee, 0), c.send(cmdDigitalAGC, 0))
}

// Tuner names the receiver's tuner chip. The RTL-SDR Blog V4 has an R828D.
func (c *Client) Tuner() string { return c.tuner }

func (c *Client) send(cmd byte, value uint32) error {
	b := [5]byte{cmd}
	binary.BigEndian.PutUint32(b[1:], value)
	c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	_, err := c.conn.Write(b[:])
	return err
}

func (c *Client) SetFrequency(hz uint32) error { return c.send(cmdFrequency, hz) }
func (c *Client) SetRate(hz int) error         { return c.send(cmdRate, uint32(hz)) }
func (c *Client) SetCorrection(ppm int) error  { return c.send(cmdCorrection, uint32(int32(ppm))) }

// SetGain sets the tuner's gain, or lets it choose with automatic. The driver takes
// the nearest gain that the tuner has.
func (c *Client) SetGain(dB float64, automatic bool) error {
	if automatic {
		return c.send(cmdManualGain, 0)
	}
	return errors.Join(c.send(cmdManualGain, 1), c.send(cmdGain, uint32(dB*10+0.5)))
}

// Read fills b with samples.
func (c *Client) Read(b []byte) error {
	c.conn.SetReadDeadline(time.Now().Add(readTimeout))
	_, err := io.ReadFull(c.conn, b)
	if err != nil {
		return fmt.Errorf("the receiver stopped: %w", err)
	}
	return nil
}

// Close ends the connection.
func (c *Client) Close() error {
	err := c.conn.Close()
	c.stop()
	return err
}
