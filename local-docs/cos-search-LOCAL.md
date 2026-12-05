# cos-search LOCAL — machine facts template

<!--
This is the committed TEMPLATE. The real file lives at
~/.config/cos/cos-search/LOCAL.md and is local-only: it must never be
committed, and it contains no secrets — only this machine's facts. Copy
this template there and fill it in:

  mkdir -p ~/.config/cos/cos-search
  cp local-docs/cos-search-LOCAL.md ~/.config/cos/cos-search/LOCAL.md

`cos-search doctor` checks this file exists.
-->

# cos-search local facts — <machine name>

## Search instance

- instance: <URL of this machine's SearXNG instance, e.g. http://127.0.0.1:8888>
- Who runs it: <self-hosted where / whose public instance>
- The instance must have the JSON format enabled in its settings.yml
  (search: formats: [html, json]) — a 403 from a search means it is off.

## Config keys

~/.config/cos/cos-search/config.json (`cos-search config show`):

- instance: <URL>

## Conventions on this machine

- Default categories worth knowing: <e.g. "web for general; news for
  anything with a freshness component">
- Language default: <e.g. "en-US unless the question is local">
- Time-range habit: <e.g. "default to --time-range month for tooling
  questions; docs move">

## Device context

- Host: <hostname>
- What this machine's sessions use cos-search for: <one-liner>
