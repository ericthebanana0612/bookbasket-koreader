# BookBasket for KOReader v0.9.0-beta.1 — Discover

Public pre-release for ARMv7 Kindle; experimental ARMv7 Kobo.

## New: BookBasket Discover
- Live Hardcover trending charts (week, month, 3 months, year and all time).
- Browse title, confirmed author, publication year, rating and synopsis.
- On-demand grayscale cover art resized for e-ink.
- Up to three public non-spoiler community reviews.
- Copy title, author, or both into the editable BookBasket search field without automatically searching or downloading.
- Personal read-only Hardcover API key; no shared credentials. Temporary key storage and disconnect option. A full device reboot may require re-entering the key.

## Also new since beta.5
- Sequential download queue with progress, one transient retry, skip and cancel, failure summary and retry failed.
- Optional removal of newly saved books from the basket (off by default).
- Prior basket, navigation and library tools retained.
- The experimental Open Library lookup was removed before publication.

## Tested / limitations
- Go regression tests, Lua Discover and prior feature mocks, ARMv7 build and ZIP checksum passed.
- Physical Kindle Hardcover HTTPS, ranking, cover resizing, explicit author roles and public review retrieval passed in the earlier standalone probe.
- Maintainer reported the integrated Discover screens and copy actions working, and the connection survived a KOReader restart.
- Queue failure handling tested with synthetic fixtures and mocks. Successful end-to-end live queue transfers were not validated in this candidate.
- Full device reboot persistence, wider Kindle models, stock KOReader, physical Kobo and Storefront upgrade remain untested.
- The exact tested ZIP is unchanged, so its embedded README retains candidate/test wording. See the repository README for public setup instructions.

## Installation
Use the attached compiled ZIP or enable pre-release updates in Storefront and select `v0.9.0-beta.1` once its catalogue refreshes. Back up the plugin and settings first, restart KOReader, and check About. For Discover, create a personal read-only Hardcover API key with catalogue and public social/review permissions; do not grant write scopes.

SHA-256: `af8b880410180af64b8b4858adeebfbb742669f8bbc62fb6ee6d46b89d694f6e`

BookBasket does not host books or verify copyright status. Access and download only content you have permission to use. Hardcover metadata and review content are attributed to Hardcover; BookBasket is independent of Hardcover.
