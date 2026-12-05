# corpus

Three pinned configs drive estimator runs. They contain metadata and seeds,
not raw graph data.

## public.toml

SNAP ca-GrQc, a public collaboration network.

- URL: `https://snap.stanford.edu/data/ca-GrQc.txt.gz`
- Raw SHA-256: `a254442cdf5d684712578b630c2e0d7543518ab154ef2341cabb607572ce7230`
- Clean SHA-256: `932060824ffa7c8e6b53a131919afef2461875a45a287e78b1b4762372c6a6a1`
- Local fetch: run `scripts/fetch-corpus.sh` from the repository root.
- Output paths: `data/ca-GrQc.txt.gz` (raw) and `data/ca-GrQc.edges` (clean).
- Canonical form: undirected unique edges, 5,242 nodes and 14,484 edges.
- Estimator seed: 42. This corpus overrides `p_tail` with `0.02`.

The script verifies the raw download against the raw SHA-256, canonicalizes the
graph, then verifies the clean output against the clean SHA-256 before writing
either file. Raw data is never committed; `/data/` is denied in `.gitignore`.

## synthetic-10x.toml

Barabasi-Albert stream used for the memory profile. The 10x definition is ten
times the edge volume of the 200,000-edge base, that is a 2,000,000-edge stream.
The pinned config uses 200,000 nodes, `attach = 10`, and `seed = 7`, which yields
1,999,945 edges after duplicate removal. It sets `max_rss_mb = 256` and keeps
the default `p_tail = 0.005`.

## drift.toml

Barabasi-Albert stream used for drift calibration. It uses 50,000 nodes,
500,000 edges, `attach = 10`, and `seed = 11`. Windows hold 25,000 edges with
4 baseline windows. The drift injection uses `degree_low = 20`,
`degree_high = 80`, `wedge_pairs = 20,000`, and `seed = 12`, with estimator
`seed = 42`. The `threshold = 0.20` is a calibration value, not a paper
constant, and it is not a demand or adoption claim.
