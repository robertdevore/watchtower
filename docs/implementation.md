# Kujo implementation report

## Station and adapter boundaries

Kujo runs the loopback API, SQLite transactions, pairing and scoped permissions, retention and workflow policy, motion and presence analysis, property mapping, reports, evidence checks, and operator commands. Reusable source modules include region geometry, motion sampling, detector selection, report rendering, structured Analyst queries, and authenticated exchange envelopes. The [adapter and API contracts](protocol.md) describe how new camera adapters enroll and submit frames independently of capture policy.

| Boundary | Implementation and reason |
| --- | --- |
| Camera enrollments and recording | Kujo HTTP upload preflight, private spooling, SQLite and SHA-256 own authorization, normalized media lineage and retention. |
| Network listeners | Go terminates device TLS ingress and viewer Relay TLS with a fixed route allowlist. The Kujo routed service stays on loopback. |
| Camera protocols and JPEG processing | Go uses OS socket controls for scoped discovery, performs ONVIF and HTTP camera I/O, and decodes and masks JPEGs. FFmpeg handles RTSP, local playback sources, platform webcam access and H.264 clip conversion through its tested executable. |
| Android capture | Java uses Android Camera2, foreground lifecycle, and the Android Keystore and TLS APIs for the handset's pairing and video submission. |
| Local object models | Swift uses system Vision and Core ML to load the approved detector and return bounded observations. Kujo controls sampling, region exclusions and event recording. |
| Command | Browser JavaScript and HTML render scoped views and use station API data. Masked JPEGs and verified recordings are loaded when selected. |

## Reuse and upstream work

- The existing VideoOps projects informed the local media probe and FFmpeg protocol allowlist patterns. The capture loop uses the adapter contract in this repository.
- The existing MDOT command center remains unavailable. The [baseline audit](audit.md) records the search and the application areas that need source-level reuse and licensing review.
- Kujo Spec and Eval validate product contracts and the deterministic integration suite. RunLedger received status-only workflow receipts. Citadel and Overwatch authenticated scoped test exchanges through their existing CLIs. See [peer exchange](exchange.md).
- The Kujo core already exposes TLS socket primitives alongside its routed HTTP server. An integrated TLS listener with upload and authorization parity would reduce the amount of custom gateway code.
- Image normalization and optional Vision run as bounded child processes. A supervised resident adapter interface with cancellation, frame-size limits and explicit queue telemetry would reduce process startup work and make saturation visible. See the [performance report](performance.md).

## Measured source composition

Counts are from tracked runtime and test files at `5e279a8`. Physical lines include comments and blanks. JavaScript includes browser code and the CommonJS fixture. Python includes the benchmark launcher. Bash includes the extensionless launch and build scripts. Generated files, dependency locks, documentation and suite specifications are excluded.

| Language | Files | Physical lines |
| --- | ---: | ---: |
| Kujo | 27 | 4,199 |
| Go | 21 | 2,992 |
| JavaScript | 6 | 2,838 |
| Python | 9 | 1,836 |
| Java | 2 | 600 |
| Bash | 7 | 489 |
| Swift | 1 | 145 |
| CSS | 1 | 124 |
| SQL | 1 | 43 |
| HTML | 1 | 37 |
| XML | 1 | 16 |
| **Total** | **77** | **13,319** |
