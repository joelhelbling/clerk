package permission

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Message is the normalized, provider-neutral view of an email message
// that post-filters operate on. Provider adapters map provider messages
// into this shape (e.g. Gmail labelIds → Labels, categoryHeaders →
// Categories, "is in INBOX" → Labels containing "INBOX"). Adapters
// normalize label and location names before permission checks.
type Message struct {
	ID         string
	From       string
	To         []string
	Cc         []string
	Bcc        []string // usually not visible to a recipient; adapters may leave empty
	Subject    string
	Labels     []string
	Categories []string
	Unread     bool
	ReceivedAt time.Time
}

// Capabilities declares what a provider can express server-side and
// what message metadata it exposes for client-side post-filtering.
// Adapters construct these; CompileRead uses them to decide the
// server/post-filter split for each constraint.
type Capabilities struct {
	// ServerLabels: filter by a single label/folder term.
	ServerLabels bool
	// ServerCategories: filter by a single category term.
	ServerCategories bool
	// ServerReadState: filter by read/unread state.
	ServerReadState bool
	// ServerTime: filter by age (newer_than).
	ServerTime bool
	// ServerExactAddress: filter by an exact from:/to: address.
	ServerExactAddress bool
	// HasCategoryMetadata: per-message category metadata is returned,
	// so categories can be post-filtered when the provider cannot
	// filter them server-side.
	HasCategoryMetadata bool
}

// GmailCapabilities is the v1 declaration for the Gmail adapter.
//
// v1 pushes only unambiguous single terms: multi-value lists, glob and
// domain patterns, and subject regexes are post-filtered. Gmail's q
// syntax documents an OR keyword but no grouping construct, so a
// multi-value OR group cannot be combined unambiguously with other
// ANDed terms — pushing it would risk silently widening visibility,
// which the enforcement invariant forbids. Better pushdown can be
// enabled once grouping is verified against the live API.
func GmailCapabilities() Capabilities {
	return Capabilities{
		ServerLabels:        true,
		ServerCategories:    true,
		ServerReadState:     true,
		ServerTime:          true,
		ServerExactAddress:  true,
		HasCategoryMetadata: true,
	}
}

// PostFilter is a residual client-side predicate over fetched messages.
type PostFilter func(Message) bool

// CompiledRead is the result of compiling read constraints: the
// server-side query plus the residual client-side filters. Every
// constraint lands in exactly one of the two; anything a provider
// cannot express at all is an error.
type CompiledRead struct {
	// ServerQuery is the provider-native query (a Gmail q string).
	// Terms are space-joined (AND). Empty when nothing is pushed down.
	ServerQuery string
	// PostFilters are applied, in order, to every fetched Message.
	PostFilters []PostFilter
}

// CompileRead compiles the profile's read constraints into a provider
// query and post-filters. It is pure (no I/O) and fails closed: a
// constraint the provider cannot express server-side AND cannot
// post-filter is an error, never a silent widening.
func CompileRead(read Read, caps Capabilities) (*CompiledRead, error) {
	var q []string
	var post []PostFilter

	// labels: one label → server term; several → post-filter (OR
	// within the list).
	switch {
	case len(read.Labels) == 1 && caps.ServerLabels:
		q = append(q, labelTerm(read.Labels[0]))
	case len(read.Labels) > 1:
		want := read.Labels
		post = append(post, func(m Message) bool {
			for _, l := range want {
				if contains(m.Labels, l) {
					return true
				}
			}
			return false
		})
	}

	// categories: one → server term when supported; otherwise
	// post-filter when the provider exposes category metadata;
	// otherwise fail closed.
	switch {
	case len(read.Categories) == 1 && caps.ServerCategories:
		q = append(q, "category:"+read.Categories[0])
	case len(read.Categories) > 0 && caps.HasCategoryMetadata:
		want := read.Categories
		post = append(post, func(m Message) bool {
			for _, c := range want {
				if contains(m.Categories, c) {
					return true
				}
			}
			return false
		})
	case len(read.Categories) > 0:
		return nil, fmt.Errorf("read constraint not supported: categories %v — this provider has no category filtering", read.Categories)
	}

	if read.UnreadOnly {
		if caps.ServerReadState {
			q = append(q, "is:unread")
		} else {
			post = append(post, func(m Message) bool { return m.Unread })
		}
	}

	// senders: a single exact address → server term; globs, domain
	// patterns, and multi-value lists → post-filter.
	if len(read.Senders) == 1 && caps.ServerExactAddress && isExactAddress(read.Senders[0]) {
		q = append(q, "from:"+read.Senders[0])
	} else if len(read.Senders) > 0 {
		pats := read.Senders
		post = append(post, func(m Message) bool { return matchesAny(m.From, pats) })
	}

	// recipients: same split; post-filtered against To, Cc, and Bcc.
	if len(read.Recipients) == 1 && caps.ServerExactAddress && isExactAddress(read.Recipients[0]) {
		q = append(q, "to:"+read.Recipients[0])
	} else if len(read.Recipients) > 0 {
		pats := read.Recipients
		post = append(post, func(m Message) bool {
			return matchesAnyList(m.To, pats) || matchesAnyList(m.Cc, pats) || matchesAnyList(m.Bcc, pats)
		})
	}

	// subject_pattern: regexes are always post-filtered (no provider
	// q operator expresses them).
	if read.subjectRE != nil {
		re := read.subjectRE
		post = append(post, func(m Message) bool { return re.MatchString(m.Subject) })
	}

	// newer_than: pushed only when expressible exactly in the
	// provider's time unit; otherwise post-filter against a local
	// cutoff.
	if read.NewerThan != "" {
		if term, ok := newerThanTerm(read.NewerThan); ok && caps.ServerTime {
			q = append(q, "newer_than:"+term)
		} else {
			cutoff := time.Now().Add(-read.duration())
			post = append(post, func(m Message) bool { return !m.ReceivedAt.Before(cutoff) })
		}
	}

	return &CompiledRead{ServerQuery: strings.Join(q, " "), PostFilters: post}, nil
}

// duration returns the parsed time window. The loader fills newerDur
// at validation time; a Read built directly (tests, future callers)
// falls back to parsing NewerThan here. An unparseable window yields
// zero, which makes the post-filter fail closed (nothing old passes).
func (r Read) duration() time.Duration {
	if r.newerDur != 0 {
		return r.newerDur
	}
	d, err := ParseDuration(r.NewerThan)
	if err != nil {
		return 0
	}
	return d
}

// labelTerm renders a label as a Gmail q term. INBOX is a system
// location, not a user label: it maps to in:inbox.
func labelTerm(label string) string {
	if label == "INBOX" {
		return "in:inbox"
	}
	return "label:" + label
}

// newerThanTerm renders a validated newer_than value as a Gmail q
// term. It succeeds only when the value is expressible exactly in
// Gmail's day unit: d passes through, w becomes 7d, and h only when a
// whole number of days. Otherwise ok is false and the caller
// post-filters.
func newerThanTerm(raw string) (string, bool) {
	n, err := strconv.Atoi(raw[:len(raw)-1])
	if err != nil || n <= 0 {
		return "", false // cannot happen: validated at load
	}
	switch raw[len(raw)-1] {
	case 'd':
		return raw, true
	case 'w':
		return fmt.Sprintf("%dd", n*7), true
	case 'h':
		if n%24 != 0 {
			return "", false
		}
		return fmt.Sprintf("%dd", n/24), true
	}
	return "", false
}
