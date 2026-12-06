package tests

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"graphpulse/src/report"
	"graphpulse/src/web"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(data)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func serveCard(t *testing.T) (report.Card, []byte) {
	t.Helper()
	card := webTestCard(t)
	data, err := json.MarshalIndent(card, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return card, data
}

func serveRoot(t *testing.T, card []byte) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "results"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "results", "card.json"), card, 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func serveAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

type serveInstance struct {
	cmd    *exec.Cmd
	addr   string
	stdout *syncBuffer
	stderr *syncBuffer
	done   chan error
	exited chan struct{}
}

func startServe(t *testing.T, card []byte, extra ...string) *serveInstance {
	t.Helper()
	return startServeAt(t, card, serveAddr(t), extra...)
}

func startServeAt(t *testing.T, card []byte, addr string, extra ...string) *serveInstance {
	t.Helper()
	args := append([]string{"serve", "--card", "results/card.json", "--addr", addr}, extra...)
	cmd := exec.Command(buildGraphpulseBinary(t), args...)
	cmd.Dir = serveRoot(t, card)
	instance := &serveInstance{
		cmd:    cmd,
		addr:   addr,
		stdout: &syncBuffer{},
		stderr: &syncBuffer{},
		done:   make(chan error, 1),
		exited: make(chan struct{}),
	}
	cmd.Stdout = instance.stdout
	cmd.Stderr = instance.stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		instance.done <- cmd.Wait()
		close(instance.exited)
	}()
	t.Cleanup(func() {
		select {
		case <-instance.exited:
			return
		default:
		}
		_ = instance.cmd.Process.Kill()
		<-instance.exited
	})
	for range 300 {
		logs := instance.stderr.String()
		if strings.Contains(logs, `"msg":"serving"`) || strings.Contains(logs, "msg=serving") {
			return instance
		}
		select {
		case err := <-instance.done:
			t.Fatalf("serve exited early: %v; stderr: %s", err, logs)
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server not ready; stderr: %s", instance.stderr.String())
	return nil
}

func (s *serveInstance) request(t *testing.T, method, target string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, "http://"+s.addr+target, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v; stderr: %s", method, target, err, s.stderr.String())
	}
	return response
}

func assertServeSecurityHeaders(t *testing.T, response *http.Response) {
	t.Helper()
	want := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
	}
	for key, value := range want {
		if got := response.Header.Get(key); got != value {
			t.Fatalf("%s %s=%q want %q", response.Request.URL.Path, key, got, value)
		}
	}
}

func TestMetricsEndpoint(t *testing.T) {
	card, data := serveCard(t)
	server := startServe(t, data)
	page := server.request(t, http.MethodGet, "/")
	assertServeSecurityHeaders(t, page)
	_, err := io.Copy(io.Discard, page.Body)
	if err != nil {
		t.Fatal(err)
	}
	page.Body.Close()
	if page.StatusCode != http.StatusOK {
		t.Fatalf("GET / status=%d", page.StatusCode)
	}
	response := server.request(t, http.MethodGet, "/metrics")
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET /metrics status=%d", response.StatusCode)
	}
	if got := response.Header.Get("Content-Type"); got != "text/plain; version=0.0.4; charset=utf-8" {
		t.Fatalf("content type=%q", got)
	}
	assertServeSecurityHeaders(t, response)
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	want := []string{
		fmt.Sprintf(`graphpulse_build_info{version=%q} 1`, "v0.1.0"),
		"graphpulse_start_time_seconds ",
		"graphpulse_http_requests_in_flight ",
		`graphpulse_http_requests_total{method="GET",path="/",status="200"} 1`,
		`graphpulse_http_response_bytes_total{method="GET",path="/",status="200"} `,
		fmt.Sprintf(`graphpulse_card_verdict{verdict=%q} 1`, card.Verdict),
		fmt.Sprintf("graphpulse_card_bins %d\n", len(card.Bins)),
		"graphpulse_goroutines ",
		"graphpulse_alloc_bytes ",
		"graphpulse_peak_rss_bytes ",
	}
	for _, item := range want {
		if !strings.Contains(text, item) {
			t.Fatalf("metrics missing %q:\n%s", item, text)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, `graphpulse_http_response_bytes_total{method="GET",path="/",status="200"}`) {
			fields := strings.Fields(line)
			bytes, err := strconv.ParseInt(fields[len(fields)-1], 10, 64)
			if err != nil || bytes <= 0 {
				t.Fatalf("response bytes counter=%q", line)
			}
		}
	}
	if !strings.Contains(text, "graphpulse_card_verdict{verdict=\"FAIL\"} 0") && card.Verdict == "PASS" {
		t.Fatalf("metrics missing FAIL verdict series:\n%s", text)
	}
}

func TestHealthEndpointsAndRequestLog(t *testing.T) {
	_, data := serveCard(t)
	server := startServe(t, data)
	for _, path := range []string{"/healthz", "/readyz"} {
		response := server.request(t, http.MethodGet, path+"?token=secret-value")
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK || string(body) != "ok\n" {
			t.Fatalf("GET %s status=%d body=%q", path, response.StatusCode, body)
		}
		if got := response.Header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
			t.Fatalf("GET %s content type=%q", path, got)
		}
		if id := response.Header.Get("X-Request-ID"); len(id) != 32 {
			t.Fatalf("GET %s request id=%q", path, id)
		}
		assertServeSecurityHeaders(t, response)
	}
	head := server.request(t, http.MethodHead, "/healthz")
	headBody, err := io.ReadAll(head.Body)
	if err != nil {
		t.Fatal(err)
	}
	head.Body.Close()
	if head.StatusCode != http.StatusOK || len(headBody) != 0 || head.ContentLength != 3 {
		t.Fatalf("HEAD /healthz status=%d body=%d content-length=%d", head.StatusCode, len(headBody), head.ContentLength)
	}
	logs := server.stderr.String()
	for _, want := range []string{
		`"msg":"request"`,
		`"path":"/healthz"`,
		`"method":"GET"`,
		`"status":200`,
		`"remote":"`,
		`"duration":"`,
		`"request_id":"`,
	} {
		if !strings.Contains(logs, want) {
			t.Fatalf("request log missing %q:\n%s", want, logs)
		}
	}
	if strings.Contains(logs, "token") || strings.Contains(logs, "secret-value") {
		t.Fatalf("request log leaked query string:\n%s", logs)
	}
}

func TestServeMethodPathAndSecurityHeaders(t *testing.T) {
	card, data := serveCard(t)
	server := startServe(t, data)
	post := server.request(t, http.MethodPost, "/")
	post.Body.Close()
	if post.StatusCode != http.StatusMethodNotAllowed || post.Header.Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST / status=%d allow=%q", post.StatusCode, post.Header.Get("Allow"))
	}
	assertServeSecurityHeaders(t, post)
	missing := server.request(t, http.MethodGet, "/missing")
	missing.Body.Close()
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /missing status=%d", missing.StatusCode)
	}
	assertServeSecurityHeaders(t, missing)
	headMissing := server.request(t, http.MethodHead, "/missing")
	headBody, err := io.ReadAll(headMissing.Body)
	if err != nil {
		t.Fatal(err)
	}
	headMissing.Body.Close()
	if headMissing.StatusCode != http.StatusNotFound || len(headBody) != 0 {
		t.Fatalf("HEAD /missing status=%d body=%d", headMissing.StatusCode, len(headBody))
	}
	expected, err := web.Render(card)
	if err != nil {
		t.Fatal(err)
	}
	head := server.request(t, http.MethodHead, "/")
	headBody, err = io.ReadAll(head.Body)
	if err != nil {
		t.Fatal(err)
	}
	head.Body.Close()
	if head.StatusCode != http.StatusOK || len(headBody) != 0 || head.ContentLength != int64(len(expected)) {
		t.Fatalf("HEAD / status=%d body=%d content-length=%d", head.StatusCode, len(headBody), head.ContentLength)
	}
}

func TestServeRejectsBadCards(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(map[string]any)
		want   string
	}{
		{
			name: "unknown field",
			mutate: func(card map[string]any) {
				card["unexpected"] = true
			},
			want: "unknown field",
		},
		{
			name: "invalid verdict",
			mutate: func(card map[string]any) {
				card["verdict"] = "MAYBE"
			},
			want: "invalid verdict",
		},
		{
			name: "too many bins",
			mutate: func(card map[string]any) {
				bins, _ := card["bins"].([]any)
				template := map[string]any{}
				if len(bins) > 0 {
					template, _ = bins[0].(map[string]any)
				}
				for len(bins) <= maxTestBins {
					bins = append(bins, template)
				}
				card["bins"] = bins
			},
			want: "bin count",
		},
		{
			name: "oversized",
			mutate: func(card map[string]any) {
				card["version"] = strings.Repeat("x", 5<<20)
			},
			want: "exceeds",
		},
	}
	_, original := serveCard(t)
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			object := make(map[string]any)
			if err := json.Unmarshal(original, &object); err != nil {
				t.Fatal(err)
			}
			item.mutate(object)
			payload, err := json.Marshal(object)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(buildGraphpulseBinary(t), "serve", "--card", "results/card.json", "--addr", serveAddr(t))
			cmd.Dir = serveRoot(t, payload)
			output, err := cmd.CombinedOutput()
			code := 0
			if err != nil {
				exitError, ok := err.(*exec.ExitError)
				if !ok {
					t.Fatal(err)
				}
				code = exitError.ExitCode()
			}
			if code != 2 {
				t.Fatalf("exit=%d output=%s", code, output)
			}
			if !strings.Contains(string(output), "card:") || !strings.Contains(string(output), item.want) {
				t.Fatalf("output missing card error %q: %s", item.want, output)
			}
			if strings.Contains(string(output), `"msg":"serving"`) {
				t.Fatalf("server bound after card error: %s", output)
			}
		})
	}
}

const maxTestBins = 1024

func TestServeMaxConnections(t *testing.T) {
	_, data := serveCard(t)
	server := startServe(t, data, "--max-connections", "1")
	first, err := net.Dial("tcp", server.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if _, err := io.WriteString(first, "GET / HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	firstResponse, err := http.ReadResponse(bufio.NewReader(first), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, firstResponse.Body); err != nil {
		t.Fatal(err)
	}
	firstResponse.Body.Close()
	if firstResponse.StatusCode != http.StatusOK {
		t.Fatalf("first status=%d", firstResponse.StatusCode)
	}
	second, err := net.Dial("tcp", server.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if _, err := io.WriteString(second, "GET /healthz HTTP/1.1\r\nHost: test\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := second.SetReadDeadline(time.Now().Add(250 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 128)
	if _, err := second.Read(buffer); err == nil {
		t.Fatal("second connection served while first held the only slot")
	} else if netError, ok := err.(net.Error); !ok || !netError.Timeout() {
		t.Fatalf("second connection read error=%v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := second.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	secondResponse, err := http.ReadResponse(bufio.NewReader(second), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer secondResponse.Body.Close()
	if secondResponse.StatusCode != http.StatusOK {
		t.Fatalf("second status=%d", secondResponse.StatusCode)
	}
}

func TestServeGracefulShutdown(t *testing.T) {
	_, data := serveCard(t)
	server := startServe(t, data)
	response := server.request(t, http.MethodGet, "/healthz")
	response.Body.Close()
	if err := server.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-server.done:
		if err != nil {
			t.Fatalf("shutdown error=%v; stderr: %s", err, server.stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("shutdown did not finish; stderr: %s", server.stderr.String())
	}
	if !strings.Contains(server.stderr.String(), `"msg":"shutdown complete"`) {
		t.Fatalf("missing shutdown log: %s", server.stderr.String())
	}
}

func TestServeRestartAfterShutdown(t *testing.T) {
	_, data := serveCard(t)
	addr := serveAddr(t)
	shutdown := func(server *serveInstance) {
		if err := server.cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-server.done:
			if err != nil {
				t.Fatalf("shutdown error=%v; stderr: %s", err, server.stderr.String())
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("shutdown did not finish; stderr: %s", server.stderr.String())
		}
	}
	first := startServeAt(t, data, addr)
	response := first.request(t, http.MethodGet, "/healthz")
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		t.Fatalf("first healthz status=%d", response.StatusCode)
	}
	response.Body.Close()
	shutdown(first)
	second := startServeAt(t, data, addr)
	response = second.request(t, http.MethodGet, "/healthz")
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		t.Fatalf("second healthz status=%d", response.StatusCode)
	}
	response.Body.Close()
	shutdown(second)
}

func TestServeBindErrorBeforeServingLog(t *testing.T) {
	_, data := serveCard(t)
	holder, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	cmd := exec.Command(buildGraphpulseBinary(t), "serve", "--card", "results/card.json", "--addr", holder.Addr().String())
	cmd.Dir = serveRoot(t, data)
	output, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		exitError, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		code = exitError.ExitCode()
	}
	if code != 1 {
		t.Fatalf("exit=%d output=%s", code, output)
	}
	if !strings.Contains(string(output), "listen:") || strings.Contains(string(output), `"msg":"serving"`) {
		t.Fatalf("bind error output=%s", output)
	}
}

func waitServeLog(t *testing.T, server *serveInstance, markers ...string) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		logs := server.stderr.String()
		found := true
		for _, marker := range markers {
			if !strings.Contains(logs, marker) {
				found = false
				break
			}
		}
		if found {
			return logs
		}
		if time.Now().After(deadline) {
			t.Fatalf("log missing markers %v: %s", markers, logs)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestServeLogFormats(t *testing.T) {
	_, data := serveCard(t)
	cases := []struct {
		name       string
		formatFlag string
		logMarker  string
		pathMarker string
	}{
		{name: "json", formatFlag: "", logMarker: `"msg":"request"`, pathMarker: `"path":"/healthz"`},
		{name: "text", formatFlag: "--log-format=text", logMarker: "msg=request", pathMarker: "path=/healthz"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			extra := []string(nil)
			if item.formatFlag != "" {
				extra = append(extra, item.formatFlag)
			}
			server := startServe(t, data, extra...)
			response := server.request(t, http.MethodGet, "/healthz?secret=hidden")
			response.Body.Close()
			if response.StatusCode != http.StatusOK {
				t.Fatalf("status=%d", response.StatusCode)
			}
			logs := waitServeLog(t, server, item.logMarker, item.pathMarker)
			if strings.Contains(logs, "secret") || strings.Contains(logs, "hidden") {
				t.Fatalf("log format %s leaked query string: %s", item.name, logs)
			}
		})
	}
}

func TestServeNormalizesMethodLabels(t *testing.T) {
	_, data := serveCard(t)
	server := startServe(t, data)
	methods := []string{http.MethodGet, http.MethodHead}
	for i := range 64 {
		methods = append(methods, "PSEUDO"+strconv.Itoa(i))
	}
	for _, method := range methods {
		response := server.request(t, method, "/")
		_, _ = io.Copy(io.Discard, response.Body)
		response.Body.Close()
	}
	metrics := server.request(t, http.MethodGet, "/metrics")
	body, err := io.ReadAll(metrics.Body)
	metrics.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	entries := 0
	for _, line := range strings.Split(string(body), "\n") {
		if !strings.HasPrefix(line, "graphpulse_http_requests_total{") && !strings.HasPrefix(line, "graphpulse_http_response_bytes_total{") {
			continue
		}
		entries++
		start := strings.Index(line, `method="`)
		if start < 0 {
			t.Fatalf("metrics line without method label: %q", line)
		}
		method := strings.SplitN(line[start+len(`method="`):], `"`, 2)[0]
		if method != http.MethodGet && method != http.MethodHead && method != "other" {
			t.Fatalf("unbounded method label %q in %q", method, line)
		}
	}
	if entries > 12 {
		t.Fatalf("bounded metric entries exceeded: %d\n%s", entries, body)
	}
	logs := ""
	deadline := time.Now().Add(2 * time.Second)
	for strings.Count(logs, `"msg":"request"`) < len(methods)+1 {
		if time.Now().After(deadline) {
			t.Fatalf("missing request logs: %d\n%s", strings.Count(logs, `"msg":"request"`), logs)
		}
		time.Sleep(10 * time.Millisecond)
		logs = server.stderr.String()
	}
	for _, method := range methods[2:] {
		if strings.Contains(logs, `"method":"`+method+`"`) {
			t.Fatalf("request log leaked pseudo method %q", method)
		}
	}
	if !strings.Contains(logs, `"method":"other"`) {
		t.Fatalf("request log missing normalized method:\n%s", logs)
	}
}
