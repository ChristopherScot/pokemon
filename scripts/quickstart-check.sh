#!/usr/bin/env bash
# Check the README's setup and run commands in a fresh clone.
# Commit first. By default the clone sees this checkout's HEAD.
#
#   scripts/quickstart-check.sh [repo [ref]]
#   scripts/quickstart-check.sh https://github.com/ChristopherScot/pokemon main
#
# The API and both front pages must return a body containing Pikachu.
# This catches a missing client build or an unreachable API. The same
# Pokémon also exists in memory, so a pass can't verify persistence.
#
# Use the tools in README section 1. Leave port 15432 free for the
# temporary Compose project. Stopping an existing Compose database
# on that port discards its data. PORT_API, PORT_WEB and PORT_HTMX
# default to 19000, 19001 and 19002. QUICKSTART_TIMEOUT sets the wait
# in seconds for each response (default 180).
#
# CI skips this check. Run `make quickstart-check` before merging
# changes to any of these files.
#
#   - the root Makefile or README.md sections 1, 2 or 4
#   - either front end's package.json, package-lock.json, .npmrc or Makefile
#   - the package manifest, tsconfig or lockfile in services/pokedex/clients/ts
#   - services/pokedex/compose.yaml
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
repo=${1:-$root}
ref=${2:-HEAD}
timeout=${QUICKSTART_TIMEOUT:-180}

# Keep the caller's database, API and nested make settings out of the clone.
unset CI DATABASE_URL PGPORT POKEDEX_URL MAKEFLAGS MAKELEVEL

# Make's ?= defaults let us move the ports without changing the README command.
export PORT_API=${PORT_API:-19000} PORT_WEB=${PORT_WEB:-19001} PORT_HTMX=${PORT_HTMX:-19002}
export COMPOSE_PROJECT_NAME="pokedex-quickstart-$$"

work=$(mktemp -d)
clone="$work/pokemon"
# Keep logs outside the clone so they survive a failed check.
logs=$(mktemp -d)
run_pid=""
passed=""

cleanup() {
	# Leave the clone before removing the working directory.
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

# Capture the body first. Piping curl to grep -q can close the pipe
# on the first match, which pipefail would report as a failed request.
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

# Fetch a ref so a detached HEAD or commit ID also works.
echo "==> clone $repo ($ref)"
# Suppress Git's default branch hint. The checkout below is detached.
git -c init.defaultBranch=main clone --quiet --no-local --no-checkout "$repo" "$clone"
# origin records the absolute local path. A relative $repo would
# resolve from inside the clone.
git -C "$clone" fetch --quiet origin "$ref"
git -C "$clone" checkout --quiet --detach FETCH_HEAD
cd "$clone"
echo "    $(git log -1 --format='%h %s')"
echo "    node $(node --version), postgres project $COMPOSE_PROJECT_NAME"
# SIGKILL skips cleanup and can leave port 15432 occupied. Print the
# project name and cleanup command while they're still available.
echo "    if killed before cleaning up: docker compose -p $COMPOSE_PROJECT_NAME down -v"

echo "==> make setup"
make setup >"$logs/setup.log" 2>&1 || fail "make setup"

echo "==> make run"
# Give make and its servers their own process group. Cleanup can
# signal them together, and make's `kill 0` can't reach this script.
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
