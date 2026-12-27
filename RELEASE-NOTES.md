# BookBasket for KOReader — v0.7.0-beta.3

First community beta candidate: a standalone Kindle ARMv7 KOReader plugin, separate from the original BookBasket terminal application.

## Features

- Native e-ink interface, with an optional ZenOS navigation shortcut
- IRC catalogue discovery, provider selection and cached results
- Multiple selection, basket and EPUB transfer workflows
- Download history and opening locally stored EPUBs in KOReader
- Title - Author filename previews, collision-safe cleanup, confirmation for deletion and library moves
- Strict TLS by default, explicit first-use server-key inspection/approval, exact-key checks on subsequent pinned connections, and connection diagnostics

## Installation

**Kindle ARMv7 only.** Runtime tested on the Kindle Paperwhite 10th generation with KOReader 2026.07.1 and ZenOS 4.4.2. Other platforms and stock KOReader are not validated.

**Storefront beta:** If BookBasket is discoverable, select this exact pre-release from Versions. Do not install from a source branch; the compiled backend is only in the attached release archive. Storefront installation has not yet been verified. Manual installation below remains the fallback.

Download `bookbasket.koplugin.zip` and `SHA256SUMS`. Extract the ZIP and copy the `bookbasket.koplugin` folder into `koreader/plugins/` on a compatible Kindle. Restart KOReader and open BookBasket from Tools. See the README for detailed installation, connection setup and removal instructions.

No Termux, SSH or compiler is required by the installed plugin. No books, personal settings, cached catalogue data or credentials are included.

## Tested

- Kindle Paperwhite 10th generation, Linux ARMv7
- KOReader 2026.07.1 with ZenOS 4.4.2
- Go regression suite, package checksum, clean backend defaults and synthetic filename cleanup
- Actual packaged Lua interface, first-use certificate inspection/cancellation, explicit key approval, live registration and repeat registration
- Actual UI filename cleanup using a disposable synthetic fixture

## Known limitations

- Beta quality. Stock KOReader without ZenOS, other Kindle models, USB installation from a different computer, Kobo, PocketBook and Android have not been validated for this package.
- The legacy IRC server certificate may not pass strict TLS checks. Prefer an independently confirmed public-key fingerprint. First-use key approval is optional and carries an interception risk; comparison with an observed key does not independently establish server identity. Unexpected key changes are rejected.
- IRC availability, catalogue providers and DCC transfers depend on third-party services. The live connection and cleanup flow has been verified in this candidate; prior development versions also exercised live catalogue and download workflows.
- BookBasket does not host books or verify the copyright status of content available through third-party services. Users are responsible for ensuring they have permission to access and download content. Keep backups of your reading data.

## Licence

MIT, with original OpenBooks and BookBasket copyright notices retained. Compiled dependency notices and Go licence files are bundled with the release.

Please report device/KOReader version, plugin version and a redacted error excerpt in Issues. Do not share personal settings, books, credentials or unredacted logs.
