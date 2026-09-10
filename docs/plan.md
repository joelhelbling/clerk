# clerk — build plan & progress

Resume document. Read this first, then `docs/sketch.md` (design
intent, source of truth) and `AGENTS.md` (how to work in this repo,
including commit signing).

State at last update: branch `main`, 3 signed commits, tree clean,
`go build` + `go test -race ./...` green.

## Phases

| # | Phase | Status | Commit |
|---|-------|--------|--------|
| 0 | Skeleton + idempotency ledger | ✅ done | `0c178f7` |
| 1 | Permission engine (TDD) | ✅ done | `f592d61` |
| 2 | Provider interface + Gmail adapter | ⬜ **next** | — |
| 3 | Agent-facing commands | ⬜ planned | — |
| 4 | Human-facing admin surface | ⬜ planned | — |
| 5 | Companion skill + feedback command | ⬜ planned | — |

(Commit `3745010` is the initial docs-only commit.)

## Phase 0 — done (`0c178f7`)

- `cmd/clerk/main.go`: cobra root + global flags (`--agent/-a`,
  `--account`, `--dry-run`, `--limit/-l` default 25, `--plain`,
  `--json` no-op). Errors render as JSON on stdout; exit code from
  clerkerr taxonomy.
- `internal/clerkerr`: typed errors (code/message/allowed/
  permission_denied); exit codes 0/1/2/3.
- `internal/output`: JSON default, NDJSON for streams, stderr hints.
- `internal/agent`: identity resolution — flag > `CLERK_AGENT` >
  `default`.
- `internal/ledger`: idempotency ledger — auto-derived keys (sha256
  of kind + content fields), 24h window, append-only JSONL at
  `~/.config/clerk/idempotency.jsonl` (mode 600).

## Phase 1 — done (`f592d61`)

`internal/permission`, provider-agnostic, 88.5% statement coverage:

- **config.go** — TOML profile types; `Loader` with tier fallback
  `/etc/clerk/agents/` → `~/.config/clerk/agents/` (tier reported in
  `LoadResult`); agent-name traversal validation; cross-field
  validation (`identity.name` must match file name, `newer_than` =
  positive `Nh|d|w`, subject regex compiles); ownership check:
  writable-by-current-user profile → warning, `strict = true` in
  `/etc/clerk/config.toml` → hard refusal as permission_denied
  (exit 2).
- **engine.go** — `Check{Read,Send,Draft,Label,Move,Archive,Delete}`.
  Denials are permission_denied and enumerate the allowed set. Draft
  and send are discrete. Move: a sources constraint fails closed when
  the source location is unknown.
- **query.go** — `CompileRead(read, caps)` → Gmail q string +
  residual post-filters; `Capabilities` struct +
  `GmailCapabilities()`; inexpressible constraints are errors, never
  ignored. `Message` is the normalized provider-neutral view adapters
  map into.
- **match.go** — case-insensitive glob (`*`, `?`) + address patterns
  (exact / `@domain` / bare domain / glob).
- `config/` — example profiles (support-bot, read-only, sender-only,
  researcher); `TestExampleProfilesLoad` keeps them valid.

### Design decisions made in Phase 1 (binding unless revisited —
record any revisit here)

1. **Conservative v1 pushdown.** Only unambiguous single terms go
   into `q`: single label / `in:inbox`, single `category:`,
   `is:unread`, exact `from:`/`to:` address, `newer_than` in exact
   days. Multi-value lists, globs, domain patterns, and subject regexes
   post-filter. Reason: Gmail q documents an `OR` keyword but no
   grouping construct, so a multi-value OR group combined with ANDed
   terms cannot be rendered unambiguously — and a wrong render would
   silently widen visibility. **Phase 2 should verify OR/brace
   grouping and `from:<domain>` against the live API and, if safe,
   extend pushdown.**
2. **Bcc is always constrained by the `to` patterns** (no separate
   bcc list in the profile) — bcc is an exfiltration vector.
3. Empty list = no constraint; within a list = OR.
4. Fail-closed corners: categories on a provider without category
   support → error; move with sources constrained + unknown source →
   denial (command layer resolves the location first).
5. `reply_only` (sketch open question) deferred — will slot into
   `CheckSend` later.
6. Label/location matching is exact, case-sensitive; adapters
   normalize names before calling Check.

## Phase 2 — NEXT: provider interface + Gmail adapter

Scope (from sketch + settled decisions):

1. `internal/provider` — adapter interface (roughly `Search`, `Get`,
   `CreateDraft`, `Send`, `Modify`, `Delete`) plus a capability
   declaration that returns `permission.Capabilities`.
2. `internal/auth` — OAuth flow for Gmail; token storage in
   `~/.config/clerk/tokens/` (mode 600) or OS keychain; account TOML
   at `~/.config/clerk/accounts/<name>.toml` (`provider`, oauth
   client ref). Tokens are NOT policy (agent-writable is fine);
   profiles stay above the write horizon.
3. `internal/provider/gmail` — Gmail adapter
   (`google.golang.org/api/gmail/v1`):
   - Map Gmail message → `permission.Message` (labelIds → Labels with
     INBOX normalization, categoryHeaders → Categories, internalDate
     → ReceivedAt, unread flag).
   - Search: send `CompiledRead.ServerQuery` as `messages.list` q
     (consider `labelIds` param), apply PostFilters client-side, count
     dropped messages (reporting seam for Phase 3's
     `post_filtered: true` + count).
   - Send / draft-create wired to `internal/ledger` (auto-derived
     idempotency key, 24h window) — a retried send returns the prior
     message id.
   - `--account` selection constrained by `profile.Identity.Accounts`
     (empty accounts list = no account allowed).
4. **Live verification of Phase 1's pushdown assumptions** (decision
   #1): OR/brace grouping in q, `from:<domain>` matching, `category:`
   operator — then extend `GmailCapabilities()`/pushdown accordingly.
5. Tests offline: fake the Gmail HTTP layer (custom
   `http.RoundTripper`/transport), table-driven; no real API calls.

## Phase 3 — agent-facing commands (planned)

- Commands: `messages list/get/search`, `drafts create/list/get/
  update`, `send`, `send-draft`, `labels add/remove/list`, `move`,
  `archive`, `delete --force`, `agent-context`.
- Per-command flow: resolve agent → `loader.Load` (report tier +
  warnings on stderr) → account check → `Check*` (denial → exit 2) →
  `--dry-run` gate → provider call → return ids → JSON on stdout.
- `--dry-run` on every mutation; `--idempotency-key` override (auto-
  derived by default); `--page-token` (opaque passthrough) +
  `--page-all` (NDJSON); bounded output with truncation hints;
  `post_filtered: true` + count reported when post-filters ran.
- `agent-context` is generated FROM the cobra command table (cannot
  drift): command surface + this agent's effective permissions &
  accounts + version.
- Verb-whitelist lint on the command table (scoped exception:
  `labels add/remove` — sub-resource membership, not create).

## Phase 4 — admin surface (planned)

`sudo clerk admin init | profiles new <name> --template <t> |
accounts new <name> --provider gmail`; may prompt (human-facing);
scaffolds and validates but does NOT author policy — the human edits
TOML. Templates come from `config/`.

## Phase 5 — companion skill + feedback (planned)

Claude Code plugin (own marketplace repo) with a thin skill: run
`clerk agent-context` first and trust it over memory; teach workflows
the surface doesn't make obvious (draft-then-human-sends, `--dry-run`
before `send`, exit 2 = policy not bug — report, don't retry); ship
example profiles. `clerk feedback <text>` appends to
`~/.config/clerk/feedback.jsonl`, advertised in agent-context.

## Settled decisions (carry across all phases)

- Idempotency auto-derived by default (hash of to+cc+subject+body,
  24h window, ledger JSONL); explicit `--idempotency-key` overrides
  (flag lands in Phase 3).
- Cursor pagination: `--page-token` + `--page-all`.
- `agent-context` generated from the cobra table (Phase 3).
- Verb whitelist + scoped exception (Phase 3).
- Principle 8 (async jobs / `--wait`) is N/A — email operations are
  synchronous.
- All commits are signed via Secretive (see `AGENTS.md`).

## Open questions (from the sketch; undecided)

- `reply_only` under `[send]` — reply to readable threads, no
  initiating (support-bot use case). Deferred past Phase 1.
- `forward` as its own gate (exfiltration risk).
- `delete` semantics: trash by default with `--force --permanent`?
- Post-filter honesty note on stderr (fold into Phase 3).

## Notes for the resuming agent

- Commit signing: see `AGENTS.md`. Never bypass signing; on "agent
  refused operation" follow that file's diagnostic checklist (most
  often: relaunch the Secretive app).
- `.dirge/` is previous-session state (gitignored). Its SQLite DB
  (`state.db`, `messages`/`memories` tables) contains the original
  planning conversation — useful if this file is missing context.
- Keep `go test -race ./...` green and `gofmt -l .` empty before
  committing.
