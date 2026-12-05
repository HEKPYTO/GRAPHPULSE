package ingest

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"hash"
	"io"
	"os"
	"strconv"
	"strings"
)

type Edge struct {
	Src uint64
	Dst uint64
}

type Reader struct {
	SHA256  [32]byte
	Edges   uint64
	Skipped uint64

	hasher hash.Hash
	source io.Reader
	close  func() error
	lines  *bufio.Scanner
}

type hashingReader struct {
	source io.Reader
	hasher hash.Hash
}

func (r *hashingReader) Read(p []byte) (int, error) {
	n, err := r.source.Read(p)
	if n > 0 {
		_, _ = r.hasher.Write(p[:n])
	}
	return n, err
}

func Open(path string) (*Reader, error) {
	var input io.ReadCloser
	if path == "-" {
		input = io.NopCloser(os.Stdin)
	} else {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		input = file
	}

	hasher := sha256.New()
	buffered := bufio.NewReader(&hashingReader{source: input, hasher: hasher})
	reader := &Reader{
		hasher: hasher,
		source: buffered,
		close:  input.Close,
	}

	magic, _ := buffered.Peek(2)
	if len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		decompressed, err := gzip.NewReader(buffered)
		if err != nil {
			_ = input.Close()
			return nil, err
		}
		reader.source = decompressed
		reader.close = func() error {
			first := decompressed.Close()
			second := input.Close()
			if first != nil {
				return first
			}
			return second
		}
	}

	reader.lines = bufio.NewScanner(reader.source)
	reader.lines.Buffer(make([]byte, 64*1024), 1024*1024)
	return reader, nil
}

func (r *Reader) Next() (Edge, bool, error) {
	for r.lines.Scan() {
		line := strings.TrimSpace(r.lines.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 && len(fields) != 3 {
			return Edge{}, false, fmt.Errorf("expected two or three fields, got %d", len(fields))
		}
		src, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return Edge{}, false, fmt.Errorf("invalid source %q", fields[0])
		}
		dst, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return Edge{}, false, fmt.Errorf("invalid destination %q", fields[1])
		}
		if len(fields) == 3 {
			if _, err := strconv.ParseFloat(fields[2], 64); err != nil {
				return Edge{}, false, fmt.Errorf("invalid timestamp %q", fields[2])
			}
		}
		if src == dst {
			r.Skipped++
			continue
		}
		r.Edges++
		return Edge{Src: src, Dst: dst}, true, nil
	}
	if err := r.lines.Err(); err != nil {
		return Edge{}, false, err
	}
	copy(r.SHA256[:], r.hasher.Sum(nil))
	return Edge{}, false, nil
}

func (r *Reader) Close() error {
	copy(r.SHA256[:], r.hasher.Sum(nil))
	return r.close()
}
