package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestEmitJSON(t *testing.T) {
	var out, err bytes.Buffer
	w := New(&out, &err, false)
	if err := w.Emit(map[string]any{"id": "m1", "n": 2}); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out.Bytes(), &m); err != nil {
		t.Fatalf("stdout not a JSON doc: %v (%s)", err, out.String())
	}
	if m["id"] != "m1" || m["n"] != float64(2) {
		t.Fatalf("m = %v", m)
	}
	if strings.TrimSpace(err.String()) != "" {
		t.Errorf("stderr should be empty, got %q", err.String())
	}
}

func TestEmitPlain(t *testing.T) {
	var out, err bytes.Buffer
	w := New(&out, &err, true)
	if err := w.Emit("subject line"); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "subject line" {
		t.Fatalf("out = %q", got)
	}
}

func TestNDJSON(t *testing.T) {
	var out, errBuf bytes.Buffer
	w := New(&out, &errBuf, false)
	n, err := w.NDJSON([]any{map[string]any{"id": "1"}, map[string]any{"id": "2"}})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("n = %d", n)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %d: %q", len(lines), out.String())
	}
	for i, line := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("line %d not JSON: %v", i, err)
		}
	}
}

func TestHint(t *testing.T) {
	var out, errBuf bytes.Buffer
	w := New(&out, &errBuf, false)
	w.Hint("showing 25 of 1204 — refine with search or raise --limit")
	if got := errBuf.String(); !strings.Contains(got, "showing 25 of 1204") {
		t.Fatalf("stderr = %q", got)
	}
	if strings.TrimSpace(out.String()) != "" {
		t.Errorf("stdout should stay clean: %q", out.String())
	}
}
