# Watchtower verification

Development build on 2026-11-30. The working station and APK are ready for supervised device testing. Public release is pending.

| Check | Result |
| --- | --- |
| Kujo VM, SQLite, local HTTP, separated TLS gateway | Passed automated synthetic runs. |
| Enrollment and authorization | Passed concurrent ticket consumption, pending denial, revocation, separate admin/device permissions and gateway route isolation. |
| Administrator credential lifecycle | Passed idempotent setup, refusal of online or unconfirmed rotation, private-file and symlink checks, offline replacement and recovery, and denial of retired tokens after restart. Restored recordings and camera access remained available. |
| Private Relay | Passed loopback TLS, private listener and socket-peer validation, restricted viewer API, credential rotation and revocation, cross-camera refusal, and Chrome review and recording citations. An isolated OpenSSH forward passed with host-key verification and independent Relay TLS trust. Deployment over external private networks remains unverified. |
| Scoped viewer access | Passed role authorization, cross-camera lookup denial, token rotation, revocation, expiry, and separate bounds for recording playback and export. Chrome exercised administrator issuance, viewer playback, keyboard sign-in, and focus recovery after token rejection. |
| Camera discovery and adapters | Passed synthetic WS-Discovery scope and reply validation, a local authenticated Media v1 fixture, confirmed loopback administration, camera tags, Chrome discovery consent controls, and a file-to-JPEG probe. Physical multicast and commercial cameras remain untested. |
| Capture and storage | Passed FFmpeg MP4 ingestion, authenticated synthetic frame upload, freshness expiry and resumed uploads, recording, pre-event promotion, privacy masking and paused-frame isolation. |
| LAN Vision workers | Passed private-route isolation, bounded worker admission, concurrent management, policy changes during sampling, stored-byte checks, duplicate sequence rejection, and ordinary gateway JPEG normalization with the station subprocess disabled. Eval `eval-c2a58cdc-8467-4ed5-bb7f-07ee0cd1267f` passed 14 of 14 and eight artifact checksums verified. |
| Capture stage timings | The gateway fixture verified the fixed timing stages on ordinary and Vision uploads and omission on rejection. The timed two-worker run retained 2,191 of 2,400 scheduled frames and localized the late-run latency increase to the station plan and store round trips. Eval `eval-a7025df9-d134-412b-bd15-bfee964dba68` passed 14 of 14 and eight artifact checksums verified. |
| Backup, restore and reconciliation | Passed an offline database and media round trip, WAL recovery, storage discrepancy reporting, concurrent station exclusion, and tamper refusal on macOS fixtures. |
| Shareable diagnostic receipt | Verified the aggregate shape, camera and viewer denial, LAN route isolation, CLI output, browser download and suggested checks on detached and read-only volumes. |
| Recording write interruptions | A simulated media disconnect and exhausted quota yielded one failure event per interruption. The fixture verified evidence without an alert rule, linked alerts, recovery only on a retained write, Camera Health status, report rows, and separate Analyst results for camera outages. Eval `eval-4d732c79-553a-46e7-a41c-eaf1c9d62bbb` passed 14 of 14 checks and its eight artifact checksums verified. |
| Gateway worker diagnostics | Native tests verified socket permissions and live counters. The blocked Vision fixture verified active slots, busy responses, sample outcomes and camera-side diagnostic denial. Chrome verified the administrator display. A 12-second combined fixture included the two-worker snapshot in its benchmark receipt. |
| Station resource diagnostics | Portable and mounted APFS tests verified filesystem capacity against OS counters, unavailable volumes, read-only mounts, and measured Kujo process memory. Chrome verified capacity, CPU and RSS in Storage & diagnostics. |
| Indexed recording repair | Verified missing and damaged file recovery, archive and current-index mismatch refusal, preservation across failed publication, and safe retry. |
| Offline recording reconciliation | Portable and mounted APFS fixtures verified private quarantine of recognized leftover files, preservation of indexed and pending media, and backup exclusion. Missing indexed evidence and unexpected files remain surfaced for review. |
| Dedicated recording volume | A portable directory fixture and a detachable APFS image verified capture refusal, retained indexes and pending removals during detachment, mismatch refusal after restart, rollback on a read-only mount, recovery after reattachment, and a verified restore without the binding. |
| Evidence and playback | Passed historical frame delivery, digest check, protection flag, JPEG plus manifest export, and H.264 clip conversion verified with ffprobe. |
| Command | Passed camera status, raw JPEG payload accounting, local ingest timing, health and recording charts, event-to-evidence lineage, and layout authorization checks. Chrome exercised sign-in with delayed layouts, panel visibility, ordering and width, saved presets, role-scoped navigation, evidence verification, and synchronized comparison of two synthetic camera tracks. |
| Alerts | Passed synthetic motion and zone routing, cooldowns, maintenance suppression, severity, health recovery, outage, write fault and daily summary, scope enforcement, and Chrome rule creation. Object and package routing passed deterministic fixture checks. |
| Reporting | Passed all ten report builders, scoped authorization, daily schedule deduplication and retrieval, checksum mismatch status, export escaping and redaction, archive recovery, and Chrome report generation and CSV download. |
| Object detectors | Built the macOS adapter and tested compile, digest, install, tamper refusal, model selection, confidence and cadence. Apple’s YOLOv3TinyInt8LUT reported bicycle and dog from a public still image at the station. Package and equipment transitions use a deterministic fixture. |
| Perimeter | Passed rectangle and polygon validation, private analytic and pixel exclusion, JPEG block expansion, zone schedules, recorded motion duration and authorized retention. Chrome configured a polygon. An isolated model fixture verified duplicate suppression and persistent class entry/exit handling, including package and equipment observations. |
| Cartographer | Passed private layout and floor-plan access, PNG normalization and metadata stripping, checksum refusal, geometry and linkage validation, calibration invalidation, and snapshot/restore. Chrome exercised layered coverage, interactive drawing, property switching and PNG upload. |
| Local workflows | Passed approval and role enforcement, UTC cross-midnight calendar checks, scheduled capture and pause behavior, deduplication under concurrent checks, scoped report and diagnostics output, degraded evidence results, and verified private online backups. Chrome exercised workflow creation, approval and disablement. RunLedger accepted the status-only receipt. |
| Peer exchange | Passed authenticated, recipient-bound report and selected JPEG export, tamper rejection, and extraction. The installed Overwatch CLI (643893a) authenticated a synthetic packet used to find a selected camera outage. The installed Citadel CLI (c7fcb2a) imported the exact bundle, raised its classification to the compartment floor, and verified the encrypted original. |
| Analyst | Passed grounded question interpretation, UTC periods, scope and revocation checks, object and motion citations, and Chrome follow-up and recording review. Detection counts are from stored model observations. |
| Intelligence | Passed deterministic motion and baseline fixtures. Apple Vision returned no detections for an empty scene on this Mac. Positive class accuracy is unmeasured. |
| Synthetic demonstration | The generated station exposed two labeled fixture cameras, both property placements, recorded motion, an alert and a verified evidence frame. The isolated model and intelligence fixtures passed. |
| Source installation | Fresh source preflight, Go build from cached dependencies, local startup and doctor passed. The indexed-repair build cross-compiled for Linux amd64. The Android toolchain also rebuilt and verified a signed development APK. |
| Android package | Camera capability selection tests passed on JDK 17. The APK was built, aligned and verified with APK Signature Schemes v2 and v3. Manifest permissions are Camera and Internet. Build artifact is `build/watchtower-camera.apk`. |
| Physical Android | Pending. ADB with verified Platform Tools listed no devices. No installation, on-device capture, physical LAN playback, reconnect or WAN-off test occurred. |
| Existing MDOT command center | Existing checkout was unavailable in the searched inventory. Source-level reuse decisions await its repository or path. |
| Specs and evals | Kujo Spec strict validation passed. Kujo Eval passed all fourteen synthetic and procedure checks. Its artifact manifest verified eight SHA-256 checksums. |

The development APK SHA-256 for this build is `8d865e82c9363f4c9094d9495fc991a4c1d13e7e3c2cec40fdfc118ecec214db`. A rebuild may use a different development signing key or zip timestamps.

## Measurements

The Intel Mac benchmark records timed idle, capture, motion, object, and combined profiles, including resource sampling and paused-camera recovery. Schema 13 uses an indexed retention path with transactionally maintained byte totals. A ten-minute comparison retained 2,239 of 2,400 slots inline and 2,315 with two native Vision workers. With independent exact-frame live sampling, another two-worker run retained 2,315 slots and identified one camera admission rate rejection. The worker-mode gateway normalization run retained 2,172 slots, accepted all submitted frames, and completed recovery. That run missed 228 scheduled slots. Full-target sustained operation remains open. These runs use generated input. [Intel Mac benchmark](performance.md)

## Source composition

The [Kujo implementation report](implementation.md) records the component boundaries, integration decisions, and measured source counts at the current documentation baseline.

## Remaining release gates

- Supply the existing command center path to finish the reuse audit. Run the [physical Android procedure](../specs/android-acceptance.md) and record all results.
- Verify Android across supported hardware, local IP cameras, webcam variants and Linux. Exercise the [camera discovery and profile workflow](camera-discovery.md) with authorized physical cameras. Evaluate remaining interoperability, iOS and WebRTC if those platforms remain in release scope.
- Verify recovery on the selected physical removable drive and filesystem. Complete process isolation and longer-duration security, privacy and performance testing.
- Complete physical Perimeter calibration, one-way camera transport timing, broader inference models, baseline policies, event correlation, broader alert delivery integrations and authorized workflows. Test Relay on the selected private network and measure sustained playback.
- Add peer-native interpretation of Watchtower reports and richer recording attachments if required for release. Review third-party licenses, production signing and distribution.
