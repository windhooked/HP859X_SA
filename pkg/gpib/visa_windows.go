package gpib

import (
	"fmt"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// VISA library calls, from visa.h. NI-VISA installs visa64.dll for every vendor.
var (
	visaDLL            = syscall.NewLazyDLL(visaLibrary())
	viOpenDefaultRM    = visaDLL.NewProc("viOpenDefaultRM")
	viOpen             = visaDLL.NewProc("viOpen")
	viClose            = visaDLL.NewProc("viClose")
	viSetAttribute     = visaDLL.NewProc("viSetAttribute")
	viWrite            = visaDLL.NewProc("viWrite")
	viRead             = visaDLL.NewProc("viRead")
	viClear            = visaDLL.NewProc("viClear")
	viGpibSendIFC      = visaDLL.NewProc("viGpibSendIFC")
	viGpibControlREN   = visaDLL.NewProc("viGpibControlREN")
	errVisaUnavailable = "the VISA library is not installed (NI-488.2 or NI-VISA)"
)

const (
	viSuccessMaxCnt   = 0x3FFF0006 // the buffer is full and more follows
	viErrorTimeout    = 0xBFFF0015
	viAttrTimeout     = 0x3FFF001A
	viAttrTermcharEn  = 0x3FFF0038
	viGpibRENGoLocal  = 6 // address_gtl: this device only
	visaOpenTimeoutMs = 5000
)

func visaLibrary() string {
	if unsafe.Sizeof(uintptr(0)) == 8 {
		return "visa64.dll"
	}
	return "visa32.dll"
}

type visa struct {
	manager, device uint32
	timeout         time.Duration
}

func visaError(what string, status uintptr) error {
	switch code := uint32(status); {
	case int32(code) >= 0:
		return nil
	case code == viErrorTimeout:
		return ErrTimeout
	default:
		return fmt.Errorf("%s: VISA error %#x", what, code)
	}
}

// OpenVISA connects to an instrument by its VISA resource name, such as
// GPIB0::7::INSTR.
func OpenVISA(resource string) (Conn, error) {
	if err := visaDLL.Load(); err != nil {
		return nil, fmt.Errorf("%s: %w", errVisaUnavailable, err)
	}
	v := &visa{}
	r, _, _ := viOpenDefaultRM.Call(uintptr(unsafe.Pointer(&v.manager)))
	if err := visaError("starting VISA", r); err != nil {
		return nil, err
	}
	// The NI GPIB-USB-HS does not take control of the bus by itself, and then
	// every address fails. An interface clear makes it the controller.
	board, _, _ := strings.Cut(resource, "::")
	if bus, err := v.open(board + "::INTFC"); err == nil {
		viGpibSendIFC.Call(uintptr(bus))
		viClose.Call(uintptr(bus))
	}
	device, err := v.open(resource)
	if err != nil {
		viClose.Call(uintptr(v.manager))
		return nil, err
	}
	v.device = device
	viSetAttribute.Call(uintptr(device), viAttrTermcharEn, 0) // a message ends with EOI
	return v, nil
}

func (v *visa) open(name string) (uint32, error) {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return 0, err
	}
	var session uint32
	r, _, _ := viOpen.Call(uintptr(v.manager), uintptr(unsafe.Pointer(p)), 0, visaOpenTimeoutMs,
		uintptr(unsafe.Pointer(&session)))
	return session, visaError("opening "+name, r)
}

func (v *visa) setTimeout(d time.Duration) {
	if d != v.timeout {
		viSetAttribute.Call(uintptr(v.device), viAttrTimeout, uintptr(d.Milliseconds()))
		v.timeout = d
	}
}

func (v *visa) Write(msg string, timeout time.Duration) error {
	if msg == "" {
		return nil
	}
	v.setTimeout(timeout)
	b := []byte(msg)
	var n uint32
	r, _, _ := viWrite.Call(uintptr(v.device), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)),
		uintptr(unsafe.Pointer(&n)))
	return visaError("sending", r)
}

func (v *visa) Read(timeout time.Duration) ([]byte, error) {
	v.setTimeout(timeout)
	var msg []byte
	buf := make([]byte, 16384)
	for {
		var n uint32
		r, _, _ := viRead.Call(uintptr(v.device), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)),
			uintptr(unsafe.Pointer(&n)))
		msg = append(msg, buf[:n]...)
		if err := visaError("reading", r); err != nil {
			return nil, err
		}
		if uint32(r) != viSuccessMaxCnt {
			return msg, nil
		}
	}
}

func (v *visa) Clear() error {
	r, _, _ := viClear.Call(uintptr(v.device))
	return visaError("clearing", r)
}

func (v *visa) Local() error {
	r, _, _ := viGpibControlREN.Call(uintptr(v.device), viGpibRENGoLocal)
	return visaError("returning to local", r)
}

func (v *visa) Close() error {
	viClose.Call(uintptr(v.device))
	r, _, _ := viClose.Call(uintptr(v.manager))
	return visaError("closing", r)
}
