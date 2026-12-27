// Package hd63484 models the Hitachi HD63484 Advanced CRT Controller (ACRTC),
// the video chip on the HP 8593's A16 board (chip U301, marked 1820-6351 /
// IC63484-8S). The HD63484 is a 68000-family CMOS controller that sits between
// the host CPU and external video RAM, accepting a command stream via two
// memory-mapped ports and rendering pixels into the framebuffer.
//
// Architecture
//
//	┌────────┐   addr (0x5FC)    ┌────────────┐   addr+data   ┌──────────┐
//	│  CPU   │ ────────────────▶ │  ACRTC     │ ────────────▶ │ VRAM     │
//	│  68K   │ ◀──── status ──── │  HD63484   │               │ (64 KB)  │
//	│        │ ────data (0x5FE)─▶│  + FIFO    │               │          │
//	└────────┘                   │  + regs    │               └────┬─────┘
//	                             │  + pattern │                    │
//	                             └────────────┘                    ▼
//	                                                          [video out]
//
// Host interface (3 byte-wide MMIO registers in the 8593's case at 0xFFF5FC/D/E):
//   - 0x5FC: Address register. 0 selects the command FIFO, anything else a
//     control register.
//   - 0x5FD: Status register (R only); see the Status constants in chip.go.
//   - 0x5FE: Data register (R/W): the command FIFO while the address register
//     is 0, otherwise the control register it selects. Reads take the read FIFO.
//
// The package is organised as the chip is: parser.go frames commands, draw.go is
// the drawing processor, area_ops.go clears blocks, acrtc.go holds the frame
// buffer and its addressing, scanout.go is the display processor, registers.go
// the drawing parameter registers and strict.go the control registers.
//
// References:
//   - docs/HD63484_DRAWING_COMMANDS.md — the drawing-command stream as the
//     8593 firmware emits it and as this package decodes it (opcode table,
//     attribute bits, frame composition, and the decoded hp-logo routine).
//   - Hitachi HD63484 ACRTC User's Manual (1985), U75 — the primary
//     register-map / command-format reference. URL in docs/research.md.
//   - MAME hd63484.cpp, by Angelo Salese and Sandro Ronco. The addressing,
//     block clear and control registers are ported from it, under the BSD
//     3-Clause license in NOTICE.md at the top of the repository.
//   - Empirical RE of the 8593's data-port stream — see cmd/displayprobe
//     and pkg/emu/device/hd63484/*_test.go.
//
// Public API: the Chip type wraps all state and exposes Read / Write
// methods on the three MMIO offsets, plus RenderFrame() for headless
// inspection. The pkg/emu/device/SCIDisplay type now delegates to Chip
// internally; existing client code (HP8593AMMIO, tests) is unaffected.
package hd63484
