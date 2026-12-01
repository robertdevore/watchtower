"""Exercise media binding and recovery with fixture footage in private temporary storage."""
import argparse
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import plistlib
import re
import sqlite3
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

from integration import ROOT, command, fixture, port


class FixtureVolume:
    def __init__(self, root, mounted):
        self.media = root / "station" / "media"
        self.saved = root / "disconnected"
        self.image = root / "fixture.sparseimage" if mounted else None
        self.attached = False
        if self.image:
            command("hdiutil", "create", "-size", "512m", "-fs", "APFS", "-type", "SPARSE", "-volname",
                    "Watchtower Fixture", str(self.image), stdout=subprocess.DEVNULL)
            self.attach()
            try:
                self.media.chmod(0o700)
            except OSError:
                self.detach()
                raise

    def detach(self):
        if self.image:
            for _ in range(12):
                images = plistlib.loads(command("hdiutil", "info", "-plist", capture_output=True).stdout)["images"]
                image = next((entry for entry in images if Path(entry.get("image-path", "")).resolve() == self.image.resolve()), None)
                if image is None:
                    self.attached = False
                    self.media.mkdir(mode=0o700, exist_ok=True)
                    return
                device = next(entry["dev-entry"] for entry in image["system-entities"]
                              if re.fullmatch(r"/dev/disk\d+", entry.get("dev-entry", "")))
                result = subprocess.run(["hdiutil", "detach", device], capture_output=True, text=True)
                if result.returncode == 0:
                    self.attached = False
                    self.media.mkdir(mode=0o700, exist_ok=True)
                    return
                time.sleep(.25)
            raise RuntimeError(result.stderr.strip())
        else:
            self.media.rename(self.saved)
            self.media.mkdir(mode=0o700)

    def attach(self, readonly=False):
        if self.image:
            options = ["-readonly"] if readonly else []
            command("hdiutil", "attach", "-nobrowse", "-noverify", "-mountpoint", str(self.media), *options,
                    str(self.image), stdout=subprocess.DEVNULL)
            self.attached = True
        else:
            self.media.rmdir()
            self.saved.rename(self.media)


def verify(root, mounted):
    station = root / "station"
    core = port()
    env = dict(os.environ, WATCHTOWER_DATA=str(station), WATCHTOWER_PORT=str(core))
    env.pop("WATCHTOWER_LAN", None)
    command("./watchtower", "init", env=env, stdout=subprocess.DEVNULL)
    volume = FixtureVolume(root, mounted)
    admin = (station / "admin.token").read_text().strip()
    media = volume.media
    database = station / "state.sqlite"
    jpg = fixture("color=white:s=320x240")

    def request(path, expected, body=None, token=admin, headers=None):
        if isinstance(body, dict):
            body = json.dumps(body).encode()
        header = {"Authorization": "Bearer " + token, "Content-Type": "application/json", **(headers or {})}
        req = urllib.request.Request(f"http://127.0.0.1:{core}{path}", data=body, headers=header)
        try:
            response = urllib.request.urlopen(req, timeout=5)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            data = response.read()
            assert response.status == expected, (path, response.status, data[:250])
            return json.loads(data) if response.headers.get_content_type() == "application/json" else data

    @contextmanager
    def run_station():
        process = subprocess.Popen(["./watchtower", "start"], cwd=ROOT, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        try:
            for _ in range(120):
                assert process.poll() is None
                try:
                    request("/v1/health", 200)
                    break
                except OSError:
                    time.sleep(.05)
            else:
                raise RuntimeError("fixture station failed to start")
            yield
        except BaseException:
            process.terminate()
            print(process.communicate(timeout=10)[0].decode())
            raise
        finally:
            if process.poll() is None:
                process.terminate()
                process.communicate(timeout=10)

    queued_id = "A" * 22
    fake_marker = media / ".watchtower-volume"
    queued_file = media / (queued_id + ".jpg")

    def status():
        return request("/v1/diagnostics", 200)

    def assert_filesystem(readonly):
        summary = status()
        assert summary["gateway"] == {"state":"disabled"}
        disk = summary["media_filesystem"]
        blocks = os.statvfs(media)
        assert summary["media_available"] and disk["read_only"] is readonly
        assert set(disk) == {"total_bytes", "used_bytes", "available_bytes", "read_only"}
        assert disk["total_bytes"] == blocks.f_blocks * blocks.f_frsize
        assert 0 <= disk["available_bytes"] <= disk["total_bytes"] - disk["used_bytes"]
        process = summary["station_process"]
        assert process["peak_rss_bytes"] > 0
        if process["average_cpu_percent_one_core"] is not None:
            assert process["average_cpu_percent_one_core"] >= 0

    def upload(sequence, expected):
        return request("/v1/device/frame", expected, jpg, phone["credential"], {
            "Content-Type": "image/jpeg", "X-Watchtower-Sequence": str(sequence),
        })

    def age_recording(frame):
        with sqlite3.connect(database) as db:
            db.execute("UPDATE frames SET received_at=1 WHERE id=?", (frame,))

    def enroll(mode):
        ticket = request("/v1/pairing", 201, {})["ticket"]
        camera = request("/v1/device/claim", 201, {"ticket": ticket, "name": "Storage fixture", "source": "fixture"}, "")
        request("/v1/cameras", 200, {"id": camera["camera_id"], "action": "approve"})
        request("/v1/cameras", 200, {"id": camera["camera_id"], "mode": mode})
        return camera

    try:
        if mounted:
            volume.detach()
            volume.attach(readonly=True)
            with run_station():
                phone = enroll("off")
                assert upload(1, 507) == {"error": "frame_write_failed", "write_category": "read_only"}
                request("/v1/cameras", 200, {"id": phone["camera_id"], "action": "revoke"})
            volume.detach()
            volume.attach()
            command("./watchtower", "storage-bind", "--confirm", env=env)
        with run_station():
            phone = enroll("continuous")
            frame = upload(1, 201)["id"]
            original = media / (frame + ".jpg")
            checksum = hashlib.sha256(original.read_bytes()).hexdigest()
        command("./watchtower", "storage-bind", "--confirm", env=env)
        command("./watchtower", "storage-bind", "--confirm", env=env)
        with run_station():
            queued_file.write_bytes(jpg)
            queued_file.chmod(0o600)
            assert_filesystem(False)
            volume.detach()
            offline_status = status()
            assert not offline_status["media_available"] and offline_status["media_filesystem"] is None
            receipt = request("/v1/diagnostic-receipt", 200)
            assert receipt["recording_volume"] == {"state":"unavailable","free_percent":None}
            assert receipt["recommended_checks"] == ["reconnect_recording_volume"]
            fake_marker.write_text("b" * 64)
            fake_marker.chmod(0o600)
            queued_file.write_bytes(b"wrong volume")
            with sqlite3.connect(database) as db:
                db.execute("INSERT INTO media_purge VALUES(?,1)", (queued_id,))
            age_recording(frame)
            time.sleep(.15)
            assert upload(2, 507) == {"error": "frame_write_failed", "write_category": "volume_unavailable"}
            assert request(f"/v1/recordings/frame?id={frame}", 503)["error"] == "media_volume_unavailable"
            request("/v1/maintenance", 200, {})
            stats = status()
            assert stats["recorded_frames"] == stats["pending_media_removals"] == 1
            assert queued_file.read_bytes() == b"wrong volume"

        for args in (["storage-check"], ["storage-bind", "--confirm"], ["storage-reconcile", "--confirm"],
                     ["backup", "create", str(root / "wrong-backup")]):
            wrong = subprocess.run(["./watchtower", *args], cwd=ROOT, env=env, capture_output=True, text=True)
            assert wrong.returncode != 0 and "volume identity mismatch" in wrong.stderr, (args, wrong.stderr)
        with run_station():
            offline_status = status()
            assert not offline_status["media_available"] and offline_status["media_filesystem"] is None
            assert upload(2, 507) == {"error": "frame_write_failed", "write_category": "volume_unavailable"}
        fake_marker.unlink()
        queued_file.unlink()

        if mounted:
            volume.attach(readonly=True)
            with run_station():
                assert_filesystem(True)
                receipt = request("/v1/diagnostic-receipt", 200)
                assert receipt["recording_volume"]["state"] == "read_only_mount"
                assert "check_recording_volume_mount_permissions" in receipt["recommended_checks"]
                assert hashlib.sha256(original.read_bytes()).hexdigest() == checksum
                assert upload(2, 507) == {"error": "frame_write_failed", "write_category": "read_only"}
                stats = status()
                assert stats["recorded_frames"] == stats["pending_media_removals"] == 1
                assert original.is_file() and queued_file.is_file()
            volume.detach()

        volume.attach()
        with run_station():
            assert_filesystem(False)
            assert hashlib.sha256(request(f"/v1/recordings/frame?id={frame}", 200)).hexdigest() == checksum
            second = upload(2, 201)["id"]
            request("/v1/maintenance", 200, {})
            stats = status()
            assert stats["recorded_frames"] == 1 and stats["pending_media_removals"] == 0
            assert not original.exists() and not queued_file.exists()
        partial = media / ("." + "D" * 22 + ".tmp")
        partial.write_bytes(b"interrupted mounted write")
        partial.chmod(0o600)
        recovery = json.loads(command("./watchtower", "storage-reconcile", "--confirm", env=env, capture_output=True).stdout)
        assert recovery["moved"] == [partial.name] and recovery["unresolved"] == 0
        assert (station / recovery["batch"] / partial.name).read_bytes() == b"interrupted mounted write"
        assert not partial.exists()
        audit = json.loads(command("./watchtower", "storage-check", env=env, capture_output=True).stdout)
        assert audit["healthy"] and audit["media"]["verified"] == 1
        backup, restored = root / "backup", root / "restored"
        command("./watchtower", "backup", "create", str(backup), env=env, capture_output=True)
        command("./watchtower", "backup", "verify", str(backup), env=env, capture_output=True)
        command("./watchtower", "backup", "restore", str(backup), str(restored), env=env, capture_output=True)
        assert not (restored / ".media-volume").exists() and not (restored / "media" / fake_marker.name).exists()
        assert (restored / "media" / (second + ".jpg")).read_bytes() == (media / (second + ".jpg")).read_bytes()
        restored_env = dict(env, WATCHTOWER_DATA=str(restored))
        assert json.loads(command("./watchtower", "storage-check", env=restored_env, capture_output=True).stdout)["healthy"]
    finally:
        if volume.attached:
            volume.detach()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mounted", action="store_true", help="use a detachable macOS APFS image, including a read-only mount")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="watchtower-media-volume-") as folder:
        verify(Path(folder), args.mounted)
    print("Bound recording volume outage, retention recovery and portable backup passed")
