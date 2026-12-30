# Licences

Everything by others that ends up in the app, with its version and licence. Tools that only build or test it are not here.
Written by `make licences` from the packages on this computer and compared by `make check`: do not change it by hand.
The full texts are in the packages themselves. Whoever passes the app on to others passes those texts on with it.

## Not MIT, BSD, Apache, ISC, OFL or MPL

| Package | Version | Licence |
| --- | --- | --- |
| SQLite, in modernc.org/sqlite | 3.54.1 | Public domain |
| archmage (Rust), in github.com/gen2brain/heic | 0.9.27 | Not stated on this computer |
| enough (Rust), in github.com/gen2brain/heic | 0.4.4 | Not stated on this computer |
| heic (Rust), in github.com/gen2brain/heic | 0.1.6 | AGPL-3.0-only OR LicenseRef-Imazen-Commercial |
| linear-srgb (Rust), in github.com/gen2brain/heic | 0.6.12 | Not stated on this computer |
| magetypes (Rust), in github.com/gen2brain/heic | 0.9.27 | Not stated on this computer |
| memchr (Rust), in github.com/gen2brain/heic | 2.8.2 | Not stated on this computer |
| safe_unaligned_simd (Rust), in github.com/gen2brain/heic | 0.2.5 | Not stated on this computer |
| ultrahdr-core (Rust), in github.com/gen2brain/heic | 0.4.1 | Not stated on this computer |
| whereat (Rust), in github.com/gen2brain/heic | 0.1.5 | Not stated on this computer |

SQLite has no licence because its authors gave up all rights to it: anybody may use it for anything.

The Rust packages are compiled into the reader of HEIC photos (`github.com/gen2brain/heic`, itself MIT). It does not say
which licences they have. The licence of `heic` is from its makers, <https://github.com/imazen/heic>: the AGPL, version 3
only, or a commercial licence that they sell. The others were not looked up.

Using the app yourself is fine under the AGPL. Before you give the app to others, or offer it to others over a network, do
one of these:

- replace the reader of HEIC photos,
- buy its commercial licence,
- put the whole app under the AGPL.

Without that reader only photos sent as HEIC could not be read.

## In the server

| Package | Version | Licence |
| --- | --- | --- |
| Go, its library and its time zones | 1.27.5 | BSD-3-Clause |
| SQLite, in modernc.org/sqlite | 3.54.1 | Public domain |
| archmage (Rust), in github.com/gen2brain/heic | 0.9.27 | Not stated on this computer |
| enough (Rust), in github.com/gen2brain/heic | 0.4.4 | Not stated on this computer |
| github.com/aws/aws-sdk-go-v2 | v1.51.3 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream | v1.8.3 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/internal/configsources | v1.5.21 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/internal/endpoints/v2 | v2.8.21 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/internal/v4a | v1.5.21 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding | v1.13.33 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/internal/checksum | v1.11.22 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/internal/presigned-url | v1.14.21 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/internal/s3shared | v1.21.3 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/s3 | v1.119.4 | Apache-2.0 |
| github.com/aws/smithy-go | v1.33.1 | Apache-2.0 |
| github.com/chromedp/cdproto | v0.162.7 | MIT |
| github.com/chromedp/chromedp | v0.25.0 | MIT |
| github.com/dustin/go-humanize | v1.1.0 | MIT |
| github.com/ebitengine/purego | v0.10.1 | Apache-2.0 |
| github.com/gen2brain/heic | v0.7.2 | MIT |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause |
| github.com/mattn/go-isatty | v0.0.24 | MIT |
| github.com/mfridman/interpolate | v0.2.0 | MIT |
| github.com/ncruces/go-strftime | v1.1.0 | MIT |
| github.com/pressly/goose/v3 | v3.30.2 | MIT |
| github.com/remyoudompheng/bigfft | v0.0.0-20230129092748-24d4a6f8daec | BSD-3-Clause |
| github.com/richardlehane/mscfb | v1.0.9 | Apache-2.0 |
| github.com/richardlehane/msoleps | v1.0.6 | Apache-2.0 |
| github.com/tetratelabs/wazero | v1.12.0 | Apache-2.0 |
| github.com/tiendc/go-deepcopy | v1.7.2 | MIT |
| github.com/wneessen/go-mail | v0.8.2 | MIT |
| github.com/xuri/efp | v0.0.3-0.20260924042702-217b81952dec | BSD-3-Clause |
| github.com/xuri/excelize/v2 | v2.11.1 | BSD-3-Clause |
| github.com/xuri/nfp | v0.0.2-0.20250530014748-2ddeb826f9a9 | BSD-3-Clause |
| go-netdb, in modernc.org/libc |  | MIT |
| go.uber.org/multierr | v1.11.0 | MIT |
| golang.org/x/crypto | v0.62.0 | BSD-3-Clause |
| golang.org/x/image | v0.49.0 | BSD-3-Clause |
| golang.org/x/net | v0.65.0 | BSD-3-Clause |
| golang.org/x/sync | v0.25.0 | BSD-3-Clause |
| golang.org/x/sys | v0.51.0 | BSD-3-Clause |
| golang.org/x/term | v0.49.0 | BSD-3-Clause |
| golang.org/x/text | v0.45.0 | BSD-3-Clause |
| heic (Rust), in github.com/gen2brain/heic | 0.1.6 | AGPL-3.0-only OR LicenseRef-Imazen-Commercial |
| linear-srgb (Rust), in github.com/gen2brain/heic | 0.6.12 | Not stated on this computer |
| magetypes (Rust), in github.com/gen2brain/heic | 0.9.27 | Not stated on this computer |
| memchr (Rust), in github.com/gen2brain/heic | 2.8.2 | Not stated on this computer |
| modernc.org/libc | v1.80.2 | BSD-3-Clause |
| modernc.org/mathutil | v1.7.1 | BSD-3-Clause |
| modernc.org/memory | v1.12.1 | BSD-3-Clause |
| modernc.org/sqlite | v1.64.0 | BSD-3-Clause |
| musl libc, in modernc.org/libc |  | MIT |
| nixpkgs, in modernc.org/libc |  | MIT |
| safe_unaligned_simd (Rust), in github.com/gen2brain/heic | 0.2.5 | Not stated on this computer |
| ultrahdr-core (Rust), in github.com/gen2brain/heic | 0.4.1 | Not stated on this computer |
| whereat (Rust), in github.com/gen2brain/heic | 0.1.5 | Not stated on this computer |

## In the pages, with the font

| Package | Version | Licence |
| --- | --- | --- |
| @fontsource/public-sans | 6.0.1 | OFL-1.1 |
| @remix-run/route-pattern | 0.22.1 | MIT |
| cookie-es | 3.1.1 | MIT |
| dexie | 4.4.7 | Apache-2.0 |
| react | 19.3.1 | MIT |
| react-dom | 19.3.1 | MIT |
| react-router | 8.5.5 | MIT |
| scheduler | 0.28.0 | MIT |
| tailwindcss | 4.3.5 | MIT |
| vite | 8.4.6 | MIT |
