package tests

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"graphpulse/src/ingest"
)

func readAllEdges(t *testing.T, r *ingest.Reader) []ingest.Edge {
	t.Helper()
	var edges []ingest.Edge
	for {
		edge, ok, err := r.Next()
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		if !ok {
			break
		}
		edges = append(edges, edge)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	return edges
}

func TestReaderSkipsCommentsAndSelfLoops(t *testing.T) {
	raw := []byte("# comment\n\n1 2\n3 4 99\n5 5\n6 7\n")
	path := filepath.Join(t.TempDir(), "edges.txt")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := ingest.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	edges := readAllEdges(t, r)
	want := []ingest.Edge{{Src: 1, Dst: 2}, {Src: 3, Dst: 4}, {Src: 6, Dst: 7}}
	if len(edges) != len(want) {
		t.Fatalf("got %d edges, want %d", len(edges), len(want))
	}
	for i := range want {
		if edges[i] != want[i] {
			t.Fatalf("edge %d = %+v, want %+v", i, edges[i], want[i])
		}
	}
	if r.Edges != 3 || r.Skipped != 1 {
		t.Fatalf("counts = (%d, %d), want (3, 1)", r.Edges, r.Skipped)
	}
	sum := sha256.Sum256(raw)
	if r.SHA256 != sum {
		t.Fatalf("sha256 = %x, want %x", r.SHA256, sum)
	}
}

func TestReaderHashesCompressedBytesBeforeDecompression(t *testing.T) {
	raw := []byte("1 2\n2 3\n")
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "edges.txt.gz")
	if err := os.WriteFile(path, compressed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := ingest.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	edges := readAllEdges(t, r)
	if len(edges) != 2 || r.Edges != 2 {
		t.Fatalf("got %d edges, want 2", len(edges))
	}
	sum := sha256.Sum256(compressed.Bytes())
	if hex.EncodeToString(r.SHA256[:]) != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha256 = %x, want %x", r.SHA256, sum)
	}
}
