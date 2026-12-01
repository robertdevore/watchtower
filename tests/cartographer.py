"""Check private property geometry, scoped observations and raster handling."""
import hashlib
import sqlite3
import struct
import time
import zlib


def floor_plan_png():
    def chunk(name, data):
        return struct.pack(">I", len(data)) + name + data + struct.pack(">I", zlib.crc32(name + data))

    width, height = 64, 48
    pixels = b"".join(b"\0" + bytes([64 + 3 * row, 90, 140]) * width for row in range(height))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0))
            + chunk(b"tEXt", b"Comment\0private source metadata fixture")
            + chunk(b"IDAT", zlib.compress(pixels)) + chunk(b"IEND", b""))


def verify_cartographer(request, root, admin, viewer, camera, property_id):
    detail = "/v1/properties?id=" + property_id
    raster = "/v1/properties/floor-plan?id=" + property_id
    old = request(detail, 200, key=admin)
    assert old["geometry"] == [{"label": "Bay", "kind": "area", "rect": [0, 0, 500, 500]}]
    request(detail, 401, key=viewer)
    request(raster, 401, key=viewer)
    request(raster + "&revision=1", 403, data=floor_plan_png(), key=viewer, headers={"Content-Type": "image/png"})
    request(raster, 404, data=b"fixture", key=admin, lan=True, headers={"Content-Type": "image/png"})

    geometry = old["geometry"] + [
        {"kind": "room", "label": "Workshop", "rect": [15, 20, 520, 430]},
        {"kind": "entrance", "label": "Door", "rect": [32, 50, 90, 120]},
        {"kind": "zone", "label": "Wall zone", "points": [[30, 40], [360, 60], [280, 410]],
         "camera_id": camera, "camera_zone": "Near wall"},
    ]
    placement = {"camera_id": camera, "position": [140, 160], "direction": 45, "field_degrees": 60, "reach": 240}
    sensor = {"kind": "contact", "label": "Workshop contact", "position": [200, 330], "authorized": True}
    edits = {"id": property_id, "revision": old["revision"], "name": old["name"], "geometry": geometry,
             "cameras": [placement], "sensors": [sensor]}
    request("/v1/properties", 400, {**edits, "cameras": [{**placement, "camera_id": "Q" * 22}]}, admin)
    request("/v1/properties", 400, {**edits, "sensors": [{**sensor, "authorized": False}]}, admin)
    request("/v1/properties", 400, {**edits, "geometry": geometry[:-1] + [{
        **geometry[-1], "points": [[30, 40], [360, 400], [30, 400], [360, 40]],
    }]}, admin)
    request("/v1/properties", 400, {**edits, "geometry": geometry[:-1] + [{
        **geometry[-1], "camera_zone": "Unregistered",
    }]}, admin)

    accepted = request("/v1/properties", 200, edits, admin)
    request("/v1/properties", 409, edits, admin)
    loaded = request(detail, 200, key=admin)
    assert loaded["cameras"] == [placement] and loaded["sensors"] == [sensor]
    assert loaded["floor_plan"] is None
    assert [row["id"] for row in loaded["observations"]["cameras"]] == [camera]
    assert any(row["zone"] == "Near wall" and row["observations"] > 0 for row in loaded["observations"]["zone_motion"])
    calibration = {"checked_at": int(time.time() * 1000) - 200, "points": [[140, 160], [290, 50], [330, 170]]}
    current = request("/v1/properties", 200, {
        **edits, "revision": accepted["revision"], "cameras": [{**placement, "calibration": calibration}],
    }, admin)
    assert request(detail, 200, key=admin)["cameras"][0]["calibration"] == calibration
    request("/v1/properties", 400, {**edits, "revision": current["revision"],
        "cameras": [{**placement, "reach": 300, "calibration": calibration}]}, admin)

    plan = floor_plan_png()
    image = {"Content-Type": "image/png"}
    upload = raster + "&revision=" + str(current["revision"])
    request(upload, 422, data=b"invalid", key=admin, headers=image)
    attached = request(upload, 201, data=plan, key=admin, headers=image)
    request(upload, 409, data=plan, key=admin, headers=image)
    normalized = request(raster, 200, key=admin)
    assert normalized.startswith(b"\xff\xd8") and b"private source metadata fixture" not in normalized
    metadata = attached["floor_plan"]
    assert (metadata["width"], metadata["height"]) == (64, 48)
    assert hashlib.sha256(normalized).hexdigest() == metadata["sha256"]
    assert request(detail, 200, key=admin)["floor_plan"] == metadata
    assert request(detail, 200, key=admin)["cameras"] == [placement]
    recalibrated = {**calibration, "checked_at": int(time.time() * 1000)}
    request("/v1/properties", 200, {**edits, "revision": attached["revision"],
        "cameras": [{**placement, "calibration": recalibrated}]}, admin)

    with sqlite3.connect(root / "state.sqlite") as db:
        db.execute("UPDATE property_floor_plans SET sha256=? WHERE property_id=?", ("0" * 64, property_id))
    request(raster, 409, key=admin)
    with sqlite3.connect(root / "state.sqlite") as db:
        db.execute("UPDATE property_floor_plans SET sha256=? WHERE property_id=?", (metadata["sha256"], property_id))
    assert request(raster, 200, key=admin) == normalized
    disposable = request("/v1/properties", 200, {"name": "Removable layout", "geometry": []}, admin)
    disposable_raster = "/v1/properties/floor-plan?id=" + disposable["id"]
    disposable = request(disposable_raster + "&revision=1", 201, data=plan, key=admin, headers=image)
    removal = {"id": disposable["id"], "revision": disposable["revision"], "action": "remove-floor-plan"}
    request("/v1/properties", 400, removal, admin)
    removed = request("/v1/properties", 200, {**removal, "approved": True}, admin)
    request(disposable_raster, 404, key=admin)
    request("/v1/properties", 200, {**removed, "action": "delete", "approved": True}, admin)
    request("/v1/properties?id=" + disposable["id"], 404, key=admin)
    print("Property layout, placements, scoped observations and private floor-plan checks passed")


def verify_property_correlations(request, root, admin, viewer, first, second, first_frame, second_frame):
    payload = {
        "name": "Association fixture",
        "geometry": [],
        "cameras": [
            {"camera_id": camera, "position": [100 + index * 200, 100], "direction": 90,
             "field_degrees": 60, "reach": 150}
            for index, camera in enumerate([first, second])
        ],
        "correlation_groups": [{
            "name": "Shared UPS", "kind": "shared_infrastructure", "window_seconds": 10,
            "members": [{"camera_id": first}, {"camera_id": second}],
        }],
    }
    request("/v1/properties", 400, payload, admin)
    # Exercise approved-source behavior with synthetic footage only in the disposable station.
    with sqlite3.connect(root / "state.sqlite") as db:
        db.execute("UPDATE cameras SET source='jpeg-adapter' WHERE id=?", (first,))
    saved = request("/v1/properties", 200, payload, admin)
    property_id = saved["id"]
    endpoint = "/v1/event-correlations?property=" + property_id
    request(endpoint, 401)
    request(endpoint, 401, key=viewer)
    request(endpoint, 404, key=admin, lan=True)
    assert request(endpoint, 200, key=admin)["groups"][0]["pairs"] == []
    time.sleep(.02)
    observed_at = time.time_ns() // 1_000_000
    with sqlite3.connect(root / "state.sqlite") as db:
        db.executemany("INSERT INTO events(id,camera_id,time,frame_id,kind,detail) VALUES(?,?,?,?,'camera_stale','{}')",
                       [("H" * 22, first, observed_at - 1, first_frame),
                        ("I" * 22, second, observed_at, second_frame)])
    result = request(endpoint, 200, key=admin)
    group, = result["groups"]
    pair = next(row for row in group["pairs"] if [event["id"] for event in row["support"]] == ["H" * 22, "I" * 22])
    assert result["schema"] == "watchtower.event-correlations/v1" and pair["classification"] == "inferred"
    assert [event["recording_id"] for event in pair["support"]] == [first_frame, second_frame]
    assert all(request("/v1/evidence?id=" + event["recording_id"], 200, key=admin)["verified"] for event in pair["support"])
    request("/v1/properties", 409, {**payload, "id": property_id, "revision": saved["revision"] - 1}, admin)
    print("Property association authorization, revision and indexed recording citations passed")
    return property_id
