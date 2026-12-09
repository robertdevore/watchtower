"""Verify core station and optional FFmpeg checks with an isolated PATH."""
import os
from pathlib import Path
import platform
import shutil
import subprocess
import tempfile


ROOT = Path(__file__).resolve().parents[1]


def executable(path, script):
    path.write_text("#!/bin/sh\n" + script + "\n")
    path.chmod(0o700)


with tempfile.TemporaryDirectory(prefix="watchtower-preflight-") as directory:
    tools = Path(directory)
    platform_tool = "sysctl" if platform.system() == "Darwin" else "getconf"
    for name in ("bash", "dirname", "uname", "df", "openssl", platform_tool):
        location = shutil.which(name)
        assert location, name
        (tools / name).symlink_to(location)
    executable(tools / "kujo", "printf '%s\\n' 'kujo 1.10.0'")
    env = dict(os.environ, PATH=str(tools), WATCHTOWER_KUJO="kujo",
               WATCHTOWER_DATA=str(tools / "state"), WATCHTOWER_PORT="8780")

    def preflight(profile):
        return subprocess.run(["./watchtower", "preflight", profile], cwd=ROOT, env=env,
                              capture_output=True, text=True, timeout=10)

    executable(tools / "go", "printf '%s\\n' 'go version go1.24.9 fixture'")
    old_go = preflight("station")
    assert old_go.returncode == 1 and "Go 1.25 or newer is required." in old_go.stderr, old_go

    executable(tools / "go", "printf '%s\\n' 'go version go1.25.0 fixture'")
    station = preflight("station")
    assert station.returncode == 0 and "Station platform" in station.stdout, station
    media = preflight("media")
    assert media.returncode == 1 and "Required executable is unavailable: ffmpeg" in media.stderr, media

    ffmpeg = tools / "ffmpeg"
    executable(ffmpeg, "printf '%s\\n' ' V..... mjpeg fixture' ' V..... libx264rgb fixture'")
    media = preflight("media")
    assert media.returncode == 1 and "FFmpeg encoder is unavailable: libx264" in media.stderr, media
    executable(ffmpeg, "printf '%s\\n' ' V..... mjpeg fixture' ' V..... libx264 fixture'")
    media = preflight("media")
    assert media.returncode == 0 and "MJPEG and libx264" in media.stdout, media

print("Core station and optional media preflight passed")
