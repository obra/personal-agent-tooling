# personal-agent-tooling

Personal agent tooling: a bundle of **(CLI, skill) pairs** that give any agent
uniform, authenticated, low-ceremony access to the owner's productivity
surfaces. Each module is two things that ship together:

- a **CLI** that does the work with a predictable, machine-safe contract, and
- a **skill** that teaches the *standard way* that work is done.

The pairing model comes from Meta's Muse agent skills (see
`obra/muse-skills`): a `SKILL.md` with purpose, tooling, auth/connecting, and
operating rules, discovered by agents as instructions.

Current modules:

| Module | Binary | Skill | Covers |
|---|---|---|---|
| obsidian-vault | `cos-obsidian-vault` | `skills/obsidian-vault`, `skills/obsidian-vault-gardening` | Obsidian vault: sync discipline, search, read, note create/update, daily notes; periodic gardening, capture integration, link/orphan/index audits |
| gmail | `cos-gwork` | `skills/gmail` | Gmail + Google Calendar through gog, with read-only and read-write credential tiers |
| fastmail | `cos-fastmail` | `skills/fastmail` | Live Fastmail mail over JMAP (from-scratch client), with a CLI-enforced read-only tier and per-profile send policy (Fastmail's OAuth grants one mail scope); calendar joins when Fastmail opens JMAP calendars |
| search | `cos-search` | `skills/search` | Web search through a self-hosted SearXNG instance (open source, free, no API keys) |
| slackline | `cos-slackline` | `skills/slackline` | Slack through the slackline binary: channels, users, message read/send, reactions, permalinks, file downloads in the uniform envelope; one bot identity per profile (user-token verbs pending upstream) |

## The uniform CLI contract

Every CLI in the kit obeys the same contract, so agents learn it once.

**Grammar:** `<tool> <resource> <verb> [flags]`, plus lifecycle subcommands:
`auth status|login|logout`, `config show|get|set`, `doctor`, `schema`.

**Exit codes:**

| Code | Meaning |
|---|---|
| 0 | ok |
| 1 | permanent error (do not retry) |
| 2 | usage |
| 3 | auth required / expired / insufficient scope |
| 4 | transient upstream (retry with backoff if idempotent-safe; reads only) |
| 5 | partial success (multi-item batch; use what worked, report `errors[]`) |

**Output — envelope/payload split.** Machine-parsed output (search results,
ids, counts, cursors) is a versioned JSON envelope on stdout; content an LLM
is about to comprehend (note text, message bodies, agendas) is a first-class
text channel with stable field labels. Never prose mixed into JSON, never
JSON mixed into prose.

- `--format json` — full envelope: `{ok, schema_version, command, account, meta{count, truncated, next_cursor, output_file}, data}`; failures as `{ok:false, error{code, message, retryable, idempotent_safe_to_retry, hint, action_url}}`
- `--format text` — rendered text with stable field labels; errors go to stderr as prose
- Default per verb class: machine verbs (search, list, query) default to JSON; reading verbs (read, render) default to text. TTY detection never switches format.
- Logs go to stderr only. Payloads over ~64 KiB spill to a file; the envelope carries `meta.output_file`.

**Mutating verbs** take `--dry-run` (mandatory capability) and `--yes` for
approved non-interactive runs. `auth login` never hangs in a non-TTY: it
prints a URL or fails fast with an auth-required error.

**Wrapped upstreams never leak.** Exit codes and optimistic auth statuses of
wrapped tools (gog's `3=empty`, `4=auth`; ob's sync states) are translated
into this contract, never passed through raw.

## The local-doc convention

**Skills describe the standard way everything works; a local document carries
the machine-specific facts.** No skill in this repo contains real paths,
account names, folder maps, or device context.

Each skill points at a **local facts document**:

```
~/.config/cos/<tool>/LOCAL.md      (real file, local-only, never committed)
```

Create it by copying the committed template for that tool:

```
mkdir -p ~/.config/cos/cos-obsidian-vault
cp local-docs/cos-obsidian-vault-LOCAL.md ~/.config/cos/cos-obsidian-vault/LOCAL.md
# then fill in this machine's facts
```

`$COS_CONFIG_DIR` overrides `~/.config/cos` (used by tests). Each tool's
`doctor` reports whether the local doc and its config layer exist and are
consistent. The template files in `local-docs/` are examples: they contain
placeholder values, never real data.

## Install

### Claude Code

The repo doubles as its own marketplace:

```
claude plugin marketplace add https://github.com/obra/personal-agent-tooling
claude plugin install personal-agent-tooling@personal-agent-tooling
```

For local development, load the checkout directly with
`claude --plugin-dir /path/to/personal-agent-tooling`.

### evener

```
evener plugin marketplace add https://github.com/obra/personal-agent-tooling
evener plugin install personal-agent-tooling@personal-agent-tooling
```

The plugin manifest (`.claude-plugin/plugin.json`) and skill layout
(`skills/<skill>/SKILL.md`) are the same shapes both systems load.

### Binaries

Plugins install skills, not binaries. Build and install the CLIs:

```
scripts/bootstrap            # go build + install into ~/.local/bin
```

### Every machine (homedir-manager)

This repo is a homedir-manager content repo: the `.homedir-manager.conf`
marker plus a `manifest` with `merge-children .agents/skills`. On any machine
where homedir-manager provisions the home directory, the kit's skills land in
`~/.agents/skills/` for cross-agent pickup automatically.

## Layout

```
personal-agent-tooling/
├── .claude-plugin/          # plugin.json + marketplace.json (Claude Code + evener)
├── plugin.json              # agent-plugins.org root manifest
├── .agents/skills/          # real-file mirror of skills/ (homedir-manager merge-children)
├── manifest                 # homedir-manager entries
├── skills/<skill>/SKILL.md  # the standard way per tool
├── local-docs/              # committed templates for local facts documents
├── cmd/<tool>/              # one main per CLI
├── internal/coscore/        # shared contract: envelope, exit codes, formats, config
├── internal/<module>/       # per-tool domain logic
├── forks/                   # source for upstreams we need to fork
└── scripts/                 # bootstrap
```

## Development

```
go test ./...    # every test, real files in temp dirs
go vet ./...
```

See `AGENTS.md` for the working rules (TDD, LOC guardrails, no personal data).

## License

MIT. Upstream licenses are preserved under `forks/` for anything forked;
wrapped tools (gog, ob, ripgrep) are MIT-compatible and are not vendored.
