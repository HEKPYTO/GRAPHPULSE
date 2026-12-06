#!/bin/sh
set -eu

VERSION="${VERSION:-v0.1.0}"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

hash() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d ' ' -f 1
  else
    shasum -a 256 "$1" | cut -d ' ' -f 1
  fi
}

CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$VERSION" -o "$tmp/first" ./cmd/graphpulse
CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$VERSION" -o "$tmp/second" ./cmd/graphpulse

first=$(hash "$tmp/first")
second=$(hash "$tmp/second")
if [ "$first" != "$second" ]; then
  echo "reproducible build mismatch: $first != $second" >&2
  exit 1
fi
echo "$first"
