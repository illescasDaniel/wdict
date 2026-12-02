# Now
Updated: 2026-12-02

## Doing
- Release 0.11.0: one commit on branch `sdd-014-piper-spelling` (SDD-014 Piper voice for spelling-only words, Playwright browser tests, eSpeak-NG licence text for the Piper runtime, version 0.11.0). Next: pull request to main, CI, merge, Release workflow for 0.11.0, then `go install` of v0.11.0 on this machine.

## Done recently
- SDD-014 closed as done by the user (2026-12-02). Final grade PARTIAL, no FAIL. Follow-up checks, not blocking: touch tap on the warning icon, a screen-reader pass over the icon text, and a real-device layout check at 320 px.
- Browser tests migrated to Playwright (`frontend/e2e`, run with `go tool task e2e`, 13 tests). The two old hand-written Chrome scripts are retired; the footer script had been failing since the scroll container changed.
- eSpeak-NG licence text is written into the Piper runtime folder on install and when the download screen lists packs.
- Spelling-only words are spoken with Piper from their spelling, with a warning icon (decided with the user; spec and tests in the SDD-014 page).
- SDD-006 has a scope note pointing to SDD-014; the page stays done.

## Next
- After the release: `go install -tags gtk3 github.com/illescasDaniel/wdict@v0.11.0` (docs/guides/building.md), and a memory note for the 0.11.0 release.
- Open: Playwright browser tests run only in the e2e task and a CI step; touch and screen-reader checks stay manual.
- Spec statuses are in `sdd/INDEX.md`: macOS app packaging is paused (needs more work), result ranking is done.
- Cross-distribution AppImage checks remain open.
