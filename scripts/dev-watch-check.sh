#!/usr/bin/env bash
# scripts/dev-watch-check.sh [service...]
# Runs `npm run dev` in a fresh clone of HEAD, so commit first. Pass
# pokedex-htmx or pokedex-web to check just one. CI skips this check, so
# run it after changing a front end's dev script, Vite config or assets.ts.
#
# The clone has no dist/. In each front end the check runs make deps,
# starts npm run dev and expects the server to:
#   - serve HTML that needs no API
#   - restart after a save to server.ts, then again after make client
#   - in pokedex-web, link and serve a rebuilt bundle after a save to
#     client/battle-entry.tsx
#   - in pokedex-web, keep the asset manifest in place and keep serving
#     after a save to types.ts, which the server and the bundle both import
#
# A new process_start_time_seconds in /metrics confirms a restart.
# DEV_WATCH_REF names another ref to clone (default HEAD). DEV_WATCH_PORT
# defaults to 19101. DEV_WATCH_TIMEOUT sets how long each step waits
# (default 60 seconds).
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
ref=${DEV_WATCH_REF:-HEAD}
port=${DEV_WATCH_PORT:-19101}
timeout=${DEV_WATCH_TIMEOUT:-60}
services=${*:-pokedex-web pokedex-htmx}
base="http://127.0.0.1:$port"
# The battle page renders from this cookie without calling the API.
trainer='trainer=%7B%22name%22%3A%22dev-watch-check%22%7D'

unset MAKEFLAGS MAKELEVEL

work=$(mktemp -d)
clone="$work/pokemon"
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
	cd /
	stop
	rm -rf "$work"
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

# Runs a command once a second until it succeeds or the timeout passes.
eventually() {
	local deadline=$((SECONDS + timeout))
	until "$@"; do
		[ "$SECONDS" -lt "$deadline" ] || return 1
		sleep 1
	done
}

started() {
	curl -fsS --max-time 2 "$base/metrics" 2>/dev/null |
		awk '$1 == "process_start_time_seconds" { print $2 }' || true
}

# A watcher may restart Node more than once per change.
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

# Prints the script URL that the battle page links.
battle_script() {
	curl -fsS --max-time 2 -H "Cookie: $trainer" "$base/battle/dev-watch-check" 2>/dev/null |
		grep -o '/assets/battle-[^"]*\.js' | head -n 1 || true
}

serves_html() {
	local script
	case $1 in
	pokedex-web)
		script=$(battle_script)
		[ -n "$script" ] && curl -fsS --max-time 2 -o /dev/null "$base$script"
		;;
	*)
		curl -fsS --max-time 2 -o /dev/null "$base/battle/rename"
		;;
	esac
}

# With pipefail, grep -q can exit early and turn a successful curl into a
# broken pipe, so read the body first.
serves_new_bundle() {
	local before=$1 mark=$2 now body
	now=$(battle_script)
	[ -n "$now" ] && [ "$now" != "$before" ] || return 1
	body=$(curl -fsS --max-time 2 "$base$now" 2>/dev/null) || return 1
	grep -q "$mark" <<<"$body"
}

# Fails if the asset manifest goes missing in the next 3 seconds or so.
manifest_stays() {
	for _ in $(seq 300); do
		[ -e dist/assets/.vite/manifest.json ] || return 1
		sleep 0.01
	done
}

# Prints a line per step and stops at the first failure.
steps() {
	local svc=$1 log=$2 first next before mark
	first=$(settled_start_other_than "") || {
		echo "FAIL  $svc: npm run dev did not answer on :$port within ${timeout}s"
		return 1
	}
	eventually serves_html "$svc" || {
		echo "FAIL  $svc: npm run dev answered /metrics but no HTML within ${timeout}s"
		return 1
	}
	echo "ok    $svc: serves HTML from a clone without dist/"

	printf '\n// dev-watch-check\n' >>server.ts
	next=$(settled_start_other_than "$first") || {
		echo "FAIL  $svc: no restart within ${timeout}s of a save to server.ts"
		return 1
	}
	echo "ok    $svc: restarted after a save to server.ts"

	make --no-print-directory client >"$log.client" 2>&1 ||
		fail "$svc: make client" "$log.client"
	settled_start_other_than "$next" >/dev/null || {
		echo "FAIL  $svc: no restart within ${timeout}s of make client"
		return 1
	}
	echo "ok    $svc: restarted after make client"

	[ "$svc" = pokedex-web ] || return 0
	before=$(battle_script)
	mark="dev-watch-check-$$"
	printf "\nconsole.info('%s')\n" "$mark" >>client/battle-entry.tsx
	eventually serves_new_bundle "$before" "$mark" || {
		echo "FAIL  $svc: the battle page did not serve a bundle with the save to client/battle-entry.tsx within ${timeout}s"
		return 1
	}
	echo "ok    $svc: serves the rebuilt bundle after a save to client/"

	# A save to types.ts restarts the server while Vite rebuilds the bundle.
	# The server reads the manifest when it starts.
	next=$(started)
	printf '\n// dev-watch-check\n' >>types.ts
	manifest_stays || {
		echo "FAIL  $svc: the asset manifest went missing while Vite rebuilt after a save to types.ts"
		return 1
	}
	settled_start_other_than "$next" >/dev/null || {
		echo "FAIL  $svc: no restart within ${timeout}s of a save to types.ts"
		return 1
	}
	eventually serves_html "$svc" || {
		echo "FAIL  $svc: no HTML within ${timeout}s of a save to types.ts"
		return 1
	}
	echo "ok    $svc: still serves after a save to types.ts"
}

check() {
	local svc=$1 log="$logs/$1.log"
	cd "$clone/services/$svc"
	make --no-print-directory deps >"$log.deps" 2>&1 ||
		fail "$svc: make deps" "$log.deps"
	[ ! -e dist ] || fail "$svc: the clone already has dist/"

	wait_port_free ||
		fail "something already answers on :$port (lsof -nP -iTCP:$port -sTCP:LISTEN shows it); stop it, or set DEV_WATCH_PORT"

	# A separate process group lets stop signal npm, the watchers and the
	# server together.
	set -m
	PORT=$port npm run dev >"$log" 2>&1 </dev/null &
	pid=$!
	set +m
	echo "      $svc: npm run dev is process group $pid (if left running: kill -- -$pid)"

	if ! steps "$svc" "$log"; then
		failed=1
		echo "--- last lines of $log"
		tail -n 20 "$log"
	fi
	stop
}

echo "==> clone $root ($ref)"
git -c init.defaultBranch=main clone --quiet --no-local --no-checkout "$root" "$clone"
# The clone has branches and tags only. Fetch the ref itself, which can
# be HEAD or a remote-tracking branch such as origin/main.
git -C "$clone" fetch --quiet origin "$ref"
git -C "$clone" checkout --quiet --detach FETCH_HEAD
echo "    $(git -C "$clone" log -1 --format='%h %s'), node $(node --version)"

for svc in $services; do
	check "$svc"
done

if [ -n "$failed" ]; then
	exit 1
fi
passed=1
echo "PASS"
