# Watchtower operations

## Capture and playback

Android uses visible, foreground Camera2 preview, hardware-advertised JPEG sizes, a 2 or 4 fps target, front or rear selection and device health headers. The effective frame rate depends on Camera2 still capture, network latency, and server workload. Capture stops when the activity leaves the foreground. Audio and disconnected buffering are absent. The app uses a bounded in-flight frame and retries on a live session after a transient network error.

Watchtower uses individual timestamped JPEG frames as its first transport and recording format. The browser requests the latest frame only while it is fresh. Recording modes are off, continuous, motion, scheduled and sampled object events. Off discards old live-view frames. Motion and object modes can promote the prior three seconds when available and retain a short tail. Schedule endpoints are whole UTC hours, with intervals that can wrap midnight. Turn on continuous recording for a manual session and switch off when finished.

Timeline plays one camera at a time, at the measured receive cadence, stepping through an indexed display window of up to 251 frames. Playback stops at gaps longer than five seconds. Use a chosen UTC epoch-millisecond range with `./watchtower clip CAMERA FROM TO /absolute/file.mp4` to render up to 250 contiguous retained frames. The export is a 640 × 480 H.264 derivative. A digest-verified normalized frame plus JSON manifest can be copied with `./watchtower export FRAME /absolute/protected/directory`. Put exported material in storage that meets the camera owner's privacy policy.

## Viewer access

An administrator can create a **Viewer sessions** grant for selected approved cameras. Set a label, expiration from 1 through 168 hours, and one of these roles:

| Role | Access |
| --- | --- |
| Live only | Assigned cameras and fresh masked footage |
| Live and recordings | Live access plus retained footage and camera events |
| Live, recordings and export | Review access plus evidence verification and a dedicated frame download |

Copy the issued access token once and give it to its intended viewer through a private channel. The viewer pastes it into Command's access-token field. The workstation still serves Command over loopback. Browser tokens stay in memory and expire when the grant does. An administrator can rotate or revoke the token in **Viewer sessions** or use `./watchtower viewers` and `./watchtower viewer JSON`. Rotation keeps the camera scope and expiry. Camera revocation withdraws scoped access to that camera's live and recorded footage. Administrators retain access to historic recordings.

Export permission controls Watchtower's dedicated evidence and download operations. Viewers may still copy footage they can see using tools outside Watchtower.

Use the [Command workspace guide](command.md) for dashboard panels, saved layouts, evidence review and synchronized playback.

## Regions and properties

A rectangle is `[left,top,right,bottom]` in 0–1000 image coordinates, with origin at top left. Masks black out pixels on the workstation before browser display, inference or persistent frame storage. The mask expands outward to JPEG sample boundaries. Apply a prospective privacy setting before starting capture. Previously recorded material follows its own historical setting and retention.

A motion zone is a name, rectangle, luminance threshold from 1 to 255, and minimum fraction from 0.01 to 1:

```json
[{"name":"Workshop entrance","rect":[100,100,600,850],"threshold":25,"minimum":0.08}]
```

The motion detector compares a 16 × 12 luminance grid, suppresses similar whole-frame exposure shifts, and groups bursts with a three-second cooldown. Aggregate counts refer to emitted observations. Camera movement, reflections, weather, and partial lighting shifts can still trigger motion. Use [Cartographer](cartographer.md) to draw layouts, place registered cameras, and link map zones to observed motion.

## Optional local object detection

On macOS with Command Line Tools, run `scripts/build-vision`, restart Watchtower, and enable object detection in Storage & diagnostics. Apple Vision samples person and animal labels, confidence and boxes on masked frames at most once every eight seconds per camera. The event includes the system version and request revisions. The core filters detections below 0.65 confidence and associates centers with operator-defined zones. The service uses the OS-provided models. Vehicle, package and bicycle detection need another supported local adapter and independent evaluation. [Apple Vision person request](https://developer.apple.com/documentation/vision/vndetecthumanrectanglesrequest) · [Apple Vision animal request](https://developer.apple.com/documentation/vision/vnrecognizeanimalsrequest)

The activity briefing reports observed motion and object event counts. Candidate elevated-motion findings use the median of seven or more sufficiently sampled same-hour UTC buckets in the previous 28 days. Review cited events and competing explanations before interpreting a finding. Samples with reduced coverage can change the comparison.

## Alerts and notifications

In **Alerts**, open **Alert policies and maintenance** to create a notification rule. Choose the observation, optional camera, severity, cooldown, and daily UTC window. For zone and object observations, the optional selector matches an exact zone name or class label. Storage rules can optionally match `quota` or `write`. The start hour is inclusive. The end hour is exclusive. A start later than the end wraps past midnight. Use start 0 and end 24 for all day.

Related observations share an incident for a rule, camera, and category or zone. Command displays unread incidents and the latest eligible notice. More observations update the grouped incident count during cooldown. Acknowledgment clears its unread notice. Resolution or false-positive feedback closes the incident and applies the rule's cooldown before an identical observation can reopen it. Camera recovery, healthy telemetry, available quota, or successful writes can resolve the corresponding incident automatically. Disable a rule to close its active incidents while retaining their history.

A maintenance window suppresses new notices at the station or for the selected camera. A daily summary can run in an assigned UTC window and contains counts for the preceding UTC day. Summary state survives restart, with at most one summary per rule per UTC day. Resolved incidents are retained for 90 days. Motion, configured zone activity, objects, camera outage, write failure, quota, battery, thermal, and elevated-activity findings use on-station observations. Package alert routing requires an observed package or parcel class. The built-in Vision adapter emits person and animal classes. A package-capable detector and physical handset telemetry remain open. Notices contain labels and counts. Footage stays behind its existing access boundaries.

## Reports and review briefs

Open **Reports** as an administrator. Choose a report, camera scope, and date range. The default is the latest 24 hours, or seven days for Camera Health. A manual report can cover up to 31 days. The available reports cover daily property activity, camera health, coverage, storage, motion, object detections, zones, infrastructure incidents, evidence verification, and camera performance.

Each report states the date range, observation sources, limits and recommendations. A retained recording interval describes the gap between two indexed frames. Event-driven recording and retention can account for intervals with no retained footage. The evidence report verifies up to 50 media files per request with protected recordings first. Use a narrower period to verify a larger archive in parts.

Export as JSON, Markdown, CSV or printable HTML. Open the HTML file in a browser to print or save a PDF. **Redact identifiers** replaces camera IDs and names with report-local aliases and withholds zone names, evidence references and digests. Timing and aggregate data remain private. The PackWrite brief is a bounded, redacted Markdown export for planning a local follow-up investigation. Generating it is a local operation.

Create a daily or weekly job in **Report schedules**. The station checks schedules about every 15 seconds while running and generates at most two due reports per check. Each job selects the latest elapsed UTC schedule boundary and the complete day or week preceding it. Results are written once per schedule and period to local history and are retained for 90 days. The interface records complete and failed results. Automatic jobs save report documents locally.

Use [Local workflows](workflows.md) for approved UTC recording and pause windows, scheduled checks, private backups and workflow history.

Use [Authorized peer exchange](exchange.md) to approve a report packet, correlate Overwatch observations, or verify selected evidence in Citadel.

Example CLI calls:

```sh
./watchtower report '{"kind":"coverage","format":"markdown"}'
./watchtower report '{"kind":"weekly-health","format":"json","redaction":"identifiers"}'
./watchtower report-schedule '{"name":"Monday health","kind":"weekly-health","cadence":"weekly","weekday":1,"hour":8}'
./watchtower report-runs
```

## Storage and backup

Set `WATCHTOWER_DATA` to an absolute path owned by the service user. Default is `.watchtower` beside the launcher. Initialize the directory before starting. The default retained-media quota is 1 GiB and retention is seven days. Media is kept separately from the SQLite index. Consider byte quota, metadata, recent-frame storage, SQLite growth, disk free space and export scratch space when planning capacity. Protected footage survives expiration. A 15-second local maintenance task expires media incrementally and emits observed outages for previously active cameras. Physical file removals are queued after the SQLite commit and retried if storage is unavailable.

Stop the station before running manual `backup create` or the offline storage check. Use the [bounded online workflow](workflows.md#scheduled-backup) for scheduled small-station backups. Watchtower locks the data directory so either operation will refuse an active station, even if it is listening on another port. Use absolute paths with an existing parent and a new destination. These commands copy validated state into a private directory before publishing it.

```sh
./watchtower storage-check
./watchtower backup create /Volumes/Protected/watchtower-2026-11-30
./watchtower backup verify /Volumes/Protected/watchtower-2026-11-30
./watchtower backup restore /Volumes/Protected/watchtower-2026-11-30 /absolute/restored-station
WATCHTOWER_DATA=/absolute/restored-station ./watchtower storage-check
```

The storage check validates SQLite and compares database entries with the recording volume. Reports count verified, missing, changed, unindexed, unexpected and pending-purge entries. The check keeps the underlying data in place. Playback withholds bytes that fail their stored checksum. A backup excludes staging uploads, live-only buffer frames, pending deletions, unindexed files, pairing tickets and viewer grants. Verification fails on a missing or changed indexed recording. Restore creates a new empty spool and preserves camera settings, properties, evidence, and normalized retained recordings.

Backups contain the administrator token, paired-device credential digests and the station TLS private key, when present. Use an encrypted, access-controlled volume. The station accepts paired devices as of the snapshot. Review any subsequent revocations and rotate credentials as appropriate before re-enabling the LAN listener. Verify a backup before retiring original data. Checksums detect corruption against the manifest; traceability to a trusted archive requires protected storage and custody of the manifest. A hard interruption during export may leave a private `.watchtower-stage-*` directory alongside the destination.

Use a local volume that preserves POSIX ownership and permissions, locks, and directory rename semantics. The backup and restore workflow has been exercised on local macOS storage. External drive, network filesystem, and long-running recovery behavior remain unverified. For upgrades, retain a verified pre-upgrade copy for rollback.


## Compatibility

| Source or platform | Evidence |
| --- | --- |
| Intel macOS | Kujo core, TLS gateway, Chrome Command, FFmpeg file capture and Apple Vision empty-frame probe tested on this host. |
| Android | APK built and signing verified. Physical model, performance, sensor orientation, reconnect and offline proof await an authorized handset. |
| Local MP4 fixture | Verified through FFmpeg ingest, authenticated device protocol, historical playback and H.264 derivative export. |
| HTTP JPEG snapshots | Adapter accepts explicit private-IP HTTP(S) URLs without redirects. Hardware verification pending. |
| MJPEG and RTSP | Adapters supplied for operator-authorized private endpoints without embedded credentials. Hardware and authentication variants remain unverified. |
| USB or built-in camera | AVFoundation on macOS and V4L2 on Linux adapters supplied. Actual webcam verification pending. |
| Linux | Intended for Kujo core and native adapters. Full platform run pending. |
| Windows and iOS | No supported station or camera app in this build. |
| ONVIF, WebRTC, managed Relay | Integration work remains open. |

## Troubleshooting and remote access

Use `./watchtower doctor` to check the local service. With Android, compare the saved server address and pin with the workstation, check the camera's pending/disabled state, choose a smaller JPEG size if needed, and verify that the selected Wi-Fi allows clients to talk to one another. After a TLS identity change use a fresh ticket. Keep the management port bound to loopback. Use a deliberately configured private network or an authenticated operator-managed tunnel for remote use. There is no bundled viewer relay or automatic router configuration.

To uninstall, stop Watchtower and remove its checkout from your software installation. Preserve or remove its confidential state directory separately under your own retention requirements. On Android, uninstall Watchtower Camera to remove its local encrypted pairing data. Revoke its device credential in Command when retiring the phone.
