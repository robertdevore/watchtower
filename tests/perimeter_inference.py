"""Exercise zone presence with a deterministic model in an isolated station."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

from integration import ROOT, fixture, port


def run(root):
    checkout = root / "checkout"
    checkout.mkdir()
    shutil.copytree(ROOT / "src", checkout / "src")
    shutil.copy2(ROOT / "watchtower", checkout)
    build = checkout / "build"
    build.mkdir()
    (build / "watchtower-native").symlink_to(ROOT / "build" / "watchtower-native")
    sample = root / "detections.json"
    last_hash = root / "input-sha256"
    detector = build / "watchtower-vision"
    detector.write_text(f"""#!{sys.executable}
import hashlib, json, pathlib, sys
if sys.argv[1:2] == ["--check"]:
    sys.exit(0 if (pathlib.Path(sys.argv[2]) / "weights").is_file() else 1)
if sys.argv[1:] == ["--capabilities"]:
    print(json.dumps({{"architecture": "fixture"}}))
    sys.exit(0)
pathlib.Path({str(last_hash)!r}).write_text(hashlib.sha256(sys.stdin.buffer.read()).hexdigest())
detections = json.loads(pathlib.Path({str(sample)!r}).read_text())
if detections is None:
    sys.exit(1)
print(json.dumps({{"model": "synthetic-presence-fixture", "detections": detections}}))
""")
    detector.chmod(0o700)
    data_root = root / "station"
    listen = port()
    env = dict(os.environ, WATCHTOWER_DATA=str(data_root), WATCHTOWER_PORT=str(listen))
    env.pop("WATCHTOWER_LAN", None)
    subprocess.run(["./watchtower", "init"], cwd=checkout, env=env, check=True, stdout=subprocess.DEVNULL)
    source = root / "fixture.mlmodelc"
    source.mkdir()
    (source / "weights").write_bytes(b"synthetic detector fixture")
    digest = json.loads(subprocess.check_output(["./watchtower", "model-digest", str(source)], cwd=checkout, env=env))["sha256"]
    install = ["./watchtower", "model-install", str(source), digest, "fixture-1", "fixture-only", "package,forklift"]
    rejected = subprocess.run(install[:3] + ["0" * 64] + install[4:], cwd=checkout, env=env, capture_output=True)
    assert rejected.returncode != 0
    receipt = json.loads(subprocess.check_output(install, cwd=checkout, env=env))
    assert receipt["id"] == digest and receipt["version"] == "fixture-1"
    service = subprocess.Popen(["./watchtower", "start"], cwd=checkout, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    try:
        exercise(data_root, listen, sample, last_hash, digest)
        occupied = subprocess.run(["./watchtower", "model-remove", digest, "--confirm"], cwd=checkout, env=env, capture_output=True)
        assert occupied.returncode != 0 and b"in use" in occupied.stderr
    except BaseException:
        service.terminate()
        print(service.communicate(timeout=10)[0].decode())
        raise
    finally:
        if service.poll() is None:
            service.terminate()
            service.communicate(timeout=10)

    assert subprocess.run(["./watchtower", "model-remove", digest], cwd=checkout, env=env, capture_output=True).returncode != 0
    removed = subprocess.check_output(["./watchtower", "model-remove", digest, "--confirm"], cwd=checkout, env=env)
    assert json.loads(removed)["removed"] == digest and not (data_root / "models" / digest).exists()


def exercise(root, listen, sample, last_hash, digest):
    base = f"http://127.0.0.1:{listen}"
    admin = (root / "admin.token").read_text().strip()

    def request(path, status, body=None, key="", headers=None):
        settings = {"Content-Type": "application/json", **(headers or {})}
        if key:
            settings["Authorization"] = "Bearer " + key
        if isinstance(body, dict):
            body = json.dumps(body).encode()
        try:
            response = urllib.request.urlopen(urllib.request.Request(base + path, data=body, headers=settings), timeout=4)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            payload = response.read()
            assert response.status == status, (path, response.status, payload)
            return json.loads(payload) if response.headers["Content-Type"].startswith("application/json") else payload

    for _ in range(240):
        try:
            request("/v1/health", 200)
            break
        except urllib.error.URLError:
            time.sleep(.05)
    else:
        raise RuntimeError("fixture station did not start")

    pair = request("/v1/pairing", 201, {}, admin)
    claimed = request("/v1/device/claim", 201, {"ticket": pair["ticket"], "name": "Synthetic model input", "source": "fixture"})
    camera, key = claimed["camera_id"], claimed["credential"]
    request("/v1/cameras", 200, {"id": camera, "action": "approve"}, admin)
    request("/v1/detectors", 401)
    catalog = request("/v1/detectors", 200, key=admin)
    assert {model["id"] for model in catalog["models"]} == {"apple-vision", digest}
    assert catalog["hardware"]["architecture"] == "fixture"
    request("/v1/storage", 400, {"object_enabled": 1, "object_model": "f" * 64}, admin)
    request("/v1/storage", 400, {"object_interval_ms": 1000}, admin)
    request("/v1/storage", 200, {
        "object_enabled": 1, "object_model": digest, "object_confidence_percent": 87, "object_interval_ms": 4000,
    }, admin)
    request("/v1/cameras", 200, {"id": camera, "mode": "continuous", "zones": [
        {"name": "Equipment bay", "rect": [550, 0, 1000, 950], "threshold": 25, "minimum": .08,
         "equipment_classes": ["forklift"], "object_classes": ["forklift", "package"]},
    ], "exclusions": [{"rect": [0, 0, 540, 920], "mode": "analytics"}]}, admin)

    picture = fixture("color=black:s=320x240,drawbox=x=20:y=22:w=146:h=150:c=white:t=fill")
    occupied = [{"label": "package", "confidence": .95, "rect": [600, 50, 700, 145]},
                {"label": "forklift", "confidence": .99, "rect": [725, 320, 920, 500]}]

    def upload(seq, recorded):
        sample.write_text(json.dumps(recorded))
        # Make the fixture due without weakening the production sampling interval.
        with sqlite3.connect(root / "state.sqlite") as connection:
            connection.execute("UPDATE cameras SET last_inference=0 WHERE id=?", (camera,))
        time.sleep(.17)
        return request("/v1/device/frame", 201, picture, key,
                       {"Content-Type": "image/jpeg", "X-Watchtower-Sequence": str(seq)})

    def events(kind):
        return [entry for entry in request("/v1/events", 200, key=admin)["events"] if entry["kind"] == kind]

    ignored = {"label": "person", "confidence": .99, "rect": [610, 160, 720, 240]}
    low = {"label": "forklift", "confidence": .86, "rect": [560, 500, 650, 670]}
    first = upload(1, occupied + [ignored, low])
    object_event = json.loads(events("object")[0]["detail"])
    assert object_event["model"] == "coreml/fixture-1/" + digest
    assert {row["label"] for row in object_event["objects"]} == {"package", "forklift"}
    stored = request("/v1/recordings/frame?id=" + first["id"], 200, key=admin)
    assert hashlib.sha256(stored).hexdigest() != last_hash.read_text(), "analysis receives a separately masked JPEG"
    assert not events("package_presence_changed")
    upload(2, occupied)
    assert len(events("object")) == 1, "unchanged aggregate detections are grouped"
    assert len(events("equipment_presence_changed")) == 1
    assert len(events("package_presence_changed")) == 1
    upload(3, None)
    assert len(events("package_presence_changed")) == 1, "failed inference cannot create an absence"
    upload(4, [])
    assert len(events("package_presence_changed")) == 1, "one successful miss cannot clear presence"
    upload(5, [])
    for kind in ["package_presence_changed", "equipment_presence_changed"]:
        entries = events(kind)
        assert [json.loads(entry["detail"])["transition"] for entry in entries] == ["exit", "enter"], entries
        assert all(json.loads(entry["detail"])["zone"] == "Equipment bay" for entry in entries)
    report = request("/v1/reports", 200, {"kind": "zones", "camera_id": camera}, admin)
    transitions = next(section["rows"] for section in report["sections"] if section["name"] == "Confirmed class presence changes")
    assert len(transitions) == 4 and {row["zone"] for row in transitions} == {"Equipment bay"}
    stats = request("/v1/detectors", 200, key=admin)["metrics"][0]
    assert stats["model"] == digest and stats["attempts"] == 5 and stats["successes"] == 4
    (root / "models" / digest / "network.mlmodelc" / "weights").write_bytes(b"changed")
    sixth = upload(6, occupied)
    assert sixth["recorded"], "capture survives detector integrity failure"
    status = request("/v1/detectors", 200, key=admin)["metrics"][0]
    assert status["latest_state"] == "integrity_failed" and status["successes"] == 4
    assert len(events("object")) == 1
    request("/v1/storage", 409, {"object_confidence_percent": 90}, admin)
    request("/v1/storage", 200, {"object_enabled": 0}, admin)
    print("Isolated model fixture verified grouped observations, analytic masking and persisted zone transitions")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="watchtower-perimeter-inference-") as directory:
        run(Path(directory))
