#!/bin/sh
set -eu

url='https://snap.stanford.edu/data/ca-GrQc.txt.gz'
raw_expected='a254442cdf5d684712578b630c2e0d7543518ab154ef2341cabb607572ce7230'
raw_target='data/ca-GrQc.txt.gz'
clean_expected='932060824ffa7c8e6b53a131919afef2461875a45a287e78b1b4762372c6a6a1'
clean_target='data/ca-GrQc.edges'
tmp='data/.ca-GrQc.txt.gz.tmp'
clean_tmp='data/.ca-GrQc.edges.tmp'

mkdir -p data
trap 'rm -f "$tmp" "$clean_tmp"' EXIT INT TERM
curl -fsSL "$url" -o "$tmp"

if command -v shasum >/dev/null 2>&1; then
  raw_actual=$(shasum -a 256 "$tmp" | awk '{print $1}')
else
  raw_actual=$(sha256sum "$tmp" | awk '{print $1}')
fi

if [ "$raw_actual" != "$raw_expected" ]; then
  echo "raw sha256 mismatch: got $raw_actual, expected $raw_expected" >&2
  exit 1
fi

gzip -dc "$tmp" | awk '!/^#/ && NF >= 2 {a=$1+0; b=$2+0; if (a==b) next; if (a>b) {t=a; a=b; b=t}; print a, b}' | sort -n -k1,1 -k2,2 | uniq > "$clean_tmp"

if command -v shasum >/dev/null 2>&1; then
  clean_actual=$(shasum -a 256 "$clean_tmp" | awk '{print $1}')
else
  clean_actual=$(sha256sum "$clean_tmp" | awk '{print $1}')
fi

if [ "$clean_actual" != "$clean_expected" ]; then
  echo "clean sha256 mismatch: got $clean_actual, expected $clean_expected" >&2
  exit 1
fi

mv "$tmp" "$raw_target"
mv "$clean_tmp" "$clean_target"
echo "wrote $raw_target and $clean_target"
