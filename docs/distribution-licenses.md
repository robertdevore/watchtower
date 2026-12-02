# Distribution and dependency license review

This review covers development candidate `9665303619bd` and its four headless station archives, Android APK, and sideload ZIP. The repository uses the MIT license. The station archives carry the project license and Go notices. The signed APK and sideload ZIP each carry the project and Android compiler notices. [Watchtower license](../LICENSE)

## Components in the candidate

| Component | License and distribution evidence |
| --- | --- |
| Watchtower station | MIT. The station archives include the Kujo source, Command assets, launcher, and compiled Go adapter. Command loads its scripts from the local station. |
| Native Go module code | MIT for bluenviron gortsplib and mediacommon, icholy/digest, and the linked Pion modules. BSD-3-Clause for Google UUID and the linked `golang.org/x` modules. Each target's manifest lists the actual module versions. |
| Go standard library and vendored `golang.org/x` code | BSD-3-Clause. The station archives carry each target's applicable license and patent notices from the Go toolchain. |
| Android application | MIT for the app. The SDK's D8 compiler generates a `com.android.tools.r8.RecordTag` compatibility type for Java records. The APK and sideload ZIP carry the upstream R8 BSD-3-Clause notice for the compiler-generated code. [R8 license at the installed D8 revision](https://r8.googlesource.com/r8/+/abaab469b5ebd4dd2bb91ba0ed6f45277faae4ca/LICENSE) |

The release builder checks the archived notice files against their SHA-256 digests in each station manifest. It also checks the project license against the selected Git revision, requires a license for Go and each listed module, and checks both Android artifacts for the exact license files in that revision.

Independent inspection of the four binaries with `go version -m` matched each archived module inventory. The macOS x86-64, macOS ARM64, Linux x86-64, and Linux ARM64 archives carried 26, 24, 24, and 22 notice files respectively. Android DEX inspection found 41 Watchtower class definitions and the one D8-generated compatibility type. All eleven candidate checksums verified. [Candidate manifest](release-candidates/9665303619bd/candidate.json) · [Artifact checksums](release-candidates/9665303619bd/SHA256SUMS)

## Separately installed components

- **Kujo runtime.** Install Kujo 1.10.0 separately. Anyone distributing their own combined kit should preserve the license of the exact runtime and review its accompanying dependency notices. [Kujo 1.10.0 license](https://github.com/kujolang/kujo/blob/v1.10.0/LICENSE)
- **FFmpeg and codecs.** Watchtower invokes the operator's FFmpeg executable for optional media paths. The station and APK archives omit FFmpeg, FFprobe, and codec executables. Any future bundled build needs review of its exact configure options, libraries, notice and corresponding-source obligations, and jurisdiction-specific codec patent considerations. [FFmpeg license and legal considerations](https://ffmpeg.org/legal.html)
- **Apple Vision and external models.** The optional Swift adapter calls frameworks supplied by macOS. The headless candidate omits those frameworks, the adapter, and model weights. Review the license and provenance of each exact model artifact before redistribution. [Apple Vision](https://developer.apple.com/documentation/vision) · [Watchtower model installation](detectors.md)

Review newly introduced code and assets when assembling a later candidate. The legacy MDOT source remains outside this review until its repository is available. Production signing and public distribution remain open.

QR pairing adds the MIT-licensed `github.com/skip2/go-qrcode` at `da1b6568686e` to the native station and Apache-2.0 ZXing Core 3.5.4 to Android. The station bundle includes the Go module's license. The Android build uses the pinned [upstream ZXing Core artifact](https://repo.maven.apache.org/maven2/com/google/zxing/core/3.5.4/) with SHA-256 `71de5d89341b5fcf5dd89da7f44e84d825d0e084cdf3ec77c9abe26b0f0ceb13`. The signed APK and sideload ZIP include `LICENSE-ZXING`. [go-qrcode license at the pinned revision](https://github.com/skip2/go-qrcode/blob/da1b6568686e89143e94f980a98bc2dbd5537f13/LICENSE) · [ZXing release](https://github.com/zxing/zxing/releases/tag/zxing-3.5.4)
