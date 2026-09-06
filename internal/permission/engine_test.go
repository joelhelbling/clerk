package permission

import (
	"strings"
	"testing"

	"clerk/internal/clerkerr"
)

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCheckRead(t *testing.T) {
	on := &Profile{Identity: Identity{Name: "a"}, Read: Read{Enabled: true}}
	off := &Profile{Identity: Identity{Name: "a"}, Send: Send{Enabled: true}}

	if err := CheckRead(on); err != nil {
		t.Errorf("enabled: unexpected denial: %v", err)
	}
	err := CheckRead(off)
	if err == nil {
		t.Fatal("disabled: expected denial")
	}
	if err.Code != clerkerr.CodePermissionDenied || !err.PermissionDenied {
		t.Errorf("code = %q (permission_denied=%v), want permission_denied", err.Code, err.PermissionDenied)
	}
	if !strings.Contains(err.Message, "read is not enabled") {
		t.Errorf("message: %q", err.Message)
	}
	// A denial enumerates what IS enabled, so an agent self-corrects.
	if !equalStrings(err.Allowed, []string{OpSend}) {
		t.Errorf("Allowed = %v, want [%s]", err.Allowed, OpSend)
	}
}

func TestCheckSend(t *testing.T) {
	sender := &Profile{Identity: Identity{Name: "a"}, Send: Send{Enabled: true, To: []string{"@customer.com"}}}
	cases := []struct {
		name        string
		profile     *Profile
		req         SendRequest
		wantDeny    bool
		wantAllowed []string // checked only on denial; nil = don't check
	}{
		{
			name:     "send disabled",
			profile:  &Profile{Identity: Identity{Name: "a"}},
			req:      SendRequest{To: []string{"x@y.com"}},
			wantDeny: true,
		},
		{
			name:     "to matches @domain pattern",
			profile:  sender,
			req:      SendRequest{To: []string{"alice@customer.com"}},
			wantDeny: false,
		},
		{
			name:        "to outside pattern",
			profile:     sender,
			req:         SendRequest{To: []string{"bob@gmail.com"}},
			wantDeny:    true,
			wantAllowed: []string{"@customer.com"},
		},
		{
			name:    "glob pattern",
			profile: &Profile{Identity: Identity{Name: "a"}, Send: Send{Enabled: true, To: []string{"help@*"}}},
			req:     SendRequest{To: []string{"help@customer.com"}},
		},
		{
			name:    "no to constraint",
			profile: &Profile{Identity: Identity{Name: "a"}, Send: Send{Enabled: true}},
			req:     SendRequest{To: []string{"anyone@anywhere.com"}},
		},
		{
			name:     "require_recipient with empty to",
			profile:  &Profile{Identity: Identity{Name: "a"}, Send: Send{Enabled: true, RequireRecipient: true}},
			req:      SendRequest{},
			wantDeny: true,
		},
		{
			name:     "cc constrained",
			profile:  &Profile{Identity: Identity{Name: "a"}, Send: Send{Enabled: true, To: []string{"@customer.com"}, Cc: []string{"@partner.org"}}},
			req:      SendRequest{To: []string{"a@customer.com"}, Cc: []string{"x@other.com"}},
			wantDeny: true,
		},
		{
			name:    "cc unconstrained",
			profile: sender,
			req:     SendRequest{To: []string{"a@customer.com"}, Cc: []string{"x@other.com"}},
		},
		{
			name:     "bcc follows to patterns",
			profile:  sender,
			req:      SendRequest{To: []string{"a@customer.com"}, Bcc: []string{"leak@evil.com"}},
			wantDeny: true,
		},
		{
			name:    "bcc allowed by to patterns",
			profile: sender,
			req:     SendRequest{To: []string{"a@customer.com"}, Bcc: []string{"boss@customer.com"}},
		},
		{
			name:     "one of several to addresses bad",
			profile:  sender,
			req:      SendRequest{To: []string{"ok@customer.com", "bad@evil.com"}},
			wantDeny: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := CheckSend(c.profile, c.req)
			if !c.wantDeny {
				if err != nil {
					t.Errorf("unexpected denial: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected denial")
			}
			if err.Code != clerkerr.CodePermissionDenied {
				t.Errorf("code = %q, want permission_denied", err.Code)
			}
			if c.wantAllowed != nil && !equalStrings(err.Allowed, c.wantAllowed) {
				t.Errorf("Allowed = %v, want %v", err.Allowed, c.wantAllowed)
			}
		})
	}
}

func TestCheckSendDenialMessageTeaches(t *testing.T) {
	sender := &Profile{Identity: Identity{Name: "a"}, Send: Send{Enabled: true, To: []string{"@customer.com"}}}
	err := CheckSend(sender, SendRequest{To: []string{"bob@gmail.com"}})
	if err == nil {
		t.Fatal("expected denial")
	}
	for _, want := range []string{"bob@gmail.com", "@customer.com", "a"} {
		if !strings.Contains(err.Message, want) {
			t.Errorf("denial message should contain %q to teach correction: %q", want, err.Message)
		}
	}
}

func TestCheckDraft(t *testing.T) {
	on := &Profile{Identity: Identity{Name: "a"}, Draft: Draft{Enabled: true}}
	off := &Profile{Identity: Identity{Name: "a"}}
	if err := CheckDraft(on); err != nil {
		t.Errorf("enabled: %v", err)
	}
	if err := CheckDraft(off); err == nil || err.Code != clerkerr.CodePermissionDenied {
		t.Errorf("disabled: err = %v, want permission_denied", err)
	}
}

func TestCheckLabel(t *testing.T) {
	allowed := &Profile{Identity: Identity{Name: "a"}, Label: Label{Enabled: true, Allowed: []string{"support", "escalated"}, CanRemove: true}}
	open := &Profile{Identity: Identity{Name: "a"}, Label: Label{Enabled: true, CanCreate: true}}
	nocreate := &Profile{Identity: Identity{Name: "a"}, Label: Label{Enabled: true}}
	off := &Profile{Identity: Identity{Name: "a"}}

	if err := CheckLabel(allowed, LabelRequest{Label: "support"}); err != nil {
		t.Errorf("add within allowed: %v", err)
	}
	err := CheckLabel(allowed, LabelRequest{Label: "newlabel"})
	if err == nil {
		t.Fatal("add outside allowed: expected denial")
	}
	if !equalStrings(err.Allowed, []string{"support", "escalated"}) {
		t.Errorf("Allowed = %v, want [support escalated]", err.Allowed)
	}
	if err := CheckLabel(allowed, LabelRequest{Label: "support", Remove: true}); err != nil {
		t.Errorf("remove within allowed: %v", err)
	}
	if err := CheckLabel(allowed, LabelRequest{Label: "newlabel", Remove: true}); err == nil {
		t.Error("remove outside allowed: expected denial")
	}
	if err := CheckLabel(open, LabelRequest{Label: "anything"}); err != nil {
		t.Errorf("empty allowed + can_create: %v", err)
	}
	if err := CheckLabel(nocreate, LabelRequest{Label: "anything"}); err == nil {
		t.Error("empty allowed + no can_create: expected denial")
	}
	if err := CheckLabel(nocreate, LabelRequest{Label: "anything", Remove: true}); err == nil {
		t.Error("no can_remove: expected denial")
	}
	err = CheckLabel(off, LabelRequest{Label: "support"})
	if err == nil || err.Code != clerkerr.CodePermissionDenied {
		t.Errorf("disabled: err = %v, want permission_denied", err)
	}
}

func TestCheckMove(t *testing.T) {
	constrained := &Profile{Identity: Identity{Name: "a"}, Move: Move{Enabled: true, Sources: []string{"INBOX"}, Destinations: []string{"INBOX", "support"}}}
	open := &Profile{Identity: Identity{Name: "a"}, Move: Move{Enabled: true}}

	if err := CheckMove(constrained, MoveRequest{Source: "INBOX", Destination: "support"}); err != nil {
		t.Errorf("allowed move: %v", err)
	}
	if err := CheckMove(constrained, MoveRequest{Source: "Trash", Destination: "support"}); err == nil {
		t.Error("source outside allowed: expected denial")
	}
	err := CheckMove(constrained, MoveRequest{Source: "INBOX", Destination: "Trash"})
	if err == nil {
		t.Fatal("destination outside allowed: expected denial")
	}
	if !equalStrings(err.Allowed, []string{"INBOX", "support"}) {
		t.Errorf("Allowed = %v, want destinations", err.Allowed)
	}
	// Fail closed: a sources constraint cannot be satisfied with an
	// unknown (empty) source location.
	if err := CheckMove(constrained, MoveRequest{Destination: "support"}); err == nil {
		t.Error("unknown source with sources constrained: expected denial")
	}
	if err := CheckMove(open, MoveRequest{Destination: "anywhere"}); err != nil {
		t.Errorf("unconstrained move: %v", err)
	}
	if err := CheckMove(&Profile{Identity: Identity{Name: "a"}}, MoveRequest{Source: "INBOX", Destination: "x"}); err == nil {
		t.Error("disabled move: expected denial")
	}
}

func TestCheckArchiveAndDelete(t *testing.T) {
	on := &Profile{Identity: Identity{Name: "a"}, Archive: Archive{Enabled: true}, Delete: Delete{Enabled: true}}
	off := &Profile{Identity: Identity{Name: "a"}}

	if err := CheckArchive(on); err != nil {
		t.Errorf("archive enabled: %v", err)
	}
	if err := CheckDelete(on); err != nil {
		t.Errorf("delete enabled: %v", err)
	}
	if err := CheckArchive(off); err == nil || err.Code != clerkerr.CodePermissionDenied {
		t.Errorf("archive disabled: err = %v, want permission_denied", err)
	}
	if err := CheckDelete(off); err == nil || err.Code != clerkerr.CodePermissionDenied {
		t.Errorf("delete disabled: err = %v, want permission_denied", err)
	}
}
