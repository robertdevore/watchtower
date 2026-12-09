# Watchtower

[![Version](https://img.shields.io/badge/version-0.1.0-black)](https://github.com/robertdevore/watchtower/releases/tag/v0.1.0)
[![License](https://img.shields.io/badge/license-MIT-lightgrey)](LICENSE)
[![Built with Kujo](https://img.shields.io/badge/built%20with-Kujo-white.svg)](https://github.com/kujolang/kujo)

Watchtower is a camera station that runs on your computer. Watch and record feeds from cameras you control, review motion events, and verify stored frames. Open Command in a local browser. A separate Android app can send footage to the station.

Watchtower 0.1.0 is available as a source release. The station runs locally, and the demo needs no camera hardware. The Android app is available as source. [Release status](docs/verification.md)

## Watch the demo

Press play below to watch the 35-second walkthrough. It shows live camera views, a motion event, Timeline verification, an alert, and a property map. The driveway and workshop scenes use generated images. Watchtower processed and recorded them during the demo.

https://github.com/user-attachments/assets/a3022b5c-c00a-4104-8339-bdbde657b51d

[Download the 1080p MP4](https://github.com/robertdevore/watchtower/releases/download/v0.1.0/watchtower-demo-benefits.mp4) · [Demo guide](docs/demo.md)

## Run locally

Install [Kujo 1.10.0](https://github.com/kujolang/kujo/releases/tag/v1.10.0), Bash, and OpenSSL. Use Go 1.23 or newer for the tagged release below and Go 1.25 or newer for the current branch. The core source install passed on Intel macOS and Ubuntu 24.04 x86-64. Install FFmpeg to run the demo, use file, RTSP, or webcam adapters, or export H.264 clips. Run `./watchtower preflight media` to check the optional encoders.

```sh
git clone --branch v0.1.0 https://github.com/robertdevore/watchtower.git
cd watchtower
./watchtower preflight station
scripts/build-native
./watchtower init
./watchtower start
```

In another terminal, run `./watchtower dashboard` for the URL and `./watchtower token` for the administrator token. Open the URL on the same computer and use the token to unlock Command. Press Ctrl+C in the first terminal to stop the station.

Run `scripts/demo` to start two test cameras in a separate data directory. Run `./watchtower --help` to list all commands. [Headless station bundle instructions](docs/installation.md#headless-station-bundle)

## Pair Android

Build the app with Android API 35, SDK Build Tools 35.0.0, and JDK 17. Set `ANDROID_HOME` and run `scripts/build-android`. The script signs `build/watchtower-camera.apk` with a local development key and makes a sideload ZIP with instructions and a verification receipt. Install the APK over an authorized USB debugging connection. It requires Android API 26 or later. [Android build instructions](docs/installation.md#android-camera)

1. Start the station with `WATCHTOWER_LAN=MAC_PRIVATE_IP:8781 ./watchtower start`. Use a private address the phone can reach.
2. In Command, open **Cameras → Pair with a QR code**. Enter the HTTPS gateway address and create a code. Keep it private. The ticket expires after five minutes and works once.
3. In the Android app, tap **Scan pairing QR code**. Check the address and certificate fingerprint against `./watchtower gateway-info`. Name the camera and tap **Request pairing**. For manual pairing, create a ticket in Command and enter the address, full fingerprint, and ticket on the phone.
4. In Command, confirm the phone’s name, approve the request, and select a recording mode. Use **Pairing status** or `./watchtower pair-status` to check enrollment.
5. Start the camera, grant camera permission, and keep the app in the foreground. Open **Live view** in Command to see the feed.

Use a dedicated signing key for distribution. Keep the gateway certificate when only the workstation’s IP changes. If the certificate changes, get the new fingerprint from the station and pair the phone again. [Release signing](docs/installation.md#release-signing-for-direct-distribution) · [Physical acceptance checklist](specs/android-acceptance.md)

## Documentation

- [Installation, upgrades, and distribution](docs/installation.md)
- [Operator guide and compatibility](docs/operations.md)
- [Adapter, API and integration contracts](docs/protocol.md)
- [Camera discovery and connection tests](docs/camera-discovery.md)
- [Local workflows](docs/workflows.md)
- [Cartographer property layouts](docs/cartographer.md)
- [Command workspaces and charts](docs/command.md)
- [Analyst questions and evidence](docs/analyst.md)
- [Relay private remote viewing](docs/relay.md)
- [Perimeter camera regions](docs/perimeter.md)
- [Local object detectors](docs/detectors.md)
- [Kujo and existing system audit](docs/audit.md)
- [Implementation report and measured source composition](docs/implementation.md)
- [Intel Mac performance benchmarks](docs/performance.md)
- [Threat model](docs/threat-model.md)
- [Verification and release status](docs/verification.md)
- [Release checklist](docs/release-checklist.md)
