---
name: espeak-mnemonic-charset-reverted
description: The eSpeak mnemonic charset is not widened to _ and |; the German table emits no word-start marker, and the golden test tolerates espeak's marker
type: decision
date: 2026-12-08
status: current
supersedes: espeak-mnemonic-charset-german
superseded_by:
source:
---
The grader (2026-12-08) found that the German IPA-to-eSpeak table never emits the `_|` word-start marker, so widening the mnemonic charset to `_` and `|` was not needed. The user chose to revert it (option A): the charset is back to A-Za-z0-9:'@^#~[] and space. The golden test still strips espeak's `_|` and `_` boundary markers before comparing, which is intended. Output for `ich` remains `'IC`.
