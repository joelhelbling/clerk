package permission

import (
	"fmt"
	"strings"

	"clerk/internal/clerkerr"
)

// Operation names, as reported in agent-context and error messages.
const (
	OpRead    = "read"
	OpSend    = "send"
	OpDraft   = "draft"
	OpLabel   = "label"
	OpMove    = "move"
	OpArchive = "archive"
	OpDelete  = "delete"
)

// All Check* functions return nil when the operation is allowed, or a
// *clerkerr.Error with CodePermissionDenied (exit code 2: do not retry,
// report to the user). Denials enumerate what IS permitted in the
// Allowed field so an agent can self-correct in one retry — the
// agent's own profile is not a secret from the agent.

// CheckRead reports whether the profile may read messages. The *shape*
// of what is visible is enforced by CompileRead, not here.
func CheckRead(p *Profile) *clerkerr.Error {
	if p.Read.Enabled {
		return nil
	}
	return deniedOp(p, OpRead)
}

// SendRequest describes a send operation for permission checking.
type SendRequest struct {
	To      []string
	Cc      []string
	Bcc     []string
	Subject string
	Body    string
}

// CheckSend reports whether the profile may send the message described
// by req.
//
// Recipient semantics:
//
//   - each To address must match a pattern in send.to (empty list =
//     unrestricted);
//   - each Cc address must match a pattern in send.cc (empty list =
//     unrestricted);
//   - each Bcc address must match a pattern in send.to. There is no
//     separate bcc list on purpose: bcc is an exfiltration vector, so
//     it never receives looser constraints than to.
//   - require_recipient, when set, forbids an empty To.
func CheckSend(p *Profile, req SendRequest) *clerkerr.Error {
	if !p.Send.Enabled {
		return deniedOp(p, OpSend)
	}
	if p.Send.RequireRecipient && len(req.To) == 0 {
		return clerkerr.PermissionDenied(
			fmt.Sprintf("send denied for agent %q: no recipients — the profile requires at least one To address", p.Identity.Name),
			p.Send.To)
	}
	if err := checkRecipients(p, req.To, p.Send.To, "To"); err != nil {
		return err
	}
	if err := checkRecipients(p, req.Cc, p.Send.Cc, "Cc"); err != nil {
		return err
	}
	if err := checkRecipients(p, req.Bcc, p.Send.To, "Bcc"); err != nil {
		return err
	}
	return nil
}

// checkRecipients verifies every address against the pattern list. An
// empty pattern list imposes no constraint on that recipient kind.
func checkRecipients(p *Profile, addrs, patterns []string, kind string) *clerkerr.Error {
	if len(patterns) == 0 {
		return nil
	}
	for _, a := range addrs {
		if !matchesAny(a, patterns) {
			return clerkerr.PermissionDenied(
				fmt.Sprintf("send denied for agent %q: %s %q does not match allowed patterns %v",
					p.Identity.Name, kind, a, patterns),
				patterns)
		}
	}
	return nil
}

// matchesAny reports whether addr matches at least one pattern.
func matchesAny(addr string, patterns []string) bool {
	for _, pat := range patterns {
		if MatchAddress(pat, addr) {
			return true
		}
	}
	return false
}

// matchesAnyList reports whether any address in addrs matches any
// pattern.
func matchesAnyList(addrs, patterns []string) bool {
	for _, a := range addrs {
		if matchesAny(a, patterns) {
			return true
		}
	}
	return false
}

// CheckDraft reports whether the profile may create or edit drafts.
// Draft is discrete from send: a profile may draft without sending.
func CheckDraft(p *Profile) *clerkerr.Error {
	if p.Draft.Enabled {
		return nil
	}
	return deniedOp(p, OpDraft)
}

// LabelRequest describes a label add/remove for permission checking.
type LabelRequest struct {
	Label  string
	Remove bool // true = remove from message, false = add
}

// CheckLabel reports whether the profile may add or remove req.Label on
// a message.
//
// Add: when label.allowed is non-empty, the label must be in it;
// otherwise the label may be applied only if can_create is set.
// Remove: can_remove must be set, and when label.allowed is non-empty
// the label must be in it — the profile cannot reach outside its label
// set in either direction.
func CheckLabel(p *Profile, req LabelRequest) *clerkerr.Error {
	if !p.Label.Enabled {
		return deniedOp(p, OpLabel)
	}
	if len(p.Label.Allowed) > 0 && !contains(p.Label.Allowed, req.Label) {
		return clerkerr.PermissionDenied(
			fmt.Sprintf("label %s denied for agent %q: %q is not in the allowed labels %v",
				labelVerb(req), p.Identity.Name, req.Label, p.Label.Allowed),
			p.Label.Allowed)
	}
	if req.Remove {
		if !p.Label.CanRemove {
			return clerkerr.PermissionDenied(
				fmt.Sprintf("label remove denied for agent %q: can_remove is not enabled", p.Identity.Name),
				nil)
		}
		return nil
	}
	if len(p.Label.Allowed) == 0 && !p.Label.CanCreate {
		return clerkerr.PermissionDenied(
			fmt.Sprintf("label add denied for agent %q: profile cannot create labels (can_create is not set)", p.Identity.Name),
			nil)
	}
	return nil
}

func labelVerb(req LabelRequest) string {
	if req.Remove {
		return "remove"
	}
	return "add"
}

// MoveRequest describes a move for permission checking. Source is the
// message's current location; the command layer resolves it before
// checking when the profile constrains sources.
type MoveRequest struct {
	Source      string
	Destination string
}

// CheckMove reports whether the profile may move a message from
// req.Source to req.Destination. Empty lists impose no constraint. A
// sources constraint fails closed with an empty req.Source rather than
// guessing where the message is.
func CheckMove(p *Profile, req MoveRequest) *clerkerr.Error {
	if !p.Move.Enabled {
		return deniedOp(p, OpMove)
	}
	if len(p.Move.Sources) > 0 {
		if req.Source == "" {
			return clerkerr.PermissionDenied(
				fmt.Sprintf("move denied for agent %q: source location is unknown; the profile constrains moves to sources %v",
					p.Identity.Name, p.Move.Sources),
				p.Move.Sources)
		}
		if !contains(p.Move.Sources, req.Source) {
			return clerkerr.PermissionDenied(
				fmt.Sprintf("move denied for agent %q: source %q is not in the allowed sources %v",
					p.Identity.Name, req.Source, p.Move.Sources),
				p.Move.Sources)
		}
	}
	if len(p.Move.Destinations) > 0 && !contains(p.Move.Destinations, req.Destination) {
		return clerkerr.PermissionDenied(
			fmt.Sprintf("move denied for agent %q: destination %q is not in the allowed destinations %v",
				p.Identity.Name, req.Destination, p.Move.Destinations),
			p.Move.Destinations)
	}
	return nil
}

// CheckArchive reports whether the profile may archive messages.
func CheckArchive(p *Profile) *clerkerr.Error {
	if p.Archive.Enabled {
		return nil
	}
	return deniedOp(p, OpArchive)
}

// CheckDelete reports whether the profile permits deletion at all. It
// does NOT cover the invocation-level --force requirement, which the
// command layer enforces: enabling delete permits the capability, it is
// not consent for any particular deletion.
func CheckDelete(p *Profile) *clerkerr.Error {
	if p.Delete.Enabled {
		return nil
	}
	return deniedOp(p, OpDelete)
}

// contains reports whether s is in list (exact, case-sensitive:
// adapters normalize label and location names before calling Check*).
func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// deniedOp builds an "operation not enabled" denial, enumerating the
// operations that ARE enabled so an agent can pivot.
func deniedOp(p *Profile, op string) *clerkerr.Error {
	ops := p.enabledOps()
	msg := fmt.Sprintf("%s is not enabled for agent %q", op, p.Identity.Name)
	if len(ops) > 0 {
		msg += " — enabled operations: " + strings.Join(ops, ", ")
	} else {
		msg += " — no operations are enabled"
	}
	return clerkerr.PermissionDenied(msg, ops)
}

// enabledOps lists the operations this profile permits, in a fixed
// order (introspection and denial messages).
func (p *Profile) enabledOps() []string {
	var ops []string
	if p.Read.Enabled {
		ops = append(ops, OpRead)
	}
	if p.Send.Enabled {
		ops = append(ops, OpSend)
	}
	if p.Draft.Enabled {
		ops = append(ops, OpDraft)
	}
	if p.Label.Enabled {
		ops = append(ops, OpLabel)
	}
	if p.Move.Enabled {
		ops = append(ops, OpMove)
	}
	if p.Archive.Enabled {
		ops = append(ops, OpArchive)
	}
	if p.Delete.Enabled {
		ops = append(ops, OpDelete)
	}
	return ops
}
