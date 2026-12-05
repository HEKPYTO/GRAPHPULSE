package ingest

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

const (
	MaxTokenPreviewBytes = 48
	DefaultMaxBytes      = uint64(4) << 30
	DefaultMaxLineBytes  = 1 << 20
)

var (
	ErrParse    = errors.New("ingest: parse")
	ErrLimit    = errors.New("ingest: limit")
	ErrIO       = errors.New("ingest: io")
	ErrChecksum = errors.New("ingest: checksum")
)

type Limits struct {
	MaxEdges     uint64
	MaxBytes     uint64
	MaxLineBytes int
}

var DefaultLimits = Limits{MaxBytes: DefaultMaxBytes, MaxLineBytes: DefaultMaxLineBytes}

type ErrorKind uint8

const (
	KindParse ErrorKind = iota + 1
	KindLimit
	KindIO
	KindChecksum
)

func (kind ErrorKind) String() string {
	switch kind {
	case KindParse:
		return "parse"
	case KindLimit:
		return "limit"
	case KindChecksum:
		return "checksum"
	default:
		return "io"
	}
}

func (kind ErrorKind) sentinel() error {
	switch kind {
	case KindParse:
		return ErrParse
	case KindLimit:
		return ErrLimit
	case KindChecksum:
		return ErrChecksum
	default:
		return ErrIO
	}
}

type Error struct {
	Path   string
	Line   uint64
	Offset uint64
	Kind   ErrorKind
	Token  string
	Err    error
}

func (e *Error) Error() string {
	location := e.Path
	if location == "" {
		location = "<input>"
	}
	if e.Line > 0 {
		location += fmt.Sprintf(":%d", e.Line)
	}
	if e.Offset > 0 {
		location += fmt.Sprintf(":byte %d", e.Offset)
	}
	message := fmt.Sprintf("%s: %s: %v", location, e.Kind, e.Err)
	if e.Token != "" {
		message += " near " + strconv.Quote(preview(e.Token))
	}
	return message
}

func (e *Error) Unwrap() []error {
	if e.Err == nil {
		return []error{e.Kind.sentinel()}
	}
	return []error{e.Kind.sentinel(), e.Err}
}

func preview(token string) string {
	if len(token) <= MaxTokenPreviewBytes {
		return token
	}
	return token[:MaxTokenPreviewBytes]
}

type Edge struct {
	Src uint64
	Dst uint64
}

type Reader struct {
	SHA256    [32]byte
	Edges     uint64
	Skipped   uint64
	Exhausted bool

	name         string
	hasher       hash.Hash
	source       io.Reader
	close        func() error
	lines        *bufio.Scanner
	limits       Limits
	line         uint64
	lineOffset   uint64
	tokenOffset  uint64
	rawToken     string
	decompressed uint64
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

type countingReader struct {
	source io.Reader
	reader *Reader
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.source.Read(p)
	if n > 0 {
		r.reader.decompressed += uint64(n)
		if r.reader.limits.MaxBytes > 0 && r.reader.decompressed > r.reader.limits.MaxBytes {
			return 0, &Error{
				Path:   r.reader.name,
				Line:   r.reader.line + 1,
				Offset: r.reader.decompressed,
				Kind:   KindLimit,
				Err:    fmt.Errorf("decompressed data exceeds %d bytes", r.reader.limits.MaxBytes),
			}
		}
	}
	return n, err
}

func openError(path string, cause error) error {
	return &Error{Path: path, Kind: KindIO, Err: cause}
}

func (r *Reader) errorAt(kind ErrorKind, cause error, token string) error {
	return &Error{
		Path:   r.name,
		Line:   r.line,
		Offset: r.tokenOffset,
		Kind:   kind,
		Token:  preview(token),
		Err:    cause,
	}
}

func (r *Reader) split(data []byte, atEOF bool) (int, []byte, error) {
	advance, token, err := bufio.ScanLines(data, atEOF)
	if token != nil && len(token) > r.limits.MaxLineBytes {
		return 0, nil, bufio.ErrTooLong
	}
	if advance > 0 {
		r.tokenOffset = r.lineOffset
		r.lineOffset += uint64(advance)
		r.line++
	}
	return advance, token, err
}

func (r *Reader) parseError(format string, args ...any) error {
	return r.errorAt(KindParse, fmt.Errorf(format, args...), r.rawToken)
}

func (r *Reader) scanError(err error) error {
	var structured *Error
	if errors.As(err, &structured) {
		return err
	}
	switch {
	case errors.Is(err, bufio.ErrTooLong):
		return &Error{Path: r.name, Line: r.line + 1, Offset: r.lineOffset, Kind: KindLimit, Err: fmt.Errorf("line exceeds %d bytes", r.limits.MaxLineBytes)}
	case errors.Is(err, gzip.ErrChecksum):
		return r.errorAt(KindChecksum, err, "")
	default:
		return r.errorAt(KindIO, err, "")
	}
}

func Open(path string) (*Reader, error) {
	return OpenWithLimits(path, DefaultLimits)
}

func OpenWithLimits(path string, limits Limits) (*Reader, error) {
	var input io.ReadCloser
	if path == "-" {
		input = io.NopCloser(os.Stdin)
	} else {
		file, err := os.Open(path)
		if err != nil {
			return nil, openError(path, err)
		}
		input = file
	}
	reader, err := OpenReader(path, input, limits)
	if err != nil {
		return nil, err
	}
	return reader, nil
}

func OpenReader(name string, rc io.ReadCloser, limits Limits) (*Reader, error) {
	if limits.MaxBytes == 0 {
		limits.MaxBytes = DefaultMaxBytes
	}
	if limits.MaxLineBytes <= 0 {
		limits.MaxLineBytes = DefaultMaxLineBytes
	}
	if limits.MaxLineBytes > math.MaxInt-3 {
		_ = rc.Close()
		return nil, &Error{Path: name, Kind: KindLimit, Err: fmt.Errorf("max line bytes=%d: exceeds %d", limits.MaxLineBytes, math.MaxInt-3)}
	}
	hasher := sha256.New()
	buffered := bufio.NewReader(&hashingReader{source: rc, hasher: hasher})
	reader := &Reader{
		name:   name,
		hasher: hasher,
		source: buffered,
		close:  rc.Close,
		limits: limits,
	}

	magic, err := buffered.Peek(2)
	if err != nil && !errors.Is(err, io.EOF) {
		_ = rc.Close()
		return nil, openError(name, err)
	}
	if len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		decompressed, err := gzip.NewReader(buffered)
		if err != nil {
			_ = rc.Close()
			return nil, openError(name, err)
		}
		reader.source = decompressed
		reader.close = func() error {
			first := decompressed.Close()
			second := rc.Close()
			if first != nil {
				return first
			}
			return second
		}
	}

	counted := &countingReader{source: reader.source, reader: reader}
	reader.lines = bufio.NewScanner(counted)
	maxToken := limits.MaxLineBytes + 3
	initial := maxToken
	if initial > 64*1024 {
		initial = 64 * 1024
	}
	reader.lines.Buffer(make([]byte, initial), maxToken)
	reader.lines.Split(reader.split)
	return reader, nil
}

func (r *Reader) Next() (Edge, bool, error) {
	r.rawToken = ""
	for r.lines.Scan() {
		raw := r.lines.Text()
		r.rawToken = raw
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 && len(fields) != 3 {
			return Edge{}, false, r.parseError("expected two or three fields, got %d", len(fields))
		}
		src, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return Edge{}, false, r.parseError("invalid source %q", fields[0])
		}
		dst, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return Edge{}, false, r.parseError("invalid destination %q", fields[1])
		}
		if len(fields) == 3 {
			timestamp, err := strconv.ParseFloat(fields[2], 64)
			if err != nil || math.IsNaN(timestamp) || math.IsInf(timestamp, 0) {
				return Edge{}, false, r.parseError("invalid timestamp %q", fields[2])
			}
		}
		if src == dst {
			r.Skipped++
			continue
		}
		if r.limits.MaxEdges > 0 && r.Edges >= r.limits.MaxEdges {
			return Edge{}, false, r.errorAt(KindLimit, fmt.Errorf("edge limit exceeded: %d", r.limits.MaxEdges), raw)
		}
		r.Edges++
		return Edge{Src: src, Dst: dst}, true, nil
	}
	if err := r.lines.Err(); err != nil {
		return Edge{}, false, r.scanError(err)
	}
	r.Exhausted = true
	copy(r.SHA256[:], r.hasher.Sum(nil))
	return Edge{}, false, nil
}

func (r *Reader) Close() error {
	if r.close == nil {
		return nil
	}
	return r.close()
}
