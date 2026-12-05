package tests

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func canonicalEdgesForTest(t *testing.T, raw []byte) []byte {
	t.Helper()
	type pair struct {
		src uint64
		dst uint64
	}
	var pairs []pair
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		src, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		dst, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		if src == dst {
			continue
		}
		if src > dst {
			src, dst = dst, src
		}
		pairs = append(pairs, pair{src: src, dst: dst})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].src == pairs[j].src {
			return pairs[i].dst < pairs[j].dst
		}
		return pairs[i].src < pairs[j].src
	})
	var output bytes.Buffer
	for i, item := range pairs {
		if i > 0 && pairs[i-1] == item {
			continue
		}
		fmt.Fprintf(&output, "%d %d\n", item.src, item.dst)
	}
	return output.Bytes()
}

func digestForTest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeFetchCA(t *testing.T, server *httptest.Server, root string) string {
	t.Helper()
	path := filepath.Join(root, "ca.pem")
	block := &pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func fetchScriptPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(filepath.Dir(cwd(t)), "scripts", "fetch-corpus.sh")
}

func runFetchScript(t *testing.T, root string, url string, ca string, rawSHA string, cleanSHA string, maxBytes string) (string, error) {
	t.Helper()
	command := exec.Command("sh", fetchScriptPath(t))
	command.Dir = root
	command.Env = append(os.Environ(),
		"GRAPHPULSE_FETCH_URL="+url,
		"GRAPHPULSE_FETCH_CA="+ca,
		"GRAPHPULSE_FETCH_RAW_SHA="+rawSHA,
		"GRAPHPULSE_FETCH_CLEAN_SHA="+cleanSHA,
		"GRAPHPULSE_FETCH_MAX_BYTES="+maxBytes,
	)
	output, err := command.CombinedOutput()
	return string(output), err
}

func requireFetchTools(t *testing.T) {
	t.Helper()
	for _, name := range []string{"curl", "gzip", "awk", "sort", "uniq"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("%s not available: %v", name, err)
		}
	}
}

func TestFetchScriptSuccessWithLocalServer(t *testing.T) {
	requireFetchTools(t)
	plain := []byte("# comment\n2 1\n1 2\n1 2\n3 3\n3 4\n")
	compressed := gzipBytesForTest(t, plain)
	clean := canonicalEdgesForTest(t, plain)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(compressed)
	}))
	defer server.Close()

	root := t.TempDir()
	ca := writeFetchCA(t, server, root)
	output, err := runFetchScript(t, root, server.URL+"/raw.gz", ca, digestForTest(compressed), digestForTest(clean), "104857600")
	if err != nil {
		t.Fatalf("fetch failed: %v, output: %s", err, output)
	}
	rawData, err := os.ReadFile(filepath.Join(root, "data", "ca-GrQc.txt.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawData, compressed) {
		t.Fatal("raw output differs from served bytes")
	}
	cleanData, err := os.ReadFile(filepath.Join(root, "data", "ca-GrQc.edges"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(cleanData, clean) {
		t.Fatalf("clean output = %q, want %q", cleanData, clean)
	}
}

func TestFetchScriptFailures(t *testing.T) {
	requireFetchTools(t)
	valid := gzipBytesForTest(t, []byte("1 2\n"))
	cases := []struct {
		name     string
		tls      bool
		payload  []byte
		rawSHA   string
		cleanSHA string
		maxBytes string
		wantText string
	}{
		{name: "bad gzip", tls: true, payload: []byte("not gzip"), rawSHA: digestForTest([]byte("not gzip")), cleanSHA: digestForTest([]byte("1 2\n")), maxBytes: "104857600", wantText: "gzip"},
		{name: "wrong raw sha", tls: true, payload: valid, rawSHA: strings.Repeat("0", 64), cleanSHA: digestForTest([]byte("1 2\n")), maxBytes: "104857600", wantText: "raw sha256 mismatch"},
		{name: "http rejected", payload: valid, rawSHA: digestForTest(valid), cleanSHA: digestForTest([]byte("1 2\n")), maxBytes: "104857600"},
		{name: "size cap", tls: true, payload: valid, rawSHA: digestForTest(valid), cleanSHA: digestForTest([]byte("1 2\n")), maxBytes: "1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(tc.payload)
			})
			var server *httptest.Server
			if tc.tls {
				server = httptest.NewTLSServer(handler)
			} else {
				server = httptest.NewServer(handler)
			}
			defer server.Close()

			root := t.TempDir()
			ca := ""
			if tc.tls {
				ca = writeFetchCA(t, server, root)
			}
			output, err := runFetchScript(t, root, server.URL+"/raw.gz", ca, tc.rawSHA, tc.cleanSHA, tc.maxBytes)
			if err == nil {
				t.Fatalf("fetch unexpectedly succeeded: %s", output)
			}
			if tc.wantText != "" && !strings.Contains(strings.ToLower(output), tc.wantText) {
				t.Fatalf("output %q missing %q", output, tc.wantText)
			}
			for _, name := range []string{"ca-GrQc.txt.gz", "ca-GrQc.edges"} {
				if _, err := os.Stat(filepath.Join(root, "data", name)); !os.IsNotExist(err) {
					t.Fatalf("target %s exists after failure: %v", name, err)
				}
			}
		})
	}
}

func TestFetchScriptRefusesSymlinkDirectory(t *testing.T) {
	requireFetchTools(t)
	compressed := gzipBytesForTest(t, []byte("1 2\n"))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(compressed)
	}))
	defer server.Close()

	root := t.TempDir()
	ca := writeFetchCA(t, server, root)
	elsewhere := filepath.Join(root, "elsewhere")
	if err := os.Mkdir(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(root, "data")); err != nil {
		t.Fatal(err)
	}
	output, err := runFetchScript(t, root, server.URL+"/raw.gz", ca, digestForTest(compressed), digestForTest([]byte("1 2\n")), "104857600")
	if err == nil || !strings.Contains(output, "refusing symlink data directory") {
		t.Fatalf("output=%q err=%v", output, err)
	}
}
