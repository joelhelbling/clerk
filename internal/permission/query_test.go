package permission

import (
	"regexp"
	"testing"
	"time"
)

func mustRE(t *testing.T, s string) *regexp.Regexp {
	t.Helper()
	re, err := regexp.Compile(s)
	if err != nil {
		t.Fatal(err)
	}
	return re
}

func TestCompileNoConstraints(t *testing.T) {
	cq, err := CompileRead(Read{}, GmailCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	if cq.ServerQuery != "" || len(cq.PostFilters) != 0 {
		t.Errorf("expected nothing: %+v", cq)
	}
}

func TestCompileSingleTermPushdown(t *testing.T) {
	cases := []struct {
		name string
		read Read
		want string // exact ServerQuery
	}{
		{"label", Read{Labels: []string{"support"}}, "label:support"},
		{"inbox maps to in:inbox", Read{Labels: []string{"INBOX"}}, "in:inbox"},
		{"category", Read{Categories: []string{"primary"}}, "category:primary"},
		{"unread", Read{UnreadOnly: true}, "is:unread"},
		{"exact sender", Read{Senders: []string{"help@support.com"}}, "from:help@support.com"},
		{"exact recipient", Read{Recipients: []string{"support@company.com"}}, "to:support@company.com"},
		{"newer than days", Read{NewerThan: "30d"}, "newer_than:30d"},
		{"newer than weeks", Read{NewerThan: "2w"}, "newer_than:14d"},
		{"newer than whole-day hours", Read{NewerThan: "24h"}, "newer_than:1d"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cq, err := CompileRead(c.read, GmailCapabilities())
			if err != nil {
				t.Fatal(err)
			}
			if cq.ServerQuery != c.want {
				t.Errorf("ServerQuery = %q, want %q", cq.ServerQuery, c.want)
			}
			if len(cq.PostFilters) != 0 {
				t.Errorf("unexpected post-filters: %d", len(cq.PostFilters))
			}
		})
	}
}

func TestCompilePostFilters(t *testing.T) {
	caps := GmailCapabilities()

	t.Run("multi label", func(t *testing.T) {
		cq, err := CompileRead(Read{Labels: []string{"INBOX", "support"}}, caps)
		if err != nil {
			t.Fatal(err)
		}
		if cq.ServerQuery != "" {
			t.Errorf("ServerQuery = %q, want empty (no OR pushdown in v1)", cq.ServerQuery)
		}
		if len(cq.PostFilters) != 1 {
			t.Fatalf("post-filters = %d, want 1", len(cq.PostFilters))
		}
		f := cq.PostFilters[0]
		if !f(Message{Labels: []string{"INBOX"}}) {
			t.Error("message with INBOX should pass")
		}
		if !f(Message{Labels: []string{"support", "other"}}) {
			t.Error("message with support should pass")
		}
		if f(Message{Labels: []string{"Trash"}}) {
			t.Error("message with other labels should be filtered out")
		}
	})

	t.Run("glob sender", func(t *testing.T) {
		cq, err := CompileRead(Read{Senders: []string{"help@*"}}, caps)
		if err != nil {
			t.Fatal(err)
		}
		if cq.ServerQuery != "" {
			t.Errorf("globs must not be pushed server-side: %q", cq.ServerQuery)
		}
		f := cq.PostFilters[0]
		if !f(Message{From: "help@support.com"}) || f(Message{From: "bob@support.com"}) {
			t.Error("glob sender filter wrong")
		}
	})

	t.Run("domain sender", func(t *testing.T) {
		cq, err := CompileRead(Read{Senders: []string{"@support.com"}}, caps)
		if err != nil {
			t.Fatal(err)
		}
		if cq.ServerQuery != "" {
			t.Errorf("domain patterns must not be pushed in v1: %q", cq.ServerQuery)
		}
		f := cq.PostFilters[0]
		if !f(Message{From: "anyone@support.com"}) || f(Message{From: "anyone@other.com"}) {
			t.Error("domain sender filter wrong")
		}
	})

	t.Run("multiple exact senders", func(t *testing.T) {
		cq, err := CompileRead(Read{Senders: []string{"a@x.com", "b@y.com"}}, caps)
		if err != nil {
			t.Fatal(err)
		}
		if cq.ServerQuery != "" {
			t.Errorf("multi-value constraints must not be pushed in v1: %q", cq.ServerQuery)
		}
		f := cq.PostFilters[0]
		if !f(Message{From: "b@y.com"}) || f(Message{From: "c@z.com"}) {
			t.Error("multi-sender filter wrong")
		}
	})

	t.Run("subject regex", func(t *testing.T) {
		cq, err := CompileRead(Read{subjectRE: mustRE(t, "^FW: ")}, caps)
		if err != nil {
			t.Fatal(err)
		}
		if cq.ServerQuery != "" {
			t.Errorf("subject regex must be post-filtered: %q", cq.ServerQuery)
		}
		f := cq.PostFilters[0]
		if !f(Message{Subject: "FW: hello"}) || f(Message{Subject: "hello"}) {
			t.Error("subject regex filter wrong")
		}
	})

	t.Run("sub-day time window", func(t *testing.T) {
		now := time.Now()
		cq, err := CompileRead(Read{NewerThan: "12h"}, caps)
		if err != nil {
			t.Fatal(err)
		}
		if cq.ServerQuery != "" {
			t.Errorf("12h cannot be expressed in Gmail's day unit: %q", cq.ServerQuery)
		}
		f := cq.PostFilters[0]
		if !f(Message{ReceivedAt: now.Add(-6 * time.Hour)}) {
			t.Error("6h-old message should pass a 12h window")
		}
		if f(Message{ReceivedAt: now.Add(-20 * time.Hour)}) {
			t.Error("20h-old message should fail a 12h window")
		}
	})

	t.Run("categories without metadata fail closed", func(t *testing.T) {
		none := caps
		none.ServerCategories = false
		none.HasCategoryMetadata = false
		if _, err := CompileRead(Read{Categories: []string{"primary"}}, none); err == nil {
			t.Error("expected error: provider cannot express or post-filter categories")
		}
	})

	t.Run("categories with metadata post-filter", func(t *testing.T) {
		meta := caps
		meta.ServerCategories = false
		cq, err := CompileRead(Read{Categories: []string{"primary", "social"}}, meta)
		if err != nil {
			t.Fatal(err)
		}
		f := cq.PostFilters[0]
		if !f(Message{Categories: []string{"social"}}) || f(Message{Categories: []string{"promotions"}}) {
			t.Error("category post-filter wrong")
		}
	})

	t.Run("unread without server support", func(t *testing.T) {
		noRS := caps
		noRS.ServerReadState = false
		cq, err := CompileRead(Read{UnreadOnly: true}, noRS)
		if err != nil {
			t.Fatal(err)
		}
		f := cq.PostFilters[0]
		if !f(Message{Unread: true}) || f(Message{Unread: false}) {
			t.Error("unread post-filter wrong")
		}
	})

	t.Run("time without server support", func(t *testing.T) {
		noTime := caps
		noTime.ServerTime = false
		cq, err := CompileRead(Read{NewerThan: "30d"}, noTime)
		if err != nil {
			t.Fatal(err)
		}
		if cq.ServerQuery != "" {
			t.Errorf("ServerQuery = %q, want empty", cq.ServerQuery)
		}
		if len(cq.PostFilters) != 1 {
			t.Fatalf("post-filters = %d, want 1", len(cq.PostFilters))
		}
	})
}

func TestCompileCombined(t *testing.T) {
	read := Read{
		Enabled:        true,
		Labels:         []string{"INBOX", "support"},
		UnreadOnly:     true,
		Senders:        []string{"help@support.com"},
		SubjectPattern: "^re: ",
		NewerThan:      "30d",
	}
	read.subjectRE = mustRE(t, read.SubjectPattern)

	cq, err := CompileRead(read, GmailCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	wantQ := "is:unread from:help@support.com newer_than:30d"
	if cq.ServerQuery != wantQ {
		t.Errorf("ServerQuery = %q, want %q", cq.ServerQuery, wantQ)
	}
	if len(cq.PostFilters) != 2 { // labels OR + subject regex
		t.Fatalf("post-filters = %d, want 2", len(cq.PostFilters))
	}

	in := Message{
		From: "help@support.com", Subject: "re: ticket 42",
		Labels: []string{"INBOX"}, ReceivedAt: time.Now(), Unread: true,
	}
	out := Message{
		From: "help@support.com", Subject: "ticket 42",
		Labels: []string{"Trash"}, ReceivedAt: time.Now(), Unread: true,
	}
	for i, f := range cq.PostFilters {
		if !f(in) {
			t.Errorf("post-filter %d rejected a matching message", i)
		}
	}
	if cq.PostFilters[0](out) {
		t.Error("label post-filter accepted a non-matching message")
	}
}
