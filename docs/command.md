# Command workspaces and charts

Use **Workspace layout** after signing in. Operations opens the dashboard. Live Surveillance opens the multi-camera grid. Playback opens synchronized review with shortcuts to Timeline and events. Intelligence opens findings and activity. Property opens Cartographer. Administration opens camera management with shortcuts to diagnostics, regions, viewer grants and workflows. Minimal shows only Live view and the workspace selector. A viewer's available workspaces follow the saved camera and role grants.

In Live view, administrators can see the latest frame's station receipt age at the time of the poll, indexed frames per second over the preceding five seconds, whether the station retained the latest frame, and whether it observed motion in the preceding four seconds. The frame rate counts frames still indexed during the sample window. The age measures time since receipt at the station. It excludes camera encoding, network transit and browser rendering. Live view and the dashboard preview clear footage when its frame-specific freshness interval expires, including during a stalled refresh. Live view also clears the associated indicators.

Use **Camera group** to filter the grid and **Live cameras** to switch between all active cameras and a single camera. **Grid columns** can fit cards automatically or use one, two, or three columns, with fewer columns on narrow screens. A single-camera view stays focused if that camera becomes unavailable. **Pause live** clears the displayed images and pauses image requests while the station continues to check camera availability. **Resume live** loads the latest fresh images. **Last frame fetch** measures the browser's request and JPEG download in milliseconds, including station handling.

Use **Live quality** to choose **Full detail** or **Compact (up to 320 × 240)** for the grid. Compact preserves the aspect ratio and sends the existing JPEG when it already fits the preview dimensions. It works over local Command and private Relay. The source resolution remains visible on each tile. **Save displayed frame** copies the selected preview. Use Timeline for the retained JPEG and evidence verification.

On a browser with Document Picture-in-Picture support, use **Picture-in-picture** to move the selected camera preview into a floating window. The window uses the same feed and freshness deadline as the tile. Pausing or losing fresh footage clears the image. Returning to Live View restores the tile. Leaving Live View, signing out, or losing access to the selected camera closes the window. **Full screen** remains available from the camera tile. [Document Picture-in-Picture](https://developer.chrome.com/docs/web-platform/document-picture-in-picture/)

## Dashboard

Operations shows the registered camera count, current receipt of fresh frames, active cameras with stale or no footage, and cameras whose latest fresh frame was retained. Alerts, recent events, health readings and candidate findings come from the local station. Network status identifies the loopback management interface and whether a LAN TLS gateway was configured. Live preview loads an authenticated frame for the selected camera and identifies synthetic sources.

Open **Customize dashboard panels** to enable or hide cards, move them up and down, and choose standard or full width. Use **Save as custom layout** to store the settings on the station. Saved layouts appear in the workspace selector after subsequent administrator sign-ins. Twenty names are supported. A concurrent change can cause a revision conflict. Reload the workspace before making further changes.

## Historical observations

Choose a camera and 24 or 72 UTC hourly buckets. Graphs show units, the source, and a table of values. Empty hours are left unplotted. Measurements accumulated by this build begin after upgrade. The current UTC hour is partial.

| Chart | Measurement |
| --- | --- |
| Availability | Fraction of maintenance samples with an active camera's latest frame at most four seconds old. Station totals are weighted by camera samples. |
| Recording coverage | Number of retained frames, grouped by station receipt hour. |
| Motion, objects and zones | Counts from retained motion events and sampled object detections. Zone counts refer to the camera's configured zone names. Cartographer provides geographic aggregates for explicitly linked zones. |
| Indexed media | Storage bytes and configured quota from the most recent maintenance sample in each bucket. |
| Accepted payload throughput and frame rate | Counts and raw JPEG body bytes for accepted captures, divided by elapsed bucket seconds. Throughput covers payload only. |
| Ingest processing | Mean milliseconds measured inside the station's accepted upload handler, ending before the telemetry write. One-way network latency requires independent measurement. |
| Battery, thermal and charging state | Latest available device-reported values in each hourly bucket for the selected camera. |
| Camera upload acknowledgment | Mean and maximum elapsed milliseconds reported by the camera alongside subsequent accepted uploads. Includes upload transfer, station handling and response transfer for successful requests. |
| Baseline deviation | Observed motion count, same-UTC-hour median and detection threshold when that hour has sufficient coverage and at least seven earlier comparable samples. Synthetic cameras are excluded. |

Linked incidents show the alert's stored event pointer and the retained frame it references, when available. The Evidence graph connects the camera capture to the retained normalized JPEG. Separate branches show explicitly linked events and prepared export receipts. The capture and recording nodes identify device-reported time when supplied and station receipt time. Use **Verify selected evidence** on the recording node to check the stored bytes against the indexed SHA-256.

Open **Capture provenance** to inspect the recording mode, pre-event promotion, normalization, privacy masks, motion thresholds and configured detector as they were at capture. **Prepared exports** shows verified JPEG exports and clip receipts that cite that frame as an endpoint. The evidence view reports missing provenance on older captures.

Playback compares two to four authorized cameras on one station-receipt clock. Each track shows its own receipt time and offset from the shared cursor. Track images must be from the preceding two seconds. Playback stops when successive receipt times are more than five seconds apart. Load a narrower window when the standard 250-frame per-camera limit is reached. The synchronization uses station receipt timestamps and does not measure simultaneous camera exposure.

The [Zones workspace](perimeter.md) edits camera-image regions, exclusions, thresholds and privacy masks through the camera API. Cartographer manages the separate property map and its aggregate overlays.

## Local interface

The dashboard, history, layout and evidence-index routes require a local administrator bearer. Use `GET /v1/command`, `GET /v1/command/history?hours=24&camera=ID`, `GET /v1/command/layouts`, and `GET /v1/command/evidence?id=ID`. Omitting the camera shows station-wide chart values and omitting the evidence ID lists the last 50 retained frames. Synchronized playback uses the existing scoped recording API and grants. These endpoints are excluded from the camera gateway.

`./watchtower command` reads current status. `./watchtower command-layouts` lists the panel IDs and saved layouts. `./watchtower command-layout JSON` saves an ordered array of panel objects, each with an `id`, boolean `enabled`, and `width` of `standard` or `wide`. Set `id` and the current `revision` when updating. To delete a layout, supply those fields with `"action": "delete"` and `"approved": true`.
