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
