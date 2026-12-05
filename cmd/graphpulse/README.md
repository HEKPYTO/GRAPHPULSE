# graphpulse

The CLI has three commands.

```sh
graphpulse version
graphpulse estimate --corpus spec/corpus/public.toml --report results/trend.json
graphpulse bench --stream spec/corpus/synthetic-10x.toml
```

`estimate` accepts `--input` to override the corpus path and `--exact` to add
exact bins and RHAS distances. `--input -` reads edges from stdin; `--exact`
requires a file because the oracle rereads the input. A missing pinned input
exits 2 with the expected SHA-256 and the fetch command. `bench` exits 1 when
peak RSS exceeds the corpus budget.
