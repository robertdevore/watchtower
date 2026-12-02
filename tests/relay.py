"""Exercise Relay with a trusted, loopback-only TLS fixture."""
import base64
import hashlib
import json
from pathlib import Path
import socket
import ssl
import subprocess
import time
import urllib.error
import urllib.request


def verify_relay(cwd, directory, env, local_request, viewer, *, admin, device, camera, frame, footage, other_frame, refresh):
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    authority = f"127.0.0.1:{port}"
    url = "https://" + authority
    cert = Path(directory) / "relay-fixture.crt"
    key = Path(directory) / "relay-fixture.key"
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                    "-days", "1", "-subj", "/CN=Watchtower Relay fixture",
                    "-addext", "subjectAltName=IP:127.0.0.1", "-out", str(cert), "-keyout", str(key)],
                   cwd=cwd, check=True, capture_output=True)
    key.chmod(0o600)
    opts = ["./watchtower", "relay", authority, "127.0.0.1/32", authority, str(cert), str(key)]
    assert subprocess.run(opts, cwd=cwd, env=env, capture_output=True, timeout=5).returncode != 0
    wrong_host = [*opts[:4], f"localhost:{port}", *opts[5:], "--confirm"]
    rejected = subprocess.run(wrong_host, cwd=cwd, env=env, capture_output=True, timeout=5)
    assert rejected.returncode != 0 and b"cover the configured HTTPS host" in rejected.stderr
    with socket.socket() as probe:
        assert probe.connect_ex(("127.0.0.1", port)) != 0, "Relay enabled without confirmation"
    relay = subprocess.Popen([*opts, "--confirm"], cwd=cwd, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    tls = ssl.create_default_context(cafile=str(cert))

    def relayed(path, expected, token=None, data=None, headers=None, response_headers=None):
        fields = {"Content-Type": "application/json", **(headers or {})}
        if token:
            fields["Authorization"] = "Bearer " + token
        body = json.dumps(data).encode() if data is not None else None
        req = urllib.request.Request(url + path, data=body, headers=fields)
        try:
            response = urllib.request.urlopen(req, context=tls, timeout=4)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            value = response.read()
            assert response.status == expected, (path, expected, response.status, value[:200])
            assert response.headers["Cache-Control"] == "no-store"
            if response_headers is not None:
                response_headers.update((key.lower(), value) for key, value in response.headers.items())
            if response.headers.get_content_type() == "application/json":
                return json.loads(value)
            return value

    try:
        for _ in range(120):
            assert relay.poll() is None, "Relay exited at startup"
            try:
                assert b"Unlock Command" in relayed("/", 200)
                break
            except urllib.error.URLError:
                time.sleep(.05)
        else:
            raise RuntimeError("Relay never became ready")
        live = viewer("Relay live fixture", "live", [camera])
        review = viewer("Relay review fixture", "export", [camera])
        refresh()
        relayed("/v1/session", 401)
        relayed("/v1/session", 401, admin)
        relayed("/v1/session", 401, device)
        relayed("/v1/cameras", 403, review["token"], headers={"Host": "different.example"})
        relayed("/v1/recordings", 403, live["token"])
        freshness = {}
        assert relayed("/v1/live?camera=" + camera, 200, live["token"], response_headers=freshness).startswith(b"\xff\xd8")
        assert 0 < int(freshness["x-watchtower-live-remaining-ms"]) <= 4000
        assert relayed("/v1/live?camera=" + camera + "&quality=compact", 200, live["token"],
                       response_headers=freshness).startswith(b"\xff\xd8")
        assert freshness["x-watchtower-live-quality"] == "compact"
        assert 0 < int(freshness["x-watchtower-live-remaining-ms"]) <= 4000
        relayed("/v1/capabilities", 401, admin)
        relayed("/v1/capabilities", 401, device)
        relayed("/_relay/v1/capabilities", 404, review["token"])
        live_caps = relayed("/v1/capabilities", 200, live["token"])
        review_caps = relayed("/v1/capabilities", 200, review["token"])
        live_operations = {("GET", path) for path in ("/v1/session", "/v1/capabilities", "/v1/cameras", "/v1/live")}
        review_operations = live_operations | {
            ("GET", "/v1/recordings"), ("GET", "/v1/recordings/frame"), ("GET", "/v1/events"), ("POST", "/v1/analyst"),
            ("GET", "/v1/recordings/inspect"), ("GET", "/v1/events/inspect"),
        }
        for advertised, allowed in ((live_caps, live_operations), (review_caps, review_operations)):
            assert advertised["transport"] == "relay" and advertised["event_stream"] is None
            assert {(op["method"], op["path"]) for op in advertised["operations"]} == allowed
        profile = relayed("/v1/session", 200, review["token"])
        assert profile["transport"] == "relay" and profile["recordings"] and not profile["exports"]
        live_camera, = relayed("/v1/cameras?brief=1", 200, review["token"])["cameras"]
        assert live_camera["id"] == camera
        assert not {"receipt_age_ms", "indexed_frames_5s", "recent_motion", "last_recorded"}.intersection(live_camera)
        historical = {}
        assert relayed("/v1/recordings/frame?id=" + frame, 200, review["token"], response_headers=historical) == footage
        assert "x-watchtower-live-remaining-ms" not in historical
        grouped = relayed("/v1/recordings?group=segments&camera=" + camera, 200, review["token"])
        assert grouped["segments"] and grouped["segments"][0]["segment_seconds"] == 30
        other_camera = local_request("/v1/evidence?id=" + other_frame, 200, key=admin)["frame"]["camera_id"]
        assert relayed("/v1/recordings?group=segments&camera=" + other_camera, 200, review["token"])["segments"] == []
        filtered = relayed("/v1/events?kind=motion&zone=Near%20wall&camera=" + camera, 200, review["token"])["events"]
        assert any(row["frame_id"] == frame and row["recording_received_at"] is not None for row in filtered)
        linked = next(row for row in filtered if row["frame_id"] == frame)
        event_path = "/v1/events/inspect?id=" + linked["id"]
        frame_path = "/v1/recordings/inspect?id="
        assert relayed(event_path, 200, review["token"]) == {"event": linked}
        assert relayed(frame_path + frame, 200, review["token"])["recording"]["digest"] == hashlib.sha256(footage).hexdigest()
        relayed(event_path, 403, live["token"])
        relayed(frame_path + frame, 403, live["token"])
        relayed(frame_path + other_frame, 404, review["token"])
        relayed("/v1/events/inspect?id=" + "z" * 22, 404, review["token"])
        assert relayed("/v1/events?kind=motion&camera=" + other_camera, 200, review["token"])["events"] == []
        relayed("/v1/recordings?group=segments&camera=" + camera, 403, live["token"])
        relayed("/v1/recordings/delete", 404, review["token"], {"id": frame, "confirm": True})
        relayed("/v1/recordings/bookmarks", 404, review["token"])
        relayed("/v1/recordings/frame?id=" + other_frame, 404, review["token"])
        answer = relayed("/v1/analyst", 200, review["token"], {"question": "Show motion last 24 hours"})
        assert any(item["recording_id"] == frame for item in answer["evidence"])
        relayed("/v1/analyst", 403, review["token"], {"question": "Show motion"}, {"Origin": "https://other.example"})
        relayed("/v1/evidence?id=" + frame, 404, review["token"])
        relayed("/v1/export/frame?id=" + frame, 404, review["token"])
        relayed("/v1/viewer-sessions", 404, admin)
        relayed("/v1/pairing", 404, review["token"])
        relayed("/v1/pairing/qr", 404, review["token"], {"address": "https://camera.local:8781"})
        relayed("/v1/cameras/inspect?id=" + camera, 404, review["token"])
        relayed("/v1/cameras", 404, admin, {})
        relayed("/v1/device/status", 404, device, {})
        relayed("/_relay/v1/session", 404, review["token"])
        assert local_request("/v1/session", 200, key=admin)["role"] == "administrator"

        if env.get("WATCHTOWER_PLAYWRIGHT"):
            pem = subprocess.check_output(["openssl", "x509", "-in", str(cert), "-pubkey", "-noout"])
            der = subprocess.check_output(["openssl", "pkey", "-pubin", "-outform", "DER"], input=pem)
            spki = base64.b64encode(hashlib.sha256(der).digest()).decode()
            subprocess.run(["node", "tests/browser.cjs"], cwd=cwd, check=True,
                           env=dict(env, WATCHTOWER_BROWSER_URL=url, WATCHTOWER_TEST_TOKEN=review["token"],
                                    WATCHTOWER_RELAY_BROWSER=spki))
        rotated = local_request("/v1/viewer-sessions", 200, {"action": "rotate", "id": review["id"]}, admin)
        relayed("/v1/session", 401, review["token"])
        assert relayed("/v1/session", 200, rotated["token"])["recordings"]
        local_request("/v1/viewer-sessions", 200, {"action": "revoke", "id": review["id"]}, admin)
        relayed("/v1/session", 401, rotated["token"])
        relayed(event_path, 401, rotated["token"])
    finally:
        if relay.poll() is None:
            relay.terminate()
        output, _ = relay.communicate(timeout=10)
        if output:
            print(output.decode())
    print("Relay TLS, scoped viewing, private gateway and viewer revocation passed")
