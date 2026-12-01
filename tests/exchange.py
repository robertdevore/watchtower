"""Synthetic end-to-end exchange checks with optional installed peer CLIs."""
import base64
import hashlib
import hmac
import json
from pathlib import Path
import secrets
import subprocess

ROOT = Path(__file__).resolve().parents[1]

def compact(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"))

def mac(key, value):
    return hmac.new(key.encode(), value.encode(), hashlib.sha256).hexdigest()

def run_exchange(env, args, payload=None, success=True):
    result = subprocess.run(["./watchtower", "exchange", *map(str, args)], cwd=ROOT, env=env,
                            input=json.dumps(payload) if payload is not None else None,
                            capture_output=True, text=True, timeout=55)
    assert (result.returncode == 0) == success, (args[0], result.returncode, result.stdout, result.stderr)
    return json.loads(result.stdout) if result.stdout else {}

def private(path, content):
    path.write_text(content)
    path.chmod(0o600)
    return path

def exchange_domain(envelope):
    return "watchtower-exchange/" + envelope["schema"].split("/")[-1] + "/"


def verify_independently(path, key, receipt):
    raw = path.read_bytes()
    envelope = json.loads(raw)
    expected = hashlib.sha256(envelope["payload_json"].encode()).hexdigest()
    assert receipt["digest"] == expected == envelope["digest"]
    assert receipt["file_sha256"] == hashlib.sha256(raw).hexdigest()
    assert hmac.compare_digest(envelope["mac"], mac(key, exchange_domain(envelope) + "envelope/" + expected))
    return json.loads(envelope["payload_json"])

def resign_watchtower(path, key, payload):
    envelope = json.loads(path.read_text())
    envelope["payload_json"] = compact(payload)
    envelope["digest"] = hashlib.sha256(envelope["payload_json"].encode()).hexdigest()
    envelope["mac"] = mac(key, exchange_domain(envelope) + "envelope/" + envelope["digest"])
    return compact(envelope)

def verify_exchange_exports(env, root, camera, frame, recorded):
    key = secrets.token_hex(32)
    key_path = private(root / "recipient.key", key + "\n")
    wrong = private(root / "wrong.key", "f" * 64 + "\n")
    report_path = root / "camera-report.json"
    report = {
        "approved": True, "recipient": "overwatch", "recipient_id": "local-network",
        "classification": 1, "redaction": "identifiers", "report": {"kind": "coverage", "camera_id": camera},
    }
    run_exchange(env, ["export", key_path, report_path], {**report, "approved": False}, success=False)
    assert not report_path.exists()
    receipt = run_exchange(env, ["export", key_path, report_path], report)
    payload = verify_independently(report_path, key, receipt)
    assert payload["producer"] == "watchtower" and payload["attachments"] == []
    assert payload["report"]["camera_id"] == "Camera 1" and camera not in report_path.read_text()
    assert (report_path.stat().st_mode & 0o777) == 0o600
    assert run_exchange(env, ["verify", "overwatch", "local-network", key_path, report_path]) == receipt
    run_exchange(env, ["verify", "overwatch", "wrong-network", key_path, report_path], success=False)
    run_exchange(env, ["verify", "overwatch", "local-network", wrong, report_path], success=False)
    run_exchange(env, ["export", key_path, report_path], report, success=False)

    payload["report"]["sections"][0]["rows"].append({"frame_id": frame})
    leaked = private(root / "signed-identifier-leak.json", resign_watchtower(report_path, key, payload))
    rejection = run_exchange(env, ["verify", "overwatch", "local-network", key_path, leaked], success=False)
    assert rejection["error"] == "invalid_exchange_redacted_field"

    citadel_key = secrets.token_hex(32)
    citadel_path = private(root / "citadel-recipient.key", citadel_key + "\n")
    evidence_path = root / "camera-evidence.json"
    evidence = {
        "approved": True, "recipient": "citadel", "recipient_id": "evidence-vault",
        "classification": 2, "redaction": "none", "report": {"kind": "evidence", "camera_id": camera}, "frames": [frame],
    }
    run_exchange(env, ["export", citadel_path, evidence_path], {**evidence, "redaction": "identifiers"}, success=False)
    assert not evidence_path.exists()
    receipt = run_exchange(env, ["export", citadel_path, evidence_path], evidence)
    payload = verify_independently(evidence_path, citadel_key, receipt)
    item, = payload["attachments"]
    assert item["frame_id"] == frame and base64.b64decode(item["content_base64"]) == recorded
    assert run_exchange(env, ["verify", "citadel", "evidence-vault", citadel_path, evidence_path]) == receipt
    destination = root / "extracted.jpg"
    extract = ["extract-citadel", "evidence-vault", citadel_path, evidence_path, frame, destination]
    run_exchange(env, extract, {"approved": True, "expected_file_sha256": "0" * 64}, success=False)
    assert not destination.exists()
    extraction = run_exchange(env, extract, {"approved": True, "expected_file_sha256": receipt["file_sha256"]})
    assert extraction["sha256"] == item["sha256"] and destination.read_bytes() == recorded
    run_exchange(env, extract, {"approved": True, "expected_file_sha256": receipt["file_sha256"]}, success=False)

    # A packet can authenticate its metadata while its declared media digest is inconsistent.
    item["content_base64"] = base64.b64encode(b"synthetic altered bytes").decode()
    tampered = private(root / "digest-mismatch.json", resign_watchtower(evidence_path, citadel_key, payload))
    run_exchange(env, ["verify", "citadel", "evidence-vault", citadel_path, tampered], success=False)
    tampered.write_text(evidence_path.read_text().replace("evidence-vault", "other-workspace"))
    run_exchange(env, ["verify", "citadel", "evidence-vault", citadel_path, tampered], success=False)

    if env.get("WATCHTOWER_CITADEL"):
        verify_citadel_import(env, root, evidence_path, citadel_path, receipt)
    print("Watchtower authenticated exchange export and tamper checks passed")

def verify_clip_exchange(env, root, camera, start, end, recordings):
    key = secrets.token_hex(32)
    key_path = private(root / "clip-recipient.key", key + "\n")
    packet = root / "citadel-clip.json"
    approval = {
        "approved": True, "recipient": "citadel", "recipient_id": "clip-vault",
        "classification": 2, "redaction": "none",
        "report": {"kind": "evidence", "camera_id": camera, "from": start, "to": end},
        "clip": {"camera_id": camera, "from": start, "to": end},
    }
    export = ["export-clip", key_path, packet]
    run_exchange(env, export, {**approval, "approved": False}, success=False)
    run_exchange(env, export, {**approval, "redaction": "identifiers"}, success=False)
    run_exchange(env, export, {**approval, "classification": 1}, success=False)
    run_exchange(env, export, {**approval, "recipient": "overwatch"}, success=False)
    run_exchange(env, export, {**approval, "clip": {**approval["clip"], "to": end + 1}}, success=False)
    assert not packet.exists()
    source = root / "media" / (recordings[0]["id"] + ".jpg")
    original = source.read_bytes()
    try:
        source.write_bytes(b"tampered source recording")
        failed = run_exchange(env, export, approval, success=False)
        assert failed["error"] == "exchange_clip_render_failed" and not packet.exists(), failed
    finally:
        source.write_bytes(original)
    receipt = run_exchange(env, export, approval)
    assert receipt["schema"] == "watchtower.exchange/v2" and receipt["source_frames"] == len(recordings)
    payload = verify_independently(packet, key, receipt)
    item, = payload["attachments"]
    assert item["clip_id"] == receipt["clip_id"] and item["mime"] == "video/mp4"
    assert item["source_frames"] == [{field: row[field] for field in ("id", "received_at", "bytes", "digest")}
                                     for row in reversed(recordings)]
    assert (packet.stat().st_mode & 0o777) == 0o600
    verify = ["verify", "citadel", "clip-vault", key_path]
    assert run_exchange(env, [*verify, packet]) == receipt
    altered = private(root / "clip-provenance-mismatch.json", packet.read_text())
    item["source_frames"].reverse()
    altered.write_text(resign_watchtower(packet, key, payload))
    assert run_exchange(env, [*verify, altered], success=False)["error"] == "invalid_exchange_clip_provenance"
    item["source_frames"].reverse()
    video = base64.b64decode(item["content_base64"])
    item["content_base64"] = base64.b64encode(b"altered video bytes").decode()
    altered.write_text(resign_watchtower(packet, key, payload))
    assert run_exchange(env, [*verify, altered], success=False)["error"] == "exchange_attachment_digest_mismatch"
    destination = root / "verified-citadel-clip.mp4"
    extract = ["extract-citadel", "clip-vault", key_path, packet, receipt["clip_id"], destination]
    run_exchange(env, extract, {"approved": True, "expected_file_sha256": "0" * 64}, success=False)
    assert not destination.exists()
    extracted = run_exchange(env, extract, {"approved": True, "expected_file_sha256": receipt["file_sha256"]})
    assert extracted["sha256"] == hashlib.sha256(video).hexdigest() and destination.read_bytes() == video
    codec = subprocess.check_output(["ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
                                     "stream=codec_name", "-of", "csv=p=0", str(destination)], text=True)
    assert codec.strip() == "h264"
    assert not list((root / "spool").glob(".watchtower-clip-*"))
    if env.get("WATCHTOWER_CITADEL"):
        verify_citadel_import(env, root, packet, key_path, receipt)


def verify_citadel_import(env, root, path, key_path, receipt):
    executable = str(Path(env["WATCHTOWER_CITADEL"]).resolve())
    environment = dict(env, CITADEL_HOME=str(root / ("citadel-fixture-" + path.stem)))
    phrase = "synthetic Watchtower exchange vault password"

    def citadel(*args, **fields):
        process = subprocess.run([executable, "--json", *args, "--stdin"], env=environment,
            input=json.dumps({"passphrase": phrase, **fields}), capture_output=True, text=True, timeout=45)
        assert process.returncode == 0 and json.loads(process.stdout)["ok"], (args, process.stdout, process.stderr)
        return json.loads(process.stdout)["result"]

    vault = citadel("vault", "create", name="Watchtower synthetic evidence")["vault"]
    compartment = citadel("compartment", "create", vault=vault, name="Synthetic review", classification=3)["id"]
    request = {"approved": True, "vault": vault, "compartment": compartment, "title": "Verified Watchtower fixture",
               "passphrase": phrase, "expected_file_sha256": receipt["file_sha256"]}
    arguments = ["import-citadel", executable, receipt["recipient_id"], key_path, path]
    run_exchange(environment, arguments, {**request, "expected_file_sha256": "0" * 64}, success=False)
    imported = run_exchange(environment, arguments, request)
    assert imported["verified"] and imported["file_sha256"] == receipt["file_sha256"] and imported["classification"] == 3
    original = citadel("evidence", "verify", vault=vault, compartment=compartment, id=imported["record_id"])
    assert original["verified"] and original["evidence"]["sha256"] == receipt["file_sha256"]
    print("Citadel preserved the authenticated Watchtower bundle with its effective classification")

def verify_overwatch_correlation(env, root, camera, outage):
    if not env.get("WATCHTOWER_OVERWATCH"):
        return
    executable = str(Path(env["WATCHTOWER_OVERWATCH"]).resolve())
    domain = "overwatch-citadel/v1/"
    key = secrets.token_hex(32)
    key_path = private(root / "overwatch-recipient.key", key + "\n")
    observed = outage["time"] // 1000
    payload = {
        "producer": "overwatch", "version": "0.1.0", "key_id": mac(key, domain + "key-id"),
        "generated_at": observed + 1, "kind": "events", "source": "local", "profile": "linked",
        "since": observed - 20, "until": observed + 1, "report_kind": "", "report_findings": 0,
        "omitted": 0, "truncated": False, "records": [
            {"module": "network", "at": observed, "event": "operational", "ref": ""},
            {"module": "bluetooth", "at": observed, "event": "operational", "ref": ""},
        ],
    }
    text = compact(payload)
    digest = hashlib.sha256(text.encode()).hexdigest()
    bundle = private(root / "overwatch-synthetic.json", compact({
        "schema": "overwatch.citadel-exchange/v1", "digest_algorithm": "sha256", "digest": digest,
        "mac_algorithm": "hmac-sha256", "mac": mac(key, domain + "envelope/" + digest), "payload_json": text,
    }))
    request = {"approved": True, "expected_overwatch_digest": digest, "camera_ids": [camera],
               "record_indices": [0], "window_seconds": 5}
    args = ["correlate-overwatch", executable, key_path, bundle]
    run_exchange(env, args, {**request, "record_indices": [1]}, success=False)
    result = run_exchange(env, args, request)
    assert result["overwatch_digest"] == digest and len(result["observations"]) == 1
    assert result["observations"][0]["module"] == "network"
    assert any(row["event_id"] == outage["id"] for row in result["camera_results"][0]["matches"][0]["camera_outages"])
    print("Overwatch verified its fixture packet and Watchtower found the selected camera outage overlap")
