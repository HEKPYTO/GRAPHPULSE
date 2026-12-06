# operations

Deployment, capacity, compatibility, and recovery for GraphPulse. The CLI and
HTTP contract are in [cmd/graphpulse](../cmd/graphpulse/README.md). Release
artifacts and signature verification are in [release](../release/README.md).

## Supported deployment

- Prebuilt binaries: Linux amd64 and arm64, macOS amd64 and arm64, Windows amd64.
- Build from source with Go 1.27 or newer.
- No database, no external service, and no persistent state. The server reads
  one card file at startup.
- No built-in TLS or authentication. Bind to loopback and put a reverse proxy in
  front for remote access.

## Deploy

1. Download the release binary and verify it with [release](../release/README.md).
2. Create a service account and a pinned source directory.

```sh
sudo useradd --system --home /var/lib/graphpulse --shell /usr/sbin/nologin graphpulse
sudo git clone --branch v0.1.0 --depth 1 https://github.com/HEKPYTO/GRAPHPULSE.git /opt/graphpulse
sudo chown -R graphpulse:graphpulse /opt/graphpulse
sudo install -m 0755 graphpulse-v0.1.0-linux-amd64 /usr/local/bin/graphpulse
```

3. From `/opt/graphpulse`, fetch the pinned corpus and build the report card as
the service account.

```sh
cd /opt/graphpulse
sudo -u graphpulse ./scripts/fetch-corpus.sh
sudo -u graphpulse /usr/local/bin/graphpulse estimate \
  --corpus spec/corpus/public.toml --report results/trend.json --exact
sudo -u graphpulse /usr/local/bin/graphpulse drift \
  --inject spec/corpus/drift.toml --report results/drift.json
sudo -u graphpulse /usr/local/bin/graphpulse report --regen
```

`report --regen` reads `results/trend.json` and `results/drift.json` relative to
the working directory, so run it from `/opt/graphpulse`. It writes
`results/card.json` and `results/report.html`.

4. Install the unit.

```ini
[Unit]
Description=GraphPulse report server
After=network.target

[Service]
Type=simple
User=graphpulse
Group=graphpulse
ExecStart=/usr/local/bin/graphpulse serve \
  --card /opt/graphpulse/results/card.json \
  --addr 127.0.0.1:8080 \
  --log-format json
Restart=on-failure
RestartSec=5s
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadOnlyPaths=/opt/graphpulse/results/card.json

[Install]
WantedBy=multi-user.target
```

5. Start and probe.

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now graphpulse
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
curl -fsS http://127.0.0.1:8080/metrics | head
```

`/readyz` succeeds only after the card is loaded and the listener is bound.
`/metrics` exposes the request counters, in-flight gauge, card verdict, card
bins, goroutines, allocation bytes, and peak RSS when the platform reports it.

## Capacity envelope

Measured 2026-12-06 on an Apple M2 with Go 1.27.4:

| Check | Command | Result |
|---|---|---|
| Synthetic bench | `graphpulse bench --stream spec/corpus/synthetic-10x.toml` | 87.75 MB peak RSS, 256 MB budget, PASS |
| 1M-edge estimator | `go test -run '^$' -bench BenchmarkEstimateStream -benchmem -benchtime=3x ./tests` | 0.943 s/op, 58.2 MB/op, 401,807 allocs/op |
| Public corpus | `graphpulse estimate --corpus spec/corpus/public.toml --report results/trend.json --exact` | 14,484 edges, NDCC 0.3469, WDCC 0.3806 |
| Drift injection | `graphpulse drift --inject spec/corpus/drift.toml --report results/drift.json` | 699,945 edges, alert at window 5, distance 2.758 |
| Loopback serve | `ab -n 20000 -c 64 -k http://127.0.0.1:18080/` | 23,354 req/s, p99 6 ms, 0 failed, 22.8 MB RSS |

The serve number is a local loopback run with 64 concurrent clients. It is not
an internet-facing load test. The card is 6,247 bytes and every response is
served from memory.

Application caps are enforced before allocation or bind. The defaults are in
[spec/estimator.toml](../spec/estimator.toml) under `[resource]` and in
[cmd/graphpulse](../cmd/graphpulse/README.md): 100,000,000 input edges, 4 GiB
decompressed, 1 MiB per line, 2,000,000 tracked head and tail nodes, 2,000,000
reservoir edges, 1,000,000 neighbor degree, 100,000 drift windows, 5,000,000
exact edges, 1,000,000 exact nodes, 4 MiB card, 1,024 bins, 64 KiB headers, and
64 concurrent connections.

The exact oracle is offline-only because it keeps full adjacency. There is no
checkpoint format: replay means rerunning from edge 0 with the same seed.

## Failure and recovery

| Condition | Behavior | Recovery |
|---|---|---|
| Missing or invalid card | Exit 2 before bind, `card:` log | Regenerate with `report --regen` |
| Port already bound | Exit 1, `listen:` log | Change `--addr` or stop the other process |
| SIGINT or SIGTERM | Graceful drain, exit 0 | Start the unit again |
| Shutdown over deadline | Exit 1, `shutdown:` log | Inspect slow clients, raise `--shutdown-timeout` |
| Card read failure at start | Exit 2 | Restore the previous card |
| Stream over a cap | Exit 2 with a typed error | Split the stream or raise the cap deliberately |
| Drift window over cap | Exit 2, partial result may be returned | Reduce windows or raise the cap deliberately |
| No drift alert | Exit 1 | Expected negative result |
| Report write failure | Atomic write leaves the old file, exit 2 | Check disk and permissions |
| Restart mid-stream | New sequence from edge 0 | Replay with the same seed |

The server does not reload the card. Regenerate the card, restart the unit, and
check `/readyz`. Keep the previous binary and card for rollback.

## Compatibility and upgrade policy

GraphPulse uses Semantic Versioning. Before 1.0, a minor release may change CLI
flags, report fields, or configuration keys. Patch releases preserve them.
Breaking changes are listed in release notes with the replacement command or
field.

Stable surface:

- CLI commands and flags in [cmd/graphpulse](../cmd/graphpulse/README.md).
- HTTP `GET` and `HEAD` on `/`, `/healthz`, `/readyz`, and `/metrics`.
- Exit codes 0, 1, and 2 as documented.
- Card JSON fields covered by tests in [tests](../tests/README.md). The card
  carries `protocol_version`; the HTML page is presentation, not a machine API.
- Configuration keys in `spec/estimator.toml` and corpus TOML files.

Upgrade:

```sh
sudo systemctl stop graphpulse
sudo install -m 0755 graphpulse-v0.1.1-linux-amd64 /usr/local/bin/graphpulse
sudo -u graphpulse ./graphpulse report --regen
sudo systemctl start graphpulse
curl -fsS http://127.0.0.1:8080/readyz
```

There is no migration step: the binary has no persistent state and the report
is regenerated from pinned inputs. Roll back by restoring the previous binary
and card.

Supported release line: the latest `v0.1.x` release. Security support and
response targets are in [security](../security/README.md).

## Support boundaries

Verified: local benchmark and soak runs, loopback serve load, race and fuzz
coverage, reproducible builds, and the pinned public corpus.

Not verified: external users, internet-facing traffic, multi-hour live feeds,
the 100,000,000-edge upper bound, high-cardinality streams beyond the measured
envelope, checkpoint/resume, TLS termination, authentication, and multi-tenant
isolation. Do not claim those until they are measured or implemented.
