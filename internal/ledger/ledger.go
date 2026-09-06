// Package ledger implements clerk's idempotency ledger: a retried
// mutation returns the prior resource id instead of duplicating.
// Storage is an append-only JSONL file in the user config dir (mode 600).
package ledger

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// DefaultWindow is how long a recorded key suppresses duplicates.
const DefaultWindow = 24 * time.Hour

type entry struct {
	Key        string    `json:"key"`
	ResourceID string    `json:"resource_id"`
	CreatedAt  time.Time `json:"created_at"`
}

// Ledger reads and appends one JSONL file.
type Ledger struct {
	path   string
	window time.Duration
	now    func() time.Time
}

// Open returns a Ledger for the file at path, creating parent dirs as
// needed. now overrides the clock (tests).
func Open(path string, now func() time.Time) *Ledger {
	if now == nil {
		now = time.Now
	}
	return &Ledger{path: path, window: DefaultWindow, now: now}
}

// DeriveKey builds a stable key for a mutation from its kind and the
// content fields that define it (to, cc, subject, body, ...).
func DeriveKey(kind string, fields ...string) string {
	h := sha256.New()
	h.Write([]byte(kind))
	for _, f := range fields {
		h.Write([]byte{0})
		h.Write([]byte(f))
	}
	return kind + "_" + hex.EncodeToString(h.Sum(nil))[:32]
}

// Check returns the resource id previously recorded for key if the
// record is within the window. found is false for unknown or expired
// keys.
func (l *Ledger) Check(key string) (resourceID string, found bool) {
	f, err := os.Open(l.path)
	if err != nil {
		return "", false
	}
	defer f.Close()

	var latest *entry
	// scan whole file; last record for a key wins (append-only log)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		var e entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			continue
		}
		if e.Key == key {
			latest = &e
		}
	}
	if latest == nil {
		return "", false
	}
	if l.now().Sub(latest.CreatedAt) > l.window {
		return "", false
	}
	return latest.ResourceID, true
}

// Record appends a key → resource id mapping.
func (l *Ledger) Record(key, resourceID string) error {
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	b, _ := json.Marshal(entry{Key: key, ResourceID: resourceID, CreatedAt: l.now()})
	_, err = f.Write(append(b, '\n'))
	return err
}

// DefaultPath returns the ledger location under the given config root.
func DefaultPath(configRoot string) string {
	return filepath.Join(configRoot, "idempotency.jsonl")
}
