# Kujo implementation report

## Station and adapter boundaries

Kujo runs the loopback API, SQLite transactions, pairing and scoped permissions, retention and workflow policy, motion and presence analysis, property mapping, reports, evidence checks, and operator commands. Reusable source modules include region geometry, motion sampling, detector selection, report rendering, structured Analyst queries, and authenticated exchange envelopes. The [adapter and API contracts](protocol.md) describe how new camera adapters enroll and submit frames independently of capture policy.

| Boundary | Implementation and reason |
| --- | --- |
| Camera enrollments and recording | Kujo HTTP upload preflight, private spooling, SQLite and SHA-256 own authorization, normalized media lineage and retention. |
| Dedicated recording volume | Kujo owns recording policy and the SQLite removal journal. Go verifies the mounted directory's identity and publishes or removes files relative to its opened descriptor. Offline reconciliation moves eligible leftovers into a private batch under the same station lock. Capacity comes from the validated recording filesystem. Kujo measures station process CPU and memory directly. |
| Network listeners | Go terminates device TLS ingress and viewer Relay TLS with a fixed route allowlist. The Kujo routed service stays on loopback. |
| Camera protocols and JPEG processing | Go uses OS socket controls for scoped discovery, performs ONVIF, HTTP, and RTSP camera I/O, and decodes and masks JPEGs. FFmpeg decodes the scoped local RTSP relay and handles local playback sources, webcam access, and H.264 clip conversion. |
| Android capture | Java uses Android Camera2, foreground lifecycle, and the Android Keystore and TLS APIs for the handset's pairing and video submission. |
| Local object models | Swift uses system Vision and Core ML to load the approved detector and return bounded observations. Kujo controls sampling, region exclusions and event recording. The LAN gateway runs due Vision samples in bounded workers after Kujo authorization. |
| Command | Browser JavaScript and HTML render scoped views and use station API data. Masked JPEGs and verified recordings are loaded when selected. |

## Reuse and upstream work

- The existing VideoOps projects informed the local media probe and FFmpeg protocol allowlist patterns. The capture loop uses the adapter contract in this repository.
- The existing MDOT command center remains unavailable. The [baseline audit](audit.md) records the search and the application areas that need source-level reuse and licensing review.
- Kujo Spec and Eval validate product contracts and the deterministic integration suite. RunLedger received status-only workflow receipts. Citadel and Overwatch authenticated scoped test exchanges through their existing CLIs. See [peer exchange](exchange.md).
- Kujo 1.10.0 routed VM dispatch adds a distinct temporary global name for each callback and clears its value. Environment copies become more expensive as names accumulate. Use the existing stack-based callback dispatch upstream and verify that temporary bindings remain bounded across regular and spooled routes. [Runtime benchmark and source references](performance.md#kujo-routed-http-control)
- The Kujo core already exposes TLS socket primitives alongside its routed HTTP server. An integrated TLS listener with upload and authorization parity would reduce the amount of custom gateway code.
- Inline JPEG normalization uses a bounded child process. With native LAN workers enabled, the gateway normalizes JPEGs within its HTTP admission limit and runs scheduled Vision samples in separate bounded slots. Kujo issues the preparation policy and rechecks it in the recording transaction. See the [performance report](performance.md).
- Station handlers lease a SQLite connection from a bounded Kujo pool. Each lease applies the station's foreign-key and write-wait policy. A failed handler closes the connection before returning its lease, so an unfinished transaction cannot reach a later request.
- Motion analysis caches the cell ranges for each configured zone after privacy exclusions. Capture still checks the active schedule and applies the zone's thresholds. Configuration changes refresh the ranges, and the station rebuilds them after restart.
- Kujo labels elevated motion as an inference and links same-camera observed events and retained recordings. It closes measured camera and zone hours after the capture grace interval, adapts from ordinary samples, and keeps reference samples separately from the short-lived observations. Command uses the existing evidence integrity route for the selected recording.

- The station commits the latest upload receipt with the camera sequence. Clients can confirm an ambiguous response through scoped device status, and the benchmark counts recovered confirmations separately.

- Kujo pairs observations within administrator-configured property contexts and attaches indexed same-camera recording references. The browser renders the relationship as an inference and opens the existing evidence view.

- Kujo owns observation cursor paging and camera authorization. The native Go listener flushes bounded Server-Sent Events on a supervised optional loopback port. The routed Kujo handlers return JSON batches for this feed.

## Future expansion

| Planned capability | Extension point and verification priority |
| --- | --- |
| iOS Camera and embedded Watchtower Node | Reuse the [device enrollment and upload contract](protocol.md#camera-adapter-contract). Validate camera permissions, key storage, bounded offline buffering, and the lifecycle on each target device. |
| Mobile Viewer and Relay | Use [scoped viewer sessions and Relay](relay.md) for approved live and historical access. Verify playback and revocation on the supported mobile platforms and the intended private network. |
| Dedicated Watchtower Station | Start from the [headless bundle](station-bundle.md) and supervised service. Validate interrupted writes, physical storage recovery, upgrades, and sustained capture on the chosen appliance. |
| Watchtower SDK and additional cameras | Build on the [camera adapter contract](protocol.md#camera-adapter-contract) and [discovery workflow](camera-discovery.md). Add compatibility evidence for each transport and hardware family, including camera boards and network video recorders. |
| Environmental sensors and local home automation | Use [authorized observation exchange](exchange.md) and [local workflows](workflows.md) to attach door, temperature, and humidity observations to registered property contexts. Verify action approval and scope for each integration. |
| Inference accelerators | Use the [detector boundary](detectors.md) to evaluate hardware backends against the same masking, sample limits, licensing, and result contracts. Measure end-to-end latency and degradation under load. |

## Measured source composition

Counts are from the tracked source at `b5deef1` under `src`, `tests`, `adapters`, `apps`, `ui`, and `scripts`, plus the `watchtower` launcher. Physical lines include comments and blanks. JavaScript includes browser code and the CommonJS fixture. Extensionless tools are classified by their shebang, with the sourced `scripts/android-toolchain` counted as Bash. Generated files, dependency locks, documentation and suite specifications are excluded.

| Language | Files | Physical lines |
| --- | ---: | ---: |
| Kujo | 36 | 7,033 |
| Go | 53 | 7,565 |
| JavaScript | 6 | 4,753 |
| Python | 19 | 5,477 |
| Java | 11 | 1,399 |
| Bash | 9 | 849 |
| Swift | 1 | 158 |
| CSS | 1 | 217 |
| SQL | 1 | 58 |
| HTML | 1 | 38 |
| XML | 1 | 17 |
| **Total** | **139** | **27,564** |
