"""Verify Command snapshots, measured history, and saved layout boundaries."""


def verify_command_center(request, admin, viewer, camera, frame, payload_bytes):
    for path in ["/v1/command", "/v1/command/history", "/v1/command/layouts", "/v1/command/evidence?id=" + frame]:
        request(path, 401, key=viewer)
    request("/v1/maintenance", 200, {}, admin)
    snapshot = request("/v1/command", 200, key=admin)
    assert snapshot["schema"] == "watchtower.command/v1"
    counts = snapshot["camera_counts"]
    assert counts["registered"] == 1 and counts["online"] + counts["offline"] == 1
    assert snapshot["network"]["scope"] == "loopback" and snapshot["network"]["device_tls_configured"]
    assert any(item["frame_id"] == frame for item in snapshot["links"])
    assert snapshot["storage"]["bytes"] > 0 and snapshot["open_alerts"] > 0
    history = request("/v1/command/history?hours=24&camera=" + camera, 200, key=admin)
    assert history["schema"] == "watchtower.command-history/v1" and history["camera_id"] == camera
    assert history["bucket_ms"] == 3600000
    assert sum(row["accepted_frames"] for row in history["ingest"]) == 3
    assert sum(row["jpeg_payload_bytes"] for row in history["ingest"]) == payload_bytes
    assert all(row["mean_processing_ms"] >= 0 for row in history["ingest"])
    assert sum(row["retained_frames"] for row in history["recording"]) == 3
    assert sum(row["motion_events"] for row in history["activity"]) == 1
    assert all(row["battery_percent"] is None and row["thermal_level"] is None for row in history["device_health"])
    assert sum(row["samples"] for row in history["availability"]) >= 1
    assert history["storage"][-1]["bytes"] > 0
    assert history["baseline"] == [], "fixture activity must not turn into a baseline"
    assert history["zones"][0]["zone"] == "Near wall"
    request("/v1/command/history?hours=3", 400, key=admin)
    request("/v1/command/history?camera=" + "Q" * 22, 404, key=admin)

    evidence = request("/v1/command/evidence?id=" + frame, 200, key=admin)
    assert evidence["schema"] == "watchtower.evidence-lineage/v1"
    assert evidence["normalized_jpeg"]["id"] == frame and evidence["normalized_jpeg"]["protected"] == 1
    assert any(entry["kind"] == "motion" for entry in evidence["events"])
    request("/v1/command/evidence?id=" + "Q" * 22, 404, key=admin)

    catalog = request("/v1/command/layouts", 200, key=admin)
    assert catalog["layouts"] == []
    panels = [{"id": key, "enabled": key in ["status", "coverage"], "width": "standard"} for key in catalog["panels"]]
    layout = {"name": "Fixture operator view", "panels": panels}
    request("/v1/command/layouts", 401, layout, viewer)
    request("/v1/command/layouts", 400, {**layout, "panels": [*panels[:-1], panels[0]]}, admin)
    request("/v1/command/layouts", 400, {**layout, "panels": [{**panel, "enabled": False} for panel in panels]}, admin)
    created = request("/v1/command/layouts", 201, layout, admin)
    request("/v1/command/layouts", 409, {**layout, "name": layout["name"].upper()}, admin)
    reversed_panels = list(reversed(panels))
    revised = request("/v1/command/layouts", 200, {**layout, **created, "panels": reversed_panels}, admin)
    request("/v1/command/layouts", 409, {**layout, **created}, admin)
    saved, = request("/v1/command/layouts", 200, key=admin)["layouts"]
    assert saved["panels"] == reversed_panels and saved["revision"] == revised["revision"]
    request("/v1/command/layouts", 400, {**revised, "action": "delete"}, admin)
    request("/v1/command/layouts", 200, {**revised, "action": "delete", "approved": True}, admin)
    print("Command status, measured analytics, evidence lineage and layout authorization passed")
