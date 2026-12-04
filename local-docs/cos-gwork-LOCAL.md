# cos-gwork LOCAL — machine facts template

<!--
This is the committed TEMPLATE. The real file lives at
~/.config/cos/cos-gwork/LOCAL.md and is local-only: it must never be
committed, and it never contains credentials or tokens — only this
machine's facts. Copy this template there and fill it in:

  mkdir -p ~/.config/cos/cos-gwork
  cp local-docs/cos-gwork-LOCAL.md ~/.config/cos/cos-gwork/LOCAL.md

`cos-gwork doctor` checks this file exists.
-->

# cos-gwork local facts — <machine name>

## Profiles

Which credential identities this machine uses. Each names an account, the
OAuth client, a tier, and a send policy.

| Profile | Account | OAuth client | Tier | Send policy | Purpose |
|---|---|---|---|---|---|
| <name> | <email or alias> | <client name or "default"> | read-only | — | reading the owner's mail + calendar |
| <name> | <assistant alias> | <client name> | read-write | <as-account / fixed-alias / never-send> | the agent's own sends |

- default_profile: <name>
- send_from (if fixed-alias): <verified send-as address>

## Setup notes for this machine

- gog binary: <path, or "gog on PATH"> (version <version>)
- OAuth client: <how it was created — Google Cloud project name, one-time steps>
- The one-time connect command for each profile:
  `gog auth add <account> --services gmail,calendar [--client <name>] [--readonly]`
- Keyring backend gog uses here: <file / secret-service / ...> and any
  unattended-access caveat (do not store secrets in this file)

## Calendar conventions

- Main calendar id: <email or "primary">
- Calendars worth knowing: <id or name — what it is>
- Timezone convention: <IANA name, e.g. America/New_York>

## Mail conventions

- Important labels: <label — what it means>
- Send-as aliases verified on the account: <address — status>

## Device context

- Host: <hostname>
- What this machine's sessions use cos-gwork for: <one-liner>
