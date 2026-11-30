# Cartographer property layouts

Open **Properties** as the local administrator. Create a layout or choose a saved one. Add rooms, entrances, monitoring zones, registered cameras, and sensors you are authorized to map. Select each item's label and coordinates, then choose **Apply map item** and **Save property**. Use numeric fields with a keyboard, or use the map to pick a position, draw a rectangle by its opposite corners, or pick polygon vertices. Coordinates run from 0 to 1,000 along each axis.

Floor plans are optional. **Manage floor plan** accepts JPEG or PNG images up to 1 MiB, with dimensions between 32 and 1,920 pixels per side and at most 2,073,600 pixels in total. Watchtower decodes and re-encodes the raster as JPEG, strips source metadata, and verifies its digest when displaying it or verifying a backup. The station holds up to 100 layouts, 16 floor plan images, 64 shape features in a layout, 24 camera placements in a layout, and 24 manual sensor markers in a layout. Backups include private map data and floor plans in the SQLite snapshot.

## Coverage and observations

- For a camera, enter its actual map position and an estimated viewing direction, angle, and reach. Directions are degrees clockwise from map top. Reach uses relative map-width units. A reach of 100 is one tenth of the map width.
- Dashed sectors are manual estimates. For solid, operator-calibrated coverage, enter a polygon that you checked on site. Watchtower records the attestation time. If the floor plan changes, confirm the visible bounds again. Geometry is relative to the saved plan and carries no physical distance measurement.
- Estimated blind spots mark samples inside rooms or areas outside entered camera sectors. The display does not model walls, equipment occlusion, or camera availability. The equipment layer shows availability separately from the same station freshness signal used in Live View.
- A map zone can link to an explicitly named motion zone on a camera placed on the layout. The heat layer shows the relative count of retained motion observations for these links over the last 24 hours, with timestamps and counts in the adjacent list. It shows aggregate zone activity. Camera rows show battery and thermal readings when provided, plus retained motion and object event counts. Refresh the observed activity to update the snapshot.
- Sensor markers are manually authorized placements. Live sensor telemetry is unavailable in this build.

Draw only authorized property and views. Map boundaries organize observed activity. Configure camera image exclusions, zones, and privacy masks through the camera's own controls.

## Local API

The LAN device gateway excludes every map endpoint. The local API requires administrator authorization for list, detail, image, and write requests.

- `GET /v1/properties?summary=1` lists layout IDs, revisions and display names.
- `GET /v1/properties?id=ID` returns `watchtower.property/v2`, including the map, floor plan metadata, and a scoped observation snapshot. `./watchtower properties ID` returns the same document.
- `POST /v1/properties` saves `name`, `geometry`, `cameras`, and `sensors`. Send `id` and the current integer `revision` when changing a layout. A stale revision returns HTTP 409. Legacy rectangle-only clients can continue using the original list and save shape for legacy layouts.
- `POST /v1/properties/floor-plan?id=ID&revision=REVISION` accepts the raw JPEG or PNG and returns the new revision, dimensions, and SHA-256 receipt. `GET /v1/properties/floor-plan?id=ID` returns the verified normalized image with no-store caching.
- To remove a floor plan or property, send `action: "remove-floor-plan"` or `action: "delete"` to `POST /v1/properties` with the current revision and `approved: true`.

Property geometry supports `area`, `room`, `entrance`, and `zone` features with `label` and `rect` fields. Rooms and zones can use `points` instead of rectangles. A linked zone additionally includes `camera_id` and the exact camera-side `camera_zone` name. Camera placements use `camera_id`, `position`, `direction`, `field_degrees`, `reach`, and optional `calibration` with `points` and `checked_at` in epoch milliseconds. Manual sensor markers use `kind`, `label`, `position`, and `authorized: true`.
