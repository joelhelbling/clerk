# clerk

A CLI for AI agents to handle email — with a client-side, per-agent
permission engine that decides what each agent may do and see *before*
any API call is made.

clerk wraps email providers (Gmail first; IMAP and Outlook later) behind
one identical command surface. The permission model is the product;
providers are adapters.

## Why

Email APIs expose everything an agent's owner has access to. clerk
instead puts a policy layer in front of the provider:

- **OAuth** is the coarse gate — can this machine talk to the provider?
- **Permission profiles** are the fine-grained gate — what may *this
  agent* do, and what data may it see?
- **Root-owned profiles** keep the policy above the agent's write
  horizon: an agent can read its rules but cannot rewrite them.

Profiles are TOML files named after the agent they govern, constraining
verbs like `read`, `send`, `draft`, `label`, `move`, `archive`, and
`delete`. Constraints are ANDed; a list of patterns means OR within
the list; an empty list means no constraint. Constraints a provider
cannot express are errors, never silently ignored — anything that can't
be pushed to the server is post-filtered client-side, and nothing
unfiltered is ever returned.

## Status

Early. Phases 0–1 are built: the skeleton, typed-error taxonomy,
output/identity/ledger layers, and the provider-agnostic permission
engine (88%+ statement coverage, tested offline — no network, no real
credentials). The Gmail adapter and the agent-facing command surface
are the next steps.

See [`docs/plan.md`](docs/plan.md) for the current phase status and
[`docs/sketch.md`](docs/sketch.md) for the design intent.

## Install

Requires Go 1.26.

```sh
go build ./...
```

## Configuration

Each agent gets a named profile. Example profiles live in
[`config/`](config/): `read-only`, `researcher`, `sender-only`,
`support-bot`.

Lookup order:

1. `/etc/clerk/agents/<name>.toml` — the production tier
2. `~/.config/clerk/agents/<name>.toml` — dev-mode fallback

The tier a profile loaded from is reported by the CLI. If the loaded
profile is writable by the current user, clerk warns on stderr; with
`strict = true` in `/etc/clerk/config.toml`, that becomes a hard
refusal.

Example — a read-only profile:

```toml
[identity]
name = "read-only"
description = "Read-only access to the inbox"
accounts = ["work-gmail"]

[read]
enabled = true

[send]
enabled = false
```

Design conventions:

- **Enabled ≠ consent.** A profile enabling `delete` permits the
  capability; each destructive invocation still requires `--force` at
  the command line.
- **Draft and send are discrete.** An agent can have draft access
  without send access, or send without read.
- **Tokens are not policy.** OAuth tokens must be readable by the
  agent's user; only the profile lives out of its reach.

## Development

```sh
go build ./...
go test ./...          # go test -race ./... for a full pass
gofmt -l . && go vet ./...
```

All permission and provider logic is tested offline — no network, no
GCP project, no real email in tests. Errors flow through
`internal/clerkerr` (typed errors with a stable code/message/allowed
shape; exit codes 0 success, 1 input/config, 2 permission denied,
3 auth). Permission denials enumerate what *is* allowed so an agent
can self-correct in one retry.

## Layout

| Path | Contents |
|------|----------|
| `cmd/clerk` | cobra root, global flags, error rendering |
| `internal/clerkerr` | typed error taxonomy and exit codes |
| `internal/permission` | the permission engine (profiles, checks, query compilation) |
| `internal/agent` | identity resolution (flag > `CLERK_AGENT` > default) |
| `internal/ledger` | append-only idempotency ledger for safe retries |
| `internal/output` | JSON/NDJSON output, stderr diagnostics |
| `internal/provider` | provider adapters (Gmail; interfaces for IMAP/Outlook) |
| `config/` | example agent profiles |
| `docs/` | design sketch and build plan |
