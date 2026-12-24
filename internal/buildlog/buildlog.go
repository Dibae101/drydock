// Package buildlog carries operator-published public build diagnostics.
package buildlog

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MediaType = "application/x-ndjson"
const Prefix = "DRYDOCK_PUBLIC_LOG "
const MaxLine = 400
const MaxLines = 120
const MaxStream = 192000

var sensitive = regexp.MustCompile(`(?i)private key|password|passphrase|secret|credential|authorization|bearer|access[_ -]?key|api[_ -]?key|token|(?:gh[pousr]_|github_pat_|sk-|AKIA[A-Z0-9]{16})|https?://[^[:space:]/]+@`)

func Safe(s string) bool {
	if len(s) == 0 || len(s) > MaxLine || !utf8.ValidString(s) || sensitive.MatchString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return false
		}
	}
	return true
}

type key struct{}

func WithSink(ctx context.Context, sink func(string)) context.Context {
	return context.WithValue(ctx, key{}, sink)
}
func Sink(ctx context.Context) func(string) { s, _ := ctx.Value(key{}).(func(string)); return s }

type Event struct {
	Line   string          `json:"line,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func Open(w http.ResponseWriter, r *http.Request) (func(Event), bool) {
	f, ok := w.(http.Flusher)
	if !ok || !strings.EqualFold(r.Header.Get("Accept"), MediaType) {
		return nil, false
	}
	w.Header().Set("Content-Type", MediaType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	return func(e Event) {
		if json.NewEncoder(w).Encode(e) == nil {
			f.Flush()
		}
	}, true
}

// Writer ignores ordinary stderr and overlong or sensitive lines. A trusted
// operator must publish only diagnostics already reviewed as safe for the UI.
type Writer struct {
	Emit  func(string)
	line  []byte
	drop  bool
	count int
}

func (w *Writer) Write(p []byte) (int, error) {
	for _, b := range p {
		if w.count >= MaxLines {
			break
		}
		if b == '\n' {
			if !w.drop {
				s, ok := strings.CutPrefix(strings.TrimSuffix(string(w.line), "\r"), Prefix)
				if ok && Safe(s) {
					w.Emit(s)
					w.count++
				}
			}
			w.line = w.line[:0]
			w.drop = false
		} else if len(w.line) < MaxLine+len(Prefix)+1 && !w.drop {
			w.line = append(w.line, b)
		} else {
			w.drop = true
		}
	}
	return len(p), nil
}
