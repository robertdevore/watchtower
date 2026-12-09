# Install or upgrade Watchtower

The source build runs a Kujo station, a small native media and TLS adapter, and browser-based Command. Use an unprivileged station account and storage that supports private file modes, file locking, and durable writes. The core source install passed on Intel macOS and Ubuntu 24.04 x86-64. See the [Linux verification report](linux-source-verification.md) and [compatibility and operator guide](operations.md#compatibility).

## Station

Install Kujo 1.10.0, Go 1.25 or newer, Bash, and OpenSSL for a source build of this branch. Watchtower 0.1.0 requires Go 1.23 or newer. The first build can fetch the Go dependencies pinned by `adapters/native/go.sum`. Prepare the runtime, compiler, sources, and module cache in advance for an offline build. The installed station runs locally without fetching dependencies.

```sh
./watchtower preflight station
scripts/build-native
./watchtower init
./watchtower start
```

The preflight reports platform, CPU, disk space, and tool capability without starting a listener. To use a separate local volume, set an absolute `WATCHTOWER_DATA` before initialization and use the same value for subsequent commands. Set `WATCHTOWER_PORT` consistently if using a nondefault management port. Use `./watchtower dashboard` and `./watchtower token` on the workstation to unlock Command. Set the retention window and quota in **Storage & diagnostics** before leaving recording active. The station starts in the foreground and can run under a local service supervisor as the station account. Keep its working checkout and state directory accessible to that account.

Android uploads, HTTP(S) snapshot and MJPEG adapters, live view, and JPEG evidence work with the core station tools. Install FFmpeg for file, RTSP, and webcam adapters, the synthetic demo, or H.264 clip export. Run `./watchtower preflight media` to verify FFmpeg has the MJPEG and `libx264` encoders. Install `ffprobe` if you run the integration suite, which uses it to inspect exported clips.

For Apple Vision on macOS, run `./watchtower preflight vision`, then `scripts/build-vision` before starting the station. Capture, motion detection, and local playback also work without this adapter. See [local detector setup](detectors.md).

## Headless station bundle

Build a local archive from the current Git commit with Go and Python 3. Choose `darwin` or `linux` and `amd64` or `arm64`.

```sh
scripts/package-station linux amd64
```

The archive and its SHA-256 file are written to `build/`. Use `--output-dir /absolute/workspace` to stage and write both files on another volume. The packaged native executable uses a baseline CPU target. Archive metadata is normalized for repeatable builds in the same environment from the same commit. Deployment requires the separately installed Kujo runtime, Bash, and OpenSSL. See the [bundle installation guide](station-bundle.md).

For unattended operation under the station account, generate a service definition from the unpacked bundle. [Run under systemd or launchd](station-bundle.md#run-under-a-local-service-manager)

## Install a source snapshot through Kennel

Kennel 1.2.1 can install the manifest from an exact, tracked Watchtower source snapshot. Use new empty directories for the snapshot and the consumer project. Select the reviewed Watchtower commit before installing.

```sh
snapshot=/absolute/watchtower-source
consumer=/absolute/watchtower-kennel-project
mkdir -p "$snapshot" "$consumer"
git -C /absolute/watchtower-checkout archive WATCHTOWER_COMMIT | tar -xf - -C "$snapshot"
cd "$consumer"
kennel init --name watchtower-local
kennel add "file:$snapshot" --alias watchtower
kennel install
kennel validate
cd kennel_packages/watchtower
scripts/build-native
export WATCHTOWER_DATA=/absolute/private/watchtower-data
./watchtower preflight station
./watchtower init
./watchtower start
```

Keep the source snapshot at the path recorded in the consumer lockfile. The reviewed commit identifies its contents. Keep private state and backups outside the installed package tree because Kennel can replace that tree on reinstall. Install the Kujo runtime and Go toolchain before building. An offline native build needs the pinned Go dependencies cached locally. Android installers and the compiled station archives are distributed separately. [Kennel source workflows](https://github.com/kujolang/kennel#quick-start)

## Android camera

Install JDK 17, Android SDK API 35, Build Tools 35.0.0 and Platform Tools. Install the versioned packages with the official SDK tools and set `ANDROID_HOME` to that SDK. The platform-tools `adb` command is needed for supervised USB installation. [Android SDK package setup](https://developer.android.com/tools/sdkmanager) · [ADB documentation](https://developer.android.com/tools/adb)

```sh
./watchtower preflight android
scripts/build-android
```

The build runs the camera capability selection tests on the JDK and produces `build/watchtower-camera.apk` and `build/watchtower-camera-sideload.zip`. The signed APK contains the MIT license and D8 compiler notice at `assets/LICENSE` and `assets/LICENSE-R8`. The ZIP contains the same APK, an installation guide, readable copies of both notices, and `verification.json` with the APK and signer SHA-256 digests, signature schemes, package version, SDK levels, and declared permissions.

The build normalizes archive timestamps. Repeated development builds from the same committed source produced identical APK and sideload bytes with the same RSA development key, JDK, SDK and ZIP tools. Keep those inputs pinned when comparing digests. Verify release signers and artifacts separately.

Verify an extracted or transferred APK with the digests supplied through a trusted channel:

```sh
scripts/verify-android-apk /absolute/watchtower-camera.apk EXPECTED_APK_SHA256 EXPECTED_SIGNER_SHA256
```

The verifier checks alignment, v2 and v3 signatures, package metadata, and the camera and Internet permission list. Without expected digests it reports the APK's observed identity and metadata. A private keystore under `build/` signs development builds. Keep the signing identity for updates to existing development installations. Before a distribution release, use a dedicated signing identity under operator control. [Android apksigner](https://developer.android.com/tools/apksigner) · [Android signing guidance](https://developer.android.com/studio/publish/app-signing)

### Release signing for direct distribution

Use a dedicated operator-controlled Android signing key and retain a protected backup for future updates. Keep the keystore and password files outside the checkout. Give the signing process an absolute path to each file. Password files contain one password on the first line and should be readable only by the signing account. The key password file is optional when the key and keystore share a password.

```sh
export WATCHTOWER_ANDROID_RELEASE_KEYSTORE=/absolute/private/watchtower-release.p12
export WATCHTOWER_ANDROID_RELEASE_ALIAS=watchtower-release
export WATCHTOWER_ANDROID_RELEASE_STORE_PASSWORD_FILE=/absolute/private/store-password
export WATCHTOWER_ANDROID_RELEASE_SIGNER_SHA256=APPROVED_LOWERCASE_CERTIFICATE_SHA256
scripts/build-android --release
```

When the key has a separate password, set `WATCHTOWER_ANDROID_RELEASE_KEY_PASSWORD_FILE` to its absolute path. Obtain the approved certificate SHA-256 independently of the APK build. The build verifies the signer against that value before writing the APK and sideload ZIP to `build/android-release/`. The release path requires an existing key and refuses a debuggable APK. Build the matching station archives and full release candidate with `scripts/prepare-release-candidate --release`. [Android apksigner](https://developer.android.com/tools/apksigner)

Keep the same approved signer for updates on the direct distribution channel. A development installation signed by a different key requires a documented migration. Uninstalling removes local pairing and app settings. Google Play distribution requires its own release process. [Android signing guidance](https://developer.android.com/studio/publish/app-signing)

Use the [Android pairing guide](../README.md#pair-android) with a camera you control. The station listens on loopback by default. Opt into the device gateway on the authorized private interface using `WATCHTOWER_LAN`, compare the TLS fingerprint on the station, and approve the new device in Command. The [supervised acceptance procedure](../specs/android-acceptance.md) covers capture, permissions, reconnect and offline operation.

## Upgrade and recovery

Stop the current station. Run a verified offline backup using the current checkout before changing software or migrating storage.

```sh
./watchtower backup create /absolute/new-backup
./watchtower backup verify /absolute/new-backup
```

In the replacement checkout, run preflight and rebuild the native adapter. Use the same private data directory when starting the replacement to apply schema migrations. Check `./watchtower doctor`, test playback, and confirm the enrolled camera and listener settings. For rollback, use the prior checkout to restore its verified backup to a new directory and point that checkout at the restored directory. Keep the current and restored station processes from using the same port. Review restored credentials before reconnecting devices. See [storage and backups](operations.md).

From a source checkout, use the synthetic fixture to verify an unpacked bundle upgrade with the same camera credential and a rollback to an independent restore. It creates and removes a temporary station and uses the Kujo runtime on `PATH`.

```sh
python3 tests/core_install.py /absolute/synthetic.jpg \
  --upgrade-from /absolute/prior-bundle --bundle /absolute/replacement-bundle
```

Schema 14 starts collecting separate motion-measurement coverage on upgrade. Earlier coverage and media remain available in their existing reports. Baselines build from new comparable hours because older coverage did not identify valid camera and zone motion samples.

To uninstall, stop the station and any optional Relay process. Remove the source checkout separately from the private data directory, using the recording owner's retention policy. Revoke a retired camera before removing its Android app.

## Distribution and third-party components

| Component | Distribution boundary |
| --- | --- |
| Watchtower source | The repository uses [MIT](../LICENSE). The station can be built from source or installed from a locally assembled headless archive. |
| Kujo runtime | Install the version used by the station separately and preserve its upstream license if you distribute it. Kennel can distribute Kujo source packages. [Kujo source](https://github.com/kujolang/kujo) · [Kennel source](https://github.com/kujolang/kennel) |
| Native adapter | The Go module manifest pins the RTSP client and server library gortsplib, Digest authentication, and filesystem dependencies. The headless bundle includes license notices for compiled Go modules. [gortsplib license](https://github.com/bluenviron/gortsplib/blob/v4.16.2/LICENSE) · [Go x/sys license](https://github.com/golang/sys/blob/v0.35.0/LICENSE) · [Digest license](https://github.com/icholy/digest/blob/v1.2.0/LICENSE) |
| FFmpeg and codecs | Watchtower invokes the operator's FFmpeg executable. FFmpeg's upstream license varies with build options, and its legal page discusses codec patent considerations. Review the precise FFmpeg build, notices, source obligations, and target jurisdictions before bundling an executable for distribution. [FFmpeg license and legal considerations](https://ffmpeg.org/legal.html) |
| Apple Vision and imported models | The adapter uses operating-system frameworks. Imported model artifacts have their own license and selected label contract. Keep each package's provenance and license with any distributed model. [Model installation](detectors.md) |
| Android SDK and development APK | Build with separately installed SDK tools. The development APK is intended for supervised sideloading. Public packaging, production signature verification and device acceptance remain release gates. [Official Android signing guidance](https://developer.android.com/studio/publish/app-signing) |

For the current physical test and publication gates, see the [verification report](verification.md).
