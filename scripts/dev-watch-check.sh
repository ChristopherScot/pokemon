#!/usr/bin/env bash
# Does a running dev server pick up a rebuilt API client?
#
#   scripts/dev-watch-check.sh                  both front ends
#   scripts/dev-watch-check.sh pokedex-htmx     one of them
#
# After `homelabctl regen`, services/pokedex/README.md says to run
# `make client`, and that a running `npm run dev` or `npm run dev:fast`
# restarts on the rebuilt client by itself. For each front end and
# each of those two scripts, this starts the script, waits for the
# server to answer, runs `make client`, and passes once /metrics reports
# a new process start time: the watcher saw the client change and
# restarted the server on it.
#
# Needs `make deps` in each front end first, and port 19101 free - it
# fails if anything else answers there (DEV_WATCH_PORT overrides). Each
# wait gives up after 60 seconds (DEV_WATCH_TIMEOUT overrides). The
# servers are not given an API: the check reads /metrics, which needs
# none.
#
# CI does not run it. Run it before merging a change to a front end's
# vite config, or to its `dev` or `dev:fast` script.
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

# Ends the run, with the tail of log $2 when there is one. Its callers
# are failures the remaining cases would mostly hit again rather than
# test anything: a client that does not build is the one every front end
# uses, a taken port is the one every case starts on, and a front end
# without `make deps` usually means neither has had it.
fail() {
	echo "FAIL  $1"
	if [ -n "${2:-}" ] && [ -f "$2" ]; then
		echo "--- last lines of $2"
		tail -n 20 "$2"
	fi
	exit 1
}

# The start time of the process answering on $port, from prom-client's
# default metrics. Empty while nothing answers.
started() {
	curl -fsS --max-time 2 "http://127.0.0.1:$port/metrics" 2>/dev/null |
		awk '$1 == "process_start_time_seconds" { print $2 }' || true
}

# Echoes the start time once the server answers with one other than $1
# and keeps it for two seconds, so a restart still in progress is not
# mistaken for the settled process.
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

# True while anything accepts connections on $port.
port_taken() {
	(exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null
}

# Waits for $port to come free: a server stopped by the previous case
# can take a moment to let go of it. Anything still on it after that -
# such as a server left behind by a run that was killed before it could
# clean up - would answer in place of the one about to start, and could
# pass a config that does not work.
wait_port_free() {
	local deadline=$((SECONDS + 10))
	while port_taken; do
		[ "$SECONDS" -lt "$deadline" ] || return 1
		sleep 1
	done
}

# Waits for $2 to appear in log $1.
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

	# `npm run dev` starts the server on whatever bundles are already
	# there: pokedex-web's browser bundle, which it never builds, and a
	# server bundle for node to start on before the watcher writes one.
	# --no: fail rather than offer to install vite when `make deps` has
	# not run, a prompt nobody would see.
	npm run --if-present build:client >"$log.setup" 2>&1 ||
		fail "$svc: npm run build:client (has \`make deps\` run here?)" "$log.setup"
	npm exec --no -- vite build >>"$log.setup" 2>&1 ||
		fail "$svc: vite build (has \`make deps\` run here?)" "$log.setup"

	wait_port_free ||
		fail "something already answers on :$port (lsof -nP -iTCP:$port -sTCP:LISTEN shows it); stop it, or set DEV_WATCH_PORT"

	# Its own process group, so stopping it stops the watcher and the
	# server it runs.
	set -m
	PORT=$port npm run "$script" >"$log" 2>&1 </dev/null &
	pid=$!
	set +m
	# A kill this script cannot trap (kill -9, a tool's hard timeout)
	# leaves the group running and holding the port.
	echo "      $svc: npm run $script is process group $pid (if left running: kill -- -$pid)"

	# The watcher's first build replaces the bundle the server started
	# on, and the server restarts on it. That restart is not the one
	# being checked for, so it has to be over before the clock starts.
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
