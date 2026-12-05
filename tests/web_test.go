package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"graphpulse/src/report"
	"graphpulse/src/web"
)

func webTestCard(t *testing.T) report.Card {
	t.Helper()
	card, err := report.Build("v0.1.0-dev", reportTrend(), reportDrift(), 256)
	if err != nil {
		t.Fatal(err)
	}
	return card
}

func assertNoForbiddenHTML(t *testing.T, data []byte) {
	t.Helper()
	for _, forbidden := range []string{"<script", "src=", "http://", "https://", "ZgotmplZ"} {
		if bytes.Contains(data, []byte(forbidden)) {
			t.Fatalf("HTML contains %q", forbidden)
		}
	}
}

func TestRenderContainsTableAlertAndLimits(t *testing.T) {
	card := webTestCard(t)
	html, err := web.Render(card)
	if err != nil {
		t.Fatal(err)
	}
	again, err := web.Render(card)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(html, again) {
		t.Fatal("render is not deterministic")
	}
	for _, wanted := range []string{
		"<table", "Binned estimates", "Alert record", "PASS", "approximate",
		"no entity-level verdict", "preprint", "VLDB 2027", "arXiv:2609.23489v1",
		"<dt>Seed</dt><dd>7</dd>", "<dt>Seed</dt><dd>42</dd>",
	} {
		if !bytes.Contains(html, []byte(wanted)) {
			t.Fatalf("HTML missing %q", wanted)
		}
	}
	assertNoForbiddenHTML(t, html)
}

func TestServeHandlerReturnsRenderedBody(t *testing.T) {
	card := webTestCard(t)
	cardJSON, err := json.MarshalIndent(card, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "results"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "results", "card.json"), cardJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	expected, err := web.Render(card)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	url := "http://" + addr + "/"
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(buildGraphpulseBinary(t), "serve", "--card", "results/card.json", "--addr", addr)
	cmd.Dir = root
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	var response *http.Response
	for attempts := 0; attempts < 150; attempts++ {
		response, err = http.Get(url)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("server not ready: %v; stderr: %s", err, stderr.String())
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status=%d stderr=%s", response.StatusCode, stderr.String())
	}
	if string(body) != string(expected) {
		t.Fatal("served body differs from rendered card")
	}
	if !strings.Contains(string(body), "<table") || !strings.Contains(string(body), "Alert record") {
		t.Fatal("served body missing report content")
	}
	assertNoForbiddenHTML(t, body)
	securityHeaders := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
	}
	for key, want := range securityHeaders {
		if got := response.Header.Get(key); got != want {
			t.Fatalf("GET %s=%q want %q", key, got, want)
		}
	}
	headRequest, err := http.NewRequest(http.MethodHead, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	headResponse, err := http.DefaultClient.Do(headRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer headResponse.Body.Close()
	headBody, err := io.ReadAll(headResponse.Body)
	if err != nil {
		t.Fatal(err)
	}
	if headResponse.StatusCode != http.StatusOK || len(headBody) != 0 || headResponse.ContentLength != int64(len(expected)) {
		t.Fatalf("HEAD status=%d body=%d content-length=%d", headResponse.StatusCode, len(headBody), headResponse.ContentLength)
	}
	postResponse, err := http.Post(url, "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	defer postResponse.Body.Close()
	if postResponse.StatusCode != http.StatusMethodNotAllowed || postResponse.Header.Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST status=%d allow=%q", postResponse.StatusCode, postResponse.Header.Get("Allow"))
	}
	for key, want := range securityHeaders {
		if got := postResponse.Header.Get(key); got != want {
			t.Fatalf("POST %s=%q want %q", key, got, want)
		}
	}
}
