# Watchtower

A local-first camera station powered by Kujo. Enroll an authorized camera, watch its feed, record footage, inspect motion events, and verify selected evidence on the workstation. Command runs in a local browser. Android Camera is a separate native app.

## Run locally

Install Kujo 1.10.0, Go 1.23 or newer, Bash, and OpenSSL. Core source installation passed on Intel macOS and Ubuntu 24.04 x86-64. Install FFmpeg for file, RTSP, and webcam adapters, the synthetic demo, or H.264 clip export. Run `./watchtower preflight media` to check the optional encoders.

```sh
./watchtower preflight station
scripts/build-native
./watchtower init
./watchtower start
```

In another terminal, use `./watchtower dashboard` for the URL and `./watchtower token` for the administrator token. Visit the URL on the same computer and unlock Command. Stop the foreground service with Ctrl+C.

For installation using a prebuilt native adapter, see the [headless station bundle](docs/installation.md#headless-station-bundle).

Run `scripts/demo` for two explicitly labeled synthetic cameras in a separate data directory. Run `./watchtower --help` for CLI commands.
The [demonstration guide](docs/demo.md) covers the synthetic and physical walkthroughs.

## Pair Android

Use Android API 35, SDK Build Tools 35.0.0, and JDK 17. Set `ANDROID_HOME` and run `scripts/build-android`. It signs and verifies `build/watchtower-camera.apk` with a local development key. The build also creates `build/watchtower-camera-sideload.zip` with installation instructions and a verification receipt. Install the APK over an authorized USB debugging connection. [Build and verification instructions](docs/installation.md#android-camera)

1. Start Watchtower with `WATCHTOWER_LAN=MAC_PRIVATE_IP:8781 ./watchtower start`, substituting the Mac's private address that the phone can reach.
2. In Command, open **Cameras → Pair with a QR code**, enter the phone-reachable HTTPS gateway address, and create a code. Keep the code private. It contains a single-use ticket that expires after five minutes.
3. On the phone, choose **Scan pairing QR code**, scan the code locally, and check the displayed address and certificate fingerprint against `./watchtower gateway-info`. Enter a camera name and tap **Request pairing**. To pair manually, use **Create pairing ticket** in Command and type the HTTPS address, full fingerprint and ticket on the phone.
4. In Command, refresh the camera list and approve the request after confirming the phone's name. Choose a recording mode on that camera. Open **Pairing status** or run `./watchtower pair-status` to check available tickets, requests awaiting approval, and recent enrollment activity.
5. Start the camera on the phone and grant camera permission. Keep the app foregrounded for streaming. The handset shows the paired station, capture format and upload acknowledgments, with **Stop camera** and **Dim display** controls. Open **Live view** on the Mac.

The APK targets Android 35 and requires API 26 or later. The development signing key is private and local. Use a dedicated distribution key for production. Keep the same gateway certificate when only the Mac's IP changes. When the gateway certificate changes, obtain the new fingerprint at the workstation and enroll the phone again. [Release signing for direct distribution](docs/installation.md#release-signing-for-direct-distribution)

[Android SDK command-line tools](https://developer.android.com/tools) · [Camera2 reference](https://developer.android.com/reference/android/hardware/camera2/package-summary) · [Physical acceptance](specs/android-acceptance.md)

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
