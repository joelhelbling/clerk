// Package output renders clerk results: JSON documents on stdout,
// diagnostics on stderr, NDJSON for paged streams.
package output

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
)

// Writer owns the two output channels.
type Writer struct {
	Stdout io.Writer // data
	Stderr io.Writer // diagnostics / hints
	// Plain prints human-oriented text instead of JSON when set.
	Plain bool
}

// New returns a Writer bound to the given streams.
func New(stdout, stderr io.Writer, plain bool) *Writer {
	return &Writer{Stdout: stdout, Stderr: stderr, Plain: plain}
}

// Emit prints one result as a single JSON document (or plain text).
func (w *Writer) Emit(v any) error {
	if w.Plain {
		if s, ok := v.(string); ok {
			_, err := fmt.Fprintln(w.Stdout, s)
			return err
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w.Stdout, string(b))
	return err
}

// NDJSON emits one JSON object per line for streams (--page-all).
// Returns the number of records written.
func (w *Writer) NDJSON(v any) (int, error) {
	recs, ok := v.([]any)
	if !ok {
		// single record
		if err := w.Emit(v); err != nil {
			return 0, err
		}
		return 1, nil
	}
	bw := bufio.NewWriter(w.Stdout)
	defer bw.Flush()
	for _, r := range recs {
		b, err := json.Marshal(r)
		if err != nil {
			return 0, err
		}
		if _, err := bw.Write(append(b, '\n')); err != nil {
			return 0, err
		}
	}
	return len(recs), nil
}

// Hint prints a one-line diagnostic to stderr (truncation hints,
// post-filter notes, profile-tier notes).
func (w *Writer) Hint(format string, args ...any) {
	fmt.Fprintf(w.Stderr, "hint: "+format+"\n", args...)
}
