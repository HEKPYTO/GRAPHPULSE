# mem

`PeakRSSBytes` reports peak resident set size for the current process. The macOS
file uses the byte value from `getrusage`; the Linux file converts kilobytes to
bytes. Each file has a Go build tag, so only the host variant is compiled.
