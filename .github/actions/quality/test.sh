#!/usr/bin/env bash
# Run from a service directory. Keep coverage data out of the build context.
set -euo pipefail
action=$(cd "$(dirname "$0")" && pwd)
out=${1:?supply a new directory for the report}
if [[ -e "$out" ]]; then
  echo "Choose a new report directory. $out already exists." >&2
  exit 1
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

if [[ -f go.mod ]]; then
  GOFLAGS="${GOFLAGS:-} \"-coverprofile=$work/coverage.out\"" make test
elif [[ -f vitest.config.ts ]]; then
  POKEDEX_COVERAGE_DIR="$work" make test
else
  # c8 clears its temporary directory, which can default to a parent run's data.
  NODE_V8_COVERAGE="$work/v8" node_modules/.bin/c8 \
    --reports-dir="$work" --reporter=json-summary make test
fi

python3 -m venv "$work/venv"
"$work/venv/bin/python" -m pip install -q --disable-pip-version-check \
  --require-hashes -r "$action/requirements.txt"
"$work/venv/bin/python" "$action/report.py" "$work" "$out"
