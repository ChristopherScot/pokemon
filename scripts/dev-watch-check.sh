#!/usr/bin/env bash
# Check that both development servers restart after a client rebuild.
#
#   scripts/dev-watch-check.sh                  both front ends
#   scripts/dev-watch-check.sh pokedex-htmx     just htmx
#
# Run make deps in each front end first. The check starts npm run dev
# and npm run dev:fast in turn, runs make client and looks for a new
# process start time in /metrics. It needs no running API.
#
# Set DEV_WATCH_PORT to use a port other than 19101. DEV_WATCH_TIMEOUT
# sets how long to wait for Vite's first build message or a new server
# start time (default 60 seconds).
# CI skips this check. Run it after changing Vite or either dev script.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
port=${DEV_WATCH_PORT:-19101}
timeout=${DEV_WATCH_TIMEOUT:-60}
services=${*:-pokedex-web pokedex-htmx}
logs=$(mktemp -d)
pid=""
failed=""
passed=""

stop() {
	if [ -n "$pid" ]; then
		kill -TERM -- "-$pid" 2>/dev/null || true
		wait "$pid" 2>/dev/null || true
		pid=""
	fi
}

cleanup() {
	stop
	if [ -n "$passed" ]; then
		rm -rf "$logs"
	else
		echo "logs kept in $logs" >&2
	fi
}
trap cleanup EXIT

# Stop on setup errors that would affect the next case too. Print
# the last 20 log lines when the caller supplies a log file.
fail() {
	echo "FAIL  $1"
	if [ -n "${2:-}" ] && [ -f "$2" ]; then
		echo "--- last lines of $2"
		tail -n 20 "$2"
	fi
	exit 1
}

# Read the server's start time from prom-client. No output means
# the metric is unavailable.
started() {
	curl -fsS --max-time 2 "http://127.0.0.1:$port/metrics" 2>/dev/null |
		awk '$1 == "process_start_time_seconds" { print $2 }' || true
}

# Wait for a new start time and check it again two seconds later
# in case the watcher is still restarting the server.
settled_start_other_than() {
	local old=$1 now deadline=$((SECONDS + timeout))
	while [ "$SECONDS" -lt "$deadline" ]; do
		now=$(started)
		if [ -n "$now" ] && [ "$now" != "$old" ]; then
			sleep 2
			if [ "$(started)" = "$now" ]; then
				echo "$now"
				return
			fi
		fi
		sleep 1
	done
	return 1
}

# Check for a listener even if it doesn't serve HTTP.
port_taken() {
	(exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null
}

# Give the previous server ten seconds to release the port. A stale
# server could answer the next check in place of the new one.
wait_port_free() {
	local deadline=$((SECONDS + 10))
	while port_taken; do
		[ "$SECONDS" -lt "$deadline" ] || return 1
		sleep 1
	done
}

# Wait for pattern $2 in log file $1.
logged() {
	local deadline=$((SECONDS + timeout))
	until grep -q "$2" "$1"; do
		[ "$SECONDS" -lt "$deadline" ] || return 1
		sleep 1
	done
}

check() {
	local svc=$1 script=$2 log first
	log="$logs/$svc-${script/:/-}.log"
	cd "$root/services/$svc"

	# Build the browser assets for pokedex-web and give node --watch
	# a server bundle to start with. --no keeps npm from prompting to
	# install Vite if the local dependencies are missing.
	npm run --if-present build:client >"$log.setup" 2>&1 ||
		fail "$svc: npm run build:client (has \`make deps\` run here?)" "$log.setup"
	npm exec --no -- vite build >>"$log.setup" 2>&1 ||
		fail "$svc: vite build (has \`make deps\` run here?)" "$log.setup"

	wait_port_free ||
		fail "something already answers on :$port (lsof -nP -iTCP:$port -sTCP:LISTEN shows it); stop it, or set DEV_WATCH_PORT"

	# Start a separate process group so stop can signal the watcher
	# and the server together.
	set -m
	PORT=$port npm run "$script" >"$log" 2>&1 </dev/null &
	pid=$!
	set +m
	# A hard kill can leave the group running. Print its ID for cleanup.
	echo "      $svc: npm run $script is process group $pid (if left running: kill -- -$pid)"

	# Vite's first build can restart Node. Wait for that restart before
	# measuring the effect of make client.
	if [ "$script" = dev ] && ! logged "$log" "built in"; then
		echo "FAIL  $svc: npm run $script never finished its first build (log: $log)"
		failed=1
		stop
		return
	fi
	if ! first=$(settled_start_other_than ""); then
		echo "FAIL  $svc: npm run $script did not answer on :$port within ${timeout}s (log: $log)"
		failed=1
		stop
		return
	fi
	make --no-print-directory client >"$log.client" 2>&1 ||
		fail "$svc: make client" "$log.client"
	if settled_start_other_than "$first" >/dev/null; then
		echo "ok    $svc: npm run $script restarted on the rebuilt client"
	else
		echo "FAIL  $svc: npm run $script did not restart within ${timeout}s of make client (log: $log)"
		failed=1
	fi
	stop
}

for svc in $services; do
	for script in dev dev:fast; do
		check "$svc" "$script"
	done
done

if [ -n "$failed" ]; then
	exit 1
fi
passed=1
echo "PASS"
