#!/usr/bin/env bash
# Does the README's quick start work from a fresh clone?
#
#   scripts/quickstart-check.sh               this checkout's HEAD, as committed
#   scripts/quickstart-check.sh <repo> [<ref>]  a ref of any repo, by default
#                                               its HEAD, for example
#   scripts/quickstart-check.sh https://github.com/ChristopherScot/pokemon main
#
# Clones into an empty directory, runs `make setup` and then `make run`
# as a newcomer would, and passes once the API and both front ends
# answer with a pokemon from the database. A front end that cannot load
# the generated API client, or cannot reach the API, fails it.
#
# Needs what README section 1 lists, and port 15432 free, because
# services/pokedex/compose.yaml fixes postgres to it: stop the postgres
# `make db` started for you first. The one this starts is a compose
# project of its own and is removed afterwards. The three servers run
# on 19000-19002 rather than 3000-3002, so they can run beside yours;
# PORT_API, PORT_WEB and PORT_HTMX override them.
#
# CI does not run it. Run it - or `make quickstart-check` - before
# merging a change to any of:
#   - the root Makefile
#   - README.md sections 1, 2 or 4
#   - a front end's package.json, package-lock.json, .npmrc or Makefile
#   - services/pokedex/clients/ts: its package.json, tsconfig or lockfile
#   - services/pokedex/compose.yaml, the postgres `make setup` starts
#
# A clone sees only what is committed: commit before checking.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
repo=${1:-$root}
ref=${2:-HEAD}
timeout=${QUICKSTART_TIMEOUT:-180}

# The root Makefile reads these from the environment, so a caller's
# could point the clone at another database or API, or change how it
# starts postgres. A newcomer's shell has none of them.
unset CI DATABASE_URL PGPORT POKEDEX_URL MAKEFLAGS MAKELEVEL

# make's `?=` lets the environment set these, so `make run` stays the
# literal command the README gives.
export PORT_API=${PORT_API:-19000} PORT_WEB=${PORT_WEB:-19001} PORT_HTMX=${PORT_HTMX:-19002}
export COMPOSE_PROJECT_NAME="pokedex-quickstart-$$"

work=$(mktemp -d)
clone="$work/pokemon"
# Apart from the clone, so they can outlive it when the check fails.
logs=$(mktemp -d)
run_pid=""
passed=""

cleanup() {
	# Out of the clone before deleting it: a process started from a
	# deleted directory cannot find where it is.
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

# Waits for $url to answer 200 with pikachu in the body. The body is
# captured rather than piped to `grep -q`, which exits on the first
# match and under pipefail turns curl's broken pipe into a failure.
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

# Fetched by ref rather than cloned by branch name, so a detached HEAD
# and a commit on no branch work as well as a branch does.
echo "==> clone $repo ($ref)"
# init.defaultBranch only quiets git's hint when the source's HEAD is
# detached; the checkout below is detached whatever it names.
git -c init.defaultBranch=main clone --quiet --no-local --no-checkout "$repo" "$clone"
# origin, not "$repo": the clone records it as an absolute path, where
# a relative "$repo" would resolve against the clone.
git -C "$clone" fetch --quiet origin "$ref"
git -C "$clone" checkout --quiet --detach FETCH_HEAD
cd "$clone"
echo "    $(git log -1 --format='%h %s')"
echo "    node $(node --version), postgres project $COMPOSE_PROJECT_NAME"
# A kill this script cannot trap (kill -9, a tool's hard timeout) skips
# the cleanup, and its postgres then holds port 15432 for every clone on
# the machine. Say up front how to remove it by hand.
echo "    if killed before cleaning up: docker compose -p $COMPOSE_PROJECT_NAME down -v"

echo "==> make setup"
make setup >"$logs/setup.log" 2>&1 || fail "make setup"

echo "==> make run"
# Its own process group, so stopping it stops the three servers it
# starts - and so its `kill 0` on exit cannot reach this script.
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
