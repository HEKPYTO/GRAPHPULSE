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
exits 2 with the expected SHA-256 and the fetch command. `bench` exits 1 when
peak RSS exceeds the corpus budget.

`report --regen` reads `results/trend.json` and `results/drift.json`, writes `results/card.json` and `results/report.html`, and exits 1 when the card verdict is `FAIL`. `serve` renders the card from JSON and serves it at `/` with no JavaScript.

`drift` generates a deterministic BA stream with wedge closure, emits an alert
record with exactly the report-card fields, and exits 0 on alert, 1 without an
alert, or 2 on config and usage errors.
