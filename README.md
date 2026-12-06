# GraphPulse

[![CI](https://github.com/HEKPYTO/GRAPHPULSE/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/HEKPYTO/GRAPHPULSE/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/HEKPYTO/GRAPHPULSE?sort=semver)](https://github.com/HEKPYTO/GRAPHPULSE/releases/latest)
[![Go 1.27](https://img.shields.io/badge/Go-1.27-blue)](https://go.dev/)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

GraphPulse is a bounded-memory, one-pass monitor for graph-structure drift. It reads an edge stream
once, keeps a fixed-size sample of the edges, and reports binned degree-wise clustering coefficients
(NDCC and WDCC) with error bars. A rolling RHAS distance against a pinned baseline raises a structural
drift alert. The estimator is an independent implementation from the published description of BOLIDE
(arXiv:2609.23489v1, preprint).

## Status

`v0.1.0` is tagged and released with signed checksums. CI is green on Ubuntu for tests, race, fuzz,
soak, report regeneration, cross-builds, `govulncheck`, and reproducible builds. Local verification
covers macOS arm64, the pinned public corpus, and a 20,000-request loopback serve run. The estimates
are structural summaries, not entity verdicts.

## What it does

- Ingests an edge stream once. The full stream is never retained.
- Estimates binned NDCC and WDCC with bootstrap intervals.
- Uses hash-sampled head nodes, sample-and-hold tail nodes, and tail-bias correction.
- Counts triangles in four reservoir samples, including the tail both-aux case.
- Watches rolling windows against a pinned baseline and reports RHAS distance, window, budget, and seed.
- Produces a deterministic report card and a zero-JavaScript server-rendered page.
- Uses the Go standard library only. No database, no JavaScript, no Python in the shipped product.

## Prerequisites

- Go 1.27 or newer.
- Network access for the one pinned public corpus download.
- `curl` and `gzip` for `scripts/fetch-corpus.sh`.
- No database or external service.

## Quick start

```sh
git clone https://github.com/HEKPYTO/GRAPHPULSE.git graphpulse
cd graphpulse
./scripts/fetch-corpus.sh
go build -o graphpulse ./cmd/graphpulse
./graphpulse version
go test ./... -count=1
./graphpulse estimate --corpus spec/corpus/public.toml --report results/trend.json --exact
./graphpulse bench --stream spec/corpus/synthetic-10x.toml
./graphpulse drift --inject spec/corpus/drift.toml --report results/drift.json
./graphpulse report --regen
./graphpulse serve --card results/card.json --addr 127.0.0.1:8080
```

Expected estimate line:

```text
estimate ca-GrQc edges=14484 bins=6 rhas=ndcc=0.3468956086951009 wdcc=0.3806095409905492
```

The bench line is JSON with `peak_rss_mb` and `verdict`. The drift command exits 0 on an alert and 1
without one. Open `http://127.0.0.1:8080` for the report card, or read `results/card.json`. Stop the
server with `Ctrl-C`.

The quick start writes the generated evidence into `results/`. To compare against the committed
evidence, regenerate only the card:

```sh
./graphpulse report --regen
git diff --exit-code results/
```

## Production use

- Deployment, capacity, compatibility, and recovery: [operations](operations/README.md).
- Vulnerability response and supported versions: [security](security/README.md).
- Release artifacts and signature verification: [release](release/README.md).
- Claims mapped to tests and artifacts: [verification](verification/README.md).

## Use your own stream

The input is a plain or gzip edge file with two or three whitespace-separated fields per line,
`src dst [timestamp]`. Blank lines, `#` comments, and self-loops are skipped.

```sh
./graphpulse estimate --corpus spec/corpus/public.toml --input edges.txt --report /tmp/trend.json
```

`--input` changes only the path. The reservoir budget and seed still come from the corpus config.
Remove duplicate and reversed-duplicate undirected edges before ingestion. The estimator does not
deduplicate, so exact comparison against the deduplicating oracle is invalid on duplicate input.
`--input -` reads from stdin, but `--exact` requires a file because the oracle rereads the input. A
missing pinned corpus exits 2 with the expected SHA-256 and the fetch command.

## Measured results

Measured on 2026-12-06 on an Apple M2 with Go 1.27.4; CI verifies the same tests on Ubuntu. These are
our numbers, not paper numbers.

| Check | Result |
|---|---|
| `go test ./... -count=1` | pass, macOS and Linux |
| `go test -race -short ./... -count=1` | pass |
| `bench` on 1,999,945 synthetic edges | 87.75 MB peak RSS against a 256 MB budget |
| 1M-edge estimator benchmark | 0.943 s, 58.2 MB allocated, 401,807 allocations |
| Loopback serve, 20,000 requests, 64 clients | 23,354 req/s, p99 6 ms, 22.8 MB RSS |
| Public corpus, 14,484 canonical edges | NDCC RHAS 0.3469, WDCC RHAS 0.3806 |
| Injected drift, 699,945 edges, 100,000-edge windows | alert at window 5, distance 2.758 against threshold 0.20 |
| Report card regeneration | byte-identical across two runs |

RHAS compares the approximate one-pass sample with the exact distribution on the pinned graph. The
drift distance is a structural signal only. Budget RSS is the declared budget from `synthetic-10x`;
`bench` reports measured peak RSS.

## Release verification

Each release attaches Linux, macOS, and Windows binaries, `checksums.txt`, and a keyless cosign
bundle. Verify the checksums and signature with [release](release/README.md). The build is
reproducible with `scripts/reproducible-build.sh`, and the release workflow runs the test, race, vet,
and reproducible-build gates before creating artifacts.

## Operations and capacity

`serve` exposes `/metrics` (Prometheus text), `/healthz`, and `/readyz`. It logs JSON by default,
adds `X-Request-ID`, caps headers at 64 KiB, card size at 4 MiB, bins at 1,024, connections at 64, and
shuts down gracefully on SIGINT or SIGTERM within 10 seconds. See
[cmd/graphpulse](cmd/graphpulse/README.md) and [src/observability](src/observability/README.md).

The estimator fails closed at these default caps:

| Limit | Default |
|---|---:|
| Input edges | 100,000,000 |
| Decompressed bytes | 4 GiB |
| Line length | 1 MiB |
| Tracked head nodes | 2,000,000 |
| Tracked tail nodes | 2,000,000 |
| Reservoir edges | 2,000,000 |
| Neighbor degree | 1,000,000 |
| Retained drift windows | 100,000 |
| Exact graph edges | 5,000,000 |
| Exact graph nodes | 1,000,000 |

Caps are configurable in `spec/estimator.toml` under `[resource]`. A stream beyond a cap exits 2 with a
typed error; it does not grow without bound. The exact oracle is offline-only because it keeps full
adjacency. There is no checkpoint format: replay means rerunning from edge 0 with the same seed.

The measured envelope is 2M edges at 87.8 MB peak RSS, a 1M-edge benchmark at 58.2 MB allocated and
about 1.06M edges/s on an M2, and 23,354 loopback requests/s at 64 clients. The 100M-edge and
high-cardinality upper bounds are not measured and are not claimed.

## Compatibility and support

GraphPulse follows Semantic Versioning. Before 1.0, minor releases may change CLI flags, report
fields, or configuration keys; patch releases preserve them. The stable CLI and HTTP surface, upgrade
and rollback steps, and support boundaries are in [operations](operations/README.md). The latest
`v0.1.x` release receives security fixes through the process in [security](security/README.md).

Verified: local benchmark, race, fuzz, soak, loopback load, and reproducible builds. Not verified:
external users, internet-facing load, 100M-edge streams, checkpoint/resume, TLS termination,
authentication, and multi-tenant isolation.

## Development

```sh
gofmt -l .
go vet ./...
go build ./...
go test ./... -count=1
go test -race ./... -count=1
go test -cover ./...
go test -run '^$' -bench . -benchmem -benchtime 3x ./tests
git config core.hooksPath .githooks
```

`scripts/build.sh` produces a stripped CLI binary. `VERSION` and `OUT` override
the injected version and output path. `scripts/reproducible-build.sh` builds
twice with VCS stamping disabled and compares SHA-256 digests. CI also runs race
tests, coverage, benchmark smoke and the 256 MB bench gate, fuzz smoke for
ingest/gzip/estimator/drift, a soak stream, cross-OS builds, `govulncheck`, and
the reproducible build check. Workflows live in `.github/workflows/`; dependency updates live in `.github/dependabot.yml`.

## Documentation

- [cmd/graphpulse](cmd/graphpulse/README.md): CLI commands and flags.
- [src](src/README.md): estimator, ingest, drift, report, web, and support packages.
- [spec](spec/README.md): estimator fact record, provenance, parameters, and corpora.
- [results](results/README.md): generated reports and regeneration rules.
- [operations](operations/README.md): deployment, capacity, compatibility, and recovery.
- [security](security/README.md): supported versions and vulnerability response.
- [release](release/README.md): artifacts, signatures, and release process.
- [verification](verification/README.md): claims mapped to tests and artifacts.
- [scripts](scripts/README.md): pinned corpus fetch and SHA-256 verification.
- [tests](tests/README.md): public-seam regression suite.
- [.githooks](.githooks/README.md): pre-commit checks.

## Limits

- No entity is identified and no fraud or misconduct verdict is rendered.
- The reference paper is a preprint. VLDB 2027 acceptance is not claimed.
- No exact reproduction of published numbers on different hardware or sampling is claimed.
- The BOLIDE source and paper figures are not used; provenance is recorded in `spec/provenance.txt`.
- Duplicate and reversed-duplicate edges no longer corrupt the reservoir, but they still inflate
  degree and triangle estimates; remove them before exact comparison.
- Triangle intersection still sorts full neighbor lists on hub-heavy streams; the degree cap turns
  the worst case into a typed failure rather than an unbounded hang.
- No checkpoint/resume format exists; a restart cannot continue a live feed.

## Community

Apache-2.0. Contributions through GitHub issues and pull requests. Report vulnerabilities through
GitHub security advisories, not public issues. Release claims stay within the measured evidence in
[verification](verification/README.md).

## License

Apache-2.0. See [LICENSE](LICENSE).
