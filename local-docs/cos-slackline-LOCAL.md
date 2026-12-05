# cos-slackline local facts — TEMPLATE

Copy to `~/.config/cos/cos-slackline/LOCAL.md`, fill in this machine's
facts, and keep it local: it must never be committed (personal data).

## Profiles → slackline config files

| profile | slackline config | workspace / bot | notes |
|---|---|---|---|
| work (default) | ~/.config/slackline/config.json | <workspace> / <bot name> | slackline's default config (written by `slackline init`) |
| <name> | ~/.config/slackline/config.<name>.json | <workspace> / <bot name> | one config file per bot identity |

## Binary

`slackline` (on PATH at ~/.local/bin/slackline). Set `slackline_bin` in
this dir's config.json if the path differs.

## One-time connect per profile

```
cos-slackline auth login                    # default profile
cos-slackline --profile <name> auth login   # any other profile
```

## Workspace conventions

- Channels worth watching: <list>
- Where the agent may post: <list>
- Thread discipline: <e.g. stay on-thread for replies>

## Verify

```
cos-slackline doctor
cos-slackline channel list
cos-slackline auth status
```
