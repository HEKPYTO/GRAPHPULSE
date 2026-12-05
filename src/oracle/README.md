# oracle

`Load` materializes a graph from an edge file with no limits, preserving the
existing test and calibration behavior. `LoadLimited(path, maxNodes, maxEdges,
maxDegree)` enforces caps while reading. Zero in any cap means unlimited for
that cap.

`maxEdges` counts raw input edges including duplicates, so a hostile file
cannot force unbounded read work through repeated edges. `maxNodes` counts
distinct endpoints. `maxDegree` bounds the neighbor count of every endpoint
before an edge is admitted. Oversized or over-degree graphs fail with the
typed sentinels `ErrNodeLimit`, `ErrEdgeLimit`, or `ErrDegreeLimit`. The reader
is closed on every failure path.

`Bins` computes exact NDCC and WDCC for geometric degree bins. This package is
an offline calibration tool for RHAS comparisons. It is not used on the
streaming path.

Memory is `O(maxNodes + uniqueEdges)` adjacency entries: each undirected edge
is stored in both endpoint sets, so the map holds at most `2 x uniqueEdges`
neighbor keys. Duplicate edges do not add adjacency entries.

There is no checkpoint or resume path. Replay restarts from edge 0.
