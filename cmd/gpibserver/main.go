// Command gpibserver runs the emulator without a window and serves its HP-IB
// connector on a TCP port, as a Prologix GPIB-ETHERNET adapter would. Programs
// that control the real instrument through such an adapter work unchanged:
//
//	go run ./cmd/gpibserver                       # 127.0.0.1:1234
//	python3 pkg/859x/trace859x.py --emulator 127.0.0.1:1234
//
// The instrument is at address 18. `make gui GPIB=127.0.0.1:1234` serves the
// instrument in the window the same way.
package main

import (
	"flag"
	"log"
	"os"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/machine"
	"github.com/windhooked/HP859X_SA/pkg/emu/prologix"
	"github.com/windhooked/HP859X_SA/pkg/emu/radio"
	"github.com/windhooked/HP859X_SA/pkg/emu/romloader"
	"github.com/windhooked/HP859X_SA/pkg/rtltcp"
)

const (
	bootCycles = 100_000_000
	cpuHz      = 16_000_000
	slice      = 10 * time.Millisecond
)

func main() {
	addr := flag.String("addr", "127.0.0.1:1234", "listen address")
	calPath := flag.String("cal", "", "load calibration data from this CAL DUMP capture")
	demo := flag.Bool("demo", false, "put changing test signals on the input")
	comb := flag.Bool("comb", false, "connect the input to COMB OUT, for CAL YTF, instead of CAL OUT")
	receiver := flag.String("receiver", "", "serve a simulated RTL-SDR receiver on AUX IF OUTPUT at this address, as rtl_tcp")
	romDir := flag.String("rom", romloader.DefaultDir(), "ROM directory")
	flag.Parse()

	rom, err := romloader.LoadDir(*romDir)
	if err != nil {
		log.Fatal(err)
	}
	m, err := machine.New8593A(rom)
	if err != nil {
		log.Fatal(err)
	}
	m.CPU.Reset()
	m.BootToOperatingWithSweep(bootCycles)
	if *calPath != "" {
		dump, err := os.ReadFile(*calPath)
		if err != nil {
			log.Fatal(err)
		}
		if err := m.LoadCalDump(string(dump)); err != nil {
			log.Fatalf("%s: %v", *calPath, err)
		}
	}
	m.MMIO.ConnectComb(*comb)
	srv, err := prologix.Listen(*addr, m.MMIO.HPIBChip)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening on %s (Prologix commands), address %d", srv.Addr(), machine.DefaultHPIBAddress)

	rx := radio.New()
	if *receiver != "" {
		sim, err := rtltcp.Listen(*receiver, rx)
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("simulated receiver on %s (rtl_tcp)", sim.Addr())
	}

	// Keep real time while idle, and run flat out while the bus is busy.
	began := time.Now()
	for {
		start := time.Now()
		var onAir []radio.Transmission
		if *demo {
			onAir = demoTransmissions(start.Sub(began))
			signals := make([]analog.Signal, len(onAir))
			for i, x := range onAir {
				signals[i] = x.Signal
			}
			m.MMIO.Sweep.Spectrum.Signals = signals
		}
		busy := false
		m.RunHPIB(int(cpuHz*slice/time.Second), func() bool {
			busy = srv.Poll() || busy
			return false
		})
		rx.Update(m.MMIO.IFOutput(), onAir)
		if !busy {
			time.Sleep(slice - time.Since(start))
		}
	}
}
