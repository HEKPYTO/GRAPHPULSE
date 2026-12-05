# drift

Rolling-window RHAS monitor. It resets the estimator every `window.edges` edges, averages the first `window.baseline_windows` distributions, and raises an alert at the first later window whose NDCC or WDCC RHAS distance exceeds the configured threshold. The alert records the window, edge span, budget, seed, distance, threshold, and a no-entity-verdict warning.

`Window.Edges` is the raw emitted edge count in `[StartEdge, EndEdge]`, including self loops. The estimator count can be lower because it ignores self loops. The window is retained only when that raw span fills the configured window; a partial tail is skipped.

## Limits and failure modes

- `MaxWindows` defaults to 100,000. `Monitor` returns `ErrWindowLimit` instead of retaining another window past the cap. Completed windows stay in the returned partial result.
- `WindowEdges`, `BaselineWindows`, and `MaxWindows` are validated against `MaxInt`. `ErrWindowOverflow` is returned for values that would overflow window bookkeeping. The uint64 edge counter uses `estimator.IncrementEdgeCount` and fails with `estimator.ErrEdgesOverflow`.
- Estimator limits apply to each live window and are documented in `src/estimator/README.md`. An estimator error stops the stream and is returned.
- Zero `MaxWindows` selects the default; negative values return `ErrWindowOverflow` during validation.
- A baseline-only stream succeeds when it has at least `BaselineWindows` complete windows. It produces no post-baseline alert. An all-self-loop stream produces full windows with empty bin maps.

Memory is `O(MaxWindows)` window records plus one live estimator. Each record holds a small map per degree bin; the live estimator is bounded by its own tracked-node and budget caps.

There is no checkpoint or resume path. Replay restarts from edge 0. The same config and stream seed produce byte-identical results.
