#!/usr/bin/env bash
# Run make deps in each front end first. Pass pokedex-htmx or pokedex-web
# to check just one. CI skips this check, so run it after changing Vite,
# dev or dev:fast.
#
# A new process_start_time_seconds after make client confirms a restart.
# No API needed. DEV_WATCH_PORT defaults to 19101. DEV_WATCH_TIMEOUT sets
# how long to wait for Vite's first build message or a new server start
# time (default 60 seconds).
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

fail() {
	echo "FAIL  $1"
	if [ -n "${2:-}" ] && [ -f "$2" ]; then
		echo "--- last lines of $2"
		tail -n 20 "$2"
	fi
	exit 1
}

started() {
	curl -fsS --max-time 2 "http://127.0.0.1:$port/metrics" 2>/dev/null |
		awk '$1 == "process_start_time_seconds" { print $2 }' || true
}

# A watcher may restart Node more than once per build.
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

port_taken() {
	(exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null
}

# A leftover server could answer for the one under test.
wait_port_free() {
	local deadline=$((SECONDS + 10))
	while port_taken; do
		[ "$SECONDS" -lt "$deadline" ] || return 1
		sleep 1
	done
}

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

	# node --watch needs an initial bundle. --no prevents an npm install prompt.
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
