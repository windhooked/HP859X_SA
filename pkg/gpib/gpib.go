// Package gpib connects to one instrument on an HP-IB (GPIB) bus, through a
// Prologix or AR488 adapter or through a VISA library.
package gpib

import (
	"errors"
	"time"
)

// Conn is a connection to one instrument.
type Conn interface {
	// Write sends a message. timeout covers an instrument that holds the bus
	// because it is still busy.
	Write(msg string, timeout time.Duration) error
	// Read returns the instrument's next message, up to its end (EOI).
	Read(timeout time.Duration) ([]byte, error)
	// Clear sends a device clear, which abandons what the instrument is doing on
	// the bus.
	Clear() error
	// Local gives control back to the front panel.
	Local() error
	Close() error
}

// ErrTimeout is returned when the instrument does not answer in time.
var ErrTimeout = errors.New("no answer: check the address, the cable and the power")
