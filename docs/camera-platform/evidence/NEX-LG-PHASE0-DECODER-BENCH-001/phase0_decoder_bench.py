#!/usr/bin/env python3
"""
Phase 0 Reproducible Synthetic H.264 Decoder Feasibility Benchmark
Task: NEX-LG-PHASE0-DECODER-BENCH-001 (PR #23 WP-A)

Synthetic fixtures only — zero network access, zero credentials, zero real media.

Measures:
  - Mode A: Subprocess-per-frame baseline (clean per-spawn os.wait4 RSS/CPU)
  - Mode B: Persistent stdin/stdout FFmpeg pipe (-threads 1, 160x90 gray)
            for 640x360, 1280x720, and 1920x1080 across 3 repeated runs
            (immediate warmup feeding — no artificial timeout inflation)
  - Mode C: Isolated single-IDR emit check + repeated camera-switch /
            SPS+PPS resolution-change isolation check (bright 360p <-> dark 720p)
  - Mode D: On-demand JPEG snapshot encode (640x360 & 1280x720, qscale=5)
  - Mode E: Malformed H.264 garbage rejection & SIGKILL crash-recovery timing

Usage:
  python3 docs/camera-platform/evidence/NEX-LG-PHASE0-DECODER-BENCH-001/phase0_decoder_bench.py \
      --out docs/camera-platform/evidence/NEX-LG-PHASE0-DECODER-BENCH-001/raw-results.json
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import select
import shutil
import signal
import statistics
import subprocess
import sys
import tempfile
import time
from datetime import datetime, timezone
from pathlib import Path

FRAME_160_90_GRAY = 160 * 90  # 14,400 bytes
H264_AUD_FLUSH = b"\x00\x00\x00\x01\x09\xf0"  # Access Unit Delimiter (forces parser boundary)


def clean_env() -> dict[str, str]:
    return {
        "PATH": os.environ.get("PATH", "/usr/bin:/bin:/opt/homebrew/bin"),
        "LC_ALL": "C",
    }


def sha256_hex(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def git_head_sha() -> str:
    try:
        return subprocess.check_output(
            ["git", "rev-parse", "HEAD"], stderr=subprocess.DEVNULL, text=True
        ).strip()
    except Exception:
        return "unknown"


def rusage_to_rss_mib(ru) -> float:
    # macOS ru_maxrss is in bytes; Linux ru_maxrss is in KiB.
    kb = ru.ru_maxrss / 1024.0 if sys.platform == "darwin" else float(ru.ru_maxrss)
    return round(kb / 1024.0, 2)


def rusage_to_cpu_ms(ru) -> float:
    return round((ru.ru_utime + ru.ru_stime) * 1000.0, 2)


def read_exact(stream, n: int, timeout_s: float = 2.0) -> bytes:
    buf = bytearray()
    fd = stream.fileno()
    deadline = time.monotonic() + timeout_s
    while len(buf) < n:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise TimeoutError(f"read timeout: got {len(buf)}/{n}")
        r, _, _ = select.select([fd], [], [], remaining)
        if not r:
            raise TimeoutError(f"read timeout: got {len(buf)}/{n}")
        chunk = os.read(fd, n - len(buf))
        if not chunk:
            raise EOFError(f"short read: got {len(buf)}/{n}")
        buf.extend(chunk)
    return bytes(buf)


def generate_synthetic_h264(
    out_path: Path, width: int, height: int, fps: int, seconds: int, gop: int, source: str
) -> tuple[bytes, list[bytes]]:
    if source == "testsrc2":
        lavfi = f"testsrc2=s={width}x{height}:r={fps}:d={seconds}"
        vf = []
    elif source == "bright":
        lavfi = f"color=c=white:s={width}x{height}:r={fps}:d={seconds}"
        vf = ["-vf", "noise=alls=8:allf=t"]
    elif source == "dark":
        lavfi = f"color=c=black:s={width}x{height}:r={fps}:d={seconds}"
        vf = ["-vf", "noise=alls=8:allf=t"]
    else:
        raise ValueError(f"unsupported source: {source}")

    cmd = [
        "ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
        "-f", "lavfi",
        "-i", lavfi,
        *vf,
        "-c:v", "libx264",
        "-profile:v", "baseline",
        "-preset", "ultrafast",
        "-tune", "zerolatency",
        "-pix_fmt", "yuv420p",
        "-g", str(gop),
        "-keyint_min", str(gop),
        "-sc_threshold", "0",
        "-f", "h264",
        str(out_path),
    ]
    subprocess.run(cmd, check=True, env=clean_env())
    raw = out_path.read_bytes()
    return raw, extract_sps_pps_idr(raw)


def extract_sps_pps_idr(full_stream: bytes) -> list[bytes]:
    positions = []
    i = 0
    n = len(full_stream)
    while i < n - 3:
        if full_stream[i] == 0 and full_stream[i + 1] == 0:
            if full_stream[i + 2] == 1:
                positions.append((i, 3))
                i += 3
                continue
            if i < n - 4 and full_stream[i + 2] == 0 and full_stream[i + 3] == 1:
                positions.append((i, 4))
                i += 4
                continue
        i += 1

    nals = []
    for idx, (pos, sc_len) in enumerate(positions):
        end = positions[idx + 1][0] if idx + 1 < len(positions) else n
        nal_type = full_stream[pos + sc_len] & 0x1F
        nals.append((nal_type, full_stream[pos:end]))

    idr_aus: list[bytes] = []
    cur = bytearray()
    has_idr = False
    for nal_type, payload in nals:
        if nal_type in (7, 8):
            if has_idr and cur:
                idr_aus.append(bytes(cur))
                cur = bytearray()
                has_idr = False
            cur.extend(payload)
        elif nal_type == 5:
            cur.extend(payload)
            has_idr = True
    if has_idr and cur:
        idr_aus.append(bytes(cur))
    return idr_aus


def start_persistent_decoder(threads: int = 1, probesize: int = 4096) -> subprocess.Popen:
    return subprocess.Popen(
        [
            "ffmpeg", "-hide_banner", "-loglevel", "error",
            "-threads", str(threads),
            "-flags", "low_delay",
            "-probesize", str(probesize),
            "-analyzeduration", "0",
            "-fflags", "+nobuffer",
            "-flush_packets", "1",
            "-f", "h264", "-i", "pipe:0",
            "-vf", "scale=160:90,format=gray",
            "-f", "rawvideo", "-pix_fmt", "gray", "pipe:1",
        ],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        bufsize=0,
        env=clean_env(),
    )


def stop_and_reap(proc: subprocess.Popen):
    if proc.stdin:
        try:
            proc.stdin.close()
        except Exception:
            pass
    try:
        _, _, ru = os.wait4(proc.pid, 0)
        return ru
    except Exception:
        try:
            proc.kill()
            _, _, ru = os.wait4(proc.pid, 0)
            return ru
        except Exception:
            return None


def bench_mode_a_per_frame_isolated(idr_aus: list[bytes], iterations: int = 10) -> dict:
    """Measure clean per-spawn RSS and CPU via os.wait4 on each individual subprocess."""
    latencies_ms: list[float] = []
    rss_vals: list[float] = []
    cpu_vals: list[float] = []
    for idx in range(iterations):
        au = idr_aus[idx % len(idr_aus)]
        t0 = time.perf_counter()
        proc = subprocess.Popen(
            [
                "ffmpeg", "-hide_banner", "-loglevel", "error",
                "-threads", "1",
                "-f", "h264", "-i", "pipe:0",
                "-frames:v", "1",
                "-vf", "scale=160:90,format=gray",
                "-f", "rawvideo", "-pix_fmt", "gray", "pipe:1",
            ],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            env=clean_env(),
        )
        proc.stdin.write(au)
        proc.stdin.close()
        out = proc.stdout.read()
        proc.stdout.close()
        proc.stderr.close()
        _, status, ru = os.wait4(proc.pid, 0)
        dt_ms = (time.perf_counter() - t0) * 1000.0
        assert os.WIFEXITED(status) and os.WEXITSTATUS(status) == 0
        assert len(out) == FRAME_160_90_GRAY
        latencies_ms.append(dt_ms)
        rss_vals.append(rusage_to_rss_mib(ru))
        cpu_vals.append(rusage_to_cpu_ms(ru))

    return {
        "mode": "subprocess_per_frame_baseline_isolated",
        "iterations": iterations,
        "latency_ms_avg": round(statistics.mean(latencies_ms), 2),
        "latency_ms_min": round(min(latencies_ms), 2),
        "latency_ms_max": round(max(latencies_ms), 2),
        "per_spawn_ru_maxrss_mib_avg": round(statistics.mean(rss_vals), 2),
        "per_spawn_ru_maxrss_mib_max": round(max(rss_vals), 2),
        "per_spawn_cpu_ms_avg": round(statistics.mean(cpu_vals), 2),
    }


def warmup_immediate(proc: subprocess.Popen, idr_aus: list[bytes], max_frames: int = 8) -> tuple[int, float]:
    """Feed frames with a short poll window (20 ms) to measure true parser+decoder warmup without 1 s sleep inflation."""
    t0 = time.perf_counter()
    for attempt in range(max_frames):
        proc.stdin.write(idr_aus[attempt % len(idr_aus)] + H264_AUD_FLUSH)
        proc.stdin.flush()
        try:
            read_exact(proc.stdout, FRAME_160_90_GRAY, timeout_s=0.05)
            return attempt, (time.perf_counter() - t0) * 1000.0
        except TimeoutError:
            continue
    raise RuntimeError(f"decoder failed to emit frame within {max_frames} immediate IDRs+AUD")


def bench_mode_b_persistent(label: str, idr_aus: list[bytes], iterations: int = 30, runs: int = 3) -> dict:
    run_summaries = []
    for r in range(runs):
        proc = start_persistent_decoder(threads=1, probesize=4096)
        latencies_ms: list[float] = []
        try:
            buffered_depth, first_frame_ms = warmup_immediate(proc, idr_aus)
            for idx in range(iterations):
                au = idr_aus[idx % len(idr_aus)]
                t_f = time.perf_counter()
                proc.stdin.write(au + H264_AUD_FLUSH)
                proc.stdin.flush()
                frame = read_exact(proc.stdout, FRAME_160_90_GRAY, timeout_s=2.0)
                dt_ms = (time.perf_counter() - t_f) * 1000.0
                assert len(frame) == FRAME_160_90_GRAY
                latencies_ms.append(dt_ms)
        finally:
            ru = stop_and_reap(proc)

        s_lat = sorted(latencies_ms)
        cpu_total_ms = rusage_to_cpu_ms(ru) if ru else 0.0
        run_summaries.append({
            "run": r + 1,
            "first_frame_ms": round(first_frame_ms, 2),
            "initial_buffer_depth_frames": buffered_depth,
            "latency_ms_avg": round(statistics.mean(latencies_ms), 2),
            "latency_ms_p95": round(s_lat[int(0.95 * (len(s_lat) - 1))], 2),
            "latency_ms_max": round(max(latencies_ms), 2),
            "ru_maxrss_mib": rusage_to_rss_mib(ru) if ru else 0.0,
            "cpu_total_ms": cpu_total_ms,
            "cpu_ms_per_frame_amortized": round(cpu_total_ms / max(iterations + buffered_depth + 1, 1), 2),
        })

    return {
        "mode": "persistent_pipe_160x90_gray",
        "profile": label,
        "threads": 1,
        "probesize": 4096,
        "iterations_per_run": iterations,
        "runs_count": runs,
        "idr_au_avg_kib": round(statistics.mean(len(a) for a in idr_aus) / 1024.0, 2),
        "idr_au_max_kib": round(max(len(a) for a in idr_aus) / 1024.0, 2),
        "first_frame_ms_avg": round(statistics.mean(x["first_frame_ms"] for x in run_summaries), 2),
        "initial_buffer_depth_frames": run_summaries[0]["initial_buffer_depth_frames"],
        "latency_ms_avg": round(statistics.mean(x["latency_ms_avg"] for x in run_summaries), 2),
        "latency_ms_p95_max": round(max(x["latency_ms_p95"] for x in run_summaries), 2),
        "latency_ms_max": round(max(x["latency_ms_max"] for x in run_summaries), 2),
        "ru_maxrss_mib_max": round(max(x["ru_maxrss_mib"] for x in run_summaries), 2),
        "cpu_ms_per_frame_avg": round(statistics.mean(x["cpu_ms_per_frame_amortized"] for x in run_summaries), 2),
        "runs": run_summaries,
    }


def bench_mode_c_single_idr_and_switching(
    aus_bright_360: list[bytes], aus_dark_720: list[bytes]
) -> dict:
    # 1. Single isolated IDR test (without closing stdin, wait 300 ms).
    p_single = start_persistent_decoder(threads=1, probesize=4096)
    single_emitted = False
    try:
        p_single.stdin.write(aus_bright_360[0] + H264_AUD_FLUSH)
        p_single.stdin.flush()
        try:
            f = read_exact(p_single.stdout, FRAME_160_90_GRAY, timeout_s=0.3)
            single_emitted = len(f) == FRAME_160_90_GRAY
        except TimeoutError:
            single_emitted = False
    finally:
        stop_and_reap(p_single)

    # 2. Repeated camera-switch / SPS+PPS change with isolated per-camera processes.
    #    Verifies zero stale/cross-camera attribution across 6 alternating switches.
    switches = []
    for cycle in range(3):
        for label, aus, expect_bright in (
            ("cam_a_360p_bright", aus_bright_360, True),
            ("cam_b_720p_dark", aus_dark_720, False),
        ):
            p = start_persistent_decoder(threads=1, probesize=4096)
            try:
                t0 = time.perf_counter()
                depth, _ = warmup_immediate(p, aus)
                p.stdin.write(aus[0] + H264_AUD_FLUSH)
                p.stdin.flush()
                f = read_exact(p.stdout, FRAME_160_90_GRAY, timeout_s=1.0)
                dt_ms = (time.perf_counter() - t0) * 1000.0
                mean_luma = statistics.mean(f)
                ok = (mean_luma > 180.0) if expect_bright else (mean_luma < 60.0)
                switches.append({
                    "cycle": cycle + 1,
                    "camera": label,
                    "buffer_depth": depth,
                    "switch_startup_ms": round(dt_ms, 2),
                    "mean_luma": round(mean_luma, 2),
                    "attribution_ok": ok,
                })
            finally:
                stop_and_reap(p)

    # 3. Simultaneous two-camera persistent isolated decoders (parallel, no cross-contamination).
    p_a = start_persistent_decoder(threads=1, probesize=4096)
    p_b = start_persistent_decoder(threads=1, probesize=4096)
    try:
        warmup_immediate(p_a, aus_bright_360)
        warmup_immediate(p_b, aus_dark_720)
        p_a.stdin.write(aus_bright_360[0] + H264_AUD_FLUSH)
        p_a.stdin.flush()
        p_b.stdin.write(aus_dark_720[0] + H264_AUD_FLUSH)
        p_b.stdin.flush()
        fa = read_exact(p_a.stdout, FRAME_160_90_GRAY, timeout_s=1.0)
        fb = read_exact(p_b.stdout, FRAME_160_90_GRAY, timeout_s=1.0)
        mean_a = round(statistics.mean(fa), 2)
        mean_b = round(statistics.mean(fb), 2)
        parallel_ok = mean_a > 180.0 and mean_b < 60.0
    finally:
        stop_and_reap(p_a)
        stop_and_reap(p_b)

    return {
        "mode": "single_idr_and_context_switching",
        "isolated_single_idr_emits_without_next_frame": single_emitted,
        "repeated_isolated_switch_count": len(switches),
        "switch_startup_ms_avg": round(statistics.mean(x["switch_startup_ms"] for x in switches), 2),
        "switch_startup_ms_max": round(max(x["switch_startup_ms"] for x in switches), 2),
        "all_switch_attributions_ok": all(x["attribution_ok"] for x in switches),
        "parallel_two_cam_bright_luma": mean_a,
        "parallel_two_cam_dark_luma": mean_b,
        "parallel_cross_camera_contamination": not parallel_ok,
        "switches": switches,
        "result": "PASS" if (all(x["attribution_ok"] for x in switches) and parallel_ok) else "FAIL",
    }


def bench_mode_d_jpeg_snapshot(idr_au: bytes, width: int, height: int, qscale: int = 5) -> dict:
    t0 = time.perf_counter()
    proc = subprocess.Popen(
        [
            "ffmpeg", "-hide_banner", "-loglevel", "error",
            "-threads", "1",
            "-f", "h264", "-i", "pipe:0",
            "-frames:v", "1",
            "-vf", f"scale={width}:{height}",
            "-c:v", "mjpeg", "-q:v", str(qscale),
            "-f", "image2pipe", "pipe:1",
        ],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        env=clean_env(),
    )
    proc.stdin.write(idr_au)
    proc.stdin.close()
    out = proc.stdout.read()
    proc.stdout.close()
    proc.stderr.close()
    _, status, ru = os.wait4(proc.pid, 0)
    dt_ms = (time.perf_counter() - t0) * 1000.0
    assert os.WIFEXITED(status) and os.WEXITSTATUS(status) == 0 and out[:2] == b"\xff\xd8"
    return {
        "mode": "jpeg_snapshot_encode",
        "target_resolution": f"{width}x{height}",
        "qscale": qscale,
        "jpeg_kib": round(len(out) / 1024.0, 2),
        "encode_ms": round(dt_ms, 2),
        "ru_maxrss_mib": rusage_to_rss_mib(ru),
    }


def bench_mode_e_malformed_and_recovery(valid_aus: list[bytes]) -> dict:
    proc = subprocess.Popen(
        [
            "ffmpeg", "-hide_banner", "-loglevel", "error",
            "-threads", "1",
            "-f", "h264", "-i", "pipe:0",
            "-frames:v", "1",
            "-vf", "scale=160:90,format=gray",
            "-f", "rawvideo", "pipe:1",
        ],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        env=clean_env(),
    )
    proc.stdin.write(b"\x00\x00\x00\x01\x65" + b"\xab" * 4096)
    proc.stdin.close()
    out = proc.stdout.read()
    proc.stdout.close()
    proc.stderr.close()
    _, status, _ = os.wait4(proc.pid, 0)
    malformed_rc = os.WEXITSTATUS(status) if os.WIFEXITED(status) else -1
    malformed_emitted = len(out) == FRAME_160_90_GRAY

    p1 = start_persistent_decoder(threads=1, probesize=4096)
    p1.stdin.write(valid_aus[0] + H264_AUD_FLUSH)
    p1.stdin.flush()
    time.sleep(0.05)
    t_kill = time.perf_counter()
    os.kill(p1.pid, signal.SIGKILL)
    os.wait4(p1.pid, 0)
    p2 = start_persistent_decoder(threads=1, probesize=4096)
    try:
        depth, _ = warmup_immediate(p2, valid_aus)
        recovery_ms = (time.perf_counter() - t_kill) * 1000.0
        recovered = True
    finally:
        stop_and_reap(p2)

    return {
        "mode": "malformed_and_crash_recovery",
        "malformed_rc": malformed_rc,
        "malformed_emitted_frame": malformed_emitted,
        "sigkill_restart_recovery_ms": round(recovery_ms, 2),
        "recovery_warmup_depth_frames": depth,
        "recovered": recovered,
        "result": "PASS" if (not malformed_emitted and recovered) else "FAIL",
    }


def main():
    parser = argparse.ArgumentParser(description="Phase 0 synthetic decoder benchmark")
    parser.add_argument("--out", type=str, default="", help="Optional path to write JSON output")
    args = parser.parse_args()

    tmp = Path(tempfile.mkdtemp(prefix="nex-p0-bench-"))
    try:
        ver = subprocess.check_output(["ffmpeg", "-version"], env=clean_env(), text=True).splitlines()
        lic = subprocess.check_output(["ffmpeg", "-L"], env=clean_env(), text=True).splitlines()

        fixture_specs = [
            ("c360", 640, 360, 15, 6, 15, "testsrc2"),
            ("c360_bright", 640, 360, 15, 4, 15, "bright"),
            ("c720", 1280, 720, 15, 6, 15, "testsrc2"),
            ("c720_dark", 1280, 720, 15, 4, 15, "dark"),
            ("c1080", 1920, 1080, 15, 6, 15, "testsrc2"),
        ]
        fixtures_meta = []
        aus_map: dict[str, list[bytes]] = {}
        for name, w, h, fps, secs, gop, src in fixture_specs:
            raw, aus = generate_synthetic_h264(tmp / f"{name}.h264", w, h, fps, secs, gop, src)
            aus_map[name] = aus
            fixtures_meta.append({
                "name": name,
                "resolution": f"{w}x{h}",
                "fps": fps,
                "seconds": secs,
                "gop": gop,
                "source": src,
                "stream_bytes": len(raw),
                "stream_sha256": sha256_hex(raw),
                "idr_au_count": len(aus),
            })

        results = {
            "task_id": "NEX-LG-PHASE0-DECODER-BENCH-001",
            "timestamp_utc": datetime.now(timezone.utc).isoformat(),
            "git_head_sha": git_head_sha(),
            "host": {
                "platform": platform.platform(),
                "machine": platform.machine(),
                "cpu_count": os.cpu_count(),
                "python_version": platform.python_version(),
                "ffmpeg_version_line": ver[0] if ver else "",
                "ffmpeg_config_line": ver[2] if len(ver) > 2 else "",
                "ffmpeg_has_enable_gpl": "--enable-gpl" in (ver[2] if len(ver) > 2 else ""),
                "ffmpeg_license_summary": " ".join(lic[:4]),
            },
            "fixtures": fixtures_meta,
            "benchmarks": [
                bench_mode_a_per_frame_isolated(aus_map["c360"], iterations=10),
                bench_mode_b_persistent("640x360_baseline", aus_map["c360"], iterations=30, runs=3),
                bench_mode_b_persistent("1280x720_baseline", aus_map["c720"], iterations=30, runs=3),
                bench_mode_b_persistent("1920x1080_baseline", aus_map["c1080"], iterations=30, runs=3),
                bench_mode_c_single_idr_and_switching(aus_map["c360_bright"], aus_map["c720_dark"]),
                bench_mode_d_jpeg_snapshot(aus_map["c720"][0], 640, 360, qscale=5),
                bench_mode_d_jpeg_snapshot(aus_map["c1080"][0], 1280, 720, qscale=5),
                bench_mode_e_malformed_and_recovery(aus_map["c360"]),
            ],
        }
        payload = json.dumps(results, indent=2) + "\n"
        if args.out:
            Path(args.out).write_text(payload, encoding="utf-8")
        print(payload, end="")
    finally:
        shutil.rmtree(tmp, ignore_errors=True)


if __name__ == "__main__":
    main()
