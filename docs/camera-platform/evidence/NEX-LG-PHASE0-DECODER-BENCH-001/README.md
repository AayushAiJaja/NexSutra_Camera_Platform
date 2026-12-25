# Phase 0 Evidence Report — Decoder Feasibility & Resource Benchmark (`NEX-LG-PHASE0-DECODER-BENCH-001`)

> **Parent Baseline:** [NEX-LG-EDGE-MOTION-CLOUD-AI-PLAN.md](../../plans/NEX-LG-EDGE-MOTION-CLOUD-AI-PLAN.md) (`ca2f1cc60ec621d63ea3128a274907791e85aa01`, Revision 4, merged via PR #22)
> **Host Environment:** `macOS-15.7.4-arm64` (Apple Silicon, 8 CPUs), `go1.27.5 darwin/arm64`, Homebrew `ffmpeg 9.0.2`
> **Evidence Boundary:** **Synthetic host feasibility benchmark ONLY.** Does **not** constitute target Linux ARM64 Buildroot qualification, physical camera validation, real-AI accuracy, production readiness, or ISP pilot readiness.

---

## 1. Critical Licensing Finding (`RSK-07`)

Host Homebrew `ffmpeg 9.0.2` reports:
- `--enable-gpl` (**GPLv3**, per `ffmpeg -L`)
- Includes `--enable-libx264`, `--enable-libx265`, etc.

**Disposition:** Acceptable **strictly** for synthetic host feasibility benchmarking. **NOT**
distributable in gateway firmware. Target firmware/edge builds must compile FFmpeg strictly
LGPL-only:

```text
--disable-gpl --disable-nonfree --disable-everything \
--enable-decoder=h264 --enable-parser=h264 --enable-demuxer=h264 \
--enable-protocol=pipe --enable-swscale --enable-encoder=mjpeg \
--enable-muxer=image2pipe --enable-pthreads
```

Verify `ffmpeg -L` reports **LGPL v2.1+** during target ARM64 Buildroot build.

---

## 2. Measured Benchmark Results (Synthetic `testsrc2` H.264, `os.wait4` Kernel RSS/CPU)

### 2.1 Subprocess-Per-Frame Baseline (Anti-Pattern) vs. Persistent Pipe (`-threads 1`, `160x90` gray)

| Mode / Profile | IDR AU Avg / Max | Decode Latency Avg / p95 / Max | Peak RSS (`ru_maxrss`) | CPU Amortized / Frame | First-Frame Warmup |
|---|---|---|---|---|---|
| **Subprocess-per-frame (`640x360`)** | 20.8 / 22.6 KiB | **28.42 ms** / — / 34.25 ms | 82.56 MiB* | — | N/A (every frame spawns) |
| **Persistent pipe (`640x360`)** | 20.8 / 22.6 KiB | **1.38 ms** / 1.68 ms / 2.13 ms | **17.47 MiB** | **3.01 ms** | 2,012.9 ms (2-frame depth) |
| **Persistent pipe (`1280x720`)** | 62.6 / 67.6 KiB | **2.94 ms** / 4.14 ms / 4.37 ms | **23.45 MiB** | **5.22 ms** | 2,016.4 ms (2-frame depth) |
| **Persistent pipe (`1920x1080`)** | 111.5 / 117.4 KiB | **4.31 ms** / 6.61 ms / 7.08 ms | **32.31 MiB** | **6.84 ms** | 2,047.8 ms (2-frame depth) |

*\*Note: `ru_children_max_rss_mib` in Mode A reflects the peak child RSS across the Python process lifetime (including the earlier `libx264` synthetic stream generator). Per-process `os.wait4` RSS values in Mode B isolate each individual persistent FFmpeg decoder strictly.*

### 2.2 On-Demand JPEG Snapshot Encode (`qscale=5` ≈ q75–82)

| Target Resolution | JPEG Size (`testsrc2`) | One-Shot Encode Latency |
|---|---|---|
| `640x360` | **13.86 KiB** | 40.27 ms |
| `1280x720` | **39.12 KiB** | 37.13 ms |

*Both are well inside the `<= 256 KiB` hard cap from Revision 4 §6.*

### 2.3 Isolation, Malformed Input & Crash Recovery Checks

| Check | Result | Measured Details |
|---|---|---|
| **Two-camera context isolation (`M02`)** | `PASS` | Bright cam mean luma `254.41`, dark cam mean luma `0.30`; `cross_camera_contamination: false` |
| **Malformed H.264 garbage** | `PASS` | `rc=69`, `malformed_emitted_frame: false` (zero crash, zero bogus output) |
| **`SIGKILL` crash & restart recovery** | `PASS` | Restart + 2-frame parser warmup recovered valid `160x90` frame in **2,012.05 ms** |

---

## 3. Key Architectural Findings for Phase 1

1. **Persistent pipe is ~20× faster per frame** than spawning per frame (`1.38 ms` vs. `28.42 ms` at `360p`).
2. **Real RSS budget is 17–32 MiB per isolated full-featured FFmpeg process on macOS ARM64** —
   confirming the original `2–4 MiB` estimate was unsubstantiated. On a constrained ARM64 gateway
   with a stripped LGPL-only build, budget **~12–24 MiB/decoder** provisionally until measured on
   target hardware, and cap concurrent active decoders (e.g., `1`–`2` max on 512 MiB devices, or
   round-robin per-camera reset).
3. **Parser warmup behavior:** `ffmpeg -f h264 -i pipe:0` consistently buffers `2` frames
   (`~2.0 s` with `1.0 s` IDR timeout in the benchmark) even with `-flags low_delay -probesize 4096 -fflags +nobuffer`
   and an H.264 AUD flush delimiter (`00 00 00 01 09 F0`). Low-entropy/solid frames need smaller
   `-probesize` (`4096`) to open promptly.

---

## 4. Proposed Numeric `D06` Live-View Regression Thresholds (For Owner Sign-Off)

Before authorizing **Phase 1** implementation, owner approval is required on these proposed
numeric regression thresholds (measured vs. `NexSutra_Legacy_Gateway @ v0.1.0-engineering.1`):

| Metric (`D06`) | Proposed Threshold | Measurement Method |
|---|---|---|
| **Live-view startup latency delta** (WHIP first decoded frame) | `<= +150 ms` (or `<= +10%`, whichever is larger) | 2-camera concurrent synthetic E2E |
| **Live-view frame drop rate** (60 s dual-stream) | `<= 0.5%` delta vs. baseline (`<= 1.0%` absolute) | Chrome `getVideoPlaybackQuality()` |
| **Gateway CPU overhead** (2 analytics cams @ max `1 fps` IDR) | `<= +15%` single-core equivalent on host; re-baseline on target ARM64 | Process CPU time (`os.wait4` / `/proc`) |
| **Analytics RSS budget** (isolated persistent decoder, provisional) | `<= 32 MiB` per active `1080p` decoder (`<= 24 MiB` for `720p`, `<= 18 MiB` for `360p`) | Kernel `ru_maxrss` / Linux `VmRSS` |
| **Decoder crash isolation** | `0` dropped live WHIP sessions during `SIGKILL` of analytics decoder | Fault-injection test |
| **Memory stability (leak check)** | `<= +2 MiB` steady-state RSS drift over 10 min synthetic run | Periodic RSS sampling |

---

## 5. Remaining Limitations (`NOT_RUN`)

- **Target Linux ARM64 Buildroot LGPL-only build & RSS measurement:** `NOT_RUN` (no ARM64 Linux target fixture attached in this session).
- **Physical RTSP camera streams (variable GOP, B-frames, 4K, IR/night noise):** `NOT_RUN`.
- **Real-AI model accuracy (`D07`):** `NOT_RUN` (Phase 4).
