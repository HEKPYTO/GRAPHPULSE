# graphpulse

The CLI has six commands.

```sh
graphpulse version
graphpulse estimate --corpus spec/corpus/public.toml --report results/trend.json
graphpulse drift --inject spec/corpus/drift.toml --report results/drift.json
graphpulse bench --stream spec/corpus/synthetic-10x.toml
graphpulse report --regen
graphpulse serve --card results/card.json --addr 127.0.0.1:8080
```

`estimate` accepts `--input` to override the corpus path and `--exact` to add
exact bins and RHAS distances. `--input -` reads edges from stdin; `--exact`
requires a file because the oracle rereads the input. A missing pinned input
exits 2 with the expected SHA-256 and the fetch command. For file input, the
declared `[graph]` edge count is exact: more edges fail on the ingest edge
limit, fewer fail at clean EOF with `edge count mismatch` and exit 2. For
`--input -`, the declared count is a cap only; fewer edges print a stderr
warning and succeed.

`version` prints `graphpulse <version>`. Release builds inject the version with
`-ldflags -X main.version=...`. `bench` exits 1 when peak RSS exceeds the corpus
budget or a peak sample is unavailable; the JSON verdict is `FAIL` in both cases.

`report --regen` reads `results/trend.json` and `results/drift.json`, writes `results/card.json` and `results/report.html`, and exits 1 when the card verdict is `FAIL`. `serve` renders the card from JSON and serves it at `/` with no JavaScript.

`drift` generates a deterministic BA stream with wedge closure, emits an alert
record with exactly the report-card fields, and exits 0 on alert, 1 without an
alert, or 2 on config and usage errors.

Declared-size caps fail closed with exit 2 before any input open or stream
allocation. `estimate` rejects more than 100000000 `[graph]` edges; `bench`
and `drift` reject more than 100000000 edges or 10000000 nodes; `drift` also
rejects `[window]` edges above 10000000 and `baseline_windows` above 1000.

## Serve flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `--card FILE` | `results/card.json` | Card JSON to render at startup |
| `--addr ADDRESS` | `127.0.0.1:8080` | TCP listen address |
| `--max-card-bytes N` | `4194304` (4 MiB) | Card JSON size cap |
| `--max-connections N` | `64` | Simultaneous accepted connections |
| `--shutdown-timeout D` | `10s` | Graceful shutdown deadline |
| `--log-format json\|text` | `json` | Structured log encoding on stderr |
| `--log-level LEVEL` | `info` | `debug`, `info`, `warn`, or `error` |

The server also fixes `MaxHeaderBytes` at 64 KiB and rejects cards with more
than 1024 bins. Cards with unknown JSON fields, an invalid verdict, or a size
over the cap exit 2 before any bind, with a structured `card:` log on stderr.

## Endpoints

| Path | GET | HEAD | Notes |
| --- | --- | --- | --- |
| `/` | rendered card HTML | same length, empty body | Byte-for-byte unchanged from `web.Render` |
| `/metrics` | Prometheus text | empty body | `text/plain; version=0.0.4; charset=utf-8` |
| `/healthz` | `ok` | empty body | Liveness |
| `/readyz` | `ok` | empty body | Readiness after card load and bind |

Any other method gets 405 with `Allow: GET, HEAD`. Any other path gets 404.
No query string, request body, or header value other than the generated
`X-Request-ID` is logged. Every response sets that ID plus `nosniff`,
`no-referrer`, and a restrictive content security policy.

## Metrics

`graphpulse_build_info{version=...}`, `graphpulse_start_time_seconds`,
`graphpulse_http_requests_in_flight`,
`graphpulse_http_requests_total{method,path,status}`,
`graphpulse_http_response_bytes_total{method,path,status}`,
`graphpulse_card_verdict{verdict="PASS"|"FAIL"}`,
`graphpulse_card_bins`, `graphpulse_goroutines`, `graphpulse_alloc_bytes`, and
`graphpulse_peak_rss_bytes` (omitted when the platform cannot report it).
Unknown paths are bucketed as `path="other"` to keep label cardinality bounded.
`runtime.ReadMemStats` runs only inside the `/metrics` handler.

## Shutdown contract

`net.Listen` runs before the serving log, so bind failure logs `listen:` and
exits 1 with no serving log. SIGINT or SIGTERM cancels the server context and
calls `http.Server.Shutdown` with `--shutdown-timeout`. In-flight responses
finish before exit; the listener stops accepting immediately. A clean shutdown
logs `shutdown complete` and exits 0. `http.ErrServerClosed` also exits 0.
A shutdown that exceeds the deadline logs `shutdown:` and exits 1.

## Capacity and failure table

| Condition | Behavior | Exit |
| --- | --- | --- |
| Port already bound | `listen:` log, no serving log | 1 |
| Card over `--max-card-bytes` | `card:` log before bind | 2 |
| Unknown card field | `card:` log before bind | 2 |
| Verdict not PASS or FAIL | `card:` log before bind | 2 |
| More than 1024 bins | `card:` log before bind | 2 |
| Request header over 64 KiB | `431` from `net/http` | request only |
| More than `--max-connections` clients | Extra connections queue in the listen backlog | request only |
| Read or write over 10s, idle over 60s | Connection closed by `http.Server` | request only |
| SIGINT or SIGTERM | Shutdown within `--shutdown-timeout` | 0 |
| Shutdown deadline exceeded | `shutdown:` log | 1 |
