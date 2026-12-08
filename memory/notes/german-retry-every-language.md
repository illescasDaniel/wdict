---
name: german-retry-every-language
description: The suggestion retry button applies to every interface language (S9 change), not only German
type: decision
date: 2026-12-08
status: current
supersedes: 
superseded_by: 
source: sdd/german-language.md (Spec S9, Approvals row "Spec change (S9)")
---
The user approved in chat (2026-12-08) extending the S9 suggestion retry from German-only to English, Spanish and French, which resolves review finding G4. The German-only guards in `frontend/src/routes/+page.svelte` were removed, and tests cover all four languages. Why: consistency across languages; the approved spec was changed rather than the code diverging from it.
