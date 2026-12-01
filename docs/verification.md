# Watchtower verification

Development build on 2026-11-30. The working station and APK are ready for supervised device testing. Public release is pending.

| Check | Result |
| --- | --- |
| Kujo VM, SQLite, local HTTP, separated TLS gateway | Passed automated synthetic runs. |
| Enrollment and authorization | Passed concurrent ticket consumption, pending denial, revocation, separate admin/device permissions and gateway route isolation. |
| Administrator credential lifecycle | Passed idempotent setup, refusal of online or unconfirmed rotation, private-file and symlink checks, offline replacement and recovery, and denial of retired tokens after restart. Restored recordings and camera access remained available. |
| Private Relay | Passed loopback TLS, private listener and socket-peer validation, restricted viewer API, credential rotation and revocation, cross-camera refusal, and Chrome review and recording citations. An isolated OpenSSH forward passed with host-key verification and independent Relay TLS trust. Deployment over external private networks remains unverified. |
| Scoped viewer access | Passed role authorization, cross-camera lookup denial, token rotation, revocation, expiry, and separate bounds for recording playback and export. Chrome exercised administrator issuance and viewer playback. |
| Camera discovery and adapters | Passed synthetic WS-Discovery scope and reply validation, a local authenticated Media v1 fixture, confirmed loopback administration, camera tags, Chrome discovery consent controls, and a file-to-JPEG probe. Physical multicast and commercial cameras remain untested. |
| Capture and storage | Passed FFmpeg MP4 ingestion, authenticated synthetic frame upload, freshness expiry and resumed uploads, recording, pre-event promotion, privacy masking and paused-frame isolation. |
| Backup, restore and reconciliation | Passed an offline database and media round trip, WAL recovery, storage discrepancy reporting, concurrent station exclusion, and tamper refusal on macOS fixtures. |
| Evidence and playback | Passed historical frame delivery, digest check, protection flag, JPEG plus manifest export, and H.264 clip conversion verified with ffprobe. |
| Command | Passed camera status, raw JPEG payload accounting, local ingest timing, health and recording charts, event-to-evidence lineage, and layout authorization checks. Chrome exercised panel visibility, ordering and width, saved presets, role-scoped navigation, evidence verification, and synchronized comparison of two synthetic camera tracks. |
| Alerts | Passed synthetic motion and zone routing, cooldowns, maintenance suppression, severity, health recovery, outage, write fault and daily summary, scope enforcement, and Chrome rule creation. Object and package routing passed deterministic fixture checks. |
| Reporting | Passed all ten report builders, scoped authorization, daily schedule deduplication and retrieval, checksum mismatch status, export escaping and redaction, archive recovery, and Chrome report generation and CSV download. |
| Object detectors | Built the macOS adapter and tested compile, digest, install, tamper refusal, model selection, confidence and cadence. Apple’s YOLOv3TinyInt8LUT reported bicycle and dog from a public still image at the station. Package and equipment transitions use a deterministic fixture. |
| Perimeter | Passed rectangle and polygon validation, private analytic and pixel exclusion, JPEG block expansion, zone schedules, recorded motion duration and authorized retention. Chrome configured a polygon. An isolated model fixture verified duplicate suppression and persistent class entry/exit handling, including package and equipment observations. |
| Cartographer | Passed private layout and floor-plan access, PNG normalization and metadata stripping, checksum refusal, geometry and linkage validation, calibration invalidation, and snapshot/restore. Chrome exercised layered coverage, interactive drawing, property switching and PNG upload. |
| Local workflows | Passed approval and role enforcement, UTC cross-midnight calendar checks, scheduled capture and pause behavior, deduplication under concurrent checks, scoped report and diagnostics output, degraded evidence results, and verified private online backups. Chrome exercised workflow creation, approval and disablement. RunLedger accepted the status-only receipt. |
| Peer exchange | Passed authenticated, recipient-bound report and selected JPEG export, tamper rejection, and extraction. The installed Overwatch CLI (643893a) authenticated a synthetic packet used to find a selected camera outage. The installed Citadel CLI (c7fcb2a) imported the exact bundle, raised its classification to the compartment floor, and verified the encrypted original. |
| Analyst | Passed grounded question interpretation, UTC periods, scope and revocation checks, object and motion citations, and Chrome follow-up and recording review. Detection counts are from stored model observations. |
| Intelligence | Passed deterministic motion and baseline fixtures. Apple Vision returned no detections for an empty scene on this Mac. Positive class accuracy is unmeasured. |
| Android package | Built and verified with APK Signature Schemes v2 and v3. Build artifact is `build/watchtower-camera.apk`. |
| Physical Android | Pending. ADB listed no devices. No installation, on-device capture, physical LAN playback, reconnect or WAN-off test occurred. |
| Existing MDOT command center | Existing checkout was unavailable in the searched inventory. Source-level reuse decisions await its repository or path. |
| Specs and evals | Kujo Spec strict validation passed. Kujo Eval passed its eleven synthetic and procedure checks. |

The development APK SHA-256 for this build is `4ea7aca78970b28b2c1e18af21e3cc8c9f5da53a4d77cc5d12e370b2d8531504`. A rebuild may use a different development signing key or zip timestamps.

## Measurements

Host is a 16 GiB Intel MacBookPro16,1. In one Chrome-enabled synthetic integration run, one 320 × 240 frame traveled from the test client through the loopback TLS gateway, Kujo normalization and SQLite recording in **172.4 ms** wall time. Two file-backed demo cameras reached fresh status within **4.774 seconds** from launching the demo, including fixture generation and enrollment. These are fixture observations from this workstation. Physical-network latency, idle CPU, sustained throughput, inference accuracy and long-run reliability remain unmeasured.

## Source composition

Physical line counts include comments and blank lines and separate by source language. At source commit `ad2136c`, Kujo had 894 lines, including deterministic tests. Go had 706, Java 600, Swift 52, Bash 227, SQL 14, JavaScript 544 including the browser workflow, Python 210 for test orchestration, CSS 51 and HTML 30.

Kujo owns data and application policy. Go supplies TLS and media adapters, Java supplies Android capture and pairing, Swift accesses system inference, and FFmpeg performs media conversions. VideoOps and the source ecosystem informed interface choices, with no dependency on a render factory. The checks use Spec, Eval and RunLedger. The device HTTP API and adapter configuration are documented without a separate SDK package.

## Remaining release gates

- Supply the existing command center path to finish the reuse audit. Run the [physical Android procedure](../specs/android-acceptance.md) and record all results.
- Verify Android across supported hardware, local IP cameras, webcam variants and Linux. Exercise the [camera discovery and profile workflow](camera-discovery.md) with authorized physical cameras. Evaluate remaining interoperability, iOS and WebRTC if those platforms remain in release scope.
- Complete broader storage and external-volume recovery testing, process isolation, and longer-duration security, privacy and performance testing.
- Complete physical Perimeter calibration, one-way camera transport timing, broader inference models, baseline policies, event correlation, broader alert delivery integrations and authorized workflows. Test Relay on the selected private network and measure sustained playback.
- Add peer-native interpretation of Watchtower reports and richer recording attachments if required for release. Review third-party licenses, production signing and distribution.
