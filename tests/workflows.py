"""Exercise administrator approval, calendar capture, run results and backup."""
from concurrent.futures import ThreadPoolExecutor
from contextlib import closing
from datetime import datetime, timezone
import json
from pathlib import Path
import sqlite3
import subprocess
import time

from core_install import station


def verify_workflows(request, submit, root, env, admin, viewer, camera, frame, jpeg):
    now = datetime.now(timezone.utc)
    clock = {"hour": now.hour, "minute": now.minute}

    def plan(kind, scope, options=None, **other):
        return {"action": "create", "name": kind, "kind": kind, "camera_id": scope,
                **clock, "options": options or {}, "approved": True, "enabled": 1, **other}

    def create(kind, scope, options=None, **kwargs):
        body = plan(kind, scope, options, **kwargs)
        return request("/v1/workflows", 201, body, admin)["id"]

    def enable(job, enabled, status=200, approved=True):
        request("/v1/workflows", status,
                {"action": "set_enabled", "id": job, "enabled": enabled, "approved": approved}, admin)

    def feed(sequence):
        time.sleep(.16)
        return submit(sequence, jpeg)["recorded"]

    def wait_for_backup(job):
        deadline = time.monotonic() + 30
        while time.monotonic() < deadline:
            runs = request("/v1/workflow-runs", 200, key=admin)["runs"]
            run = next((row for row in runs if row["workflow_id"] == job), None)
            if run and run["status"] != "running":
                return run
            time.sleep(.1)
        raise AssertionError("scheduled backup did not finish")

    request("/v1/workflows", 401, key=viewer)
    request("/v1/workflow-runs", 401, key=viewer)
    request("/v1/workflow-maintenance", 401, {}, viewer)
    request("/v1/backup-workflow-maintenance", 401, {}, viewer)
    request("/v1/workflows", 400, plan("recording-window", None, {"duration_minutes": 60}), admin)
    request("/v1/workflows", 400, plan("backup", None, {"destination": "https://external.invalid"}), admin)
    request("/v1/workflows", 400, plan("backup", None, approved=False), admin)

    window = create("recording-window", camera, {"duration_minutes": 60})
    request("/v1/cameras", 200, {"id": camera, "mode": "off"}, admin)
    assert not feed(15), "a workflow cannot turn on recording or arm the camera"
    request("/v1/cameras", 200, {"id": camera, "mode": "scheduled"}, admin)
    assert feed(16), "a camera in scheduled mode should follow its approved recording window"
    pause = create("recording-pause", camera, {"duration_minutes": 60})
    assert not feed(17), "scheduled pause must override the recording window"
    request("/v1/cameras", 200, {"id": camera, "mode": "manual"}, admin)
    assert request("/v1/cameras", 409, {"id": camera, "action": "start-recording", "duration_minutes": 1}, admin)["error"] == "recording_paused"
    request("/v1/cameras", 200, {"id": camera, "mode": "continuous"}, admin)
    assert not feed(18), "scheduled pause must override continuous recording"
    enable(pause, 0)
    enable(pause, 1, status=400, approved=False)
    assert feed(19)
    enable(window, 0)
    request("/v1/cameras", 200, {"id": camera, "mode": "scheduled"}, admin)
    assert not feed(20), "disabling the last managed window must not fall back to a broader schedule"
    request("/v1/cameras", 200, {"id": camera, "mode": "continuous"}, admin)

    jobs = {
        kind: create(kind, scope, options, enabled=int(kind != "backup"))
        for kind, scope, options in [
            ("camera-diagnostics", camera, {}),
            ("camera-health", camera, {}),
            ("evidence-verification", camera, {"limit": 1}),
            ("report", camera, {"report_kind": "coverage"}),
            ("intelligence-briefing", camera, {}),
            ("notification-summary", None, {}),
            ("retention", None, {}),
            ("storage-maintenance", None, {}),
            ("backup", None, {}),
        ]
    }

    # Keep the backup ineligible until the camera has an active manual window.
    # The station's background runner can otherwise snapshot an earlier state.
    with sqlite3.connect(root / "state.sqlite") as database:
        database.executemany("UPDATE workflows SET eligible_at=0 WHERE id=?",
                             [(job,) for kind, job in jobs.items() if kind != "backup"])
    expected = set(jobs.values())
    for _ in range(5):
        with ThreadPoolExecutor(max_workers=2) as pool:
            pending = [pool.submit(request, "/v1/workflow-maintenance", 200, {}, admin) for _ in range(2)]
            for task in pending:
                assert task.result()["attempted"] <= 2
    with ThreadPoolExecutor(max_workers=2) as pool:
        request("/v1/cameras", 200, {"id": camera, "mode": "manual"}, admin)
        request("/v1/cameras", 200, {"id": camera, "action": "start-recording", "duration_minutes": 1}, admin)
        enable(jobs["backup"], 1)
        with sqlite3.connect(root / "state.sqlite") as database:
            database.execute("UPDATE workflows SET eligible_at=0 WHERE id=?", (jobs["backup"],))
        pending = [pool.submit(request, "/v1/backup-workflow-maintenance", 200, {}, admin) for _ in range(2)]
        for task in pending:
            assert task.result()["attempted"] <= 1
    wait_for_backup(jobs["backup"])
    request("/v1/cameras", 200, {"id": camera, "mode": "continuous"}, admin)

    runs = [row for row in request("/v1/workflow-runs", 200, key=admin)["runs"] if row["workflow_id"] in expected]
    assert len(runs) == len(expected), runs
    results = {
        row["kind"]: request("/v1/workflow-runs?id=" + row["id"], 200, key=admin)
        for row in runs
    }
    assert {kind: row["status"] for kind, row in results.items()} == dict.fromkeys(jobs, "complete"), results
    assert results["camera-diagnostics"]["result"]["camera_id"] == camera
    assert results["camera-health"]["result"]["state"] == "active"
    assert results["report"]["result"]["camera_id"] == "Camera 1"
    assert results["intelligence-briefing"]["result"]["activity"]["camera_id"] == camera
    checked, = results["evidence-verification"]["result"]["sample"]
    assert checked["frame_id"] == frame and checked["status"] == "verified", checked
    receipt = subprocess.run(["./watchtower", "workflow-receipt", results["backup"]["id"]],
                             env=env, capture_output=True, text=True, timeout=10, check=True)
    assert set(json.loads(receipt.stdout)) == {"schema", "run_id", "workflow_id", "kind", "scheduled_at",
                                              "started_at", "finished_at", "status", "error"}
    if env.get("WATCHTOWER_RUNLEDGER_ROOT"):
        attach_runledger_receipt(Path(env["WATCHTOWER_RUNLEDGER_ROOT"]), root, env, receipt.stdout.strip())
    archive = root / results["backup"]["result"]["directory"]
    with closing(sqlite3.connect(archive / "state.sqlite")) as database:
        assert database.execute("SELECT mode,manual_started_at,manual_until FROM cameras WHERE id=?", (camera,)).fetchone() == ("manual", 0, 0)
    verify = subprocess.run(["./watchtower", "backup", "verify", str(archive)], env=env,
                            capture_output=True, text=True, timeout=15)
    assert verify.returncode == 0 and json.loads(verify.stdout)["recordings_verified"] > 0, verify
    changed_frame = root / "media" / (frame + ".jpg")
    original = changed_frame.read_bytes()
    bad_evidence = create("evidence-verification", camera, {"limit": 1})
    full_backup = create("backup", None)
    for index in range(6):
        (root / "backups" / f"capacity-fixture-{index}").mkdir()
    try:
        changed_frame.write_bytes(b"synthetic integrity mismatch")
        with sqlite3.connect(root / "state.sqlite") as database:
            database.executemany("UPDATE workflows SET eligible_at=0 WHERE id=?", [(bad_evidence,), (full_backup,)])
        request("/v1/workflow-maintenance", 200, {}, admin)
    finally:
        changed_frame.write_bytes(original)
    request("/v1/backup-workflow-maintenance", 200, {}, admin)
    wait_for_backup(full_backup)
    failed = {row["workflow_id"]: row for row in request("/v1/workflow-runs", 200, key=admin)["runs"]}
    assert failed[bad_evidence]["status"] == "degraded"
    assert failed[full_backup]["status"] == "failed" and failed[full_backup]["error"] == "backup_snapshot_failed"
    assert not (root / "backups" / failed[full_backup]["id"]).exists()
    assert archive.is_dir()
    listing = request("/v1/workflows", 200, key=admin)["workflows"]
    assert all(row["permission"] == "administrator" and row["limits"] for row in listing)
    print("Workflow approval, recording windows, scoped results, deduplication and scheduled backup passed")


def verify_scheduled_backup_restart(root, env):
    with closing(sqlite3.connect(root / "state.sqlite")) as db:
        published, receipt = db.execute(
            "SELECT r.id,r.result FROM workflow_runs r JOIN workflows w ON w.id=r.workflow_id "
            "WHERE w.kind='backup' AND r.status='complete'",
        ).fetchone()
        missing, = db.execute(
            "SELECT r.id FROM workflow_runs r JOIN workflows w ON w.id=r.workflow_id "
            "WHERE w.kind='backup' AND r.status='failed'",
        ).fetchone()

    def replay_restart(run_id, expected):
        # Model interruption after the run was claimed and before the terminal record committed.
        with closing(sqlite3.connect(root / "state.sqlite")) as db, db:
            db.execute("UPDATE workflow_runs SET status='running',finished_at=NULL,result=NULL,error=NULL WHERE id=?",
                       (run_id,))
        with station(env, "http://127.0.0.1:" + env["WATCHTOWER_PORT"]):
            with closing(sqlite3.connect(root / "state.sqlite")) as db:
                status, result, error, finished_at = db.execute(
                    "SELECT status,result,error,finished_at FROM workflow_runs WHERE id=?", (run_id,),
                ).fetchone()
            assert finished_at and status == expected, (status, error)
            if expected == "complete":
                assert error is None and json.loads(result) == json.loads(receipt)
            else:
                assert result is None and error == "station_restarted"

    with closing(sqlite3.connect(root / "state.sqlite")) as db:
        camera, = db.execute("SELECT id FROM cameras WHERE state='active' AND mode='manual' AND manual_until>?", (int(time.time()*1000),)).fetchone()
    replay_restart(published, "complete")
    with closing(sqlite3.connect(root / "state.sqlite")) as db:
        assert db.execute("SELECT mode,manual_started_at,manual_until FROM cameras WHERE id=?", (camera,)).fetchone() == ("manual", 0, 0)
    replay_restart(missing, "interrupted")
    assert not (root / "backups" / missing).exists()
    archived_frame = next((root / "backups" / published / "media").glob("*.jpg"))
    original = archived_frame.read_bytes()
    try:
        archived_frame.write_bytes(b"damaged scheduled backup fixture")
        replay_restart(published, "interrupted")
    finally:
        archived_frame.write_bytes(original)
    print("Scheduled backup restart recovered only the verified published archive")


def attach_runledger_receipt(checkout, root, env, receipt):
    def runledger(*args):
        result = subprocess.run(["./bin/runledger", *args, "--ledger", str(root / "runledger-fixture")],
                                cwd=checkout, env=env, capture_output=True, text=True, timeout=10)
        assert result.returncode == 0, result
        return result.stdout

    runledger("start", "--provider", "local", "--model", "fixture",
              "--task", "Watchtower workflow receipt fixture", "--repo", str(root))
    started, = json.loads(runledger("list", "--json"))
    identifier = started["id"]
    runledger("note", identifier, receipt)
    stored = json.loads(runledger("show", identifier, "--json"))
    assert any(note["text"] == receipt for note in stored["notes"]), stored
    runledger("finish", identifier, "--status", "pass", "--verdict", "Metadata receipt verified")
    print("RunLedger recorded the scoped Watchtower workflow receipt")
