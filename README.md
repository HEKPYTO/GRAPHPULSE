[![Go 1.27](https://img.shields.io/badge/Go-1.27-blue)](https://go.dev/)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Status: research](https://img.shields.io/badge/status-research-yellow)](README.md)

GraphPulse is a bounded-memory, one-pass monitor for graph-structure drift: it reads a stream of graph updates once, keeps memory bounded by design, and reports when the structure changes. It is inspired by BOLIDE (arXiv:2609.23489v1, preprint).

Status: Phase 1 estimator core. Drift, report cards, and web serving are not implemented.

## Features

- One-pass graph update ingestion with bounded memory
- Drift estimates reported with error bars
- Streaming reports without retaining the full graph
- A small CLI for runs and version information

## Prerequisites

- Go 1.27 or newer

## Quick start

```sh
cd GRAPHPULSE
go build -o graphpulse ./cmd/graphpulse
./graphpulse version
./graphpulse estimate --corpus spec/corpus/public.toml --report results/trend.json
./graphpulse bench --stream spec/corpus/synthetic-10x.toml
```

## Development

```sh
gofmt -l .
go vet ./...
go build ./...
go test ./...
git config core.hooksPath .githooks
```

## Documentation

- [README.md](README.md): project overview, status, and commands.

## Claims and limits

GraphPulse targets approximations with error bars, not entity-level fraud verdicts. No VLDB 2027 acceptance is claimed, and first-mover status is unconfirmed.

## License

Apache-2.0. See [LICENSE](LICENSE).
