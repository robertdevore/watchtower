# Station performance benchmark

Watchtower ran generated 320 × 240 JPEGs through its loopback TLS camera gateway on a MacBookPro16,1 with an Intel Core i7-9750H, 12 logical CPUs, and 16 GiB RAM. The development host ran macOS 26.6.2. Each profile used a fresh private station directory. The workstation was shared with ordinary host processes.

## Reproduce the profiles

Compile the native adapter and the Apple Vision adapter, then run the benchmark. Python 3 is used only by the benchmark and fixtures.

```sh
scripts/build-native
scripts/build-vision
scripts/benchmark-station --seconds 20 --soak-seconds 600 > build/station-benchmark.json
```

Use `--profile idle|recording|multi_recording|motion|object|combined|soak` to run a subset. Each new receipt records the final gateway snapshot in `station_gateway`, alongside station counters and client acknowledgments. The target rate defaults to two frames per second per camera. Every camera uses authenticated fixture enrollment and bounded one-frame uploads. Late scheduled slots are skipped. Receipts marked `independent_exact_frame` sample live delivery separately from upload with at most one pending view per camera. Samples use the response frame ID and verify the JPEG bytes against the indexed file. Superseded, stale, and skipped busy observations are counted separately. Only exact matches enter the latency distribution. Live timings include upload, station processing, and the matching JPEG download. They exclude physical exposure, camera encoding, browser rendering, and physical network transit.

Linux uses the native station adapter, Python 3, FFmpeg and procps `ps`. The default Linux run covers idle, recording, multi-recording, motion and `capture_soak`. The last profile runs two continuous cameras with motion enabled and uses the same strict cadence and outage/recovery checks as the macOS soak. The `object`, `combined`, and `soak` profiles require Apple Vision. The `capture_soak` profile can also be selected explicitly on macOS for comparable load.

```sh
scripts/build-native
scripts/benchmark-station --profile capture_soak --soak-seconds 1200 --require-full-cadence > build/linux-capture-soak.json
```

The harness checks the device status once after an ambiguous upload response. Per-camera `upload_reconciliations` records the sequence and confirmation outcome. `station_count_matches_confirmations` compares the station count with direct acknowledgments and recovered confirmations together. The harness keeps direct acknowledgment and latency totals separate and preserves the strict transport failure.

Use `--require-full-cadence` when testing whether a specific workload retains every scheduled frame. The benchmark writes the JSON receipt and returns a failure status if any scheduled frame was missed or if any expected continuous recording is missing from the station. The `full_cadence_met` field records this result for each profile.

For long runs, use `--progress-file` with a new filename on persistent storage. The harness replaces this private JSON checkpoint atomically at capture start, once per minute, and after capture ends. It records client counters and system samples available at that point. Keep the final benchmark JSON separately for station counts, recovery and the cadence result.

The receipt and each checkpoint record the source commit and the executable names and SHA-256 digests for Kujo, the native adapter, FFmpeg, and the Apple Vision adapter when the selected profiles use it. These digests distinguish local builds of the same Kujo version.

The receipt's `measurement_failures` field records invalid CPU samples, an active profile with no accepted frames, or a detection profile that produced no required workload signal. The benchmark writes its capture and rejection details before returning failure for these conditions. A timeout or invalid response from a final station measurement preserves the available client and resource data, marks the affected observation unavailable, and fails the command. Unavailable station counts appear as JSON null.

CPU uses the difference between `ps -S` CPU times for the station process tree at the sampling boundaries. A reading of 100% represents one logical CPU. The sum includes exited children accounted for by the parent at each boundary. Peak sampled RSS sums the resident memory of the station processes every two seconds and can count shared pages more than once. Storage growth records changes in logical bytes and allocated filesystem blocks for the temporary station, including media and SQLite. Free and total volume space describe the measured filesystem. [Linux procps process accounting](https://gitlab.com/procps-ng/procps/-/raw/v4.0.4/man/ps.1)

Timed receipts include acknowledgment and offer-delay distributions for each minute. Worker-mode receipts also separate ordinary frames from Vision samples and include gateway and station timing stages. Receipts with `store_prepare` separate parsing, JPEG decode and hashing from connection setup and SQLite write admission in `store_wait`. Older receipts include JSON decode in store wait. Store work ends before the final database commit. Host load snapshots record the one-, five-, and fifteen-minute system load averages at each minute boundary.

Receipts with `filesystem_available_by_minute_bytes` record the observed range of available space from samples taken approximately every two seconds. Brief dips between samples can still cause write failures.

## Linux capture benchmark

At `605247d`, an unprivileged Ubuntu 24.04 x86-64 guest with Kujo 1.10.0 and distribution FFmpeg retained **480 of 480 slots** across two synthetic 2 FPS cameras for 120 seconds. The station count matched acknowledgments, with zero skipped slots, measurement failures, transport errors, or write rejections. It recorded 66 motion events. Upload acknowledgment p95 was 140 ms, matching live JPEG p95 was 197 ms, and the first matching live frame after reconnection returned in 148 ms. The run used RAM-backed storage and the capture-and-motion profile. [Linux capture receipt](benchmarks/linux-x86-64-2026-12-01-two-minute-capture.json)

## Measured short profiles

Each row targets 20 seconds. The JSON evidence records startup, configured and observed duration, latency distributions, storage bytes, and per-camera capture and rejection counts. [Short-profile measurements](benchmarks/intel-mac-2026-11-30-profiles.json)

| Profile | Accepted / slots | Retained FPS | CPU, one core | Peak sampled RSS | Live p95 | Vision samples | Allocated growth |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Idle | 0 / 0 | 0.00 | 1.1% | 35.8 MiB | — | 0 | 0 KiB |
| One camera, continuous | 40 / 40 | 1.97 | 15.0% | 38.3 MiB | 206 ms | 0 | 168 KiB |
| Two cameras, continuous | 80 / 80 | 3.94 | 30.9% | 45.2 MiB | 418 ms | 0 | 332 KiB |
| One camera, motion-triggered | 40 / 40 | 1.97 | 16.5% | 43.0 MiB | 264 ms | 0 | 168 KiB |
| One camera, object-triggered | 39 / 40 | 0.00 | 14.5% | 41.4 MiB | 1471 ms | 5 | 132 KiB |
| Two cameras, continuous with both detectors | 75 / 80 | 3.68 | 33.6% | 44.6 MiB | 2068 ms | 10 | 312 KiB |

The core and TLS gateway became ready in 663–1,717 ms across the six fresh stations, after setup. Motion mode recorded six motion events. Object mode ran five successful Apple Vision samples and retained zero frames because the generated input produced no recognized subjects. Combined mode ran ten successful samples and recorded eleven motion events.

The two-camera continuous profile accepted every scheduled slot. The short combined profile accepted 75 of 80 and its upload acknowledgment p95 rose from 208 to 536 ms. Four to eight live samples per active short profile make the short live p95 sensitive to individual samples. These runs cover the stated workload and do not establish a camera capacity limit.

## Baseline ten-minute combined run

Two cameras offered 2,400 slots at a combined target of 4 FPS. In 600.9 seconds they submitted and retained 1,735 frames, or 2.89 FPS. The bounded clients skipped 665 slots (27.7%) while prior requests were still in flight. All submitted requests returned 201. The first minute accepted 234 frames and the final minute accepted 131. Upload acknowledgment p50 was 593 ms and p95 was 1,167 ms. Across 174 matching live samples, p50 was 873 ms and p95 was 1,636 ms.

The station averaged 57.0% of one logical core, reached 98.1 MiB peak sampled RSS and ended at 56.1 MiB. It recorded 325 motion events and 278 successful Vision samples at 0.463 samples per second, with a mean Vision attempt of 358 ms. The fixture yielded no recognized subjects. Allocated station storage grew 7.4 MiB, with 4.0 MiB logical growth.

After the final acknowledgment, the paused camera first returned stale after 3.87 seconds. The harness waited through the outage threshold and reconnected with a new TLS connection. The first matching live JPEG returned in 1.59 seconds from reconnection start. The station recorded both outage and recovery events. [Ten-minute measurements](benchmarks/intel-mac-2026-11-30-soak.json)

The baseline ran normalization, optional Vision inference, and retention in a SQLite write transaction. Per-frame retention summed indexed bytes and scanned unprotected rows even below quota. The baseline could not isolate their costs from host contention. Physical-camera latency, production scenes and codec sizes, and multi-hour stability still require measurement.

## Retention index update

Schema 13 seeds the total of indexed frame bytes during migration. SQLite triggers update it in the same transaction as frame insertion, resize, or deletion. When there is quota headroom, the expiry query separately seeks expired buffered and retained rows using the existing retention index. When over quota, it reads the oldest unprotected candidates in the existing order. Both paths share the 256-candidate bound.

SQLite's query plan changes from a seek on `protected` followed by a scan to seeks on `protected`, `recorded`, and the time cutoff for the below-quota case. Normalization and optional Vision remain inline with the capture transaction.

In an isolated, in-memory SQLite check with a warm cache and 2,400 unexpired rows, the median time for quota lookup and expiry selection was 599 μs before the update and 10 μs after it. At 24,000 rows the medians were 6,528 μs and 10 μs. This measures SQL work without camera ingestion, file I/O, or inference.

The ten-minute repeat at `6bae691` targeted the same 2,400 slots on the same Intel Mac. It retained 1,808 frames (3.00 FPS), up from 1,735 (2.89 FPS) in the baseline. The clients skipped 592 slots (24.7%); all submitted requests returned 201. The final minute retained 95 frames. Upload acknowledgment median improved from 593 to 460 ms, while p95 increased from 1,167 to 1,251 ms. Live JPEG p95 increased from 1,636 to 1,808 ms across 182 samples. CPU averaged 54.4% of one logical core, peak sampled RSS was 86.8 MiB, and all 278 Vision attempts succeeded. The station recorded an outage and recovery after the timed run; the first matching live JPEG arrived 2.46 seconds after reconnection started. [Retention-index run](benchmarks/intel-mac-2026-11-30-retention-index-soak.json)

The update removes indexed-media growth from the below-quota SQL path. The repeated run still missed the 4 FPS target and showed a sustained slowdown. Host load varied between the runs, so the end-to-end differences do not isolate the index change's contribution. The combined-workload release gate remains open.

An exploratory Kujo 1.10.0 loopback probe ran 2,400 requests against a JSON-only route. The VM route's p95 rose from 3.0 ms in the first 600 to 6.4 ms in the last 600. Interpreter p95 was 1.9 and 2.0 ms at the same points. A separate 20-second combined station run with the interpreter retained 74 of 80 slots, compared with 76 of 80 in the indexed VM run. These short checks leave the sustained capture bottleneck open.

## LAN Vision worker trials

The station can run scheduled LAN Vision samples in bounded native workers. The default remains inline processing. Set `WATCHTOWER_FRAME_WORKERS=2` before the benchmark to measure the two-worker configuration on the same checkout. Receipts in this section predate gateway normalization of ordinary worker-mode frames.

In the initial ten-minute trial, sending every LAN frame through native preparation produced rejected fixture uploads. In the follow-up at `1ad1a11`, only frames due for Vision used native workers. A fixture client timed out after six seconds waiting for a TLS frame response. Both attempts exited before producing complete benchmark receipts. The host ran other compute-heavy workloads during the follow-up, so the trial cannot identify the cause of the timeout or isolate the throughput effect. The sustained combined-workload gate remains open. The benchmark now records per-camera transport errors, acknowledgment totals and the station's independent accepted count, and writes its receipt before failing transport or recovery checks.

Two subsequent 30-second runs used the same build (`d31c778`) under shared host load. Both offered 120 slots, every submitted upload returned HTTP 201, and station counts matched the acknowledgments.

| Configuration | Retained / slots | Retained FPS | Upload p95 | Live p95 | Vision samples | CPU, one core |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Inline | 83 / 120 | 2.71 | 1,155 ms | 2,498 ms | 14 | 41.8% |
| Two workers | 102 / 120 | 3.27 | 1,090 ms | 2,072 ms | 16 | 53.1% |

Live p95 reflects 10 and 11 matching samples. The sequential runs show a short-run improvement on this host and leave sustained capacity unverified. [Inline measurement](benchmarks/intel-mac-2026-11-30-combined-inline.json) · [Two-worker measurement](benchmarks/intel-mac-2026-11-30-combined-workers.json)


## Sequential ten-minute comparison with gateway counters

The inline and two-worker profiles ran sequentially on the same Intel Mac using station and benchmark source `3243c27`. Each used a clean station, two generated 320 × 240 feeds, a 2 FPS target per camera, continuous recording, motion detection and the built-in Apple Vision detector. A short synthetic demo check ran between profiles. The host was shared. Its one-minute load average was 5.93 at inline launch and 4.58 at worker launch.

| Configuration | Retained / slots | Retained FPS | Skipped slots | HTTP 429 | Upload p95 | Live p95 | CPU, one core | Peak RSS |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Inline | 2,239 / 2,400 | 3.73 | 160 | 1 | 757 ms | 1,103 ms | 53.1% | 96.7 MiB |
| Two workers | 2,315 / 2,400 | 3.85 | 84 | 1 | 724 ms | 1,011 ms | 61.1% | 87.7 MiB |

Neither profile recorded an upload or live-request transport error. Station index totals matched client acknowledgments. Both completed 283 Vision samples and recorded outage and recovery after the timed run. Matching live JPEGs returned 1.58 s and 1.70 s after reconnection with inline and two-worker processing, respectively. Allocated station growth was 9.55 MiB and 9.86 MiB.

Neither gateway reported admission saturation or upstream failure. The native Vision workers recorded zero busy responses and zero failed samples. The receipts record HTTP status for the two rejected uploads. The later harness records recognized rejection reasons for future runs. [Inline ten-minute receipt](benchmarks/intel-mac-2026-11-30-gateway-inline-soak.json) · [Two-worker ten-minute receipt](benchmarks/intel-mac-2026-11-30-gateway-workers-soak.json)

The final minute accepted 186 frames inline and 199 with workers from 240 offered slots. The workers handled 76 more frames overall while using eight percentage points more of one logical core. Shared load and sequential ordering limit attribution. Both runs missed scheduled slots and had a rejected upload. Inline remains the default. The measurements apply to this fixture workload. Sustained operation at the full target and physical-camera capacity remain open.

## Ten-minute run with independent live sampling

At `3e71a5f`, two Vision workers and two generated feeds used the same 4 FPS combined target. Uploads continued while the separate viewer checked each sampled frame. The station retained 2,315 of 2,400 scheduled slots (3.851 FPS). The clients skipped 84 slots and recorded one `camera_frame_rate_limited` response. The final minute retained 205 of 240 slots. The independent station total matched the client acknowledgments.

Upload acknowledgment p95 was 714 ms. Of 232 live attempts, 154 matched the exact frame and 78 returned a newer frame. The matched samples had a p95 of 1,028 ms. There were no stale or busy live samples, upload or live transport errors, gateway busy responses, or failed Vision attempts. The station recorded outage and recovery. The reconnected frame matched in 1.60 seconds. The harness exited with a capture gate failure because one submission was rejected. The run also missed the full scheduled target. [Independent sampling receipt](benchmarks/intel-mac-2026-11-30-independent-live-soak.json)

## Worker-mode gateway JPEG normalization

At `a74f328`, the native gateway used the existing ingress limit to normalize ordinary LAN JPEGs and reserved its Vision slots for frames scheduled for inference. The station issued capture policy without receiving the JPEG and rechecked the credential, sequence, and policy in the recording transaction. The worker fixture accepted a regular frame with the station JPEG subprocess intentionally disabled. It also checked mask changes and credential revocation during Vision sampling. Inline remains the default.

The 30-second two-worker smoke retained 118 of 120 slots. The ten-minute two-worker run retained 2,172 of 2,400 (3.614 FPS). All 2,172 submitted frames were accepted and the station count matched, but the clients skipped 228 slots. The final minute retained 164 of 240. Upload acknowledgment p50 was 214 ms and p95 was 898 ms. All 218 live samples matched the acknowledged frame, with p95 at 1,188 ms. CPU averaged 72.3% of one logical core. The gateway recorded no busy or upstream errors and all 282 Vision attempts succeeded. The reconnected frame matched in 1.76 seconds.

The earlier independent-sampling worker run retained 2,315 frames at 58.8% CPU. Shared host conditions and sequential execution limit attribution. The new worker path showed no sustained throughput improvement on these runs. The 4 FPS target remains open. [Gateway normalization receipt](benchmarks/intel-mac-2026-11-30-staged-lan-soak.json)

## Ten-minute station timing run

At `5a4dd00`, two gateway workers retained 2,191 of 2,400 scheduled frames (3.647 FPS). The clients skipped 209 slots. Every submitted frame was accepted, all 285 Vision samples succeeded, the gateway reported no busy responses or upstream errors, and reconnect-to-live took 1.59 seconds. The final minute accepted 179 frames.

Ordinary uploads show where the reported latency grew. Figures are medians in milliseconds for each minute. Store wait and store work are parts of the store round trip.

| Stage | First minute | Ninth minute | Final minute |
| --- | ---: | ---: | ---: |
| Client acknowledgment | 98.5 | 724.3 | 616.1 |
| Station plan round trip | 19.9 | 167.1 | 144.8 |
| Native JPEG normalization | 3.0 | 3.8 | 3.2 |
| Store round trip | 74.1 | 548.0 | 451.6 |
| Store wait | 4.0 | 160.0 | 139.5 |
| Store work | 61.0 | 309.0 | 274.0 |
| Client time outside the gateway | 1.0 | 0.9 | 0.7 |

The station's plan and store round trips account for most of the observed increase. JPEG normalization and time outside the gateway changed little. The one-minute host load rose from 3.52 at launch to 4.86 in the ninth minute and 6.79 in the final minute. The shared-host run cannot isolate Kujo scheduling, SQLite contention, or host load as the cause. [Per-minute stage timing receipt](benchmarks/intel-mac-2026-11-30-timed-lan-soak.json)

## Bounded SQLite connection reuse

At `f46d0af`, station requests leased SQLite connections from a pool capped at 32 with a 4-second acquisition deadline. The station still applies the foreign-key and write-wait policy to each request. The integration fixture rejected the last statement of a camera configuration transaction and confirmed that earlier updates rolled back and subsequent requests succeeded.

An isolated Kujo 1.10.0 probe ran 600 read-only transactions with an immediate write lock per trial against one local WAL database. The two fresh-connection trials took 1,020 and 216 ms. The corresponding pooled trials took 71 and 67 ms. Both paths applied the same connection settings. The probe measures a minimal transaction and omits capture, writing media, and concurrent activity.

The ten-minute two-worker run retained 2,208 of 2,400 scheduled frames (3.675 FPS). It skipped 190 slots and received two `507 frame_write_failed` responses, one per camera. The receipt does not identify the underlying write failures. The gateway logged no busy or upstream errors, all 282 Vision attempts succeeded, and reconnection restored matching live footage in 1.52 seconds. The capture gate failed on the 507 responses and the run remained below 4 FPS.

Ordinary upload acknowledgment medians in the pooled run were 91.0 ms in the first minute and 588.9 ms in the final minute. Plan medians rose from 17.2 to 137.0 ms and store medians rose from 69.6 to 443.7 ms. Connection reuse reduced the isolated open-and-transaction cost. The sustained station slowdown persisted in the shared-host run. [Pooled station receipt](benchmarks/intel-mac-2026-11-30-pooled-soak.json)

At `151a9bd`, the benchmark began recording allowlisted write-failure categories alongside HTTP rejection totals. A 30-second combined smoke run with two workers retained 119 of 120 offered slots, with one skipped slot and no write rejection. The cause of the two write failures in the earlier ten-minute run remains unknown. [Write category smoke receipt](benchmarks/intel-mac-2026-12-01-write-category-smoke.json)

## Reusable motion zone geometry

At `d512318`, the station cached the grid cell ranges for each camera's configured zones and privacy exclusions. A Kujo 1.10.0 comparison of 300 motion measurements per trial produced identical results with the previous and cached implementations. On the full-frame rectangle, the two trials took 2,005–2,031 ms previously and 208 ms with the cached ranges. For one rectangle plus one polygon, the times were 7,197–7,247 ms and 309 ms, respectively. These measurements omit capture transport and storage.

The ten-minute combined run with two workers retained **2,318 of 2,400 slots (3.858 FPS)**. The clients skipped 79 slots. Three uploads received HTTP 507 with category `space_exhausted`. The station's total matched acknowledgments, all 280 Vision samples succeeded, and the recovered frame was live within 1.50 seconds. Reported available space on the shared volume was 152 MB at the beginning and 396 MB at the end. Those samples do not establish available space at the instant of a rejection.

The previous pooled run retained 2,208 frames and used 75.2% of one logical core, compared with 62.6% in this run. The shared-host comparison includes other changes and does not isolate the cache's contribution. The synthetic workload remains below 4 FPS. The latest capture gate failed on the three rejected writes. [Motion geometry soak receipt](benchmarks/intel-mac-2026-12-01-motion-cells-soak.json)

## RAM-backed storage control

With the same station runtime as the motion geometry run, a ten-minute two-worker control at `fb8854d` placed the temporary station on a 256 MiB RAM-backed HFS+ volume through `TMPDIR`. Available space was 262 MB at the beginning and 247 MB at the end. The control retained **2,378 of 2,400 slots (3.960 FPS)**. It skipped 21 slots and returned one `camera_frame_rate_limited` rejection. No writes were rejected for storage failure. The station count matched acknowledgments and reconnection returned matching footage in 1.40 seconds.

The final minute retained 222 frames. Ordinary acknowledgment medians rose from 58.1 ms in the first minute to 497.3 ms in the last. Plan medians rose from 15.9 to 128.1 ms and store medians from 38.5 to 362.8 ms. The slowdown persisted with recording space available at both boundaries. The RAM-backed run also used a different filesystem and ran under different host load, so the comparison does not isolate the cause within the station. The run missed the full target and does not verify physical recording storage. [RAM-backed control receipt](benchmarks/intel-mac-2026-12-01-ram-control-soak.json)

## Bounded camera arrival jitter

At `282acc2`, a camera could spend one frame of burst credit while retaining the sustained admission interval of 140 ms. With two Vision workers and the same 256 MiB RAM-backed HFS+ configuration, the ten-minute combined run retained **2,396 of 2,400 scheduled frames (3.991 FPS)**. All submitted frames were accepted. The clients skipped four slots, and the station's count matched their acknowledgments. All 286 Vision samples succeeded, and the first matching live frame after reconnection arrived in 1.40 seconds. Upload acknowledgment p95 was 455 ms and matching live JPEG p95 was 535 ms. [Capture cadence receipt](benchmarks/intel-mac-2026-12-01-capture-cadence-soak.json)

The final minute retained 237 of 240 frames. Ordinary upload acknowledgment median rose from 57.6 ms in the first minute to 375.8 ms in the final minute. Plan and store medians rose from 15.5 and 38.6 ms to 101.1 and 268.7 ms. This run had no rate-limit, transport, or write errors. A single run on a shared machine cannot attribute the change from the previous run to the admission adjustment. The four missed slots keep the full-cadence gate open.

## Short-lived ordinary capture plans

At `0831a32`, two Vision workers and a 256 MiB RAM-backed HFS+ volume retained **2,399 of 2,400 scheduled frames (3.997 FPS)** during the ten-minute combined run. The client skipped one slot in the first minute. All submitted frames were accepted and the station count matched. All 280 Vision samples succeeded and the station recorded 335 motion events. Matching live footage returned 1.33 seconds after reconnection. The strict gate exited unsuccessfully because of the one missed slot. [Capture plan reuse receipt](benchmarks/intel-mac-2026-12-01-plan-reuse-soak.json)

Ordinary plan medians were 0 ms in the first and final minutes because reuse skipped the request on at least half of those frames. Final-minute ordinary store median was 121.2 ms, compared with 268.7 ms in the previous RAM-backed run. Upload acknowledgment p95 was 332 ms and matching live p95 was 377 ms. These sequential runs shared the workstation with other processes. The measurements cover generated input and RAM-backed storage.

## Synthetic Vision warmup and strict 4 FPS result

At `01fa9ec`, the gateway ran the built-in Vision requests on a generated blank image before serving. The strict ten-minute trial on the Intel Mac, with two Vision workers and the same 256 MiB RAM-backed HFS+ configuration, **retained all 2,400 scheduled frames** from the two 2 FPS camera fixtures. Every upload was acknowledged and matched the station count. There were no skipped slots, rejected uploads, or live and upload transport failures. All 280 Vision samples succeeded, 337 motion events were recorded, and matching live footage returned 1.35 seconds after reconnection. The strict command exited successfully. [Vision warmup receipt](benchmarks/intel-mac-2026-12-01-vision-warm-soak.json)

The measured capture window was 600.253 seconds including harness overhead, yielding 3.998 retained FPS. Gateway and core readiness took 1.55 seconds compared with 0.45 seconds in the previous trial. First-minute Vision p95 fell from 842 ms to 192 ms and its maximum from 1,093 ms to 209 ms. These sequential trials took place on a shared host. The pass covers the stated synthetic workload and storage configuration. Physical cameras, physical media and longer-duration capacity need separate evidence.

## Twenty-minute run under shared host load

At `53b8213`, two generated 2 FPS cameras, two Vision workers and a 512 MiB RAM-backed HFS+ volume retained **3,640 of 4,800 scheduled frames (3.029 FPS)** over 1,201.729 seconds. The clients acknowledged 3,639 frames, skipped 1,160 slots and recorded one upload timeout. The station retained one more frame than the clients acknowledged. The strict capture and cadence gate failed. No write failures were reported. Reconnection restored matching live footage in 3.65 seconds and recorded both outage and recovery. [Twenty-minute receipt](benchmarks/intel-mac-2026-12-01-twenty-minute-soak.json)

The first nine minutes accepted all 2,160 slots. The final minute acknowledged 70 of 240. Ordinary upload p50 rose from 44 ms at the start to 1,233 ms at the end, while the store round trip rose from 38 to 921 ms. The one-minute host load average rose from 3.0 at launch to 170.7 at the start of the final minute. Candidate builds and tests shared this machine during the run. The measurement captures degraded behavior under shared load. An isolated repeat is needed to establish twenty-minute capacity and determine the cause of the unmatched acknowledgment.

## Twenty-minute repeat with reconciled accounting

At `7546866`, two generated 2 FPS cameras and two Vision workers used the same 512 MiB RAM-backed HFS+ configuration. Watchtower builds and full test suites ran outside the timed workload. The Intel workstation remained shared. Its one-minute load average was 8.2 at launch and 14.0 at the final minute.

The station retained **2,956 of 4,800 scheduled frames (2.458 FPS)** over 1,202.522 seconds. The clients skipped 1,844 slots. All submitted uploads were acknowledged and the independent station count matched, with zero upload or live transport errors. All 541 Vision samples succeeded, and there were no write failures. Matching live playback returned 2.21 seconds after reconnection, with outage and recovery events recorded. The strict cadence gate failed. [Twenty-minute repeat receipt](benchmarks/intel-mac-2026-12-01-twenty-minute-repeat.json)

The first three minutes acknowledged all 720 slots. The final minute acknowledged 84 of 240. For ordinary uploads, the median store round trip rose from 87 to 1,054 ms and the median JPEG processing time rose from 5.9 to 8.6 ms. The recorded store wait grew from 6 to 319 ms and store work grew from 68 to 558 ms. Test conditions and sampled timings leave the underlying cause and isolated workload capacity open.

## Worker JPEG preparation before SQLite write admission

Sequential four-minute strict trials compared `ab4bca2` with `7264a72` on the same shared Intel Mac. Both used the same native and Vision binaries, two generated 2 FPS cameras, two Vision workers and a 512 MiB RAM-backed HFS+ volume. Each retained all **960 scheduled frames**, matched all acknowledgments to the station count and completed all 112 Vision samples. Each had zero skipped slots and zero upload or live transport errors. Matching live footage returned after 1.41 seconds before the change and 1.76 seconds after it. [Before receipt](benchmarks/intel-mac-2026-12-01-writer-prep-before.json) · [After receipt](benchmarks/intel-mac-2026-12-01-writer-prep-after.json)

Ordinary frame median store work was 58 ms before and 48 ms after in the first minute, then 85 ms before and 71 ms after in the final minute. The new preparation stage took a median of 6–9 ms across the four minutes. Upload acknowledgment p95 was 484 ms before and 459 ms after. Matching live JPEG p95 was 555 ms before and 492 ms after. One-minute system load averaged 12.7 at baseline launch and 10.4 in its final minute, versus 9.9 and 14.7 in the candidate. Host load varied across the trials. These measurements establish four-minute cadence for both revisions. The twenty-minute gate remains open.

## Twenty-minute cadence after worker preparation changes

At source `c15f416`, the same locally built native and Vision binaries from the four-minute comparison ran two generated 2 FPS cameras and two Vision workers on the Intel Mac with 512 MiB RAM-backed HFS+. The station retained **3,771 of 4,800 scheduled frames (3.139 FPS)** over 1,201.269 seconds. The clients skipped 1,029 slots. The station matched every submitted upload to a recording and acknowledgment, with zero upload or live transport errors. All 549 Vision samples succeeded. Matching live footage returned in 2.13 seconds after reconnection, with outage and recovery events recorded. The strict cadence command returned exit status 1. [Twenty-minute writer preparation receipt](benchmarks/intel-mac-2026-12-01-writer-prep-twenty-minute.json)

Both clients met cadence for the first five minutes. In the final minute they retained 128 of 240 slots. Ordinary frame median store preparation rose from 7 to 74 ms, SQLite write admission from 2 to 86 ms, and transaction work from 58.5 to 393 ms. Gateway JPEG processing stayed near 6.24 ms. Overall upload acknowledgment p95 was 1,124 ms and matching live JPEG p95 was 1,364 ms. The shared host's one-minute load average was 12.4 at launch, peaked at 17.3 in the minute samples, and was 10.8 in the final capture minute. RAM-backed storage had 426 MB free at the end. The slowdown extended to work outside the write transaction. The measurements leave the cause open.

## Kujo routed HTTP control

Run `scripts/benchmark-runtime-http` to isolate dispatch and JSON processing. It starts a fresh loopback Kujo process for each mode and sends 8,000 identical requests in eight blocks. The handler parses a small JSON document and hashes a fixed string. The request path consists of loopback HTTP, JSON parsing and hashing. The final block starts on a fresh client connection to check whether the cost persists across connections.

| Kujo 1.10.0 execution mode | Handler p50, first → last block | Round-trip p50, first → last block | RSS at first → last block |
| --- | ---: | ---: | ---: |
| VM | 0.419 → 6.520 ms | 2.451 → 19.360 ms | 11,604 → 36,744 KiB |
| Interpreter | 0.091 → 0.089 ms | 1.623 → 1.621 ms | 8,080 → 8,184 KiB |

The VM creates a globally unique handler name per dispatch. Cleanup assigns `Null` to that name, leaving the binding in the environment. Dispatch copies the environment into a fresh VM, and some native calls refresh it again. The benchmark confirms request-count-dependent overhead independently of SQLite. The share of Watchtower's sustained slowdown attributable to dispatch remains open. [Benchmark receipt](benchmarks/intel-mac-2026-12-01-kujo-http-dispatch.json) · [Kujo v1.10.0 VM dispatch source](https://github.com/kujolang/kujo/blob/5d1eeca402f0dfbd1450452f796417fad0c5aa00/src/vm.rs#L7176-L7213) · [Environment copy](https://github.com/kujolang/kujo/blob/5d1eeca402f0dfbd1450452f796417fad0c5aa00/src/interpreter/mod.rs#L600-L606)

The interpreter serves as a control for the small fixture. In Watchtower's capture-worker test, interpreter mode returned HTTP 500 for an unauthorized internal capture-plan request whose contract requires HTTP 404. Watchtower uses the VM.

### Stack-based callback validation

Local Kujo commit `9353e61b`, based on `5a033968`, passes the request and handler to the VM on its stack. Its regression test dispatched 64 requests and verified that the global binding count stayed fixed. The routed HTTP closure, concurrency, and upload suites passed 16 checks. Watchtower also passed its capture-worker authorization, privacy and receipt checks.

The patched unoptimized executable ran the same 8,000-request control with median VM handler time of 0.470 ms in both the first and final blocks. Round-trip medians were 2.258 and 2.245 ms, and observed RSS was 13,016 and 13,088 KiB. These runs compare latency and memory growth within each executable. The patched development build and the released runtime use different source baselines and compiler profiles. [Patched runtime receipt](benchmarks/intel-mac-2026-12-01-kujo-http-stack.json)

A separate 30-second combined station run started under a one-minute host load of 207.9. The station recorded all 78 submitted frames out of 120 scheduled and returned no upload transport errors. All 14 Vision attempts failed. This run missed the strict gate. [Shared-load station receipt](benchmarks/intel-mac-2026-12-01-kujo-http-stack-station-shared.json)

A second local Kujo build used `profile.dev.package.kujolang.opt-level=1`. The core install, recording, backup, restore, and capture-worker tests passed. During its combined smoke run, the final diagnostics connection timed out on the shared workstation. The harness now preserves client and resource measurements when an end-of-run station measurement fails. A fault-injected recording run verified that the receipt survives and fails strict cadence with an unavailable retained count. The corresponding normal run retained all 16 scheduled frames. The twenty-minute combined gate remains open.

### Twenty-minute station trial with the callback fix

Watchtower `c9edbba` ran two generated 2 FPS cameras and two Vision workers on the Intel Mac with 512 MiB RAM-backed HFS+. The benchmark used local Kujo commit `9353e61b` with package optimization level 1 and executable SHA-256 `7522b2c672e92c3333923bb3d046a02b6dc23ca06ec75bdfd3db8c76d60a1f9f`. The executable passed the core install and capture-worker tests after rebuilding on persistent storage.

The station retained **4,608 of 4,800 scheduled frames (3.837 FPS)**. Every submitted frame was recorded and acknowledged. All 557 Vision samples passed, with zero upload or live transport errors. Matching live playback resumed in 1.82 seconds. Upload acknowledgment p95 was 810 ms and matching live JPEG p95 was 941 ms. Mean station CPU was 66.8% of one logical core and peak sampled resident memory was 92.3 MiB. The strict gate failed because clients skipped 192 slots. The persistent checkpoint agreed with the final client totals. [Twenty-minute callback stack receipt](benchmarks/intel-mac-2026-12-01-kujo-http-stack-twenty-minute.json)

The one-minute host load average was 14.0 at launch, reached 48.8 in the sampled minutes and was 27.5 in the final capture minute. At the first and last capture minutes, ordinary frame median preparation was 14 and 23 ms, write admission was 5 and 11 ms, and transaction work was 112 and 225 ms. The previous twenty-minute trial retained 3,771 frames. The builds and shared-host conditions differed across the trials. Sustained full cadence remains open.

### Twenty-minute repeat under lighter shared-host load

Watchtower `4ada35a` used the same verified local Kujo executable, two synthetic cameras at 2 FPS each, two Vision workers, and a 512 MiB RAM-backed HFS+ volume. It retained **4,797 of 4,800 slots (3.997 FPS)** over 1,200.276 seconds. The station matched all submissions to acknowledgments and recordings, with zero transport or write failures. All 560 Vision samples passed. Matching live footage returned after 418 ms during reconnection. The strict gate failed on three skipped slots. [Twenty-minute repeat receipt](benchmarks/intel-mac-2026-12-01-kujo-http-stack-lighter-load.json)

One-minute host load averaged 4.74 at launch, peaked at 6.74 in the sampled minutes, and was 4.03 in the final capture minute. Ordinary median transaction work was 63 ms at the start and 58.5 ms in the final minute. Upload acknowledgment p95 was 461 ms and matching live JPEG p95 was 486 ms. The run extends the synthetic baseline across twenty minutes under the measured load. Full cadence and physical throughput remain open.

### Twenty-minute repeat with executable fingerprints

Watchtower `54ca83a` ran two synthetic 2 FPS cameras with two Vision workers, the locally optimized Kujo callback runtime, and a 512 MiB RAM-backed HFS+ volume. The station retained **4,618 of 4,800 scheduled frames (3.848 FPS)** over 1,200.250 seconds. All 4,618 submissions were acknowledged and matched the station's independent count. The client skipped 182 slots, and the strict cadence check exited 1. There were no upload or live transport errors, write failures, or gateway busy responses. Live footage matched 1.20 seconds after reconnection. [Twenty-minute benchmark receipt](benchmarks/intel-mac-2026-12-01-fingerprinted-twenty-minute.json)

The one-minute host load average was 23.92 at launch, peaked at 42.75, and was 9.69 in the final capture minute. Station processes averaged 68.02% of one logical core, peaked at 116.3 MiB RSS, and added 23.6 MiB of allocated storage. Upload acknowledgment p95 was 827 ms, and matching live JPEG p95 was 909 ms. The station recorded 660 motion events. Vision completed 551 of 557 attempts, with six failures and no busy responses. The aggregate counters leave the cause of the Vision failures unresolved. The final checksum and counter verification agreed with the persistent checkpoint.

### Capture provenance smoke

At `eae813d`, two 30-second capture-and-motion trials used two synthetic 2 FPS cameras and RAM-backed storage. They retained 70 and 98 of 120 scheduled frames. Every submitted frame was acknowledged and recorded, and the independent station counts agreed. The strict cadence gate failed on 50 and 22 skipped slots. The first sampled one-minute host loads were 446.1 and 323.7 on the shared 12-logical-CPU workstation. These trials leave the performance cost of capture provenance unmeasured. [First receipt](benchmarks/intel-mac-2026-12-01-capture-provenance-smoke.json) · [Repeat receipt](benchmarks/intel-mac-2026-12-01-capture-provenance-repeat.json)
