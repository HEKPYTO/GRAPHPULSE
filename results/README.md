# results

`trend.json` is a generated calibration report, not a hand-written result and
not a paper result. It records one run of the one-pass estimator over the
canonical public corpus.

## Provenance

The report was generated with:

```sh
./graphpulse estimate --corpus spec/corpus/public.toml --report results/trend.json
```

Its inputs are pinned by committed files: `spec/corpus/public.toml` names the
graph, the seed, and `p_tail = 0.02`; `spec/estimator.toml` supplies the default
parameters; `scripts/fetch-corpus.sh` verifies the clean corpus SHA-256
`932060824ffa7c8e6b53a131919afef2461875a45a287e78b1b4762372c6a6a1`.

`trend.json` records those values plus `edges`, `skipped`, `budget_edges`,
`tau`, estimated `bins` with intervals, `rhas`, and `exact_bins`. It is a
repository-local calibration run, not a published benchmark.

## Report card

`card.json`, `drift.json`, and `report.html` are generated from committed
inputs: the pinned config, the verified corpus SHA-256, seeds, and estimator
code. Regenerate them with `./graphpulse report --regen`; do not edit generated
files by hand.
