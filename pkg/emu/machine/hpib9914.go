package machine

// ServiceHPIB delivers IRQ4 while the HP-IB chip asserts its interrupt.
func (m *Machine) ServiceHPIB() {
	for i := 0; i < 8 && m.MMIO.HPIBChip.IRQ(); i++ {
		m.CPU.SetIRQ(4)
		m.CPU.Run(bootIRQServiceCost)
		m.CPU.SetIRQ(0)
	}
}

// RunHPIB advances the instrument for up to maxCycles with the timer, sweep and
// HP-IB chip live, stopping early once done returns true.
func (m *Machine) RunHPIB(maxCycles int, done func() bool) bool {
	for end := m.CPU.Cycles() + uint64(maxCycles); m.CPU.Cycles() < end; {
		m.CPU.Run(bootChunkCycles)
		m.pumpTimer()
		m.ServiceHPIB()
		m.DriveOneSweepChunk()
		if done != nil && done() {
			return true
		}
	}
	return false
}

// HPIBWrite sends a program message as a bus controller would. It returns true
// once the instrument has accepted every byte.
func (m *Machine) HPIBWrite(msg string, maxCycles int) bool {
	c := m.MMIO.HPIBChip
	c.Write([]byte(msg))
	return m.RunHPIB(maxCycles, func() bool { return c.Pending() == 0 })
}

// HPIBLocal returns the instrument to front-panel control, which any HP-IB
// message takes away.
func (m *Machine) HPIBLocal(maxCycles int) bool {
	c := m.MMIO.HPIBChip
	c.GoToLocal()
	return m.RunHPIB(maxCycles, func() bool { return c.Pending() == 0 && !c.IRQ() })
}

// HPIBQuery sends a query, addresses the instrument to talk, and returns its
// reply. ok is true when the instrument ended the reply with EOI.
func (m *Machine) HPIBQuery(query string, maxCycles int) (reply []byte, ok bool) {
	if !m.HPIBWrite(query, maxCycles) {
		return nil, false
	}
	c := m.MMIO.HPIBChip
	c.StartRead()
	m.RunHPIB(maxCycles, func() bool { _, done := c.Received(); return done })
	return c.Received()
}
