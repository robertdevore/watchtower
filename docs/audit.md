# Development baseline

The host reports MacBookPro16,1, Intel Core i7-9750H, and 16 GiB RAM. The installed tools report Kujo 1.10.0, OpenJDK 17, FFmpeg 8.0.1, and Go 1.27.4. The configured Android Studio SDK path was absent. The Android build procedure uses downloaded SDK packages and checks their repository checksums. Physical compatibility requires the separate acceptance run.

## Existing traffic command center

Workspace-wide source and repository inventory searches used MDOT, traffic camera, and camera command center terms. The searches located MDOT source citations in Southgate research and did not identify the referenced application. The initial distribution excludes public camera feeds and uses generated media for automation. No existing application was modified.

The December 1 follow-up searched filenames and source under the 2026 workspace, ran targeted term searches across 297 Git checkouts with 21 per-checkout timeouts, and checked the working directories of available local development listeners. Southgate matched research references, and a plugin catalog described traffic-camera feeds outside Michigan. The searches yielded no confirmed MDOT command center checkout or listener.

| Area | Reuse disposition |
| --- | --- |
| Registry, auth, retries, health, transports, camera grouping, geography, playback, multi-camera UI, database, tests and licensing | Unverified. Requires the exact checkout or repository link before any reuse decision. |
| Public MDOT source lists and compatibility | Excluded from automatic import. No public feed was contacted. |
| Generic playback and grids | Independently implemented against authorized enrollment and timestamped camera frames. |

## Kujo capability matrix

Source baseline is Kujo checkout `0d4d2a91`. Contracts are in its `docs/STANDARD_LIBRARY.md` and `docs/CLI_MACHINE_READABLE_CONTRACTS.md`; HTTP upload and route closure contracts have Rust integration tests in `tests/http_route_upload.rs` and `tests/http_route_callback_closure.rs`.

| Capability | Watchtower use |
| --- | --- |
| Host-bound HTTP, JSON responses, upload preflight, buffered binary responses | Loopback service and preauthorized uploads; validated by Watchtower integration tests. |
| SQLite bound parameters and immediate transactions | Camera state, one-use enrollment, recordings, settings and events. |
| Private spool, atomic files, bounded read and SHA-256 | File-backed media and verification. |
| OS-backed randomness and SHA-256/HMAC | Installation, device and enrollment identities and token checks. |
| Clock, JSON, list and numeric primitives | Diagnostics, timestamps, analysis and configuration. |
| Bounded argv processes | Native JPEG validation, redaction, analysis sampling and conversion. |
| Async tasks, streams, channels and HTTP streaming | Runtime features; the first camera transport uses bounded independent frames. |
| TLS server, codecs, hardware capture and inference | Use narrowly scoped Go TLS and JPEG adapters, Android camera and OS APIs, and FFmpeg for external source conversion. Hardware acceleration and inference require separate validation. |
| Packaging and tests | Standalone source launcher, Android SDK build, integration tests, and documented runtime pin. |

| Ecosystem checkout | Disposition |
| --- | --- |
| VideoOps `6d4d527` and VideoOps Factory `a2fa046` | Media probe and local protocol-whitelist patterns informed the native adapter. VideoOps operates on produced assets. Factory renders compositions. Neither is the camera ingest loop. |
| Dispatch `18b5c73`, Workcell `bc3f47a`, Workflows `981edc2` | Potential supervised workflows and isolation around the service. Core capture runs independently. |
| RunLedger `ab0ec5d`, Watchdog `9f3005d`, Casefile `92e1d9b` | Appropriate for external run receipts and redacted diagnostic evidence. Camera bytes and credentials stay out of diagnostic exports. |
| Eval `aadd932`, Spec `cd548f6`, Lens `20071d8` | Contract, intelligence evaluation and browser checks. |
| Muzzle `2d508d3`, PackWrite `b846753`, SiteKit `754c12f` | Operational packaging or documentation candidates. |
| AI SDK `4316452`, Agents SDK `70cd1fb`, provider-specific repos | Optional future local interpretation. Independent capture and deterministic analysis require none. |
| Kennel `8e12896` | Distribution candidate after defining Android and native artifact installation contracts. |
| Overwatch `65fc508`, Citadel `b6f8e17` | Overwatch registers authorized camera assets and links observations to them. Citadel verifies a dedicated authenticated Overwatch exchange format. A new Watchtower format needs an explicit recipient implementation. |

Watchtower exercised the Kujo VM interfaces through its local integration suite. Spec validates the acceptance contract, Eval runs deterministic checks, and RunLedger records the verification attempt. See the [verification report](verification.md) for receipts and remaining compatibility work.
