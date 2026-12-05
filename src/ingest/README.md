# ingest

`Open` reads plain or gzip edge files. Use `-` to read stdin. Each nonblank,
noncomment line has two or three whitespace-separated fields: source node,
destination node, and optional timestamp. Both node IDs are unsigned 64-bit
integers.

`Next` skips self-loops and counts them in `Skipped`. SHA-256 is computed over
the raw input bytes before gzip decompression and is available after the stream
is exhausted or the reader is closed.

Input contract: the stream must be a simple graph. Duplicate edges are rejected
by this contract and are not deduplicated by the reader. Send only unique
undirected pairs, once each.
