#!/usr/bin/env python3
"""Version 2 bounded Gate C3 runner. Reads the immutable manifest; never uses a shell."""

import datetime
import hashlib
import json
import os
import pathlib
import re
import resource
import shutil
import signal
import subprocess
import threading
import time
from typing import Callable

ROOT = pathlib.Path(__file__).resolve().parents[5]
BASE = pathlib.Path("/private/tmp/nex-cam-lightweight-vvr-001")
GOROOT = BASE / "toolchain/go"
GO = GOROOT / "bin/go"
GOMODCACHE = BASE / "gomod"
GOCACHE = BASE / "gocache"
RUN_DIR = BASE / "gate-c3-resume-run"
MANIFEST = ROOT / "docs/camera-platform/verification/NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PLAN.json"
BASELINE = "099d0828f252b6aba60d37204c8ba69734218da8"
AUTHORIZATION_COMMIT = "0cd9270e99955425dedfb57653f8d947e479ba6c"
EXPECTED_MANIFEST_SHA = "7b9609a3a511d2c1f5b96188ac45b318ea79036dd1275144081b83797d8c2911"
EXPECTED_INVENTORY_SHA = "903d356c47c9b46e4ae15acf8f18edd40125767a34158c7c726195a9ec8006e8"
EXPECTED_GO_SHA = "36596af896fb5cf4601a7a061e2df0df2a9367179692a0bf11a230908ffbf972"
AUTH_EXPIRY = datetime.datetime(2026, 12, 15, 22, 0, 0, tzinfo=datetime.timezone.utc)
SEQUENCE_BUDGET = 45 * 60
COMMAND_WALL = 120
TEST_TIMEOUT = 90
DISK_START_MIN = 8 * 1024**3
DISK_STOP = 5 * 1024**3
MEMORY_START_MIN = 35
MEMORY_STOP = 30
CACHE_MAX = 1024 * 1024**2
TERM_GRACE = 5
SAMPLE_INTERVAL = 1.0
MANIFEST_SHA = EXPECTED_MANIFEST_SHA
FFMPEG_ID = None
RUNNER_VERSION = 2

# The selected top-level test names are in the immutable manifest. These
# child names were independently enumerated from the selected test sources.
SUBTESTS = {
    "TestLoopbackHTTPAuthRequiresLoopbackListener": ["127.0.0.1:8080", "localhost:8080", "[::1]:8080", ":8080", "0.0.0.0:8080", "[::]:8080", "192.168.1.4:8080", "development_container_listener"],
    "TestParseVirtualCameraCatalogRejectsMalformedAndDuplicateEntries": ["not_array", "empty_array", "missing_required_field", "duplicate_camera_ID", "unknown_field", "trailing_JSON"],
    "TestLogoutFailuresDoNotReportSuccess": ["session_deletion_failure", "media_revocation_failure"],
    "TestSecureConfigAllowsHTTPOnlyForLoopbackURLs": ["localhost", "127.0.0.1", "[::1]"],
    "TestCommandCallerDeadlineWhileAwaitingAckAndResult": ["ack", "result"],
    "TestCommandTerminalOutcomeIsStableDuringBlockedWrite": ["cancel_first", "disconnect_first"],
    "TestCommandWriteFailureAndInternalDeadlineAreClassifiedAndCleaned": ["transport_failure", "command_deadline_during_write"],
    "TestCommandTerminalOrderingAfterDispatch": ["cancel_first", "disconnect_first"],
    "TestCommandCancellationOrDisconnectWinsOverFailedBlockedWrite": ["cancel_before_write_error", "disconnect_before_write_error"],
    "TestDeleteResourceStatusHandling": ["no_content", "already_absent", "forbidden", "server_error"],
    "TestNewCatalogEntriesRejectsMalformedAndDuplicateEntries": ["empty", "missing_ID", "missing_model", "missing_profile", "duplicate_ID"],
    "TestNewAgentRequiresIdentityAndSignalingConfiguration": ["missing_camera_ID", "missing_token", "missing_signaling_URL"],
    "TestMockSDKProfilesSeparateHardwareSDKAndAgentCapabilities": ["generic-linux", "leekgovision-lkg-ipgc4653-reference"],
    "TestMockSDKProfilesDeliverH264ThroughAgentPipeline": ["generic-linux", "leekgovision-lkg-ipgc4653-reference"],
    "TestMockSDKFaultsPreserveKeyframeGateAndTimestampDiscontinuity": ["missing_initial_keyframe_recovers_at_next_IDR", "timestamp_reset"],
    "TestReconcileProtectedWebRTCSessionsFailsClosedOnInvalidList": ["http_failure", "malformed_json", "missing_items", "invalid_pagination", "aggregate_count_mismatch", "invalid_id"],
    "TestONVIFMapsAuthTimeoutMalformedAndSOAPFaults": ["auth", "forbidden", "malformed", "fault", "security_fault", "not_authorized_code", "unknown_fault"],
}


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc)


def iso(dt):
    return dt.isoformat().replace("+00:00", "Z")


def allocated_bytes(path):
    total = 0
    for current, dirs, files in os.walk(path, followlinks=False):
        for name in dirs + files:
            item = pathlib.Path(current) / name
            st = item.lstat()
            if item.is_symlink():
                raise RuntimeError("unexpected symlink in task cache")
            total += getattr(st, "st_blocks", 0) * 512
    return total


def memory_free_percent():
    result = subprocess.run(["/usr/bin/memory_pressure"], capture_output=True, text=True, timeout=5)
    if result.returncode:
        raise RuntimeError("memory_pressure failed")
    match = re.search(r"System-wide memory free percentage:\s*(\d+)%", result.stdout)
    if not match:
        raise RuntimeError("memory_pressure percentage unavailable")
    return int(match.group(1))


def process_rows(pgid):
    result = subprocess.run(["/bin/ps", "-axo", "pid=,ppid=,pgid=,rss=,%cpu=,comm="], capture_output=True, text=True, timeout=5)
    if result.returncode:
        raise RuntimeError("process snapshot failed")
    rows = []
    for line in result.stdout.splitlines():
        f = line.strip().split(None, 5)
        if len(f) != 6:
            continue
        try:
            pid, ppid, group, rss = map(int, f[:4])
            cpu = float(f[4])
        except ValueError:
            continue
        if group == pgid:
            rows.append({"pid": pid, "ppid": ppid, "pgid": group, "rss_kib": rss, "cpu_percent": cpu, "command": f[5]})
    return rows


def leader_identity(pid):
    result = subprocess.run(["/bin/ps", "-p", str(pid), "-o", "pid=,pgid=,lstart="], capture_output=True, text=True, timeout=5)
    if result.returncode or not result.stdout.strip():
        return None
    fields = result.stdout.strip().split(None, 2)
    if len(fields) != 3:
        return None
    try:
        return {"pid": int(fields[0]), "pgid": int(fields[1]), "lstart": fields[2]}
    except ValueError:
        return None


def write_json(path, value):
    path.write_text(json.dumps(value, indent=2) + "\n", encoding="utf-8")
    os.chmod(path, 0o600)


def collect_resource_metrics():
    """Collect each start-gate metric independently, retaining partial results."""
    metrics, errors = {}, {}
    readers = {
        "disk_free_bytes": lambda: shutil.disk_usage(BASE).free,
        "memory_pressure_free_percent": memory_free_percent,
        "combined_cache_bytes": lambda: allocated_bytes(GOMODCACHE) + allocated_bytes(GOCACHE),
    }
    for name, reader in readers.items():
        measured_at = iso(utc_now())
        try:
            metrics[name] = {"value": reader(), "measured_at_utc": measured_at}
        except Exception as exc:
            errors[name] = {"at_utc": measured_at, "error_type": type(exc).__name__, "reason": str(exc)}
    return metrics, errors


def resource_thresholds():
    """Return the unchanged C3 start thresholds without evaluating metrics."""
    return {
        "disk_free_bytes": {"operator": ">=", "value": DISK_START_MIN, "unit": "bytes"},
        "memory_pressure_free_percent": {"operator": ">=", "value": MEMORY_START_MIN, "unit": "percent"},
        "combined_cache_bytes": {"operator": "<=", "value": CACHE_MAX, "unit": "bytes"},
    }


def resource_comparisons(metrics):
    """Return exact comparisons for the unchanged C3 start thresholds."""
    thresholds = resource_thresholds()
    comparisons = []
    for name, threshold in thresholds.items():
        observed = metrics.get(name, {}).get("value")
        passed = None if observed is None else (
            observed >= threshold["value"] if threshold["operator"] == ">=" else observed <= threshold["value"]
        )
        comparisons.append({"metric": name, "observed": observed, "operator": threshold["operator"],
                            "threshold": threshold["value"], "unit": threshold["unit"], "passed": passed})
    return thresholds, comparisons


class ResourceGateError(RuntimeError):
    def __init__(self, record):
        self.record = record
        reasons = record["failed_metrics"] or list(record["measurement_errors"])
        super().__init__("resource gate blocked: " + ", ".join(reasons))


def persist_resource_gate(scope, batch_identity, evidence_path, measure=collect_resource_metrics, writer=write_json, now=utc_now):
    """Persist measurements before threshold evaluation, then persist its result.

    Any measurement or evidence error raises before the caller can launch Go.
    The first write is deliberately before comparisons are computed.
    """
    started = now()
    metrics, errors = measure()
    finished = now()
    thresholds = resource_thresholds()
    record = {
        "runner_version": RUNNER_VERSION,
        "scope": scope,
        "batch": batch_identity,
        "measurement_started_utc": iso(started),
        "measurement_finished_utc": iso(finished),
        "measurements": metrics,
        "measurement_errors": errors,
        "thresholds": thresholds,
        "comparisons": [],
        "failed_metrics": [],
        "status": "MEASURED_EVALUATION_PENDING",
    }
    # This durable snapshot is written before any threshold comparison.
    writer(evidence_path, record)
    _, comparisons = resource_comparisons(metrics)
    failed = [item["metric"] for item in comparisons if item["passed"] is not True]
    record.update({
        "comparisons": comparisons,
        "failed_metrics": failed,
        "failure_reasons": [
            {"metric": item["metric"], "reason": "measurement unavailable" if item["passed"] is None else "threshold not satisfied",
             "observed": item["observed"], "operator": item["operator"], "threshold": item["threshold"], "unit": item["unit"]}
            for item in comparisons if item["passed"] is not True
        ] + [{"metric": name, "reason": "measurement error", **error} for name, error in errors.items()],
        "status": "BLOCKED" if failed or errors else "PASS",
    })
    # A failure here also prevents launch; the pending snapshot remains available.
    writer(evidence_path, record)
    if failed or errors:
        raise ResourceGateError(record)
    return record


def launch_after_resource_gate(scope, batch_identity, evidence_path, launcher: Callable,
                               measure=collect_resource_metrics, writer=write_json, now=utc_now):
    """Fail closed: launcher is invoked only after measurements and gate evidence persist."""
    gate = persist_resource_gate(scope, batch_identity, evidence_path, measure, writer, now)
    return gate, launcher()


def batch_accounting(batches, results, active_batch, stop_reason, active_batch_launched=False):
    """Distinguish prelaunch blocks, incomplete launched work, and later unrun batches."""
    by_sequence = {row["sequence"]: row for row in results}
    dispositions = []
    for batch in batches:
        sequence = batch["sequence"]
        if sequence in by_sequence:
            result = by_sequence[sequence]
            dispositions.append({"sequence": sequence, "package": batch["package"], "status": result["status"],
                                 "reason": result.get("status_reason")})
        elif active_batch is not None and sequence == active_batch["sequence"]:
            status = "INCOMPLETE_AFTER_LAUNCH" if active_batch_launched else "BLOCKED_PRELAUNCH"
            dispositions.append({"sequence": sequence, "package": batch["package"], "status": status,
                                 "reason": stop_reason})
        else:
            dispositions.append({"sequence": sequence, "package": batch["package"], "status": "NOT_RUN",
                                 "reason": "sequence stopped before this batch" if stop_reason else "not reached"})
    return dispositions


def verify_checkout():
    rev = subprocess.run(["git", "rev-parse", "HEAD"], cwd=ROOT, capture_output=True, text=True, timeout=5, check=True).stdout.strip()
    expected_head = os.environ.get("NEX_CAM_C3_EXECUTION_HEAD")
    if not expected_head:
        raise RuntimeError("execution head binding is required")
    if rev != expected_head:
        raise RuntimeError("execution head differs from committed evidence binding")
    if subprocess.run(["git", "merge-base", "--is-ancestor", AUTHORIZATION_COMMIT, rev], cwd=ROOT, timeout=5).returncode:
        raise RuntimeError("owner authorization is not an ancestor of execution head")
    if subprocess.run(["git", "diff", "--quiet", BASELINE, "HEAD", "--", "*.go", "go.mod", "go.sum"], cwd=ROOT, timeout=5).returncode:
        raise RuntimeError("product source differs from approved baseline")
    if subprocess.run(["git", "status", "--porcelain", "--untracked-files=all"], cwd=ROOT, capture_output=True, text=True, timeout=5, check=True).stdout:
        raise RuntimeError("working tree is not clean")
    if hashlib.sha256(MANIFEST.read_bytes()).hexdigest() != EXPECTED_MANIFEST_SHA:
        raise RuntimeError("immutable manifest hash mismatch")
    inventory = ROOT / "docs/camera-platform/verification/lightweight-test-inventory.json"
    if hashlib.sha256(inventory.read_bytes()).hexdigest() != EXPECTED_INVENTORY_SHA:
        raise RuntimeError("test inventory hash mismatch")
    if hashlib.sha256(GO.read_bytes()).hexdigest() != EXPECTED_GO_SHA:
        raise RuntimeError("pinned Go binary hash mismatch")


def parse_jsonl(path):
    records = []
    for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
        try:
            records.append(json.loads(line))
        except json.JSONDecodeError as exc:
            raise RuntimeError("malformed or partial Go JSON event stream") from exc
    return records


def leak_scan(path):
    content = path.read_text(encoding="utf-8", errors="replace")
    patterns = [r"(?i)://[^/\s:@]+:[^/\s@]+@", r"-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----", r"\bAKIA[0-9A-Z]{16}\b", r"\bsk-[A-Za-z0-9]{20,}\b"]
    return [p for p in patterns if re.search(p, content)]


def one_command(batch, sequence_started, results, on_launch=None):
    now = utc_now()
    if (AUTH_EXPIRY - now).total_seconds() < COMMAND_WALL:
        raise RuntimeError("insufficient authorization time for next maximum-duration command")
    if SEQUENCE_BUDGET - (time.monotonic() - sequence_started) < COMMAND_WALL:
        raise RuntimeError("insufficient sequence budget for next maximum-duration command")
    verify_checkout()
    if not FFMPEG_ID or shutil.which("ffmpeg", path=FFMPEG_ID["controlled_path"]) != FFMPEG_ID["path"] or hashlib.sha256(pathlib.Path(FFMPEG_ID["path"]).read_bytes()).hexdigest() != FFMPEG_ID["sha256"]:
        raise RuntimeError("FFmpeg test dependency identity changed before batch")
    batch_identity = {"sequence": batch["sequence"], "package": batch["package"]}
    gate_path = RUN_DIR / ("batch-%02d-preflight-resource-gate.json" % batch["sequence"])

    package = batch["package"]
    expected_package = "isp_management_abstraction/" + package.removeprefix("./")
    expected_top = list(batch["test_names"])
    expected_events = set(expected_top)
    for name in expected_top:
        expected_events.update(name + "/" + child for child in SUBTESTS.get(name, []))
    output = RUN_DIR / ("batch-%02d.jsonl" % batch["sequence"])
    error = RUN_DIR / ("batch-%02d.stderr" % batch["sequence"])
    env = {"PATH": FFMPEG_ID["controlled_path"], "HOME": os.environ.get("HOME", str(BASE)), "GOROOT": str(GOROOT), "GOENV": "off", "GOWORK": "off", "GOTOOLCHAIN": "local", "GOPROXY": "off", "GOSUMDB": "off", "GOPRIVATE": "none", "GONOPROXY": "none", "GONOSUMDB": "none", "GOINSECURE": "", "GOFLAGS": "-mod=readonly", "GOMODCACHE": str(GOMODCACHE), "GOCACHE": str(GOCACHE), "GOMAXPROCS": "2", "TMPDIR": str(BASE / "tmp"), "LC_ALL": "C"}
    command = list(batch["command_argv"])
    start = utc_now()
    t0 = time.monotonic()
    samples, stop_reason = [], None
    gate_record = None
    max_cache, min_disk, min_mem, max_rss, max_cpu = 0, DISK_START_MIN, MEMORY_START_MIN, 0, 0.0
    term_event = threading.Event()
    wall_event = threading.Event()
    term_signal = []
    old_term = signal.signal(signal.SIGTERM, lambda *_: term_event.set())
    proc = None
    pgid = None
    identity = None
    watchdog = None
    exit_code = None
    cleanup_error = None
    remaining = None
    with output.open("w", encoding="utf-8") as out, error.open("w", encoding="utf-8") as err:
        os.chmod(output, 0o600); os.chmod(error, 0o600)

        def launch_go():
            launched = subprocess.Popen(command, cwd=ROOT, env=env, stdin=subprocess.DEVNULL,
                                        stdout=out, stderr=err, start_new_session=True, close_fds=True)
            if on_launch is not None:
                on_launch()
            return launched

        gate_record, proc = launch_after_resource_gate(
            "pre_batch", batch_identity, gate_path,
            launch_go,
        )
        disk = gate_record["measurements"]["disk_free_bytes"]["value"]
        mem = gate_record["measurements"]["memory_pressure_free_percent"]["value"]
        cache = gate_record["measurements"]["combined_cache_bytes"]["value"]
        max_cache, min_disk, min_mem = cache, disk, mem
        pgid = proc.pid
        stop_reason = None

        def wall_watchdog():
            # Keep the independent deadline callback short and nonblocking:
            # the main thread performs all waiting, process-table checks,
            # escalation and final empty-group verification.
            wall_event.set()
            term_signal.append("SIGTERM wall timeout")
            try:
                if proc.poll() is None:
                    os.killpg(pgid, signal.SIGTERM)
            except Exception:
                term_signal.append("watchdog SIGTERM raised; main cleanup will retry")

        watchdog = threading.Timer(max(0.0, COMMAND_WALL - (time.monotonic() - t0)), wall_watchdog); watchdog.daemon = True
        try:
            identity = leader_identity(proc.pid)
            if identity is None or identity["pid"] != proc.pid or identity["pgid"] != pgid:
                stop_reason = "process-group leader identity mismatch"
                raise RuntimeError(stop_reason)
            watchdog.start()
            while proc.poll() is None:
                elapsed = time.monotonic() - t0
                if term_event.is_set(): stop_reason = "wrapper received SIGTERM"; break
                if wall_event.is_set() or elapsed >= COMMAND_WALL: stop_reason = "120-second command wall timeout"; break
                if utc_now() >= AUTH_EXPIRY: stop_reason = "owner authorization expired during command"; break
                if SEQUENCE_BUDGET - (time.monotonic() - sequence_started) <= 0: stop_reason = "45-minute sequence deadline"; break
                sample_started = time.monotonic()
                sample = {"at": iso(utc_now()), "disk_free_bytes": shutil.disk_usage(BASE).free, "memory_pressure_free_percent": memory_free_percent(), "combined_cache_bytes": allocated_bytes(GOMODCACHE) + allocated_bytes(GOCACHE), "process_group": process_rows(pgid)}
                sample["process_group_rss_kib"] = sum(x["rss_kib"] for x in sample["process_group"])
                sample["process_group_cpu_percent"] = sum(x["cpu_percent"] for x in sample["process_group"])
                samples.append(sample)
                sample["monitor_sample_duration_seconds"] = round(time.monotonic() - sample_started, 3)
                max_cache = max(max_cache, sample["combined_cache_bytes"]); min_disk = min(min_disk, sample["disk_free_bytes"]); min_mem = min(min_mem, sample["memory_pressure_free_percent"]); max_rss = max(max_rss, sample["process_group_rss_kib"]); max_cpu = max(max_cpu, sample["process_group_cpu_percent"])
                if sample["disk_free_bytes"] < DISK_STOP: stop_reason = "disk below 5 GiB"; break
                if sample["memory_pressure_free_percent"] < MEMORY_STOP: stop_reason = "memory pressure free below 30%"; break
                if sample["combined_cache_bytes"] > CACHE_MAX: stop_reason = "combined module/build cache above 1 GiB"; break
                if not sample["process_group"]: stop_reason = "Go process group disappeared while leader active"; break
                if sample["monitor_sample_duration_seconds"] > 1.5:
                    stop_reason = "resource/process monitor exceeded sampling cadence"; break
                time.sleep(max(0.0, SAMPLE_INTERVAL - (time.monotonic() - sample_started)))
        except BaseException as exc:
            if stop_reason is None:
                stop_reason = "monitor/runner exception: " + type(exc).__name__
        finally:
            if watchdog is not None:
                watchdog.cancel()
                watchdog.join(timeout=TERM_GRACE + 2)
                if watchdog.is_alive():
                    cleanup_error = "wall-timeout watchdog did not terminate after bounded join"
            # The Popen-created session is task-owned. While its leader is
            # alive the PID/PGID cannot be reused, so TERM/KILL is scoped to
            # exactly this session. Descendants remaining after leader exit
            # are signalled only after ps verifies the isolated PGID is live.
            if proc.poll() is None:
                try:
                    os.killpg(pgid, signal.SIGTERM); term_signal.append("SIGTERM task-owned session during cleanup")
                except Exception as exc:
                    cleanup_error = "SIGTERM failed: " + type(exc).__name__
                try:
                    proc.wait(timeout=TERM_GRACE)
                except subprocess.TimeoutExpired:
                    try:
                        if proc.poll() is None:
                            os.killpg(pgid, signal.SIGKILL); term_signal.append("SIGKILL live task-owned session after TERM grace")
                    except Exception as exc:
                        cleanup_error = "SIGKILL failed: " + type(exc).__name__
                try:
                    exit_code = proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    stop_reason = "task-owned Go process could not be reaped"; cleanup_error = "leader reap timeout"
            else:
                exit_code = proc.wait()
            try:
                remaining = process_rows(pgid)
                if remaining:
                    if all(r["pgid"] == pgid for r in remaining):
                        os.killpg(pgid, signal.SIGTERM); term_signal.append("SIGTERM verified residual task-owned group")
                        deadline = time.monotonic() + TERM_GRACE
                        while time.monotonic() < deadline and process_rows(pgid):
                            time.sleep(0.2)
                        remaining = process_rows(pgid)
                        if remaining:
                            if all(r["pgid"] == pgid for r in remaining):
                                os.killpg(pgid, signal.SIGKILL); term_signal.append("SIGKILL verified residual task-owned group")
                                time.sleep(0.2); remaining = process_rows(pgid)
                            else:
                                cleanup_error = "residual process identity mismatch"
            except Exception as exc:
                remaining = None
                cleanup_error = "process-group cleanup/readback exception: " + type(exc).__name__
        cleanup = {"pgid": pgid, "leader_identity": identity, "signals": term_signal, "remaining_processes": remaining, "empty": remaining == [], "error": cleanup_error}
        signal.signal(signal.SIGTERM, old_term)

    finished_mono = time.monotonic()
    finished_utc = utc_now()
    if finished_utc >= AUTH_EXPIRY:
        stop_reason = "owner authorization expired before result acceptance"
    if finished_mono - sequence_started > SEQUENCE_BUDGET:
        stop_reason = "45-minute sequence budget exceeded before result acceptance"
    if finished_mono - t0 > COMMAND_WALL:
        stop_reason = "120-second command wall budget exceeded"
    leak_findings = leak_scan(output) + leak_scan(error)
    ffmpeg_identity_after = hashlib.sha256(pathlib.Path(FFMPEG_ID["path"]).read_bytes()).hexdigest() if FFMPEG_ID else None
    if not FFMPEG_ID or ffmpeg_identity_after != FFMPEG_ID["sha256"]:
        stop_reason = "FFmpeg test dependency identity changed during batch"
    parse_error = None
    try:
        records = parse_jsonl(output)
    except Exception as exc:
        records = []
        parse_error = type(exc).__name__
    counts = {name: {"run": 0, "pass": 0, "fail": 0, "skip": 0} for name in expected_events}
    unexpected, bad_package, sanitized = [], [], []
    package_start_events, package_pass_events, package_fail_events = 0, 0, 0
    for row in records:
        name, action = row.get("Test"), row.get("Action")
        if not name and row.get("Package") == expected_package:
            if action == "start": package_start_events += 1
            if action == "pass": package_pass_events += 1
            if action == "fail": package_fail_events += 1
        if name and action in ("run", "pass", "fail", "skip"):
            if name not in counts:
                unexpected.append({"test": name, "action": action})
            else:
                counts[name][action] += 1
            if row.get("Package") != expected_package:
                bad_package.append({"test": name, "action": action, "package": row.get("Package")})
            sanitized.append({"time": row.get("Time"), "action": action, "test": name, "package": row.get("Package"), "elapsed": row.get("Elapsed")})
        elif name and action != "output":
            unexpected.append({"test": name, "action": action})
    oracle = all(v == {"run": 1, "pass": 1, "fail": 0, "skip": 0} for v in counts.values()) and not unexpected and not bad_package and package_start_events == 1 and package_pass_events == 1 and package_fail_events == 0
    passed = stop_reason is None and exit_code == 0 and oracle and max_cache <= CACHE_MAX and min_disk >= DISK_STOP and min_mem >= MEMORY_STOP and cleanup["empty"] and not cleanup["error"] and not leak_findings and parse_error is None
    result = {"sequence": batch["sequence"], "package": package, "status": "PASS" if passed else "FAIL_OR_BLOCKED", "command": command, "environment_policy": {"offline": True, "GOFLAGS": "-mod=readonly", "GOMAXPROCS": 2}, "ffmpeg_identity_before_and_after": {"path": FFMPEG_ID["path"] if FFMPEG_ID else None, "sha256_before": FFMPEG_ID["sha256"] if FFMPEG_ID else None, "sha256_after": ffmpeg_identity_after}, "started_utc": iso(start), "finished_utc": iso(finished_utc), "wall_seconds": round(finished_mono-t0, 3), "go_exit_code": exit_code, "stop_reason": stop_reason, "expected_package_import_path": expected_package, "package_start_events": package_start_events, "package_pass_events": package_pass_events, "package_fail_events": package_fail_events, "expected_test_and_subtest_counts": counts, "unexpected_events": unexpected, "wrong_package_events": bad_package, "sanitized_events": sanitized, "raw_jsonl_path": str(output), "raw_jsonl_sha256": hashlib.sha256(output.read_bytes()).hexdigest(), "stderr_sha256": hashlib.sha256(error.read_bytes()).hexdigest(), "stderr_bytes": error.stat().st_size, "parse_error": parse_error, "secret_like_output_patterns": leak_findings, "resource": {"sample_count": len(samples), "sample_interval_seconds": SAMPLE_INTERVAL, "minimum_disk_free_bytes": min_disk, "minimum_memory_pressure_free_percent": min_mem, "maximum_combined_cache_bytes": max_cache, "maximum_group_rss_kib": max_rss, "maximum_group_sampled_cpu_percent": max_cpu, "children_user_cpu_seconds_including_monitor": resource.getrusage(resource.RUSAGE_CHILDREN).ru_utime, "children_system_cpu_seconds_including_monitor": resource.getrusage(resource.RUSAGE_CHILDREN).ru_stime}, "cleanup": cleanup, "status_reason": "all test and resource oracles satisfied" if passed else "one or more execution gates failed"}
    results.append(result)
    write_json(RUN_DIR / ("batch-%02d-summary.json" % batch["sequence"]), result)
    write_json(RUN_DIR / ("batch-%02d-resource-samples.json" % batch["sequence"]), {"samples": samples})
    if not passed:
        raise RuntimeError("batch %d failed mandatory result/resource oracle" % batch["sequence"])


def main():
    global FFMPEG_ID
    if RUN_DIR.exists():
        raise RuntimeError("run directory already exists; refusing to overwrite evidence")
    if RUN_DIR.is_symlink():
        raise RuntimeError("run directory cannot be a symlink")
    RUN_DIR.mkdir(mode=0o700)
    if RUN_DIR.stat().st_mode & 0o077:
        raise RuntimeError("run directory must be private")
    if hashlib.sha256(MANIFEST.read_bytes()).hexdigest() != MANIFEST_SHA:
        raise RuntimeError("immutable manifest hash mismatch")
    verify_checkout()
    if len(SUBTESTS) != 17 or sum(map(len, SUBTESTS.values())) != 60:
        raise RuntimeError("independently reviewed subtest oracle map changed")
    ffmpeg = shutil.which("ffmpeg")
    if ffmpeg is None:
        raise RuntimeError("ffmpeg unavailable; selected tests could skip")
    encoders = subprocess.run([ffmpeg, "-hide_banner", "-encoders"], capture_output=True, text=True, timeout=10, check=True).stdout
    if not re.search(r"\blibx264\b", encoders) or not re.search(r"\blibvpx\b", encoders):
        raise RuntimeError("selected synthetic media tests require libx264 and libvpx encoders")
    controlled_path = os.pathsep.join([str(pathlib.Path(ffmpeg).resolve().parent), "/usr/bin", "/bin"])
    FFMPEG_ID = {"path": str(pathlib.Path(ffmpeg).resolve()), "sha256": hashlib.sha256(pathlib.Path(ffmpeg).resolve().read_bytes()).hexdigest(), "version": subprocess.run([ffmpeg, "-version"], capture_output=True, text=True, timeout=10, check=True).stdout.splitlines()[0], "encoders": ["libx264", "libvpx"], "controlled_path": controlled_path}
    manifest = json.loads(MANIFEST.read_text(encoding="utf-8"))
    if len(manifest["batches"]) != 17 or sum(b["eligible_test_count"] for b in manifest["batches"]) != 241:
        raise RuntimeError("approved manifest batch/test counts changed")
    try:
        start_resource = persist_resource_gate(
            "sequence_start", {"sequence": None, "package": None},
            RUN_DIR / "sequence-start-resource-gate.json",
        )
    except ResourceGateError as exc:
        start_reason = str(exc)
        accounting = batch_accounting(manifest["batches"], [], None, start_reason)
        summary = {"runner_version": RUNNER_VERSION, "task": "NEX-CAM-LIGHTWEIGHT-VVR-001 Gate C3",
                   "authorization_commit": AUTHORIZATION_COMMIT, "product_source_baseline": BASELINE,
                   "manifest_sha256": EXPECTED_MANIFEST_SHA, "authorization_expiry_utc": iso(AUTH_EXPIRY),
                   "sequence_start_gate": exc.record, "batch_results": [], "blocked_sequence_start": True,
                   "blocked_before_launch": [], "batch_accounting": accounting,
                   "batches_not_run": [row["sequence"] for row in accounting if row["status"] == "NOT_RUN"],
                   "status": "STOPPED", "stop_reason": start_reason}
        write_json(RUN_DIR / "sequence-summary.json", summary)
        return 1
    baseline_disk = start_resource["measurements"]["disk_free_bytes"]["value"]
    baseline_mem = start_resource["measurements"]["memory_pressure_free_percent"]["value"]
    baseline_cache = start_resource["measurements"]["combined_cache_bytes"]["value"]
    version = subprocess.run([str(GO), "version"], capture_output=True, text=True, timeout=5, check=True).stdout.strip()
    if version != "go version go1.27.5 darwin/arm64":
        raise RuntimeError("Go toolchain version mismatch")
    all_test_names = {name for batch in manifest["batches"] for name in batch["test_names"]}
    if not set(SUBTESTS).issubset(all_test_names):
        raise RuntimeError("subtest oracle contains an unselected test parent")
    started = time.monotonic()
    started_utc = iso(utc_now())
    results, stop, active_batch = [], None, None
    launched_sequences = set()
    signal_event = threading.Event()
    old_term = signal.signal(signal.SIGTERM, lambda *_: signal_event.set())
    sequence_deadline = started + SEQUENCE_BUDGET
    try:
        for batch in manifest["batches"]:
            active_batch = batch
            if signal_event.is_set():
                raise RuntimeError("outer runner received SIGTERM")
            if time.monotonic() >= sequence_deadline or utc_now() >= AUTH_EXPIRY:
                raise RuntimeError("sequence budget or authorization expiry reached")
            one_command(batch, started, results, lambda: launched_sequences.add(batch["sequence"]))
    except Exception as exc:
        stop = type(exc).__name__ + ": " + str(exc)
    finally:
        signal.signal(signal.SIGTERM, old_term)
    completed = {x["sequence"] for x in results}
    accounting = batch_accounting(manifest["batches"], results, active_batch if stop else None, stop,
                                  active_batch is not None and active_batch["sequence"] in launched_sequences)
    blocked = [row for row in accounting if row["status"] == "BLOCKED_PRELAUNCH"]
    not_run = [row["sequence"] for row in accounting if row["status"] == "NOT_RUN"]
    summary = {"runner_version": RUNNER_VERSION, "task": "NEX-CAM-LIGHTWEIGHT-VVR-001 Gate C3", "authorization_commit": AUTHORIZATION_COMMIT, "execution_head": subprocess.run(["git", "rev-parse", "HEAD"], cwd=ROOT, capture_output=True, text=True, timeout=5, check=True).stdout.strip(), "product_source_baseline": BASELINE, "manifest_sha256": EXPECTED_MANIFEST_SHA, "toolchain_sha256": EXPECTED_GO_SHA, "go_version": version, "ffmpeg": FFMPEG_ID, "started_utc": started_utc, "finished_utc": iso(utc_now()), "sequence_wall_seconds": round(time.monotonic()-started, 3), "sequence_budget_seconds": SEQUENCE_BUDGET, "authorization_expiry_utc": iso(AUTH_EXPIRY), "start_resource": start_resource, "batch_results": results, "blocked_before_launch": blocked, "batches_not_run": not_run, "batch_accounting": accounting, "status": "PASS_ALL_17" if len(results)==17 and stop is None else "STOPPED", "stop_reason": stop}
    write_json(RUN_DIR / "sequence-summary.json", summary)
    return 0 if summary["status"] == "PASS_ALL_17" else 1


if __name__ == "__main__":
    raise SystemExit(main())
