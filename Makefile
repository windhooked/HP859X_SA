# HP859X_SA: build, run and test targets. `make help` lists them.
#
# Tool binaries go in bin/ (git-ignored). Never run `go build ./cmd/x` from the
# repo root: that drops a stray binary there.

BIN     := bin
# macOS needs this to find the Unicorn library. Linux ignores it.
DYLD    := DYLD_FALLBACK_LIBRARY_PATH=/usr/local/lib
MACHINE := ./pkg/emu/machine
GODIRS  := cmd internal pkg ui/embed.go
# The machine tests are left out here because scripts/test-machine.sh runs them.
UNITS   := go list ./... | grep -v '/pkg/emu/machine$$'

# Override on the command line, e.g. `make render OUT=screens/now.png`. ROM_DIR=<dir>
# runs another firmware version, see README.md.
SHARDS  ?= 4
CAL     ?=
GPIB    ?=
PROLOGIX ?=
VISA    ?=
RECEIVER ?=
HPIB    ?= 7
LISTEN  ?= 127.0.0.1:8593
OUT     ?= screens/frame.png
CYCLES  ?= 100000000
ADDR    ?= :3333
ROM     ?= $(BIN)/rom_gold.bin
ROM_ASM ?= docs/rom.asm

.DEFAULT_GOAL := all
.PHONY: all help build tools ui-build dist gui web trace render gdb rom \
        test test-units test-machine test-bench test-ui test-short test-fast test-one \
        fmt vet check cmdref golden rom-asm clean

all: build tools ## Build everything (the default)

help: ## List the targets
	@awk -F':.*## ' '/^## /{printf "\n%s\n", substr($$0,4)} \
		/^[a-z-]+:.*## /{printf "  %-13s %s\n", $$1, $$2}' $(firstword $(MAKEFILE_LIST))

## Build

build: ## Compile all packages, keeping no binaries
	go build ./...

tools: ## Compile every cmd/<name> into bin/
	@mkdir -p $(BIN)
	go build -o $(BIN)/ ./cmd/...
	@echo "built $$(ls -d cmd/*/ | wc -l | tr -d ' ') tools into $(BIN)/"

ui-build: ## Build the browser interface that saweb contains (needs Bun)
	cd ui && bun install --frozen-lockfile && bun run build && touch build/.gitkeep

# saweb needs no C compiler, so any computer can build it for the others.
dist: ui-build ## saweb for Windows, Linux and the Raspberry Pi, in bin/
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o $(BIN)/saweb.exe ./cmd/saweb
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o $(BIN)/saweb-linux ./cmd/saweb
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o $(BIN)/saweb-pi ./cmd/saweb

## Run

gui: ## Open the live instrument (CAL=<CAL DUMP file>, GPIB=127.0.0.1:1234)
	go run ./cmd/gui $(if $(CAL),-cal "$(CAL)") $(if $(GPIB),-gpib "$(GPIB)")

web: ui-build ## Browser interface (PROLOGIX=COM5, VISA=GPIB0::7::INSTR, or the emulator; CAL=, RECEIVER=usb)
	@mkdir -p $(BIN)
	go build -o $(BIN)/ ./cmd/saweb ./cmd/gpibserver
	PROLOGIX="$(PROLOGIX)" VISA="$(VISA)" RECEIVER="$(RECEIVER)" HPIB="$(HPIB)" LISTEN="$(LISTEN)" CAL="$(CAL)" scripts/web.sh

trace: ## Save the emulator's trace in traces/ (GPIB=127.0.0.1:1234 for a running one)
	python3 pkg/859x/trace859x.py --emulator $(GPIB)

render: ## Boot and save the screen as a PNG (OUT=, CYCLES=)
	go run ./cmd/renderframe $(CYCLES) "$(OUT)"

gdb: ## Boot to the operating loop, then serve GDB (ADDR=:3333)
	go run ./cmd/gdbserver -operating -addr "$(ADDR)"

rom: ## Write the 1 MB ROM image (ROM=bin/rom_gold.bin)
	@mkdir -p "$(dir $(ROM))"
	go run ./cmd/dumprom "$(ROM)"

## Test

test: test-units test-machine test-bench test-ui ## Run every test (SHARDS=4 processes for the machine)

test-units: ## Run every package except the machine
	$(DYLD) go test $$($(UNITS))

test-machine: ## Run only the machine tests
	scripts/test-machine.sh $(SHARDS)

test-bench: ## Test the Python tool for the real instrument
	python3 -m unittest discover -s pkg/859x

test-ui: ## Type-check the browser interface and test its calculations (needs Bun)
	@if command -v bun >/dev/null; then \
		cd ui && bun install --frozen-lockfile && bun run check && bun test; \
	else echo "SKIPPED the interface tests: Bun is not installed"; fi

test-short: test-units test-bench test-ui ## Run every package, skipping the long boots
	scripts/test-machine.sh $(SHARDS) -test.short

test-fast: ## Like test-short, for a computer without the Unicorn library
	go test $$($(UNITS) | grep -vE '/internal/emutest$$|/cpu/unicorn$$')
	scripts/test-machine.sh $(SHARDS) -test.short

test-one: ## Run one machine test with its log (TEST=TestNaturalTracePaints)
	@test -n "$(TEST)" || { echo "usage: make test-one TEST=<name>"; exit 2; }
	go test -count=1 -v -run '^$(TEST)$$' $(MACHINE)

## Check

fmt: ## Format the Go code
	gofmt -w $(GODIRS)

vet: ## Run go vet
	go vet ./...

check: ## Formatting, vet, build and short tests: run before a commit
	@bad=$$(gofmt -l $(GODIRS)); test -z "$$bad" || { echo "not formatted, run 'make fmt':"; echo "$$bad"; exit 1; }
	$(MAKE) vet build test-short

## Regenerate committed files (look at the diff before you commit)

cmdref: ## docs/COMMAND_REFERENCE.md and .json, from the ROM
	go run ./cmd/cmdref

golden: ## The boot screen reference picture
	UPDATE_GOLDEN=1 go test -count=1 -run '^TestMachineBootScreen$$' $(MACHINE)

# Known fault: rizin 0.8 drops the top byte of 32-bit immediates (0x2d40fffc is
# printed as 0x40fffc). Compare the result with git before you keep it.
rom-asm: rom ## The ROM disassembly, docs/rom.asm (needs rizin; ROM_ASM=)
	@command -v rizin >/dev/null || { echo "rizin not found: brew install rizin"; exit 1; }
	rizin -a m68k -b 32 -e cfg.bigendian=true -B 0 -i scripts/rom_analyze.rz -q \
		-c 'e scr.color=0; e asm.bytes=true; pD 0x100000 @ 0' "$(ROM)" > "$(BIN)/rom.asm"
	mv "$(BIN)/rom.asm" "$(ROM_ASM)"

## Clean

clean: ## Delete bin/
	rm -rf $(BIN)
