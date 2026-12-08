---
name: german-wiktionary-lowercase-lookup
description: de.wiktionary returns a verb-form page for lowercase noun queries such as haus, so the German provider retries with the capitalised form on a miss
type: incident
date: 2026-12-08
status: current
supersedes:
superseded_by:
source:
---
A lowercase German noun query such as `haus` returns a verb-form page from de.wiktionary.org, not the noun entry. `GermanOnlineDictionary` therefore retries once with the capitalised form on a miss (lowercase noun retry). The offline StarDict index is unaffected because its headwords are stored with their case; German results are tier-sorted (exact, folded, alias) so `Haus` comes first.
