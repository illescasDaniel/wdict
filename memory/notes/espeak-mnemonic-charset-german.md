---
name: espeak-mnemonic-charset-german
description: eSpeak NG output for German uses the `_` and `|` mnemonic characters, so the mnemonic check accepts them; the change is a trust-boundary change
type: decision
date: 2026-12-08
status: superseded
supersedes:
superseded_by: espeak-mnemonic-charset-reverted
source:
---
`espeak-ng -x` emits `_!` and `_|` for German words such as `ich` (`_|IC`). The mnemonic charset check in `espeak.go` previously accepted only `A-Za-z0-9:'@^#~[]` and space, so German output was rejected. The charset now also allows `_` and `|`. This widens what the app accepts from the espeak-ng process output, so it was reviewed as a trust-boundary change; a golden test compares German mnemonics with espeak-ng 1.52.0.
