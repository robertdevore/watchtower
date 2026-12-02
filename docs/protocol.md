# Watchtower v1 contracts

## Station and interfaces

`watchtower` is the local launcher. Kujo owns HTTP routes, input validation, the camera registry, SQLite transactions, enrollment, motion and event logic, storage decisions, evidence SHA-256, reporting and the CLI. Go provides TLS, JPEG decode/re-encode and native process adapters. Android uses Camera2 with TLS and OS-keystore encryption. FFmpeg handles source demuxing, target conversion and MP4 derivatives. Swift bridges the optional installed Apple Vision runtime.

Management requests carry the installation's administrator bearer credential and target the exact loopback host and port printed by `./watchtower dashboard`. A JSON POST sends `Content-Type: application/json`. Browser credentials remain in memory. Error responses ordinarily contain an `error` string; gateway and Kujo HTTP framing errors can return plain text.

| Operation | Path |
| --- | --- |
| Readiness | GET `/v1/health` |
| Enrollment ticket | POST `/v1/pairing` |
| Single-use enrollment QR image | POST `/v1/pairing/qr` |
| Availability and enrollment history | GET `/v1/pairing` |
| Camera list and configuration | GET and POST `/v1/cameras` |
| One camera's administrator configuration and state | GET `/v1/cameras/inspect?id=ID` |
| Current JPEG | GET `/v1/live?camera=ID` |
| Recording metadata | GET `/v1/recordings?camera=ID&since=MS&before=MS` |
| One retained recording's metadata | GET `/v1/recordings/inspect?id=ID` |
| Exact normalized JPEG | GET `/v1/recordings/frame?id=ID` |
| Confirmed removal of a retained frame | POST `/v1/recordings/delete` |
| Private Timeline bookmarks | GET and POST `/v1/recordings/bookmarks` |
| Private Timeline alert and finding history | GET `/v1/recordings/context` |
| Observations and alert acknowledgement | GET `/v1/events?since=MS&before=MS`, POST `/v1/events/ack` |
| One observation | GET `/v1/events/inspect?id=ID` |
| Frame verification and protection | GET `/v1/evidence?id=ID`, POST `/v1/evidence` |
| Properties | GET and POST `/v1/properties` |
| Activity briefing | GET `/v1/intelligence?since=MS` |
| Diagnostics, storage and automation | GET `/v1/diagnostics`, POST `/v1/storage`, POST `/v1/maintenance` |
| Authorized Analyst questions | POST `/v1/analyst` |
| Available modules and current state | GET `/v1/modules` |

Use `GET /v1/capabilities` with an existing bearer credential to discover the methods and paths available to that role on the local station or through Relay. The `watchtower.api-capabilities/v1` response contains the API version, role, transport and operations. Each operation has `method` and `path`. Continue to send the bearer with each request. Routes still check camera grants, input and current resource state. Local review and export roles and local administrators also receive the optional configured loopback event-stream listener. Other callers receive a null `event_stream`. The camera TLS gateway uses the separate device routes below.

Run `./watchtower capabilities` to inspect the local administrator's operations.

Administrator-only GET `/v1/pairing` returns `watchtower.pairing-status/v1`. It reports the count of unexpired tickets and when the next expires, cameras awaiting approval, and up to 50 retained activity entries ordered by descending audit ID. Activity includes ticket creation, device claim, approval, rotation, and revocation. Use the returned `next_before` as the exclusive `before` ID for older entries. The status contains neither ticket values nor credential material. The same status is available through `./watchtower pair-status [BEFORE_ID]`. The camera gateway and Relay exclude this route.

Live quality defaults to `full`. The optional `quality=compact` returns a JPEG within 320 × 240 pixels with the source aspect ratio preserved. A source already within those bounds is returned byte for byte. Both variants identify the source frame with `X-Watchtower-Frame`, report the selected variant in `X-Watchtower-Live-Quality`, and include the remaining freshness budget in `X-Watchtower-Live-Remaining-Ms`. The station verifies the retained or temporary source JPEG digest before preparing a compact preview. The same camera grants and freshness limits apply through Relay.

Times are Unix epoch milliseconds. `since` is inclusive and `before` exclusive. Flat recording lists and event lists return up to 251 frames or 250 events respectively, newest first with ascending IDs at equal timestamps. When `has_more` is true, pass `next_cursor` as `cursor` on the same endpoint with the same filters. The cursor is a timestamp and ID boundary, so equal timestamps and deletion of the boundary row do not cause skipped results. Malformed cursors return HTTP 400. Camera POST uses `{id, action}` with approve, disable, enable, revoke or rotate, or setting fields such as name, group, mode, masks and zones. Rotation returns a new device credential to the one administrator request and invalidates the previous credential. The Android app currently supports replacement pairing through its enrollment screen. Evidence protection uses `{id, protected: 1}` or `0`. Acknowledgement uses `{id}`.

For camera configuration, `retention_hours` accepts an integer from 1 to 8,760, or `null` to inherit the station setting. Omitting it preserves the camera's existing policy. The full administrator camera list returns the stored override. The byte quota and protected-recording behavior apply across all cameras.

Run `./watchtower camera-inspect ID` or use the administrator inspection route to read one pending, active or disabled camera. The `camera` object uses the fields from the full administrator camera list. A malformed, unknown or revoked ID returns HTTP 404. The response excludes credentials and is available only on the loopback administrator interface.

GET `/v1/events` accepts optional `camera`, `kind`, `zone`, `since` and exclusive `before` filters. `kind` is the exact event identifier, such as `motion` or `camera_stale`. `zone` matches the exact observation zone, including a zone in an object observation. The station applies camera grants and filters before the 250-result limit and reports `has_more` when further matches exist. `recording_received_at` is the station receipt timestamp for the linked retained JPEG, or null when it is unavailable.

Use the inspect routes to retrieve a known recording or event ID without paging. They return a single `recording` or `event` object with the same fields as its list entry. The local administrator and camera-scoped review and export viewers can inspect records within their grants, including through Relay for viewers. An invalid, missing or out-of-scope ID returns HTTP 404. A viewer receives the same mask and retention redaction as in the lists. Recording metadata comes from the index. Use the JPEG or evidence verification route to check the stored bytes. The local CLI forms are `./watchtower recording ID` and `./watchtower event ID`.

Administrator-only `GET /v1/recordings/context` accepts optional `camera`, exact `zone`, `since` and exclusive `before`. Alerts are placed by `opened_at` and include their current state and most recently linked retained recording. Findings contain a saved baseline comparison for an overlapping UTC hour or a provisional current-hour comparison when the range includes the evaluation time. The station retains closed comparisons for its existing 31-day window. Each list has a 50-result limit with its own `has_more` flag. A recording citation provides both its ID and station receipt timestamp, or nulls when no footage is retained.

Camera configuration accepts integer `segment_seconds` from 5 to 30. It defaults to 30. Changing the value starts a new recording window for subsequent captures. The administrator camera list supplies the setting. GET `/v1/recordings?camera=ID&group=segments&since=MS&before=MS` returns the newest 100 segments intersecting the requested frame range, with `has_more` when earlier entries are available. Each result provides `started_at`, `segment_seconds`, `first_received_at`, `last_received_at`, `frames` and `bytes`. Counts reflect indexed frames inside the requested range. GET `/v1/recordings?camera=ID&segment_start=MS&segment_seconds=N` selects the exact segment, with optional `since` and `before` to trim the result. Access follows the recording viewer grant. Legacy footage appears in 30-second UTC windows.

Recording mode accepts `off`, `continuous`, `motion`, `object`, `scheduled`, `manual` and `event`. To start an active camera configured in manual mode, POST `{"id":"CAMERA_ID","action":"start-recording","duration_minutes":15}` to `/v1/cameras`. The duration must be an integer from 1 to 60. Send `{"id":"CAMERA_ID","action":"stop-recording"}` to close the window. The response and full administrator camera list report `manual_recording_until` as a station epoch-millisecond deadline or null. The same payloads work with `./watchtower camera JSON`. Only administrators can change recording modes and windows.

An administrator can POST `{"id":"EVENT_ID","retention_hours":48}` to `/v1/events/retention` to set the age limit of that event's retained, same-camera frame. Send `null` to clear that event's override. The administrator event list reports the individual override. For a shared frame, the longest explicit override controls age expiry. The fallback follows the camera or station policy.

An administrator can POST `{"id":"FRAME_ID","confirm":true}` to `/v1/recordings/delete` on the station. Protected recordings return HTTP 409. A successful response includes `id`, `deleted` and `media_removal_pending`. The station removes the recording from the index and records an audit entry in one transaction. Maintenance retries queued file removal, including when the recording volume reconnects. Repeating a confirmed request returns its current removal status while the 90-day audit entry is retained.

`GET /v1/evidence?id=ID` verifies the normalized JPEG against its indexed SHA-256 and byte count and returns up to 50 same-camera event references. Administrator responses include `provenance` and `exports`, which are also available from `GET /v1/command/evidence?id=ID`. `provenance` uses `watchtower.capture-provenance/v1` and includes the captured recording, detection and privacy configuration, its SHA-256, and the frame's normalization, clock source and analysis facts. It is null for recordings without a capture receipt. Scoped export viewers receive the verification and event references. Export history lists up to 50 prepared JPEG responses and browser MP4 receipts that cite the frame as an endpoint. It does not establish that the recipient saved the file.

Administrators save or rename a bookmark with `{"id":"FRAME_ID","action":"save","label":"Review entry"}` and remove it with `{"id":"FRAME_ID","action":"remove"}`. Saving requires an indexed recording and a label of 1 to 80 characters. GET accepts `camera`, `since` and `before` and returns up to 100 bookmarks, newest recording first. Results include `frame_id`, `camera_id`, `received_at`, `label` and `footage_available`. A bookmark with `footage_available:0` preserves the camera and receipt time after removal of the recording. Both API methods require local administrator credentials.

### Activity findings

The administrator briefing and Command snapshot return inferred elevated-motion findings for the current UTC hour. A finding keeps the same `id` within its camera, scope and UTC hour. A zone finding uses observed motion only from that zone. The threshold is three times the median, with a minimum of four observations. `confidence: "moderate"` is a qualitative label for this comparison. The operator's alert rule sets its own severity.

A finding cites up to 20 observed motion events, with indexed recordings first. A non-null `recording_id` points to a current same-camera index entry. Verify the medium with the evidence API before relying on its integrity. A finding's `zone` is null for a camera-wide comparison. Finding alerts link to a representative camera or zone event and carry its `finding_id` in the detail.

Administrators inspect the whole-camera and configured-zone policies with `GET /v1/motion-baselines?camera=ID`. Each entry includes the baseline period, freeze state, reference sample count, measured frames and current comparison when coverage is sufficient. Send `POST /v1/motion-baselines` with `camera_id`, `zone` (empty for the whole camera), and `action` set to `freeze`, `adapt` or `reset`. Reset requires `confirm: true` and accepts `period: "hour"` or `"weekday_hour"`. Reset starts collection in the next UTC hour. Fixture and revoked cameras are excluded. These routes are available on the administrator listener.

## Viewer sessions

`GET /v1/session` returns the role, label, expiry and permission booleans for an administrator or viewer bearer. Each viewer token is opaque, random, expiring, and usable only through the local Command and management listener. Its stored representation is a digest. Device credentials remain exclusive to the device endpoints.

An administrator creates a grant with `POST /v1/viewer-sessions`:

```json
{"action":"create","label":"Workshop review","role":"review","hours":8,"cameras":["<camera-id>"]}
```

Roles are `live`, `review`, and `export`. Review adds `GET /v1/recordings`, `GET /v1/recordings/frame`, `GET /v1/events`, and `POST /v1/analyst`. Export adds `GET /v1/evidence`, `GET /v1/export/frame?id=ID`, and `POST /v1/export/clip`. Registry and list responses are scoped to assigned cameras. Direct lookups outside the scope return 404. Missing, expired, replaced, or revoked tokens return 401. Valid viewer tokens with insufficient role for a scoped route return 403. Management routes require administrator credentials.

POST `{"first_frame":"ID","last_frame":"ID"}` to `/v1/export/clip` with a local administrator or scoped export credential. Both endpoints must be retained recordings from the same camera in ascending station receipt order. The range includes both endpoints, spans at most 60 seconds, and accepts 2–250 checksum-verified JPEGs totaling at most 32 MiB. Gaps over five seconds reject the export. The station renders one browser clip at a time and returns 429 while busy. A successful response is a private `video/mp4` attachment of up to 6 MiB with `X-Watchtower-Clip-SHA256` and `X-Watchtower-Clip-Frames`. Station audit history records the derivative checksum and both source frame IDs. The Relay and device gateway leave this route unavailable.

Successful live and historical JPEG responses include `X-Watchtower-Frame` with the identifier of the returned frame. This identifies the frame even when successive JPEGs contain identical bytes.

A successful live JPEG also includes `X-Watchtower-Live-Remaining-Ms`, the remaining part of its four-second station freshness window after reading and verifying the image. Relay forwards this header. Command starts its display deadline at the beginning of the request so response delay consumes part of the advertised interval. Historical responses have no live deadline.

The administrator's `GET /v1/cameras?brief=1` includes `receipt_age_ms` for the latest station receipt, `indexed_frames_5s` for the preceding five seconds on a fresh camera, `recent_motion` as a 0 or 1 four-second observation indicator, and `last_recorded` from the latest indexed frame's retention flag. The age and flag can be null before a frame arrives. Viewer and Relay responses omit these administrator telemetry fields.

`GET /v1/viewer-sessions` lists active grants for administrators without returning token material. The same POST accepts `{"action":"rotate","id":"<session-id>"}` or `{"action":"revoke","id":"<session-id>"}`. Creation and rotation disclose the replacement token only in that response. Exports through the administrator CLI retain their existing local evidence verification behavior.

## Local observation streams

Start the station with `WATCHTOWER_EVENT_STREAM=127.0.0.1:8791 ./watchtower start` to enable the optional supervised loopback listener. Use the existing administrator, review, or export bearer credential in the `Authorization` header. Review and export viewers receive only observations for the selected camera when it is in their grant. The listener serves only the observation stream and accepts no credentials in URLs. Administrator capability discovery uses the `event_stream` field in `GET /v1/modules`.

```sh
curl --no-buffer -H "Authorization: Bearer $WATCHTOWER_TOKEN" \
  "http://127.0.0.1:8791/v1/events/stream?camera=$CAMERA_ID"
```

The Server-Sent Events response emits a `checkpoint` when following live activity and an `observation` as each committed event arrives. Observation IDs and the checkpoint can be sent as `Last-Event-ID` when reconnecting. A cursor identifies a saved event from the selected camera. This orders delivery by database insertion even when a capture carries an earlier timestamp. A pruned cursor returns HTTP 410 on reconnect. Use the event history for review or connect without a cursor to follow new observations. An explicit `after=start` begins with the earliest retained event for that camera.

Each stream closes after one minute, on disconnect, or when the station no longer authorizes the feed. The listener accepts eight concurrent streams, polls the station once per second, and bounds each write. The JSON alternative at `GET /v1/events/feed?camera=ID&after=CURSOR` returns a `watchtower.event-feed/v1` response with up to 32 observations and the next cursor for paging. Omitting `after` returns the current checkpoint. Events carry metadata and recording availability. Footage uses the existing scoped recording endpoints.

## Private Relay API

The optional HTTPS listener admits the configured socket peer and host. It serves the same Command assets and exposes viewer session, camera list, live, recording, event, and Analyst routes with camera-scoped review permissions. The session response includes `transport: "relay"` and `exports: false`. [Relay setup and access boundaries](relay.md)

## Analyst API

Analyst uses recording review permission and current camera grants. It returns scoped observation and recording references from local storage. [Questions, follow-ups, and response details](analyst.md)

When a frame intended for retention fails with `frame_write_failed` or `media_quota_full`, the station records a `recording_write_failure` event even without a notification rule. Retries share the first failure event until a retained write succeeds and records `recording_write_recovered` with the retained frame and failure event ID. Camera Health shows when an observed write failure is awaiting recovery. Camera input staleness has its own event history.

A `frame_write_failed` response can include `write_category` with a bounded value such as `volume_unavailable`, `space_exhausted`, `read_only`, or `unclassified`. The station records this category with recording and storage incident details. Administrator diagnostics count recorded incidents by category for the last 24 hours. Consecutive retries remain part of one recording incident. Paths and raw error text stay out of these fields.

The shareable diagnostic receipt recommends `review_recording_volume_headroom` after a recorded space-exhaustion incident in the last 24 hours, even if space is available when the receipt is generated. If the volume currently has zero available bytes, the receipt recommends `free_space_on_recording_volume`.

## Alert API

Administrator access is required. `GET /v1/alerts?state=active|resolved|all` returns up to 100 incidents, newest first. `GET /v1/alerts/count` returns unread count and latest notice metadata. To change an active incident, POST `{"id":"...","action":"acknowledge"}`, `resolve`, or `false_positive` to `/v1/alerts`.

The optional local webhook uses the administrator-only `GET /v1/alerts/webhook-feed`. A request without a cursor returns the current station time in `since`. Subsequent requests use `since` and an optional `after` notice ID to read up to 16 active unread notice cursors, ordered by time and ID. The forwarder sends only `{"schema":"watchtower.alert-notice/v1","message":"Open Command to review a new alert."}` and a stable `Idempotency-Key` to the explicitly approved loopback receiver. Station credentials and notice IDs stay at the station.

`GET /v1/alert-rules` returns rules and supported observation keys. Create a rule with a JSON POST:

```json
{"label":"Workshop low battery","kind":"battery","camera_id":"<camera-id>","severity":"warning","threshold":20,"cooldown_seconds":300,"start_hour":0,"end_hour":24}
```

Battery thresholds use percentages and thermal thresholds use Android severity levels from 1 through 6. Use `camera_id: null` for all eligible cameras. Optional `selector` matches an exact object class, zone, finding key, or storage group. Change an existing rule by sending its current fields and `action: "update"` with its ID. Its observation, camera, and selector identify its fixed scope. Enable or disable a rule with `{"action":"set_enabled","id":"...","enabled":1}` or `0`. Create a maintenance window with a POST to `/v1/alert-windows`, supplying `camera_id`, `starts_at`, `ends_at` in Unix milliseconds and `reason`. GET lists upcoming or active windows, and POST `{"action":"remove","id":"..."}` removes one. The CLI exposes these routes through `alerts`, `alert JSON`, `alert-rules`, `alert-rule JSON`, `alert-windows`, and `alert-window JSON`.

## Reporting API

The reporting routes require administrator access, including for redacted exports. POST `/v1/reports` with `kind`, optional `camera_id`, `from` and `to` in Unix milliseconds, optional `format`, and optional `redaction`. The period is start-inclusive and end-exclusive. JSON uses the versioned `watchtower.report/v1` envelope. Other formats are `markdown`, `csv`, `html`, and `packwrite`. The PackWrite brief always applies identifier redaction and limits each section to 15 rows. JSON, CSV and printable exports support `redaction: "identifiers"`. The original report classification is private.

`GET /v1/report-schedules` returns report types, camera choices and scheduled jobs. POST a new schedule with `name`, `kind`, optional `camera_id`, `cadence` of `daily` or `weekly`, `weekday` (Sunday 0 through Saturday 6 for weekly schedules), and `hour` (UTC 0 through 23). The destination is the local station. POST `{"action":"set_enabled","id":"...","enabled":0}` or `1` to change enabled state.

`GET /v1/report-runs` lists up to 100 recent results. POST there with a completed run's `id` and an optional `format` and `redaction` to download the stored result. The maintenance worker POSTs `/v1/report-maintenance` and stores up to two due results per check. A uniqueness constraint on schedule ID and period end prevents duplicate documents. The CLI uses `report`, `report-schedules`, `report-schedule`, `report-runs`, and `report-run` for the same operations.

For a PackWrite review, export `format: "packwrite"` as `MEGA_PROMPT.md` into a private working directory. Review the brief and choose a local model or the offline fixture seam before invoking PackWrite there. Watchtower prepares the brief. PackWrite is an optional consumer with its own provider and transmission settings.

## Station resource diagnostics

The administrator’s `GET /v1/diagnostics` includes `media_filesystem` with `total_bytes`, `used_bytes`, `available_bytes` and `read_only`. The field is null when the bound volume or its capacity counters are unavailable. `station_process` supplies `average_cpu_percent_one_core` since startup and `peak_rss_bytes` for the Kujo process. Each reading can be null when unavailable.

The same response includes `recording_forecast` with the UTC interval `window_from` and exclusive `window_to` in epoch milliseconds, `minutes`, `recorded_bytes`, and `recorded_frames`. State is `collecting`, `no_recordings`, or `measured`. A measured sample provides `bytes_per_day` and `seconds_to_quota`. `quota_headroom_bytes` is always present. When `filesystem_state` is `writable`, `filesystem_headroom_bytes` reports the volume’s writer-available bytes and a measured rate supplies `seconds_to_filesystem_limit`. Other filesystem states are `read_only`, `unavailable`, and `capacity_unknown`. Projections use recent committed recording bytes and assume the workload continues without reclaiming space.

The same administrator response includes `gateway.state` as `disabled`, `unavailable` or `online`. An online gateway reports ingress `in_flight`, `capacity` and `busy_responses`, plus `upstream_errors`. When native Vision workers are enabled, `vision_workers` adds the corresponding slot counts and successful or failed sample totals. Its `failure_reasons` object gives counts for `preparation_failed`, `model_verification_failed`, `timeout`, `canceled`, `execution_failed`, and `invalid_output`. These counts sum to `failed` in the same snapshot. A gateway built before failure classification omits `failure_reasons`. The gateway rejects work when slots are full. Counters reset at each gateway start.

Administrator-only `GET /v1/diagnostic-receipt` returns `watchtower.diagnostic-receipt/v1`. The receipt contains volume state and whole-percent free space, station process and gateway aggregates, pending media removals, and a list of recommended check codes. The server includes only the listed Vision failure counts and excludes detector output.

## Local evidence bundle format

The bundle envelope contains `schema`, `payload_json`, and the SHA-256 of the exact `payload_json` string in `payload_sha256`. Offline extraction additionally requires the SHA-256 of the complete file from a trusted record. Each embedded JPEG is checked against the digest and byte count in its evidence manifest.

Version `watchtower.evidence-bundle/v1` contains a creation timestamp and one to four explicitly selected JPEG entries. Version `watchtower.evidence-bundle/v2` adds a `report` attachment with the private `watchtower.report/v1` document and a `run_id`. The run identifier is null for a manual report. A version 2 bundle can contain zero to four JPEGs. Each JPEG belongs to a reported camera and has a station receipt time at or after `from` and before `to`. The file limit is 8 MiB.

## Camera adapter contract

The administrator can POST `{"address":"https://192.168.1.10:8781"}` to `/v1/pairing/qr` while the camera gateway is configured. Use the address the camera can reach. The 201 response contains `png_base64` and the ticket's absolute `expires_at` in epoch milliseconds. Treat the image as a credential. The UTF-8 QR payload consists of four newline-separated fields in order: `watchtower-pair:v1`, the HTTPS gateway origin, the lowercase SHA-256 of the gateway's DER certificate, and the one-use ticket. The standard claim endpoint consumes the ticket. Scanning only fills the local Android pairing form. The user requests enrollment explicitly and an administrator approves the pending camera.

1. Obtain an administrator-issued five-minute ticket.
2. POST `{name,ticket,source}` to `/v1/device/claim`. Source is android, jpeg-adapter or fixture, with android as default. Successful claim returns a 22-character camera identifier and a 43-character bearer credential. The ticket is consumed atomically.
3. Confirm the pending camera as administrator. POST `{}` to `/v1/device/status` with the camera credential to read its state and accepted sequence number.
4. POST a baseline or progressive JPEG using `Content-Type: image/jpeg` and known Content-Length. Include the device bearer credential and a positive, monotonically increasing `X-Watchtower-Sequence`. Optional fields are `X-Watchtower-Captured-At`, `X-Watchtower-Rotation` (0, 90, 180, 270 degrees clockwise), `X-Watchtower-Battery`, `X-Watchtower-Charging`, and `X-Watchtower-Thermal`.
5. Use 1 MiB maximum per source frame and up to 1920 pixels on either axis with at most 2,073,600 pixels. Successfully accepted frame replies contain the server receipt time and stored frame ID. Treat 403 as loss of upload authorization, 409 as an old sequence and 429 as a request to wait before submitting a fresh frame. A busy detector worker or a change to pixel privacy settings can also cause 429. With native LAN workers enabled, the station records the receipt time when it issues the preparation policy, before JPEG normalization and detection. A 507 frame write response leaves the sequence uncommitted. Refresh device status before restarting after session loss. Retry fresh frames with delay.

A device may report `X-Watchtower-Prior-Upload-Ms` with the next upload after receiving HTTP 201. The integer gives the elapsed upload and response time in milliseconds, from 0 through 15,000. The station records it only when the current upload is accepted immediately after the preceding sequence from that camera and within 15 seconds of the previous station receipt. It attributes the sample to the UTC hour of the reporting frame. Missing and out-of-range values leave the capture usable. Administrator Command history exposes the sample count, mean and maximum for the selected camera.

An active device's status includes `last_upload` for its latest committed frame when available. The receipt carries `id`, `sequence`, `captured_at`, `received_at`, and `recorded` at commit time. An upload whose response was lost is confirmed only when both sequence and capture timestamp match. A missing receipt, a different timestamp, or a newer sequence leaves that individual upload unconfirmed. Clients can resume with a new sequence. Status is credential-scoped, provides no frame bytes, and receipts are cleared from backup snapshots.

Trust transport by certificate pin for the Android gateway. The gateway routes only the three device POST endpoints. A new camera is pending until approved. A fixture source is always synthetic in Live view. Capture time is device asserted, while server receipt time controls recording and retention.

Per-camera admission replenishes one frame every 140 ms and allows one additional frame to arrive early after an idle period. The station commits that budget with the accepted sequence. A rejected frame costs no credit, and a frame with a receipt time no later than the previous accepted frame is rate-limited. The same limits apply to direct and worker-mode uploads.

Successful worker-mode LAN uploads include a `Server-Timing` header with numeric millisecond durations for reading the body, fetching the station plan, JPEG normalization, the store round trip, and the gateway handler. Frames scheduled for Vision include its duration. Store preparation measures payload parsing, bounded JPEG decode and digest before the transaction. Store wait measures connection setup and write-lock acquisition after preparation. Store work measures the frame handler before the final database commit.

The gateway can reuse a successful ordinary preparation plan for up to two seconds for the same credential and rotation. A reused plan records `plan;dur=0.000`. The station rechecks device authorization, receipt order, cadence, privacy policy, and inference eligibility before storing. If the cached privacy policy changed or inference is due, the gateway requests a fresh plan and tries once more before replying.

Use `./watchtower adapter-enroll KIND INPUT NAME /absolute/private-config.json` to enroll a file, snapshot, mjpeg, rtsp, avfoundation or v4l2 adapter. Approve the resulting ID, then run `./watchtower adapter /absolute/private-config.json`. Treat that file as a credential. Confirm the exact authorized private source before starting a network adapter. The RTSP adapter refuses redirects, pins the selected camera destination, and sends only local relay media to FFmpeg. [Camera authentication](camera-discovery.md)

## Command Center

See [Command workspaces and charts](command.md#local-interface) for snapshots, hourly telemetry, saved preferences and evidence lineage.

## Camera regions

See [Perimeter](perimeter.md#local-api) for region policies, private diagnostics, and presence events.

## Property layouts

See [Cartographer](cartographer.md#local-api) for private map, floor plan, observation, and event association endpoints.

## Workflows

See [Local workflows](workflows.md) for the administrator API, private backup policy, and metadata receipt shape.

## Integrations

See [Authorized peer exchange](exchange.md) for the shared schema, scoped Overwatch correlation, and verified Citadel import.

## Offline backup format

`watchtower.backup/v1` is a private directory with a compact SQLite snapshot, administrator credential file, media directory, optional gateway certificate and key pair, and `manifest.json`. The manifest carries size and SHA-256 receipts for the top-level files. The SQLite recording index carries each retained JPEG's size and digest. Verification checks both levels and rejects extra files. Restore verifies the bytes as they are copied to a new private staging directory. Dedicated-volume identity files and offline reconciliation batches stay on the local recording volume. The format provides checksum integrity and relies on trusted archive custody for authenticity.

Kujo owns snapshot selection, pruning of transient access and spool state, and SQLite validation. The Go helper coordinates the filesystem and uses `golang.org/x/sys` v0.35.0, under BSD-3-Clause, for atomic no-replacement publication on macOS and Linux. [Go x/sys source and license](https://go.googlesource.com/sys/+/refs/tags/v0.35.0/)
