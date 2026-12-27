// Command saweb serves a browser interface for an HP/Agilent 859x spectrum
// analyzer, or for the emulator in this repository.
//
//	saweb -emulator 127.0.0.1:1234        # an emulator started by gpibserver
//	saweb -prologix COM5                  # Prologix or AR488, USB
//	saweb -prologix 192.168.1.50          # Prologix, Ethernet
//	saweb -visa GPIB0::7::INSTR           # NI adapter, on Windows
//
// Add -receiver usb to use an RTL-SDR radio receiver on this computer as well, or
// -receiver 192.168.1.51:1234 for one that rtl_tcp serves elsewhere.
//
// It sends the instrument only the commands listed in pkg/analyzer/commands.go,
// which cannot touch its calibration.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/gpib"
	"github.com/windhooked/HP859X_SA/pkg/rtltcp"
	"github.com/windhooked/HP859X_SA/pkg/saweb"
	"github.com/windhooked/HP859X_SA/ui"
)

const (
	realAddress     = 7
	emulatorAddress = 18
	// realMinAttenDB keeps the input mixer behind at least one attenuator step.
	realMinAttenDB = 10
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8593", "address to serve on; :8593 lets other computers in")
	emulator := flag.String("emulator", "", "connect to the emulator at this address")
	prologix := flag.String("prologix", "", "connect through a Prologix or AR488: serial port or network address")
	visa := flag.String("visa", "", "connect through VISA (Windows): resource name")
	address := flag.Int("addr", realAddress, "the analyzer's HP-IB address, with -prologix")
	receiver := flag.String("receiver", "", "use an RTL-SDR: usb for one on this computer, or the address of rtl_tcp")
	data := flag.String("data", "sadata", "directory for recordings and saved items")
	flag.Parse()

	cfg := saweb.Config{DataDir: *data, MinAttenDB: realMinAttenDB}
	chosen := 0
	if *emulator != "" {
		chosen++
		cfg.Link, cfg.Emulator, cfg.MinAttenDB = "Emulator at "+*emulator, true, 0
		cfg.Dial = func() (gpib.Conn, error) { return gpib.OpenPrologix(*emulator, emulatorAddress) }
	}
	if *prologix != "" {
		chosen++
		cfg.Link = fmt.Sprintf("Prologix at %s, HP-IB address %d", *prologix, *address)
		cfg.Dial = func() (gpib.Conn, error) { return gpib.OpenPrologix(*prologix, *address) }
	}
	if *visa != "" {
		chosen++
		cfg.Link = "VISA " + *visa
		cfg.Dial = func() (gpib.Conn, error) { return gpib.OpenVISA(*visa) }
	}
	if chosen != 1 {
		log.Fatal("give one of -emulator, -prologix and -visa; see -help")
	}
	switch *receiver {
	case "":
	case "usb":
		cfg.ReceiverLink = "RTL-SDR on USB"
		cfg.Receiver = func() (*rtltcp.Client, error) { return rtltcp.Start("rtl_tcp") }
	default:
		cfg.ReceiverLink = "RTL-SDR at " + *receiver
		cfg.Receiver = func() (*rtltcp.Client, error) { return rtltcp.Dial(*receiver) }
	}

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	engine := saweb.NewEngine(cfg)
	server := &http.Server{
		Handler:           saweb.Handler(engine, ui.Files()),
		ReadHeaderTimeout: 10 * time.Second,
		// Event streams end with the program.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	go func() {
		if err := server.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	log.Printf("%s; open http://%s", cfg.Link, ln.Addr())
	if host, _, _ := net.SplitHostPort(ln.Addr().String()); !net.ParseIP(host).IsLoopback() {
		log.Print("anyone on this network can now operate the analyzer")
	}
	engine.Run(ctx) // gives the analyzer back to its front panel at the end
	shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	server.Shutdown(shutdown)
}
