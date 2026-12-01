"""Exercise a freshly built station using a supplied synthetic JPEG."""
import argparse
from contextlib import contextmanager
from hashlib import sha256
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import socket
import ssl
import subprocess
import sys
import tempfile
import threading
import time
from urllib import request


ROOT = Path(__file__).resolve().parents[1]


def port():
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        return listener.getsockname()[1]


def invoke(env, *args, checkout=None):
    return subprocess.run(["./watchtower", *args], cwd=checkout or ROOT, env=env, check=True,
                          stdout=subprocess.PIPE, text=True, timeout=30).stdout


def http(base, path, expected, *, context=None, token=None, body=None, headers=None):
    fields = dict(headers or {})
    if token:
        fields["Authorization"] = "Bearer " + token
    if isinstance(body, dict):
        fields["Content-Type"] = "application/json"
        body = json.dumps(body).encode()
    with request.urlopen(request.Request(base + path, data=body, headers=fields),
                         context=context, timeout=4) as response:
        assert response.status == expected, (path, response.status)
        data = response.read()
        if response.headers.get_content_type() == "application/json":
            return json.loads(data)
        return data


def probe_cameras(env, jpeg):
    class Camera(BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(200)
            if self.path == "/snapshot":
                self.send_header("Content-Type", "image/jpeg")
                payload = jpeg
            else:
                self.send_header("Content-Type", "multipart/x-mixed-replace; boundary=frame")
                payload = b"--frame\r\nContent-Type: image/jpeg\r\n\r\n" + jpeg + b"\r\n--frame--\r\n"
            self.end_headers()
            self.wfile.write(payload)

        def log_message(self, *_):
            pass

    with ThreadingHTTPServer(("127.0.0.1", 0), Camera) as server:
        worker = threading.Thread(target=server.serve_forever)
        worker.start()
        try:
            for kind in ("snapshot", "mjpeg"):
                endpoint = f"http://127.0.0.1:{server.server_port}/{kind}"
                result = invoke(env, "adapter-probe", kind, endpoint, "--confirm")
                assert json.loads(result)["decoded"], kind
        finally:
            server.shutdown()
            worker.join()


@contextmanager
def station(env, base, *, checkout=None):
    with tempfile.TemporaryFile() as logs:
        service = subprocess.Popen(["./watchtower", "start"], cwd=checkout or ROOT, env=env,
                                   stdout=logs, stderr=logs)
        try:
            deadline = time.monotonic() + 15
            while time.monotonic() < deadline:
                assert service.poll() is None, "station exited before readiness"
                try:
                    http(base, "/v1/health", 200)
                    break
                except OSError:
                    time.sleep(0.06)
            else:
                raise RuntimeError("station was not ready")
            yield
        except BaseException:
            logs.seek(0)
            print(logs.read().decode(errors="replace"), file=sys.stderr)
            raise
        finally:
            if service.poll() is None:
                service.terminate()
                service.wait(timeout=10)


def exercise(directory, jpeg, profile, *, replacement=None):
    data = directory / "station"
    core = port()
    gateway = port()
    while gateway == core:
        gateway = port()
    base = f"http://127.0.0.1:{core}"
    lan = f"https://127.0.0.1:{gateway}"
    env = dict(os.environ, WATCHTOWER_DATA=str(data), WATCHTOWER_PORT=str(core),
               WATCHTOWER_LAN=f"127.0.0.1:{gateway}", WATCHTOWER_FRAME_WORKERS="2")
    invoke(env, "preflight", profile)
    probe_cameras(env, jpeg)
    invoke(env, "init")
    token = (data / "admin.token").read_text().strip()

    with station(env, base):
        certificate = data / "device.crt"
        context = ssl.create_default_context(cafile=str(certificate))
        context.check_hostname = False  # The trust store contains the exact local gateway certificate.
        with context.wrap_socket(socket.create_connection(("127.0.0.1", gateway), timeout=4),
                                 server_hostname="127.0.0.1"):
            pass
        invoke(env, "doctor")
        assert b"Watchtower" in http(base, "/", 200)
        ticket = http(base, "/v1/pairing", 201, token=token, body={})["ticket"]
        camera = http(lan, "/v1/device/claim", 201, context=context,
                      body={"ticket": ticket, "source": "fixture", "name": "Core install fixture"})
        camera_id = camera["camera_id"]
        http(base, "/v1/cameras", 200, token=token, body={"id": camera_id, "action": "approve"})
        http(base, "/v1/cameras", 200, token=token, body={"id": camera_id, "mode": "continuous"})
        posted = http(lan, "/v1/device/frame", 201, context=context, token=camera["credential"],
                      body=jpeg, headers={"Content-Type": "image/jpeg", "X-Watchtower-Sequence": "1"})
        assert posted["recorded"]
        route = "/v1/recordings/frame?id=" + posted["id"]
        retained = http(base, route, 200, token=token)
        live = http(base, "/v1/live?camera=" + camera_id, 200, token=token)
        assert retained == live == (data / "media" / (posted["id"] + ".jpg")).read_bytes()

    archive = directory / "backup"
    restored = directory / "restored"
    invoke(env, "backup", "create", str(archive))
    invoke(env, "backup", "verify", str(archive))
    if replacement is not None:
        invoke(env, "preflight", "runtime", checkout=replacement)
        with station(env, base, checkout=replacement):
            invoke(env, "doctor", checkout=replacement)
            assert http(base, route, 200, token=token) == retained
            state = http(lan, "/v1/device/status", 200, context=context, token=camera["credential"], body={})
            assert state["state"] == "active" and state["sequence"] == 1
            next_frame = http(lan, "/v1/device/frame", 201, context=context, token=camera["credential"],
                              body=jpeg, headers={"Content-Type": "image/jpeg", "X-Watchtower-Sequence": "2"})
            assert next_frame["recorded"] and next_frame["id"] != posted["id"]
            assert http(base, "/v1/live?camera=" + camera_id, 200, token=token) == retained
            assert http(base, "/v1/recordings/frame?id=" + next_frame["id"], 200, token=token) == retained

    invoke(env, "backup", "restore", str(archive), str(restored))
    restored_env = dict(env, WATCHTOWER_DATA=str(restored), WATCHTOWER_LAN="")
    restored_token = (restored / "admin.token").read_text().strip()
    with station(restored_env, base):
        assert http(base, route, 200, token=restored_token) == retained
        if replacement is not None:
            history = http(base, "/v1/recordings?camera=" + camera_id, 200, token=restored_token)
            assert [frame["id"] for frame in history["frames"]] == [posted["id"]]
    return sha256(retained).hexdigest()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("fixture", type=Path)
    parser.add_argument("--bundle", type=Path, help="exercise an unpacked runtime bundle")
    parser.add_argument("--upgrade-from", type=Path, help="record with an earlier bundle, then upgrade and roll back")
    args = parser.parse_args()
    if args.upgrade_from and not args.bundle:
        parser.error("--upgrade-from requires the replacement --bundle")
    initial = args.upgrade_from or args.bundle
    if initial:
        ROOT = initial.resolve()
    fixture = args.fixture.read_bytes()
    with tempfile.TemporaryDirectory(prefix="watchtower-core-acceptance-") as folder:
        replacement = args.bundle.resolve() if args.upgrade_from else None
        evidence_digest = exercise(Path(folder), fixture, "runtime" if args.bundle else "station", replacement=replacement)
    evidence = {"core_install": "passed", "fixture_playback_sha256": evidence_digest}
    if args.upgrade_from:
        evidence.update(upgrade="passed", rollback="passed")
    print(json.dumps(evidence))
