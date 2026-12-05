# observability

`Metrics` holds atomic request counters and renders Prometheus text using only
the standard library. Construct it once with the build version, set the card
facts, then use the same value as an `http.Handler` for `/metrics`.

```go
metrics := observability.New(version)
metrics.SetCard(card.Verdict, len(card.Bins))
mux.Handle("/metrics", metrics)
```

Call `Begin` on request entry and `Complete` on exit with method, path, status,
and response bytes. Callers should bucket unknown paths into a small fixed set
before calling `Complete`, and should call `Complete` in a `defer` so panics
cannot leave the in-flight gauge stuck.

The handler sends `Content-Type: text/plain; version=0.0.4; charset=utf-8`.
It reads `runtime.MemStats` only while serving a scrape, never in `Complete`.

| Metric | Type | Labels |
| --- | --- | --- |
| `graphpulse_build_info` | gauge | `version` |
| `graphpulse_start_time_seconds` | gauge | none |
| `graphpulse_http_requests_in_flight` | gauge | none |
| `graphpulse_http_requests_total` | counter | `method`, `path`, `status` |
| `graphpulse_http_response_bytes_total` | counter | `method`, `path`, `status` |
| `graphpulse_card_verdict` | gauge | `verdict` (`PASS` or `FAIL`) |
| `graphpulse_card_bins` | gauge | none |
| `graphpulse_goroutines` | gauge | none |
| `graphpulse_alloc_bytes` | gauge | none |
| `graphpulse_peak_rss_bytes` | gauge | none, omitted when unavailable on the platform |

Label values are escaped for the Prometheus text format. Snapshots are sorted
so repeated scrapes produce stable output. `mem.PeakRSSBytes` supplies the peak
RSS gauge; a zero reading omits the series.
