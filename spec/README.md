# spec

This directory holds the estimator fact record.

- `estimator-spec.txt` is the fact note. It records algorithm facts extracted
  from the published paper text. Each `Fnnn` fact is a fact, not source code, a
  figure, or a notebook excerpt.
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

`[resource]` sets hard estimator caps: `max_tracked_nodes`,
`max_budget_edges`, and `max_degree`. The defaults in `estimator.toml` are
2000000, 2000000, and 1000000. Every supplied value must be positive. An
input past a cap fails closed with exit code 2 and an `estimator:` message;
exact mode also caps oracle nodes, edges, and degree.

The CLI also caps declared sizes before opening input or allocating a stream:
100000000 edges for `estimate`, `bench`, and `drift`; 10000000 nodes for
`bench` and `drift`; 10000000 window edges and 1000 baseline windows for
`drift`. An over-limit config exits 2 with a `corpus config:` message.

## Corpora and generated output

See `corpus/README.md` for the three corpus configs, the public graph
checksums, and the fetch step. The public corpus is canonicalized to undirected
unique edges: self-loops are dropped, edge endpoints are sorted, duplicates are
removed, and the result is sorted. The raw download is verified by
`scripts/fetch-corpus.sh` before and after canonicalization. Raw edge data is
never committed.

The generated calibration report is described in `results/README.md`. It is
a repository-local calibration run, not a paper result.
