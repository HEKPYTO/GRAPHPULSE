#!/bin/sh
set -eu

VERSION="${VERSION:-v0.1.0}"
OUT="${OUT:-graphpulse}"

CGO_ENABLED=0 go build -trimpath -buildvcs=true -ldflags "-s -w -X main.version=$VERSION" -o "$OUT" ./cmd/graphpulse
