package permission

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"clerk/internal/clerkerr"
)

const fullProfileTOML = `
[identity]
name = "support-bot"
description = "Handles customer support email"
accounts = ["work-gmail"]

[read]
enabled = true
labels = ["INBOX", "support"]
categories = ["primary", "social"]
unread_only = false
senders = ["@support.com", "help@*"]
recipients = ["support@company.com"]
subject_pattern = "^FW: .*"
newer_than = "30d"

[send]
enabled = true
to = ["@customer.com"]
cc = []
require_recipient = true

[draft]
enabled = true

[label]
enabled = true
allowed = ["support", "escalated"]
can_create = false
can_remove = true

[move]
enabled = true
destinations = ["INBOX", "support"]
sources = ["INBOX"]

[archive]
enabled = true

[delete]
enabled = false
`

func writeProfile(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name+".toml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// testLoader builds a Loader over temp dirs with the writability probe
// stubbed, so ownership behavior is deterministic regardless of whether
// the test happens to run as root.
func testLoader(t *testing.T, writable bool) (*Loader, string, string) {
	t.Helper()
	sys := t.TempDir()
	usr := t.TempDir()
	l := &Loader{
		SystemDir:       sys,
		UserDir:         usr,
		SystemConfigDir: t.TempDir(),
		Writable:        func(string) (bool, error) { return writable, nil },
	}
	return l, sys, usr
}

func asClerkErr(t *testing.T, err error) *clerkerr.Error {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	var ce *clerkerr.Error
	if !errors.As(err, &ce) {
		t.Fatalf("error is not *clerkerr.Error: %v", err)
	}
	return ce
}

func TestLoadFullProfile(t *testing.T) {
	l, sys, _ := testLoader(t, false)
	writeProfile(t, sys, "support-bot", fullProfileTOML)

	res, err := l.Load("support-bot")
	if err != nil {
		t.Fatal(err)
	}
	if res.Tier != TierSystem {
		t.Errorf("tier = %q, want %q", res.Tier, TierSystem)
	}
	p := res.Profile
	if p.Identity.Name != "support-bot" || len(p.Identity.Accounts) != 1 || p.Identity.Accounts[0] != "work-gmail" {
		t.Errorf("identity = %+v", p.Identity)
	}
	if !p.Read.Enabled || len(p.Read.Labels) != 2 || p.Read.Labels[0] != "INBOX" {
		t.Errorf("read = %+v", p.Read)
	}
	if p.Read.NewerThan != "30d" || p.Read.newerDur.Hours() != 720 {
		t.Errorf("newer_than = %q / %v", p.Read.NewerThan, p.Read.newerDur)
	}
	if p.Read.subjectRE == nil || !p.Read.subjectRE.MatchString("FW: hello") || p.Read.subjectRE.MatchString("hello") {
		t.Errorf("subject_pattern was not compiled into a working regex")
	}
	if !p.Send.Enabled || len(p.Send.To) != 1 || p.Send.To[0] != "@customer.com" || !p.Send.RequireRecipient {
		t.Errorf("send = %+v", p.Send)
	}
	if !p.Draft.Enabled || !p.Label.Enabled || !p.Move.Enabled || !p.Archive.Enabled || p.Delete.Enabled {
		t.Errorf("section flags: draft=%v label=%v move=%v archive=%v delete=%v",
			p.Draft.Enabled, p.Label.Enabled, p.Move.Enabled, p.Archive.Enabled, p.Delete.Enabled)
	}
	if len(p.Label.Allowed) != 2 || !p.Label.CanRemove || p.Label.CanCreate {
		t.Errorf("label = %+v", p.Label)
	}
	if len(p.Move.Destinations) != 2 || len(p.Move.Sources) != 1 {
		t.Errorf("move = %+v", p.Move)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", res.Warnings)
	}
	if res.Strict {
		t.Error("strict should be false when config.toml is absent")
	}
}

func TestLoadTierPrecedence(t *testing.T) {
	l, sys, usr := testLoader(t, false)
	writeProfile(t, sys, "a", "\n[identity]\nname = \"a\"\n\n[read]\nenabled = true\n")
	writeProfile(t, usr, "a", "\n[identity]\nname = \"a\"\n\n[send]\nenabled = true\n")

	res, err := l.Load("a")
	if err != nil {
		t.Fatal(err)
	}
	if res.Tier != TierSystem || !res.Profile.Read.Enabled || res.Profile.Send.Enabled {
		t.Errorf("system tier should win: tier=%q read=%v send=%v",
			res.Tier, res.Profile.Read.Enabled, res.Profile.Send.Enabled)
	}
}

func TestLoadUserTierFallback(t *testing.T) {
	l, _, usr := testLoader(t, false)
	writeProfile(t, usr, "b", "\n[identity]\nname = \"b\"\n")

	res, err := l.Load("b")
	if err != nil {
		t.Fatal(err)
	}
	if res.Tier != TierUser {
		t.Errorf("tier = %q, want %q", res.Tier, TierUser)
	}
}

func TestLoadMissingProfile(t *testing.T) {
	l, _, _ := testLoader(t, false)
	_, err := l.Load("ghost")
	ce := asClerkErr(t, err)
	if ce.Code != clerkerr.CodeInvalidInput {
		t.Errorf("code = %q, want %q", ce.Code, clerkerr.CodeInvalidInput)
	}
	if !strings.Contains(ce.Message, "ghost") {
		t.Errorf("message should name the agent: %q", ce.Message)
	}
}

func TestLoadInvalidName(t *testing.T) {
	l, _, _ := testLoader(t, false)
	for _, name := range []string{"", ".", "..", "../etc", "a/b"} {
		_, err := l.Load(name)
		if err == nil {
			t.Errorf("Load(%q): expected error", name)
		} else if ce := asClerkErr(t, err); ce.Code != clerkerr.CodeInvalidInput {
			t.Errorf("Load(%q): code = %q, want invalid_input", name, ce.Code)
		}
	}
}

func TestLoadIdentityNameMismatch(t *testing.T) {
	l, sys, _ := testLoader(t, false)
	writeProfile(t, sys, "real-name", "\n[identity]\nname = \"imposter\"\n")
	_, err := l.Load("real-name")
	ce := asClerkErr(t, err)
	if ce.Code != clerkerr.CodeConfigError {
		t.Errorf("code = %q, want config_error", ce.Code)
	}
}

func TestLoadInvalidNewerThan(t *testing.T) {
	l, sys, _ := testLoader(t, false)
	for _, bad := range []string{"30", "30x", "x30d", "-5d", "0d"} {
		writeProfile(t, sys, "p", "[read]\nenabled = true\nnewer_than = \""+bad+"\"\n")
		_, err := l.Load("p")
		ce := asClerkErr(t, err)
		if ce.Code != clerkerr.CodeConfigError {
			t.Errorf("newer_than %q: code = %q, want config_error", bad, ce.Code)
		}
	}
	for _, good := range []string{"30d", "12h", "2w"} {
		writeProfile(t, sys, "p", "[read]\nenabled = true\nnewer_than = \""+good+"\"\n")
		if _, err := l.Load("p"); err != nil {
			t.Errorf("newer_than %q: unexpected error: %v", good, err)
		}
	}
}

func TestLoadInvalidSubjectPattern(t *testing.T) {
	l, sys, _ := testLoader(t, false)
	writeProfile(t, sys, "p", "[read]\nenabled = true\nsubject_pattern = \"([a-z\"\n")
	_, err := l.Load("p")
	ce := asClerkErr(t, err)
	if ce.Code != clerkerr.CodeConfigError {
		t.Errorf("code = %q, want config_error", ce.Code)
	}
}

func TestOwnershipWarning(t *testing.T) {
	l, sys, _ := testLoader(t, true) // profile is writable by the invoking user
	writeProfile(t, sys, "p", "\n[identity]\nname = \"p\"\n")

	res, err := l.Load("p")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "writable") {
		t.Errorf("warnings = %v, want exactly one writable-profile warning", res.Warnings)
	}
}

func TestStrictRefusal(t *testing.T) {
	l, sys, _ := testLoader(t, true)
	writeProfile(t, sys, "p", "\n[identity]\nname = \"p\"\n")
	if err := os.WriteFile(filepath.Join(l.SystemConfigDir, "config.toml"), []byte("strict = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := l.Load("p")
	ce := asClerkErr(t, err)
	if ce.Code != clerkerr.CodePermissionDenied || !ce.PermissionDenied {
		t.Errorf("code = %q (permission_denied=%v), want permission_denied", ce.Code, ce.PermissionDenied)
	}
}

func TestStrictConfigMissingIsNotStrict(t *testing.T) {
	l, sys, _ := testLoader(t, true)
	writeProfile(t, sys, "p", "\n[identity]\nname = \"p\"\n")
	// No config.toml in the system config dir: not strict, so a
	// writable profile warns but loads.
	if _, err := l.Load("p"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestStrictConfigUnreadableIsError(t *testing.T) {
	l, _, _ := testLoader(t, false)
	if err := os.WriteFile(filepath.Join(l.SystemConfigDir, "config.toml"), []byte("strict = [not toml"), 0o644); err != nil {
		t.Fatal(err)
	}
	l.SystemDir = t.TempDir()
	writeProfile(t, l.SystemDir, "p", "\n[identity]\nname = \"p\"\n")
	_, err := l.Load("p")
	ce := asClerkErr(t, err)
	if ce.Code != clerkerr.CodeConfigError {
		t.Errorf("code = %q, want config_error", ce.Code)
	}
}

// TestExampleProfilesLoad keeps the shipped example profiles honest:
// every config/*.toml must parse, validate, and carry an identity.name
// matching its file name.
func TestExampleProfilesLoad(t *testing.T) {
	dir := filepath.Join("..", "..", "config")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Skipf("no example profiles dir yet: %v", err)
	}
	checked := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".toml") {
			continue
		}
		checked++
		name := strings.TrimSuffix(e.Name(), ".toml")
		l := &Loader{
			SystemDir:       t.TempDir(),
			UserDir:         dir,
			SystemConfigDir: t.TempDir(),
			Writable:        func(string) (bool, error) { return false, nil },
		}
		if _, err := l.Load(name); err != nil {
			t.Errorf("example profile %s failed to load: %v", e.Name(), err)
		}
	}
	if checked == 0 {
		t.Fatal("config/ contains no example profiles")
	}
}
