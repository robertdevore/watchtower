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
    service = subprocess.Popen(["./watchtower", "start"], cwd=checkout, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    try:
        exercise(data_root, listen, sample, last_hash)
    except BaseException:
        service.terminate()
        print(service.communicate(timeout=10)[0].decode())
        raise
    finally:
        if service.poll() is None:
            service.terminate()
            service.communicate(timeout=10)


def exercise(root, listen, sample, last_hash):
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
    request("/v1/storage", 200, {"object_enabled": 1}, admin)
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

    first = upload(1, occupied)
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
    print("Isolated model fixture verified grouped observations, analytic masking and persisted zone transitions")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="watchtower-perimeter-inference-") as directory:
        run(Path(directory))
