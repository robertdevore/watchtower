"""Watchtower loopback and TLS integration using generated JPEGs."""
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import os
from pathlib import Path
import socket
import ssl
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parents[1]

def port():
    with socket.socket() as conn:
        conn.bind(("127.0.0.1", 0))
        return conn.getsockname()[1]

def command(*argv, **options):
    return subprocess.run(argv, cwd=ROOT, check=True, **options)

def fixture(pattern):
    return command(
        "ffmpeg", "-v", "error", "-f", "lavfi", "-i", pattern,
        "-frames:v", "1", "-f", "mjpeg", "-", stdout=subprocess.PIPE,
    ).stdout

def main():
    black = fixture("color=black:s=320x240")
    motion = fixture("color=black:s=320x240,drawbox=x=16:y=32:w=140:h=140:c=white:t=fill")
    with tempfile.TemporaryDirectory(prefix="watchtower-tests-") as directory:
        core, gateway = port(), port()
        env = dict(os.environ, WATCHTOWER_DATA=directory, WATCHTOWER_PORT=str(core), WATCHTOWER_LAN=f"127.0.0.1:{gateway}")
        command("./watchtower", "init", env=env, stdout=subprocess.DEVNULL)
        service = subprocess.Popen(["./watchtower", "start"], cwd=ROOT, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        try:
            run(service, Path(directory), core, gateway, env, black, motion)
        except BaseException:
            service.terminate()
            print(service.communicate(timeout=10)[0].decode())
            raise
        finally:
            if service.poll() is None:
                service.terminate()
                service.communicate(timeout=10)

def run(service, root, core, gateway, env, black, motion):
    admin = (root / "admin.token").read_text().strip()
    tls = None

    def request(path, expected, data=None, key="", lan=False, headers=None):
        if isinstance(data, dict):
            data = json.dumps(data).encode()
        fields = {"Content-Type": "application/json"}
        if key:
            fields["Authorization"] = "Bearer " + key
        if headers:
            fields.update(headers)
        base = f"https://127.0.0.1:{gateway}" if lan else f"http://127.0.0.1:{core}"
        call = urllib.request.Request(base + path, data=data, headers=fields)
        try:
            response = urllib.request.urlopen(call, context=tls, timeout=4)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            result = response.read()
            assert response.status == expected, (path, expected, response.status, result[:300])
            if response.headers["Content-Type"].startswith("application/json"):
                return json.loads(result)
            return result

    for _ in range(120):
        assert service.poll() is None, "Watchtower died at startup"
        try:
            request("/v1/health", 200)
            tls = ssl.create_default_context(cafile=str(root / "device.crt"))
            tls.check_hostname = False
            break
        except (urllib.error.URLError, FileNotFoundError):
            time.sleep(.05)
    else:
        raise AssertionError("Service did not become ready")

    # Transport, authorization, enrollment and one-use tickets.
    request("/v1/cameras", 401)
    request("/v1/cameras", 404, {}, admin, lan=True)
    request("/v1/device/claim", 400, {"name": "Invalid", "ticket": "short"}, lan=True)
    request("/v1/device/claim", 413, b"x" * 4097, lan=True)
    ticket = request("/v1/pairing", 201, {}, admin)["ticket"]
    payload = {"name": "Synthetic evaluation", "ticket": ticket, "source": "fixture"}
    from threading import Barrier
    race = Barrier(2)
    def concurrent_claim():
        race.wait()
        try:
            return request("/v1/device/claim", 201, payload, lan=True)
        except AssertionError as error:
            assert error.args[0][2] == 403, error
            return None
    with ThreadPoolExecutor(max_workers=2) as workers:
        devices = [device for device in workers.map(lambda _: concurrent_claim(), range(2)) if device]
    assert len(devices) == 1
    device = devices[0]
    camera, key = device["camera_id"], device["credential"]
    assert request("/v1/device/status", 200, {}, key, True)["state"] == "pending"
    request("/v1/recordings", 401, key=key)

    def submit(seq, jpg, code=201):
        return request("/v1/device/frame", code, jpg, key, True, {
            "Content-Type": "image/jpeg", "X-Watchtower-Sequence": str(seq),
            "X-Watchtower-Captured-At": str(round(time.time() * 1000)),
        })

    submit(1, black, 403)
    request("/v1/cameras", 200, {"id": camera, "action": "approve"}, admin)
    request("/v1/cameras", 400, {"id": camera, "masks": [[0, 0, 1001, 400]]}, admin)
    zone = {"name": "Near wall", "rect": [0, 0, 800, 1000], "threshold": 25, "minimum": .08}
    request("/v1/cameras", 200, {"id": camera, "mode": "motion", "zones": [zone]}, admin)
    submit(1, b"invalid JPEG", 422)
    blacks = submit(1, black)
    assert blacks["recorded"] is False
    time.sleep(.23)
    start = time.perf_counter()
    moving = submit(2, motion)
    duration = time.perf_counter() - start
    assert moving["recorded"] is True
    submit(2, motion, 409)
    request("/v1/live?camera=" + camera, 401)
    assert request("/v1/live?camera=" + camera, 200, key=admin).startswith(b"\xff\xd8")
    recordings = request("/v1/recordings?camera=" + camera, 200, key=admin)["frames"]
    assert len(recordings) == 2, "pre-event frame promotion"
    events = request("/v1/events", 200, key=admin)["events"]
    assert len(events) == 1 and events[0]["frame_id"] == moving["id"]
    assert json.loads(events[0]["detail"])["zone"] == "Near wall"
    request("/v1/events/ack", 200, {"id": events[0]["id"]}, admin)
    assert request("/v1/intelligence", 200, key=admin)["motion"][0]["events"] == 1

    frame = moving["id"]
    stored = request("/v1/recordings/frame?id=" + frame, 200, key=admin)
    manifest = request("/v1/evidence?id=" + frame, 200, key=admin)
    assert manifest["verified"]
    assert manifest["frame"]["digest"] == hashlib.sha256(stored).hexdigest()
    request("/v1/evidence", 200, {"id": frame, "protected": 1}, admin)
    assert request("/v1/evidence?id=" + frame, 200, key=admin)["frame"]["protected"] == 1

    # A full-frame privacy mask should reproduce the black baseline exactly.
    request("/v1/cameras", 200, {"id": camera, "mode": "continuous", "masks": [[0, 0, 1000, 1000]]}, admin)
    request("/v1/live?camera=" + camera, 404, key=admin)
    redacted = submit(3, motion)
    masked = request("/v1/recordings/frame?id=" + redacted["id"], 200, key=admin)
    previous = request("/v1/recordings/frame?id=" + blacks["id"], 200, key=admin)
    assert masked == previous and masked != stored

    request("/v1/properties", 200, {"name": "Synthetic layout", "geometry": [{"label": "Bay", "rect": [0, 0, 500, 500]}]}, admin)
    assert len(request("/v1/properties", 200, key=admin)["properties"]) == 1
    status = command("./watchtower", "status", env=env, capture_output=True, text=True)
    assert json.loads(status.stdout)["recorded_frames"] == 3
    exports = root / "exports"
    exports.mkdir(mode=0o700)
    exported = command("./watchtower", "export", frame, str(exports), env=env, capture_output=True, text=True)
    assert json.loads(exported.stdout)["verified"] and (exports / (frame + ".jpg")).read_bytes() == stored
    clip = exports / "clip.mp4"
    start_at = str(recordings[-1]["received_at"])
    end_at = str(recordings[0]["received_at"] + 1)
    rendered = command("./watchtower", "clip", camera, start_at, end_at, str(clip), env=env, capture_output=True, text=True)
    assert json.loads(rendered.stdout)["kind"] == "transcoded_derivative" and clip.stat().st_size > 500
    codec = command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name", "-of", "csv=p=0", str(clip), capture_output=True, text=True)
    assert codec.stdout.strip() == "h264"
    if env.get("WATCHTOWER_PLAYWRIGHT"):
        command("node", "tests/browser.cjs", env=dict(env, WATCHTOWER_TEST_TOKEN=admin, WATCHTOWER_BROWSER_URL=f"http://127.0.0.1:{core}"))
    module_status = request("/v1/modules", 200, key=admin)["modules"]
    if any(module.get("available") for module in module_status):
        request("/v1/storage", 200, {"object_enabled": 1}, admin)
        time.sleep(.2)
        submit(4, black)
        request("/v1/storage", 200, {"object_enabled": 0}, admin)
        assert not request("/v1/intelligence", 200, key=admin)["detections"]
    time.sleep(4.1)
    request("/v1/live?camera=" + camera, 404, key=admin)
    submit(5, black)
    request("/v1/live?camera=" + camera, 200, key=admin)
    # Frames displayed while recording was off must never be promoted.
    request("/v1/cameras", 200, {"id": camera, "mode": "off", "masks": []}, admin)
    display_only = submit(6, black)
    request("/v1/cameras", 200, {"id": camera, "mode": "motion"}, admin)
    time.sleep(.2)
    promoted = submit(7, motion)
    assert promoted["recorded"]
    request("/v1/recordings/frame?id=" + display_only["id"], 404, key=admin)
    request("/v1/cameras", 200, {"id": camera, "action": "revoke"}, admin)
    request("/v1/device/status", 401, {}, key, True)
    submit(8, black, 403)
    request("/v1/recordings/frame?id=" + frame, 200, key=admin)
    sample = root / "synthetic.mp4"
    command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=8", "-t", "2", "-c:v", "mpeg4", str(sample))
    config = root / "fixture-source.json"
    enrolled = command("./watchtower", "adapter-enroll", "file", str(sample), "File fixture", str(config), env=env, capture_output=True, text=True)
    adapter_id = json.loads(enrolled.stdout)["camera_id"]
    request("/v1/cameras", 200, {"id": adapter_id, "action": "approve"}, admin)
    request("/v1/cameras", 200, {"id": adapter_id, "mode": "continuous"}, admin)
    command("./watchtower", "adapter", str(config), env=env, timeout=12)
    adapter_frames = request("/v1/recordings?camera=" + adapter_id, 200, key=admin)["frames"]
    assert len(adapter_frames) >= 3, adapter_frames
    print(json.dumps({"fixture": "synthetic", "single_lan_loopback_frame_ms": round(duration * 1000, 1), "result": "passed"}))

if __name__ == "__main__":
    main()
