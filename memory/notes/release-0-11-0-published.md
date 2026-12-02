---
name: release-0-11-0-published
description: 0.11.0 published from main with Piper spelling voice, browser tests and the eSpeak-NG licence text; the Release guard now reads check runs
type: decision
date: 2026-12-02
status: current
supersedes:
superseded_by:
source:
---
Version 0.11.0 was released from main at 23851b3 (tag v0.11.0) by the manually dispatched Release workflow. Before that, the release guard blocked three attempts, see release-ci-guard-check-runs. The system install was updated with go install -tags gtk3 github.com/illescasDaniel/wdict@v0.11.0 and reports wdict 0.11.0. The earlier local install reported a pseudo-version (v0.8.4-0.2026...-f0ff44f) because it was built before the release tags were fetched; that is expected for an untagged checkout, so install from the tag after a release.
