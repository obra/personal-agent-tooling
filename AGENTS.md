# AGENTS.md — working on personal-agent-tooling

## What this repo is

Chief-of-staff toolkit: agent-facing command-line tools paired with skills
that teach the standard way to use them. Every module ships as a pair —
a CLI (`cmd/<tool>`) plus a skill (`skills/<skill>/SKILL.md`) — and follows
the uniform CLI contract in the README.

## Hard rules

- **No personal data in this repo.** No vault paths, account addresses,
  folder maps, credentials, or Jesse's content. Machine-specific facts live
  in per-tool local facts documents (`local-docs/<tool>-LOCAL.md` is the
  committed template; the real one lives only on each machine under
  `~/.config/cos/<tool>/LOCAL.md`). See "The local-doc convention" in the
  README.
- **No secrets in this repo.** Credentials are resolved by the operator's
  secret spine (fnox / 1Password / Bitwarden), never committed, never
  printed by tests.
- **TDD is mandatory.** Red test first for every feature; watch it fail;
  minimal code to pass. Tests run against real files and real subprocesses
  in temp directories — never against mocks of the logic under test.
- **Respect the LOC guardrails** in the design: cos-obsidian-vault ~600 production
  lines (thin layer over ripgrep + obsidian-headless), cos-gwork ~800–1,100
  (façade over gog), cos-fastmail 1,400–2,000 (from-scratch JMAP + OAuth
  client; the design's fastmail guardrail), cos-search 380–460 (thin
  SearXNG client), cos-slackline ~500–700 (façade over the slackline
  binary — the design's 1,500–2,100 estimate assumed the reshell shape
  Jesse ruled out). If a change would blow past a guardrail, stop and
  report before building it.
- **Wrapped upstreams never leak through.** Exit codes and auth statuses of
  wrapped tools (gog, ob) are translated into the uniform contract; raw codes
  must never pass through.
- Match the style and formatting of surrounding code. Do not reformat
  whitespace that does not affect execution.

## Layout

- `cmd/<tool>/` — one main per CLI binary
- `internal/coscore/` — shared contract: envelope, exit codes, formats, config
- `internal/<module>/` — per-tool domain logic
- `skills/<skill>/SKILL.md` — the agent-facing standard way for each tool
- `local-docs/` — committed templates for the per-machine local facts documents
- `forks/` — source for upstreams we had to fork (see forks/README.md)
- `scripts/bootstrap` — build + install the CLIs into ~/.local/bin

## Verification

`go test ./...` must pass with pristine output before any commit is called
done. `go vet ./...` must be clean.
