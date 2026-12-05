#!/bin/sh
set -eu

url=${GRAPHPULSE_FETCH_URL:-https://snap.stanford.edu/data/ca-GrQc.txt.gz}
raw_expected=${GRAPHPULSE_FETCH_RAW_SHA:-a254442cdf5d684712578b630c2e0d7543518ab154ef2341cabb607572ce7230}
clean_expected=${GRAPHPULSE_FETCH_CLEAN_SHA:-932060824ffa7c8e6b53a131919afef2461875a45a287e78b1b4762372c6a6a1}
max_bytes=${GRAPHPULSE_FETCH_MAX_BYTES:-104857600}
raw_target='data/ca-GrQc.txt.gz'
clean_target='data/ca-GrQc.edges'

work=$(mktemp -d "${TMPDIR:-/tmp}/graphpulse-fetch.XXXXXX")
trap 'rm -rf "$work"' EXIT HUP INT TERM

if [ -L data ]; then
  echo "refusing symlink data directory" >&2
  exit 1
fi
mkdir -p data

raw="$work/raw.gz"
plain="$work/plain.txt"
filtered="$work/filtered.txt"
sorted="$work/sorted.txt"
clean_tmp="$work/clean.edges"

if [ -n "${GRAPHPULSE_FETCH_CA:-}" ]; then
  curl --proto '=https' --max-time 300 --max-filesize "$max_bytes" --cacert "$GRAPHPULSE_FETCH_CA" -fsSL "$url" -o "$raw"
else
  curl --proto '=https' --max-time 300 --max-filesize "$max_bytes" -fsSL "$url" -o "$raw"
fi

size=$(wc -c < "$raw" | tr -d ' ')
if [ "$size" -gt "$max_bytes" ]; then
  echo "download exceeds $max_bytes bytes: got $size" >&2
  exit 1
fi

gzip -t "$raw"

sha256_file() {
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    sha256sum "$1" | awk '{print $1}'
  fi
}

raw_actual=$(sha256_file "$raw")
if [ "$raw_actual" != "$raw_expected" ]; then
  echo "raw sha256 mismatch: got $raw_actual, expected $raw_expected" >&2
  exit 1
fi

gzip -dc "$raw" > "$plain"
awk '!/^#/ && NF >= 2 {a=$1+0; b=$2+0; if (a==b) next; if (a>b) {t=a; a=b; b=t}; print a, b}' "$plain" > "$filtered"
sort -n -k1,1 -k2,2 "$filtered" > "$sorted"
uniq "$sorted" > "$clean_tmp"

clean_actual=$(sha256_file "$clean_tmp")
if [ "$clean_actual" != "$clean_expected" ]; then
  echo "clean sha256 mismatch: got $clean_actual, expected $clean_expected" >&2
  exit 1
fi

mv "$raw" "$raw_target"
mv "$clean_tmp" "$clean_target"
echo "wrote $raw_target and $clean_target"
