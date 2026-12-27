package machine

// Working translates an address in firmware 980615's working copy of the
// calibration data to the firmware that is running.
func (m *Machine) Working(addr uint32) uint32 { return m.fw.working(addr) }
