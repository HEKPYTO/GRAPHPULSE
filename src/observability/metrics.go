package observability

import (
	"fmt"
	"net/http"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"graphpulse/src/mem"
)

const contentType = "text/plain; version=0.0.4; charset=utf-8"

type counterKey struct {
	method string
	path   string
	status string
}

type counterSample struct {
	key   counterKey
	value uint64
}

type counters struct {
	mu     sync.Mutex
	values map[counterKey]*atomic.Uint64
}

func newCounters() *counters {
	return &counters{values: make(map[counterKey]*atomic.Uint64)}
}

func (c *counters) add(key counterKey, amount uint64) {
	c.mu.Lock()
	value, ok := c.values[key]
	if !ok {
		value = new(atomic.Uint64)
		c.values[key] = value
	}
	c.mu.Unlock()
	value.Add(amount)
}

func (c *counters) snapshot() []counterSample {
	c.mu.Lock()
	samples := make([]counterSample, 0, len(c.values))
	for key, value := range c.values {
		samples = append(samples, counterSample{key: key, value: value.Load()})
	}
	c.mu.Unlock()
	sort.Slice(samples, func(i, j int) bool {
		if samples[i].key.method != samples[j].key.method {
			return samples[i].key.method < samples[j].key.method
		}
		if samples[i].key.path != samples[j].key.path {
			return samples[i].key.path < samples[j].key.path
		}
		return samples[i].key.status < samples[j].key.status
	})
	return samples
}

type Metrics struct {
	version       string
	start         time.Time
	inFlight      atomic.Int64
	requests      *counters
	responseBytes *counters
	verdict       atomic.Int32
	bins          atomic.Uint64
}

func New(version string) *Metrics {
	return &Metrics{
		version:       version,
		start:         time.Now(),
		requests:      newCounters(),
		responseBytes: newCounters(),
	}
}

func (m *Metrics) Begin() {
	m.inFlight.Add(1)
}

func (m *Metrics) Complete(method, path string, status int, bytes int64) {
	key := counterKey{method: MethodLabel(method), path: path, status: strconv.Itoa(status)}
	m.requests.add(key, 1)
	m.responseBytes.add(key, uint64(bytes))
	m.inFlight.Add(-1)
}

func (m *Metrics) SetCard(verdict string, bins int) {
	switch verdict {
	case "PASS":
		m.verdict.Store(1)
	case "FAIL":
		m.verdict.Store(2)
	}
	m.bins.Store(uint64(bins))
}

func (m *Metrics) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	peakRSS, _ := mem.PeakRSSBytes()
	w.Header().Set("Content-Type", contentType)
	_, _ = fmt.Fprint(w, m.render(stats.Alloc, peakRSS))
}

func (m *Metrics) render(alloc, peakRSS uint64) string {
	var b strings.Builder
	b.WriteString("# HELP graphpulse_build_info Build information.\n")
	b.WriteString("# TYPE graphpulse_build_info gauge\n")
	fmt.Fprintf(&b, "graphpulse_build_info{version=%s} 1\n", label(m.version))
	b.WriteString("# HELP graphpulse_start_time_seconds Start time as Unix seconds.\n")
	b.WriteString("# TYPE graphpulse_start_time_seconds gauge\n")
	fmt.Fprintf(&b, "graphpulse_start_time_seconds %d\n", m.start.Unix())
	b.WriteString("# HELP graphpulse_http_requests_in_flight In-flight HTTP requests.\n")
	b.WriteString("# TYPE graphpulse_http_requests_in_flight gauge\n")
	fmt.Fprintf(&b, "graphpulse_http_requests_in_flight %d\n", m.inFlight.Load())
	b.WriteString("# HELP graphpulse_http_requests_total Total HTTP requests.\n")
	b.WriteString("# TYPE graphpulse_http_requests_total counter\n")
	for _, sample := range m.requests.snapshot() {
		fmt.Fprintf(&b, "graphpulse_http_requests_total{method=%s,path=%s,status=%s} %d\n",
			label(sample.key.method), label(sample.key.path), label(sample.key.status), sample.value)
	}
	b.WriteString("# HELP graphpulse_http_response_bytes_total Response bytes written.\n")
	b.WriteString("# TYPE graphpulse_http_response_bytes_total counter\n")
	for _, sample := range m.responseBytes.snapshot() {
		fmt.Fprintf(&b, "graphpulse_http_response_bytes_total{method=%s,path=%s,status=%s} %d\n",
			label(sample.key.method), label(sample.key.path), label(sample.key.status), sample.value)
	}
	b.WriteString("# HELP graphpulse_card_verdict Card verdict.\n")
	b.WriteString("# TYPE graphpulse_card_verdict gauge\n")
	pass, fail := 0, 0
	switch m.verdict.Load() {
	case 1:
		pass = 1
	case 2:
		fail = 1
	}
	fmt.Fprintf(&b, "graphpulse_card_verdict{verdict=\"PASS\"} %d\n", pass)
	fmt.Fprintf(&b, "graphpulse_card_verdict{verdict=\"FAIL\"} %d\n", fail)
	b.WriteString("# HELP graphpulse_card_bins Card bin count.\n")
	b.WriteString("# TYPE graphpulse_card_bins gauge\n")
	fmt.Fprintf(&b, "graphpulse_card_bins %d\n", m.bins.Load())
	b.WriteString("# HELP graphpulse_goroutines Number of goroutines.\n")
	b.WriteString("# TYPE graphpulse_goroutines gauge\n")
	fmt.Fprintf(&b, "graphpulse_goroutines %d\n", runtime.NumGoroutine())
	b.WriteString("# HELP graphpulse_alloc_bytes Bytes allocated and not yet freed.\n")
	b.WriteString("# TYPE graphpulse_alloc_bytes gauge\n")
	fmt.Fprintf(&b, "graphpulse_alloc_bytes %d\n", alloc)
	if peakRSS > 0 {
		b.WriteString("# HELP graphpulse_peak_rss_bytes Peak resident set size in bytes.\n")
		b.WriteString("# TYPE graphpulse_peak_rss_bytes gauge\n")
		fmt.Fprintf(&b, "graphpulse_peak_rss_bytes %d\n", peakRSS)
	}
	return b.String()
}

func label(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return `"` + replacer.Replace(value) + `"`
}

func MethodLabel(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead:
		return method
	default:
		return "other"
	}
}
