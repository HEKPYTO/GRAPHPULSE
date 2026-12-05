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

## Limits

Zero in a limit field selects the default. Config wiring must reject negative
or invalid values before `New` is called.

- `MaxTrackedNodes` defaults to 2,000,000 entries in each of the four node
  maps: head degrees, head triangles, tail counts, and tail triangles. The
  combined total is at most 8,000,000 entries.
- `MaxBudgetEdges` defaults to 2,000,000 pairs across all four reservoirs.
  Budgets are reduced proportionally when their sum exceeds the cap. Slice
  preallocation is capped at 4,096 pairs per reservoir, so a hostile `mHint`
  cannot allocate the full budget before the first edge arrives.
- `MaxDegree` defaults to 1,000,000 for tracked node degrees and for reservoir
  neighbor degrees.

Memory is bounded by roughly 4 x `MaxTrackedNodes` map entries plus
`MaxBudgetEdges` stored pairs and at most two neighbor keys per stored pair.
Self loops are ignored and do not consume these limits.

## Failure modes

`AddEdgeChecked` checks new tracked-node keys and neighbor degrees before any
work. It returns `ErrTrackedNodes` or `ErrDegree` when a limit would be
exceeded. The first error is sticky and is also returned by `Err()`. `AddEdge`
calls `AddEdgeChecked` and records the first error without returning it.
`ErrBudget` is the typed error for callers that reject a configured budget;
proportional clamping itself is not an edge error. `IncrementEdgeCount`
returns `ErrEdgesOverflow` at the uint64 edge counter limit. `Finish` stays
callable after a limit and reports the accepted edge count and the actual
`BudgetEdges`.

Reservoir neighbor maps keep reference counts, so duplicate and reversed
edges never corrupt adjacency or underflow on eviction. The exact oracle
dedups edges; repeated edges can still inflate the estimate. This is expected
for streams that contain duplicates.

There is no checkpoint or resume path. Replay restarts from edge 0.

## Stats

`Stats()` returns a read-only snapshot: head and tail node map sizes, head and
tail triangle map sizes, total reservoir budget, and accepted edge count. It
leaves estimator state unchanged. Fuzz and soak tests use it to check that
state stays within configured caps.

`scripts/soak.sh [edges]` runs the sustained and duplicate-skewed soak tests.
The sustained test defaults to 5,000,000 edges and caps
`GRAPHPULSE_SOAK_EDGES` at 20,000,000; `SOAK_TIMEOUT` sets the test timeout.
