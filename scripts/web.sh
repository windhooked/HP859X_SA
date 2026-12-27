#!/bin/sh
# Starts the browser interface. Without PROLOGIX or VISA it also starts the
# emulator, with test signals on its input, and stops it again at the end.
set -eu
cd "$(dirname "$0")/.."

if [ -n "${PROLOGIX:-}" ]; then
	exec bin/saweb -listen "$LISTEN" -prologix "$PROLOGIX" -addr "$HPIB"
elif [ -n "${VISA:-}" ]; then
	exec bin/saweb -listen "$LISTEN" -visa "$VISA"
fi

port=127.0.0.1:12340
bin/gpibserver -addr "$port" -demo ${CAL:+-cal "$CAL"} &
emulator=$!
trap 'kill "$emulator" 2>/dev/null || true' EXIT
trap 'exit 130' INT TERM
echo "Starting the emulator. The page connects by itself after a few seconds."
bin/saweb -listen "$LISTEN" -emulator "$port"
