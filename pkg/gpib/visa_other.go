//go:build !windows

package gpib

import "errors"

// OpenVISA is available on Windows only.
func OpenVISA(resource string) (Conn, error) {
	return nil, errors.New("VISA adapters are supported on Windows only; use a Prologix or AR488 adapter here")
}
