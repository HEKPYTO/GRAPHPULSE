# drift

Rolling-window RHAS monitor. It resets the estimator every `window.edges` edges, averages the first
`window.baseline_windows` distributions, and raises an alert at the first later window whose NDCC or
WDCC RHAS distance exceeds the configured threshold. The alert records the window, edge span, budget,
seed, distance, threshold, and a no-entity-verdict warning.
