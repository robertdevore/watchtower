# Perimeter camera regions

In **Zones**, choose an approved camera and add a monitoring zone, exclusion zone, or privacy mask. Use rectangles or simple polygons with 3–12 vertices. Coordinates run from 0 to 1,000 across the upright camera image. Enter coordinates with a keyboard or use the diagram to pick corners and vertices. The diagram is a configuration aid. The station applies the saved rules to incoming frames. Each camera supports up to 16 regions of each kind.

## What each region changes

| Region | Effect |
| --- | --- |
| Monitoring zone | Selects the image region for motion and object observations. |
| Analytic exclusion | Rejects intersecting motion grid cells and object boxes. The local detector receives an independently blacked-out JPEG. Live and retained media keep the underlying pixels. |
| Pixel exclusion or privacy mask | Blacks out the region before the station stores, displays, exports, or analyzes the frame. The image adapter expands the boundary to every touched JPEG sampling block. |

Masking happens on the station after secure camera transport. The raw upload occupies a private, short-lived spool before normalization. Apply a pixel exclusion or privacy mask where footage itself must be obscured. The policy takes effect on new frames. Previously retained material follows the mask applied when it was captured. Enable cameras only for authorized property and views.

## Motion, schedules, and recording

Motion compares the latest two comparable frames on a 16 × 12 luminance grid. A zone sets the luminance delta, minimum affected fraction, minimum consecutive motion duration, and cooldown. Nearly uniform shifts across the zone are suppressed as exposure-like changes. Wind, lighting and camera movement can still create observations. Use **Read latest zone measurements** to inspect the number of eligible grid cells, changed fraction, threshold and exposure decision. This checks the latest frame difference. A sustained motion event also needs the configured duration.

A schedule uses UTC weekdays, with Sunday as 0. Start and end are minutes since midnight. A window that wraps midnight belongs to its starting day. Only scheduled zones participate. When configured zones are all closed, analysis and reactive triggering pause for this camera. A camera with an empty zone list uses the whole image as its default monitoring zone.

For reactive recording, use **Use camera mode**, **Observe only**, **Motion**, **Objects**, or **Motion or objects**. The camera must already be in a reactive recording mode. A qualifying trigger can retain the full privacy-filtered image, with at most three seconds of eligible pre-event footage and five seconds of tail while the schedule stays open. Observations remain available when a zone is observe-only. Continuous and scheduled recording follow the camera policy. Recording-off and pause rules take priority over zone triggers.

With the camera in **Event only**, the same zone settings select the types of observations that retain an image. **Use camera mode** permits motion and object observations. The recording contains only each frame that generated a qualifying observation.

## Object observations

The local adapter returns labels, confidence and boxes. Each zone can set a confidence floor and an allowlist. An empty allowlist permits the labels the configured model provides. Boxes are associated by their center after exclusion checks. Overlapping same-class detections are deduplicated. Repeated unchanged aggregate detections are grouped and may be reported again after one minute.

Two successive successful model samples confirm a class entering a zone. Two successful samples without that class confirm absence. A stalled camera, failed model call or schedule closing leaves a gap in evidence. Camera resets and sample gaps longer than 25 seconds require renewed confirmation. The events describe aggregate zone counts without person or cross-camera identifiers. Package and parcel transitions have their own event kind. An administrator can register model-supported equipment class names for equipment presence transitions. That registration identifies a class of observed objects. Individual asset identification requires independent evidence.

The included Apple Vision adapter provides people and animals. Package and forklift transition tests use an isolated deterministic fixture and validate station policy. Positive accuracy for package, vehicles and equipment on physical feeds remains unverified.

## Local API

The existing administrator-only `POST /v1/cameras` accepts `id` and any of `zones`, `masks`, and `exclusions`. Omitted fields preserve their current values. Zones use `rect` or `points` plus `name`, `threshold`, `minimum`, optional `duration_ms`, `cooldown_ms`, `confidence`, `object_classes`, `equipment_classes`, `recording`, and `schedule`. A schedule contains `days`, `start_minute`, and `end_minute`. Masks use a rectangle array or an object with polygon `points`. An exclusion uses `rect` or `points` with `mode` set to `analytics` or `pixels`.

`GET /v1/zones?camera=ID` returns the current schedule and most recent fresh diagnostic sample. `./watchtower zones ID` reads the same receipt. Object and motion observations remain in the existing event API. The zone report includes confirmed class presence transitions. The device TLS gateway exposes neither region settings nor diagnostics.
