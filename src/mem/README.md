# mem

`PeakRSSBytes` returns `(bytes, ok)`. The boolean is false when the host cannot
report peak resident set size; the value is then zero and callers must fail
closed instead of reading zero as a small measurement. Linux reads `getrusage`
in kilobytes and converts to bytes, macOS returns its byte value, and other
platforms return `(0, false)` so cross-compilation stays available.

`graphpulse bench` exits 1 with `verdict=FAIL` when either peak sample is
unavailable, including on unsupported platforms.
