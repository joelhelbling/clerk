// Package provider defines clerk's mail-backend adapter interface.
//
// Adapters (Gmail first) are called only after the permission engine
// has authorized the operation; they do not re-check policy. The
// enforcement invariant for reads lives across this boundary: the
// caller compiles the profile's read constraints with
// permission.CompileRead (server query + post-filters), passes the
// result to the adapter, and the adapter applies the post-filters
// before returning anything. An adapter never returns a message that
// fails a post-filter.
package provider

import (
	"context"

	"clerk/internal/permission"
)

// Provider is a mail backend. All methods act on one account (the
// adapter is constructed per account).
type Provider interface {
	// Name is the provider identifier (e.g. "gmail").
	Name() string

	// Capabilities declares what this provider can express
	// server-side and what per-message metadata it exposes. Callers
	// use it with permission.CompileRead.
	Capabilities() permission.Capabilities

	// Search returns messages matching the compiled read query,
	// post-filtered. Messages dropped by post-filters are counted in
	// PostFiltered, never returned.
	Search(ctx context.Context, req SearchRequest) (*SearchResult, error)

	// Get fetches one message including its body. A message outside
	// the agent's visible scope (post-filters fail) yields an
	// OutsideScope error; the command layer maps it to a
	// permission_denied with the profile's read constraints.
	Get(ctx context.Context, req GetRequest) (*FullMessage, error)

	// CreateDraft creates a draft. Idempotent: a retry within the
	// ledger window returns the prior draft id with Deduplicated set.
	CreateDraft(ctx context.Context, spec DraftSpec) (*DraftResult, error)

	// UpdateDraft replaces a draft's content.
	UpdateDraft(ctx context.Context, id string, spec DraftSpec) (*Draft, error)

	// ListDrafts lists drafts on the account.
	ListDrafts(ctx context.Context, req ListRequest) (*DraftListResult, error)

	// GetDraft fetches one draft.
	GetDraft(ctx context.Context, id string) (*Draft, error)

	// Send sends a message. Idempotent like CreateDraft.
	Send(ctx context.Context, spec SendSpec) (*SendResult, error)

	// SendDraft sends a stored draft (consuming it). Idempotent: a
	// retry after success returns the prior message id instead of
	// failing on the now-missing draft.
	SendDraft(ctx context.Context, id string) (*SendResult, error)

	// Modify adds and removes labels on a message.
	Modify(ctx context.Context, spec ModifySpec) error

	// Move moves a message from Source to Destination (both
	// normalized location names).
	Move(ctx context.Context, spec MoveSpec) error

	// Archive takes a message out of the inbox (Gmail: remove the
	// INBOX label; folder-based providers: move to Archive).
	Archive(ctx context.Context, messageID string) error

	// Delete removes a message (Gmail: to the trash).
	Delete(ctx context.Context, messageID string) error
}

// SearchRequest carries a compiled read query and paging.
type SearchRequest struct {
	// Query is the permission engine's compiled read constraints.
	Query permission.CompiledRead
	// Limit bounds the page size; 0 means the provider default.
	Limit int
	// PageToken is an opaque cursor from a prior SearchResult.
	PageToken string
}

// SearchResult is one post-filtered page.
type SearchResult struct {
	// Messages never includes a message that failed a post-filter.
	Messages []permission.Message
	// PageToken is the opaque cursor for the next page (empty when
	// exhausted).
	PageToken string
	// TotalResults is the server-reported count matching the
	// server-side query — BEFORE post-filters, so it can exceed what
	// the client actually sees. -1 when the provider reports none.
	TotalResults int64
	// PostFiltered counts messages dropped by client-side
	// post-filters on this page. The command layer reports it
	// (post_filtered: true) when nonzero.
	PostFiltered int
}

// GetRequest fetches one message by id under a compiled read query.
type GetRequest struct {
	MessageID string
	Query     permission.CompiledRead
}

// FullMessage is a fetched message including its body.
type FullMessage struct {
	permission.Message
	// Body is the plain-text body.
	Body string
	// ThreadID is the provider thread (Gmail thread id).
	ThreadID string
}

// ListRequest pages a list.
type ListRequest struct {
	Limit     int
	PageToken string
}

// DraftSpec is the content of a draft.
type DraftSpec struct {
	To      []string
	Cc      []string
	Subject string
	Body    string
}

// Draft is a stored draft.
type Draft struct {
	ID      string
	To      []string
	Cc      []string
	Subject string
	Body    string
}

// DraftResult reports a created (or deduplicated) draft.
type DraftResult struct {
	Draft
	// Deduplicated is true when the id came from the idempotency
	// ledger, not a fresh API call.
	Deduplicated bool
}

// DraftListResult is one page of drafts.
type DraftListResult struct {
	Drafts    []Draft
	PageToken string
}

// SendSpec is the content of a send.
type SendSpec struct {
	To      []string
	Cc      []string
	Bcc     []string
	Subject string
	Body    string
}

// SendResult reports a sent message.
type SendResult struct {
	MessageID string
	ThreadID  string
	// Deduplicated is true when the id came from the idempotency
	// ledger, not a fresh API call.
	Deduplicated bool
}

// ModifySpec adds and removes labels on a message.
type ModifySpec struct {
	MessageID    string
	AddLabels    []string
	RemoveLabels []string
}

// MoveSpec moves a message between locations. Source is the message's
// current location, resolved by the caller (the command layer resolves
// it when the profile constrains move sources).
type MoveSpec struct {
	MessageID   string
	Source      string
	Destination string
}

// OutsideScope indicates that a fetched message failed the agent's
// read post-filters. Adapters return it; the command layer maps it to
// a permission_denied error (exit 2) that enumerates the profile's
// read constraints.
type OutsideScope struct {
	MessageID string
}

func (o OutsideScope) Error() string {
	return "message " + o.MessageID + " is outside the agent's visible scope"
}
