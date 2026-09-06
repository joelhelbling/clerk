package permission

import "testing"

func TestGlobMatch(t *testing.T) {
	cases := []struct {
		pattern, s string
		want       bool
	}{
		{"*", "", true},
		{"*", "anything at all", true},
		{"help@*", "help@support.com", true},
		{"help@*", "bob@support.com", false},
		{"*@support.com", "help@support.com", true},
		{"*@support.com", "help@support.co", false},
		{"?elp@x.com", "help@x.com", true},
		{"?elp@x.com", "elp@x.com", false},
		{"a**c", "ac", true},
		{"a**c", "abbbc", true},
		{"a**c", "ab", false},
		{"HELP@*", "help@X.com", true}, // case-insensitive
		{"help@*", "HELP@x.com", true},
		{"plain", "plain", true},
		{"plain", "plainly", false},
		{"", "", true},
		{"", "x", false},
	}
	for _, c := range cases {
		if got := GlobMatch(c.pattern, c.s); got != c.want {
			t.Errorf("GlobMatch(%q, %q) = %v, want %v", c.pattern, c.s, got, c.want)
		}
	}
}

func TestMatchAddress(t *testing.T) {
	cases := []struct {
		pattern, addr string
		want          bool
	}{
		// exact addresses
		{"help@support.com", "help@support.com", true},
		{"HELP@Support.COM", "help@support.com", true},
		{"help@support.com", "help@other.com", false},
		// @domain patterns: any user at exactly that domain
		{"@support.com", "help@support.com", true},
		{"@support.com", "help@other.com", false},
		{"@support.com", "help@mail.support.com", false},
		// bare domain patterns
		{"support.com", "help@support.com", true},
		{"support.com", "help@other.com", false},
		{"support.com", "help@mail.support.com", false},
		// globs
		{"help@*", "help@support.com", true},
		{"help@*", "bob@support.com", false},
		{"*@customer.com", "alice@customer.com", true},
		// addresses without a domain can only match exactly
		{"@support.com", "nolocalpart", false},
		{"help@support.com", "nolocalpart", false},
		// an empty pattern matches nothing
		{"", "help@support.com", false},
	}
	for _, c := range cases {
		if got := MatchAddress(c.pattern, c.addr); got != c.want {
			t.Errorf("MatchAddress(%q, %q) = %v, want %v", c.pattern, c.addr, got, c.want)
		}
	}
}
