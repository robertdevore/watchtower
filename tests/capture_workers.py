"""Exercise the staged gateway's privacy, admission, and policy rechecks."""
from concurrent.futures import ThreadPoolExecutor
import base64
import hashlib
import json
import os
from pathlib import Path
import shlex
import shutil
import sqlite3
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

from integration import ROOT, fixture, port


def verify(root, socket_root):
    checkout = root / "checkout"
    checkout.mkdir()
    shutil.copytree(ROOT / "src", checkout / "src")
    shutil.copy2(ROOT / "watchtower", checkout)
    build = checkout / "build"
    build.mkdir()
    native = build / "watchtower-native"
    native.write_text("#!/bin/sh\n"
                      'if [ "$1" = jpeg ]; then exit 1; fi\n'
                      f'exec {shlex.quote(str(ROOT / "build" / "watchtower-native"))} "$@"\n')
    native.chmod(0o700)
    entered, pause, fail = root / "entered", root / "pause", root / "detector-failure"
    detector = build / "watchtower-vision"
    detector.write_text(f"""#!{sys.executable}
import json, pathlib, sys, time
if sys.argv[1:] == ["--capabilities"]:
    print(json.dumps({{"architecture":"fixture"}}))
    sys.exit(0)
sys.stdin.buffer.read()
pathlib.Path({str(entered)!r}).touch()
while pathlib.Path({str(pause)!r}).exists():
    time.sleep(.01)
failure = pathlib.Path({str(fail)!r})
if failure.exists():
    mode = failure.read_text()
    if mode == "timeout":
        time.sleep(10)
    if mode == "execution_failed":
        sys.exit(1)
    print("private fixture output")
    sys.exit(0)
print(json.dumps({{"model":"fixture","detections":[{{"label":"person","confidence":.95,"rect":[200,200,500,500]}}]}}))
""")
    detector.chmod(0o700)
    station = root / "station"
    core, lan = port(), port()
    while core == lan:
        lan = port()
    env = dict(os.environ, TMPDIR=str(socket_root), WATCHTOWER_DATA=str(station), WATCHTOWER_PORT=str(core),
               WATCHTOWER_LAN=f"127.0.0.1:{lan}", WATCHTOWER_FRAME_WORKERS="1")
    subprocess.run(["./watchtower", "init"], cwd=checkout, env=env, check=True, stdout=subprocess.DEVNULL)
    service = subprocess.Popen(["./watchtower", "start"], cwd=checkout, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    try:
        exercise(checkout, station, service, core, lan, entered, pause, fail)
        health_socket, = socket_root.glob("watchtower-gateway.*/health.sock")
        assert health_socket.is_socket() and health_socket.parent.stat().st_mode & 0o777 == 0o700
    except BaseException:
        service.terminate()
        print(service.communicate(timeout=10)[0].decode())
        raise
    finally:
        if service.poll() is None:
            service.terminate()
            service.communicate(timeout=10)
    assert not list(socket_root.iterdir()), "the station must remove its health socket directory"


def exercise(checkout, root, service, core, lan, entered, pause, fail):
    admin = (root / "admin.token").read_text().strip()
    tls = None

    def request(path, expected, data=None, token="", gateway=False, extra=None, response_headers=None):
        headers = {"Content-Type": "application/json", **(extra or {})}
        if token:
            headers["Authorization"] = "Bearer " + token
        if isinstance(data, dict):
            data = json.dumps(data).encode()
        base = f"https://127.0.0.1:{lan}" if gateway else f"http://127.0.0.1:{core}"
        req = urllib.request.Request(base + path, data=data, headers=headers)
        try:
            result = urllib.request.urlopen(req, context=tls if gateway else None, timeout=5)
        except urllib.error.HTTPError as error:
            result = error
        with result:
            body = result.read()
            assert result.status == expected, (path, expected, result.status, body[:300])
            if response_headers is not None:
                response_headers.update((name.lower(), value) for name, value in result.headers.items())
            return json.loads(body) if result.headers.get_content_type() == "application/json" else body

    for _ in range(250):
        assert service.poll() is None
        try:
            request("/v1/health", 200)
            tls = ssl.create_default_context(cafile=str(root / "device.crt"))
            tls.check_hostname = False
            break
        except OSError:
            time.sleep(.04)
    else:
        raise RuntimeError("fixture station did not start")

    ticket = request("/v1/pairing", 201, {}, admin)["ticket"]
    device = request("/v1/device/claim", 201, {"ticket":ticket, "name":"Capture worker", "source":"fixture"}, gateway=True)
    key, camera = device["credential"], device["camera_id"]
    request("/v1/diagnostics", 404, token=key, gateway=True)
    request("/v1/diagnostics", 401, token=key)
    request("/_capture/prepare", 404, {}, key)
    request("/v1/cameras", 200, {"id":camera, "action":"approve"}, admin)
    request("/v1/cameras", 200, {"id":camera, "mode":"continuous"}, admin)
    request("/v1/storage", 200, {"object_enabled":1, "object_interval_ms":4000}, admin)
    for path in ("/_capture/prepare", "/_capture/commit"):
        request(path, 404, {}, admin, extra={"X-Watchtower-Internal":"0" * 64})
        request(path, 404, {}, key, gateway=True)
    jpg = fixture("color=white:s=320x240")

    def upload(seq, code, response_headers=None):
        return request("/v1/device/frame", code, jpg, key, gateway=True, extra={
            "Content-Type":"image/jpeg", "X-Watchtower-Sequence":str(seq),
            "X-Watchtower-Captured-At":str(round(time.time()*1000)),
            "X-Watchtower-Prior-Upload-Ms":"75",
        }, response_headers=response_headers)

    def cadence():
        with sqlite3.connect(root / "state.sqlite") as database:
            return database.execute("SELECT sequence,last_at,next_frame_at FROM cameras WHERE id=?", (camera,)).fetchone()

    def timing_headers(headers, *, vision):
        stages = dict(stage.strip().split(";dur=") for stage in headers["server-timing"].split(","))
        expected = {"body", "plan", "jpeg", "store", "store_prepare", "store_wait", "store_work", "gateway"}
        if vision:
            expected.add("vision")
        assert set(stages) == expected and all(0 <= float(value) < 10000 for value in stages.values())
        return stages

    def change_during_sample(change, expected, seq=1):
        entered.unlink(missing_ok=True)
        pause.touch()
        with ThreadPoolExecutor(max_workers=1) as thread:
            pending = thread.submit(upload, seq, expected)
            try:
                deadline = time.monotonic() + 4
                while not entered.exists():
                    if pending.done() or time.monotonic() >= deadline:
                        raise RuntimeError("detector did not reach its gate")
                    time.sleep(.01)
                reached_detector = round(time.time()*1000)
                change()
            finally:
                pause.unlink(missing_ok=True)
            return pending.result(), reached_detector

    def change_masks():
        rejected_headers = {}
        busy = upload(2, 429, rejected_headers)
        assert busy["error"] == "frame_workers_busy"
        assert "server-timing" not in rejected_headers
        snapshot = request("/v1/diagnostics", 200, token=admin)["gateway"]
        assert set(snapshot) == {"state", "ingress", "vision_workers", "upstream_errors"}
        assert snapshot["state"] == "online" and snapshot["upstream_errors"] == 0
        assert snapshot["ingress"]["capacity"] == 8 and snapshot["ingress"]["in_flight"] >= 1
        assert snapshot["vision_workers"] == {"capacity":1,"in_flight":1,"busy_responses":1,"sampled":0,"failed":0,
            "failure_reasons":{"preparation_failed":0,"model_verification_failed":0,"timeout":0,
                               "canceled":0,"execution_failed":0,"invalid_output":0}}
        receipt = request("/v1/diagnostic-receipt", 200, token=admin)
        assert receipt["gateway"] == snapshot
        request("/v1/cameras", 200, {"id":camera, "masks":[[0,0,1000,1000]]}, admin)

    rejected, _ = change_during_sample(change_masks, 429)
    assert rejected["error"] == "frame_policy_changed"
    assert cadence() == (0, 0, 0), "a failed commit does not spend frame credit"
    request("/v1/live?camera=" + camera, 404, token=admin)
    assert not list((root / "media").glob("*.jpg")) and not list((root / "spool").iterdir())

    posted, reached_detector = change_during_sample(
        lambda: request("/v1/storage", 200, {"object_enabled":0}, admin), 201
    )
    assert posted["recorded"] and posted["received_at"] <= reached_detector
    assert cadence() == (1, posted["received_at"], posted["received_at"] + 140)
    expected = subprocess.run([str(ROOT / "build" / "watchtower-native"), "jpeg", "[[0,0,1000,1000]]", "0"], cwd=checkout,
                              input=jpg, capture_output=True, check=True)
    masked = base64.b64decode(json.loads(expected.stdout)["jpeg"])
    assert request("/v1/live?camera=" + camera, 200, token=admin) == masked and masked != jpg
    assert not request("/v1/detectors", 200, token=admin)["metrics"]
    assert not any(row["kind"] == "object" for row in request("/v1/events", 200, token=admin)["events"])
    assert upload(1, 409)["error"] == "frame_sequence_reused"
    time.sleep(.16)
    ordinary_headers = {}
    ordinary = upload(2, 201, ordinary_headers)
    assert float(timing_headers(ordinary_headers, vision=False)["plan"]) > 0
    assert ordinary["recorded"] and request("/v1/live?camera=" + camera, 200, token=admin) == masked
    assert not request("/v1/detectors", 200, token=admin)["metrics"]
    time.sleep(.15)
    cached_headers = {}
    cached = upload(3, 201, cached_headers)
    health_history = request("/v1/command/history?camera=" + camera, 200, token=admin)["device_health"]
    accepted_samples = [row for row in health_history if row["ack_samples"]]
    assert sum(row["ack_samples"] for row in accepted_samples) == 2
    assert all(row["mean_upload_ack_ms"] == row["ack_max_ms"] == 75 for row in accepted_samples)
    assert float(timing_headers(cached_headers, vision=False)["plan"]) == 0
    assert cached["recorded"] and request("/v1/live?camera=" + camera, 200, token=admin) == masked
    request("/v1/cameras", 200, {"id":camera, "masks":[]}, admin)
    time.sleep(.15)
    refreshed_headers = {}
    refreshed = upload(4, 201, refreshed_headers)
    assert float(timing_headers(refreshed_headers, vision=False)["plan"]) > 0
    assert refreshed["recorded"] and request("/v1/live?camera=" + camera, 200, token=admin) != masked
    request("/v1/cameras", 200, {"id":camera, "masks":[[0,0,1000,1000]]}, admin)
    time.sleep(.15)
    protected = upload(5, 201)
    assert protected["recorded"] and request("/v1/live?camera=" + camera, 200, token=admin) == masked
    assert (root / "media" / (protected["id"] + ".jpg")).read_bytes() == masked
    evidence = request("/v1/evidence?id=" + protected["id"], 200, token=admin)
    assert evidence["verified"] and evidence["frame"]["digest"] == hashlib.sha256(masked).hexdigest()
    request("/v1/storage", 200, {"object_enabled":1}, admin)
    request("/v1/cameras", 200, {"id":camera,"mode":"event","masks":[]}, admin)
    with sqlite3.connect(root / "state.sqlite") as db:
        quota, = db.execute("SELECT quota_bytes FROM settings WHERE id=1").fetchone()
        db.execute("UPDATE settings SET quota_bytes=0 WHERE id=1")
    try:
        time.sleep(.15)
        assert upload(6, 507)["error"] == "media_quota_full"
        assert not any(row["kind"] == "object" for row in request("/v1/events", 200, token=admin)["events"])
    finally:
        with sqlite3.connect(root / "state.sqlite") as db:
            db.execute("UPDATE settings SET quota_bytes=? WHERE id=1", (quota,))
    observed = upload(6, 201)
    assert observed["recorded"]
    matching, = [row for row in request("/v1/events", 200, token=admin)["events"] if row["kind"] == "object"]
    assert matching["frame_id"] == observed["id"] and matching["footage_available"]

    request("/v1/cameras", 200, {"id":camera,"mode":"manual"}, admin)
    with sqlite3.connect(root / "state.sqlite") as db:
        db.execute("UPDATE cameras SET last_inference=0 WHERE id=?", (camera,))
    time.sleep(.16)
    prepared, _ = change_during_sample(
        lambda: request("/v1/cameras", 200, {"id":camera,"action":"start-recording","duration_minutes":1}, admin),
        201, seq=7,
    )
    assert not prepared["recorded"], "manual start cannot retain a frame received before the operator action"
    time.sleep(.16)
    assert upload(8, 201)["recorded"]
    with sqlite3.connect(root / "state.sqlite") as db:
        db.execute("UPDATE cameras SET last_inference=0 WHERE id=?", (camera,))
    time.sleep(.16)
    revoked, _ = change_during_sample(
        lambda: request("/v1/cameras", 200, {"id":camera, "action":"revoke"}, admin), 403, seq=9
    )
    assert revoked["error"] == "device_unavailable"
    assert len(list((root / "media").glob("*.jpg"))) == 8

    ticket = request("/v1/pairing", 201, {}, admin)["ticket"]
    narrow = request("/v1/device/claim", 201, {"ticket":ticket, "name":"Rotated fixture", "source":"fixture"}, gateway=True)
    request("/v1/cameras", 200, {"id":narrow["camera_id"], "action":"approve"}, admin)
    entered.unlink()
    narrow_jpg = fixture("color=white:s=16x18")
    sampled_headers = {}
    request("/v1/device/frame", 201, narrow_jpg, narrow["credential"], gateway=True, extra={
        "Content-Type":"image/jpeg", "X-Watchtower-Sequence":"1", "X-Watchtower-Rotation":"90",
    }, response_headers=sampled_headers)
    timing_headers(sampled_headers, vision=True)
    assert entered.exists()
    time.sleep(.15)
    between_samples = {}
    request("/v1/device/frame", 201, narrow_jpg, narrow["credential"], gateway=True, extra={
        "Content-Type":"image/jpeg", "X-Watchtower-Sequence":"2", "X-Watchtower-Rotation":"90",
    }, response_headers=between_samples)
    timing_headers(between_samples, vision=False)
    workers = request("/v1/diagnostics", 200, token=admin)["gateway"]["vision_workers"]
    assert workers["sampled"] >= 1 and workers["busy_responses"] == 1
    expected = dict(workers["failure_reasons"])
    for reason in ("execution_failed", "invalid_output", "timeout"):
        fail.write_text(reason)
        ticket = request("/v1/pairing", 201, {}, admin)["ticket"]
        failing = request("/v1/device/claim", 201, {"ticket":ticket,"name":"Vision failure fixture","source":"fixture"}, gateway=True)
        camera_id = failing["camera_id"]
        request("/v1/cameras", 200, {"id":camera_id,"action":"approve"}, admin)
        request("/v1/cameras", 200, {"id":camera_id,"mode":"continuous"}, admin)
        posted = request("/v1/device/frame", 201, jpg, failing["credential"], gateway=True, extra={
            "Content-Type":"image/jpeg", "X-Watchtower-Sequence":"1",
        })
        assert posted["recorded"]
        assert request("/v1/recordings/frame?id=" + posted["id"], 200, token=admin).startswith(b"\xff\xd8")
        expected[reason] += 1
    receipt = request("/v1/diagnostic-receipt", 200, token=admin)
    assert "private fixture output" not in json.dumps(receipt)
    recorded_workers = receipt["gateway"]["vision_workers"]
    assert recorded_workers["failure_reasons"] == expected
    assert recorded_workers["failed"] == sum(expected.values())
    assert recorded_workers == request("/v1/diagnostics", 200, token=admin)["gateway"]["vision_workers"]
    print("Gateway worker admission, receipt time, policy rechecks, plan reuse and masked commit passed")
    print("Vision execution, invalid output and timeout classified while recordings were retained")


if __name__ == "__main__":
    temp_parent = tempfile.gettempdir()
    if len(os.fsencode(temp_parent)) > 50:
        temp_parent = "/tmp"
    with tempfile.TemporaryDirectory(prefix="watchtower-capture-worker-") as folder, \
            tempfile.TemporaryDirectory(prefix="wt.", dir=temp_parent) as socket_root:
        verify(Path(folder), Path(socket_root))
