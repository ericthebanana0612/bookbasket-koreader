# v0.7.0-beta.3 test evidence

| Check | Result |
|---|---|
| Go regression suite | PASS |
| ARMv7 Kindle backend, checksum, isolated fresh settings, empty basket/history | PASS |
| Live certificate inspection (no trust automatically saved) | PASS |
| Actual beta.3 UI loaded from archive on Kindle with ZenOS | PASS |
| Cancel first-time key inspection leaves strict mode | PASS |
| Actual UI key approval and repeat IRC registration | PASS |
| Actual UI synthetic Title - Author cleanup | PASS |
| Stock KOReader without ZenOS | Not tested |
| Wider Kindle hardware and other platforms | Not tested |
| Independently authenticated server public-key fingerprint | Not obtained |
| USB installation workflow from a different computer | Not tested |

The developer's original installation was backed up for the temporary test. Actual archive SHA-256: 29dd1a5074a0bc6a3672388ac01e3fa03f14605959fb582ab1d75c489a9ec728.

Test material was a disposable synthetic EPUB, not a distributed book. The test does not certify server identity or third-party service availability.

## v0.7.0-beta.4 — 28 December 2026

- Go regression suite and Lua mock checks passed on Termux.
- Exact compiled archive SHA-256: `03ad8039ef407e45976bd935925f48b11c6739c748b4741143f49a8537a60839`.
- Kindle Paperwhite 10th generation, KOReader 2026.07.1 with ZenOS: isolated installation, backend ARM execution, LuaJIT syntax, defaults, folder validation, synthetic rename plan and simulated Kobo path checks passed.
- Maintainer reported successful UI version check, native folder selection, synthetic downloaded-books navigation, Wi-Fi prompt and connection setup; successful connection reported after explicit trust flow.
- First-use observed server key was not independently authenticated.
- No beta.4 live book transfer test, physical Kobo test, stock KOReader test or Storefront upgrade test recorded yet.
- Continuous idle Wi-Fi hold is not implemented; connectivity is requested before network operations.

## v0.7.0-beta.5 — 29 December 2026

- Go regression suite, Lua selection and prior UI regression mocks passed in Termux.
- Test coverage includes single/multi/all removal, cross-page selection, cancellation, retries, complete 1000-entry basket, legacy/non-EPUB removal, empty basket, and preservation of download-batch limits and unrelated files.
- Exact archive SHA-256: `ae852e645e2bcbb27434bbde68ba874e5b4c20e010c5c949e90c6e5f2b41fcc5`.
- Maintainer reported successful Kindle beta.5 basket behaviour; a temporary provider connection problem was reported resolved. Hardware results are maintainer reports, not independently reproduced here.
- No physical Kobo, stock KOReader or beta.5 Storefront upgrade result recorded yet.

## v0.9.0-beta.1 — 30 December 2026

- Go tests and Lua regression suites passed in Termux, including ranking, contributor roles, bounded images, public non-spoiler review filtering, key store/remove, chart navigation, cover and synopsis viewers, search prefill and queue regression tests.
- Earlier disposable ARMv7 Kindle probe confirmed live HTTPS, ranked chart, cover resize (1500x2265 to 477x720 pixels) and public reviews.
- Maintainer reported the integrated Discover interface working on Kindle Paperwhite 10th generation and connection remaining after a KOReader restart. These are maintainer reports, not independently reproduced hardware results.
- Queue cancellation, retry and failure progression tested via mocks and prior synthetic fixtures; no successful physical live queue transfer validation in this candidate.
- Exact ZIP SHA-256: `af8b880410180af64b8b4858adeebfbb742669f8bbc62fb6ee6d46b89d694f6e`.
- Full reboot, stock KOReader, physical Kobo and Storefront update validation remain pending.
