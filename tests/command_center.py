"""Verify Command snapshots, measured history, and saved layout boundaries."""
import json
import sqlite3
import time
from urllib.parse import urlencode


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


def verify_motion_finding(request, station, admin, viewer, camera, frame, capture):
    # Managed synthetic input is relabeled only inside this disposable station.
    with sqlite3.connect(station / "state.sqlite") as db:
        assert db.execute("SELECT count(*) FROM motion_baseline_coverage WHERE camera_id=?", (camera,)).fetchone() == (0,)
        assert db.execute("UPDATE cameras SET source='jpeg-adapter' WHERE id=? AND source='fixture'", (camera,)).rowcount == 1
    capture()
    hour_ms = 3600000
    now = int(time.time() * 1000)
    if hour_ms - now % hour_ms < 2000:
        time.sleep((hour_ms - now % hour_ms) / 1000 + 0.05)
        now = int(time.time() * 1000)
    hour = now // hour_ms
    observation = "Q" * 22
    with sqlite3.connect(station / "state.sqlite") as db:
        assert db.execute("SELECT sum(frames) FROM motion_baseline_coverage WHERE camera_id=?", (camera,)).fetchone()[0] > 0
        db.execute("INSERT INTO motion_baseline_samples VALUES (?,'',?,?)", (camera, hour % 24, "[2,2,2,2,2,2,2]"))
        db.execute("INSERT OR REPLACE INTO motion_baseline_coverage VALUES (?,'',?,120,8)", (camera, hour))
        db.execute("INSERT INTO events(id,camera_id,time,frame_id,kind,detail) VALUES (?,?,?,?,'motion',?)",
                   (observation, camera, now, frame, '{"zone":"Fixture zone","changed_fraction":0.5}'))
    request("/v1/intelligence", 401, key=viewer)
    finding, = request("/v1/intelligence", 200, key=admin)["findings"]
    assert finding["camera_id"] == camera and finding["classification"] == "inferred"
    assert finding["support"][0]["recording_id"] == frame
    assert request("/v1/command", 200, key=admin)["findings"][0]["id"] == finding["id"]
    assert request("/v1/evidence?id=" + frame, 200, key=admin)["verified"]
    rule = request("/v1/alert-rules", 201, {"kind": "finding", "label": "Motion review fixture", "camera_id": camera}, admin)
    request("/v1/maintenance", 200, {}, admin)
    incident, = [item for item in request("/v1/alerts", 200, key=admin)["alerts"] if item["rule_id"] == rule["id"]]
    assert incident["event_id"] == observation and json.loads(incident["detail"])["finding_id"] == finding["id"]
    context = "/v1/recordings/context"
    request(context, 401, key=viewer)
    request(context + "?camera=bad", 400, key=admin)
    path = context + "?camera=" + camera
    current = request(path, 200, key=admin)
    alert, = [item for item in current["alerts"] if item["id"] == incident["id"]]
    provisional, = [item for item in current["findings"] if item["provisional"]]
    receipt = finding["support"][0]["recording_received_at"]
    assert alert["recording_id"] == provisional["recording_id"] == frame
    assert alert["recording_received_at"] == provisional["recording_received_at"] == receipt
    earlier = request(path + "&before=" + str(alert["opened_at"]), 200, key=admin)["alerts"]
    assert all(item["id"] != alert["id"] for item in earlier)

    # Use the persisted comparison for an older UTC hour, independently of today's comparison.
    historical_zone = "Café + freight"
    previous = (hour - 1) * hour_ms
    saved = {**finding["baseline"], "similar_window_events": 5, "median": 1, "threshold": 4}
    with sqlite3.connect(station / "state.sqlite") as db:
        db.execute("INSERT INTO motion_baseline_comparisons VALUES(?,?,?,?)",
                   (camera, historical_zone, hour - 1, json.dumps(saved)))
        db.execute("INSERT INTO events(id,camera_id,time,frame_id,kind,detail) VALUES (?,?,?,?,'motion',?)",
                   ("W" * 22, camera, previous + 10, frame, json.dumps({"zone": historical_zone})))
    historical = path + "&" + urlencode({"since": previous + 15, "before": previous + hour_ms, "zone": historical_zone})
    history = request(historical, 200, key=admin)
    closed, = history["findings"]
    assert not closed["provisional"] and closed["classification"] == "inferred"
    assert closed["from"] == previous and closed["to"] == previous + hour_ms
    assert closed["baseline"] == saved and closed["recording_id"] == frame
    assert closed["recording_received_at"] == receipt and not history["alerts"] and not history["findings_has_more"]
    assert request(historical.replace(camera, "Z" * 22), 200, key=admin)["findings"] == []
    with sqlite3.connect(station / "state.sqlite") as db:
        db.execute("DELETE FROM events WHERE id=?", ("W" * 22,))
    no_media, = request(historical, 200, key=admin)["findings"]
    assert no_media["recording_id"] is None and no_media["recording_received_at"] is None
    with sqlite3.connect(station / "state.sqlite") as db:
        db.execute("INSERT INTO events(id,camera_id,time,frame_id,kind,detail) VALUES (?,?,?,?,'motion',?)",
                   ("W" * 22, camera, previous + 10, frame, json.dumps({"zone": historical_zone})))
    path = "/v1/motion-baselines"
    request(path + "?camera=" + camera, 401, key=viewer)
    request(path, 401, {"camera_id": camera, "action": "freeze"}, viewer)
    state, = request(path + "?camera=" + camera, 200, key=admin)["baselines"]
    assert state["sample_count"] == 7 and not state["frozen"]
    request(path, 404, {"camera_id": camera, "zone": "Missing", "action": "freeze"}, admin)
    assert request(path, 200, {"camera_id": camera, "action": "freeze"}, admin)["frozen"]
    request(path, 400, {"camera_id": camera, "action": "reset"}, admin)
    assert not request(path, 200, {"camera_id": camera, "action": "adapt"}, admin)["frozen"]
    print("Elevated motion finding, authenticated evidence, and finding alert lineage passed")
