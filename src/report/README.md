# report

Builds the deterministic release card from an estimate report and a drift report.

`Build(version, trend, drift, budgetRSSMB)` sorts bins, carries input, memory, window, seed, RHAS, and alert fields, and sets `PASS` only when the alert fired, the alert distance is finite and exceeds a positive finite threshold, budget RSS is finite and positive, input SHA-256 is present, trend and window edge counts and budgets are positive, the edge span is ordered, at least one bin is valid with `lower < upper`, finite values and ordered intervals in [0,1], and both RHAS values are finite in [0,0.5]. Every `FAIL` lists explicit reasons.

The card has no timestamps, map iteration, or absolute paths, so regeneration from the same inputs is byte-identical.
