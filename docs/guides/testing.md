---
id: DOC-023
title: Testing wdict
summary: Shared test task, browser tests (Playwright) for footer, compact senses and the pronunciation warning, and local Spanish integration fixtures
type: how-to
status: current
updated: 2026-11-20
verified:
covers: [Taskfile.yml, .github/workflows/ci.yml, frontend/playwright.config.js, frontend/e2e/app.js, frontend/e2e/wails-runtime-stub.js, frontend/e2e/pronunciation-warning.spec.js, frontend/e2e/footer-layout.spec.js, frontend/e2e/compact-senses-layout.spec.js, internal/adapters/spanish_archive_local_test.go, internal/adapters/spanish_response_integration_test.go]
related: []
supersedes:
superseded_by:
---

# Testing wdict

Run the standard checks on Linux or macOS after installing the [build prerequisites](building.md) and running `go tool task setup`:

```sh
go tool task test
```

The default Go tests use deterministic fixtures and fake providers. The cache persistence test recreates the service and memory cache against the same on-disk cache, without launching a separate app process.

To additionally check the real Spanish package and a saved MediaWiki response, supply local files and run the opt-in integration tests:

```sh
WDICT_TEST_SPANISH_ARCHIVE=/path/to/es-es.tar.zst \
WDICT_TEST_SPANISH_RESPONSE=/path/to/casa-response.json \
go test -tags 'gtk3 integration' -run '^TestGivenRealSpanish' ./internal/adapters
```

The package test verifies the pinned checksum during installation. These integration tests do not download files; tests whose local fixture is not supplied are skipped.

Browser tests run in a real Chromium with Playwright. They serve the built frontend with a stub for the Wails runtime, so they need no desktop backend. They cover:

- the pronunciation warning icon: hover, keyboard focus, the 320 px layout in English, Spanish and French, and axe-core accessibility checks in light and dark themes (`pronunciation-warning.spec.js`);
- the footer at 1024 px and 360 px: scrolling, focus, and the language and appearance popups (`footer-layout.spec.js`);
- a long Spanish entry at 320 px in light and dark themes: senses fit, do not overlap, and playback is reachable by Tab (`compact-senses-layout.spec.js`). Install Chromium once, then run the browser tests:

```sh
npm exec --prefix frontend -- playwright install chromium
go tool task e2e
```

The CI workflow runs them on Linux after the quality checks. They are not part of `go tool task test`. Touch input, screen readers and real-device layout are not covered; check them by hand before a release.

The CI workflow also builds the frontend and checks committed assets, audits frontend dependencies on Linux, and verifies the version in the packaged macOS app.
