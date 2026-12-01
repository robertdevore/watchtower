# Linux source verification

On December 1, 2026, Watchtower source commit `d6fb4f08b6de61193800cdcf48a3fdbdf3f66b63` passed a core installation and recovery test on Ubuntu 24.04.5 LTS, Linux x86-64. The disposable container ran under a non-root account with a read-only root filesystem, writable tmpfs, and only loopback networking. FFmpeg and ffprobe were absent.

The test checked Go 1.23.12, Kujo 1.10.0, OpenSSL 3.0.13, and an empty Go module cache populated from a read-only file proxy. The Go release archive and Kujo Linux x64 release archive matched their published SHA-256 digests. The native adapter passed Go tests, vet, module verification, and a source build. [Go releases](https://go.dev/dl/) · [Kujo 1.10.0 release](https://github.com/kujolang/kujo/releases/tag/v1.10.0)

The [core install fixture](../tests/core_install.py) verified station preflight, confirmed snapshot and MJPEG camera probes, Command page delivery, doctor, TLS camera enrollment, and continuous recording. Live and historical JPEGs matched the retained file. The fixture then verified an offline backup, restored it to a new directory, and checked the recorded JPEG again over HTTP from the restored station.

The normalized fixture playback SHA-256 was `243d76a71328338e9bd12fad163b205555ec9ee9b340e9537cb4a7f824e49b70`. Running the same fixture on Intel macOS produced the same digest.

## Reproduce locally

Use a clean checkout with the station build dependencies and Python 3. Supply a generated or otherwise authorized JPEG, up to 1 MiB, from outside the station. The script creates and removes its own temporary station and backup directories.

```sh
./watchtower preflight station
(cd adapters/native && go test ./... && go vet ./... && go mod verify)
scripts/build-native
python3 tests/preflight.py
python3 tests/core_install.py /absolute/synthetic.jpg
```

Physical V4L2 cameras, removable-media interruption and recovery, Linux motion and sustained-workload performance, and other Linux distributions and architectures await testing.

## Linux ARM64 bundle under emulation

The verified Linux ARM64 bundle from `8ce7b38b47e8` ran the ARM64 native adapter and Kujo 1.10.0 under QEMU user-mode emulation. The container used an x86-64 Linux kernel, shell, and Python harness, with the Ubuntu Base 24.04.5 ARM64 libraries for Kujo. Both release archives matched upstream checksums. The container used loopback networking and had no Go, FFmpeg, or ffprobe on the runtime PATH. [Ubuntu Base release files](https://cdimage.ubuntu.com/ubuntu-base/releases/24.04/release/) · [Kujo 1.10.0 release](https://github.com/kujolang/kujo/releases/tag/v1.10.0)

The same core acceptance fixture passed through TLS capture and backup, restore, and playback. Its normalized JPEG SHA-256 matched the x86-64 result above. Physical ARM deployment and performance await hardware.

The Linux ARM64 development archive from `7f2aead92d7d` also passed the core fixture under QEMU 7.0.0. The Linux 6.8.0-117-generic x86-64 guest executed both ARM64 binaries, using Ubuntu Base 24.04.5 ARM64 libraries for Kujo 1.10.0. The test ran as UID 65534 in a private network namespace with only loopback and used a temporary RAM filesystem. Runtime preflight, camera probes, TLS enrollment and recording, live and historical JPEG playback, and backup and restore passed. The fixture playback digest matched the x86-64 result above. [Candidate archive checksums](release-candidates/7f2aead92d7d/SHA256SUMS)

Both Linux station archives from `2283472f6a21` passed again with upstream Kujo 1.10.0. Debian 12 ran x86-64 directly and used QEMU 8.2.2 with Ubuntu Base 24.04.5 ARM64 libraries for the ARM64 executables. Both containers ran as UID 65534 with only loopback networking and a temporary writable filesystem. Preflight, snapshot and MJPEG probes, TLS recording, live and historical playback, backup and restore passed. The generated black scene produced the same restored JPEG on both targets and Intel macOS, with SHA-256 `d4c96da3431ab8e89452c7a862d75fb24a3035c118dc975c8de20a7bed10c4e8`. [Candidate archive checksums](release-candidates/2283472f6a21/SHA256SUMS)

To exercise an unpacked bundle with the fixture, run the following from a source checkout with the matching Kujo runtime on the path.

```sh
python3 tests/core_install.py /absolute/synthetic.jpg --bundle /absolute/unpacked-station
```

## Backup recovery candidate runtime

The x86-64 Ubuntu 24.04 guest verified the exact station archives from `7f2aead92d7d` and `fd6faa561c67` with Kujo 1.10.0. An upgrade opened the same schema 14 station and preserved the existing camera credential, sequence and recorded JPEG. The replacement recorded a second frame over TLS. The prior bundle restored its verified backup into a new directory, where history contained the original frame. This check covers a same-schema upgrade.

The `fd6faa561c67` Linux ARM64 archive passed a clean core test with Kujo 1.10.0 and Ubuntu Base 24.04.5 ARM64 libraries under QEMU 7.0.0, on an x86-64 guest as UID 65534 with loopback-only networking. The initial parallel run exceeded the fixture's readiness deadline. A standalone retry passed with the same 15-second deadline and produced the same normalized fixture digest as x86-64. [Candidate checksums](release-candidates/fd6faa561c67/SHA256SUMS)

## Linux bundles with Citadel clip exchange

Both Linux station archives from candidate `cd094b3c0170` matched the [candidate checksums](release-candidates/cd094b3c0170/SHA256SUMS) and passed the core install fixture on December 1, 2026. Both tests used Kujo 1.10.0 from upstream archives verified against their published SHA-256 digests.

| Station bundle | Runtime environment |
| --- | --- |
| Linux x86-64 | Debian 12 container on Linux 6.8.0-117-generic x86-64. Dynamic dependencies of the bundled native adapter resolved. |
| Linux ARM64 | Same x86-64 container, with QEMU 8.2.2 executing the ARM64 adapter and Kujo against Ubuntu Base 24.04.5 ARM64 libraries. The Ubuntu Base archive matched its published SHA-256 digest. |

Both containers ran under UID 65534 with a read-only root filesystem, writable tmpfs, and loopback-only networking. FFmpeg and ffprobe were absent. Each fixture passed station preflight, snapshot and MJPEG probes, Command page delivery, doctor, TLS camera enrollment, continuous recording, live and historical JPEG playback, and offline backup, restore, and playback. The two playback digests matched each other and the earlier macOS result above. Physical Linux deployment and sustained-workload performance remain open.

## Offline report PDF export on Linux x86-64

The exact station archive from `2c8a4c03ce7e` passed manual and completed scheduled PDF exports on Debian 12 x86-64 with Kujo 1.10.0 and Debian Chromium 156.0.8078.114 on Linux 6.8.0-117-generic. The archive SHA-256 was `7d55b4f8d75d3b1bc714521689281f5778eedb03664fc4abf3116b84bc2ffde4`. Chromium and its sandbox came from Debian's signed APT repository. During acceptance, the disposable container had only loopback networking and the station and browser ran as UID 1000. Chromium's diagnostic page confirmed its SUID, PID and network namespace, and seccomp-BPF protections. [Debian Chromium package](https://packages.debian.org/bookworm/chromium) · [Chromium Linux sandboxing](https://chromium.googlesource.com/chromium/src/+/96f5894f4551049c2a14fd11cffbd5c383af1acc/docs/linux_sandboxing.md)

A TLS fixture camera recorded 50 JPEGs. The three-page evidence report contained all 50 verification results. The two-page scheduled coverage report preserved its saved scope. Both PDFs used mode 0600 and omitted the camera name, camera ID and temporary file URL. The evidence report also omitted frame IDs and digests. The CLI preserved existing files and left no PDF after a renderer failure. All five pages rendered through Poppler and were visually reviewed.
