# Intel Mac station benchmark

Watchtower ran generated 320 × 240 JPEGs through its loopback TLS camera gateway on a MacBookPro16,1 with an Intel Core i7-9750H, 12 logical CPUs, and 16 GiB RAM. The development host ran macOS 26.6.2. Each profile used a fresh private station directory. The workstation was shared with ordinary host processes.

## Reproduce the profiles

Compile the native adapter and the Apple Vision adapter, then run the benchmark. Python 3 is used only by the benchmark and fixtures.

```sh
scripts/build-native
scripts/build-vision
scripts/benchmark-station --seconds 20 --soak-seconds 600 > build/station-benchmark.json
```

Use `--profile idle|recording|multi_recording|motion|object|combined|soak` to run a subset. The target rate defaults to two frames per second per camera. Every camera uses authenticated fixture enrollment and bounded one-frame uploads. Late scheduled slots are skipped. The live timing samples include upload, station processing, and the download of the matching JPEG. They exclude physical exposure, encoding in the camera, browser rendering and physical network transit.

CPU uses the difference between macOS `ps -S` CPU times for the station process tree at the sampling boundaries. A reading of 100% represents one logical CPU. The sum includes exited children accounted for by the parent at each boundary. Peak sampled RSS sums the resident memory of the station processes every two seconds and can count shared pages more than once. Storage growth records changes in logical bytes and allocated filesystem blocks for the temporary station, including media and SQLite. Free and total volume space describe the shared host volume.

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

## Ten-minute combined run

Two cameras offered 2,400 slots at a combined target of 4 FPS. In 600.9 seconds they submitted and retained 1,735 frames, or 2.89 FPS. The bounded clients skipped 665 slots (27.7%) while prior requests were still in flight. All submitted requests returned 201. The first minute accepted 234 frames and the final minute accepted 131. Upload acknowledgment p50 was 593 ms and p95 was 1,167 ms. Across 174 matching live samples, p50 was 873 ms and p95 was 1,636 ms.

The station averaged 57.0% of one logical core, reached 98.1 MiB peak sampled RSS and ended at 56.1 MiB. It recorded 325 motion events and 278 successful Vision samples at 0.463 samples per second, with a mean Vision attempt of 358 ms. The fixture yielded no recognized subjects. Allocated station storage grew 7.4 MiB, with 4.0 MiB logical growth.

After the final acknowledgment, the paused camera first returned stale after 3.87 seconds. The harness waited through the outage threshold and reconnected with a new TLS connection. The first matching live JPEG returned in 1.59 seconds from reconnection start. The station recorded both outage and recovery events. [Ten-minute measurements](benchmarks/intel-mac-2026-11-30-soak.json)

The combined run shows an unresolved capacity issue for this workload. The frame route currently runs normalization, optional Vision inference, and retention accounting inside a SQLite write transaction. Retention recomputes the sum of indexed frame bytes on each accepted frame. These are candidate contributors to the observed latency and slowdown. The runs did not isolate their individual cost from host contention. Physical-camera end-to-end latency, production scenes and codec sizes, and multi-hour stability still require separate measurement.
