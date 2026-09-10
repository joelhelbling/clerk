# clerk — agent guide

A Go CLI that wraps email providers (Gmail first) with a client-side,
per-agent permission engine. Each agent acts under a named TOML
profile (root-owned, sudo-editable) that constrains what it can do and
see, enforced before any API call.

**Resuming work? Read `docs/plan.md` first** (phase status + next
steps), then `docs/sketch.md` (design intent, source of truth). The
ten agent-native CLI principles the design follows are in
`.dirge/skills/designing-agent-native-clis/SKILL.md`.

## Commands

- Build: `go build ./...`
- Test: `go test ./...` (use `go test -race ./...` for a full pass)
- Format/lint: `gofmt -l .` must print nothing; `go vet ./...` must pass
- Module name is `clerk` (not a URL); Go 1.26.

## How to work here

- **TDD.** Write the failing table-driven test first, then the
  implementation. All permission/provider logic is tested offline —
  no network, no GCP project, no real email in tests.
- **Errors go through `internal/clerkerr`.** Typed errors with
  `code`/`message`/`allowed`; exit codes are stable: 0 success, 1
  api/config/input error, 2 permission denied (do NOT retry — report
  to the user), 3 auth error. Permission denials must enumerate what
  IS allowed so an agent can self-correct in one retry.
- **stdout = data (JSON default), stderr = diagnostics/hints.** Never
  prompt in agent-facing code paths. Destructive ops require
  `--force` at invocation even when the profile allows them.
- **Verbs are ecosystem-standard:** create/get/list/update/delete.
- **The permission engine is fail-closed.** Never silently widen: a
  constraint a provider cannot express is an error, not an ignored
  field. Read enforcement invariant: push constraints down to the
  server where possible, post-filter the rest client-side, never
  return anything unfiltered.
- **The provider never leaks into the command surface.** `clerk
  messages list` looks identical on every backend; differences show
  only in `agent-context` capability reporting and in which
  constraints get post-filtered.
- `config/` holds example agent profiles (templates).
  `TestExampleProfilesLoad` keeps them valid — keep each
  `identity.name` equal to its file name.

## Commit signing (required)

**All commits MUST be signed.** The global git config handles it:
`commit.gpgsign=true`, `gpg.format=ssh`,
`gpg.ssh.program=~/.config/git/ssh-sign` (a wrapper that signs through
the Secretive agent socket). Just run `git commit` normally — do NOT
pass `-c commit.gpgsign=false` or `--no-gpg-sign`. If signing fails,
fix the signer or ask the user; never bypass.

Verify: `git verify-commit <sha>` or `git log --show-signature`.

### When a commit fails with `agent refused operation`

The Secretive agent answered the sign request and declined it. This is
**intermittent**: the same invocation can succeed at one time and
refuse hours later even with the agent running and the key still
loaded (observed 2026-09-07: 4 consecutive signs OK at 10:24,
immediate refusal at 15:02). Diagnose in order:

1. Is the Secretive agent service running?
   `ps aux | grep -i 'Secretive.SecretAgent'`
2. Is the signing key loaded in the agent git talks to?
   ```sh
   SSH_AUTH_SOCK="$HOME/Library/Containers/com.maxgoedjen.Secretive.SecretAgent/Data/socket.ssh" \
     ssh-add -l
   ```
   should list `SHA256:hSfmvY/3YeYkpNH96jFoNEZ+yIMU49LbLmTFeSKx4Us`
   (comment `strider-notify@secretive.strider.local`).
3. If 1 and 2 are fine, the refusal comes from Secretive's key policy,
   not connectivity. Check the `strider-notify` key in the Secretive
   app: per-signature confirmation setting, a pending/dismissed
   prompt, or an expired "always trust" window — all of these surface
   as an *immediate* refusal. Ask the user to review the key's
   settings in the app, then retry.
4. Relaunching the Secretive app has also been known to clear this
   state.

Do NOT retry in a tight loop: each attempt may surface (or consume)
a confirmation prompt the user needs to see.

## Do not

- Commit `.dirge/` (local session state; gitignored). Its SQLite DB
  holds previous planning sessions — read-only reference material.
- Add network calls or real API credentials to tests.
- Silently change permission semantics (fail-closed, denials
  enumerate allowed sets, empty list = no constraint, within a list =
  OR). If a design decision must change, record it in `docs/plan.md`.
