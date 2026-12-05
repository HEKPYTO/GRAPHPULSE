# ingest

`Open` reads plain or gzip edge files. Use `-` to read stdin. Each nonblank,
noncomment line has two or three whitespace-separated fields: source node,
destination node, and optional timestamp. Both node IDs are unsigned 64-bit
integers. Negative timestamps are valid; NaN and Inf are rejected. Line endings
may be LF or CRLF, and a final newline is optional.

`Next` skips self-loops and counts them in `Skipped`. SHA-256 is computed over
the raw input bytes before gzip decompression, including all gzip members. The
digest is published only after a clean end of stream (`Exhausted` is true);
early `Close`, parse, limit, and I/O errors leave it zero. Checksum and
truncation errors are reported by `Next`, not by `Close`.

`Limits` bounds `MaxEdges`, decompressed `MaxBytes`, and `MaxLineBytes`. Byte
limits count decompressed bytes, never compressed bytes. Exceeding a limit
returns a structured error instead of allocating unbounded buffers. Zero
`MaxBytes` uses the 4 GiB default. Zero `MaxEdges` disables that edge limit; a
nonpositive `MaxLineBytes` uses the 1 MiB default. `Open` uses `DefaultLimits`;
`OpenWithLimits` applies caller limits to a path; `OpenReader` applies them to
an injected `io.ReadCloser`.

Errors are `*ingest.Error` with `Path`, `Line`, `Offset` (a decompressed-byte
offset), `Kind` (`parse`, `limit`, `io`, or `checksum`), `Token` (at most 48
bytes), and the wrapped cause. `errors.Is` matches `ErrParse`, `ErrLimit`,
`ErrIO`, and `ErrChecksum`. `Peek` and read failures carry path context; a
clean short stream of zero or one byte is still plain text.

Consecutive gzip members are decoded as one concatenated stream, matching the
standard-library gzip reader. A corrupt second member or a bad CRC after the
last member fails with path context; the digest is withheld until every member
reaches clean EOF.

`estimate` derives `MaxEdges` from `[graph] edges` and uses 4 GiB `MaxBytes`
and 1 MiB `MaxLineBytes`. For file input the declared edge count is exact:
more edges fail on the ingest edge limit, and fewer at clean EOF exit 2 with
`edge count mismatch`. With `--input -` the declared count is a cap only: more
edges still fail, while fewer print a stderr count warning and succeed.
`--exact` is refused above 5,000,000 declared edges or 1,000,000 declared
nodes.

Input contract: the stream must be a simple graph. Duplicate edges are rejected
by this contract and are not deduplicated by the reader. Send only unique
undirected pairs, once each.
