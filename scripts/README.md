# scripts

`fetch-corpus.sh` prepares the public corpus for reproducible runs. Run it from
the repository root:

```sh
scripts/fetch-corpus.sh
```

It downloads `https://snap.stanford.edu/data/ca-GrQc.txt.gz` to
`data/ca-GrQc.txt.gz` and verifies raw SHA-256
`a254442cdf5d684712578b630c2e0d7543518ab154ef2341cabb607572ce7230`. It then
drops self-loops, orders edge endpoints, removes duplicates, and writes the
undirected unique edge stream to `data/ca-GrQc.edges`. The clean output must
match SHA-256
`932060824ffa7c8e6b53a131919afef2461875a45a287e78b1b4762372c6a6a1`. A
checksum mismatch fails the script before either file is moved into place.

Downloads use HTTPS only with a 300 second timeout and a 100 MiB size cap.
Each stage writes to a temporary file in a fresh private directory; a failed
`gzip -t`, download, transform, or checksum check exits before either target
is replaced. The temporary directory is removed on exit. A symlinked `data/`
directory is refused, and `mv` replaces target symlinks rather than following
them.

For local integration tests only, `GRAPHPULSE_FETCH_URL`,
`GRAPHPULSE_FETCH_RAW_SHA`, `GRAPHPULSE_FETCH_CLEAN_SHA`,
`GRAPHPULSE_FETCH_CA`, and `GRAPHPULSE_FETCH_MAX_BYTES` override the URL,
pinned digests, CA bundle, and size cap. Raw data is never committed.

`build.sh` builds the CLI with `CGO_ENABLED=0`, `-trimpath`, and VCS stamping.
`VERSION` sets the string injected as `main.version`, and `OUT` sets the output
path. Defaults are `v0.1.0` and `graphpulse`.

```sh
scripts/build.sh
VERSION=v1.2.3 OUT=graphpulse-custom scripts/build.sh
```

`reproducible-build.sh` builds twice in a fresh `mktemp -d` directory with
`-trimpath`, `-buildvcs=false`, and the same version. It compares SHA-256
digests, fails on mismatch, removes the temporary directory, and prints the
matching digest. It also accepts `VERSION`.

```sh
scripts/reproducible-build.sh
```
