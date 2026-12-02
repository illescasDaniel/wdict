# Now
Updated: 2026-12-02

## Doing
- Release 0.11.0: the Release guard fix is committed on branch release-ci-guard and merged into main (guard reads check runs for linux and macos). Next: wait for CI on the new main commit to pass, dispatch the Release workflow for 0.11.0 on main, then go install -tags gtk3 github.com/illescasDaniel/wdict@v0.11.0.
- The installed ~/go/bin/wdict reports a pseudo-version (v0.8.4-0.2026...-f0ff44f) because it was built before the release tags were fetched; reinstall from the tag once 0.11.0 exists.

## Done recently
- Merged sdd-014-piper-spelling into main (commit f0ff44f): spelling-only words spoken with Piper and a warning icon; punctuation-only words no longer play silence; eSpeak-NG licence text written into the Piper runtime; Playwright browser tests (13); VERSION, CHANGELOG and frontend assets at 0.11.0. PR #1 was closed unmerged at the user's request.
- Release guard fixed after Opus advice: the runs API lagged; check runs are read instead (memory note release-ci-guard-check-runs).
- SDD-014 closed as done by the user. Final grade PARTIAL, no FAIL. Follow-ups: touch tap, screen reader, real-device layout at 320 px.

## Next
- Dispatch the Release workflow for 0.11.0 on main once CI is green on the new commit; never retag.
- Docs-1 still reports 14 warnings (five guides never verified, stale SDD specs); not reviewed.
- Spec statuses are in sdd/INDEX.md: macOS app packaging is paused.
