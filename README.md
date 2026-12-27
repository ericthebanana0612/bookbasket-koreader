<p align="center"><img src="bookbasket.koplugin/bookbasket.svg" alt="BookBasket" width="74"></p>
<h1 align="center">BookBasket for KOReader</h1>

Discover, collect and organise eBooks directly on your e-reader.

BookBasket is a native KOReader plugin with a standalone Go backend. Search IRC catalogues, filter providers, manage your reading basket, download EPUBs and organise your local library — all without leaving KOReader.

No phone, SSH, Termux, compiler or separate server is required for everyday use.

## Public beta — v0.7.0-beta.3

**Target:** Kindle Paperwhite 10th generation (ARMv7, Linux) running KOReader (runtime tested with ZenOS). The beta.3 archive has been installed and tested on that device with KOReader 2026.07.1 and ZenOS 4.4.2. Fresh settings, the branded interface, first-time certificate inspection and cancellation, explicit key approval, repeat IRC registration and Title - Author filename cleanup passed. Stock KOReader and other Kindle models still need independent runtime testing. Kobo, PocketBook, Android and desktop are not supported by this release.

The plugin is independent of the original terminal BookBasket application. Original project: [BookBasket](https://github.com/ericthebanana0612/bookbasket).

## Installation

> **Kindle ARMv7 beta only.** This package includes a compiled Linux ARMv7 backend. It has been runtime tested on the Kindle Paperwhite 10th generation with KOReader 2026.07.1 and ZenOS 4.4.2. Do not install it on Kobo, PocketBook, Android, desktop, or other unvalidated architectures. The stock KOReader and Storefront installation paths still need independent runtime testing.

Download the [compiled beta release](https://github.com/ericthebanana0612/bookbasket-koreader/releases/tag/v0.7.0-beta.3). Use the attached `bookbasket.koplugin.zip`, not GitHub's generated Source code archives, which do not contain the compiled backend.

### Manual installation

1. Download `bookbasket.koplugin.zip` from the GitHub Releases page.
2. Extract the archive. It contains a folder named `bookbasket.koplugin`.
3. Connect your KOReader-equipped Kindle by USB and copy that folder into `koreader/plugins/` on the user-visible storage (normally `/mnt/us/koreader/plugins/`).
4. Restart KOReader. If necessary, enable BookBasket under Tools → More tools → Plugin management, then restart again.
5. Open BookBasket from Tools.

The final path must be `koreader/plugins/bookbasket.koplugin/main.lua`, not another nested ZIP folder. The included binary is built for ARMv7 Kindle Linux. If it cannot execute, confirm you installed the correct package; do not download or execute unofficial replacement binaries.

### Installing through Storefront (beta)

BookBasket is intended to be discoverable through the GitHub `koreader-plugin` topic. Storefront availability and installation still need on-device validation. On the supported Kindle, back up your existing BookBasket plugin, settings and reading data before updating.

- Refresh the Plugins catalog and search for BookBasket. Verify the repository owner is `ericthebanana0612`.
- Open Versions, enable the pre-release filter if required, and select `v0.7.0-beta.3`. Use the compiled release ZIP; do not install from a branch or a source archive.
- If Storefront cannot select this release asset, use manual installation instead. Restart KOReader and verify that About reports UI and backend `0.7.0-beta.3`.

### First connection

Open **BookBasket → Connection & diagnostics → Connection setup → Test connection**. Strict TLS is the default. Some IRC endpoints use legacy certificates that fail modern validation. If strict verification fails:

- Prefer an independently verified SHA-256 public-key fingerprint (SPKI, 64 hex characters). Open Configure certificate trust and enter it if available.
- Alternatively, select **Inspect legacy server key**. Only a TLS certificate inspection occurs; no IRC nickname, registration or search is sent. Discovery tries DNS IPv4 routes and may fall back to a historical reachable address, explicitly labelled as a routing hint rather than a trusted identity. Compare the displayed key with a trusted source if available. An observed key alone does not establish identity.
- If you accept the risk of an unauthenticated first connection, you may explicitly choose Trust and remember key, then confirm. BookBasket checks that same key again before saving it. An attacker who intercepts the first connection could present their own key. There is no automatic trust or unverified IRC application connection.
- Select Test connection. All subsequent pinned connections require the exact public key and a currently valid certificate; the observed IPv4 endpoint is a routing hint only.
- If a previously approved key changes, stop and verify the new fingerprint independently before using manual certificate trust. First-time inspection cannot replace an existing pin. Pinned mode reports that CA/hostname identity was not independently verified.

Use Search books for catalogue discovery only after connection succeeds. BookBasket includes no books, catalogue database, accounts or credentials.

### Manage books

- Add a selection of results to My basket; EPUB transfers can be processed sequentially.
- In Downloaded books, open, rename, move or permanently delete a book with explicit confirmation.
- Clean filenames previews `Title - Author.epub` names, using BookBasket history or embedded EPUB metadata. Unknown names are not blindly reversed.
- Library management operates in the configured BookBasket download folder. The default is `documents/BookBasket`; a move destination can be selected. Batch cleanup may skip books with existing reading metadata, while individual moves use KOReader's metadata handling.
- Always keep backups of important books and reading data.

### Optional ZenOS shortcut

The plugin registers the **Open BookBasket** action. In Zen Settings → Interface → Navbar, add an Action tab for that action and set Label to `BookBasket`. To add the optional basket icon to the picker, copy the bundled `bookbasket.svg` to `koreader/icons/bookbasket.svg` and restart; do not overwrite another custom icon. Select it in the navbar icon picker. The plugin's main menu uses the bundled logo independently.

## Updating / removing

Close BookBasket and stop any operations before updating. With KOReader closed, back up the existing plugin folder and replace it with the new `bookbasket.koplugin` folder. Settings, basket and history are kept separately under `koreader/settings/bookbasket/`; do not replace or share that folder. Downloaded books are stored separately. To uninstall, remove the plugin folder and restart KOReader; removing the plugin does not remove books or settings. Remove an optional custom navbar shortcut separately.

## Copyright and content

BookBasket does not host books or verify the copyright status of content available through third-party services. Users are responsible for ensuring they have permission to access and download content.

## Troubleshooting and feedback

- Confirm Kindle Wi-Fi, the correct ARMv7 package, and correct plugin folder path.
- Use Connection & diagnostics for backend and IRC checks. Network services can be unavailable or rate-limited.
- Use GitHub Issues to report bugs. Include device model, KOReader version, BookBasket version, operation, and a redacted error excerpt. Do not submit books, full history, personal settings, credentials, IP addresses, or unredacted logs.
- This is an independent community project, not affiliated with KOReader, ZenOS or the network operator.

## Build from source

With the Go version indicated in `go.mod`, Python 3 and Bash, run:

```sh
bash build-release.sh
```

The script runs regression tests, builds a Linux ARMv7 executable, collects third-party licence notices, and produces a ZIP and SHA-256 checksum in `dist/`. It does not publish or install anything. See [release checklist](RELEASE-CHECKLIST.md).

## Licence and credits

MIT. Includes reused code from Evan Buss's OpenBooks and the original BookBasket project; see LICENSE and the third-party notices packaged with each release. The Go standard library and compiled dependencies retain their own licences.
