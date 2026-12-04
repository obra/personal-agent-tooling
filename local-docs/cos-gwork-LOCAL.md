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
- OAuth client: <how it was created — Google Cloud project name/number,
  one-time steps>. Store it with
  `gog auth credentials set <google-client-secret.json>` — client_id and
  metadata land in gog's credentials file, the client_secret in gog's
  keyring (`gog auth credentials list` shows a SECRET_KEYRING column; a
  client stored without its secret makes every `auth add` fail with a
  misleading "refresh token missing" error).
- The one-time connect command for each profile:
  `gog auth add <account> --services gmail,calendar [--client <name>] [--readonly]`
  For a headless split flow (agent runs it; the human only clicks and
  pastes): add `--gmail-scope readonly --readonly --force-consent
  --remote --step 1` — that prints a consent URL; the human consents in
  any browser, lands on a dead 127.0.0.1 callback page (expected — that
  IS success), and pastes the whole address-bar URL back; then rerun the
  same command with `--step 2 --auth-url '<pasted URL>'`. The exchange
  state only lives ~10 minutes — if it expires, re-issue step 1 and click
  again.
- Calendar gotcha: if calendar reads return 403 accessNotConfigured,
  the Calendar API is not enabled in the OAuth client's cloud project —
  enable calendar-json.googleapis.com for that project in the Google
  Cloud console and re-probe.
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
