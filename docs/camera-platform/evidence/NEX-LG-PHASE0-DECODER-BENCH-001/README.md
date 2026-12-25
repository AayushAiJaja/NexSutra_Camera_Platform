# Phase 0 Evidence Report — Decoder Feasibility & Resource Benchmark (`NEX-LG-PHASE0-DECODER-BENCH-001`)

> **Status:** Revision 2 — WP-A Remediation (`B01`–`B04` Addressed; Revised `D06` Package **`OWNER_APPROVED`** on `2026-12-25` for Bounded Synthetic-Only Phase 1; Target ARM64 Qualification Remains `NOT_RUN`)
> **Parent Baseline:** [NEX-LG-EDGE-MOTION-CLOUD-AI-PLAN.md](../../plans/NEX-LG-EDGE-MOTION-CLOUD-AI-PLAN.md) (`ca2f1cc60ec621d63ea3128a274907791e85aa01`, Revision 4, merged via PR #22)
> **Evidence Artifacts:** [phase0_decoder_bench.py](phase0_decoder_bench.py) | [raw-results.json](raw-results.json)
> **Evidence Boundary:** **Synthetic macOS ARM64 host feasibility benchmark ONLY.** Does **not** constitute target Linux ARM64 Buildroot qualification, physical camera validation, real-AI accuracy qualification, production readiness, or ISP pilot readiness.

---

## 1. Measurement Provenance & Exact Reproduction (`B01`)

- **Candidate SHA at run:** `af6bf6d5bdbf7f118dc8b5a2510f5c1d64595030` (`docs/nex-lg-phase0-benchmark-and-phase2-contract`)
- **Timestamp (UTC):** `2026-12-25T20:06:10.164195+00:00`
- **Host:** `macOS-15.7.4-arm64-arm-64bit-Mach-O` (`arm64`, 8 CPUs), Python `3.15.2`, `go1.27.5 darwin/arm64`
- **FFmpeg:** `ffmpeg version 9.0.2` (Homebrew; `--enable-gpl`, `--enable-neon`, `--enable-pthreads`, `--enable-shared`)
- **Exact Reproduction Command:**
  ```sh
  python3 docs/camera-platform/evidence/NEX-LG-PHASE0-DECODER-BENCH-001/phase0_decoder_bench.py \
    --out docs/camera-platform/evidence/NEX-LG-PHASE0-DECODER-BENCH-001/raw-results.json
  ```
- **Note on Prior Run:** The earlier unarchived run reported `ru_children_max_rss = 82.56 MiB` for Mode A (contaminated by the earlier `libx264` generator child) and `first_frame_ms ~2,013 ms` (inflated by a `1.0 s` per-attempt read timeout across 2 buffered frames). Both artifacts were corrected in `phase0_decoder_bench.py` and re-measured cleanly below; historical raw output from the superseded run is unavailable and is superseded by [raw-results.json](raw-results.json).

### Synthetic Fixture Manifest (`raw-results.json`)

| Fixture | Resolution / FPS / Dur / GOP | Source | Bytes | SHA-256 (first 16 hex) | IDR AUs |
|---|---|---|---|---|---|
| `c360` | `640x360`, 15 fps, 6 s, GOP 15 | `testsrc2` | 946,737 | `e0ce507c8423a56b…` | 6 |
| `c360_bright` | `640x360`, 15 fps, 4 s, GOP 15 | `white` + noise 8 | 3,478,833 | `5db0422c4d7d9d7c…` | 4 |
| `c720` | `1280x720`, 15 fps, 6 s, GOP 15 | `testsrc2` | 3,454,969 | `11262f38225da387…` | 6 |
| `c720_dark` | `1280x720`, 15 fps, 4 s, GOP 15 | `black` + noise 8 | 11,185,677 | `5e528f6f858aa4de…` | 4 |
| `c1080` | `1920x1080`, 15 fps, 6 s, GOP 15 | `testsrc2` | 6,941,348 | `3d468bb5d4e0cbd2…` | 6 |

*(Full 64-character SHA-256 digests are preserved in [raw-results.json](raw-results.json).)*

---

## 2. Clean Re-Measured Results (`os.wait4` Kernel RSS/CPU, 3 Runs × 30 Iterations)

### 2.1 Mode A (Per-Frame Spawn, Clean Isolated `wait4`) vs. Mode B (Persistent Pipe, `-threads 1`, `160x90` gray)

| Mode / Profile | IDR AU Avg / Max | Startup `first_frame_ms` Avg | Steady Decode Avg / p95 max / Max | Peak RSS (`ru_maxrss` max) | CPU / Frame Avg | Buffer Depth |
|---|---|---|---|---|---|---|
| **Mode A — per-frame spawn (`640x360`, 10 spawns)** | 20.8 / 22.6 KiB | N/A (every frame spawns) | **29.01 ms** / — / 34.81 ms | 13.76 avg / 14.73 max MiB | **25.81 ms** | N/A |
| **Mode B — persistent (`640x360`, 3×30)** | 20.8 / 22.6 KiB | **111.34 ms** | **0.76 ms** / 0.95 ms / 0.97 ms | **16.91 MiB** | **1.71 ms** | 2 frames |
| **Mode B — persistent (`1280x720`, 3×30)** | 62.6 / 67.6 KiB | **109.44 ms** | **1.77 ms** / 2.23 ms / 2.43 ms | **22.36 MiB** | **2.91 ms** | 2 frames |
| **Mode B — persistent (`1920x1080`, 3×30)** | 111.5 / 117.4 KiB | **136.14 ms** | **3.03 ms** / 4.38 ms / 4.42 ms | **30.88 MiB** | **4.50 ms** | 2 frames |

*Persistent pipe is **~38× lower wall latency** (`0.76 ms` vs `29.01 ms`) and **~15× lower CPU/frame** (`1.71 ms` vs `25.81 ms`) than per-frame spawning at `360p`.*

### 2.2 On-Demand JPEG Snapshot Encode (`qscale=5` ≈ q75–82)

| Target Resolution | JPEG Size (`testsrc2`) | One-Shot Encode Latency | Peak RSS (`ru_maxrss`) |
|---|---|---|---|
| `640x360` | **13.86 KiB** | 40.36 ms | 17.92 MiB |
| `1280x720` | **39.12 KiB** | 37.06 ms | 23.56 MiB |

### 2.3 Isolated Single-IDR, Camera Switching, Malformed Input & Crash Recovery (`B02`)

| Check | Result | Measured Details |
|---|---|---|
| **Isolated single IDR emits without next frame** | **`false` (Finding)** | Even with `-flags low_delay -probesize 4096 -fflags +nobuffer` + AUD flush (`00 00 00 01 09 F0`), `ffmpeg -f h264 -i pipe:0` requires **2 additional frames** before emitting the first output. |
| **Repeated isolated camera switch (`360p` bright ↔ `720p` dark, 6 switches)** | `PASS` | `switch_startup_ms`: **157.48 ms avg / 169.04 ms max**; all 6 attributions correct (`254.42` vs `0.15` mean luma). |
| **Parallel two-camera isolated decoders** | `PASS` | Bright `254.42` / dark `0.15`; `parallel_cross_camera_contamination: false`. |
| **Malformed H.264 garbage** | `PASS` | `malformed_rc=69`, `malformed_emitted_frame: false`. |
| **`SIGKILL` crash & restart recovery** | `PASS` | Restart + 2-frame warmup recovered valid `160x90` frame in **113.84 ms**. |

---

## 3. Decoder Warmup, Output Correlation & Fallback (`B02`)

Because `ffmpeg -f h264 -i pipe:0` holds a **2-frame parser depth** (`isolated_single_idr_emits_without_next_frame: false`):

1. **Separated deadlines (replacing single ambiguous 250 ms figure):**
   - *Initial decoder startup (cold spawn to first frame):* provisional target `<= 300 ms` (measured `109–136 ms` host).
   - *Steady-state decode (post-warmup per frame):* provisional target `<= 50 ms` host / `<= 250 ms` target ARM64 (measured `0.76–3.03 ms` host).
   - *Isolated camera-switch restart (new process):* provisional target `<= 300 ms` (measured `157–169 ms` host).
   - *Crash recovery (`SIGKILL` to resumed output):* provisional target `<= 500 ms` incl. backoff (measured `114 ms` host restart).
2. **Sparse-IDR impact & attribution invariant:**
   - Feeding only 1 fps IDRs into `ffmpeg -f h264 -i pipe:0` causes a **2-IDR (~2 s) pipeline lag** for the very first observation on a newly started decoder and delays emission of an isolated IDR until subsequent frames arrive.
   - **Required Phase 1 attribution rule:** Maintain **one isolated decoder context per active analytics camera** (no shared cross-camera H.264 byte pipe) with a **strict bounded FIFO correlation ring** storing `(camera_id, profile, binding_revision, frame_seq, captured_at)` matching the decoder's in-flight queue depth. On SPS/PPS change, stream reset, binding change, or decoder restart: **flush/restart the camera's decoder and clear its FIFO ring** so stale frames can never be attributed to a new binding or another camera.
3. **Bounded alternative (preserving `D04`):** If target Linux ARM64 testing shows the 2-frame demuxer delay or per-process RSS is unacceptable, evaluate a persistent LGPL-only **direct `libavcodec` (`avcodec_send_packet` / `avcodec_receive_frame`)** helper (zero demuxer buffering) before abandoning FFmpeg.

---

## 4. Revised Proposed `D06` Threshold Package & Aggregate Memory Envelope (`B03`)

> **Status:** **Proposed future acceptance criteria — NOT yet owner-approved and NOT evidence that the current product satisfies them.**

### 4.1 Per-Decoder & Aggregate Memory Envelope (Host Provisional)

| Component | Provisional Limit | Basis / Notes |
|---|---|---|
| Single `640x360` decoder RSS | **`<= 24 MiB`** | Host measured `16.91 MiB` (~42% headroom) |
| Single `1280x720` decoder RSS | **`<= 30 MiB`** | Host measured `22.36 MiB` (~34% headroom) |
| Single `1920x1080` decoder RSS | **`<= 40 MiB`** | Host measured `30.88 MiB` (~30% headroom; fixes prior `32 MiB` overflow) |
| Encoded AU buffer + IPC + raw luma + RAM JPEG queue | **`<= 16 MiB`** | 4 MiB aggregate AU cap + bounded snapshot ring + pipe buffers |
| **Aggregate gateway analytics envelope (max 2 active decoders)** | **`<= 96 MiB`** (`1080p`×2 + `16 MiB`) | Soft-sheds/suspends analytics before impacting live-view RTSP/WHIP slots |

- **Admission & overload policy:** Hard cap `max_active_analytics_decoders = 2` (provisional; `1` on `< 512 MiB` target devices). If live-view requires CPU/RAM, suspend lowest-priority analytics cameras first; never reject authorized live-view WHIP sessions for analytics.
- **No unmeasured target claim:** We do **not** assume a stripped Linux ARM64 LGPL-only build will hit `12–24 MiB` until measured on target hardware (`NOT_RUN`).

### 4.2 Complete `D06` Threshold Matrix (For Owner Sign-Off)

| Metric | Proposed Threshold | Workload, Baseline & Measurement Procedure |
|---|---|---|
| **Live-view startup latency delta** | `<= +150 ms` or `<= +10%` (whichever larger), **p95** | 2 live cams + 2 analytics cams (max 1 fps IDR) vs. `v0.1.0-engineering.1`, 10 cold starts each |
| **Live-view frame drop rate** | `<= +0.5 pp` delta **and** `<= 1.0%` absolute | 60 s dual-stream Chrome `getVideoPlaybackQuality()` (`droppedVideoFrames / totalVideoFrames`) |
| **Frame cadence & freezes** | `0` stalls `> 1.0 s`; p95 inter-frame gap `<= 100 ms` | Measured from `requestVideoFrameCallback` timestamps over 60 s steady-state |
| **CPU overhead** | `<= +15%` single-core equivalent (incremental) | Total gateway + decoder process-tree CPU (`os.wait4` / `/proc/<pid>/stat`) vs. baseline |
| **Decoder RSS (host provisional)** | **`24 MiB` (`360p`) / `30 MiB` (`720p`) / `40 MiB` (`1080p`)** | Per-process kernel `ru_maxrss` / Linux `VmRSS` over 3×30-frame runs |
| **Aggregate analytics memory** | **`<= 96 MiB`** (2 decoders + queues + IPC) | Sum of decoder RSS + Go heap/queue accounting during 2-cam burst |
| **Decoder crash isolation** | **`0` lost live WHIP sessions** | `SIGKILL` active decoder mid-stream during 60 s live view |
| **Memory stability (leak check)** | `<= +2 MiB` steady-state RSS drift over `10 min` | Periodic RSS sampling at 30 s intervals after 60 s warmup |
| **Startup / switch / recovery** | Startup `<= 300 ms`; switch `<= 300 ms`; recovery `<= 500 ms` | Cold spawn, alternating SPS/PPS switch, and `SIGKILL` restart to valid frame |
| **Cross-camera attribution** | **`0` misattributed frames or snapshots** | Alternating bright/dark/labeled fixtures + SPS/PPS change + FIFO correlation |

---

## 5. Linux ARM64 Target Qualification & LGPL Packaging (`B04`)

- **Licensing correction:** Host Homebrew `ffmpeg 9.0.2` uses `--enable-gpl` (GPLv3). Distributing GPL-enabled FFmpeg is **not inherently illegal**; rather, it is **incompatible with the owner-selected LGPL-only firmware packaging direction** (`D04`, `RSK-07`).
- **Target Buildroot LGPL-only configure recipe (to validate on Linux ARM64):**
  ```sh
  ./configure --prefix=/usr --enable-cross-compile --arch=arm64 --target-os=linux \
    --disable-gpl --disable-nonfree --disable-version3 --disable-everything \
    --enable-decoder=h264 --enable-parser=h264 --enable-demuxer=h264 \
    --enable-protocol=pipe --enable-swscale --enable-encoder=mjpeg \
    --enable-muxer=image2pipe --enable-pthreads --enable-neon --enable-shared
  ```
- **Target qualification checks (`NOT_RUN` — mandatory before Phase 1 merge/deployment):**
  1. Confirm `ffmpeg -L` prints **LGPL v2.1+** and `ldd` shows no GPL shared libraries.
  2. Measure `VmRSS`, CPU%, thermal stability, startup/switch/recovery, and 10 min drift on target Linux ARM64 Buildroot hardware under 2-cam concurrent live view.
  3. Record physical RTSP camera compatibility (variable GOP, B-frames, IR/night noise).

---

## 6. Bounded Synthetic-Only Phase 1 Path (Owner-Approved Option)

With owner approval of the revised `D06` package above:
- **Permitted now (synthetic-only engineering branch in `NexSutra_Legacy_Gateway`):** Implement `SourceManager` (ref-counted fan-out), isolated per-camera decoder wrapper + FIFO correlation ring, `160x90` luma motion gate + hysteresis, fail-closed pixel privacy redaction, bounded RAM `SnapshotQueue`, and synthetic unit/race/host-integration tests meeting host `D06` thresholds.
- **Explicitly gated (must remain `NOT_RUN` until target hardware is attached):** Target Linux ARM64 Buildroot LGPL-only build verification, target RSS/CPU/thermal qualification, and physical RTSP camera testing remain **mandatory gates before Phase 1 merge to production firmware or deployment**.

---

## 7. `B01`–`B04` Remediation Matrix

| ID | Original Concern | Proposed Resolution | Revised Section / Artifact | Evidence | Remaining Assumption | Proposed Disposition |
|---|---|---|---|---|---|---|
| **`B01`** | Unreproducible benchmark, contaminated Mode A RSS | Checked in `phase0_decoder_bench.py` + `raw-results.json`, SHA-256 fixture digests, clean isolated `wait4` Mode A, 3×30 runs | §1, §2, `phase0_decoder_bench.py`, `raw-results.json` | Clean rerun (`af6bf6d`) | Prior scratch raw JSON unavailable | `ADDRESSED` |
| **`B02`** | ~2 s warmup artifact & 2-frame depth / attribution | Fixed immediate warmup feeding (true `109–136 ms`), tested isolated single-IDR (`false`) + 6 alternating switches (`PASS`), split deadlines, FIFO correlation rule | §2.3, §3 | `raw-results.json` Mode C | Target ARM64 timing unmeasured | `ADDRESSED` |
| **`B03`** | RSS limits too tight (`1080p` exceeded `32 MiB`), no aggregate envelope | Proposed `24 / 30 / 40 MiB` decoder limits + `96 MiB` aggregate envelope + admission/overload rules; dropped unmeasured `12–24 MiB` claim | §4.1, §4.2 | `raw-results.json` Mode B | Pending owner `D06` approval | `ADDRESSED` |
| **`B04`** | Host macOS GPL vs. Linux ARM64 LGPL wording & target gate | Corrected GPL packaging wording, added Buildroot LGPL configure recipe, marked target checks `NOT_RUN`, defined synthetic-only Phase 1 path | §5, §6 | `ffmpeg -version` / `-L` | Target ARM64 hardware unavailable | `ADDRESSED` |
