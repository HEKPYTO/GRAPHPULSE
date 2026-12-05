# scripts

`fetch-corpus.sh` prepares the public corpus for reproducible runs. Run it from
the repository root:

```sh
scripts/fetch-corpus.sh
```

It downloads `https://snap.stanford.edu/data/ca-GrQc.txt.gz` to
`data/ca-GrQc.txt.gz` and verifies raw SHA-256
`a254442cdf5d684712578b630c2e0d7543518ab154ef2341cabb607572ce7230`. It then
drops self-loops, orders edge endpoints, removes duplicates, and writes the
undirected unique edge stream to `data/ca-GrQc.edges`. The clean output must
match SHA-256
`932060824ffa7c8e6b53a131919afef2461875a45a287e78b1b4762372c6a6a1`. A
checksum mismatch fails the script before either file is moved into place.

Both output paths are under `data/`. Raw data is never committed.
