# verification

Every public claim in this repository maps to a command, test, or committed
artifact. Run the commands from the repository root with Go 1.27 or newer.

## Reproduce the pinned corpus

```sh
./scripts/fetch-corpus.sh
go build -o graphpulse ./cmd/graphpulse
./graphpulse estimate --corpus spec/corpus/public.toml --report results/trend.json --exact
./graphpulse drift --inject spec/corpus/drift.toml --report results/drift.json
./graphpulse report --regen
```

Expected:

```text
wrote data/ca-GrQc.txt.gz and data/ca-GrQc.edges
estimate ca-GrQc edges=14484 bins=6 rhas=ndcc=0.3468956086951009 wdcc=0.3806095409905492
drift edges=699945 windows=6 fired=true window=5 distance=2.7583734116672844 threshold=0.2
report verdict=PASS reasons=0 card=results/card.json html=results/report.html
```

The fetch step checks both the raw download and the canonical edge file:

```text
raw   SHA-256 a254442cdf5d684712578b630c2e0d7543518ab154ef2341cabb607572ce7230
clean SHA-256 932060824ffa7c8e6b53a131919afef2461875a45a287e78b1b4762372c6a6a1
```

`results/trend.json` records the clean SHA and `results/card.json` records the
same value. A report regeneration is deterministic; CI runs
`report --regen` and fails on any diff in `results/`.

## Claims and evidence

| Claim | Evidence |
|---|---|
| One pass over the stream, no full edge retention | `tests/estimator_test.go`, `tests/hardening_test.go`, `src/estimator` |
| Binned NDCC and WDCC with bootstrap intervals | `results/trend.json`, `results/card.json`, `tests/estimator_test.go` |
| Drift alert with window, budget, seed, and distance | `results/drift.json`, `tests/drift_test.go` |
| Zero JavaScript in the served page | `tests/web_test.go`, `src/web`, CI policy check |
| Fail-closed resource caps | `tests/cli_test.go`, `tests/hardening_test.go`, `spec/estimator.toml` |
| Server endpoints, caps, and shutdown | `tests/serve_test.go`, `cmd/graphpulse/README.md` |
| Race, fuzz, and soak coverage | `.github/workflows/ci.yml`, `tests/fuzz_test.go`, `tests/soak_test.go` |
| Reproducible build | `scripts/reproducible-build.sh`, CI `reproducible` job |
| Signed checksums | `.github/workflows/release.yml`, `release/README.md` |
| Clean linear history | `git log --oneline --graph` |
| Pinned public corpus | `scripts/fetch-corpus.sh`, `spec/corpus/public.toml`, `results/trend.json` |

## Measured runs

Host: Apple M2, macOS arm64, Go 1.27.4. Date: 2026-12-06.

| Check | Command | Result |
|---|---|---|
| Format, vet, build | `gofmt -l . && go vet ./... && go build ./...` | no output, pass |
| Tests | `go test ./... -count=1` | pass, 97 s |
| Race tests | `go test -race -short ./... -count=1` | pass |
| Synthetic bench | `graphpulse bench --stream spec/corpus/synthetic-10x.toml` | 87.75 MB peak RSS, PASS |
| Estimator benchmark | `go test -run '^$' -bench BenchmarkEstimateStream -benchmem -benchtime=3x ./tests` | 0.943 s/op, 58.2 MB/op, 401,807 allocs/op |
| Serve load | `ab -n 20000 -c 64 -k http://127.0.0.1:18080/` | 23,354 req/s, p99 6 ms, 0 failed |
| Serve memory | `ps -o rss= -p <pid>` after load | 22.8 MB |
| Reproducible build | `./scripts/reproducible-build.sh` | identical SHA-256 |

## Unverified

No external users, internet-facing load, 100,000,000-edge run, high-cardinality
stream beyond the measured envelope, checkpoint/resume, TLS termination,
authentication, or multi-tenant isolation has been verified. Those are support
boundaries, not claims.
