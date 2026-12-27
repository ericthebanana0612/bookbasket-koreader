# Release checklist — v0.7.0-beta.3

This is a candidate, not a published or certified release.

- [ ] Verify the current development installation is working, including Title - Author renaming.
- [ ] Build from the exported clean source and pass the Go regression suite.
- [ ] Confirm the ZIP contains the plugin, executable, artwork, README and applicable licences only.
- [ ] Verify the archive checksum and unpack it into a fresh test directory.
- [ ] Test a freshly generated nickname, strict TLS default, empty basket/history and filename cleanup on ARMv7 Kindle using isolated settings and synthetic content.
- [ ] Verify pinned registration with an independently confirmed network fingerprint, without relying on a pre-existing route cache.
- [ ] Verify strict TLS failure has a usable first-time setup: observe the certificate only, explicitly confirm the risk and exact key, then verify registration with that pin. Cancel must leave strict settings unchanged. Never silently trust or replace a key. Prefer an independently authenticated network fingerprint; if offering opt-in first-use trust, disclose that the first connection can be intercepted.
- [ ] Install the actual archive on a device using the documented USB workflow; verify branding, Tools menu, navigation, settings and all core workflows using material authorised for testing.
- [ ] Exercise stock KOReader without ZenOS before claiming support.
- [ ] Verify the GitHub repository contains no credentials, user settings, real books, catalogue snapshots, cached routes, private logs or old development build artifacts.
- [ ] Review the MIT and third-party licence files for the compiled dependencies.
- [ ] Create a separate GitHub repository for this plugin, with the source and README; create a draft prerelease, attach ZIP + SHA-256, review, and publish only after approval.
- [ ] Consider a Storefront catalogue submission after public release and testing.

The preparation script intentionally does not check these boxes or create a GitHub repository remotely. Successful automated checks do not establish real-world server identity or broad device support.
