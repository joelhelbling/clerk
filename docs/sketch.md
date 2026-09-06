# clerk — Email CLI for Agents

A Go CLI that wraps email providers (Gmail first; IMAP and Outlook later) with a
**client-side permission engine**. Focused exclusively on email. Each agent gets a
named permission profile that constrains what it can do and what data it can see —
enforced before any API call, and **editable only by a human with sudo**.

## Core Idea

Three nested gates:

- **OAuth** = coarse gate (can this app talk to the provider at all)
- **Permission profile** = fine-grained policy layer constraining *what* each agent
  can do with *what data*, enforced client-side before any API call
- **Root ownership** = profiles live above the agent's write horizon, so an agent
  cannot rewrite its own permissions

The CLI is called `clerk`. It uses a static command set (not Discovery Service) and
exposes email operations as structured CLI commands with JSON output.

## Permission Model

Each agent has a TOML profile. Profiles are **provider-agnostic** — the permission
model is the product; providers are adapters.

```toml
# /etc/clerk/agents/support-bot.toml  (root-owned, mode 644)

[identity]
name = "support-bot"
description = "Handles customer support email"
accounts = ["work-gmail"]               # which account(s) this agent may use

[read]
enabled = true
# Which messages are visible (all constraints are ANDed):
labels = ["INBOX", "support"]          # labels (Gmail) / folders (IMAP, Outlook)
categories = ["primary", "social"]      # Gmail category filter (capability-gated)
unread_only = false                     # restrict to unread
senders = ["@support.com", "help@*"]    # glob patterns
recipients = ["support@company.com"]    # glob patterns
subject_pattern = ""                    # regex, empty = no constraint
newer_than = "30d"                      # time window

[send]
enabled = false
# If enabled, can constrain:
to = ["@customer.com"]                  # only send to these patterns
cc = []
require_recipient = true                # must have valid recipient

[draft]
enabled = true
# Can create and edit drafts, but not send them

[label]
enabled = false
allowed = ["support", "escalated"]     # only these labels can be applied
can_create = false                      # can't create new labels
can_remove = true                       # can remove labels from messages

[move]
enabled = false
destinations = ["INBOX", "support"]    # only move to these
sources = ["INBOX"]                     # only move from these

[archive]
enabled = true

[delete]
enabled = false
```

### Permission Categories

| Permission | Description |
|------------|-------------|
| `read` | Can read/list/search messages. Constrainable by labels/folders, categories, read state, senders, recipients, subject patterns, date ranges. |
| `send` | Can send messages. Discrete from draft. Constrainable by recipient patterns. |
| `draft` | Can create and edit drafts. Does NOT imply send. |
| `label` | Can add/remove labels on messages. Constrainable to specific labels. |
| `move` | Can move messages between labels/folders. Constrainable by source/destination. |
| `archive` | Can archive messages (remove INBOX label / move to Archive folder). |
| `delete` | Can delete messages. Requires `--force` at invocation even when enabled. |

### Key Design Decisions

- **Draft and Send are discrete permissions.** An agent can have draft access
  without send access, or send without read.
- **Read is constrainable.** Not just on/off — restrict by labels, categories,
  read/unread state, sender/recipient patterns, subject patterns, time windows.
- **Each agent gets its own profile.** One agent gets read + draft, another gets
  send-only with no read access.
- **Profiles name their allowed accounts.** Account access is itself a permission.
- **Enabled ≠ consent.** A profile enabling `delete` permits the capability; each
  destructive invocation still requires `--force` (retried or mis-generated
  commands must not destroy things silently).

## Human-Only Permission Setup

Convention: the human user has sudo; the agent does not (outside sandboxes).
Profiles exploit that OS boundary directly:

- Profiles are **owned by root, mode 644**: agent's user can read, only a human
  with sudo can write. No seal/hash ceremony needed — the OS enforces it.
- **Lookup order**: `/etc/clerk/agents/` first, `~/.config/clerk/agents/` as a
  dev-mode fallback. clerk reports which tier a profile loaded from.
- **Startup check**: if the loaded profile is writable by the effective user,
  clerk warns loudly on stderr. A `strict = true` in root-owned global config
  (`/etc/clerk/config.toml`) upgrades this to a hard refusal — the strictness
  knob itself lives above the agent's write horizon.
- **Sandboxed environments** (agent may be root): file ownership means nothing;
  the sandbox itself is the boundary. Warn-don't-refuse default keeps clerk
  usable there.
- **Tokens are not policy.** OAuth tokens must be readable/refreshable by the
  agent's user: they live in `~/.config/clerk/` (or the OS keychain), mode 600.
  Tokens answer "can this machine talk to the provider"; profiles answer "what
  may this agent do" — only the second lives out of the agent's reach.

### Admin vs Agent Command Surfaces

Two distinct surfaces:

- **Agent-facing** (non-interactive, JSON, never prompts): all message/draft/send/
  label commands, `agent-context`, read-only profile inspection.
- **Human-facing admin** (requires sudo to be effective, MAY be interactive —
  prompting is a mild agent-repellent and the human is the intended user):

```
sudo clerk admin init                                  # scaffold /etc/clerk
sudo clerk admin profiles new <name> --template read-only
sudo clerk admin accounts new <name> --provider gmail  # OAuth setup flow
clerk admin profiles list                              # read-only, no sudo needed
```

The admin command scaffolds and validates; **it does not author policy**. The
human edits TOML in an editor, via sudo. Setup stays deliberately manual.

## Multi-Provider Architecture

Gmail first; IMAP and Outlook later. Modularity rules:

- **Provider adapters** implement a small interface (roughly `Search`, `Get`,
  `CreateDraft`, `Send`, `Modify`, `Delete`) plus a **capability declaration**
  telling the permission engine what's expressible (e.g. Gmail categories,
  label-vs-folder semantics).
- **Enforcement invariant** lives in the core engine, not adapters: *push
  constraints down to the server where possible, post-filter the rest client-side,
  never return anything unfiltered.*
  - Gmail: read constraints compile to a `q` string (server-side).
  - IMAP: compile to IMAP SEARCH criteria (mostly server-side).
  - `subject_pattern` regex and complex globs: client-side post-filter everywhere.
- **Labels vs folders**: unified "location" concept. `move` is the universal verb;
  `label add/remove` (many-to-one) is capability-gated to providers that support
  it. `archive` = remove INBOX label on Gmail, move to Archive folder on IMAP —
  same intent, per-adapter mechanics.
- **The command surface never leaks the provider.** `clerk messages list` looks
  identical on every backend; differences surface only in `agent-context`
  capability reporting and in which constraints get post-filtered.

### Config Layout

Accounts and agents are orthogonal axes:

```
/etc/clerk/                      # root-owned policy tier
├── config.toml                  # global settings (strict mode, defaults)
└── agents/
    ├── support-bot.toml
    └── researcher.toml

~/.config/clerk/                 # agent-user-writable tier
├── accounts/
│   ├── work-gmail.toml          # provider = "gmail", oauth client ref
│   └── personal.toml            # provider = "imap" (later)
└── tokens/                      # 600, or OS keychain
```

`--account` selects among the agent's *allowed* accounts; defaults when there is
only one.

## Commands

Verbs are ecosystem-standard (`create`/`get`/`list`/`update`/`delete`) and
enforced mechanically via a lint on the command table, not by review.

```
clerk --agent support-bot [--account work-gmail] <command>

# Reading
clerk messages list [--limit N] [--page-all]
clerk messages get <id>
clerk messages search <query>       # constrained by permissions

# Drafts
clerk drafts create --to <addr> --subject <s> --body <b>
clerk drafts list
clerk drafts get <id>
clerk drafts update <id> --body <b>

# Sending
clerk send --to <addr> --subject <s> --body <b> [--cc ...] [--bcc ...]
clerk send-draft <draft_id>

# Labels (capability-gated per provider)
clerk labels add <message_id> --label <name>
clerk labels remove <message_id> --label <name>
clerk labels list

# Organization
clerk move <message_id> --to <location>
clerk archive <message_id>
clerk delete <message_id> --force   # --force required even when profile allows

# Introspection
clerk agent-context                 # versioned JSON: command surface + THIS
                                    # agent's effective permissions & accounts
```

### Agent-Native Behaviors

- **Non-interactive always** (agent surface): no prompts in any code path; all
  input via flags/stdin. TTY detection suppresses ANSI color when piped.
- **`--dry-run` on every mutation**: runs the full permission check and shows
  what would be sent (for `send`: the composed message, validated recipients)
  without sending. This is how agents verify before the irreversible act.
- **Idempotent sends**: `--idempotency-key <k>` (or auto-derived hash of
  to+subject+body within a time window) — a retried send returns the prior
  message id instead of emailing a customer twice. Same for draft creation.
- **Errors that teach**: every permission denial enumerates what IS allowed —
  `send denied: recipient "bob@gmail.com" doesn't match allowed patterns
  [@customer.com]`. Safe to reveal: the agent's own profile isn't a secret from
  the agent. Turns dead-ends into one-retry self-corrections.
- **Bounded output**: default `--limit` of 25; truncation hint on stderr teaches
  a narrower query ("showing 25 of 1,204 — refine with search or raise --limit").
- **Ids in every mutation response** so agents chain without re-searching.

## Output

- Default: structured JSON (accept `--json` as a no-op for agents that
  reflexively pass it; `--plain` for humans)
- `--page-all`: NDJSON stream
- stdout = data, stderr = diagnostics/hints
- Errors: JSON with `error.code`, `error.message`, `error.allowed` (the
  enumerated valid set, when applicable), `error.permission_denied`
- Exit codes: `0` success, `1` API error, `2` permission denied (don't retry —
  report to user), `3` auth error

## Agent Identification

```bash
clerk --agent support-bot messages list
# or
CLERK_AGENT=support-bot clerk messages list
```

Precedence: flag > env > `default` profile.

## Example Agent Profiles

```toml
# agents/researcher.toml — can read and draft, can't send
[read]
enabled = true
labels = ["INBOX"]
[draft]
enabled = true
[send]
enabled = false

# agents/dispatcher.toml — can't read, can send
[read]
enabled = false
[send]
enabled = true
to = ["@company.com", "@partner.org"]
[draft]
enabled = true
```

## Companion Plugin (Marketplace)

Publish a Claude Code plugin (own marketplace repo, same shape as
`agent-native-clis`) containing a **skill** that guides agents in using clerk.
The skill is layer 3 of the introspection story and should be thin:

1. Run `clerk agent-context` first; trust its output over anything memorized
   (so the skill never drifts from the binary).
2. Teach workflows the command surface doesn't make obvious: check-permissions-
   first, draft-then-human-sends, `--dry-run` before `send`, search query
   composition, exit code 2 means policy not bug — report, don't retry.
3. Explain the mental model: permissions are per-agent, enforced before any API
   call, and only a human can change them.

May also ship example agent profiles as templates.

## Project Structure

```
clerk/
├── cmd/clerk/main.go
├── internal/
│   ├── auth/           # OAuth flow, token storage (per-account)
│   ├── provider/       # Adapter interface + capability declarations
│   │   └── gmail/      # Gmail adapter (IMAP, Outlook later)
│   ├── permission/     # The engine (provider-agnostic)
│   │   ├── config.go   # TOML loading, validation, ownership checks
│   │   ├── engine.go   # Check/authorize operations
│   │   └── query.go    # Compile constraints → provider query + post-filters
│   ├── commands/       # Agent-facing command implementations
│   ├── admin/          # Human-facing admin commands (may prompt)
│   ├── output/         # JSON/NDJSON formatters
│   └── clerkerr/       # Typed errors with enumerated allowed-sets
├── config/             # Example agent profiles
│   ├── support-bot.toml
│   ├── sender-only.toml
│   └── read-only.toml
└── go.mod
```

## Tech Stack

- **Language:** Go
- **CLI framework:** cobra
- **Config format:** TOML
- **Gmail API:** `google.golang.org/api/gmail/v1`
- **OAuth:** `golang.org/x/oauth2`

## Open Questions

- **`reply` as a capability**: proposal — distinct flag under `[send]` (e.g.
  `reply_only = true`: can respond to threads it can read, can't initiate).
  Genuinely useful for support-bot profiles.
- **`forward`**: riskier (exfiltration vector — forwarding readable mail to
  arbitrary addresses). Deserves its own gate, or at minimum the same `to`
  pattern constraints as send.
- **`delete` semantics**: trash by default with `--force --permanent` for real
  deletion, mirroring Gmail's own model?
- **Idempotency mechanics**: explicit `--idempotency-key` vs auto-derived hash
  window — pick one, or both?
- **Post-filter honesty**: when client-side filtering ran, note it on stderr;
  pagination counts may look odd otherwise.
- Glob pattern support: Gmail query supports `from:domain.com` but not true
  globs — fallback to client-side filtering for complex patterns.
