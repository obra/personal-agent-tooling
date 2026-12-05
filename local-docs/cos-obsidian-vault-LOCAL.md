# cos-obsidian-vault LOCAL — machine facts template

<!--
This is the committed TEMPLATE. The real file lives at
~/.config/cos/cos-obsidian-vault/LOCAL.md and is local-only: it must never be
committed, and it never contains note content or secrets — only this
machine's facts. Copy this template there and fill it in:

  mkdir -p ~/.config/cos/cos-obsidian-vault
  cp local-docs/cos-obsidian-vault-LOCAL.md ~/.config/cos/cos-obsidian-vault/LOCAL.md

`cos-obsidian-vault doctor` checks this file exists.
-->

# cos-obsidian-vault local facts — <machine name>

## Vault

- vault_path: <absolute path to the Obsidian vault>
- daily_folder: <folder for date-named daily notes, e.g. "Daily Notes">
- Approximate size: <N files> — sync takes <seconds> when current

## Sync

- Sync tool: ob (obsidian-headless), version <version>
- Sync command: `cos-obsidian-vault sync` (wraps `ob sync --path <vault>`)
- Sync state directory: <path to obsidian-headless sync state> (contains an
  encryption key; never print its contents)
- Device name in sync: <device name>
- Notes on sync behavior: <e.g. "no continuous sync runs; the vault only
  syncs when someone runs it">

## CLI config

Keys at ~/.config/cos/cos-obsidian-vault/config.json (`cos-obsidian-vault config show`):

- vault_path: <path> (or set COS_VAULT_PATH / pass --vault)
- daily_folder: <folder>
- ob_bin: <path to ob, if not on PATH>
- rg_bin: <path to rg, if not on PATH>

## Folder map

| Folder | What lives there | README? |
|---|---|---|
| <folder> | <what> | <yes/no — read it first when yes> |

## Notes on this vault's conventions

- World-note / agent context note: <path, e.g. "AI Agents/Jesse's World.md">, or "none"
- Capture folder: <folder holding raw saved links, clippings, or imports, e.g. "Captured Links">, or "none"
- Deletion-candidates folder: <path, e.g. "Deletion Candidates">, or "none"
- Front-matter quirks: <e.g. "People notes use source/aliases; daily notes have no front matter">
- Any folders the agent should treat as read-only: <list, or "none">

## Device context

- Host: <hostname>
- Sessions on this host: <e.g. "main session is writable; dispatched read-only sessions must skip sync">
