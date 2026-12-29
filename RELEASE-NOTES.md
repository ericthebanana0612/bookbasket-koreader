# BookBasket for KOReader v0.7.0-beta.5

A small public pre-release focused on basket management.

## New
- Remove one book, multiple books, or every book from My basket.
- Multi-select supports Select page, Select all across pages, and Clear selection.
- Confirm before removing selected entries, including single-book removal.
- Selection and bulk removal support legacy/non-EPUB basket entries; download selection retains the existing 30-EPUB limit.
- Removal affects only the basket, not downloaded EPUBs, reading data or download history.

## Testing and compatibility
- Go regression tests, Lua selection and existing UI regression mocks, and the Linux ARMv7 build passed.
- The maintainer reported the basket update working on Kindle Paperwhite 10th generation with KOReader/ZenOS.
- A transient provider connection issue was reported resolved; no network, TLS or download workflow changes are included in this update.
- Kobo remains experimental. Physical Kobo, stock KOReader and Storefront beta.5 upgrade testing remain pending.
- Wi-Fi reconnection is on demand; continuous Wi-Fi hold is not implemented.

## Installation

Use the attached compiled `bookbasket.koplugin.zip`. In Storefront, enable pre-release updates and select `v0.7.0-beta.5`. Back up your plugin and settings, restart KOReader and check the UI/backend versions.

SHA-256: `ae852e645e2bcbb27434bbde68ba874e5b4c20e010c5c949e90c6e5f2b41fcc5`

The exact tested ZIP remains unchanged, so the embedded README retains test-candidate wording. The repository README and these release notes reflect the public pre-release status.

BookBasket does not host books or verify copyright status. Only access or download content you have permission to use.
