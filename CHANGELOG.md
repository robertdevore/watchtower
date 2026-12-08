# Changelog

## 0.1.0-preview.1

The first tagged source preview includes a 43-second demo of Live view, motion events, Timeline verification, alerts, and property coverage.

- Added a clickable demo and local setup guide to the README.
- Verified the walkthrough with generated camera scenes in Chromium.
- Physical Android testing, the MDOT reuse audit, and field acceptance remain open.

## 0.1.0 development build

- Added a Kujo control plane and native Android Camera2 app with separate TLS ingress, single-use enrollment, administrator approval and device revocation.
- Added live views, timestamped frame storage, motion zones, privacy masks, recording rules, historical playback, evidence verification and export.
- Added role-scoped API discovery for local and Relay clients.
- Added exact recording and event inspection to the local API, CLI, and scoped Relay API.
- Added pairing status and enrollment history to Command, the CLI, and the local administrator API.
- Added administrator inspection of individual cameras by ID.
- Added private, five-minute enrollment QR codes and a foreground Android pairing scanner.
- Added a responsive Evidence graph connecting camera capture, retained recordings, linked events, and prepared exports.
- Added labeled motion evaluation for exposure, shadows, precipitation, vibration and repeated motion.
- Added offline evidence bundles for manual and scheduled reports with optional selected recordings.
- Added measured camera ingest and historical health to performance and weekly health reports.
- Added hourly charging and camera upload acknowledgment measurements to Command history.
- Added a floating Live View preview in browsers with Document Picture-in-Picture support.
- Added single-camera viewing, responsive grid controls, pause and live JPEG fetch timing.
- Added full-detail and compact live preview selection for local and Relay viewers.
- Added local adapter contracts, FFmpeg ingestion and clip conversion, optional Apple Vision sampling, aggregate analysis, property layouts, and storage maintenance.
- Added an explicitly started private HTTPS Relay for camera-scoped viewing.
- Added a local Analyst conversation with camera-scoped observations and on-demand recording citations.
- Added offline administrator credential rotation and recovery under the station lock.
- Added camera-scoped viewer credentials with separate live, review and export roles plus expiry, rotation and revocation.
- Added verified offline backups and restoration, a recording-volume consistency check, and playback checksum validation.
- Added configurable local alerts, maintenance windows, cooldowns, status and false-positive feedback, and daily summaries.
- Added ten manual report types, daily or weekly local schedules, export redaction and printable, CSV, JSON, Markdown and PackWrite formats.
- Added offline replay of capture-time zone motion decisions from checksum-pinned evidence bundles.
- Added private multi-frame evidence bundles with offline checksum verification and JPEG extraction.
- Added authenticated report, JPEG, and selected MP4 clip exchange, verified Citadel file import, and scoped Overwatch correlation.
- Added administrator-approved local workflows with calendar recording and pause policies, execution history, evidence sampling, and bounded private backups.
- Added Cartographer floor plans, interactive property drawing, camera and sensor placements, and scoped observation layers.
- Added Command workspace presets, saved panel layouts, locally measured charts, synchronized playback, and evidence lineage.
- Added polygon camera regions, analytic and pixel exclusion, zone schedules and recording rules, calibration metrics, and aggregate presence transitions.
- Added offline Core ML detector installation, fingerprinted versions, private model selection, and inference diagnostics.
- Added confirmed ONVIF discovery, camera tags, adapter capability and connection checks, and local camera authentication.
- Added private certificate trust for HTTPS and RTSPS cameras and playback verification for authenticated RTSP sources.
- Added stable IDs and supporting event and recording links for inferred elevated motion, with verification from Command.
- Added a loopback-only observation stream with camera-scoped replay and revocation.
- Added administrator-configured property event associations for zones, infrastructure, dependencies, equipment, and exposure changes.
- Added upload confirmation by device status after an ambiguous transport failure.
- Added persistent camera and zone motion baselines with UTC hour or weekday-hour comparison, freeze and reset, and exclusion of elevated windows from continued learning.
- Added a dedicated Android capture screen with display dimming, measured acknowledgments, and camera-capability checks for manual tuning.
- Added host, media, Vision, and Android toolchain preflight checks and an installation and upgrade guide.
- Added measured Intel Mac workload profiles, twenty-minute combined capture and recovery trials, and executable fingerprints in benchmark receipts.
- Improved keyboard focus through Command sign-in, sign-out, and view changes. Added a link to skip directly to the current view.
- Added station receipt age, recent indexed frame rate, retention and motion indicators to administrator Live view.
- Added shareable administrator diagnostic receipts with volume and gateway checks.
- Added administrator-only LAN gateway and native Vision worker health counters with six Vision failure reasons.
- Added recording filesystem capacity and read-only status, average station CPU and peak resident memory to administrative diagnostics.
- Added targeted repair of indexed recordings from a verified backup.
- Added offline recording reconciliation with private batches and receipts for unindexed JPEGs and interrupted writes.
- Added dedicated recording-volume binding, deferred removal receipts, and retention rollback on failed writes.
- Added transactional media byte accounting, bounded indexed expiry, and a release checklist with a per-scenario physical receipt.
- Added per-camera recording retention overrides with a station default and protected-footage handling.
- Added retention overrides for recordings linked to individual events.
- Added confirmed administrator deletion of unprotected recordings in Timeline and the station CLI.
- Added Timeline date ranges and private bookmarks for individual recordings.
- Added bounded manual recording windows and event-only recording.
- Added measured storage forecasts for the media quota and recording volume.
- Added configurable recording segments, Timeline playback by segment, and verified segment export.
- Fixed MP4 export for contiguous selections shorter than one output frame interval.
- Added Timeline zoom, time-positioned recording marks, and camera, event type and zone filtering.
- Added administrator Timeline alert history and historical elevated-motion findings with inline recording links.
- Added local Timeline clip selection and MP4 download for authorized export users.
- Added older and newer Timeline pages for retained recordings and filtered events, including timestamp ties.
- Added capture-time configuration and prepared export history to administrator evidence and verification manifests.
- Moved scheduled LAN Vision samples into bounded native workers and revalidated authorization and privacy policy before saving the frame.
- Added station-readiness retries before Android camera acquisition, supervised desktop notification consent, and a confirmed local alert webhook.
- Added synthetic verification and a separate physical Android acceptance procedure. Release readiness remains open.
