# cos-fastmail LOCAL — machine facts template

<!--
This is the committed TEMPLATE. The real file lives at
~/.config/cos/cos-fastmail/LOCAL.md and is local-only: it must never be
committed, and it never contains tokens or grant contents — only this
machine's facts. Copy this template there and fill it in:

  mkdir -p ~/.config/cos/cos-fastmail
  cp local-docs/cos-fastmail-LOCAL.md ~/.config/cos/cos-fastmail/LOCAL.md

`cos-fastmail doctor` checks this file exists.
-->

# cos-fastmail local facts — <machine name>

## Profiles

Which credential identities this machine uses. Each names an account, a
tier, and a send policy. Fastmail's OAuth grants one mail scope
(the mailmaint mail scope; it covers send too), so the tier is a
POLICY line the CLI enforces client-side, not a server-side scope
split.

| Profile | Account | Tier | Send policy | Purpose |
|---|---|---|---|---|
| <name> | <fastmail address> | read-only | — | the glass tier: reading the owner's live mailbox |
| <name> | <assistant alias> | read-write | <as-account / fixed-alias / never-send> | the agent's own sends |

- default_profile: <name>
- send_from (if fixed-alias): <verified send-as address>

## Setup notes for this machine

- OAuth client: the kit's published client-id metadata document (see
  oauth/client-metadata.json in the repo; its raw URL IS the client_id —
  Fastmail fetches it at consent time, no registration needed).
- The one-time connect for each profile (split flow; the human clicks once
  and pastes the dead 127.0.0.1 callback URL back; state lives 10 minutes):
  `cos-fastmail auth login --remote --step 1`
  `cos-fastmail auth login --remote --step 2 --auth-url '<pasted URL>'`
  (the grant requests the mailmaint mail scope — the one mail scope
  Fastmail's live authorization server accepts; the client is the kit's
  registered client by default, and the published client-id metadata
  document remains a config-selectable alternative)
- Grant storage: ~/.config/cos/cos-fastmail/token.json (mode 600, never
  printed). Refresh tokens rotate single-use; refreshes serialize under a
  lockfile in the same directory.
- The JMAP session host (normally https://api.fastmail.com) can be
  overridden with the `server` config key; the OAuth endpoints with
  `authorize_url` / `token_url` / `revoke_url` (tests use these).

## Mailbox conventions

- Archive mailbox: the archive-role mailbox (use `mail archive`, not
  folder names)
- Year mailboxes: <e.g. "2026 = ID; archive must preserve the year mailbox">
- Mailboxes worth knowing: <see `mail mailboxes` — inbox leads the list>
- Trash posture: <e.g. "prefer archive; trash only on explicit approval">

## The msgvault boundary on this host

- Reading mail history and volume questions: msgvault (it owns the
  archive sync).
- cos-fastmail is for the live mailbox: current state, freshness, action.

## Device context

- Host: <hostname>
- What this machine's sessions use cos-fastmail for: <one-liner>
