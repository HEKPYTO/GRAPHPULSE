[![Go 1.27](https://img.shields.io/badge/Go-1.27-blue)](https://go.dev/)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Status: release candidate](https://img.shields.io/badge/status-release%20candidate-yellow)](README.md)

GraphPulse is a bounded-memory, one-pass monitor for graph-structure drift. It reads an edge stream
once, keeps only a fixed fraction of the edges, and reports binned degree-wise clustering coefficients
(NDCC and WDCC) with error bars. A rolling RHAS distance against a pinned baseline raises a structural
drift alert. The estimator is a clean-room implementation from the published description of BOLIDE
(arXiv:2609.23489v1, preprint).

## Features

- One-pass edge ingestion with a fixed reservoir budget, no raw edge retention.
- Hash-sampled head nodes, sample-and-hold tail nodes, and tail-bias correction.
- Binned NDCC and WDCC estimates with bootstrap intervals.
- Reservoir triangle counting with main and auxiliary samples, including the tail both-aux case.
- Rolling-window RHAS drift alert with window, budget, seed, distance, and threshold.
- Deterministic report card and zero-JavaScript server-rendered page.
- Standard library only. No database, no JavaScript, no Python in the shipped product.

## Prerequisites

- Go 1.27 or newer.
- Network access for the one pinned public corpus download.
- No database or external service.

## Quick start

```sh
git clone <repository-url> graphpulse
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

Open `http://127.0.0.1:8080` for the report card. Stop the server with `Ctrl-C`.

`estimate` reads a plain or gzip edge file with two or three whitespace-separated fields per line,
`src dst [timestamp]`, and skips blank lines, `#` comments, and self-loops. Remove duplicate and
reversed-duplicate undirected edges before ingestion; the estimator does not deduplicate, so an exact
comparison against the deduplicating oracle is invalid on duplicate input. `--input -` reads from stdin,
but `--exact` requires a file. A missing pinned corpus exits 2 with the expected SHA-256 and the fetch
command.

## Measured results

Measured on 2026-12-05 on an Apple arm64 host with Go 1.27.4. These are our numbers, not paper numbers.

| Check | Result |
|---|---|
| `go test ./... -count=1` | pass |
| `bench` peak RSS on 1,999,945 synthetic edges | 88.9 MB against a 256 MB Budget RSS |
| 1M-edge estimator benchmark (`BenchmarkEstimateStream`) | 2.3 s, 52 MB allocated, 401,814 allocations (baseline 3.1 s, 177 MB, 5.58M allocations) |
| Public corpus, 14,484 canonical edges | NDCC RHAS 0.3469, WDCC RHAS 0.3806 |
| Injected drift, 699,945 edges, 100,000-edge windows | alert at window 5, distance 2.758 against threshold 0.20 |
| Report card regeneration | byte-identical across two runs |

The public estimate is an approximate one-pass result with intervals. RHAS compares it with the exact
distribution on the pinned graph. Budget RSS is the declared budget from `synthetic-10x`, not measured
RSS; `bench` reports measured peak RSS. The drift distance is a structural signal only.

## Development

```sh
gofmt -l .
go vet ./...
go build ./...
go test ./... -count=1
git config core.hooksPath .githooks
```

The pre-commit hook runs `gofmt` and `go vet`. CI runs format, vet, build, race-enabled tests, the
markdown allowlist, policy checks, report regeneration, and a byte-identical report-card check.

## Documentation

- [cmd/graphpulse](cmd/graphpulse/README.md): CLI commands and flags.
- [src](src/README.md): estimator, ingest, drift, report, web, and support packages.
- [spec](spec/README.md): clean-room spec, provenance, parameters, and corpora.
- [legal](legal/README.md): clean-room protocol, analyst kit, and gate evidence templates.
- [results](results/README.md): generated reports and regeneration rules.
- [scripts](scripts/README.md): pinned corpus fetch and SHA-256 verification.
- [tests](tests/README.md): public-seam regression suite.

## Claims and limits

This is a proof-of-concept release. Phase 0 legal and analyst gates are open; no protocol signature or
analyst interviews are claimed. The private repository may become public later, so its history is kept
clean.

GraphPulse reports approximate structural summaries with error bars. It does not identify an entity,
assign a fraud verdict, or prove misconduct. The reference paper is a preprint; VLDB 2027 acceptance is
unverified and not claimed. No exact reproduction of published numbers on different hardware or sampling
is claimed. The reference BOLIDE source and paper figures are not used; the clean-room boundary is in
`legal/clean-room-protocol.txt`.

## License

Apache-2.0. See [LICENSE](LICENSE).
