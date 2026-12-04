# forks/ — source for upstreams we need to fork

The kit prefers **wrapping** upstream tools as-is (gog for Gmail/Calendar,
ob for Obsidian sync, ripgrep for search). When an upstream needs changes to
work with the kit, the rule is: **this repo carries the fork's source** (or an
explicit fork reference), with the upstream's license and attribution
preserved.

Contents:

- `forks/<upstream-name>/` — full source of a forked upstream, with its
  original LICENSE file and a README stating the base commit and what the
  fork changes.
- If a fork lives on GitHub instead of vendored here, `forks/UPSTREAMS.md`
  records the fork URL, base commit, and delta.

Nothing here yet. Current upstream relationships (all wrapped, not forked):

| Upstream | License | Relationship |
|---|---|---|
| openclaw/gogcli (gog) | MIT | wrapped; exit codes and auth status translated by cos-gwork |
| obsidian-headless (ob) | see npm package | wrapped for vault sync |
| ripgrep (rg) | MIT/UNLICENSE | executed for vault search |
