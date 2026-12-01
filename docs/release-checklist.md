# Watchtower release checklist

Development builds are available for supervised testing. Verify the checklist against one release candidate commit and record the tool versions, fixture or device used, verdict, and an evidence path. The physical handset, legacy MDOT source audit, and published capacity remain open.

## Assemble a local candidate

Use a clean tracked checkout and set up Go, Python 3, JDK 17, Android API 35, and Android Build Tools. Run `scripts/prepare-release-candidate` to assemble macOS and Linux station bundles for x86-64 and ARM64, the signed development APK and sideload ZIP, `candidate.json`, and `SHA256SUMS` under `build/watchtower-candidate-COMMIT/`. Set `--output-dir /absolute/path` to assemble the candidate on another volume.

The builder extracts Android source from the selected Git commit, verifies the APK and sideload ZIP, and checks each station archive's source revision, target, and digests. It reuses the configured development keystore or the checkout's existing development keystore when available. The candidate records the signer fingerprint and contains no signing key. Keep the candidate private until release authorization and physical acceptance are recorded.

The candidate builder verifies the exact project license in the signed APK, sideload ZIP, and station archives. It checks the Android compiler notice in both Android artifacts and checks archived Go and module notices against the station manifest. Record the redistribution review before publishing. [Distribution and dependency license review](distribution-licenses.md)

For direct distribution, configure the approved Android release signer and run `scripts/prepare-release-candidate --release`. The builder writes a separate candidate directory ending in `-release` and records the signing mode and certificate fingerprint in `candidate.json`. Use the operator's approved fingerprint and complete the physical acceptance checks before publication. [Release signing setup](installation.md#release-signing-for-direct-distribution)

## Verify a transferred candidate

Use a trusted checkout containing the candidate's source revision and the documented Android Build Tools. Obtain the SHA-256 digest of `SHA256SUMS` from the builder through an independent trusted channel. Production verification also requires the approved Android signer fingerprint.

```sh
scripts/prepare-release-candidate --verify /absolute/path/to/candidate \
  --checksum-sha256 "$WATCHTOWER_APPROVED_CHECKSUM_DIGEST" \
  --signer-sha256 "$WATCHTOWER_APPROVED_SIGNER_DIGEST"
```

The verifier checks the complete artifact inventory, station archive checksums and native executable architecture, committed license notices, APK signatures and permissions, and the APK and metadata inside the sideload ZIP. Development verification can omit the signer argument and use the fingerprint in the authenticated candidate manifest. Verification works offline and does not require a signing key.

## Acceptance evidence

| Criterion | Evidence and release status |
| --- | --- |
| Kujo backend and module boundaries | Local service, isolated TLS ingress, SQLite and module behavior exercised by [station integration](../tests/integration.py). Component ownership is in the [implementation report](implementation.md). |
| Universal camera adapter contracts | [Protocol](protocol.md) and [adapter discovery](camera-discovery.md) specify authorized enrollment and source capabilities. File ingestion and Media v1 and Media2 replies have fixture coverage. Verify each advertised physical device and transport before listing it as tested. |
| Android app and signed APK | [Android source](../apps/android-camera/) and [installation procedure](installation.md#android-camera). The sideload ZIP contains the signed development APK, instructions, license and verification receipt. The [physical run](../specs/android-acceptance.md) requires an authorized handset. |
| Authenticated registration and revocation | [Station integration](../tests/integration.py) covers authorization, one-use tickets, scoped grants, rotation and revocation. The physical run verifies the handset's behavior through the same boundary. |
| Live, record and historical playback | [Station](../tests/integration.py) and [Chrome](../tests/browser.cjs) fixtures verify live JPEGs, retained footage, and synchronized review. Handset viewing and recording remain a physical gate. |
| Motion, monitoring zones, events, findings and alerts | [Perimeter](perimeter.md), [Analyst](analyst.md) and the [Eval suite](../evals/watchtower.json) cover the deterministic paths. Review detection and calibration on real authorized scenes for each hardware claim. |
| Diagnostics, storage settings and retention | [Operations](operations.md), [benchmark evidence](performance.md) and the restore and policy cases in [station integration](../tests/integration.py). An APFS image covers mount detachment, read-only failure and recovery. Physical removable drives, network filesystems and sustained workload behavior remain release considerations. |
| Privacy and evidence integrity | [Threat model](threat-model.md), [Perimeter](perimeter.md), and the redaction, scope and tamper cases in [station integration](../tests/integration.py). Verify the physical capture path under the intended policies. |
| CLI and local API | [Protocol](protocol.md), `./watchtower help`, the [local observation stream](protocol.md#local-observation-streams), and the [integration cases](../tests/integration.py). |
| Reproducible install and automated tests | [Installation](installation.md), [Spec](../specs/watchtower.spec.yml) and [Eval](../evals/watchtower.json). Fresh source and Android development builds have been verified. Repeat against the candidate with its pinned toolchain. |
| Compatibility and offline operation | [Compatibility](operations.md#compatibility), [verification](verification.md) and [physical WAN-off procedure](../specs/android-acceptance.md). Fixture operation is local. Physical LAN-only proof is pending. |
| Existing command center reuse | [Baseline audit](audit.md) records the searches and pending MDOT source. The exact existing checkout is required for the source and licensing review. |
| Demonstration | [Synthetic and physical run sheets](demo.md) describe the launch sequence. Synthetic motion, alerts, property placement and evidence checks passed. The physical sequence requires an authorized handset. |
| Optional integrations | [Relay](relay.md), [exchange](exchange.md), [workflows](workflows.md) and [Cartographer](cartographer.md) have scoped fixtures. Deploy and exercise the optional paths that the candidate advertises. |

## Candidate verification

- [ ] Record the exact commit, installed Kujo version, toolchain, platform, and the development or production signing identity.
- [ ] From a fresh source snapshot, run station preflight, native build, initialization, launch and doctor. For releases advertising FFmpeg-backed adapters or clip export, run `./watchtower preflight media` and verify each advertised path. Rebuild the APK from the documented SDK and verify its signature and SHA-256 digest.
- [ ] Run the native tests and vet, strict Kujo Spec, the full Eval suite with checksum verification, and Chrome integration. Preserve command output and report artifacts without frame images, private addresses, or credentials.
- [ ] Verify fresh backup, restore to a new location, storage reconciliation, accepted migration and rollback. Verify the candidate against supported filesystems and permission boundaries.
- [ ] Run the authorized physical Android checklist, including microphone, Wi-Fi interruption, WAN-off playback and token revocation. Preserve the private sanitized receipt.
- [ ] Compare sustained latency, capture slots, storage and recovery against the candidate's declared workload. Restrict capacity claims to verified scenarios.
- [ ] Complete the legacy MDOT source and license review, supported camera and platform checks, and security and privacy review for the intended distribution.
- [ ] Review dependency notices, the exact FFmpeg distribution configuration where applicable, model terms, and production signing custody. Publish the reviewed notes, installer instructions, compatibility matrix and artifact digests only after operator authorization.

Run the local Spec and Eval verification from the Watchtower source checkout with `spec` and Kujo on `PATH`. Set `KUJO_EVAL_ROOT` to the absolute path of the Eval source checkout. Isolated imports let Eval use its own modules while its fixture commands run from Watchtower. Use a fresh output directory for each run.

```sh
spec validate specs/watchtower.spec.yml --strict --json
mkdir -p build
eval_output=$(mktemp -d "$PWD/build/release-eval.XXXXXXXX")
kujo run --isolated-imports "$KUJO_EVAL_ROOT/main.kujo" run evals/watchtower.json \
  --artifact-checksums --output-dir "$eval_output" --json
kujo run --isolated-imports "$KUJO_EVAL_ROOT/main.kujo" verify-manifest \
  --output-dir "$eval_output" --json
```

Use the [verification report](verification.md) for dated evidence and outstanding release conditions.
