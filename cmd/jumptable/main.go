// Command jumptable lists the firmware's jump table at ROM 0xC4: 1128 slots of
// six bytes, each a JMP to a routine or the address of a data table. Compiled code
// calls most routines through it. For the commands of the remote interface see
// cmd/cmdref.
package main

import (
	"encoding/binary"
	"fmt"
	"os"

	"github.com/windhooked/HP859X_SA/pkg/emu/romloader"
)

const (
	tableStart = 0x00C4
	tableEnd   = 0x1B34
	jmp        = 0x4EF9 // JMP absolute long
)

func main() {
	rom, err := romloader.LoadDir(romloader.DefaultDir())
	if err != nil {
		fmt.Fprintln(os.Stderr, "jumptable:", err)
		os.Exit(1)
	}
	for at := tableStart; at+6 <= tableEnd; at += 6 {
		if binary.BigEndian.Uint16(rom[at:]) == jmp {
			fmt.Printf("%04X -> %06X\n", at, binary.BigEndian.Uint32(rom[at+2:]))
		}
	}
}
