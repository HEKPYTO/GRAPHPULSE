# tests

Regression tests cover the estimator, ingest, RHAS, and CLI seams. Run them with
`go test ./... -count=1` from the repository root.

Stable fuzz targets for CI: `FuzzReader`, `FuzzGzip`, `FuzzEstimator`, and
`FuzzDrift`. Run one with
`go test -run '^$' -fuzz '^FuzzGzip$' -fuzztime=5s ./tests`.

Soak tests skip under `-short`. `TestSoakSustainedStream` runs 5,000,000 edges
by default and caps `GRAPHPULSE_SOAK_EDGES` at 20,000,000. Use `scripts/soak.sh
[edges]` to run both soak tests; `SOAK_TIMEOUT` sets the `go test` timeout.
