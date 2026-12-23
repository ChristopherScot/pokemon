#!/usr/bin/env bash
# scripts/quickstart-check.sh [repo [ref]]
# The default clone includes this checkout's HEAD, so commit first.
#
# Use the tools in README section 1. Leave port 15432 free. Stopping an
# existing Compose database to free the port discards its data.
# PORT_API, PORT_WEB and PORT_HTMX default to 19000, 19001 and 19002.
# QUICKSTART_TIMEOUT sets the per-response timeout in seconds (default 180).
#
# Both stores contain Pikachu, so this check only proves connectivity.
#
# CI skips this check. Run it before merging changes to setup or startup
# instructions, Makefiles, Compose, or web and client dependencies (including
# tsconfig, .npmrc and lockfiles).
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
repo=${1:-$root}
ref=${2:-HEAD}
timeout=${QUICKSTART_TIMEOUT:-180}

unset CI DATABASE_URL PGPORT POKEDEX_URL MAKEFLAGS MAKELEVEL

export PORT_API=${PORT_API:-19000} PORT_WEB=${PORT_WEB:-19001} PORT_HTMX=${PORT_HTMX:-19002}
export COMPOSE_PROJECT_NAME="pokedex-quickstart-$$"

work=$(mktemp -d)
clone="$work/pokemon"
logs=$(mktemp -d)
run_pid=""
passed=""

cleanup() {
	cd /
	if [ -n "$run_pid" ]; then
		kill -TERM -- "-$run_pid" 2>/dev/null || true
		wait "$run_pid" 2>/dev/null || true
	fi
	if [ -f "$clone/services/pokedex/compose.yaml" ]; then
		docker compose -p "$COMPOSE_PROJECT_NAME" -f "$clone/services/pokedex/compose.yaml" \
			down --volumes >/dev/null 2>&1 || true
	fi
	rm -rf "$work"
	if [ -n "$passed" ]; then
		rm -rf "$logs"
	else
		echo "logs kept in $logs" >&2
	fi
}
trap cleanup EXIT

fail() {
	echo "FAIL  $1" >&2
	for log in "$logs/setup.log" "$logs/run.log"; do
		[ -f "$log" ] || continue
		echo "--- last lines of $(basename "$log")" >&2
		tail -n 30 "$log" >&2
	done
	exit 1
}

# With pipefail, grep -q can exit early and turn a successful curl into a
# broken pipe.
answers() {
	local name=$1 url=$2 body
	local deadline=$((SECONDS + timeout))
	while :; do
		if body=$(curl -fsS --max-time 5 "$url" 2>/dev/null) && grep -qi pikachu <<<"$body"; then
			echo "ok    $name  $url"
			return
		fi
		kill -0 "$run_pid" 2>/dev/null || fail "make run exited before $name answered"
		[ "$SECONDS" -lt "$deadline" ] || fail "$name did not answer $url within ${timeout}s"
		sleep 2
	done
}

echo "==> clone $repo ($ref)"
git -c init.defaultBranch=main clone --quiet --no-local --no-checkout "$repo" "$clone"
# A relative $repo would resolve inside the clone. origin has the absolute
# path.
git -C "$clone" fetch --quiet origin "$ref"
git -C "$clone" checkout --quiet --detach FETCH_HEAD
cd "$clone"
echo "    $(git log -1 --format='%h %s')"
echo "    node $(node --version), postgres project $COMPOSE_PROJECT_NAME"
echo "    if killed before cleaning up: docker compose -p $COMPOSE_PROJECT_NAME down -v"

echo "==> make setup"
make setup >"$logs/setup.log" 2>&1 || fail "make setup"

echo "==> make run"
# Isolate make's process group so its kill 0 can't reach this script.
set -m
make run >"$logs/run.log" 2>&1 </dev/null &
run_pid=$!
set +m
echo "    servers: process group $run_pid (if killed: kill -- -$run_pid)"

answers api  "http://127.0.0.1:$PORT_API/pokemon/pikachu"
answers web  "http://127.0.0.1:$PORT_WEB/"
answers htmx "http://127.0.0.1:$PORT_HTMX/"
passed=1
echo "PASS"
