# estimator

`New` reserves four edge reservoirs from the fractions in `Config` and an
expected edge count. `AddEdge` updates head and tail node maps, counts closed
triangles from earlier samples, then classifies the edge into main or auxiliary
reservoirs. `Finish` applies the tail inverse correction, chooses the practical
tau, and returns geometric degree bins with NDCC, WDCC, and 200-resample
percentile intervals.

Head and tail triangle maps stay separate. Head counting needs at least one
non-closing edge in the head main sample. Tail counting includes both-main,
mixed, and both-auxiliary cases. A bin with no sampled nodes is invalid and has
no values in the JSON report. Tau is the largest degree with at least ten head
nodes, or zero when that set is empty.
