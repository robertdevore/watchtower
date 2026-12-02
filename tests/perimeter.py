"""Exercise actual station detection and media policy using generated JPEGs."""
from datetime import datetime, timezone
import json
import sqlite3
import time


def verify_perimeter(request, submit, admin, camera, black, moving):
    zone = {"name": "Synthetic perimeter", "points": [[0, 0], [980, 0], [950, 990], [30, 980]],
            "threshold": 25, "minimum": .06, "recording": "observe"}

    def configure(**options):
        return request("/v1/cameras", 200, {"id": camera, "masks": [], "exclusions": [],
                                            "mode": "motion", "zones": [zone], **options}, admin)

    def feed(sequence, data):
        time.sleep(.17)
        return submit(sequence, data)

    def events():
        return [
            json.loads(row["detail"]) for row in request("/v1/events", 200, key=admin)["events"]
            if row["kind"] == "motion" and json.loads(row["detail"]).get("zone") == zone["name"]
        ]

    request("/v1/cameras", 400, {"id": camera, "zones": [zone, zone]}, admin)
    request("/v1/cameras", 400, {"id": camera, "exclusions": [{"mode": "pixels", "rect": [40, 20, 20, 30]}]}, admin)
    configure()
    assert not feed(21, black)["recorded"]
    assert not feed(22, moving)["recorded"], "observe-only zone must not arm reactive recording"
    measurements = request("/v1/zones?camera=" + camera, 200, key=admin)
    assert measurements["motion_samples"][0]["qualifies"] and measurements["motion_samples"][0]["samples"] > 0
    assert len(events()) == 1

    future_day = (datetime.now(timezone.utc).weekday() + 3) % 7
    schedule = {"days": [future_day], "start_minute": 0, "end_minute": 1440}
    configure(zones=[{**zone, "schedule": schedule, "recording": "motion"}])
    assert not feed(23, black)["recorded"]
    assert not feed(24, moving)["recorded"], "closed zone must not enable the default whole-image detector"
    assert len(events()) == 1
    diagnostics = request("/v1/zones?camera=" + camera, 200, key=admin)
    assert diagnostics["scheduled_zones"] == [] and diagnostics["motion_samples"] == []

    polygon = [[0, 0], [550, 0], [545, 900], [0, 900]]
    analytical = {"mode": "analytics", "points": polygon}
    configure(exclusions=[analytical], mode="continuous")
    first = feed(25, black)
    second = feed(26, moving)
    assert first["recorded"] and second["recorded"]
    first_jpeg = request("/v1/recordings/frame?id=" + first["id"], 200, key=admin)
    second_jpeg = request("/v1/recordings/frame?id=" + second["id"], 200, key=admin)
    assert first_jpeg != second_jpeg and len(events()) == 1, "analytics exclusions leave media unchanged while suppressing analysis"

    configure(exclusions=[{**analytical, "mode": "pixels"}], mode="continuous")
    masked = feed(27, moving)
    redacted = request("/v1/recordings/frame?id=" + masked["id"], 200, key=admin)
    assert redacted == first_jpeg, "pixel exclusion must change the stored normalized frame"
    assert request("/v1/live?camera=" + camera, 200, key=admin) == redacted
    evidence = request("/v1/evidence?id=" + masked["id"], 200, key=admin)
    assert evidence["verified"] and json.loads(evidence["frame"]["masks"]) == [{"points": polygon}]

    configure(zones=[{**zone, "recording": "motion", "duration_ms": 200, "cooldown_ms": 3000}])
    assert not feed(28, black)["recorded"]
    assert not feed(29, moving)["recorded"], "recording follows the confirmed duration"
    time.sleep(.21)
    assert feed(30, black)["recorded"]
    scoped, *_ = events()
    assert scoped["observed_duration_ms"] >= 200 and scoped["required_duration_ms"] == 200
    print("Perimeter private pixel masking, analytic exclusions, schedules and reactive recording passed")


def verify_recording_modes(request, submit, root, admin, viewer, camera, black, moving, sequence):
    def camera_action(fields, expected=200, token=admin):
        return request("/v1/cameras", expected, {"id": camera, **fields}, token)

    def feed(jpeg):
        nonlocal sequence
        sequence += 1
        time.sleep(.17)
        return submit(sequence, jpeg)

    start = {"action": "start-recording", "duration_minutes": 1}
    stop = {"action": "stop-recording"}
    camera_action({"mode": "manual"})
    camera_action(start, 401, viewer)
    camera_action({**start, "duration_minutes": 61}, 400)
    assert not feed(black)["recorded"]
    deadline = camera_action(start)["manual_recording_until"]
    assert camera_action({**start, "duration_minutes": 12})["manual_recording_until"] == deadline
    assert feed(black)["recorded"]
    assert camera_action(stop)["manual_recording_until"] is None
    assert not feed(black)["recorded"]
    camera_action(start)
    with sqlite3.connect(root / "state.sqlite") as db:
        db.execute("UPDATE cameras SET manual_started_at=manual_started_at-120000,manual_until=manual_until-120000 WHERE id=?", (camera,))
    assert not feed(black)["recorded"]
    camera_action(start)
    camera_action({"action": "disable"})
    camera_action({"action": "enable"})
    assert not feed(black)["recorded"]
    camera_action(start)
    camera_action({"mode": "event"})
    camera_action(start, 409)
    camera_action({"mode": "manual"})
    assert not feed(black)["recorded"]

    zone = {"name": "Event-only fixture", "points": [[0, 0], [1000, 0], [1000, 1000], [0, 1000]],
            "threshold": 25, "minimum": .06, "cooldown_ms": 15000, "recording": "inherit"}
    camera_action({"mode": "event", "zones": [zone]})
    quiet = feed(black)
    observed = feed(moving)
    tail = feed(black)
    assert observed["recorded"] and not quiet["recorded"] and not tail["recorded"]
    request("/v1/recordings/frame?id=" + quiet["id"], 404, key=admin)
    events = request("/v1/events", 200, key=admin)["events"]
    assert any(row["kind"] == "motion" and row["frame_id"] == observed["id"] and row["footage_available"] for row in events)

    camera_action({"zones": [{**zone, "recording": "observe"}]})
    feed(black)
    observed_only = feed(moving)
    assert not observed_only["recorded"]
    events = request("/v1/events", 200, key=admin)["events"]
    assert any(row["kind"] == "motion" and row["frame_id"] == observed_only["id"] for row in events)
    print("Manual start, stop and expiry and event-only footage boundaries passed")
    return sequence
