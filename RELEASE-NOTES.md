# BookBasket for KOReader v0.7.0-beta.4

A public pre-release addressing community feedback about Wi-Fi, navigation and download directories.

## Changes
- Native KOReader connectivity prompts before network operations, with on-demand reconnection after idle Wi-Fi disconnection.
- Improved Back navigation in secondary menus and deferred panel transitions.
- Native folder chooser for download and move destinations, with path validation.
- Device-specific Kindle and Kobo storage defaults; legacy Kobo settings migration without moving existing books.
- Shorter connection errors with a separate technical details screen.

## Compatibility and testing
- Kindle Paperwhite 10th generation (ARMv7, KOReader 2026.07.1 with ZenOS): beta.4 UI and backend, folder picker, synthetic library navigation and Wi-Fi/connection setup tested on hardware.
- Go regressions, Lua mocks, package integrity, Kindle LuaJIT syntax, storage checks and simulated Kobo paths passed.
- Kobo ARMv7: experimental. A community tester reported beta.3 search, basket and EPUB transfer working; beta.4 still needs physical Kobo validation.
- Beta.4 stock KOReader, full transfer workflow and Storefront upgrade remain unverified.
- Wi-Fi reconnects when requested; continuous idle Wi-Fi hold is not implemented. Global sleep and Wi-Fi preferences remain unchanged.
- Strict TLS remains the default. Legacy server keys require explicit approval; first-use inspection does not independently authenticate the server.

## Installation
Use the attached compiled `bookbasket.koplugin.zip` only. Storefront users can enable pre-release updates in Versions. Back up plugin, settings and reading data before installing. Restart KOReader and verify UI and backend versions.

SHA-256: `03ad8039ef407e45976bd935925f48b11c6739c748b4741143f49a8537a60839`

The ZIP is the byte-for-byte Kindle-tested candidate, so its bundled README still uses test-candidate wording. The repository README and these release notes reflect the current pre-release status.

BookBasket does not host books or verify copyright status. Only access or download content you have permission to use.
