#!/bin/sh
# Run the pkg/emu/machine tests in parallel processes.
#
# The Musashi CPU core keeps its state in C globals, so two machines cannot run
# in one process and t.Parallel() is not an option. This builds the test binary
# once and splits the tests over SHARDS processes instead. Full logs stay in
# bin/test/machine.<n>.log until the next run.
#
# Usage: scripts/test-machine.sh [shards] [extra test flags, e.g. -test.short]
set -eu

shards=${1:-4}
[ $# -gt 0 ] && shift

cd "$(dirname "$0")/.."
out=$(pwd)/bin/test
mkdir -p "$out"

go test -c -o "$out/machine.test" ./pkg/emu/machine
cd pkg/emu/machine
"$out/machine.test" -test.list . >"$out/list"
total=$(wc -l <"$out/list" | tr -d ' ')
[ "$total" -gt 0 ] || { echo "no tests found in pkg/emu/machine" >&2; exit 1; }
[ "$shards" -le "$total" ] || shards=$total

pids=
trap 'kill $pids 2>/dev/null; exit 130' INT TERM
logs=
i=0
while [ "$i" -lt "$shards" ]; do
	names=$(awk -v n="$shards" -v i="$i" 'NR % n == i' "$out/list" | paste -sd'|' -)
	log=$out/machine.$i.log
	"$out/machine.test" -test.timeout 30m -test.v -test.run "^($names)\$" "$@" >"$log" 2>&1 &
	pids="$pids $!"
	logs="$logs machine.$i.log"
	i=$((i + 1))
done

status=0
for p in $pids; do
	wait "$p" || status=1
done

cd "$out"
# $logs is a list of plain file names: split it on purpose.
count() { cat $logs | grep -c "^--- $1" || true; }
if [ "$status" -ne 0 ]; then
	# Print only what the failing tests wrote, and whatever followed a crash.
	for log in $logs; do
		awk '/^=== RUN +[^\/]*$/ { buf = "" }
			{ buf = buf $0 "\n" }
			/^--- (PASS|SKIP)/ || /^(PASS|FAIL)$/ { buf = "" }
			/^--- FAIL/ { printf "%s", buf; buf = "" }
			END { printf "%s", buf }' "$log"
	done
fi
passed=$(count PASS) failed=$(count FAIL) skipped=$(count SKIP)
echo "machine tests: $passed passed, $failed failed, $skipped skipped, of $total (logs in bin/test/)"
if [ $((passed + failed + skipped)) -ne "$total" ]; then
	echo "some tests did not report a result" >&2
	status=1
fi
exit "$status"
