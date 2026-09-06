package permission

import "strings"

// GlobMatch reports whether s matches the glob pattern. Patterns may use
// '*' (any run of characters) and '?' (exactly one character). Matching
// is case-insensitive: permission patterns describe addresses, where the
// difference between "Alice@X.com" and "alice@x.com" is noise, not policy.
func GlobMatch(pattern, s string) bool {
	return globMatch(strings.ToLower(pattern), strings.ToLower(s))
}

func globMatch(p, s string) bool {
	for len(p) > 0 {
		switch p[0] {
		case '*':
			for len(p) > 0 && p[0] == '*' {
				p = p[1:]
			}
			if len(p) == 0 {
				return true
			}
			for i := 0; i <= len(s); i++ {
				if globMatch(p, s[i:]) {
					return true
				}
			}
			return false
		case '?':
			if len(s) == 0 {
				return false
			}
			p, s = p[1:], s[1:]
		default:
			if len(s) == 0 || s[0] != p[0] {
				return false
			}
			p, s = p[1:], s[1:]
		}
	}
	return len(s) == 0
}

// MatchAddress reports whether addr satisfies an address pattern.
// Patterns may be:
//
//	"help@support.com"  exact address
//	"@support.com"      any user at exactly that domain
//	"support.com"       any user at exactly that domain (bare domain)
//	"help@*"            glob
//
// Matching is case-insensitive. Domain matching is exact: "@support.com"
// does not match "help@mail.support.com". An empty pattern matches
// nothing (an empty pattern list, by contrast, means "no constraint").
func MatchAddress(pattern, addr string) bool {
	if pattern == "" {
		return false
	}
	if strings.ContainsAny(pattern, "*?") {
		return GlobMatch(pattern, addr)
	}
	p, a := strings.ToLower(pattern), strings.ToLower(addr)
	at := strings.IndexByte(a, '@')
	if at < 0 {
		// No domain in the address: only an exact match can work.
		return p == a
	}
	domain := a[at+1:]
	switch {
	case strings.HasPrefix(p, "@"):
		return domain == p[1:]
	case !strings.Contains(p, "@") && strings.Contains(p, "."):
		return domain == p
	default:
		return p == a
	}
}

// isExactAddress reports whether the pattern is a plain address — no
// glob characters, not a domain pattern — that a provider can match
// exactly in a server-side query.
func isExactAddress(pat string) bool {
	return !strings.ContainsAny(pat, "*?") && strings.Contains(pat, "@") && !strings.HasPrefix(pat, "@")
}
