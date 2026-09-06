package ledger

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDeriveKeyStableAndDistinct(t *testing.T) {
	k1 := DeriveKey("send", "a@x.com", "hi", "body")
	k2 := DeriveKey("send", "a@x.com", "hi", "body")
	k3 := DeriveKey("send", "b@x.com", "hi", "body")
	k4 := DeriveKey("draft", "a@x.com", "hi", "body")
	if k1 != k2 {
		t.Fatalf("same inputs must derive same key")
	}
	if k1 == k3 || k1 == k4 {
		t.Fatalf("different inputs must derive different keys")
	}
}

func TestCheckAndRecord(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger.jsonl")
	now := time.Now()
	l := Open(path, func() time.Time { return now })

	if _, found := l.Check("k1"); found {
		t.Fatal("unknown key should not be found")
	}
	if err := l.Record("k1", "msg_123"); err != nil {
		t.Fatal(err)
	}
	id, found := l.Check("k1")
	if !found || id != "msg_123" {
		t.Fatalf("Check = (%q, %v), want (msg_123, true)", id, found)
	}
}

func TestCheckExpiry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger.jsonl")
	t0 := time.Now()
	now := t0
	l := Open(path, func() time.Time { return now })

	if err := l.Record("k1", "msg_1"); err != nil {
		t.Fatal(err)
	}
	// just inside the window
	now = t0.Add(DefaultWindow - time.Minute)
	if _, found := l.Check("k1"); !found {
		t.Fatal("should still be found just inside window")
	}
	// past the window
	now = t0.Add(DefaultWindow + time.Minute)
	if _, found := l.Check("k1"); found {
		t.Fatal("expired key should not be found")
	}
}

func TestLastRecordWins(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger.jsonl")
	now := time.Now()
	l := Open(path, func() time.Time { return now })

	if err := l.Record("k1", "old"); err != nil {
		t.Fatal(err)
	}
	if err := l.Record("k1", "new"); err != nil {
		t.Fatal(err)
	}
	id, found := l.Check("k1")
	if !found || id != "new" {
		t.Fatalf("Check = (%q, %v), want (new, true)", id, found)
	}
}

func TestFileMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger.jsonl")
	l := Open(path, nil)
	if err := l.Record("k1", "x"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("mode = %o, want 600", mode)
	}
}
