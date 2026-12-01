"""Measure authenticated Relay playback from a separate private-network peer."""

import argparse
from hashlib import sha256
import http.client
import json
import math
import os
from pathlib import Path
import ssl
import statistics
import subprocess
import tempfile
import time

import core_install


def net_station(args):
    core_install.ROOT = args.bundle.resolve()
    core, gateway = core_install.port(), core_install.port()
    while core == gateway:
        gateway = core_install.port()
    base = f"http://127.0.0.1:{core}"
    lan = f"https://127.0.0.1:{gateway}"
    authority = f"{args.ip}:{args.port}"
    with tempfile.TemporaryDirectory(prefix="watchtower-relay-fixture-") as temporary:
        folder = Path(temporary)
        data = folder / "data"
        cert, key = args.exchange / "relay.pem", folder / "relay.key"
        subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
                        "-subj", "/CN=Watchtower private Relay fixture", "-addext",
                        f"subjectAltName=IP:{args.ip}", "-out", str(cert), "-keyout", str(key)],
                       check=True, capture_output=True)
        key.chmod(0o600)
        env = dict(os.environ, WATCHTOWER_DATA=str(data), WATCHTOWER_PORT=str(core),
                   WATCHTOWER_LAN=f"127.0.0.1:{gateway}", WATCHTOWER_FRAME_WORKERS="2")
        core_install.invoke(env, "init")
        admin = (data / "admin.token").read_text().strip()
        with core_install.station(env, base):
            tls = ssl.create_default_context(cafile=str(data / "device.crt"))
            tls.check_hostname = False  # Trust the exact certificate generated for this fixture.
            grant = core_install.http(base, "/v1/pairing", 201, token=admin, body={})
            camera = core_install.http(lan, "/v1/device/claim", 201, context=tls,
                                       body={"ticket": grant["ticket"], "source": "fixture",
                                             "name": "Private Relay fixture"})
            for change in ({"action": "approve"}, {"mode": "continuous"}):
                core_install.http(base, "/v1/cameras", 200, token=admin,
                                  body={"id": camera["camera_id"], **change})
            frames = []
            for sequence, fixture in enumerate(args.fixture, 1):
                frame = core_install.http(lan, "/v1/device/frame", 201, context=tls,
                                          token=camera["credential"], body=fixture.read_bytes(), headers={
                                              "Content-Type": "image/jpeg",
                                              "X-Watchtower-Sequence": str(sequence),
                                          })
                assert frame["recorded"]
                route = "/v1/recordings/frame?id=" + frame["id"]
                footage = core_install.http(base, route, 200, token=admin)
                assert footage == (data / "media" / (frame["id"] + ".jpg")).read_bytes()
                frames.append({"route": route, "sha256": sha256(footage).hexdigest()})
            viewer = core_install.http(base, "/v1/viewer-sessions", 201, token=admin, body={
                "action": "create", "label": "Private Relay fixture",
                "role": "export", "hours": 1, "cameras": [camera["camera_id"]],
            })
            with subprocess.Popen(["./watchtower", "relay", authority, args.peer, authority,
                                   str(cert.resolve()), str(key), "--confirm"],
                                  cwd=core_install.ROOT, env=env) as relay:
                try:
                    trust = ssl.create_default_context(cafile=str(cert))
                    for _ in range(80):
                        assert relay.poll() is None, "Relay exited at startup"
                        try:
                            connection = http.client.HTTPSConnection(authority, context=trust, timeout=2)
                            try:
                                connection.connect()
                            finally:
                                connection.close()
                            break
                        except ConnectionRefusedError:
                            time.sleep(.05)
                    else:
                        raise RuntimeError("Relay did not start")
                    temporary_receipt = args.exchange / "viewer.tmp"
                    descriptor = os.open(temporary_receipt, os.O_WRONLY | os.O_EXCL | os.O_CREAT, 0o600)
                    with os.fdopen(descriptor, "w") as stream:
                        json.dump({"authority": authority, "token": viewer["token"], "frames": frames,
                                   "management_port": core, "gateway_port": gateway}, stream)
                    temporary_receipt.rename(args.exchange / "viewer.json")
                    deadline = time.monotonic() + 900
                    while relay.poll() is None and time.monotonic() < deadline:
                        if (args.exchange / "stop").exists():
                            return
                        time.sleep(.1)
                    raise RuntimeError("Relay exited or the fixture expired")
                finally:
                    if relay.poll() is None:
                        relay.terminate()


def peer(args):
    fixture = json.loads((args.exchange / "viewer.json").read_text())
    host = fixture["authority"].split(":")[0]
    tls = ssl.create_default_context(cafile=str(args.exchange / "relay.pem"))
    headers = {"Authorization": "Bearer " + fixture["token"]}
    connection = http.client.HTTPSConnection(fixture["authority"], context=tls, timeout=4)

    def fetch(path, status, fields):
        connection.request("GET", path, headers=fields)
        response = connection.getresponse()
        payload = response.read()
        assert response.status == status, (path, response.status, status)
        assert response.headers["Cache-Control"] == "no-store"
        return payload

    try:
        if args.denied:
            assert fetch(fixture["frames"][0]["route"], 403, headers).strip() == b"Relay peer denied"
            return {"outside_cidr_with_valid_token": "denied"}
        for key in ("management_port", "gateway_port"):
            private = http.client.HTTPConnection(host, fixture[key], timeout=2)
            try:
                private.connect()
            except ConnectionRefusedError:
                pass
            else:
                raise AssertionError(f"{key} accepted a connection from the viewer network")
            finally:
                private.close()
        fetch(fixture["frames"][0]["route"], 401, {})
        fetch("/v1/viewer-sessions", 404, headers)
        frames = fixture["frames"]
        start = time.monotonic()
        latencies = []
        for index in range(args.seconds * args.fps):
            target = start + index / args.fps
            time.sleep(max(0, target - time.monotonic()))
            frame = frames[index % len(frames)]
            payload = fetch(frame["route"], 200, headers)
            assert payload.startswith(b"\xff\xd8") and sha256(payload).hexdigest() == frame["sha256"]
            latencies.append((time.monotonic() - target) * 1000)
        ordered = sorted(latencies)
        late = sum(duration > 1000 / args.fps for duration in latencies)
        return {"seconds": args.seconds, "fps": args.fps, "verified_frames": len(latencies),
                "distinct_footage_hashes": len({frame["sha256"] for frame in frames}),
                "beyond_frame_deadline": late,
                "scheduled_to_verified_ms": {"p50": round(statistics.median(ordered), 3),
                                             "p95": round(ordered[math.ceil(.95 * len(ordered)) - 1], 3),
                                             "max": round(ordered[-1], 3)}}
    finally:
        connection.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    subcommands = parser.add_subparsers(dest="mode", required=True)
    station = subcommands.add_parser("station")
    station.add_argument("bundle", type=Path)
    station.add_argument("exchange", type=Path)
    station.add_argument("ip")
    station.add_argument("peer")
    station.add_argument("fixture", nargs="+", type=Path)
    station.add_argument("--port", type=int, default=8782)
    viewer = subcommands.add_parser("viewer")
    viewer.add_argument("exchange", type=Path)
    viewer.add_argument("--seconds", type=int, default=60, choices=range(1, 601), metavar="1..600")
    viewer.add_argument("--fps", type=int, default=2, choices=range(1, 11), metavar="1..10")
    viewer.add_argument("--denied", action="store_true")
    args = parser.parse_args()
    if args.mode == "station":
        net_station(args)
    else:
        print(json.dumps(peer(args)))


if __name__ == "__main__":
    main()
