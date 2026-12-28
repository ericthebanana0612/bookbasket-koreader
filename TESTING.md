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
