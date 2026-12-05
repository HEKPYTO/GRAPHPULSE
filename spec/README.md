# spec

This directory holds the clean-room fact record for the estimator.

- `estimator-spec.txt` is the clean-room fact note. It records algorithm facts
  extracted from allowed paper text only. Each `Fnnn` fact is a fact, not source
  code, a figure, or a notebook excerpt.
- `provenance.txt` maps each fact to its paper location as `Pnnn` and records
  the source HTML SHA-256:
  `585339e658d711cbe8b3ab24501f88588e8f4f8f4d945e45119a62e8161ecfc9`.
  The HTML was fetched on 2026-12-05. No paper figure or BOLIDE source was used.

## Configuration

`estimator.toml` is the default configuration. Its `p_tail = 0.005` follows the
small-constant suggestion in fact F062. A corpus config may override `p_tail`
with the scaled value `0.05 * nodes / edges` from fact F058. Fact F058 also
gives the default `p_head = 0.2` and the four reservoir budgets used here.

`tau_min_nodes = 10`, `rhas_delta = 0.1`, and `rhas_eta = 0.001` are local
estimator and RHAS settings. The drift threshold in `corpus/drift.toml` is a
calibration value, not a constant from the paper.

## Corpora and generated output

See `corpus/README.md` for the three corpus configs, the public graph
checksums, and the fetch step. The public corpus is canonicalized to undirected
unique edges: self-loops are dropped, edge endpoints are sorted, duplicates are
removed, and the result is sorted. The raw download is verified by
`scripts/fetch-corpus.sh` before and after canonicalization. Raw edge data is
never committed.

The generated calibration report is described in `results/README.md`. It is
not a paper result and not gate evidence.
