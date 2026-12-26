package machine_test

import (
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/machine"
)

// TestForceOperatingTickRunsAndExits verifies the basic ForceOperatingTick
// contract: PC starts at OperatingTickEntry, the function executes, and
// control eventually leaves the entry block (we don't pin where; the
// function uses the stack-rts dispatch trick to jump to whatever handler
// is in bf0a, so "PC moved" is the right invariant).
func TestForceOperatingTickRunsAndExits(t *testing.T) {
	m := newMachine(t)
	m.CPU.Reset()
	m.BootToOperating(30_000_000)

	endPC := m.ForceOperatingTick(500_000)
	if endPC == machine.OperatingTickEntry {
		t.Errorf("ForceOperatingTick: PC still at entry %#06x after 500K cycles — function did not execute",
			endPC)
	}
}
