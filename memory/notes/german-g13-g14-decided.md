---
name: german-g13-g14-decided
description: German feature: G13 kept as a Build note, G14 kept as a genuine miss; both decided by Sonnet at the user request, no Spec change
type: decision
date: 2026-12-08
status: current
supersedes:
superseded_by:
source:
---
The grader's open items for German support were decided on 2026-12-08 with no Spec change. G13 (every search delivers a `de` outcome even with no German dictionary installed) stays a Build note: the rule already holds in `BilingualService.Lookup` and is tested by `TestGivenNoGermanDictionaryInstalledWhenSearchingThenGermanOutcomeIsStillDelivered`. G14 (a German page with no senses and a recognised form marker) is a genuine miss, `found=false` with no error, so the user sees 'no entry' rather than 'unavailable' with a retry that can never succeed; the Architecture result table has a row for it. The decision was made by a Sonnet subagent at the user's request and the user reviews it in the final test.
