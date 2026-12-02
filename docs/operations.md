# Watchtower operations

## Capture and playback

Android uses visible, foreground Camera2 preview, hardware-advertised JPEG sizes, a 2 or 4 fps target, front or rear selection and device health headers. The effective frame rate depends on Camera2 still capture, network latency, and server workload. Capture stops when the activity leaves the foreground. Audio and disconnected buffering are absent. The app uses a bounded in-flight frame and retries on a live session after a transient network error.

Choose camera, JPEG quality, frame-rate target and stream rotation before starting. Continuous autofocus, fixed focus at infinity and exposure compensation depend on Camera2 capabilities for the selected lens. The lighting menu offers automatic exposure, a torch, or low-light boost. The torch requires a flash unit. Low-light boost requires Android 15 and an advertised Camera2 mode. The camera can fall back to automatic exposure when its active session cannot support boost. Stream rotation adds a quarter-turn offset to the uploaded image without changing the local preview. [Android Camera2 capture controls](https://developer.android.com/reference/android/hardware/camera2/CaptureRequest)

The foreground capture screen shows the paired camera and server, battery, charging and thermal status when available, the selected JPEG dimensions and frame-rate target, and the last upload acknowledgment latency with the recent acknowledged frame rate. **Dim display** adjusts only this window. Stopping, leaving the activity or closing the preview restores the prior brightness and ends capture.

If Watchtower is temporarily unavailable when you tap **Start camera**, the capture screen shows that the camera is off and retries the pairing check with a delay of one to eight seconds. The phone opens the camera after the station confirms active enrollment. Rejected enrollment and TLS failures stop startup. **Stop camera** or leaving the foreground cancels pending retries.

Watchtower uses individual timestamped JPEG frames as its first transport and recording format. The browser requests the latest frame only while it is fresh. Recording modes are Off, Continuous, Motion, Object, Scheduled, Manual and Event only. Off discards old live-view frames. Motion and Object can promote the prior three seconds when available and retain a short tail. Scheduled endpoints are whole UTC hours and can wrap midnight.

Choose **Manual** in camera settings. Then choose 1 to 60 minutes on the camera card and select **Start recording**. **Stop recording** closes the window early. A repeated start keeps the current deadline. A recording pause takes precedence. A station restart, credential rotation, camera disablement or mode change cancels the window. Backups keep the configured mode and clear open windows.

**Event only** stores the individual JPEG associated with an emitted motion observation, object observation or object presence transition in a recording-enabled zone. Quiet frames, motion between observation notices, and frames before or after the event stay in the temporary live buffer unless they have their own qualifying event. The detector and zone settings continue to apply.

Timeline plays one camera at a time, at the measured receive cadence, stepping through an indexed display window of up to 251 frames. Playback stops at gaps longer than five seconds. Use a chosen UTC epoch-millisecond range with `./watchtower clip CAMERA FROM TO /absolute/file.mp4` to render up to 250 contiguous retained frames. The export is a 640 × 480 H.264 derivative. A digest-verified normalized frame plus JSON manifest can be copied with `./watchtower export FRAME /absolute/protected/directory`. Put exported material in storage that meets the camera owner's privacy policy.

A local administrator can package one to four selected retained recordings with `./watchtower evidence-bundle create /absolute/review.json FRAME [FRAME...] --confirm`. The private bundle includes each normalized JPEG, its evidence manifest, the available capture settings, linked event references and previous prepared-export receipts. The command reads from the running station and publishes only to a new file.

Keep the printed `file_sha256` in a trusted record. On another machine with the Watchtower CLI and Kujo, run `./watchtower evidence-bundle verify /absolute/review.json --sha256 SHA256` to check the complete file against that record and verify every JPEG. Omitting `--sha256` checks internal consistency only. Use `./watchtower evidence-bundle extract /absolute/review.json FRAME /absolute/frame.jpg --sha256 SHA256` to verify the bundle and extract one original normalized JPEG into a new private file. Both operations work offline without an administrator credential. The checksum checks file integrity. Camera coverage and timestamp accuracy require independent evidence.

Use `./watchtower evidence-bundle replay /absolute/review.json FRAME --sha256 SHA256` to reproduce the retained frame's motion decision from its capture-time inputs. The output uses the active zone thresholds, counts from cells that passed the privacy and geometry filters, and the prior duration and cooldown state. It produces zone measurements, confirmed zones and the motion-event details the reducer would emit. Replay runs offline and writes no station events. Older captures and frames without a motion comparison report why replay is unavailable. This replay starts from the saved aggregate measurements. It leaves JPEG processing, object inference, exposure alert history and subsequent retention decisions outside its scope.

From Timeline, a local administrator or export viewer can stop at a frame and choose **Set clip start**, move forward and choose **Set clip end**, then select **Download MP4 clip**. A clip covers both selected frames and the retained frames between them. The station verifies every source JPEG, rejects gaps longer than five seconds, and records the derivative checksum in the local audit history. FFmpeg with H.264 encoding is required. The local browser accepts 2 to 250 frames spanning up to 60 seconds. Relay leaves export controls hidden.

Set **From** and **To** to review a date range. **To** is exclusive. Administrators can enter a label beneath the displayed frame and select **Save bookmark**. Open the frame from **Bookmarks**, or save the same frame with a new label to rename it. A bookmark preserves the recording time after expiration or deletion and shows when footage is unavailable. Use **Protect frame** separately to keep footage through automatic retention. Backups include private bookmark labels.

Use **Zoom in** or **Zoom out** to change the visible time window around the displayed frame. **Reset zoom** restores the selected date range. The marks represent indexed images at their station receipt times. Open **Timeline events** to review observations in the same camera and time window. Filter by observation type or exact zone name. **Open event recording** opens the linked JPEG at its receipt time, including when it predates the event. Events whose footage has expired stay visible with a separate availability label.

Use **Older recording frames** or **Older events** to move through results without changing the selected filters. **Newer recording frames** and **Newer events** return to the preceding page. Opening a cited frame or segment has a **Return to recording results** action.

Administrators also see alert history and inferred elevated motion in **Timeline events**. Both use the selected camera, time and zone. The observation type picker applies to observations. Alert history is ordered by opening time and shows the latest state of each incident. Historical findings display the saved comparison for each closed UTC hour that overlaps the selection. The current hour can show a provisional comparison. Open a supporting recording when available. A finding can remain visible after its supporting JPEG has expired.

Use **Recording segments** in Timeline to see recording windows for the selected camera and date range. Each window lists its available frame count and the first and last station receipt times. Open a window to step through its available JPEGs. Playback stops at gaps longer than five seconds. Set the duration per camera under **Configure recording and regions**. The default is 30 seconds and allowed values are 5 to 30 seconds. Changing the duration starts a new window and preserves earlier frame assignments. Individual JPEGs remain independently verifiable and playable if capture stops partway through a window.

Run `./watchtower segments CAMERA [FROM TO]` to get the UTC epoch-millisecond start and duration. Run `./watchtower segment-clip CAMERA START SECONDS /absolute/file.mp4` to export the exact segment as an H.264 MP4 derivative. Export requires two or more verified frames in one contiguous run. For a disrupted window, select the date range on either side of the gap using `./watchtower clip`.

On Linux with Landlock ABI 4 or later, set `WATCHTOWER_CLIP_SANDBOX=required` in the shell that runs clip or exchange clip exports. The FFmpeg process can read staged frames and system libraries, write only the preallocated clip file, and cannot bind or connect TCP sockets. Use a native FFmpeg binary with libraries installed in standard system paths. The export fails if the policy cannot be applied. Leave the variable unset for the default export path on macOS or Linux without Landlock. [Linux Landlock documentation](https://docs.kernel.org/userspace-api/landlock.html)

Set `WATCHTOWER_SOURCE_SANDBOX=required` in the Linux source or probe launcher environment to require the FFmpeg policy for file, RTSP/RTSPS and Video4Linux decoding. The file and Video4Linux profiles allow the selected media file or character device and deny TCP connections. The RTSP profile allows outbound TCP on Watchtower's ephemeral decoder relay port. Watchtower hands FFmpeg a loopback URL over stdin while the native adapter manages the camera connection and credentials. Landlock checks the port independently of the destination address. The source stops if the required policy fails to load. Snapshot and HTTP MJPEG adapters use the native HTTP path.

## Administrator access

The administrator credential is held in the station’s private `admin.token` file. The local station owner can stop Watchtower, run `./watchtower rotate-admin --confirm`, and start the station again. Use `./watchtower token` in a private terminal to unlock Command with the replacement. The rotation command reports success without printing the token. Rotation also recovers a missing or malformed credential for an existing station. The prior administrator bearer fails after the restart.

If the credential file grants group or other access, correct its mode to `0600` before rotating. Use the existing viewer and camera controls when you need to revoke those credentials. Rotate administrator access on a restored station before starting it if the snapshot’s token has been retired.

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

Use [Perimeter](perimeter.md) to configure camera-image regions, tune motion sampling, set UTC windows, and apply privacy masking before persistence. Use [Cartographer](cartographer.md) to draw layouts, place registered cameras, and link map zones to observed motion.

## Optional local object detection

See [Local object detectors](detectors.md) for the built-in macOS adapter, offline installation of compatible Core ML detectors, confidence and interval configuration, and hardware and inference diagnostics.

The station processes frames inline by default. Set `WATCHTOWER_FRAME_WORKERS` to an integer from 1 to 4 before starting the station to normalize LAN frames in the gateway and run scheduled Vision samples in dedicated slots. Regular JPEG normalization uses the existing gateway admission bound. A frame due for Vision receives HTTP 429 when all Vision slots are in use. The camera can retry with a fresh frame. Use 0 to select inline processing.

**Storage & diagnostics** shows the first recorded cause of each write interruption grouped by category over the last 24 hours. An unavailable volume, exhausted filesystem space, and the station media quota have separate categories.

The activity briefing reports observed motion and object event counts. In Intelligence, open **Motion baselines** and choose a camera or configured zone. Each scope defaults to comparison against the same UTC hour. Use a confirmed reset to choose the same weekday and UTC hour instead. The CLI exposes the same controls through `./watchtower motion-baselines CAMERA` and `./watchtower motion-baseline JSON`.

A comparable hour needs 120 frames with valid motion measurements. A reference matures with seven comparable observations. While adapting, it keeps at most 28 ordinary observations per time slot. Established elevations are flagged and excluded from the reference; the reference remains available even when old hourly summaries expire. Freezing pauses learning and continues comparison. Resuming or resetting starts learning at the next full UTC hour. Geometry and privacy changes clear the affected camera and zone observations. Fully excluded zones and periods without valid motion samples add no observations.

Choose a representative initial observation period. The reference uses an initial median to filter strong outliers once it has seven candidates. The matching hour can still have different coverage, lighting or activity. Inspect a finding's supporting recording in Command to verify its digest and review the cited observations.


## Alerts and notifications

In **Alerts**, open **Alert policies and maintenance** to create a notification rule. Choose the observation, optional camera, severity, cooldown, and daily UTC window. For zone and object observations, the optional selector matches an exact zone name or class label. Storage rules can optionally match `quota` or `write`. The start hour is inclusive. The end hour is exclusive. A start later than the end wraps past midnight. Use start 0 and end 24 for all day.

Related observations share an incident for a rule, camera, and category or zone. Command displays unread incidents and the latest eligible notice. More observations update the grouped incident count during cooldown. Acknowledgment clears its unread notice. Resolution or false-positive feedback closes the incident and applies the rule's cooldown before an identical observation can reopen it. Camera recovery, healthy telemetry, available quota, or successful writes can resolve the corresponding incident automatically. Disable a rule to close its active incidents while retaining their history.

A maintenance window suppresses new notices at the station or for the selected camera. A daily summary can run in an assigned UTC window and contains counts for the preceding UTC day. Summary state survives restart, with at most one summary per rule per UTC day. Resolved incidents are retained for 90 days. Motion, configured zone activity, objects, camera outage, write failure, quota, battery, thermal, and elevated-activity findings use on-station observations. Package alert routing requires an observed package or parcel class. The built-in Vision adapter emits person and animal classes. A package-capable detector and physical handset telemetry remain open. Notices contain labels and counts. Footage stays behind its existing access boundaries.

On a supported desktop browser, select **Enable desktop alerts** in **Alerts** and grant the browser permission. During that signed-in Command session, the tab checks for new notices about every ten seconds. A desktop alert gives a generic prompt to open Command. Camera names, rule labels, and footage stay in Command. Disable desktop alerts in **Alerts** or sign out to stop them. Browser notification permission and OS notification settings still apply. [Browser notification permissions](https://developer.mozilla.org/en-US/docs/Web/API/Notifications_API)

To forward new unread notices to an approved receiver on the station host, run the optional local webhook process while Watchtower is running.

```sh
./watchtower alert-webhook http://127.0.0.1:8785/alerts --confirm
```

Use a literal loopback address and a port separate from Command. The receiver gets a generic JSON message and an opaque `Idempotency-Key` header. Deduplicate retries using that key. The forwarder retries temporary failures while the notice remains active and unread, and stops on permanent refusal. It starts at the current station time and keeps its cursor in memory for the lifetime of the process. Stop it with Ctrl+C.

## Reports and review briefs

Open **Reports** as an administrator. Choose a report, camera scope, and date range. The default is the latest 24 hours, or seven days for Camera Health. A manual report can cover up to 31 days. The available reports cover daily property activity, camera health, coverage, storage, motion, object detections, zones, infrastructure incidents, evidence verification, and camera performance.

Use `./watchtower evidence-bundle create-report /absolute/report-bundle.json REPORT_JSON [FRAME...] --confirm` to package a private report with up to four explicitly selected retained JPEGs. Pass the same `kind`, `camera_id`, `from` and `to` fields as a manual report, or pass `{"run_id":"ID"}` to use a completed scheduled report. With no frame arguments, the bundle contains the report alone. Each selected frame must belong to the report's camera scope and receipt-time range. The end of the report range is exclusive.

After obtaining the bundle checksum through a trusted channel, run `./watchtower evidence-bundle extract-report /absolute/report-bundle.json /absolute/report.json --sha256 SHA256` to verify the entire bundle and write its report to a new private JSON file. The existing offline **verify**, **extract** and **replay** commands support both the report bundle and the original JPEG-only bundle.

The Camera Performance Report includes station-accepted JPEG volume, accepted frame and payload rates, mean station processing time, and the count, mean and maximum of camera-reported upload acknowledgments. Rates use complete UTC hours with accepted frames. Acknowledgment samples cover successful requests and include transfer and station handling. Identifier-redacted reports retain the camera alias and accepted counts and omit the new payload, rate and timing detail for compatibility with peer exchange. The Weekly Camera Health Assessment includes the most recent complete hour with battery, thermal or charging readings for each selected camera.

Each report states the date range, observation sources, limits and recommendations. A retained recording interval describes the gap between two indexed frames. Event-driven recording and retention can account for intervals with no retained footage. The evidence report verifies up to 50 media files per request with protected recordings first. Use a narrower period to verify a larger archive in parts.

Export as JSON, Markdown, CSV or printable HTML. Open the HTML file in a browser to print or save a PDF. **Redact identifiers** replaces camera IDs and names with report-local aliases and withholds zone names, evidence references and digests. Timing and aggregate data remain private. The PackWrite brief is a bounded, redacted Markdown export for planning a local follow-up investigation. Generating it is a local operation.

To save a PDF from the CLI, provide the absolute path to an installed Chromium or Chrome executable and a new absolute PDF path. Choose `report` for a manual report or `run` with a completed scheduled report ID.

```sh
./watchtower report-pdf /absolute/chromium /absolute/storage-review.pdf report '{"kind":"storage"}'
./watchtower report-pdf /absolute/chromium /absolute/nightly-review.pdf run '{"id":"0123456789012345678901"}'
```

CLI PDFs redact identifiers by default. Set `"redaction":"none"` only for an authorized report that needs names or evidence references. Watchtower retrieves the report over loopback and renders a private local HTML file in a temporary browser profile. The PDF uses owner-only permissions and an existing file is preserved. Chromium is optional for station operation. [Chromium headless printing](https://developer.chrome.com/docs/automation-and-testing/headless-cli)

Use an installed PackWrite executable to generate a private review pack from the station. Choose an explicit registered camera ID or set `camera_id` to `null` to approve the whole property. The command always uses the bounded, identifier-redacted brief, even if the JSON specifies another format. Select a new destination in an existing private parent directory.

```sh
./watchtower report-pack /absolute/packwrite/bin/packwrite /absolute/new-review \
  '{"kind":"coverage","camera_id":"0123456789012345678901"}' --confirm
```

The command runs PackWrite's local validator before publishing the directory. It reads neither your PackWrite provider configuration nor model credentials. Open `agent/MASTER.md` to start the review. Keep the generated report and review notes private. You can revalidate the completed directory by running `packwrite validate --config packwrite.toml` from inside it.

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

Set `WATCHTOWER_DATA` to an absolute path owned by the service user. Default is `.watchtower` beside the launcher. Initialize the directory before starting. The default retained-media quota is 1 GiB and retention is seven days. Media is kept separately from the SQLite index. Consider byte quota, metadata, recent-frame storage, SQLite growth, disk free space and export scratch space when planning capacity. Protected footage survives expiration. A 15-second local maintenance task expires media incrementally and emits observed outages for previously active cameras. Retention commits index changes and queues file removals in the same SQLite transaction. Maintenance removes files in batches of up to 256 and keeps entries queued until unlink succeeds or the original media directory confirms the file is absent.

In **Cameras**, open **Configure recording and regions** to set an individual camera's retention from 1 to 8,760 hours. A blank field inherits the station setting. The age limit applies to existing and future recordings at the next retention pass, including recordings from a camera that is later disabled or revoked. The shared storage quota can shorten the available history when space runs low. Protected footage is exempt from automatic age and quota removal.

In **Events**, open **Recording retention** on an event with retained footage to set the age limit for its linked frame. A blank field clears the event policy. When multiple events link to the same frame, the longest explicit event policy applies. With no explicit event policy, the camera or station setting determines expiry. Age is measured from the frame's receipt, so reducing a limit can make the recording eligible at the next retention pass. The shared quota and evidence protection apply to event-linked footage.

Administrators can select a recording in **Timeline**, choose **Delete displayed frame**, and confirm the timestamp. A protected frame requires a separate **Unprotect frame** confirmation first. From the station CLI, run `./watchtower delete-recording FRAME --confirm`. Successful deletion removes that frame from playback immediately. If file removal is queued, the station retries during maintenance. Existing backups and exports retain their copies.

Stop the station before running manual `backup create` or the offline storage check. Use the [bounded online workflow](workflows.md#scheduled-backup) for scheduled small-station backups. Watchtower locks the data directory so either operation will refuse an active station, even if it is listening on another port. Use absolute paths with an existing parent and a new destination. These commands copy validated state into a private directory before publishing it.

```sh
./watchtower storage-check
./watchtower backup create /Volumes/Protected/watchtower-2026-11-30
./watchtower backup verify /Volumes/Protected/watchtower-2026-11-30
./watchtower backup restore /Volumes/Protected/watchtower-2026-11-30 /absolute/restored-station
WATCHTOWER_DATA=/absolute/restored-station ./watchtower storage-check
```

The storage check validates SQLite and compares database entries with the recording volume. Reports count verified, missing, changed, unindexed, interrupted-write, unexpected and pending-purge entries. The check keeps the underlying data in place. Playback withholds bytes that fail their stored checksum. A backup excludes staging uploads, live-only buffer frames, pending deletions, unindexed files, pairing tickets and viewer grants. Verification fails on a missing or changed indexed recording. Restore creates a new empty spool and preserves camera settings, properties, evidence, and normalized retained recordings.

Backups, verification, restore, and offline storage checks read media through the directory they opened at the start of the scan. If the recording directory or its binding changes during the scan, the operation returns an error. Reconnect the intended volume before retrying.

Backup creation clears temporary camera state, including live frame pointers, health samples, and recent upload receipts. Verification and restore reject archives that retain those fields where the backup schema includes them.

If `storage-check` finds unindexed JPEGs or interrupted writes, stop the station and run `./watchtower storage-reconcile --confirm`. It moves up to 256 recognized mode-0600 regular files of up to 1 MiB each into a new mode-0700 batch under `media/.watchtower-recovery/` on the same volume. The JSON receipt lists the original filenames, their batch and the unresolved count. The command exits with an error while discrepancies remain. Repeat for additional batches and run `storage-check` again.

Recovery batches preserve the original bytes for authorized review. They can contain partial data or frames with no verified camera or timestamp. Indexed files and pending retention removals are left in place. For a missing or changed indexed recording, run `./watchtower storage-repair /absolute/trusted-backup FRAME --confirm` with the station stopped. The command verifies the archive and requires the JPEG size and SHA-256 to match the current station index. It restores that file while preserving the database. A changed private file moves into a recovery batch first. If publication fails after that move, the preserved copy remains in the batch and repair can be retried. Use a full restore into a separate directory if you need to recover the station database. The reconciliation command leaves unknown entries in place for review. Keep recovery batches under the same data-handling policy as other private recordings. Portable backups exclude the batches.

The station migrates pre-index databases on startup and computes the existing frame-byte total once. Schema 15 adds optional camera retention, schema 16 adds event recording retention, schema 17 adds private Timeline bookmarks, schema 18 adds manual recording windows, schema 19 adds recorded-byte measurement, schema 20 adds segment boundaries, schema 21 adds capture provenance, and schema 22 adds hourly charging and upload acknowledgment telemetry. Earlier frames use 30-second UTC windows and retain their existing evidence without reconstructed capture settings. Existing cameras inherit the station retention policy and existing events inherit the camera policy after upgrade. Storage validation checks byte totals, retention links, bookmark references, recording windows, recording meter data and capture configuration checksums. Backup pruning removes transient frames and unreferenced capture configurations. Use a verified pre-upgrade backup with the earlier checkout for rollback.

Backups contain the administrator token, paired-device credential digests and the station TLS private key, when present. Use an encrypted, access-controlled volume. The station accepts paired devices as of the snapshot. Review any subsequent revocations and rotate credentials as appropriate before re-enabling the LAN listener. Verify a backup before retiring original data. Checksums detect corruption against the manifest; traceability to a trusted archive requires protected storage and custody of the manifest. A hard interruption during export may leave a private `.watchtower-stage-*` directory alongside the destination.

`./watchtower doctor` and Storage & diagnostics report used, total and writer-available bytes from the recording filesystem, including mount read-only status. These counters describe the volume, including other applications’ usage. The media quota tracks indexed recordings. The diagnostic view also shows average Kujo station CPU since startup as a percentage of one logical core, and peak resident memory for that process.

**Recording storage forecast** projects daily stored JPEG bytes from up to 24 hours of complete measured minutes. The station starts measuring after upgrade and needs five complete minutes and some recorded bytes before it can show a rate. Each retained JPEG counts once, including footage promoted from the pre-event buffer. Expiration and deletion leave past measurements intact. Pauses and outages reduce the measured rate. Use the dates shown to judge whether the sample reflects the expected workload.

The forecast shows how long the unused media quota and writable filesystem space would last if that workload continued and no space were reclaimed. The quota calculation includes the current live buffer. Filesystem headroom includes space used by other applications and is available for a writable volume with capacity telemetry. The estimate covers JPEG bytes. Leave separate space for database growth, clip exports and backups.

Storage & diagnostics also shows active LAN requests, capacity, busy responses and transport errors to the station. When enabled, native Vision workers show their own slot usage, busy responses and sample outcomes. A breakdown appears when a Vision sample fails. Active counts are snapshots. Busy and outcome counters accumulate for the life of the gateway. Ingress and native Vision use bounded slots with immediate backpressure.

Use **Download diagnostic receipt** in Storage & diagnostics or run `./watchtower diagnostic-receipt` to save an administrative support snapshot. It contains aggregate process and gateway counters, volume availability, whole-percent free space, pending removals and suggested checks for detected conditions. It excludes camera identities, media, credentials, host paths, network addresses and configuration.

The optional LAN gateway exposes its health counters to the station through a private local socket. The launcher first tries an absolute `TMPDIR` that fits the Unix socket path limit and falls back to `/tmp`. If neither location can hold the socket, camera ingress remains available and gateway counters are unavailable.

### Dedicated media volume

Keep the station data directory on permanent local storage. To dedicate a second volume to recordings, stop Watchtower and mount the intended volume directly at `$WATCHTOWER_DATA/media`. Use an owner-accessible local filesystem that supports mode 0700 directories, mode 0600 files, hard links, and file and directory synchronization. Preserve any existing indexed files when moving to the volume.

Run `./watchtower storage-bind --confirm` with that volume mounted. On a new station the volume must be empty. On an existing station binding checks the recording index and file digests first. Starting the station with its bound volume detached keeps Command and the SQLite index available. Capture returns HTTP 507 and retained playback returns HTTP 503 while the bound volume is unavailable. Reconnect the original volume to resume capture and deferred retention. Failed capture does not advance the camera sequence. The Storage & diagnostics view reports a missing or mismatched volume.

Binding stays local to the station and its recording volume. To replace a bound volume, stop Watchtower, make a verified backup, and copy the media directory including its hidden identity file. Mount the copy at the same path and run `storage-check` before starting. Backups and restored stations are portable. Run `storage-bind --confirm` again on a restored station only if it needs a dedicated volume. Use a verified pre-upgrade backup for rollback.


## Compatibility

| Source or platform | Evidence |
| --- | --- |
| Intel macOS | Kujo core, TLS gateway, Chrome Command, FFmpeg file capture and Apple Vision empty-frame probe tested on this host. |
| Apple Silicon macOS | The development bundle contains an ARM64 Mach-O adapter that passed architecture and local signature checks. Station runtime on physical Apple Silicon awaits testing. |
| Android | APK built and signing verified. Physical model, performance, sensor orientation, reconnect and offline proof await an authorized handset. |
| Local MP4 fixture | Verified through FFmpeg ingest, authenticated device protocol, historical playback and H.264 derivative export. |
| HTTP JPEG snapshots | Adapter accepts explicit private-IP HTTP(S) URLs without redirects. Hardware verification pending. |
| MJPEG and RTSP | Authorized private endpoints use separate credential files. Loopback fixtures passed HTTPS MJPEG and anonymous and Digest RTSP video. Physical cameras and broader codec compatibility await testing. |
| USB or built-in camera | AVFoundation on macOS and V4L2 on Linux adapters supplied. Actual webcam verification pending. |
| Linux | Ubuntu 24.04 x86-64 passed core source acceptance in an isolated container. The ARM64 native adapter and Kujo runtime passed the same core fixture under QEMU user-mode emulation. Physical V4L2, physical media, and physical ARM64 systems await testing. [Linux verification](linux-source-verification.md) |
| Windows and iOS | No supported station or camera app in this build. |
| ONVIF, WebRTC, remote viewing | Read-only ONVIF Media v1 and Media2 and private Relay passed local fixtures. See the device and transport guides for physical verification limits. WebRTC remains open. |

## Troubleshooting and remote access

Use `./watchtower doctor` to check the local service. With Android, compare the saved server address and pin with the workstation, check the camera's pending/disabled state, choose a smaller JPEG size if needed, and verify that the selected Wi-Fi allows clients to talk to one another. After a TLS identity change use a fresh ticket. When the camera loses an upload response, it checks the latest device receipt once before reporting a retry. The capture screen reports a recovered recording confirmation separately from the timing of normal acknowledgments. Keep the management port bound to loopback. Use the optional [Relay](relay.md) on an approved private network or operator-managed tunnel for remote viewing.

To uninstall, stop Watchtower and remove its checkout from your software installation. Preserve or remove its confidential state directory separately under your own retention requirements. On Android, uninstall Watchtower Camera to remove its local encrypted pairing data. Revoke its device credential in Command when retiring the phone.
