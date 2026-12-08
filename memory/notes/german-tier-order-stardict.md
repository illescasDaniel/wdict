---
name: german-tier-order-stardict
description: German offline lookups tier-sort results (exact, folded, alias) because the StarDict canonical order put Hau before Haus; other languages keep canonical index order
type: decision
date: 2026-12-08
status: current
supersedes:
superseded_by:
source:
---
The German StarDict index in canonical order returned `Hau` before `Haus` for the query `Haus`. Only German is tier-sorted through `scanDictionary` (exact, then folded, then alias). English, Spanish and French keep the canonical order from the `scanIndex` seam, so their existing results do not change. A test (`TestGivenGermanIndexWithFoldedOrAliasHeadwordBeforeExactWhenLookedUpThenExactComesFirst`) covers the defect.
