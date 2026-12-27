#!/bin/sh
# Starts the browser interface. Without PROLOGIX or VISA it also starts the
# emulator, with test signals on its input and a simulated radio receiver on its IF
# output, and stops it again at the end.
set -eu
cd "$(dirname "$0")/.."

if [ -n "${PROLOGIX:-}" ]; then
	exec bin/saweb -listen "$LISTEN" -prologix "$PROLOGIX" -addr "$HPIB" -receiver "${RECEIVER:-}"
elif [ -n "${VISA:-}" ]; then
	exec bin/saweb -listen "$LISTEN" -visa "$VISA" -receiver "${RECEIVER:-}"
fi

port=127.0.0.1:12340
radio=127.0.0.1:12341
bin/gpibserver -addr "$port" -demo -receiver "$radio" ${CAL:+-cal "$CAL"} &
emulator=$!
trap 'kill "$emulator" 2>/dev/null || true' EXIT
trap 'exit 130' INT TERM
echo "Starting the emulator. The page connects by itself after a few seconds."
bin/saweb -listen "$LISTEN" -emulator "$port" -receiver "${RECEIVER:-$radio}"
