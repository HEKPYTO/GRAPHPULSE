#!/bin/sh
set -eu

EDGES="${1:-${GRAPHPULSE_SOAK_EDGES:-5000000}}"
TIMEOUT="${SOAK_TIMEOUT:-30m}"

cd "$(dirname "$0")/.."

GRAPHPULSE_SOAK_EDGES="$EDGES" go test ./tests -run '^TestSoak' -count=1 -timeout "$TIMEOUT" -v
