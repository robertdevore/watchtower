"""Watchtower loopback and TLS integration using generated JPEGs."""
from concurrent.futures import ThreadPoolExecutor
from contextlib import closing, contextmanager
from csv import DictReader
import base64
import fcntl
import hashlib
import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import runpy
from secrets import token_urlsafe
from queue import Queue
import select
import shutil
import socket
import sqlite3
import ssl
import subprocess
import sys
import tempfile
from threading import Thread
import time
import urllib.error
import urllib.parse
import urllib.request

from cartographer import floor_plan_png, verify_cartographer, verify_property_correlations
from event_stream import verify_event_stream
from command_center import verify_command_center, verify_motion_finding
from exchange import verify_clip_exchange, verify_exchange_exports, verify_overwatch_correlation
from workflows import verify_scheduled_backup_restart, verify_workflows
from perimeter import verify_perimeter, verify_recording_modes
from relay import verify_relay

ROOT = Path(__file__).resolve().parents[1]


@contextmanager
def webhook_receiver(env):
    received = Queue()

    class Receiver(BaseHTTPRequestHandler):
        def do_POST(self):
            payload = self.rfile.read(int(self.headers["Content-Length"]))
            self.send_response(503 if self.server.first else 204)
            self.server.first = False
            self.end_headers()
            received.put((self.path, self.headers.get("Idempotency-Key"),
                          self.headers.get("Authorization"), json.loads(payload)))

        def log_message(self, *_):
            pass

    with ThreadingHTTPServer(("127.0.0.1", 0), Receiver) as listener:
        listener.first = True
        thread = Thread(target=listener.serve_forever)
        thread.start()
        url = f"http://127.0.0.1:{listener.server_port}/alerts"
        child = subprocess.Popen(["./watchtower", "alert-webhook", url, "--confirm"], cwd=ROOT,
                                 env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        try:
            ready, _, _ = select.select([child.stdout], [], [], 10)
            assert ready and child.stdout.readline().strip() == b"Alert webhook ready"
            yield received
        finally:
            if child.poll() is None:
                child.terminate()
            _, errors = child.communicate(timeout=6)
            listener.shutdown()
            thread.join()
            assert child.returncode == 0, errors.decode()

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

def verify_evidence_bundle(env, root, exports, frame, stored, prior_id, prior_bytes, provenance, motion_event):
    bundle = exports / "selected-evidence.json"
    output = exports / "selected-evidence.jpg"
    offline = dict(env, WATCHTOWER_DATA=str(root / "uninitialized"), WATCHTOWER_PORT=str(port()))

    def bundle_command(*args, station=False, success=True):
        result = subprocess.run(["./watchtower", "evidence-bundle", *map(str, args)], cwd=ROOT,
                                env=env if station else offline, capture_output=True, text=True)
        assert (result.returncode == 0) == success, (result.stdout, result.stderr)
        document = json.loads(result.stdout)
        assert (document.get("verified") is True) if success else "error" in document
        return document

    bundle_command("create", bundle, frame, success=False)
    bundle_command("create", bundle, frame, frame, "--confirm", station=True, success=False)
    bundle_command("create", bundle, frame, "z" * 22, "--confirm", station=True, success=False)
    assert not bundle.exists()
    created = bundle_command("create", bundle, frame, prior_id, "--confirm", station=True)
    assert created["frame_ids"] == [frame, prior_id] and bundle.stat().st_mode & 0o777 == 0o600
    published = bundle.read_bytes()
    checksum = hashlib.sha256(published).hexdigest()
    assert created["file_sha256"] == checksum
    assert bundle_command("verify", bundle) == created
    assert bundle_command("verify", bundle, "--sha256", checksum) == created
    bundle_command("verify", bundle, "--sha256", "0" * 64, success=False)
    bundle_command("verify", bundle, "--sha256", "", success=False)
    bundle_command("create", bundle, prior_id, "--confirm", station=True, success=False)
    assert bundle.read_bytes() == published

    replay = bundle_command("replay", bundle, frame, "--sha256", checksum)
    assert replay["available"] and replay["file_sha256"] == checksum
    assert replay["frame_id"] == frame and replay["confirmed_zones"] == [motion_event["zone"]]
    assert replay["motion_events"] == [motion_event]
    assert bundle_command("replay", bundle, frame, "--sha256", checksum) == replay
    missing_comparison = bundle_command("replay", bundle, prior_id, "--sha256", checksum)
    assert not missing_comparison["available"] and missing_comparison["reason"] == "no_motion_comparison"
    bundle_command("replay", bundle, frame, "--sha256", "0" * 64, success=False)
    bundle_command("replay", bundle, frame, success=False)

    envelope = json.loads(published)
    payload = json.loads(envelope["payload_json"])
    first, second = payload["frames"]
    assert first["evidence"]["provenance"] == provenance
    assert first["evidence"]["events"] and first["evidence"]["exports"]
    assert base64.b64decode(first["jpeg_base64"], validate=True) == stored
    assert base64.b64decode(second["jpeg_base64"], validate=True) == prior_bytes
    assert bundle_command("extract", bundle, "z" * 22, output, "--sha256", checksum, success=False)["error"] == "evidence_frame_not_in_bundle"
    bundle_command("extract", bundle, prior_id, output, success=False)
    assert not output.exists()
    receipt = bundle_command("extract", bundle, prior_id, output, "--sha256", checksum)
    assert receipt["jpeg_sha256"] == hashlib.sha256(prior_bytes).hexdigest()
    assert output.read_bytes() == prior_bytes and output.stat().st_mode & 0o777 == 0o600
    bundle_command("extract", bundle, frame, output, "--sha256", checksum, success=False)
    assert output.read_bytes() == prior_bytes
    linked = exports / "linked-evidence.json"
    linked.symlink_to(bundle)
    bundle_command("verify", linked, success=False)
    bundle_command("extract", bundle, frame, linked, "--sha256", checksum, success=False)
    assert linked.is_symlink() and bundle.read_bytes() == published

    changed = exports / "altered-evidence.json"
    first["jpeg_base64"] = second["jpeg_base64"]
    envelope["payload_json"] = json.dumps(payload)
    changed.write_text(json.dumps(envelope))
    assert bundle_command("verify", changed, success=False)["error"] == "evidence_payload_checksum_mismatch"
    envelope["payload_sha256"] = hashlib.sha256(envelope["payload_json"].encode()).hexdigest()
    changed.write_text(json.dumps(envelope))
    assert bundle_command("verify", changed, success=False)["error"] == "evidence_frame_checksum_mismatch"
    report_bundle = exports / "report-evidence.json"
    report_output = exports / "report-only.json"
    source_frame = first["evidence"]["frame"]
    timestamps = [item["evidence"]["frame"]["received_at"] for item in payload["frames"]]
    selection = {"kind": "evidence", "camera_id": source_frame["camera_id"],
                 "from": min(timestamps), "to": max(timestamps) + 1}
    bundle_command("create-report", report_bundle, json.dumps(selection), frame, station=True, success=False)
    boundary = {**selection, "to": source_frame["received_at"], "from": source_frame["received_at"] - 1}
    refused = bundle_command("create-report", report_bundle, json.dumps(boundary), frame, "--confirm",
                             station=True, success=False)
    assert refused["error"] == "evidence_frame_out_of_report_scope" and not report_bundle.exists()
    report_receipt = bundle_command("create-report", report_bundle, json.dumps(selection), frame, prior_id,
                                    "--confirm", station=True)
    report_digest = hashlib.sha256(report_bundle.read_bytes()).hexdigest()
    assert report_receipt["schema"] == "watchtower.evidence-bundle/v2"
    assert report_receipt["report"] == {"kind": "evidence", "from": selection["from"], "to": selection["to"], "run_id": None}
    assert report_receipt["frame_ids"] == [frame, prior_id] and report_receipt["file_sha256"] == report_digest
    assert bundle_command("verify", report_bundle, "--sha256", report_digest) == report_receipt
    assert bundle_command("extract-report", bundle, report_output, "--sha256", checksum,
                          success=False)["error"] == "report_not_in_evidence_bundle"
    bundle_command("extract-report", report_bundle, report_output, "--sha256", checksum, success=False)
    assert not report_output.exists()
    report_extraction = bundle_command("extract-report", report_bundle, report_output, "--sha256", report_digest)
    assert report_extraction["report_sha256"] == hashlib.sha256(report_output.read_bytes()).hexdigest()
    assert report_output.stat().st_mode & 0o777 == 0o600
    report_envelope = json.loads(report_bundle.read_bytes())
    report_payload = json.loads(report_envelope["payload_json"])
    assert json.loads(report_output.read_bytes()) == report_payload["report"]["document"]
    bundle_command("extract-report", report_bundle, report_output, "--sha256", report_digest, success=False)

    # Even internally consistent bytes must obey the declared camera scope.
    other_camera = "z" * 22
    document = report_payload["report"]["document"]
    document["camera_id"] = other_camera
    document["camera_scope"] = [{"camera_id": other_camera}]
    report_envelope["payload_json"] = json.dumps(report_payload)
    report_envelope["payload_sha256"] = hashlib.sha256(report_envelope["payload_json"].encode()).hexdigest()
    changed.write_text(json.dumps(report_envelope))
    assert bundle_command("verify", changed, success=False)["error"] == "evidence_frame_out_of_report_scope"
    assert not Path(offline["WATCHTOWER_DATA"]).exists()


def main():
    black = fixture("color=black:s=320x240")
    motion = fixture("color=black:s=320x240,drawbox=x=16:y=32:w=140:h=140:c=white:t=fill")
    with tempfile.TemporaryDirectory(prefix="watchtower-tests-") as directory:
        station = Path(directory) / "station"
        core, gateway, events = port(), port(), port()
        while len({core, gateway, events}) != 3:
            core, gateway, events = port(), port(), port()
        env = dict(os.environ, WATCHTOWER_DATA=str(station), WATCHTOWER_PORT=str(core),
                   WATCHTOWER_LAN=f"127.0.0.1:{gateway}", WATCHTOWER_EVENT_STREAM=f"127.0.0.1:{events}")
        command("./watchtower", "init", env=env, stdout=subprocess.DEVNULL)
        token_file = station / "admin.token"
        original_token = token_file.read_bytes()
        command("./watchtower", "init", env=env, stdout=subprocess.DEVNULL)
        assert token_file.read_bytes() == original_token
        service = subprocess.Popen(["./watchtower", "start"], cwd=ROOT, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        try:
            evidence = run(service, station, core, gateway, env, black, motion)
            rejected = subprocess.run(["./watchtower", "backup", "create", str(Path(directory) / "locked")], cwd=ROOT, env=env, capture_output=True, text=True)
            assert rejected.returncode != 0 and "station data is in use" in rejected.stderr
            reconcile = subprocess.run(["./watchtower", "storage-reconcile", "--confirm"], cwd=ROOT, env=env, capture_output=True, text=True)
            assert reconcile.returncode != 0 and "station data is in use" in reconcile.stderr
            duplicate = subprocess.run(["./watchtower", "start"], cwd=ROOT, env=dict(env, WATCHTOWER_PORT=str(port())), capture_output=True, text=True, timeout=5)
            assert duplicate.returncode != 0 and "station data is in use" in duplicate.stderr
            rotation = subprocess.run(["./watchtower", "rotate-admin", "--confirm"], cwd=ROOT, env=env, capture_output=True, text=True)
            assert rotation.returncode != 0 and "station data is in use" in rotation.stderr
            assert token_file.read_bytes() == original_token
        except BaseException:
            service.terminate()
            print(service.communicate(timeout=10)[0].decode())
            raise
        finally:
            if service.poll() is None:
                service.terminate()
                service.communicate(timeout=10)
        verify_scheduled_backup_restart(station, env)
        verify_backup(station, env, evidence)

def verify_backup(station, env, evidence):
    backup = station.parent / "backup"
    restored = station.parent / "restored"
    orphan = station / "media" / ("Z" * 22 + ".jpg")
    orphan.write_bytes(evidence["bytes"])
    orphan.chmod(0o600)
    spool = station / "spool" / "test-raw-upload"
    spool.write_bytes(b"raw upload marker")
    spool.chmod(0o600)
    audit = subprocess.run(["./watchtower", "storage-check"], cwd=ROOT, env=env, capture_output=True, text=True)
    assert audit.returncode == 1, audit
    scan = json.loads(audit.stdout)
    assert scan["sqlite_valid"] and scan["media"]["unindexed"] == 1 and not scan["healthy"]

    def offline(*args):
        result = subprocess.run(["./watchtower", *args], cwd=ROOT, env=env, capture_output=True, text=True)
        assert result.returncode == 0, result
        return json.loads(result.stdout)

    # Model a writer crash after commit and before WAL checkpoint.
    command(sys.executable, "-c", """
import os, sqlite3, sys
database = sqlite3.connect(sys.argv[1])
database.execute("PRAGMA journal_mode=WAL")
database.execute("PRAGMA wal_autocheckpoint=0")
database.execute("INSERT INTO properties(id,name,geometry,updated_at) VALUES(?,?,?,?)",
                 ("Q" * 22, "Crash committed fixture", "[]", 1))
database.commit()
os._exit(0)
""", str(station / "state.sqlite"))
    assert (station / "state.sqlite-wal").stat().st_size > 0
    snapshot = offline("backup", "create", str(backup))
    assert snapshot["recordings_verified"] >= 4
    assert not (backup / "spool").exists() and not (backup / "media" / orphan.name).exists()
    assert not list(backup.glob("state.sqlite-*"))
    assert offline("backup", "verify", str(backup))["recordings_verified"] == snapshot["recordings_verified"]
    verify_backup_rejects_live_camera_state(backup, env, evidence["id"])
    assert offline("backup", "restore", str(backup), str(restored))["recordings_verified"] == snapshot["recordings_verified"]
    assert (restored / "spool").is_dir() and not list((restored / "spool").iterdir())
    existing = subprocess.run(["./watchtower", "backup", "restore", str(backup), str(restored)], cwd=ROOT, env=env, capture_output=True)
    assert existing.returncode != 0 and (restored / "admin.token").is_file()
    with sqlite3.connect(restored / "state.sqlite") as database:
        assert database.execute("PRAGMA user_version").fetchone() == (22,)
        assert database.execute("SELECT count(*) FROM frame_capture WHERE frame_id=?", (evidence["id"],)).fetchone() == (1,)
        assert database.execute("SELECT count(*) FROM capture_profiles p WHERE NOT EXISTS (SELECT 1 FROM frame_capture f WHERE f.profile_id=p.id)").fetchone() == (0,)
        assert database.execute("SELECT segment_seconds FROM frames WHERE id=?", (evidence["segment_frame"],)).fetchone() == (12,)
        assert database.execute("SELECT sum(bytes) FROM recorded_minute").fetchone()[0] >= 65536
        assert database.execute("SELECT label FROM recording_bookmarks WHERE frame_id=?", (evidence["id"],)).fetchone() == ("Enrollment review",)
        assert database.execute("SELECT hours FROM event_recording_retention").fetchall() == [(48,)]
        assert database.execute("SELECT retention_hours FROM cameras WHERE name='Synthetic evaluation'").fetchone() == (72,)
        assert database.execute("SELECT bytes=(SELECT coalesce(sum(bytes),0) FROM frames) FROM media_totals WHERE id=1").fetchone() == (1,)
        assert database.execute("SELECT count(*) FROM frames WHERE recorded<>1").fetchone() == (0,)
        assert database.execute("SELECT count(*) FROM viewer_sessions").fetchone() == (0,)
        assert database.execute("SELECT count(*) FROM tickets").fetchone() == (0,)
        assert database.execute("SELECT json_extract(correlation_groups,'$[0].name') FROM properties WHERE name='Association fixture'").fetchone() == ("Shared UPS",)
        assert database.execute("SELECT name FROM cameras ORDER BY name").fetchall() == [
            ("File fixture",), ("Media changes fixture",), ("Synthetic evaluation",),
        ]
        assert database.execute("SELECT count(*) FROM cameras WHERE zone_state<>'{}'").fetchone() == (0,)
        assert database.execute("SELECT count(*) FROM cameras WHERE last_upload<>'null'").fetchone() == (0,)
        assert database.execute("SELECT json_type(zones,'$[0].points') FROM cameras WHERE name='Synthetic evaluation'").fetchone() == ("array",)
        assert database.execute("SELECT coalesce(sum(frames),0) FROM command_ingest").fetchone()[0] > 2
        assert database.execute("SELECT coalesce(sum(ack_samples),0) FROM command_ingest").fetchone()[0] == 3
        assert database.execute("SELECT count(*) FROM command_availability").fetchone()[0] > 0
        if env.get("WATCHTOWER_PLAYWRIGHT"):
            assert database.execute("SELECT name FROM command_layouts WHERE name='Browser command'").fetchone() == ("Browser command",)
        assert database.execute("SELECT status FROM report_runs LIMIT 1").fetchone() == ("complete",)
        assert database.execute("SELECT resolution FROM alerts WHERE resolution='false_positive'").fetchone() == ("false_positive",)
        assert database.execute("SELECT name FROM properties WHERE id=?", ("Q" * 22,)).fetchone() == ("Crash committed fixture",)
        assert database.execute("SELECT f.width,f.height FROM property_floor_plans f JOIN properties p ON f.property_id=p.id WHERE p.name='Synthetic layout'").fetchone() == (64, 48)

    # Exercise a restored pre-index station with its original recordings.
    with sqlite3.connect(restored / "state.sqlite") as database:
        database.executescript("""
            DROP TRIGGER frames_total_insert;
            DROP TRIGGER frames_total_delete;
            DROP TRIGGER frames_total_resize;
            DROP TABLE media_totals;
            DROP TRIGGER recorded_minute_insert;
            DROP TRIGGER recorded_minute_promote;
            DROP TABLE recorded_minute;
            DROP TABLE recording_meter;
            DROP INDEX recording_segments;
            ALTER TABLE frames DROP COLUMN segment_started_at;
            ALTER TABLE frames DROP COLUMN segment_seconds;
            ALTER TABLE cameras DROP COLUMN segment_anchor_at;
            ALTER TABLE cameras DROP COLUMN segment_seconds;
            DROP TABLE motion_baseline_coverage;
            DROP TABLE motion_baseline_policies;
            DROP TABLE motion_baseline_samples;
            DROP TABLE motion_baseline_comparisons;
            DROP TABLE motion_baseline_progress;
            ALTER TABLE cameras DROP COLUMN motion_analysis_after;
            ALTER TABLE cameras DROP COLUMN last_upload;
            DROP INDEX cameras_retention_override;
            ALTER TABLE cameras DROP COLUMN retention_hours;
            DROP TABLE event_recording_retention;
            DROP TABLE frame_capture;
            DROP TABLE capture_profiles;
            ALTER TABLE command_ingest DROP COLUMN charging;
            ALTER TABLE command_ingest DROP COLUMN ack_samples;
            ALTER TABLE command_ingest DROP COLUMN ack_total_ms;
            ALTER TABLE command_ingest DROP COLUMN ack_max_ms;
            PRAGMA user_version=12;
        """)
    restored_env = dict(env, WATCHTOWER_DATA=str(restored))
    restored_env.pop("WATCHTOWER_LAN", None)
    restored_env.pop("WATCHTOWER_EVENT_STREAM", None)
    assert json.loads(command("./watchtower", "storage-check", env=restored_env, capture_output=True).stdout)["healthy"]
    admin_file = restored / "admin.token"
    assert admin_file.read_text().strip() == evidence["admin"]
    unconfirmed = subprocess.run(["./watchtower", "rotate-admin"], cwd=ROOT, env=restored_env, capture_output=True)
    assert unconfirmed.returncode != 0 and admin_file.read_text().strip() == evidence["admin"]

    def rotate():
        result = command("./watchtower", "rotate-admin", "--confirm", env=restored_env, capture_output=True)
        assert json.loads(result.stdout) == {"rotated": True, "restart_required": True} and not result.stderr
        assert admin_file.stat().st_mode & 0o777 == 0o600
        return admin_file.read_text().strip()

    rotated = rotate()
    assert rotated != evidence["admin"] and len(rotated) == 43
    admin_file.chmod(0o644)
    denied = subprocess.run(["./watchtower", "token"], cwd=ROOT, env=restored_env, capture_output=True)
    assert denied.returncode != 0 and not denied.stdout
    refused = subprocess.run(["./watchtower", "rotate-admin", "--confirm"], cwd=ROOT, env=restored_env, capture_output=True)
    assert refused.returncode != 0 and admin_file.read_text().strip() == rotated
    admin_file.chmod(0o600)
    admin_file.write_text("invalid")
    assert (recovered := rotate()) != rotated and len(recovered) == 43
    admin_file.unlink()
    admin_file.symlink_to(station / "admin.token")
    refused = subprocess.run(["./watchtower", "rotate-admin", "--confirm"], cwd=ROOT, env=restored_env, capture_output=True)
    assert refused.returncode != 0 and admin_file.is_symlink()
    assert (station / "admin.token").read_text().strip() == evidence["admin"]
    admin_file.unlink()
    new_admin = rotate()
    assert new_admin not in (evidence["admin"], rotated, recovered) and len(new_admin) == 43
    assert command("./watchtower", "token", env=restored_env, capture_output=True, text=True).stdout.strip() == new_admin

    restored_port = port()
    restored_env["WATCHTOWER_PORT"] = str(restored_port)
    station_service = subprocess.Popen(["./watchtower", "start"], cwd=ROOT, env=restored_env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    try:
        base = f"http://127.0.0.1:{restored_port}"
        for _ in range(120):
            if station_service.poll() is not None:
                output = station_service.communicate(timeout=5)[0].decode()
                raise RuntimeError("restored station exited before startup: " + output)
            try:
                urllib.request.urlopen(base + "/v1/health", timeout=2).close()
                break
            except urllib.error.URLError:
                time.sleep(.05)
        else:
            raise RuntimeError("restored station did not become ready")
        with sqlite3.connect(restored / "state.sqlite") as database:
            assert database.execute("PRAGMA user_version").fetchone() == (22,)
            assert database.execute("SELECT count(*) FROM frame_capture").fetchone() == (0,)
            assert database.execute("SELECT sum(ack_samples),max(ack_max_ms),max(charging) FROM command_ingest").fetchone() == (0, None, None)
            assert database.execute("SELECT count(*) FROM recorded_minute").fetchone() == (0,)
            assert database.execute("SELECT count(*) FROM cameras WHERE retention_hours IS NOT NULL").fetchone() == (0,)
            assert database.execute("SELECT bytes=(SELECT coalesce(sum(bytes),0) FROM frames) FROM media_totals WHERE id=1").fetchone() == (1,)
        for rejected_token in (evidence["admin"], rotated, recovered):
            rejected = urllib.request.Request(base + "/v1/cameras", headers={"Authorization": "Bearer " + rejected_token})
            try:
                urllib.request.urlopen(rejected, timeout=4).close()
            except urllib.error.HTTPError as error:
                assert error.code == 401
                error.close()
            else:
                raise AssertionError("the restarted station accepted a retired administrator token")
        for token, path, body in [
            (new_admin, "/v1/recordings/frame?id=" + evidence["id"], None),
            (evidence["device"], "/v1/device/status", b"{}"),
        ]:
            request = urllib.request.Request(base + path, data=body, headers={"Authorization": "Bearer " + token})
            with urllib.request.urlopen(request, timeout=4) as response:
                if body is None:
                    assert response.read() == evidence["bytes"]
                else:
                    assert json.load(response)["state"] == "active"
        legacy_evidence = urllib.request.Request(base + "/v1/evidence?id=" + evidence["id"],
                                                 headers={"Authorization": "Bearer " + new_admin})
        with urllib.request.urlopen(legacy_evidence, timeout=4) as response:
            metadata = json.load(response)
        assert metadata["verified"] and metadata["provenance"] is None
        verify_camera_retention(base, restored, new_admin, evidence["bytes"], restored_env)
        verify_interrupted_segment(base, restored, new_admin, evidence["bytes"], restored_env)
    finally:
        if station_service.poll() is None:
            station_service.terminate()
            station_service.communicate(timeout=10)

    verify_reconciliation(station, env, orphan, evidence)
    filename = evidence["id"] + ".jpg"
    frame_path = station / "media" / filename
    repair = ("storage-repair", str(backup), evidence["id"])
    unconfirmed = subprocess.run(["./watchtower", *repair], cwd=ROOT, env=env, capture_output=True)
    assert unconfirmed.returncode == 2
    frame_path.unlink()
    assert offline(*repair, "--confirm")["status"] == "restored"
    assert frame_path.read_bytes() == evidence["bytes"]
    frame_path.write_bytes(b"damaged indexed JPEG")
    result = offline(*repair, "--confirm")
    assert (station / result["previous_file"]).read_bytes() == b"damaged indexed JPEG"
    assert frame_path.read_bytes() == evidence["bytes"]
    assert offline(*repair, "--confirm")["status"] == "already_verified"
    different_bytes = b"fixture with a different digest"
    (restored / "media" / filename).write_bytes(different_bytes)
    with sqlite3.connect(restored / "state.sqlite") as db:
        db.execute("UPDATE frames SET bytes=?,digest=? WHERE id=?",
                   (len(different_bytes), hashlib.sha256(different_bytes).hexdigest(), evidence["id"]))
    different = station.parent / "different-backup"
    command("./watchtower", "backup", "create", str(different), env=restored_env, capture_output=True)
    mismatch = subprocess.run(["./watchtower", "storage-repair", str(different), evidence["id"], "--confirm"],
                              cwd=ROOT, env=env, capture_output=True, text=True)
    assert mismatch.returncode != 0 and "disagrees with the current index" in mismatch.stderr
    assert frame_path.read_bytes() == evidence["bytes"]
    frame_path.write_bytes(b"damaged before a blocked publish")
    stage_path = frame_path.with_name("." + evidence["id"] + ".tmp")
    stage_path.touch(mode=0o600)
    failed = subprocess.run(["./watchtower", *repair, "--confirm"], cwd=ROOT, env=env, capture_output=True, text=True)
    receipt = json.loads(failed.stdout)
    assert failed.returncode == 1 and receipt["status"] == "publish_failed" and not frame_path.exists()
    assert (station / receipt["previous_file"]).read_bytes() == b"damaged before a blocked publish"
    stage_path.unlink()
    assert offline(*repair, "--confirm")["status"] == "restored"
    assert frame_path.read_bytes() == evidence["bytes"]
    (backup / "media" / filename).write_bytes(b"tampered backup frame")
    frame_path.unlink()
    rejected = subprocess.run(["./watchtower", *repair, "--confirm"], cwd=ROOT, env=env, capture_output=True, text=True)
    assert rejected.returncode != 0 and "integrity verification" in rejected.stderr and not frame_path.exists()
    audit = subprocess.run(["./watchtower", "storage-check"], cwd=ROOT, env=env, capture_output=True)
    assert audit.returncode == 1 and json.loads(audit.stdout)["media"]["missing"] == 1
    for operation, arguments in [
        ("verify", [str(backup)]),
        ("create", [str(station.parent / "incomplete")]),
        ("restore", [str(backup), str(station.parent / "tampered")]),
    ]:
        result = subprocess.run(["./watchtower", "backup", operation, *arguments], cwd=ROOT, env=env, capture_output=True, text=True)
        assert result.returncode != 0 and "integrity verification" in result.stderr, result
    assert not (station.parent / "tampered").exists()
    assert not (station.parent / "incomplete").exists()
    incomplete = subprocess.run(["./watchtower", "storage-reconcile", "--confirm"], cwd=ROOT, env=env, capture_output=True, text=True)
    decision = json.loads(incomplete.stdout)
    assert incomplete.returncode == 1 and decision["media_before"]["missing"] == 1 and decision["moved"] == []
    print("Offline backup, restore and storage reconciliation passed")


def verify_camera_retention(base, restored, token, jpeg, env):
    def post(path, fields, expected=200):
        request = urllib.request.Request(base + path, data=json.dumps(fields).encode(), headers={
            "Authorization": "Bearer " + token, "Content-Type": "application/json",
        })
        try:
            response = urllib.request.urlopen(request, timeout=6)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            assert response.status == expected
            return json.load(response)

    short, extended, inherited = (token_urlsafe(16) for _ in range(3))
    with sqlite3.connect(restored / "state.sqlite") as database:
        for camera in (short, extended, inherited):
            credential = hashlib.sha256(camera.encode()).hexdigest()
            database.execute("INSERT INTO cameras(id,name,source,credential,state) VALUES (?,?,'fixture',?,'active')",
                             (camera, "Camera retention fixture", credential))
    post("/v1/storage", {"retention_hours": 2})
    post("/v1/cameras", {"id": short, "retention_hours": 1})
    post("/v1/cameras", {"id": extended, "retention_hours": 3})

    now = int(time.time() * 1000)
    digest = hashlib.sha256(jpeg).hexdigest()
    frames = [(token_urlsafe(16), camera, now - age, protected) for camera, age, protected in
              [(short, 5400000, 0), (short, 5400000, 1), (inherited, 5400000, 0), (extended, 9000000, 0)]]
    with sqlite3.connect(restored / "state.sqlite") as database:
        for frame, camera, timestamp, protected in frames:
            path = restored / "media" / (frame + ".jpg")
            path.write_bytes(jpeg)
            path.chmod(0o600)
            database.execute("INSERT INTO frames(id,camera_id,received_at,captured_at,digest,bytes,recorded,protected,masks) "
                             "VALUES(?,?,?,?,?,?,1,?,'[]')", (frame, camera, timestamp, timestamp, digest, len(jpeg), protected))
        first, second = token_urlsafe(16), token_urlsafe(16)
        frame, camera, timestamp, _ = frames[0]
        for event in (first, second):
            database.execute("INSERT INTO events(id,camera_id,time,frame_id,kind,detail) VALUES (?,?,?,?,'motion','{}')",
                             (event, camera, timestamp, frame))
    post("/v1/events/retention", {"id": first, "retention_hours": 3})
    post("/v1/events/retention", {"id": second, "retention_hours": 1})
    assert post("/v1/maintenance", {})["within_quota"]
    assert (restored / "media" / (frame + ".jpg")).read_bytes() == jpeg
    post("/v1/events/retention", {"id": first, "retention_hours": None})
    assert post("/v1/maintenance", {})["within_quota"]
    with sqlite3.connect(restored / "state.sqlite") as database:
        for index, (frame, _, _, _) in enumerate(frames):
            indexed = database.execute("SELECT 1 FROM frames WHERE id=?", (frame,)).fetchone()
            path = restored / "media" / (frame + ".jpg")
            if index == 0:
                assert indexed is None and not path.exists()
                assert database.execute("SELECT 1 FROM event_recording_retention WHERE frame_id=?", (frame,)).fetchone() is None
            else:
                assert indexed == (1,) and path.read_bytes() == jpeg
    print("Camera retention expired only the eligible unprotected recording")

    protected = frames[1][0]
    removable, camera, timestamp, _ = frames[2]
    endpoint = "/v1/recordings/delete"
    bookmarks_path = "/v1/recordings/bookmarks"
    assert post(bookmarks_path, {"id": removable, "action": "save", "label": "Detached frame"})["id"] == removable
    assert post(endpoint, {"id": removable, "confirm": 1}, 400)["error"] == "recording_delete_confirmation_required"
    assert post(endpoint, {"id": protected, "confirm": True}, 409)["error"] == "recording_protected"
    refused = subprocess.run(["./watchtower", "delete-recording", removable], cwd=ROOT, env=env, capture_output=True, text=True)
    assert refused.returncode != 0 and "recording_delete_confirmation_required" in refused.stdout
    event = token_urlsafe(16)
    with sqlite3.connect(restored / "state.sqlite") as database:
        database.execute("INSERT INTO events(id,camera_id,time,frame_id,kind,detail) VALUES (?,?,?,?,'motion','{}')",
                         (event, camera, timestamp, removable))
    post("/v1/events/retention", {"id": event, "retention_hours": 48})

    media = restored / "media"
    detached = restored / "detached-media-fixture"
    media.rename(detached)
    try:
        deleted = json.loads(command("./watchtower", "delete-recording", removable, "--confirm",
                                     env=env, capture_output=True, text=True).stdout)
        assert deleted == {"id": removable, "deleted": True, "media_removal_pending": True}
        post("/v1/maintenance", {})
        assert (detached / (removable + ".jpg")).exists()
    finally:
        detached.rename(media)
    post("/v1/maintenance", {})
    assert post(endpoint, {"id": removable, "confirm": True}) == {
        "id": removable, "deleted": True, "media_removal_pending": False,
    }
    assert not (media / (removable + ".jpg")).exists()
    assert (media / (protected + ".jpg")).read_bytes() == jpeg
    bookmarks_request = urllib.request.Request(base + bookmarks_path + f"?camera={camera}&since={timestamp}&before={timestamp + 1}",
                                               headers={"Authorization": "Bearer " + token})
    with urllib.request.urlopen(bookmarks_request, timeout=4) as response:
        bookmark, = json.load(response)["bookmarks"]
        assert bookmark == {"frame_id": removable, "camera_id": camera, "received_at": timestamp,
                            "label": "Detached frame", "footage_available": 0}
    assert post(bookmarks_path, {"id": removable, "action": "remove"})["removed"]
    with sqlite3.connect(restored / "state.sqlite") as database:
        assert database.execute("SELECT 1 FROM frames WHERE id=?", (removable,)).fetchone() is None
        assert database.execute("SELECT 1 FROM event_recording_retention WHERE event_id=?", (event,)).fetchone() is None
        assert database.execute("SELECT frame_id FROM events WHERE id=?", (event,)).fetchone() == (removable,)
        assert database.execute("SELECT count(*) FROM audit WHERE action=?", ("recording_deleted:" + removable,)).fetchone() == (1,)
        assert database.execute("SELECT bytes=(SELECT sum(bytes) FROM frames) FROM media_totals").fetchone() == (1,)
    print("Manual deletion preserved protected footage and retried pending file removal after volume recovery")


def verify_interrupted_segment(base, restored, token, jpeg, env):
    camera = token_urlsafe(16)
    start = (int(time.time() * 1000) // 30000 - 2) * 30000
    with sqlite3.connect(restored / "state.sqlite") as db:
        db.execute("INSERT INTO cameras(id,name,source,credential,state) VALUES(?,'Interrupted fixture','fixture',?,'disabled')",
                   (camera, hashlib.sha256(camera.encode()).hexdigest()))
        for offset in (1000, 8000, 8001):
            frame = token_urlsafe(16)
            path = restored / "media" / (frame + ".jpg")
            path.write_bytes(jpeg)
            path.chmod(0o600)
            db.execute("INSERT INTO frames(id,camera_id,received_at,captured_at,digest,bytes,recorded,masks) VALUES(?,?,?,?,?,?,1,'[]')",
                       (frame, camera, start + offset, start + offset, hashlib.sha256(jpeg).hexdigest(), len(jpeg)))
    catalogue = json.loads(command("./watchtower", "segments", camera, env=env, capture_output=True, text=True).stdout)
    segment, = catalogue["segments"]
    assert segment["started_at"] == start and segment["segment_seconds"] == 30 and segment["frames"] == 3
    assert segment["last_received_at"] - segment["first_received_at"] == 7001
    output = restored.parent / "interrupted-segment.mp4"
    clip = subprocess.run(["./watchtower", "segment-clip", camera, str(start), "30", str(output)], cwd=ROOT, env=env,
                          capture_output=True, text=True, timeout=15)
    assert clip.returncode and "recording gap" in clip.stdout and not output.exists()
    first = urllib.request.Request(base + "/v1/recordings/frame?id=" + frame, headers={"Authorization": "Bearer " + token})
    with urllib.request.urlopen(first, timeout=4) as response:
        assert response.read() == jpeg
    short = restored.parent / "short-contiguous-selection.mp4"
    command("./watchtower", "clip", camera, str(start + 8000), str(start + 8002), str(short),
            env=env, capture_output=True, text=True, timeout=15)
    codec = command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name",
                    "-of", "csv=p=0", str(short), capture_output=True, text=True)
    assert codec.stdout.strip() == "h264", "short contiguous selections must contain a decodable video stream"
    print("Interrupted legacy segment kept its verified frames and refused continuous export")


def verify_backup_rejects_live_camera_state(backup, env, frame_id):
    with tempfile.TemporaryDirectory(dir=backup.parent, prefix="archive-snapshot-fixture-") as directory:
        folder = Path(directory)
        altered = folder / "archive"
        shutil.copytree(backup, altered)
        database = altered / "state.sqlite"
        manifest = altered / "manifest.json"
        clean_database = database.read_bytes()

        def update_manifest():
            changed = database.read_bytes()
            document = json.loads(manifest.read_text())
            document["files"]["state.sqlite"] = {"bytes": len(changed), "sha256": hashlib.sha256(changed).hexdigest()}
            manifest.write_text(json.dumps(document))

        for column, value in (
            ("last_upload", json.dumps({"id": frame_id, "sequence": 1, "recorded": True})),
            ("health", '{"battery_percent":75}'),
        ):
            database.write_bytes(clean_database)
            with closing(sqlite3.connect(database)) as connection, connection:
                connection.execute(f"UPDATE cameras SET {column}=? WHERE state='active'", (value,))
                assert connection.total_changes > 0
            update_manifest()
            destination = folder / "restored"
            for operation, paths in (("verify", [altered]), ("restore", [altered, destination])):
                result = subprocess.run(["./watchtower", "backup", operation, *paths], cwd=ROOT, env=env,
                                        capture_output=True, text=True, timeout=15)
                assert result.returncode != 0 and "failed validation" in result.stderr, (column, operation, result)
            assert not destination.exists()
        database.write_bytes(clean_database)
        with closing(sqlite3.connect(database)) as connection, connection:
            connection.execute("UPDATE capture_profiles SET configuration='{}' WHERE id=(SELECT profile_id FROM frame_capture WHERE frame_id=?)", (frame_id,))
            assert connection.total_changes == 1
        update_manifest()
        failed = subprocess.run(["./watchtower", "backup", "verify", str(altered)], cwd=ROOT, env=env,
                                capture_output=True, text=True, timeout=15)
        assert failed.returncode != 0 and "failed validation" in failed.stderr
        database.write_bytes(clean_database)
        # Older backup schemas did not include the upload receipt column.
        with closing(sqlite3.connect(database)) as connection, connection:
            connection.execute("ALTER TABLE cameras DROP COLUMN last_upload")
            connection.execute("DROP TABLE frame_capture")
            connection.execute("DROP TABLE capture_profiles")
            connection.execute("PRAGMA user_version=13")
        update_manifest()
        legacy = command("./watchtower", "backup", "verify", str(altered), env=env, capture_output=True, text=True)
        assert json.loads(legacy.stdout)["verified"]


def verify_reconciliation(station, env, orphan, evidence):
    def reconcile(*flags):
        return subprocess.run(["./watchtower", "storage-reconcile", *flags], cwd=ROOT, env=env, capture_output=True, text=True)

    media = station / "media"
    pending_id = "P" * 22
    pending = media / (pending_id + ".jpg")
    pending.write_bytes(evidence["bytes"])
    pending.chmod(0o600)
    with sqlite3.connect(station / "state.sqlite") as db:
        db.execute("INSERT INTO media_purge(id,queued_at) VALUES(?,1)", (pending_id,))

    held = {
        orphan.name: evidence["bytes"],
        ".kujo-private-12345678-1234-1234-1234-123456789abc.tmp": b"partial JPEG",
        "." + "S" * 22 + ".tmp": b"",
    }
    for name, contents in held.items():
        (media / name).write_bytes(contents)
        (media / name).chmod(0o600)
    unknown = media / "operator-note.txt"
    unknown.write_text("test annotation")
    symlink = media / ("Y" * 22 + ".jpg")
    symlink.symlink_to(unknown.name)
    oversized = media / ("X" * 22 + ".jpg")
    with oversized.open("wb") as output:
        output.truncate(1048577)
    oversized.chmod(0o600)

    assert reconcile().returncode == 2
    assert all((media / name).exists() for name in held)
    outcome = reconcile("--confirm")
    result = json.loads(outcome.stdout)
    assert outcome.returncode == 1 and result["unresolved"] == 3, outcome
    assert result["media_before"]["interrupted_writes"] == 2
    assert result["media_before"]["pending_purge"] >= 1
    assert set(result["moved"]) == set(held)
    batch = station / result["batch"]
    assert batch.parent.parent == media and batch.stat().st_mode & 0o777 == 0o700
    assert batch.parent.stat().st_mode & 0o777 == 0o700
    for name, contents in held.items():
        assert not (media / name).exists()
        assert (batch / name).read_bytes() == contents and (batch / name).stat().st_mode & 0o777 == 0o600
    assert (media / (evidence["id"] + ".jpg")).read_bytes() == pending.read_bytes() == evidence["bytes"]
    assert symlink.is_symlink() and unknown.read_text() == "test annotation" and oversized.is_file()

    symlink.unlink()
    unknown.unlink()
    oversized.unlink()
    assert json.loads(command("./watchtower", "storage-check", env=env, capture_output=True).stdout)["healthy"]
    repeated = reconcile("--confirm")
    assert repeated.returncode == 0, repeated
    assert json.loads(repeated.stdout)["moved"] == []
    portable = station.parent / "reconciled-backup"
    command("./watchtower", "backup", "create", str(portable), env=env, capture_output=True)
    assert not (portable / "media" / batch.parent.name).exists()


def verify_ingest_reports(request, root, admin, camera):
    hour_ms = 3_600_000
    hour = (int(time.time()) // 86400 - 1) * 24 + 12
    period = {"camera_id": camera, "from": hour * hour_ms, "to": (hour + 1) * hour_ms}

    def report_rows(document, section):
        return next(block["rows"] for block in document["sections"] if block["name"] == section)

    with sqlite3.connect(root / "state.sqlite") as database:
        database.execute("""
            INSERT INTO command_ingest(camera_id,hour,frames,payload_bytes,process_ms,battery_percent,thermal_level,
                                       sample_at,charging,ack_samples,ack_total_ms,ack_max_ms)
            VALUES(?,?,4,8640,40,90,2,?,1,2,190,110)
        """, (camera, hour, hour * hour_ms + 1))
    schedule = None
    try:
        performance = request("/v1/reports", 200, {**period, "kind": "performance"}, admin)
        measured, = report_rows(performance, "Measured camera ingest")
        assert (measured["camera_id"], measured["accepted_frames"], measured["jpeg_payload_bytes"]) == (camera, 4, 8640)
        assert (measured["mean_processing_ms"], measured["ack_samples"], measured["mean_upload_ack_ms"], measured["ack_max_ms"]) == (10, 2, 95, 110)
        redacted = request("/v1/reports", 200, {**period, "kind": "performance", "redaction": "identifiers"}, admin)
        assert report_rows(redacted, "Measured camera ingest") == [
            {"camera_id": "Camera 1", "observed_hours": 1, "accepted_frames": 4},
        ]
        csv = request("/v1/reports", 200, {**period, "kind": "performance", "format": "csv"}, admin)
        measurements = [row["value"] for row in DictReader(csv.decode().splitlines()) if row["field"] == "mean_upload_ack_ms"]
        assert len(measurements) == 1 and float(measurements[0]) == 95
        weekly = request("/v1/reports", 200, {**period, "kind": "weekly-health"}, admin)
        assert report_rows(weekly, "Latest historical camera health") == [
            {"camera_id": camera, "time": hour * hour_ms, "battery_percent": 90, "thermal_level": 2, "charging": 1},
        ]
        schedule = request("/v1/report-schedules", 201, {"name": "Ingest fixture report", "kind": "performance",
                           "camera_id": camera, "cadence": "daily", "hour": 0}, admin)
        request("/v1/report-maintenance", 200, {}, admin)
        run, = [row for row in request("/v1/report-runs", 200, key=admin)["runs"] if row["schedule_id"] == schedule["id"]]
        archived = request("/v1/report-runs", 200, {"id": run["id"]}, admin)
        assert report_rows(archived, "Measured camera ingest") == [measured]
    finally:
        if schedule is not None:
            request("/v1/report-schedules", 200, {"action": "set_enabled", "id": schedule["id"], "enabled": 0}, admin)
        with sqlite3.connect(root / "state.sqlite") as database:
            database.execute("DELETE FROM command_ingest WHERE camera_id=? AND hour=?", (camera, hour))


def verify_media_changes(request, root, admin, black):
    ticket = request("/v1/pairing", 201, {}, admin)["ticket"]
    camera = request("/v1/device/claim", 201, {"name": "Media changes fixture", "ticket": ticket,
                                               "source": "fixture"}, lan=True)
    camera_id, credential = camera["camera_id"], camera["credential"]
    zone = {"name": "Media changes zone", "rect": [0, 0, 1000, 1000], "threshold": 25, "minimum": .08}
    request("/v1/cameras", 200, {"id": camera_id, "action": "approve"}, admin)
    request("/v1/cameras", 200, {"id": camera_id, "mode": "continuous", "zones": [zone]}, admin)
    wide_white = fixture("color=white:s=640x360")
    wide_black = fixture("color=black:s=640x360")

    def status():
        return request("/v1/device/status", 200, {}, credential, True)["last_upload"]

    def upload(sequence, captured_at, jpeg, expected=201, ack=None):
        headers = {"Content-Type": "image/jpeg", "X-Watchtower-Sequence": str(sequence),
                   "X-Watchtower-Captured-At": str(captured_at)}
        if ack is not None:
            headers["X-Watchtower-Prior-Upload-Ms"] = str(ack)
        return request("/v1/device/frame", expected, jpeg, credential, True, headers)

    # A clock stepped backwards and then reported a value outside the supported range.
    first = upload(1, 2200000000000, black, ack=4321)
    time.sleep(.2)
    assert upload(2, 1000, wide_white[:32], 422)["error"] == "unsupported_jpeg"
    assert status()["id"] == first["id"] and status()["sequence"] == 1
    second = upload(2, 1000, wide_white)
    time.sleep(.55)
    third = upload(4, 9007199254740992, wide_black, ack=4321)
    assert status() == {**third, "captured_at": 0, "sequence": 4}
    history = request("/v1/command/history?camera=" + camera_id, 200, key=admin)["device_health"]
    assert history and all(row["ack_samples"] == 0 and row["mean_upload_ack_ms"] is None for row in history)

    live_path = "/v1/live?camera=" + camera_id
    normalized = (root / "media" / (third["id"] + ".jpg")).read_bytes()
    headers = {}
    assert request(live_path, 200, key=admin, response_headers=headers) == normalized
    assert headers["x-watchtower-live-quality"] == "full"
    scoped = request("/v1/viewer-sessions", 201, {"action": "create", "label": "Compact preview fixture",
                     "role": "live", "hours": 1, "cameras": [camera_id]}, admin)
    compact = request(live_path + "&quality=compact", 200, key=scoped["token"], response_headers=headers)
    assert headers["x-watchtower-live-quality"] == "compact" and headers["x-watchtower-frame"] == third["id"]
    assert 0 < int(headers["x-watchtower-live-remaining-ms"]) <= 4000
    assert compact != normalized and len(compact) < len(normalized)
    preview = root / "exports" / "compact.jpg"
    preview.write_bytes(compact)
    dimensions = command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
                         "stream=width,height", "-of", "csv=p=0:s=x", str(preview),
                         capture_output=True, text=True).stdout.strip()
    assert dimensions == "320x180"
    request(live_path + "&quality=unsupported", 400, key=admin)
    request(live_path + "&quality=compact", 401)
    request(live_path + "&quality=compact", 401, key=credential)
    request(live_path + "&quality=compact", 404, key=admin, lan=True)
    source = root / "media" / (third["id"] + ".jpg")
    source.write_bytes(b"unverified preview source")
    request(live_path + "&quality=compact", 409, key=scoped["token"])
    source.write_bytes(normalized)

    recorded = request("/v1/recordings?camera=" + camera_id, 200, key=admin)["frames"]
    assert [(frame["id"], frame["captured_at"]) for frame in recorded] == [
        (third["id"], 0), (second["id"], 1000), (first["id"], 2200000000000),
    ]
    assert first["received_at"] < second["received_at"] < third["received_at"]
    row = next(row for row in request("/v1/cameras", 200, key=admin)["cameras"] if row["id"] == camera_id)
    assert (row["width"], row["height"]) == (640, 360)

    with sqlite3.connect(root / "state.sqlite") as database:
        changes = database.execute(
            """SELECT frame_id,kind,json_extract(detail,'$.direction') FROM events
               WHERE camera_id=? AND kind IN ('motion','exposure_change')""", (camera_id,),
        ).fetchall()
    assert changes == [(third["id"], "exposure_change", "darker")], changes
    for frame, dimensions in zip(recorded, ("640x360", "640x360", "320x240")):
        image = root / "media" / (frame["id"] + ".jpg")
        assert request("/v1/recordings/frame?id=" + frame["id"], 200, key=admin) == image.read_bytes()
        assert request("/v1/evidence?id=" + frame["id"], 200, key=admin)["verified"]
        decoded = command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
                          "stream=width,height", "-of", "csv=p=0:s=x", str(image),
                          capture_output=True, text=True).stdout.strip()
        assert decoded == dimensions, decoded
    print("Media changes preserved receipt ordering, evidence and playback")


def verify_history_pagination(request, root, admin, viewer, camera, browser_check):
    timestamp = time.time_ns() // 1_000_000 - 3_600_000
    identifiers = [f"{index:022d}" for index in range(253)]
    entries = [(identity, camera, timestamp - (10 if index == 252 else 0))
               for index, identity in enumerate(identifiers)]
    media = [(identity, device, at, at, "a" * 64, 1, 1, "[]") for identity, device, at in entries]
    observations = [(identity, device, at, identity, "motion", json.dumps({"zone": "Café + freight"}))
                    for identity, device, at in entries]
    with sqlite3.connect(root / "state.sqlite") as database:
        database.executemany("INSERT INTO frames(id,camera_id,received_at,captured_at,digest,bytes,recorded,masks) VALUES(?,?,?,?,?,?,?,?)", media)
        database.executemany("INSERT INTO events(id,camera_id,time,frame_id,kind,detail) VALUES(?,?,?,?,?,?)", observations)
    try:
        bounds = {"camera": camera, "since": timestamp - 10, "before": timestamp + 1}
        for endpoint, key_name, size, extra in [
            ("/v1/recordings", "frames", 251, {}),
            ("/v1/events", "events", 250, {"kind": "motion", "zone": "Café + freight"}),
        ]:
            route = endpoint + "?" + urllib.parse.urlencode({**bounds, **extra})
            first = request(route, 200, key=viewer)
            assert first["limit"] == size and first["has_more"]
            assert [entry["id"] for entry in first[key_name]] == identifiers[:size]
            cursor = first["next_cursor"]
            assert cursor == f"{timestamp}.{identifiers[size - 1]}"
            second = request(route + "&cursor=" + cursor, 200, key=viewer)
            assert [entry["id"] for entry in second[key_name]] == identifiers[size:]
            assert not second["has_more"] and second["next_cursor"] is None
            request(route + "&cursor=bogus", 400, key=admin)
            denied = request(route.replace(camera, "Z" * 22) + "&cursor=" + cursor, 200, key=viewer)
            assert denied[key_name] == [] and denied["next_cursor"] is None
            table = key_name
            with sqlite3.connect(root / "state.sqlite") as database:
                database.execute(f"DELETE FROM {table} WHERE id=?", (identifiers[size - 1],))
            assert request(route + "&cursor=" + cursor, 200, key=viewer) == second
        browser_check()
    finally:
        with sqlite3.connect(root / "state.sqlite") as database:
            database.executemany("DELETE FROM events WHERE id=?", [(identity,) for identity in identifiers])
            database.executemany("DELETE FROM frames WHERE id=?", [(identity,) for identity in identifiers])
    print("Scoped history traversed a timestamp tie even after the cursor row was removed")


def run(service, root, core, gateway, env, black, motion):
    admin = (root / "admin.token").read_text().strip()
    tls = None

    def request(path, expected, data=None, key="", lan=False, headers=None, response_headers=None):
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
            if response_headers is not None:
                response_headers.update((name.lower(), value) for name, value in response.headers.items())
            if response.headers["Content-Type"].startswith("application/json"):
                return json.loads(result)
            return result

    for _ in range(400):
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
    request("/v1/capabilities", 401)
    request("/v1/capabilities", 404, key=admin, lan=True)
    capabilities = request("/v1/capabilities", 200, key=admin)
    assert capabilities["schema"] == "watchtower.api-capabilities/v1" and capabilities["api"] == 1
    assert capabilities["role"] == "administrator" and capabilities["transport"] == "local"
    assert capabilities["event_stream"] == {"listen": env["WATCHTOWER_EVENT_STREAM"], "path": "/v1/events/stream"}
    operations = {(op["method"], op["path"]) for op in capabilities["operations"]}
    assert len(operations) == len(capabilities["operations"])
    assert {("GET", "/v1/pairing"), ("POST", "/v1/pairing"), ("POST", "/v1/pairing/qr"), ("GET", "/v1/cameras/inspect"),
            ("POST", "/v1/properties/floor-plan"), ("POST", "/v1/maintenance"),
            ("GET", "/v1/capabilities"), ("GET", "/v1/diagnostics")} <= operations
    assert not any(path.startswith("/v1/device/") or path.startswith("/_") for method, path in operations)
    cli_capabilities = command("./watchtower", "capabilities", env=env, capture_output=True, text=True)
    assert json.loads(cli_capabilities.stdout) == capabilities

    request("/v1/cameras", 401)
    request("/v1/camera-discovery", 401)
    request("/v1/camera-adapters", 401)
    request("/v1/camera-discovery", 404, key=admin, lan=True)
    request("/v1/camera-discovery", 404, {"confirmed": True}, admin, lan=True)
    assert isinstance(request("/v1/camera-discovery", 200, key=admin)["interfaces"], list)
    request("/v1/camera-discovery", 400, {"interface": "invalid-iface", "subnet": "192.168.0.0/24"}, admin)
    request("/v1/camera-discovery", 400, {"interface": "invalid-iface", "subnet": "192.168.0.0/24", "confirmed": True}, admin)
    adapters = {row["kind"]: row for row in request("/v1/camera-adapters", 200, key=admin)["adapters"]}
    assert set(adapters) == {"android", "snapshot", "mjpeg", "rtsp", "file", "avfoundation", "v4l2"}
    assert adapters["file"]["runtime_available"] and not adapters["rtsp"]["audio"]
    request("/v1/cameras", 404, {}, admin, lan=True)
    request("/v1/device/claim", 400, {"name": "Invalid", "ticket": "short"}, lan=True)
    request("/v1/device/claim", 413, b"x" * 4097, lan=True)
    request("/v1/pairing", 401)
    request("/v1/pairing", 404, key=admin, lan=True)
    for cursor in ("", "0", "abc", "9999999999999999"):
        assert request("/v1/pairing?before=" + cursor, 400, key=admin)["error"] == "invalid_pairing_cursor"
    expired_ticket = token_urlsafe(32)
    now = int(time.time() * 1000)
    with sqlite3.connect(root / "state.sqlite") as database:
        database.execute("INSERT INTO tickets VALUES (?,?)", (hashlib.sha256(expired_ticket.encode()).hexdigest(), now - 1000))
        entries = [database.execute("INSERT INTO audit(time,camera_id,action) VALUES(?,NULL,'ticket_created')", (now,)).lastrowid
                   for _ in range(51)]
    request("/v1/device/claim", 403, {"name": "Expired", "ticket": expired_ticket, "source": "fixture"}, lan=True)
    headers = {}
    page = request("/v1/pairing", 200, key=admin, response_headers=headers)
    assert headers["cache-control"] == "no-store" and page["schema"] == "watchtower.pairing-status/v1"
    assert page["available_tickets"] == 0 and page["next_expiry_at"] is None and page["pending_cameras"] == []
    assert [row["id"] for row in page["activity"]] == entries[:0:-1]
    older = request("/v1/pairing?before=" + str(page["next_before"]), 200, key=admin)
    assert [row["id"] for row in older["activity"]] == [entries[0]] and older["next_before"] is None
    with sqlite3.connect(root / "state.sqlite") as database:
        database.executemany("DELETE FROM audit WHERE id=?", [(entry,) for entry in entries])
    pairing = request("/v1/pairing", 201, {}, admin)
    ticket = pairing["ticket"]
    page = request("/v1/pairing", 200, key=admin)
    assert page["available_tickets"] == 1 and page["next_expiry_at"] == pairing["expires_at"]
    assert page["activity"][0]["action"] == "ticket_created" and page["activity"][0]["camera_id"] is None
    assert ticket not in json.dumps(page) and hashlib.sha256(ticket.encode()).hexdigest() not in json.dumps(page)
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
    inspection = "/v1/cameras/inspect?id="
    request(inspection + camera, 401)
    request(inspection + camera, 401, key=key)
    request(inspection + camera, 404, key=admin, lan=True)
    unavailable = request(inspection + "z" * 22, 404, key=admin)
    assert request(inspection + "invalid", 404, key=admin) == unavailable == {"error": "camera_unavailable"}
    description = request(inspection + camera, 200, key=admin)
    assert description["camera"]["state"] == "pending" and description["camera"]["id"] == camera
    assert request("/v1/cameras", 200, key=admin)["cameras"] == [description["camera"]]
    assert key not in json.dumps(description) and hashlib.sha256(key.encode()).hexdigest() not in json.dumps(description)
    assert json.loads(command("./watchtower", "camera-inspect", camera, env=env, capture_output=True, text=True).stdout) == description
    invalid_camera = subprocess.run(["./watchtower", "camera-inspect", "bad"], cwd=ROOT, env=env, capture_output=True, text=True)
    assert invalid_camera.returncode == 2 and json.loads(invalid_camera.stdout) == {"error": "expected_camera_id"}
    page = request("/v1/pairing", 200, key=admin)
    assert page["available_tickets"] == 0 and page["next_expiry_at"] is None
    assert page["pending_cameras"] == [{"id": camera, "name": payload["name"], "source": "fixture"}]
    assert page["activity"][0]["camera_id"] == camera and page["activity"][0]["action"] == "device_claimed"
    request("/v1/pairing", 401, key=key)
    assert request("/v1/device/status", 200, {}, key, True)["state"] == "pending"
    request("/v1/recordings", 401, key=key)
    request("/v1/recordings/delete", 401, {"id": "A" * 22, "confirm": True}, key)

    def submit(seq, jpg, code=201, health=None):
        return request("/v1/device/frame", code, jpg, key, True, {
            "Content-Type": "image/jpeg", "X-Watchtower-Sequence": str(seq),
            "X-Watchtower-Captured-At": str(round(time.time() * 1000)),
            **(health or {}),
        })

    submit(1, black, 403)
    request("/v1/cameras", 200, {"id": camera, "action": "approve"}, admin)
    assert request(inspection + camera, 200, key=admin)["camera"]["state"] == "active"
    page = request("/v1/pairing", 200, key=admin)
    assert page["pending_cameras"] == [] and page["activity"][0]["action"] == "approve"
    assert json.loads(command("./watchtower", "pair-status", env=env, capture_output=True, text=True).stdout) == page
    failed = subprocess.run(["./watchtower", "pair-status", "abc"], cwd=ROOT, env=env, capture_output=True, text=True)
    assert failed.returncode == 2 and json.loads(failed.stdout) == {"error": "invalid_pairing_cursor"}
    qr = "/v1/pairing/qr"
    qr_input = {"address": f"https://127.0.0.1:{gateway}"}
    request(qr, 401, qr_input)
    request(qr, 401, qr_input, key)
    request(qr, 404, qr_input, admin, lan=True)
    assert request(qr, 400, {"address": "http://camera.local:8781"}, admin)["error"] == "invalid_pairing_address"
    assert request("/v1/pairing", 200, key=admin)["available_tickets"] == 0
    qr_headers = {}
    rendered = request(qr, 201, qr_input, admin, response_headers=qr_headers)
    assert qr_headers["cache-control"] == "no-store" and set(rendered) == {"png_base64", "expires_at"}
    assert base64.b64decode(rendered["png_base64"], validate=True).startswith(b"\x89PNG\r\n\x1a\n")
    qr_status = request("/v1/pairing", 200, key=admin)
    assert qr_status["available_tickets"] == 1 and qr_status["next_expiry_at"] == rendered["expires_at"]
    assert request("/v1/cameras", 200, key=admin)["cameras"][0]["retention_hours"] is None
    assert request("/v1/cameras", 400, {"id": camera, "retention_hours": 0}, admin)["error"] == "invalid_camera_retention"
    request("/v1/cameras", 200, {"id": camera, "retention_hours": 2}, admin)
    assert request("/v1/cameras", 200, key=admin)["cameras"][0]["retention_hours"] == 2
    request("/v1/cameras", 200, {"id": camera, "retention_hours": None}, admin)
    assert request("/v1/cameras", 200, key=admin)["cameras"][0]["retention_hours"] is None
    request("/v1/cameras", 200, {"id": camera, "retention_hours": 72}, admin)

    # Reject the final configuration statement after earlier updates in the same write transaction.
    with sqlite3.connect(root / "state.sqlite") as database:
        prior = database.execute("SELECT mode,capture_policy_at,masks FROM cameras WHERE id=?", (camera,)).fetchone()
        database.execute("""CREATE TRIGGER fixture_reject_configuration BEFORE UPDATE OF name ON cameras
                            BEGIN SELECT RAISE(ABORT, 'fixture transaction rollback'); END""")
    try:
        bad = request("/v1/cameras", 500, {"id": camera, "mode": "continuous", "masks": [[0, 0, 1000, 1000]]}, admin)
        assert bad["error"] == "operation_failed"
        with sqlite3.connect(root / "state.sqlite") as database:
            assert database.execute("SELECT mode,capture_policy_at,masks FROM cameras WHERE id=?", (camera,)).fetchone() == prior
    finally:
        with sqlite3.connect(root / "state.sqlite") as database:
            database.execute("DROP TRIGGER fixture_reject_configuration")

    def rule(kind, label, **options):
        return request("/v1/alert-rules", 201, {"kind": kind, "label": label, **options}, admin)["id"]

    def alerts(kind=None, state="active"):
        rows = request("/v1/alerts?state=" + state, 200, key=admin)["alerts"]
        return [row for row in rows if kind is None or row["kind"] == kind]

    motion_rule = rule("motion", "Motion notice", camera_id=camera, cooldown_seconds=300)
    rule("motion", "Browser notification", severity="info")
    zone_rule = rule("zone", "Near-wall activity notice", camera_id=camera, selector="Near wall")
    rule("zone", "Other area notice", selector="Separate room")
    request("/v1/alert-rules", 400, {"kind": "thermal", "label": "Invalid threshold", "threshold": 7}, admin)
    request("/v1/alerts", 401, key=key)
    request("/v1/alerts/webhook-feed", 401, key=key)
    request("/v1/alerts/webhook-feed?since=invalid", 400, key=admin)
    request("/v1/cameras", 400, {"id": camera, "masks": [[0, 0, 1001, 400]]}, admin)
    zone = {"name": "Near wall", "rect": [0, 0, 800, 1000], "threshold": 25, "minimum": .08}
    request("/v1/cameras", 400, {"id": camera, "tags": [" Gate ", "Gate"]}, admin)
    request("/v1/cameras", 200, {"id": camera, "tags": [" Gate ", "North"]}, admin)
    request("/v1/cameras", 200, {"id": camera, "mode": "motion", "zones": [zone]}, admin)
    row = next(row for row in request("/v1/cameras", 200, key=admin)["cameras"] if row["id"] == camera)
    assert json.loads(row["tags"]) == ["Gate", "North"]
    submit(1, b"invalid JPEG", 422)
    with webhook_receiver(env) as webhook:
        # Start the receiver before the frame pair so startup cannot age out the motion reference.
        blacks = submit(1, black)
        assert blacks["recorded"] is False
        # An older station or a restart can leave the compiled zone cell cache empty.
        with sqlite3.connect(root / "state.sqlite") as database:
            database.execute("UPDATE cameras SET motion_cells='' WHERE id=?", (camera,))
        time.sleep(.23)
        start = time.perf_counter()
        moving = submit(2, motion)
        duration = time.perf_counter() - start
        assert moving["recorded"] is True, "motion fixture did not create a recording"
        live_row, = request("/v1/cameras?brief=1", 200, key=admin)["cameras"]
        assert live_row["id"] == camera and live_row["freshness"] == "fresh"
        assert 0 <= live_row["receipt_age_ms"] < 4000 and live_row["indexed_frames_5s"] == 2
        assert live_row["recent_motion"] == live_row["last_recorded"] == 1
        observed_headers = {}
        request("/v1/live?camera=" + camera, 401, response_headers=observed_headers)
        assert "x-watchtower-frame" not in observed_headers
        assert request("/v1/live?camera=" + camera, 200, key=admin, response_headers=observed_headers).startswith(b"\xff\xd8")
        assert observed_headers["x-watchtower-frame"] == moving["id"]
        assert 0 < int(observed_headers["x-watchtower-live-remaining-ms"]) <= 4000
        deliveries = [webhook.get(timeout=12) for _ in range(4)]
        assert deliveries[0][1] == deliveries[1][1]
        assert len({delivery[1] for delivery in deliveries[1:]}) == 3
        for path, identifier, authorization, payload in deliveries:
            assert path == "/alerts" and len(identifier) == 64 and authorization is None
            assert payload == {"schema": "watchtower.alert-notice/v1",
                               "message": "Open Command to review a new alert."}
    with sqlite3.connect(root / "state.sqlite") as database:
        cached, = database.execute("SELECT motion_cells FROM cameras WHERE id=?", (camera,)).fetchone()
        assert json.loads(cached)["Near wall"]
    submit(2, motion, 409)
    recordings = request("/v1/recordings?camera=" + camera, 200, key=admin)["frames"]
    assert len(recordings) == 2, "pre-event frame promotion"
    events = request("/v1/events", 200, key=admin)["events"]
    assert len(events) == 1 and events[0]["frame_id"] == moving["id"]
    assert json.loads(events[0]["detail"])["zone"] == "Near wall"
    filtered_events = "/v1/events?" + urllib.parse.urlencode({"camera": camera, "kind": "motion", "zone": "Near wall"})
    selected, = request(filtered_events, 200, key=admin)["events"]
    assert selected["id"] == events[0]["id"] and selected["recording_received_at"] == moving["received_at"]
    assert request(filtered_events + "&before=" + str(selected["time"]), 200, key=admin)["events"] == []
    assert request("/v1/events?camera=invalid", 400, key=admin)["error"] == "invalid_camera"
    assert request("/v1/events?kind=object%2B", 400, key=admin)["error"] == "invalid_event_kind"
    object_event = token_urlsafe(16)
    with sqlite3.connect(root / "state.sqlite") as database:
        database.execute("INSERT INTO events(id,camera_id,time,frame_id,kind,detail) VALUES(?,?,?,?,?,?)",
                         (object_event, camera, selected["time"], "", "object",
                          json.dumps({"objects": [{"label": "person", "zones": ["Loading Bay", "Café + freight"]}]})))
    try:
        found, = request("/v1/events?kind=object&zone=Loading%20Bay", 200, key=admin)["events"]
        assert found["id"] == object_event and found["recording_received_at"] is None
        assert request("/v1/events/inspect?id=" + object_event, 200, key=admin) == {"event": found}
        unicode_query = urllib.parse.urlencode({"kind": "object", "zone": "Café + freight"})
        assert [row["id"] for row in request("/v1/events?" + unicode_query, 200, key=admin)["events"]] == [object_event]
        assert request("/v1/events?kind=object&zone=Bay", 200, key=admin)["events"] == []
    finally:
        with sqlite3.connect(root / "state.sqlite") as database:
            database.execute("DELETE FROM events WHERE id=?", (object_event,))
    request("/v1/events/ack", 200, {"id": events[0]["id"]}, admin)
    request("/v1/events/retention", 401, {"id": events[0]["id"], "retention_hours": 48}, key)
    request("/v1/events/retention", 400, {"id": events[0]["id"], "retention_hours": 0}, admin)
    request("/v1/events/retention", 200, {"id": events[0]["id"], "retention_hours": 48}, admin)
    assert request("/v1/events", 200, key=admin)["events"][0]["retention_hours"] == 48
    assert request("/v1/intelligence", 200, key=admin)["motion"][0]["events"] == 1
    motion_alert, = [row for row in alerts("motion") if row["rule_id"] == motion_rule]
    zone_alert, = alerts("zone")
    assert motion_alert["rule_id"] == motion_rule and motion_alert["event_id"] == events[0]["id"]
    assert zone_alert["rule_id"] == zone_rule and zone_alert["group_key"] == "Near wall"
    assert request("/v1/alerts/count", 200, key=admin)["unread"] == 3
    request("/v1/alerts", 200, {"id": motion_alert["id"], "action": "acknowledge"}, admin)
    assert request("/v1/alerts/count", 200, key=admin)["unread"] == 2
    request("/v1/alerts", 200, {"id": zone_alert["id"], "action": "false_positive"}, admin)
    assert alerts("zone", "resolved")[0]["resolution"] == "false_positive"
    assert request("/v1/alerts/count", 200, key=admin)["notice"]["label"] == "Browser notification"

    frame = moving["id"]
    stored = request("/v1/recordings/frame?id=" + frame, 200, key=admin)
    manifest = request("/v1/evidence?id=" + frame, 200, key=admin)
    assert manifest["verified"]
    assert manifest["frame"]["digest"] == hashlib.sha256(stored).hexdigest()
    assert [item["id"] for item in manifest["events"]] == [events[0]["id"]]
    provenance = manifest["provenance"]
    assert provenance["schema"] == "watchtower.capture-provenance/v1"
    assert provenance["configuration"]["recording"]["mode"] == "motion"
    assert provenance["configuration"]["recording"]["camera_retention_hours"] == 72
    assert provenance["configuration"]["detection"]["active_zones"][0]["threshold"] == 25
    assert provenance["configuration"]["privacy"]["pixel_masks"] == []
    assert provenance["capture"]["clock"] == "device_reported" and provenance["capture"]["object_sample"] == "disabled"
    assert provenance["capture"]["retained_at_capture"] and provenance["capture"]["motion_comparison"]
    prior = request("/v1/evidence?id=" + blacks["id"], 200, key=admin)["provenance"]
    assert prior["configuration_sha256"] == provenance["configuration_sha256"]
    assert prior["capture"]["pre_event_eligible"] and not prior["capture"]["retained_at_capture"]
    assert not manifest["exports"]
    request("/v1/evidence", 200, {"id": frame, "protected": 1}, admin)
    assert request("/v1/evidence?id=" + frame, 200, key=admin)["frame"]["protected"] == 1

    # A full-frame privacy mask should reproduce the black baseline exactly.
    request("/v1/cameras", 200, {"id": camera, "mode": "continuous", "masks": [[0, 0, 1000, 1000]]}, admin)
    request("/v1/live?camera=" + camera, 404, key=admin)
    redacted = submit(3, motion)
    masked = request("/v1/recordings/frame?id=" + redacted["id"], 200, key=admin)
    previous = request("/v1/recordings/frame?id=" + blacks["id"], 200, key=admin)
    assert masked == previous and masked != stored
    masked_capture = request("/v1/evidence?id=" + redacted["id"], 200, key=admin)["provenance"]
    assert masked_capture["configuration"]["recording"]["mode"] == "continuous"
    assert masked_capture["configuration"]["privacy"]["pixel_masks"] == [[0, 0, 1000, 1000]]
    assert masked_capture["configuration_sha256"] != provenance["configuration_sha256"]
    assert request("/v1/evidence?id=" + frame, 200, key=admin)["provenance"] == provenance

    def viewer(label, role, cameras):
        return request("/v1/viewer-sessions", 201, {
            "action": "create", "label": label, "role": role, "hours": 1, "cameras": cameras,
        }, admin)

    live = viewer("Live operator", "live", [camera])
    assert request("/v1/live?camera=" + camera, 200, key=live["token"]).startswith(b"\xff\xd8")

    property_id = request("/v1/properties", 200, {"name": "Synthetic layout", "geometry": [{"label": "Bay", "rect": [0, 0, 500, 500]}]}, admin)["id"]
    assert len(request("/v1/properties", 200, key=admin)["properties"]) == 1
    status = command("./watchtower", "status", env=env, capture_output=True, text=True)
    assert json.loads(status.stdout)["recorded_frames"] == 3
    exports = root / "exports"
    exports.mkdir(mode=0o700)
    exported = command("./watchtower", "export", frame, str(exports), env=env, capture_output=True, text=True)
    assert json.loads(exported.stdout)["verified"] and (exports / (frame + ".jpg")).read_bytes() == stored
    assert json.loads((exports / (frame + ".json")).read_text())["provenance"] == provenance
    lineage = request("/v1/command/evidence?id=" + frame, 200, key=admin)
    assert lineage["provenance"] == provenance
    assert lineage["exports"][0]["kind"] == "normalized_jpeg" and lineage["exports"][0]["sha256"] == manifest["frame"]["digest"]
    verify_evidence_bundle(env, root, exports, frame, stored, blacks["id"], previous, provenance,
                           json.loads(events[0]["detail"]))
    clip = exports / "clip.mp4"
    start_at = str(recordings[-1]["received_at"])
    end_at = str(recordings[0]["received_at"] + 1)
    rendered = command("./watchtower", "clip", camera, start_at, end_at, str(clip), env=env, capture_output=True, text=True)
    assert json.loads(rendered.stdout)["kind"] == "transcoded_derivative" and clip.stat().st_size > 500
    codec = command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name", "-of", "csv=p=0", str(clip), capture_output=True, text=True)
    assert codec.stdout.strip() == "h264"
    verify_clip_exchange(env, root, camera, int(start_at), int(end_at), recordings)
    request("/v1/viewer-sessions", 400, {"action": "create", "label": "No grants", "role": "export", "cameras": []}, admin)
    request("/v1/session", 401, key=key)
    review = viewer("Review operator", "review", [camera])
    export = viewer("Evidence operator", "export", [camera])
    recording_inspect = "/v1/recordings/inspect?id="
    event_inspect = "/v1/events/inspect?id="
    event_id = events[0]["id"]
    for path, selected in ((recording_inspect, frame), (event_inspect, event_id)):
        request(path + selected, 401)
        request(path + selected, 401, key=key)
        request(path + selected, 403, key=live["token"])
        request(path + selected, 404, key=admin, lan=True)
        missing = request(path + "z" * 22, 404, key=review["token"])
        assert request(path + "invalid", 404, key=review["token"]) == missing
    info = request(recording_inspect + frame, 200, key=admin)
    assert info["recording"]["protected"] == 1 and info["recording"]["digest"] == hashlib.sha256(stored).hexdigest()
    assert request(recording_inspect + frame, 200, key=review["token"]) == info
    assert json.loads(request(recording_inspect + redacted["id"], 200, key=admin)["recording"]["masks"]) == [[0, 0, 1000, 1000]]
    assert request(recording_inspect + redacted["id"], 200, key=export["token"])["recording"]["masks"] == "[]"
    observation = request(event_inspect + event_id, 200, key=admin)
    assert observation["event"]["frame_id"] == frame and observation["event"]["footage_available"] == 1
    assert observation["event"]["retention_hours"] == 48
    assert request(event_inspect + event_id, 200, key=review["token"]) == {"event": {**observation["event"], "retention_hours": None}}
    for name, selected, expected in (("recording", frame, info), ("event", event_id, observation)):
        assert json.loads(command("./watchtower", name, selected, env=env, capture_output=True, text=True).stdout) == expected
        for arguments in ((), ("invalid",), (selected, "extra")):
            failed = subprocess.run(["./watchtower", name, *arguments], cwd=ROOT, env=env, capture_output=True, text=True)
            assert failed.returncode == 2 and json.loads(failed.stdout) == {"error": f"expected_{name}_id"}
        missing = subprocess.run(["./watchtower", name, "z" * 22], cwd=ROOT, env=env, capture_output=True, text=True)
        assert missing.returncode == 1 and "unavailable" in json.loads(missing.stdout)["error"]
    request("/v1/capabilities", 401, key=key)
    live_operations = {("GET", path) for path in ("/v1/session", "/v1/capabilities", "/v1/cameras", "/v1/live")}
    review_operations = live_operations | {
        ("GET", "/v1/recordings"), ("GET", "/v1/recordings/frame"), ("GET", "/v1/events"),
        ("GET", "/v1/recordings/inspect"), ("GET", "/v1/events/inspect"), ("GET", "/v1/events/feed"), ("POST", "/v1/analyst"),
    }
    export_operations = review_operations | {("GET", "/v1/export/frame"), ("POST", "/v1/export/clip"), ("GET", "/v1/evidence")}
    for role, credential, expected in (("live", live, live_operations), ("review", review, review_operations),
                                       ("export", export, export_operations)):
        granted = request("/v1/capabilities", 200, key=credential["token"])
        assert granted["role"] == role and granted["transport"] == "local"
        assert {(op["method"], op["path"]) for op in granted["operations"]} == expected
        assert granted["event_stream"] == (None if role == "live" else capabilities["event_stream"])
        assert set(granted) == {"schema", "api", "role", "transport", "operations", "event_stream"}
    def check_history_browser():
        if env.get("WATCHTOWER_PLAYWRIGHT"):
            command("node", "tests/browser.cjs", env=dict(env, WATCHTOWER_TEST_TOKEN=review["token"],
                WATCHTOWER_BROWSER_URL=f"http://127.0.0.1:{core}", WATCHTOWER_HISTORY_BROWSER="1"))

    verify_history_pagination(request, root, admin, review["token"], camera, check_history_browser)
    clip_path = "/v1/export/clip"
    clip_selection = {"first_frame": recordings[-1]["id"], "last_frame": recordings[0]["id"]}
    request(clip_path, 401, clip_selection)
    request(clip_path, 403, clip_selection, review["token"])
    request(clip_path, 404, clip_selection, admin, lan=True)
    request(clip_path, 404, {**clip_selection, "last_frame": "z" * 22}, export["token"])
    request(clip_path, 400, {"first_frame": clip_selection["last_frame"], "last_frame": clip_selection["first_frame"]}, admin)
    with (root / "spool" / ".browser-clip.lock").open("a") as lock:
        os.fchmod(lock.fileno(), 0o600)
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        assert request(clip_path, 429, clip_selection, export["token"])["error"] == "clip_render_busy"
    clip_headers = {}
    web_clip = request(clip_path, 200, clip_selection, export["token"], response_headers=clip_headers)
    clip_digest = hashlib.sha256(web_clip).hexdigest()
    assert clip_headers["x-watchtower-clip-sha256"] == clip_digest
    assert clip_headers["x-watchtower-clip-frames"] == str(len(recordings)) and web_clip[4:8] == b"ftyp"
    assert clip_headers["content-disposition"] == "attachment; filename=watchtower-clip.mp4"
    export_history = request("/v1/command/evidence?id=" + clip_selection["first_frame"], 200, key=admin)["exports"]
    assert any(item["kind"] == "mp4_clip_endpoint" and item["sha256"] == clip_digest for item in export_history)
    with sqlite3.connect(root / "state.sqlite") as database:
        audit_action = f"clip_exported:{clip_digest}:{clip_selection['first_frame']}:{clip_selection['last_frame']}"
        assert database.execute("SELECT camera_id FROM audit WHERE action=?", (audit_action,)).fetchone() == (camera,)
        latest_id = clip_selection["last_frame"]
        old_received = recordings[0]["received_at"]
        database.execute("UPDATE frames SET received_at=? WHERE id=?", (old_received + 6000, latest_id))
    try:
        assert request(clip_path, 409, clip_selection, admin)["error"] == "clip_recording_gap"
    finally:
        with sqlite3.connect(root / "state.sqlite") as database:
            database.execute("UPDATE frames SET received_at=? WHERE id=?", (old_received, latest_id))
    source = root / "media" / (clip_selection["first_frame"] + ".jpg")
    original_jpeg = source.read_bytes()
    try:
        source.write_bytes(b"x" + original_jpeg[1:])
        assert request(clip_path, 409, clip_selection, export["token"])["error"] == "clip_render_failed"
    finally:
        source.write_bytes(original_jpeg)
    assert not (root / "spool" / ".watchtower-browser-clip").exists()
    bookmarks_path = "/v1/recordings/bookmarks"
    request(bookmarks_path, 401, key=review["token"])
    request(bookmarks_path, 401, {"id": frame, "action": "save", "label": "Private"}, review["token"])
    request(bookmarks_path, 400, {"id": frame, "action": "save", "label": " "}, admin)
    request(bookmarks_path, 200, {"id": frame, "action": "save", "label": "Enrollment"}, admin)
    request(bookmarks_path, 200, {"id": frame, "action": "save", "label": " Enrollment review "}, admin)
    bookmark, = request(bookmarks_path + "?camera=" + camera, 200, key=admin)["bookmarks"]
    assert bookmark["label"] == "Enrollment review" and bookmark["frame_id"] == frame and bookmark["footage_available"] == 1
    listed = request("/v1/viewer-sessions", 200, key=admin)["sessions"]
    assert all("token" not in session and "digest" not in session for session in listed)
    assert {session["role"] for session in listed} == {"live", "review", "export"}
    assert request("/v1/session", 200, key=live["token"])["label"] == "Live operator"
    request("/v1/recordings", 403, key=live["token"])
    request("/v1/events", 403, key=live["token"])
    ask = {"question": "When was movement detected in the Synthetic evaluation last 24 hours?"}
    request("/v1/analyst", 401, ask)
    request("/v1/analyst", 401, ask, key)
    request("/v1/analyst", 403, ask, live["token"])
    request("/v1/analyst", 404, ask, admin, lan=True)
    request("/v1/analyst", 400, {"question": "Where is Alice?"}, review["token"])
    request("/v1/analyst", 400, {"question": "What about yesterday?", "context": {"intent": "motion"}}, review["token"])
    history = request("/v1/analyst", 200, ask, review["token"])
    assert history["schema"] == "watchtower.analyst/v1" and history["context"]["camera_id"] == camera
    assert any(item["recording_id"] == frame and item["kind"] == "motion" for item in history["evidence"])
    followup = request("/v1/analyst", 200, {"question": "What about last 24 hours?", "context": history["context"]}, review["token"])
    assert followup["context"] == history["context"] and followup["count"] == history["count"]
    analyst_cli = command("./watchtower", "analyst", json.dumps(ask), env=env, capture_output=True, text=True)
    assert json.loads(analyst_cli.stdout)["count"] == history["count"]
    request("/v1/session", 404, {}, live["token"], lan=True)
    request("/v1/diagnostics", 401, key=review["token"])
    fixture_minute = int(time.time() // 60) - 6
    with sqlite3.connect(root / "state.sqlite") as database:
        database.execute("UPDATE recording_meter SET started_at=? WHERE id=1", (fixture_minute * 60000,))
        database.execute("INSERT INTO recorded_minute VALUES(?,65536,2)", (fixture_minute,))
    diagnostics = request("/v1/diagnostics", 200, key=admin)
    forecast = diagnostics["recording_forecast"]
    assert forecast["state"] == "measured" and forecast["minutes"] >= 5 and forecast["recorded_bytes"] >= 65536
    expected_rate = forecast["recorded_bytes"] * 1440 / forecast["minutes"]
    assert expected_rate <= forecast["bytes_per_day"] <= expected_rate + 1
    assert forecast["quota_headroom_bytes"] == max(0, diagnostics["settings"]["quota_bytes"] - diagnostics["media_bytes"])
    assert forecast["filesystem_headroom_bytes"] == diagnostics["media_filesystem"]["available_bytes"]
    receipt_path = "/v1/diagnostic-receipt"
    request(receipt_path, 401, key=review["token"])
    request(receipt_path, 401, key=key)
    request(receipt_path, 404, key=admin, lan=True)
    receipt = request(receipt_path, 200, key=admin)
    assert receipt["schema"] == "watchtower.diagnostic-receipt/v1"
    assert set(receipt) == {"schema", "recording_volume", "station_process", "gateway", "pending_media_removals", "recommended_checks"}
    assert set(receipt["recording_volume"]) == {"state", "free_percent"}
    assert 0 <= receipt["recording_volume"]["free_percent"] <= 100
    assert set(receipt["station_process"]) == {"average_cpu_percent_one_core", "peak_rss_bytes"}
    assert set(receipt["gateway"]) == {"state", "ingress", "vision_workers", "upstream_errors"}
    assert set(receipt["gateway"]["ingress"]) == {"capacity", "in_flight", "busy_responses"}
    assert not any(value in json.dumps(receipt) for value in (admin, key, camera, frame, str(root), "Synthetic evaluation", "127.0.0.1"))
    exported = json.loads(command("./watchtower", "diagnostic-receipt", env=env, capture_output=True).stdout)
    assert exported.keys() == receipt.keys() and exported["schema"] == receipt["schema"]
    headroom_check = "review_recording_volume_headroom"
    assert headroom_check not in receipt["recommended_checks"]
    incident_id = "T" * 22
    incident_time = int(time.time() * 1000)
    with sqlite3.connect(root / "state.sqlite") as database:
        database.execute("INSERT INTO events(id,camera_id,time,frame_id,kind,detail) VALUES (?,?,?,'','recording_write_failure',?)",
                         (incident_id, camera, incident_time, '{"reason":"frame_write_failed","write_category":"space_exhausted"}'))
    try:
        after_exhaustion = request(receipt_path, 200, key=admin)
        assert after_exhaustion["recording_volume"]["state"] == "read_write_mount"
        assert after_exhaustion["recommended_checks"].count(headroom_check) == 1
        assert incident_id not in json.dumps(after_exhaustion)
        with sqlite3.connect(root / "state.sqlite") as database:
            database.execute("UPDATE events SET time=? WHERE id=?", (incident_time - 86400001, incident_id))
        assert headroom_check not in request(receipt_path, 200, key=admin)["recommended_checks"]
    finally:
        with sqlite3.connect(root / "state.sqlite") as database:
            database.execute("DELETE FROM events WHERE id=?", (incident_id,))
    request("/v1/zones?camera=" + camera, 401, key=review["token"])
    verify_cartographer(request, root, admin, review["token"], camera, property_id)
    verify_command_center(request, admin, review["token"], camera, frame, len(black) + 2 * len(motion))
    property_cli = command("./watchtower", "properties", property_id, env=env, capture_output=True, text=True)
    assert json.loads(property_cli.stdout)["schema"] == "watchtower.property/v2"
    request("/v1/alerts", 401, key=review["token"])
    request("/v1/reports", 401, {"kind": "motion"}, key=review["token"])
    request("/v1/pairing", 401, {}, review["token"])
    request("/v1/pairing", 401, key=review["token"])
    request(qr, 401, qr_input, review["token"])
    request(inspection + camera, 401, key=review["token"])
    request("/v1/viewer-sessions", 401, {}, review["token"])
    assert request("/v1/recordings/frame?id=" + frame, 200, key=review["token"]) == stored
    visible_events = request("/v1/events", 200, key=review["token"])["events"]
    assert any(event["kind"] == "motion" and event["frame_id"] == frame for event in visible_events)
    listed_motion, = request(filtered_events, 200, key=review["token"])["events"]
    assert listed_motion["frame_id"] == frame and listed_motion["retention_hours"] is None
    request("/v1/evidence?id=" + frame, 403, key=review["token"])
    request("/v1/export/frame?id=" + frame, 403, key=review["token"])
    scoped_manifest = request("/v1/evidence?id=" + frame, 200, key=export["token"])
    assert scoped_manifest["verified"] and scoped_manifest["events"]
    assert "provenance" not in scoped_manifest and "exports" not in scoped_manifest
    assert request("/v1/export/frame?id=" + frame, 200, key=export["token"]) == stored
    renewed = request("/v1/viewer-sessions", 200, {"action": "rotate", "id": export["id"]}, admin)
    assert renewed["expires_at"] == export["expires_at"]
    request("/v1/session", 401, key=export["token"])
    export = renewed
    request("/v1/session", 200, key=export["token"])
    request("/v1/viewer-sessions", 200, {"action": "revoke", "id": live["id"]}, admin)
    request("/v1/session", 401, key=live["token"])
    expiring = viewer("Expiry fixture", "live", [camera])
    with sqlite3.connect(root / "state.sqlite") as database:
        database.execute("UPDATE viewer_sessions SET expires_at = 1 WHERE id = ?", (expiring["id"],))
    request("/v1/session", 401, key=expiring["token"])
    # Administrator reports use retained inputs and return format-specific artifacts.
    for kind in ("daily-activity", "weekly-health", "coverage", "storage", "motion", "objects", "zones", "infrastructure", "evidence", "performance"):
        report = request("/v1/reports", 200, {"kind": kind, "camera_id": camera}, admin)
        assert report["schema"] == "watchtower.report/v1" and report["sections"]
        assert [row["camera_id"] for row in report["camera_scope"]] == [camera]
        if kind == "motion":
            assert report["sections"][0]["rows"][0]["observations"] == 1
        if kind == "evidence":
            assert any(row["frame_id"] == frame and row["result"] == "verified" for row in report["sections"][0]["rows"])
    verify_ingest_reports(request, root, admin, camera)
    request("/v1/reports", 400, {"kind": "motion", "from": 0, "to": 0}, admin)
    request("/v1/reports", 400, {"kind": "motion", "format": "pdf"}, admin)
    for output, marker in [("csv", b"section,source,row,field,value"), ("markdown", b"# Motion Activity Report"), ("html", b"<!doctype html>")]:
        artifact = request("/v1/reports", 200, {"kind": "motion", "format": output}, admin)
        assert marker in artifact
    protected_report = request("/v1/reports", 200, {"kind": "evidence", "camera_id": camera, "redaction": "identifiers"}, admin)
    assert protected_report["camera_id"] == "Camera 1" and protected_report["camera_scope"][0]["name"] == "Camera 1"
    assert all("frame_id" not in row and "digest" not in row for row in protected_report["sections"][0]["rows"])
    brief = request("/v1/reports", 200, {"kind": "motion", "camera_id": camera, "format": "packwrite"}, admin)
    assert b"# Watchtower investigation brief" in brief and camera.encode() not in brief and b"Synthetic evaluation" not in brief
    if env.get("WATCHTOWER_PACKWRITE"):
        review_pack = root.parent / "review-pack"
        bridge = ["./watchtower", "report-pack", env["WATCHTOWER_PACKWRITE"], str(review_pack)]
        missing_scope = subprocess.run([*bridge, '{"kind":"motion"}', "--confirm"], cwd=ROOT,
                                       env=env, capture_output=True, timeout=15)
        assert missing_scope.returncode != 0 and not review_pack.exists()
        selection = json.dumps({"kind": "motion", "camera_id": camera, "format": "json", "redaction": "none"})
        refused_path = root.parent / "refused-pack"
        refused = subprocess.run(["./watchtower", "report-pack", "/usr/bin/false", str(refused_path),
                                  selection, "--confirm"], cwd=ROOT, env=env, capture_output=True, timeout=15)
        assert refused.returncode != 0 and b"PackWrite validation failed" in refused.stderr
        assert not refused_path.exists()
        command(*bridge, selection, "--confirm", env=env, timeout=20)
        pack_report = review_pack / "agent" / "REPORT.md"
        report_text = pack_report.read_bytes()
        assert b"# Watchtower investigation brief" in report_text and b"Camera 1" in report_text
        assert camera.encode() not in report_text and b"Synthetic evaluation" not in report_text
        assert (review_pack.stat().st_mode & 0o777) == 0o700
        assert (pack_report.stat().st_mode & 0o777) == 0o600
        duplicate = subprocess.run([*bridge, selection, "--confirm"], cwd=ROOT, env=env,
                                   capture_output=True, timeout=15)
        assert duplicate.returncode != 0 and pack_report.read_bytes() == report_text
    cli_report = command("./watchtower", "report", '{"kind":"storage"}', env=env, capture_output=True, text=True)
    assert json.loads(cli_report.stdout)["kind"] == "storage"
    schedule = request("/v1/report-schedules", 201, {"name": "Nightly review", "kind": "daily-activity", "camera_id": camera, "cadence": "daily", "hour": 0}, admin)
    request("/v1/report-maintenance", 200, {}, admin)
    request("/v1/report-maintenance", 200, {}, admin)
    history = [run for run in request("/v1/report-runs", 200, key=admin)["runs"] if run["schedule_id"] == schedule["id"]]
    assert len(history) == 1 and history[0]["status"] == "complete", history
    verify_exchange_exports(env, root, camera, frame, stored)
    archived = request("/v1/report-runs", 200, {"id": history[0]["id"]}, admin)
    assert archived["to"] - archived["from"] == 86400000
    saved_bundle = exports / "scheduled-report-bundle.json"
    saved_selection = json.dumps({"run_id": history[0]["id"]})
    saved = command("./watchtower", "evidence-bundle", "create-report", str(saved_bundle),
                    saved_selection, "--confirm", env=env, capture_output=True, text=True)
    saved_receipt = json.loads(saved.stdout)
    assert saved_receipt["frame_ids"] == [] and saved_receipt["report"]["run_id"] == history[0]["id"]
    saved_report = exports / "scheduled-report.json"
    offline = dict(env, WATCHTOWER_DATA=str(root / "no-station"), WATCHTOWER_PORT=str(port()))
    command("./watchtower", "evidence-bundle", "extract-report", str(saved_bundle), str(saved_report),
            "--sha256", saved_receipt["file_sha256"], env=offline, capture_output=True)
    assert json.loads(saved_report.read_bytes()) == archived
    if env.get("WATCHTOWER_REPORT_PDF_BROWSER"):
        chromium = env["WATCHTOWER_REPORT_PDF_BROWSER"]
        for mode, selection in (("report", {"kind": "evidence", "camera_id": camera}),
                                ("run", {"id": history[0]["id"]})):
            destination = root.parent / f"{mode}.pdf"
            pdf_command = ["./watchtower", "report-pdf", chromium, str(destination), mode, json.dumps(selection)]
            receipt = command(*pdf_command, env=env, timeout=40, capture_output=True, text=True)
            assert json.loads(receipt.stdout) == {"format": "pdf", "path": str(destination)}
            original_pdf = destination.read_bytes()
            assert original_pdf.startswith(b"%PDF-") and original_pdf.rstrip().endswith(b"%%EOF")
            assert (destination.stat().st_mode & 0o777) == 0o600
            refused = subprocess.run(pdf_command, cwd=ROOT, env=env, capture_output=True, timeout=15)
            assert refused.returncode != 0 and destination.read_bytes() == original_pdf
        failed_pdf = root.parent / "failed.pdf"
        failed = subprocess.run(["./watchtower", "report-pdf", "/usr/bin/false", str(failed_pdf),
                                 "report", '{"kind":"storage"}'], cwd=ROOT, env=env,
                                capture_output=True, timeout=15)
        assert failed.returncode != 0 and not failed_pdf.exists()
    request("/v1/report-schedules", 200, {"action": "set_enabled", "id": schedule["id"], "enabled": 0}, admin)
    if env.get("WATCHTOWER_PLAYWRIGHT"):
        command("node", "tests/browser.cjs", env=dict(env, WATCHTOWER_TEST_TOKEN=admin,
            WATCHTOWER_BROWSER_URL=f"http://127.0.0.1:{core}", WATCHTOWER_EVIDENCE_FRAME=frame,
            WATCHTOWER_BROWSER_PLAN_B64=base64.b64encode(floor_plan_png()).decode()))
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
    # Health, maintenance windows, grouping and recovery are driven by camera input.
    rule("battery", "Battery threshold", camera_id=camera, threshold=20, cooldown_seconds=300)
    rule("thermal", "Thermal threshold", camera_id=camera, threshold=3, severity="critical")
    offline_rule = rule("camera_offline", "Camera availability", camera_id=camera, cooldown_seconds=1)
    rule("storage", "Storage health")
    rule("summary", "Daily summary", severity="info")
    now = int(time.time() * 1000)
    mute = request("/v1/alert-windows", 201, {
        "camera_id": camera, "starts_at": now - 100, "ends_at": now + 60000, "reason": "Camera service",
    }, admin)["id"]
    health = {"X-Watchtower-Battery": "12", "X-Watchtower-Thermal": "4", "X-Watchtower-Charging": "0"}
    time.sleep(.2)
    submit(8, motion, health={**health, "X-Watchtower-Prior-Upload-Ms": "220"})
    assert not alerts("battery") and not alerts("thermal")
    request("/v1/alert-windows", 200, {"action": "remove", "id": mute}, admin)
    time.sleep(.2)
    submit(9, motion, health={**health, "X-Watchtower-Prior-Upload-Ms": "80"})
    battery, = alerts("battery")
    thermal, = alerts("thermal")
    assert int(json.loads(battery["detail"])["value"]) == 12 and thermal["severity"] == "critical"
    time.sleep(.2)
    submit(10, motion, health={**health, "X-Watchtower-Prior-Upload-Ms": "15001"})
    refreshed, = alerts("battery")
    assert refreshed["id"] == battery["id"] and refreshed["occurrences"] == 2
    assert refreshed["last_notice"] == battery["last_notice"]
    request("/v1/alerts", 200, {"id": battery["id"], "action": "resolve"}, admin)
    time.sleep(.2)
    submit(11, motion, health=health)
    assert not alerts("battery"), "cooldown after manual resolution"
    time.sleep(.2)
    submit(12, motion, health={**health, "X-Watchtower-Thermal": "1", "X-Watchtower-Charging": "1",
                              "X-Watchtower-Prior-Upload-Ms": "0"})
    assert alerts("thermal", "resolved")[0]["resolution"] == "condition_cleared"

    health_history = request("/v1/command/history?camera=" + camera, 200, key=admin)["device_health"]
    assert (health_history[-1]["battery_percent"], health_history[-1]["thermal_level"]) == (12, 1)
    assert health_history[-1]["charging"] == 1
    measured = [row for row in health_history if row["ack_samples"]]
    assert sum(row["ack_samples"] for row in measured) == 3
    assert sum(row["ack_samples"] * row["mean_upload_ack_ms"] for row in measured) == 300
    assert max(row["ack_max_ms"] for row in measured) == 220
    assert request("/v1/command/history?camera=" + camera, 200, key=admin)["device_health"] == health_history

    # Move the synthetic clock observation back without slowing the integration suite.
    with sqlite3.connect(root / "state.sqlite") as database:
        database.execute("UPDATE cameras SET last_at=? WHERE id=?", (int(time.time() * 1000) - 13000, camera))
    request("/v1/maintenance", 200, {}, admin)
    assert len([row for row in alerts("camera_offline") if row["rule_id"] == offline_rule]) == 1
    incident = next(row for row in request("/v1/events", 200, key=admin)["events"] if row["kind"] == "camera_stale")
    verify_overwatch_correlation(env, root, camera, incident)
    request("/v1/maintenance", 200, {}, admin)
    assert len(alerts("summary", "all")) == 1
    submit(13, black)
    assert next(row for row in alerts("camera_offline", "resolved") if row["rule_id"] == offline_rule)["resolution"] == "camera_recovered"

    def write_events(kind):
        return [event for event in request("/v1/events", 200, key=admin)["events"]
                if event["camera_id"] == camera and event["kind"] == kind]

    def command_camera():
        return next(row for row in request("/v1/command", 200, key=admin)["cameras"] if row["id"] == camera)

    request("/v1/cameras", 200, {"id": camera, "mode": "off"}, admin)
    media = root / "media"
    disconnected_media = root / "disconnected-media"
    time.sleep(.2)
    media.rename(disconnected_media)
    try:
        assert submit(14, motion, 507) == {"error": "frame_write_failed", "write_category": "volume_unavailable"}
        assert not write_events("recording_write_failure"), "live-only failure isn't a recording incident"
        request("/v1/cameras", 200, {"id": camera, "mode": "continuous"}, admin)
        assert submit(14, motion, 507) == {"error": "frame_write_failed", "write_category": "volume_unavailable"}
        failure, = write_events("recording_write_failure")
        assert failure["frame_id"] == "" and not failure["footage_available"]
        assert command_camera()["recording_failure_at"] == failure["time"]
        assert json.loads(failure["detail"]) == {"reason": "frame_write_failed", "write_category": "volume_unavailable"}
        assert request("/v1/diagnostics", 200, key=admin)["recording_write_incidents_last_24h"] == [
            {"category": "volume_unavailable", "incidents": 1}]
        assert not alerts("recording_failure"), "evidence is recorded without a rule"
        rule("recording_failure", "Recording writes", camera_id=camera)
        assert submit(14, motion, 507)["write_category"] == "volume_unavailable"
        assert write_events("recording_write_failure") == [failure]
        incident_alert, = alerts("recording_failure")
        assert incident_alert["event_id"] == failure["id"]
        assert any(row["group_key"] == "write" for row in alerts("storage"))
    finally:
        disconnected_media.rename(media)
    retained = submit(14, motion)
    recovered, = write_events("recording_write_recovered")
    assert recovered["frame_id"] == retained["id"] and recovered["footage_available"]
    assert json.loads(recovered["detail"])["failure_event_id"] == failure["id"]
    assert command_camera()["recording_failure_at"] is None
    interrupted = request("/v1/analyst", 200, {"camera_id": camera,
                          "question": "Show recording interruptions last 24 hours"}, admin)
    assert interrupted["count"] == 1 and interrupted["evidence"][0]["event_id"] == failure["id"]
    outages = request("/v1/analyst", 200, {"camera_id": camera, "question": "Show camera outages last 24 hours"}, admin)
    assert {event["kind"] for event in outages["evidence"]} == {"camera_stale", "camera_restored"}
    assert alerts("recording_failure", "resolved")[0]["resolution"] == "write_recovered"
    assert not alerts("storage")
    report = request("/v1/reports", 200, {"kind": "infrastructure", "camera_id": camera}, admin)
    writes = next(section["rows"] for section in report["sections"]
                  if section["name"] == "Observed recording write failures and recoveries")
    assert {row["event_id"] for row in writes} == {failure["id"], recovered["id"]}
    assert next(row for row in writes if row["event_id"] == failure["id"])["write_category"] == "volume_unavailable"
    with sqlite3.connect(root / "state.sqlite") as database:
        quota = database.execute("SELECT quota_bytes FROM settings WHERE id=1").fetchone()[0]
        database.execute("UPDATE settings SET quota_bytes=0 WHERE id=1")
    try:
        time.sleep(.16)
        assert submit(15, motion, 507)["error"] == "media_quota_full"
        quota_failure = next(event for event in write_events("recording_write_failure") if event["id"] != failure["id"])
        assert json.loads(quota_failure["detail"])["reason"] == "media_quota_full"
    finally:
        with sqlite3.connect(root / "state.sqlite") as database:
            database.execute("UPDATE settings SET quota_bytes=? WHERE id=1", (quota,))
    verify_workflows(request, submit, root, env, admin, review["token"], camera, frame, black)
    assert any(json.loads(event["detail"])["failure_event_id"] == quota_failure["id"]
               for event in write_events("recording_write_recovered"))
    verify_perimeter(request, submit, admin, camera, black, motion)
    zone_cli = command("./watchtower", "zones", camera, env=env, capture_output=True, text=True)
    assert json.loads(zone_cli.stdout)["schema"] == "watchtower.zone-diagnostics/v1"
    sample = root / "synthetic.mp4"
    command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=8", "-t", "2", "-c:v", "mpeg4", str(sample))
    config = root / "fixture-source.json"
    probe = json.loads(command("./watchtower", "adapter-probe", "file", str(sample), "--confirm",
                               env=env, capture_output=True, text=True).stdout)
    assert probe["width"] == 640 and probe["height"] == 480 and probe["output_codec"] == "jpeg"
    enrolled = command("./watchtower", "adapter-enroll", "file", str(sample), "File fixture", str(config), env=env, capture_output=True, text=True)
    adapter_id = json.loads(enrolled.stdout)["camera_id"]
    request("/v1/cameras", 200, {"id": adapter_id, "action": "approve"}, admin)
    request("/v1/cameras", 200, {"id": adapter_id, "mode": "continuous"}, admin)
    command("./watchtower", "adapter", str(config), env=env, timeout=12)
    request("/v1/analyst", 404, {"question": "Show activity in File fixture last 24 hours"}, review["token"])
    request("/v1/analyst", 404, {"question": "Show activity", "camera_id": adapter_id}, review["token"])
    request("/v1/analyst", 404, {"question": "What about last 24 hours?", "context": {"intent": "activity", "period": "today", "camera_id": adapter_id}}, review["token"])
    adapter_frames = request("/v1/recordings?camera=" + adapter_id, 200, key=admin)["frames"]
    assert len(adapter_frames) >= 3, adapter_frames
    request(recording_inspect + adapter_frames[0]["id"], 404, key=review["token"])
    foreign_clip = {"first_frame": adapter_frames[1]["id"], "last_frame": adapter_frames[0]["id"]}
    request(clip_path, 404, foreign_clip, export["token"])
    def refresh_relay_frame():
        sequence = request("/v1/device/status", 200, {}, key, lan=True)["sequence"]
        submit(sequence + 1, black)

    verify_relay(ROOT, root, env, request, viewer, admin=admin, device=key, camera=camera, frame=frame,
                 footage=stored, other_frame=adapter_frames[0]["id"], refresh=refresh_relay_frame)
    verify_motion_finding(request, root, admin, review["token"], adapter_id, adapter_frames[0]["id"],
                          lambda: command("./watchtower", "adapter", str(config), env=env, timeout=12))
    correlation_property = verify_property_correlations(request, root, admin, review["token"], camera, adapter_id,
                                                       frame, adapter_frames[0]["id"])
    correlated_cli = command("./watchtower", "event-correlations", correlation_property, env=env, capture_output=True)
    assert json.loads(correlated_cli.stdout)["property_id"] == correlation_property
    if env.get("WATCHTOWER_PLAYWRIGHT"):
        command("node", "tests/browser.cjs", env=dict(env, WATCHTOWER_TEST_TOKEN=admin,
            WATCHTOWER_BROWSER_URL=f"http://127.0.0.1:{core}", WATCHTOWER_SYNC_BROWSER="1",
            WATCHTOWER_FINDING_FRAME=adapter_frames[0]["id"], WATCHTOWER_CORRELATION_PROPERTY=correlation_property))
    verify_event_stream(ROOT, root, env, request, admin, viewer, camera, adapter_id)
    # Send one real upload without reading the response, then verify its commit independently.
    status_path = "/v1/device/status"
    last = request(status_path, 200, {}, key, True)
    sequence = last["sequence"] + 1
    captured_at = time.time_ns() // 1_000_000
    request("/v1/cameras", 200, {"id": camera, "mode": "continuous"}, admin)
    time.sleep(.2)
    reconciler = runpy.run_path(str(ROOT / "scripts/benchmark-station"))["reconcile_upload"]
    with closing(http.client.HTTPSConnection("127.0.0.1", gateway, context=tls, timeout=4)) as abandoned:
        abandoned.request("POST", "/v1/device/frame", black, {
            "Authorization": "Bearer " + key, "Content-Type": "image/jpeg",
            "X-Watchtower-Sequence": str(sequence), "X-Watchtower-Captured-At": str(captured_at),
        })
        for _ in range(30):
            reconciled = reconciler(gateway, tls, device, sequence, captured_at)
            if reconciled["outcome"] == "confirmed":
                break
            time.sleep(.05)
        else:
            raise AssertionError("upload was not independently confirmed")
    assert reconciled == {"sequence": sequence, "outcome": "confirmed", "recorded": True}
    receipt = request(status_path, 200, {}, key, True)["last_upload"]
    assert receipt["captured_at"] == captured_at and receipt["sequence"] == sequence
    assert request("/v1/evidence?id=" + receipt["id"], 200, key=admin)["verified"]
    assert reconciler(gateway, tls, device, sequence, captured_at - 1)["outcome"] == "unconfirmed"
    assert reconciler(gateway, tls, device, sequence - 1, captured_at)["outcome"] == "superseded"
    assert request(status_path, 200, {}, json.loads(config.read_text())["credential"], True)["last_upload"]["id"] != receipt["id"]
    submit(sequence, black, 409)
    print("Lost upload response reconciled by device receipt without duplicate recording")
    zone = {"name": "Exposure fixture", "points": [[0, 0], [1000, 0], [1000, 1000], [0, 1000]], "threshold": 25, "minimum": .08}
    request("/v1/cameras", 200, {"id": camera, "zones": [zone], "masks": [], "exclusions": []}, admin)
    white = fixture("color=white:s=320x240")
    submit(sequence + 1, black)
    time.sleep(.2)
    bright = submit(sequence + 2, white)["id"]
    time.sleep(.2)
    submit(sequence + 3, black)
    with sqlite3.connect(root / "state.sqlite") as db:
        exposures = db.execute("SELECT frame_id,json_extract(detail,'$.direction') FROM events WHERE camera_id=? AND kind='exposure_change' AND json_extract(detail,'$.zone')=?", (camera, zone["name"])).fetchall()
    assert exposures == [(bright, "brighter")], exposures
    print("Uniform exposure change observed independently with bounded event frequency")
    sequence = verify_recording_modes(request, submit, root, admin, review["token"], camera, black, motion, sequence + 3)

    request("/v1/cameras", 400, {"id": camera, "segment_seconds": 31}, admin)
    captured_segments = []
    for segment_seconds in (12, 9):
        request("/v1/cameras", 200, {"id": camera, "mode": "continuous", "segment_seconds": segment_seconds}, admin)
        results = []
        for _ in range(2):
            sequence += 1
            time.sleep(.17)
            results.append(submit(sequence, black))
        catalogue_path = "/v1/recordings?group=segments&camera=" + camera
        segment = request(catalogue_path, 200, key=admin)["segments"][0]
        assert segment["segment_seconds"] == segment_seconds and segment["frames"] == 2
        segment_path = f"/v1/recordings?camera={camera}&segment_start={segment['started_at']}&segment_seconds={segment_seconds}"
        frames_in_segment = request(segment_path, 200, key=review["token"])["frames"]
        assert [item["id"] for item in reversed(frames_in_segment)] == [item["id"] for item in results]
        captured_segments.append((segment, results[0]["id"]))
    assert captured_segments[0][0]["started_at"] < captured_segments[1][0]["started_at"]
    assert [row["segment_seconds"] for row in request(catalogue_path, 200, key=admin)["segments"][:2]] == [9, 12]
    oldest, segment_frame = captured_segments[0]
    output = root.parent / "recording-segment.mp4"
    result = command("./watchtower", "segment-clip", camera, str(oldest["started_at"]), "12", str(output),
                     env=env, capture_output=True, text=True, timeout=15)
    assert json.loads(result.stdout)["frames"] == 2 and output.stat().st_size > 500
    codec = command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name",
                    "-of", "csv=p=0", str(output), capture_output=True, text=True)
    assert codec.stdout.strip() == "h264"
    print("Configured segment boundaries stayed stable and exact archival selection exported")

    request("/v1/cameras", 200, {"id": camera, "action": "revoke"}, admin)
    assert request(inspection + camera, 404, key=admin) == {"error": "camera_unavailable"}
    assert any(row["action"] == "revoke" and row["camera_id"] == camera
               for row in request("/v1/pairing", 200, key=admin)["activity"])
    request(recording_inspect + frame, 404, key=review["token"])
    request(event_inspect + event_id, 404, key=review["token"])
    request("/v1/device/status", 401, {}, key, True)
    unavailable = request("/v1/event-correlations?property=" + correlation_property, 200, key=admin)
    assert all(group["state"] == "mapping_unavailable" and group["pairs"] == [] for group in unavailable["groups"])
    submit(31, black, 403)
    request("/v1/recordings/frame?id=" + frame, 200, key=admin)
    assert request("/v1/cameras", 200, key=review["token"])["cameras"] == []
    assert request("/v1/recordings", 200, key=review["token"])["frames"] == []
    assert request("/v1/events", 200, key=review["token"])["events"] == []
    request("/v1/analyst", 404, ask, review["token"])
    assert request("/v1/analyst", 200, {"question": "Show activity last 24 hours"}, review["token"])["evidence"] == []
    request("/v1/live?camera=" + adapter_id, 404, key=review["token"])
    request("/v1/recordings/frame?id=" + adapter_frames[0]["id"], 404, key=review["token"])
    request("/v1/export/frame?id=" + adapter_frames[0]["id"], 404, key=export["token"])
    request("/v1/evidence?id=" + adapter_frames[0]["id"], 404, key=export["token"])
    request("/v1/export/frame?id=" + frame, 404, key=export["token"])
    path = root / "media" / (frame + ".jpg")
    path.write_bytes(b"tampered station frame")
    request("/v1/recordings/frame?id=" + frame, 409, key=admin)
    corrupted = request("/v1/reports", 200, {"kind": "evidence", "camera_id": camera}, admin)
    assert any(row["frame_id"] == frame and row["result"] != "verified" for row in corrupted["sections"][0]["rows"])
    path.write_bytes(stored)
    verify_media_changes(request, root, admin, black)
    request("/v1/cameras", 200, {"id": adapter_id, "mode": "manual"}, admin)
    request("/v1/cameras", 200, {"id": adapter_id, "action": "start-recording", "duration_minutes": 15}, admin)
    adapter_credential = json.loads(config.read_text())["credential"]
    print(json.dumps({"fixture": "synthetic", "single_lan_loopback_frame_ms": round(duration * 1000, 1), "result": "passed"}))
    return {"id": frame, "bytes": stored, "admin": admin, "device": adapter_credential, "segment_frame": segment_frame}

if __name__ == "__main__":
    main()
