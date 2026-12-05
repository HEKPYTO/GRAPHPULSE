package tests

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"graphpulse/src/ingest"
)

func gzipBytesForTest(t *testing.T, data []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return append([]byte(nil), buffer.Bytes()...)
}

func gzipSeed(data []byte) []byte {
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	_, _ = writer.Write(data)
	_ = writer.Close()
	return append([]byte(nil), buffer.Bytes()...)
}

func openBytesForTest(t *testing.T, name string, data []byte, limits ingest.Limits) *ingest.Reader {
	t.Helper()
	reader, err := ingest.OpenReader(name, io.NopCloser(bytes.NewReader(data)), limits)
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	return reader
}

func collectEdgesForTest(t *testing.T, reader *ingest.Reader) ([]ingest.Edge, error) {
	t.Helper()
	var edges []ingest.Edge
	for {
		edge, ok, err := reader.Next()
		if err != nil {
			return edges, err
		}
		if !ok {
			return edges, nil
		}
		edges = append(edges, edge)
	}
}

func sentinelForKind(kind ingest.ErrorKind) error {
	switch kind {
	case ingest.KindParse:
		return ingest.ErrParse
	case ingest.KindLimit:
		return ingest.ErrLimit
	case ingest.KindChecksum:
		return ingest.ErrChecksum
	default:
		return ingest.ErrIO
	}
}

func checkIngestError(t *testing.T, err error, kind ingest.ErrorKind, path string, text string) *ingest.Error {
	t.Helper()
	var structured *ingest.Error
	if !errors.As(err, &structured) {
		t.Fatalf("error %v is not *ingest.Error", err)
	}
	if structured.Kind != kind {
		t.Fatalf("kind = %v, want %v (%v)", structured.Kind, kind, err)
	}
	if structured.Path != path {
		t.Fatalf("path = %q, want %q", structured.Path, path)
	}
	if !errors.Is(err, sentinelForKind(kind)) {
		t.Fatalf("errors.Is failed for kind %v: %v", kind, err)
	}
	if text != "" && !strings.Contains(err.Error(), text) {
		t.Fatalf("error %q missing %q", err, text)
	}
	return structured
}

func TestReaderHostileLines(t *testing.T) {
	cases := []struct {
		name      string
		data      string
		wantEdges int
		wantKind  ingest.ErrorKind
		wantText  string
		wantLine  uint64
	}{
		{name: "no final newline", data: "1 2", wantEdges: 1},
		{name: "crlf", data: "1 2\r\n3 4\r\n", wantEdges: 2},
		{name: "negative timestamp", data: "1 2 -1.5\n", wantEdges: 1},
		{name: "max ids", data: "18446744073709551615 18446744073709551614\n", wantEdges: 1},
		{name: "one field", data: "1\n", wantKind: ingest.KindParse, wantText: "expected two or three fields", wantLine: 1},
		{name: "four fields", data: "1 2 3 4\n", wantKind: ingest.KindParse, wantText: "expected two or three fields", wantLine: 1},
		{name: "overflow id", data: "18446744073709551616 2\n", wantKind: ingest.KindParse, wantText: "invalid source", wantLine: 1},
		{name: "nan timestamp", data: "1 2 NaN\n", wantKind: ingest.KindParse, wantText: "invalid timestamp", wantLine: 1},
		{name: "inf timestamp", data: "1 2 Inf\n", wantKind: ingest.KindParse, wantText: "invalid timestamp", wantLine: 1},
		{name: "negative inf timestamp", data: "1 2 -Inf\n", wantKind: ingest.KindParse, wantText: "invalid timestamp", wantLine: 1},
		{name: "embedded nul", data: "1\x00 2\n", wantKind: ingest.KindParse, wantText: "invalid source", wantLine: 1},
		{name: "invalid utf8", data: "1 \xff\n", wantKind: ingest.KindParse, wantText: "invalid destination", wantLine: 1},
		{name: "error on third line", data: "# comment\n1 2\nbad line\n", wantEdges: 1, wantKind: ingest.KindParse, wantText: "invalid source", wantLine: 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := openBytesForTest(t, "edges.txt", []byte(tc.data), ingest.DefaultLimits)
			edges, err := collectEdgesForTest(t, reader)
			if len(edges) != tc.wantEdges {
				t.Fatalf("edges = %v, want %d (%v)", edges, tc.wantEdges, err)
			}
			if tc.wantKind == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !reader.Exhausted || reader.SHA256 == ([32]byte{}) {
					t.Fatal("clean EOF did not publish digest")
				}
			} else {
				structured := checkIngestError(t, err, tc.wantKind, "edges.txt", tc.wantText)
				if structured.Line != tc.wantLine {
					t.Fatalf("line = %d, want %d", structured.Line, tc.wantLine)
				}
				if reader.Exhausted || reader.SHA256 != ([32]byte{}) {
					t.Fatal("error published digest")
				}
			}
			_ = reader.Close()
		})
	}
}

func TestReaderTokenPreviewIsBounded(t *testing.T) {
	line := strings.Repeat("x", 200)
	reader := openBytesForTest(t, "preview.txt", []byte(line+"\n"), ingest.DefaultLimits)
	_, err := collectEdgesForTest(t, reader)
	structured := checkIngestError(t, err, ingest.KindParse, "preview.txt", "expected two or three fields")
	if len(structured.Token) != ingest.MaxTokenPreviewBytes {
		t.Fatalf("token preview = %d bytes, want %d", len(structured.Token), ingest.MaxTokenPreviewBytes)
	}
}

func TestReaderMaxLineBytes(t *testing.T) {
	limit := 1 << 20
	exact := "#" + strings.Repeat("a", limit-1) + "\n"
	reader := openBytesForTest(t, "exact.txt", []byte(exact), ingest.Limits{MaxLineBytes: limit})
	edges, err := collectEdgesForTest(t, reader)
	if err != nil || len(edges) != 0 || !reader.Exhausted {
		t.Fatalf("exact limit: edges=%d err=%v exhausted=%v", len(edges), err, reader.Exhausted)
	}

	over := "#" + strings.Repeat("a", limit) + "\n"
	reader = openBytesForTest(t, "over.txt", []byte(over), ingest.Limits{MaxLineBytes: limit})
	_, err = collectEdgesForTest(t, reader)
	structured := checkIngestError(t, err, ingest.KindLimit, "over.txt", "line exceeds")
	if structured.Offset != 0 || structured.Line != 1 {
		t.Fatalf("offset/line = %d/%d, want 0/1", structured.Offset, structured.Line)
	}
}

func TestReaderMaxEdges(t *testing.T) {
	reader := openBytesForTest(t, "edges.txt", []byte("1 2\n3 4\n"), ingest.Limits{MaxEdges: 1})
	edges, err := collectEdgesForTest(t, reader)
	if len(edges) != 1 {
		t.Fatalf("edges = %v, want one", edges)
	}
	checkIngestError(t, err, ingest.KindLimit, "edges.txt", "edge limit exceeded")
	if reader.Edges != 1 || reader.Exhausted || reader.SHA256 != ([32]byte{}) {
		t.Fatalf("state after limit: edges=%d exhausted=%v sha=%x", reader.Edges, reader.Exhausted, reader.SHA256)
	}
}

func TestReaderMaxBytesCountsDecompressed(t *testing.T) {
	compressed := gzipBytesForTest(t, []byte(strings.Repeat("1 2\n", 100)))
	reader := openBytesForTest(t, "bomb.gz", compressed, ingest.Limits{MaxBytes: 32})
	_, err := collectEdgesForTest(t, reader)
	checkIngestError(t, err, ingest.KindLimit, "bomb.gz", "decompressed data exceeds 32 bytes")
	if reader.Exhausted || reader.SHA256 != ([32]byte{}) {
		t.Fatal("byte limit published digest")
	}
}

func TestReaderGzipFailures(t *testing.T) {
	valid := gzipBytesForTest(t, []byte("1 2\n3 4\n"))
	first := gzipBytesForTest(t, []byte("1 2\n"))
	second := gzipBytesForTest(t, []byte("3 4\n"))
	multimember := append(append([]byte(nil), first...), second...)
	corruptSecond := append([]byte(nil), multimember...)
	corruptSecond[len(first)+len(second)-5] ^= 0xff
	badCRC := append([]byte(nil), valid...)
	badCRC[len(badCRC)-5] ^= 0xff

	cases := []struct {
		name     string
		data     []byte
		wantKind ingest.ErrorKind
		wantText string
	}{
		{name: "corrupt crc", data: badCRC, wantKind: ingest.KindChecksum, wantText: "checksum"},
		{name: "truncated body", data: valid[:len(valid)-10], wantKind: ingest.KindIO, wantText: "edges.txt"},
		{name: "truncated trailer", data: valid[:len(valid)-1], wantKind: ingest.KindIO, wantText: "edges.txt"},
		{name: "trailing garbage", data: append(append([]byte(nil), valid...), []byte("garbage")...), wantKind: ingest.KindIO, wantText: "edges.txt"},
		{name: "corrupt second member", data: corruptSecond, wantKind: ingest.KindChecksum, wantText: "edges.txt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := openBytesForTest(t, "edges.txt", tc.data, ingest.DefaultLimits)
			_, err := collectEdgesForTest(t, reader)
			if tc.wantKind == ingest.KindChecksum {
				var structured *ingest.Error
				if !errors.As(err, &structured) || structured.Kind != ingest.KindChecksum || structured.Path != "edges.txt" {
					t.Fatalf("error %v is not a checksum error with path", err)
				}
				if !strings.Contains(err.Error(), tc.wantText) {
					t.Fatalf("error %q missing %q", err, tc.wantText)
				}
			} else {
				checkIngestError(t, err, tc.wantKind, "edges.txt", tc.wantText)
			}
			if reader.Exhausted || reader.SHA256 != ([32]byte{}) {
				t.Fatal("corrupt gzip published digest")
			}
			_ = reader.Close()
		})
	}
}

func TestReaderMultiMemberGzipSuccess(t *testing.T) {
	first := gzipBytesForTest(t, []byte("1 2\n"))
	second := gzipBytesForTest(t, []byte("3 4\n"))
	data := append(append([]byte(nil), first...), second...)
	reader := openBytesForTest(t, "multi.gz", data, ingest.DefaultLimits)
	edges, err := collectEdgesForTest(t, reader)
	if err != nil || len(edges) != 2 {
		t.Fatalf("edges=%v err=%v", edges, err)
	}
	want := sha256.Sum256(data)
	if !reader.Exhausted || reader.SHA256 != want {
		t.Fatalf("digest=%x exhausted=%v, want %x", reader.SHA256, reader.Exhausted, want)
	}
}

func TestReaderOneByteAndShortGzipHeader(t *testing.T) {
	reader := openBytesForTest(t, "one.txt", []byte("#"), ingest.DefaultLimits)
	edges, err := collectEdgesForTest(t, reader)
	if err != nil || len(edges) != 0 || !reader.Exhausted {
		t.Fatalf("one byte: edges=%v err=%v exhausted=%v", edges, err, reader.Exhausted)
	}

	if _, err := ingest.OpenReader("short.gz", io.NopCloser(bytes.NewReader([]byte{0x1f})), ingest.DefaultLimits); err != nil {
		t.Fatalf("short header should stay plain text: %v", err)
	}
}

func TestReaderDirectoryOpenFails(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "edges.txt")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := ingest.Open(directory)
	checkIngestError(t, err, ingest.KindIO, directory, "edges.txt")
}

type partialErrorReader struct {
	data []byte
	err  error
	done bool
}

func (r *partialErrorReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, r.err
	}
	r.done = true
	return copy(p, r.data), r.err
}

type immediateErrorReader struct {
	err error
}

func (r *immediateErrorReader) Read([]byte) (int, error) {
	return 0, r.err
}

func TestReaderPartialReadError(t *testing.T) {
	sentinel := errors.New("partial failure")
	source := &partialErrorReader{data: []byte("1 2\n"), err: sentinel}
	reader, err := ingest.OpenReader("partial.txt", io.NopCloser(source), ingest.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	edge, ok, err := reader.Next()
	if err != nil || !ok || edge != (ingest.Edge{Src: 1, Dst: 2}) {
		t.Fatalf("first edge = %+v, %v, %v", edge, ok, err)
	}
	_, _, err = reader.Next()
	structured := checkIngestError(t, err, ingest.KindIO, "partial.txt", "partial failure")
	if !errors.Is(err, sentinel) {
		t.Fatalf("cause not wrapped: %v", err)
	}
	if structured.Line != 1 || reader.Exhausted || reader.SHA256 != ([32]byte{}) {
		t.Fatalf("state after read error: line=%d exhausted=%v sha=%x", structured.Line, reader.Exhausted, reader.SHA256)
	}
}

func TestReaderOpenReadError(t *testing.T) {
	sentinel := errors.New("open failure")
	_, err := ingest.OpenReader("broken.txt", io.NopCloser(&immediateErrorReader{err: sentinel}), ingest.DefaultLimits)
	structured := checkIngestError(t, err, ingest.KindIO, "broken.txt", "open failure")
	if !errors.Is(err, sentinel) || structured.Line != 0 {
		t.Fatalf("cause or line wrong: %v", err)
	}
}

func TestReaderEarlyCloseWithholdsSHA(t *testing.T) {
	data := []byte("1 2\n3 4\n")
	reader := openBytesForTest(t, "early.txt", data, ingest.DefaultLimits)
	edge, ok, err := reader.Next()
	if err != nil || !ok || edge != (ingest.Edge{Src: 1, Dst: 2}) {
		t.Fatalf("first edge = %+v, %v, %v", edge, ok, err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if reader.Exhausted || reader.SHA256 != ([32]byte{}) {
		t.Fatalf("early close published digest: %x", reader.SHA256)
	}

	complete := openBytesForTest(t, "early.txt", data, ingest.DefaultLimits)
	if _, err := collectEdgesForTest(t, complete); err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256(data)
	if !complete.Exhausted || complete.SHA256 != want {
		t.Fatalf("digest=%x exhausted=%v, want %x", complete.SHA256, complete.Exhausted, want)
	}
}

func TestReaderInvalidUTF8AndCRLFCombinations(t *testing.T) {
	reader := openBytesForTest(t, "mixed.txt", []byte("# c\r\n\xff 2\r\n"), ingest.DefaultLimits)
	edges, err := collectEdgesForTest(t, reader)
	if len(edges) != 0 {
		t.Fatalf("edges = %v", edges)
	}
	structured := checkIngestError(t, err, ingest.KindParse, "mixed.txt", "invalid source")
	if structured.Line != 2 {
		t.Fatalf("line = %d, want 2", structured.Line)
	}
}

func FuzzReader(f *testing.F) {
	compressed := gzipSeed([]byte("1 2\n3 4\n"))
	mutated := append([]byte(nil), compressed...)
	mutated[len(mutated)-5] ^= 0xff
	f.Add([]byte("# c\r\n1 2 3\r\n5 5\n"))
	f.Add([]byte("1 2 3 4\n\x00\xff 1\n"))
	f.Add(compressed)
	f.Add(mutated)
	f.Add([]byte("18446744073709551616 2 NaN\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		limits := ingest.Limits{MaxEdges: 32, MaxBytes: 1 << 16, MaxLineBytes: 4096}
		reader, err := ingest.OpenReader("fuzz", io.NopCloser(bytes.NewReader(data)), limits)
		if err != nil {
			checkIngestError(t, err, errorKindOfFuzz(t, err), "fuzz", "")
			return
		}
		for {
			_, ok, err := reader.Next()
			if err != nil {
				checkIngestError(t, err, errorKindOfFuzz(t, err), "fuzz", "")
				break
			}
			if !ok {
				break
			}
		}
		_ = reader.Close()
		if reader.Exhausted && reader.SHA256 == ([32]byte{}) {
			t.Fatal("exhausted without digest")
		}
		if reader.Edges > 32 {
			t.Fatal(fmt.Sprintf("edge limit ignored: %d", reader.Edges))
		}
	})
}

func errorKindOfFuzz(t *testing.T, err error) ingest.ErrorKind {
	t.Helper()
	var structured *ingest.Error
	if !errors.As(err, &structured) {
		t.Fatalf("error %v is not *ingest.Error", err)
	}
	return structured.Kind
}

type chunkedReader struct {
	data []byte
}

func (r *chunkedReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := min(len(p), 4, len(r.data))
	copy(p[:n], r.data[:n])
	r.data = r.data[n:]
	return n, nil
}

func TestReaderMaxBytesStopsBeforeLaterEdges(t *testing.T) {
	data := []byte("10 11\n12 13\n14 15\n16 17\n")
	reader, err := ingest.OpenReader("cap.txt", io.NopCloser(&chunkedReader{data: data}), ingest.Limits{MaxBytes: 14})
	if err != nil {
		t.Fatal(err)
	}
	edges, err := collectEdgesForTest(t, reader)
	structured := checkIngestError(t, err, ingest.KindLimit, "cap.txt", "decompressed data exceeds 14 bytes")
	if structured.Line <= 0 || structured.Offset <= 14 {
		t.Fatalf("line/offset = %d/%d, want >0/>14", structured.Line, structured.Offset)
	}
	if len(edges) != 2 || edges[0] != (ingest.Edge{Src: 10, Dst: 11}) || edges[1] != (ingest.Edge{Src: 12, Dst: 13}) {
		t.Fatalf("edges past cap: %+v", edges)
	}
	if reader.Exhausted || reader.SHA256 != ([32]byte{}) || reader.Edges != 2 {
		t.Fatalf("state after limit: exhausted=%v sha=%x edges=%d", reader.Exhausted, reader.SHA256, reader.Edges)
	}
}

func TestReaderImpossibleMaxLineBytes(t *testing.T) {
	reader, err := ingest.OpenReader("huge.txt", io.NopCloser(bytes.NewReader(nil)), ingest.Limits{MaxLineBytes: math.MaxInt})
	if err == nil {
		if reader != nil {
			_ = reader.Close()
		}
		t.Fatal("OpenReader accepted MaxInt line limit")
	}
	checkIngestError(t, err, ingest.KindLimit, "huge.txt", "max line bytes")
}

func TestReaderMaxLineBytesWithLineEndings(t *testing.T) {
	const limit = 1024
	content := "1 2" + strings.Repeat(" ", limit-4)
	for _, ending := range []string{"\n", "\r\n"} {
		name := "lf.txt"
		if ending == "\r\n" {
			name = "crlf.txt"
		}
		reader := openBytesForTest(t, name, []byte(content+ending), ingest.Limits{MaxLineBytes: limit})
		edges, err := collectEdgesForTest(t, reader)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(edges) != 1 || edges[0] != (ingest.Edge{Src: 1, Dst: 2}) {
			t.Fatalf("%s edges=%v", name, edges)
		}
		if !reader.Exhausted || reader.Edges != 1 {
			t.Fatalf("%s exhausted=%v edges=%d", name, reader.Exhausted, reader.Edges)
		}
	}
}
