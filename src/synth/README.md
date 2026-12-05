# synth

`BA.Generate` emits a deterministic Barabasi-Albert stream. The first
`Attach + 1` nodes form a clique. Each later node attaches to `Attach` distinct
existing nodes chosen with probability proportional to degree. A Fenwick tree
holds degree weights, and a seeded PCG selects targets. Generation stops at the
`Edges` cap.
