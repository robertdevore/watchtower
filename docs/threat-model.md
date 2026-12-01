# Watchtower threat model

The operator owns the workstation, camera endpoints, and LAN address selection. Separate the browser administrator, the per-camera device, the LAN transport adapter, and the local data directory. Treat uploaded bytes, claimed timestamps and Android health metadata as untrusted. A compromised paired device can fabricate or omit its own observations.

- The Kujo API listens on loopback. The optional LAN gateway terminates TLS 1.2 or greater and dispatches only device routes. Android requires a fingerprint acquired directly from the operator and disables redirect following.
- The camera receives a short-lived, random, one-use enrollment ticket. Claim and administrative approval are separate steps. A pending or revoked camera cannot upload.
- Device tokens are isolated from administrator access and stored hashed at the server. The Android app encrypts its credentials using an Android Keystore key. The administrator token is a private local file. Browser requests require an explicit bearer header. The station owner can atomically replace the offline credential under the same exclusion lock used by the serving station. Restoring a backup reinstates the administrator token from its snapshot until rotated.
- JPEG upload preflight checks authorization, media type, and size. Decode dimensions, processes, and simultaneous gateway requests are bounded. Native image code re-encodes and strips metadata after applying configured server-side masks. The LAN TLS connection carries the input frame to the workstation, and masking happens before persistence, display and export.
- Replays of old frame sequences are rejected. Server receive time controls freshness and retention. Camera capture time is reported separately.
- Private data files and a private data directory depend on the host account, OS permissions, and disk protection. A malicious process running as the same account is outside this isolation boundary. Protect backups under the same policy.
- Evidence verification compares exact stored bytes to the digest committed at ingest. The digest alone cannot demonstrate completeness or scene accuracy. Frame references can outlive retained bytes.
- Use private LAN or operator-configured VPN transport, with a deliberately chosen listener address. No router or external provider is configured by this application.
- Parser resource limits reduce impact. Full process sandboxing, deployment rate budgets, device time attestation, independent forensic verification, and secure deletion remain separate requirements.

A transient raw JPEG is staged in Kujo's mode-0600 spool before normalization. A terminated upload can leave bytes behind. The private spool is excluded from backup handling and the local maintenance task removes recognized interrupted-upload artifacts after one minute. File-system snapshots and recoverable disk remnants depend on the host's protection policy.

Local viewer sessions carry explicit camera grants and a live, review, or export role. Requests check expiry and current grants server-side. Revoking a camera removes viewer access to its retained footage, and rotation invalidates the previous viewer bearer. These controls govern future requests. Information already delivered to a viewer remains under the viewer's control.

Scheduled workflows require the local administrator and use fixed destinations. Recording windows apply only to cameras already set to Scheduled recording. Pause windows suppress retention and pre-event promotion during the window. Workflow history and scheduled backups are private station data. A backup includes administrative credentials and may include the TLS private key. Status-only workflow receipts contain execution timing and identifiers and require the same administrator access to retrieve.

Cartographer layouts and raster floor plans have the same local administrator boundary as diagnostics. The native decoder bounds the input and raster dimensions and saves a re-encoded image. The application never fetches a floor plan URL. Floor plans are sensitive station data and remain in private station backups.

Command telemetry, saved layouts and evidence lineage are administrator-only station data. The dashboard measures accepted payload bytes and local processing. Reported battery and thermal levels retain the camera trust boundary. Synchronized playback reuses camera-scoped recording authorization and station receipt timestamps.

Perimeter distinguishes analysis-only exclusion from pixel redaction. A pixel exclusion or privacy mask is applied within the native normalizer before the image is persisted or served. An analytic exclusion also masks a separate inference sample and rejects detections touching the exclusion. Aggregate class transitions retain no identity or cross-camera tracking key.
