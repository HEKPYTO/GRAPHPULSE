package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"graphpulse/src/observability"
	"graphpulse/src/report"
	"graphpulse/src/web"
)

const (
	maxBins                = 1024
	maxHeaderBytes         = 64 << 10
	maxCardBytesDefault    = 4 << 20
	maxConnectionsDefault  = 64
	shutdownTimeoutDefault = 10 * time.Second
)

func serve(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	cardPath := flags.String("card", "results/card.json", "card JSON path")
	addr := flags.String("addr", "127.0.0.1:8080", "listen address")
	maxCardBytes := flags.Int64("max-card-bytes", maxCardBytesDefault, "maximum card JSON bytes")
	maxConnections := flags.Int("max-connections", maxConnectionsDefault, "maximum accepted connections")
	shutdownTimeout := flags.Duration("shutdown-timeout", shutdownTimeoutDefault, "graceful shutdown timeout")
	logFormat := flags.String("log-format", "json", "log format: json or text")
	logLevel := flags.String("log-level", "info", "log level: debug, info, warn, or error")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *cardPath == "" || *addr == "" || *maxCardBytes <= 0 || *maxConnections <= 0 || *shutdownTimeout <= 0 {
		usage(stderr)
		return 2
	}
	logger, err := newLogger(*logFormat, *logLevel, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "config: %v\n", err)
		return 2
	}
	card, err := loadCard(*cardPath, *maxCardBytes)
	if err != nil {
		logger.Error("card: " + err.Error())
		return 2
	}
	html, err := web.Render(card)
	if err != nil {
		logger.Error("render: " + err.Error())
		return 1
	}
	metrics := observability.New(version)
	metrics.SetCard(card.Verdict, len(card.Bins))
	handler := serveHandler(logger, metrics, html)
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    maxHeaderBytes,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		logger.Error("listen: "+err.Error(), "addr", *addr)
		return 1
	}
	logger.Info("serving", "addr", listener.Addr().String(), "version", version)
	serveErrors := make(chan error, 1)
	go func() { serveErrors <- server.Serve(limitListener(listener, *maxConnections)) }()
	select {
	case err := <-serveErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("serve: " + err.Error())
			return 1
		}
		return 0
	case <-ctx.Done():
		shutdownContext, cancel := context.WithTimeout(context.Background(), *shutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownContext); err != nil {
			logger.Error("shutdown: " + err.Error())
			return 1
		}
		if err := <-serveErrors; err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("serve: " + err.Error())
			return 1
		}
		logger.Info("shutdown complete")
		return 0
	}
}

func newLogger(format, level string, output io.Writer) (*slog.Logger, error) {
	var levelVar slog.LevelVar
	if err := levelVar.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("log level %q: %w", level, err)
	}
	options := &slog.HandlerOptions{Level: &levelVar}
	switch format {
	case "json":
		return slog.New(slog.NewJSONHandler(output, options)), nil
	case "text":
		return slog.New(slog.NewTextHandler(output, options)), nil
	default:
		return nil, fmt.Errorf("log format %q", format)
	}
}

func loadCard(path string, maxBytes int64) (report.Card, error) {
	file, err := os.Open(path)
	if err != nil {
		return report.Card{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return report.Card{}, err
	}
	if int64(len(data)) > maxBytes {
		return report.Card{}, fmt.Errorf("card exceeds %d bytes", maxBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var card report.Card
	if err := decoder.Decode(&card); err != nil {
		return report.Card{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return report.Card{}, fmt.Errorf("trailing data: %w", err)
		}
		return report.Card{}, errors.New("trailing data")
	}
	if card.Verdict != "PASS" && card.Verdict != "FAIL" {
		return report.Card{}, fmt.Errorf("invalid verdict %q", card.Verdict)
	}
	if len(card.Bins) > maxBins {
		return report.Card{}, fmt.Errorf("bin count %d exceeds %d", len(card.Bins), maxBins)
	}
	return card, nil
}

func serveHandler(logger *slog.Logger, metrics *observability.Metrics, html []byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := requestID()
		methodLabel := observability.MethodLabel(r.Method)
		header := w.Header()
		header.Set("X-Request-ID", id)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		recorder := &responseRecorder{ResponseWriter: w, head: r.Method == http.MethodHead}
		metricRoute := metricPath(r.URL.Path)
		start := time.Now()
		metrics.Begin()
		defer func() {
			status := recorder.status
			if status == 0 {
				status = http.StatusOK
			}
			metrics.Complete(methodLabel, metricRoute, status, recorder.bytes)
			logger.Info("request",
				"method", methodLabel,
				"path", r.URL.Path,
				"status", status,
				"bytes", recorder.bytes,
				"duration", time.Since(start).String(),
				"remote", r.RemoteAddr,
				"request_id", id)
		}()
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			header.Set("Allow", "GET, HEAD")
			http.Error(recorder, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		switch r.URL.Path {
		case "/":
			header.Set("Content-Type", "text/html; charset=utf-8")
			if r.Method == http.MethodHead {
				header.Set("Content-Length", strconv.Itoa(len(html)))
				return
			}
			_, _ = recorder.Write(html)
		case "/metrics":
			metrics.ServeHTTP(recorder, r)
		case "/healthz", "/readyz":
			writeText(recorder, r, "ok\n")
		default:
			http.NotFound(recorder, r)
		}
	})
}

func writeText(w *responseRecorder, r *http.Request, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		return
	}
	_, _ = io.WriteString(w, body)
}

func metricPath(path string) string {
	switch path {
	case "/", "/metrics", "/healthz", "/readyz":
		return path
	default:
		return "other"
	}
}

func requestID() string {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(id[:])
}

type responseRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
	head   bool
}

func (w *responseRecorder) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *responseRecorder) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(data)
	if !w.head {
		w.bytes += int64(n)
	}
	return n, err
}

type limitedListener struct {
	net.Listener
	slots chan struct{}
	done  chan struct{}
	once  sync.Once
}

func limitListener(listener net.Listener, max int) net.Listener {
	return &limitedListener{Listener: listener, slots: make(chan struct{}, max), done: make(chan struct{})}
}

func (l *limitedListener) Accept() (net.Conn, error) {
	select {
	case l.slots <- struct{}{}:
	case <-l.done:
		return nil, net.ErrClosed
	}
	conn, err := l.Listener.Accept()
	if err != nil {
		<-l.slots
		return nil, err
	}
	return &limitedConn{Conn: conn, release: func() { <-l.slots }}, nil
}

func (l *limitedListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return l.Listener.Close()
}

type limitedConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *limitedConn) Close() error {
	c.once.Do(c.release)
	return c.Conn.Close()
}
