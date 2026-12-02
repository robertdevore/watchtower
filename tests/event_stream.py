"""Exercise incremental local event delivery and camera-scoped continuation."""
from contextlib import closing
import http.client
import json
import secrets
import sqlite3
import subprocess
import time
from urllib.parse import urlencode


def connect(port, camera, token, **headers):
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=8)
    try:
        connection.request("GET", "/v1/events/stream?" + urlencode({"camera": camera}),
                           headers={"Authorization": "Bearer " + token, **headers})
        return connection, connection.getresponse()
    except BaseException:
        connection.close()
        raise


def next_event(response):
    event = {}
    while True:
        raw = response.readline()
        if not raw:
            return None
        line = raw.decode().rstrip("\r\n")
        if not line and event:
            return event
        if ": " in line and not line.startswith(":"):
            field, value = line.split(": ", 1)
            event[field] = value


def verify_event_stream(cwd, station, env, request, admin, viewer, camera, other):
    authority = env["WATCHTOWER_EVENT_STREAM"]
    port = int(authority.rsplit(":", 1)[1])
    stream = request("/v1/modules", 200, key=admin)["event_stream"]
    assert stream == {"configured": True, "listen": authority, "path": "/v1/events/stream", "feed": "/v1/events/feed"}
    blocked = subprocess.run(["build/watchtower-native", "stream-events", f"0.0.0.0:{port}",
                              "127.0.0.1:" + env["WATCHTOWER_PORT"]], cwd=cwd, env=env,
                             capture_output=True, timeout=3)
    assert blocked.returncode != 0 and b"separate 127.0.0.1 port" in blocked.stderr
    grant = viewer("Local event stream fixture", "review", [camera])
    live_only = viewer("Live-only stream fixture", "live", [camera])
    token = grant["token"]
    path = "/v1/events/feed?" + urlencode({"camera": camera})
    request(path, 401)
    request(path, 403, key=live_only["token"])
    request("/v1/events/feed?" + urlencode({"camera": other}), 404, key=token)
    request(path + "&after=" + "Q" * 22, 410, key=token)
    assert request(path, 200, key=token)["schema"] == "watchtower.event-feed/v1"
    for _ in range(80):
        try:
            connection, response = connect(port, camera, "A" * 43)
            with closing(connection):
                assert response.status == 401
                response.read()
            break
        except ConnectionRefusedError:
            time.sleep(.05)
    else:
        raise AssertionError("event stream listener did not open")
    for camera_id, credential, expected, headers in (
        (other, token, 404, {}),
        (camera, live_only["token"], 403, {}),
        (camera, token, 403, {"Origin": "http://external.example"}),
    ):
        connection, response = connect(port, camera_id, credential, **headers)
        with closing(connection):
            assert response.status == expected
            response.read()
    connection, response = connect(port, camera, token)
    with closing(connection):
        assert response.status == 200
        assert response.getheader("Content-Type") == "text/event-stream"
        assert response.getheader("Cache-Control") == "no-store"
        checkpoint = next_event(response)
        assert checkpoint["event"] == "checkpoint" and checkpoint["id"]
        # Wait past the write deadline while idle, then commit a backdated observation.
        time.sleep(3.2)
        first, hidden, second = [secrets.token_urlsafe(16) for _ in range(3)]
        at = int(time.time() * 1000) - 5000
        with sqlite3.connect(station / "state.sqlite") as db:
            db.executemany("INSERT INTO events(id,camera_id,time,frame_id,kind,detail) VALUES(?,?,?,'','motion','{}')",
                           [(first, camera, at), (hidden, other, at + 1), (second, camera, at - 1)])
        for expected in (first, second):
            event = next_event(response)
            assert event["event"] == "observation" and event["id"] == expected
            observation = json.loads(event["data"])
            assert observation["camera_id"] == camera and observation["id"] == expected
    resumed, response = connect(port, camera, token, **{"Last-Event-ID": first})
    with closing(resumed):
        assert response.status == 200
        assert next_event(response)["id"] == second
        request("/v1/viewer-sessions", 200, {"action": "revoke", "id": grant["id"]}, admin)
        with sqlite3.connect(station / "state.sqlite") as db:
            db.execute("BEGIN IMMEDIATE")
            queued = {row[0] for row in db.execute(
                "SELECT id FROM events WHERE camera_id=? AND rowid>(SELECT rowid FROM events WHERE id=?)",
                (camera, second))}
            post_revocation = secrets.token_urlsafe(16)
            db.execute("INSERT INTO events(id,camera_id,time,frame_id,kind,detail) VALUES(?,?,?,'','post_revocation_fixture','{}')",
                       (post_revocation, camera, int(time.time() * 1000)))
        # A batch authorized before revocation may already be in the stream buffer.
        for _ in range(len(queued) + 1):
            event = next_event(response)
            if event is None:
                break
            assert event["id"] != post_revocation, "revoked stream delivered a newly committed observation"
            assert event["event"] == "observation" and event["id"] in queued, "unexpected observation after revocation"
            queued.remove(event["id"])
        else:
            raise AssertionError("revocation must end the established stream")
    request(path, 401, key=token)
    print("Local incremental event streaming, commit-order resume and viewer revocation passed")
