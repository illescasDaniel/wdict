---
name: release-ci-guard-check-runs
description: The Release workflow reads CI from the commit's check runs (linux and macos), not from the workflow runs API, which lagged for filtered queries on 2026-12-02
type: incident
date: 2026-12-02
status: current
supersedes:
superseded_by:
source:
---
On 2026-12-02 the Release guard ("CI must pass") asked the workflow runs API for ci.yml runs with head_sha and status=success. For the new main commit f0ff44f the answer was total_count 0, while the unfiltered list showed three successful runs for that commit and older commits still matched the filter. The guard blocked three release attempts. The guard now reads the commit's check runs (app github-actions) and requires the newest linux and macos check run to be completed with success. The job has checks: read. Checked: f0ff44f passes, the failing f5a9efd is blocked. Keep this check when changing CI job names: the guard refuses if either job is missing.
