#!/usr/bin/env bash
# Does the README's quick start work from a fresh clone?
#
#   scripts/quickstart-check.sh                  this branch, as committed
#   scripts/quickstart-check.sh <repo> <branch>  any other, for example
#   scripts/quickstart-check.sh https://github.com/ChristopherScot/pokemon main
#
# Clones into an empty directory, runs `make setup` and then `make run`
# as a newcomer would, and passes once the API and both front ends
# answer with a pokemon from the database. A front end that cannot load
# the generated API client, or cannot reach the API, fails it.
#
# Needs what README section 1 lists, and port 15432 free, because
# services/pokedex/compose.yaml fixes postgres to it. The postgres it
# starts is a compose project of its own and is removed afterwards, so
# the one `make db` gives you is left alone. The three servers run on
# 19000-19002 rather than 3000-3002 for the same reason; PORT_API,
# PORT_WEB and PORT_HTMX override them.
#
# A clone sees only what is committed: commit before checking.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
repo=${1:-$root}
branch=${2:-$(git -C "$root" rev-parse --abbrev-ref HEAD)}
timeout=${TIMEOUT:-180}

# The root Makefile takes these from the environment when set (`?=`,
# and `ifeq ($(CI),)` for whether to start postgres), so a caller's
# would point the clone at another database or API, or skip its own
# postgres. A newcomer's shell has none of them.
unset CI DATABASE_URL PGPORT POKEDEX_URL MAKEFLAGS MAKELEVEL

# make's `?=` lets the environment set these, so `make run` stays the
# literal command the README gives.
export PORT_API=${PORT_API:-19000} PORT_WEB=${PORT_WEB:-19001} PORT_HTMX=${PORT_HTMX:-19002}
export COMPOSE_PROJECT_NAME="pokedex-quickstart-$$"

work=$(mktemp -d)
clone="$work/pokemon"
run_pid=""

cleanup() {
	if [ -n "$run_pid" ]; then
		kill -TERM -- "-$run_pid" 2>/dev/null || true
		wait "$run_pid" 2>/dev/null || true
	fi
	if [ -f "$clone/services/pokedex/compose.yaml" ]; then
		docker compose -p "$COMPOSE_PROJECT_NAME" -f "$clone/services/pokedex/compose.yaml" \
			down --volumes >/dev/null 2>&1 || true
	fi
	rm -rf "$work"
}
trap cleanup EXIT

fail() {
	echo "FAIL  $1" >&2
	for log in "$work/setup.log" "$work/run.log"; do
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

echo "==> clone $repo ($branch)"
git clone --quiet --no-local --branch "$branch" "$repo" "$clone"
cd "$clone"
echo "    $(git log -1 --format='%h %s')"
echo "    node $(node --version), postgres project $COMPOSE_PROJECT_NAME"

echo "==> make setup"
make setup >"$work/setup.log" 2>&1 || fail "make setup"

echo "==> make run"
# Its own process group, so stopping it stops the three servers it
# starts - and so its `kill 0` on exit cannot reach this script.
set -m
make run >"$work/run.log" 2>&1 &
run_pid=$!
set +m

answers api  "http://127.0.0.1:$PORT_API/pokemon/pikachu"
answers web  "http://127.0.0.1:$PORT_WEB/"
answers htmx "http://127.0.0.1:$PORT_HTMX/"
echo "PASS"
