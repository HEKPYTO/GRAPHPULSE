# report

Builds the deterministic release card from an estimate report and a drift report.

`Build(version, trend, drift, declaredRSSMB)` sorts bins, carries input, memory, window, seed, RHAS, and alert fields, and sets `PASS` only when the alert fired, the alert distance exceeds its threshold, and both RHAS values are finite and at most 0.5. Every `FAIL` lists explicit reasons.

The card has no timestamps, map iteration, or absolute paths, so regeneration from the same inputs is byte-identical.
