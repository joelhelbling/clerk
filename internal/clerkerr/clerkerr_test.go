package clerkerr

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestNewSetsFields(t *testing.T) {
	e := New(CodeAuthError, "token expired")
	if e.Code != CodeAuthError {
		t.Fatalf("code = %q, want %q", e.Code, CodeAuthError)
	}
	if e.Message != "token expired" {
		t.Fatalf("message = %q", e.Message)
	}
	if e.PermissionDenied {
		t.Fatal("PermissionDenied should be false for non-denied codes")
	}
}

func TestPermissionDeniedEnumeratesAllowed(t *testing.T) {
	e := PermissionDenied("send denied: recipient bob@gmail.com doesn't match allowed patterns", []string{"@customer.com"})
	if e.Code != CodePermissionDenied || !e.PermissionDenied {
		t.Fatalf("e = %+v", e)
	}
	if len(e.Allowed) != 1 || e.Allowed[0] != "@customer.com" {
		t.Fatalf("allowed = %v", e.Allowed)
	}
	// JSON shape: error code, message, allowed, permission_denied.
	b, _ := json.Marshal(e)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["code"] != string(CodePermissionDenied) {
		t.Errorf("json code = %v", m["code"])
	}
	if m["permission_denied"] != true {
		t.Errorf("json permission_denied = %v", m["permission_denied"])
	}
	allowed, _ := m["allowed"].([]any)
	if len(allowed) != 1 {
		t.Errorf("json allowed = %v", m["allowed"])
	}
}

func TestJSONOmitsEmptyAllowed(t *testing.T) {
	b, _ := json.Marshal(New(CodeAPIError, "boom"))
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if _, ok := m["allowed"]; ok {
		t.Errorf("allowed should be omitted when empty: %s", b)
	}
	if _, ok := m["permission_denied"]; ok {
		t.Errorf("permission_denied should be omitted when false: %s", b)
	}
}

func TestExitCode(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"nil", nil, 0},
		{"plain error", errors.New("x"), 1},
		{"api", New(CodeAPIError, "x"), 1},
		{"config", New(CodeConfigError, "x"), 1},
		{"input", New(CodeInvalidInput, "x"), 1},
		{"permission", PermissionDenied("x", nil), 2},
		{"auth", New(CodeAuthError, "x"), 3},
		{"wrapped permission", fmt.Errorf("outer: %w", PermissionDenied("x", nil)), 2},
		{"wrapped auth", fmt.Errorf("outer: %w", New(CodeAuthError, "x")), 3},
	}
	for _, c := range cases {
		if got := ExitCode(c.err); got != c.want {
			t.Errorf("%s: ExitCode = %d, want %d", c.name, got, c.want)
		}
	}
}
